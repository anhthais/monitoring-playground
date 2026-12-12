package obs

import (
	"context"
	"net/http"
)

// ReadyFunc reports whether the service can take traffic (e.g. DB ping).
type ReadyFunc func(context.Context) error

// AdminHandler serves /metrics, /healthz (process alive) and /readyz
// (dependencies reachable). ready may be nil.
func AdminHandler(tel *Telemetry, ready ReadyFunc) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", tel.MetricsHandler())
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if ready != nil {
			if err := ready(r.Context()); err != nil {
				http.Error(w, err.Error(), http.StatusServiceUnavailable)
				return
			}
		}
		_, _ = w.Write([]byte("ok"))
	})
	return mux
}
