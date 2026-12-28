package metrics

import (
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type Metrics struct {
	Registry *prometheus.Registry
	Requests *prometheus.CounterVec
	Allowed  prometheus.Counter
	Limited  prometheus.Counter
	Latency  prometheus.Histogram
	AuthFail prometheus.Counter
}

func New() *Metrics {
	reg := prometheus.NewRegistry()
	reg.MustRegister(collectors.NewGoCollector())
	reg.MustRegister(collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))

	m := &Metrics{Registry: reg}
	m.Requests = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "gateway_requests_total",
		Help: "Total HTTP requests handled by the gateway.",
	}, []string{"code", "method"})
	m.Allowed = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "gateway_requests_allowed_total",
		Help: "Requests that passed rate limiting and were forwarded.",
	})
	m.Limited = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "gateway_requests_limited_total",
		Help: "Requests rejected with HTTP 429.",
	})
	m.Latency = prometheus.NewHistogram(prometheus.HistogramOpts{
		Name:    "gateway_request_duration_seconds",
		Help:    "Gateway request latency, including upstream time.",
		Buckets: []float64{0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5},
	})
	m.AuthFail = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "gateway_auth_failures_total",
		Help: "Requests rejected for missing or invalid API keys.",
	})
	reg.MustRegister(m.Requests, m.Allowed, m.Limited, m.Latency, m.AuthFail)
	return m
}

func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.Registry, promhttp.HandlerOpts{})
}

func (m *Metrics) Observe(method string, status int, d time.Duration) {
	m.Requests.WithLabelValues(strconv.Itoa(status), method).Inc()
	m.Latency.Observe(d.Seconds())
}
