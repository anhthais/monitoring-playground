// Package prom exposes wallet business metrics to Prometheus.
package prom

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"paylens/internal/wallet/domain"
	"paylens/internal/wallet/usecase"
)

// Metrics implements usecase.Metrics.
type Metrics struct {
	transfers *prometheus.CounterVec
	amount    *prometheus.CounterVec
	imbalance prometheus.Gauge
}

// New registers the wallet metrics on reg.
func New(reg prometheus.Registerer) *Metrics {
	f := promauto.With(reg)
	return &Metrics{
		transfers: f.NewCounterVec(prometheus.CounterOpts{
			Name: "paylens_transfers_total",
			Help: "Wallet transfers by type and result.",
		}, []string{"type", "result"}),
		amount: f.NewCounterVec(prometheus.CounterOpts{
			Name: "paylens_transfer_amount_vnd_total",
			Help: "Money moved by newly committed transfers, in VND.",
		}, []string{"type"}),
		imbalance: f.NewGauge(prometheus.GaugeOpts{
			Name: "paylens_ledger_imbalance",
			Help: "Sum of all account balances in VND. A double-entry ledger keeps it at 0.",
		}),
	}
}

// TransferDone counts a transfer; money moved is added only when it committed.
func (m *Metrics) TransferDone(typ domain.TransferType, amount int64, result string) {
	m.transfers.WithLabelValues(string(typ), result).Inc()
	if result == usecase.ResultOK {
		m.amount.WithLabelValues(string(typ)).Add(float64(amount))
	}
}

// LedgerImbalance publishes the latest sum of all balances.
func (m *Metrics) LedgerImbalance(sum int64) {
	m.imbalance.Set(float64(sum))
}
