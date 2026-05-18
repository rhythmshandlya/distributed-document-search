package obs

import "github.com/prometheus/client_golang/prometheus"

var (
	SearchRequests = prometheus.NewCounterVec(
		prometheus.CounterOpts{Name: "search_requests_total", Help: "HTTP requests by endpoint, mode, status"},
		[]string{"endpoint", "mode", "status"},
	)
	SearchLatency = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "search_request_duration_seconds",
			Help:    "Request latency by endpoint, mode, stage",
			Buckets: []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 20},
		},
		[]string{"endpoint", "mode", "stage"},
	)
	CacheHits = prometheus.NewCounterVec(
		prometheus.CounterOpts{Name: "cache_hits_total", Help: "Cache hits/misses"},
		[]string{"cache", "result"},
	)
	IndexLag = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{Name: "index_lag_seconds", Help: "Indexing pipeline lag"},
		[]string{"tenant"},
	)
	CircuitState = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{Name: "circuit_breaker_state", Help: "0=closed 1=half-open 2=open"},
		[]string{"dependency"},
	)
)

func MustRegister() {
	prometheus.MustRegister(SearchRequests, SearchLatency, CacheHits, IndexLag, CircuitState)
}
