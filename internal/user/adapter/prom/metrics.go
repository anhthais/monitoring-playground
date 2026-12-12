// Package prom exposes user business metrics to Prometheus.
package prom

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// Metrics implements usecase.Metrics.
type Metrics struct {
	logins        *prometheus.CounterVec
	accountLocked prometheus.Counter
}

// New registers the user metrics on reg.
func New(reg prometheus.Registerer) *Metrics {
	f := promauto.With(reg)
	return &Metrics{
		logins: f.NewCounterVec(prometheus.CounterOpts{
			Name: "paylens_logins_total",
			Help: "Login attempts by result.",
		}, []string{"result"}),
		accountLocked: f.NewCounter(prometheus.CounterOpts{
			Name: "paylens_account_locked_total",
			Help: "Accounts locked after too many failed logins.",
		}),
	}
}

// Login counts a login attempt.
func (m *Metrics) Login(result string) { m.logins.WithLabelValues(result).Inc() }

// AccountLocked counts an account that just got locked.
func (m *Metrics) AccountLocked() { m.accountLocked.Inc() }
