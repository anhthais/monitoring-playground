// Package prom exposes payment business metrics to Prometheus.
package prom

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// Metrics implements usecase.Metrics. app_id is a safe label: it only takes
// values of apps that exist.
type Metrics struct {
	ordersCreated *prometheus.CounterVec
	payments      *prometheus.CounterVec
}

// New registers the payment metrics on reg.
func New(reg prometheus.Registerer) *Metrics {
	f := promauto.With(reg)
	return &Metrics{
		ordersCreated: f.NewCounterVec(prometheus.CounterOpts{
			Name: "paylens_orders_created_total",
			Help: "Orders created (duplicates excluded) by merchant app.",
		}, []string{"app_id"}),
		payments: f.NewCounterVec(prometheus.CounterOpts{
			Name: "paylens_payments_total",
			Help: "Pay attempts on pending orders by merchant app and result.",
		}, []string{"app_id", "result"}),
	}
}

// OrderCreated counts a new order.
func (m *Metrics) OrderCreated(appID string) { m.ordersCreated.WithLabelValues(appID).Inc() }

// Payment counts a pay attempt.
func (m *Metrics) Payment(appID, result string) { m.payments.WithLabelValues(appID, result).Inc() }
