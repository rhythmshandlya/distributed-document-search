package obs

import "github.com/prometheus/client_golang/prometheus"

var (
	IndexLag = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{Name: "index_lag_seconds", Help: "Indexing pipeline lag (now - kafka message timestamp)"},
		[]string{"tenant"},
	)
	MessagesProcessed = prometheus.NewCounterVec(
		prometheus.CounterOpts{Name: "indexer_messages_total", Help: "Kafka messages processed by op and result"},
		[]string{"op", "result"},
	)
)

func MustRegister() {
	prometheus.MustRegister(IndexLag, MessagesProcessed)
}
