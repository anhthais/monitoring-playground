// Package prom exposes gateway authentication metrics to Prometheus.
package prom

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// Metrics implements rest.Metrics.
type Metrics struct {
	macFailed *prometheus.CounterVec
	jwtFailed *prometheus.CounterVec
}

// New registers the gateway metrics on reg.
func New(reg prometheus.Registerer) *Metrics {
	f := promauto.With(reg)
	return &Metrics{
		macFailed: f.NewCounterVec(prometheus.CounterOpts{
			Name: "paylens_mac_verify_failed_total",
			Help: "Merchant requests rejected for a bad MAC; app_id is \"unknown\" for apps that do not exist.",
		}, []string{"app_id"}),
		jwtFailed: f.NewCounterVec(prometheus.CounterOpts{
			Name: "paylens_jwt_verify_failed_total",
			Help: "App requests rejected for a missing, expired or invalid access token.",
		}, []string{"reason"}),
	}
}

// MACFailed counts a rejected merchant signature.
func (m *Metrics) MACFailed(appID string) { m.macFailed.WithLabelValues(appID).Inc() }

// JWTFailed counts a rejected access token.
func (m *Metrics) JWTFailed(reason string) { m.jwtFailed.WithLabelValues(reason).Inc() }
