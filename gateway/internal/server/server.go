package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/avi30ch/rate-limiter-gateway/gateway/internal/auth"
	"github.com/avi30ch/rate-limiter-gateway/gateway/internal/metrics"
	"github.com/avi30ch/rate-limiter-gateway/gateway/internal/policy"
	"github.com/avi30ch/rate-limiter-gateway/gateway/internal/proxy"
	"github.com/avi30ch/rate-limiter-gateway/gateway/internal/ratelimit"
	"github.com/redis/go-redis/v9"
)

type Server struct {
	log     *slog.Logger
	store   *policy.Store
	limiter *ratelimit.Limiter
	proxies *proxy.Pool
	metrics *metrics.Metrics
	rdb     *redis.Client
}

func New(log *slog.Logger, store *policy.Store, limiter *ratelimit.Limiter, proxies *proxy.Pool, m *metrics.Metrics, rdb *redis.Client) *Server {
	return &Server{
		log:     log,
		store:   store,
		limiter: limiter,
		proxies: proxies,
		metrics: m,
		rdb:     rdb,
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /readyz", s.handleReady)
	mux.Handle("GET /metrics", s.metrics.Handler())
	mux.HandleFunc("/", s.handleProxy)
	return s.withAccessLog(mux)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.rdb.Ping(ctx).Err(); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "redis unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

func (s *Server) handleProxy(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	status := http.StatusOK
	defer func() {
		s.metrics.Observe(r.Method, status, time.Since(start))
	}()

	rawKey := auth.ExtractAPIKey(r)
	if rawKey == "" {
		s.metrics.AuthFail.Inc()
		status = http.StatusUnauthorized
		writeJSON(w, status, map[string]string{"error": "missing API key"})
		return
	}

	rec, err := s.store.LookupKey(r.Context(), auth.HashKey(rawKey))
	if err != nil {
		s.log.Error("api key lookup failed", "err", err)
		status = http.StatusServiceUnavailable
		writeJSON(w, status, map[string]string{"error": "auth backend unavailable"})
		return
	}
	if rec == nil || rec.Status != "active" {
		s.metrics.AuthFail.Inc()
		status = http.StatusUnauthorized
		writeJSON(w, status, map[string]string{"error": "invalid API key"})
		return
	}

	pol, err := s.store.LookupPolicy(r.Context(), rec.TenantID)
	if err != nil {
		s.log.Error("policy lookup failed", "err", err, "tenant_id", rec.TenantID)
		status = http.StatusServiceUnavailable
		writeJSON(w, status, map[string]string{"error": "policy backend unavailable"})
		return
	}
	if pol == nil {
		status = http.StatusForbidden
		writeJSON(w, status, map[string]string{"error": "tenant has no rate limit policy"})
		return
	}
	if !pol.Enabled {
		status = http.StatusForbidden
		writeJSON(w, status, map[string]string{"error": "tenant is disabled"})
		return
	}

	decision, err := s.limiter.Allow(r.Context(), rec.TenantID, ratelimit.Policy{
		Algorithm:     pol.Algorithm,
		Limit:         pol.Limit,
		WindowSeconds: pol.WindowSeconds,
		Burst:         pol.Burst,
		RefillRate:    pol.RefillRate,
	})
	if err != nil {
		s.log.Error("rate limiter failed", "err", err, "tenant_id", rec.TenantID)
		status = http.StatusServiceUnavailable
		writeJSON(w, status, map[string]string{"error": "rate limiter unavailable"})
		return
	}

	writeRateLimitHeaders(w, decision)
	s.store.RecordUsage(r.Context(), rec.TenantID, decision.Allowed)

	if !decision.Allowed {
		s.metrics.Limited.Inc()
		status = http.StatusTooManyRequests
		if decision.RetryAfter > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(decision.RetryAfter))
		}
		writeJSON(w, status, map[string]any{
			"error":       "rate limit exceeded",
			"retry_after": decision.RetryAfter,
		})
		return
	}

	s.metrics.Allowed.Inc()
	if pol.UpstreamURL == "" {
		status = http.StatusBadGateway
		writeJSON(w, status, map[string]string{"error": "tenant has no upstream configured"})
		return
	}

	// Reverse proxy writes the status itself; wrap the writer so access logs stay honest.
	rw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
	if err := s.proxies.ServeHTTP(rw, r, pol.UpstreamURL); err != nil {
		s.log.Error("proxy failed", "err", err, "upstream", pol.UpstreamURL)
		status = http.StatusBadGateway
		writeJSON(w, status, map[string]string{"error": "invalid upstream"})
		return
	}
	status = rw.status
}

func writeRateLimitHeaders(w http.ResponseWriter, d ratelimit.Decision) {
	w.Header().Set("X-RateLimit-Limit", strconv.Itoa(d.Limit))
	w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(d.Remaining))
	w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(d.ResetUnix, 10))
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (s *Server) withAccessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rw, r)
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" || r.URL.Path == "/metrics" {
			return
		}
		s.log.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rw.status,
			"duration_ms", time.Since(start).Milliseconds(),
			"remote", r.RemoteAddr,
		)
	})
}
