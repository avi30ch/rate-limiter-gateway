package proxy

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Pool caches reverse proxies per upstream URL so we are not rebuilding them on every request.
type Pool struct {
	timeout time.Duration
	mu      sync.Mutex
	proxies map[string]*httputil.ReverseProxy
}

func NewPool(timeout time.Duration) *Pool {
	return &Pool{
		timeout: timeout,
		proxies: make(map[string]*httputil.ReverseProxy),
	}
}

func (p *Pool) ServeHTTP(w http.ResponseWriter, r *http.Request, upstream string) error {
	rp, err := p.get(upstream)
	if err != nil {
		return err
	}
	rp.ServeHTTP(w, r)
	return nil
}

func (p *Pool) get(upstream string) (*httputil.ReverseProxy, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if rp, ok := p.proxies[upstream]; ok {
		return rp, nil
	}

	target, err := url.Parse(upstream)
	if err != nil {
		return nil, fmt.Errorf("parse upstream: %w", err)
	}
	if target.Scheme == "" || target.Host == "" {
		return nil, fmt.Errorf("upstream must include scheme and host")
	}

	rp := httputil.NewSingleHostReverseProxy(target)
	original := rp.Director
	rp.Director = func(req *http.Request) {
		original(req)
		req.Host = target.Host
		// Don't leak the caller's API key to the upstream service.
		req.Header.Del("X-API-Key")
		if authz := req.Header.Get("Authorization"); strings.HasPrefix(strings.ToLower(authz), "bearer ") {
			req.Header.Del("Authorization")
		}
	}
	rp.Transport = &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   p.timeout,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          256,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		ResponseHeaderTimeout: p.timeout,
	}
	rp.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"error":"upstream unavailable"}`))
	}

	p.proxies[upstream] = rp
	return rp, nil
}
