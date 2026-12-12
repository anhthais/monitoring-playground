// Package httpx builds Gin engines with tracing and RED metrics.
package httpx

import (
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"go.opentelemetry.io/contrib/instrumentation/github.com/gin-gonic/gin/otelgin"

	"paylens/internal/platform/obs"
)

var latencyBuckets = []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5}

// New returns the engine and the group to register API routes on.
// Admin routes (/metrics, /healthz, /readyz) live on the engine itself so
// they are neither traced nor counted in RED metrics.
func New(tel *obs.Telemetry, service string, ready obs.ReadyFunc) (*gin.Engine, *gin.RouterGroup) {
	gin.SetMode(gin.ReleaseMode)
	e := gin.New()
	e.Use(gin.Recovery())

	admin := gin.WrapH(obs.AdminHandler(tel, ready))
	for _, p := range []string{"/metrics", "/healthz", "/readyz"} {
		e.GET(p, admin)
	}

	f := promauto.With(tel.Registry)
	duration := f.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "http_server_request_duration_seconds",
		Help:    "HTTP request latency by route template and status code.",
		Buckets: latencyBuckets,
	}, []string{"method", "route", "status_code"})
	inflight := f.NewGauge(prometheus.GaugeOpts{
		Name: "http_server_requests_in_flight",
		Help: "HTTP requests currently being served.",
	})

	red := func(c *gin.Context) {
		ctx := c.Request.Context() // carries the otelgin span
		start := time.Now()
		inflight.Inc()
		c.Next()
		inflight.Dec()
		// FullPath is the route template (/orders/:id), never the raw path,
		// which would explode label cardinality.
		o := duration.WithLabelValues(c.Request.Method, c.FullPath(), strconv.Itoa(c.Writer.Status()))
		obs.ObserveWithExemplar(ctx, o, time.Since(start).Seconds())
	}
	return e, e.Group("", otelgin.Middleware(service), red)
}
