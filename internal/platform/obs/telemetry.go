// Package obs wires the three signals for a service: Prometheus metrics
// (pulled from /metrics), OTel traces and OTel logs (pushed over OTLP when
// OTEL_EXPORTER_OTLP_ENDPOINT is set), plus JSON logs on stdout.
package obs

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploggrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/log/global"
	"go.opentelemetry.io/otel/propagation"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// Config identifies the service in every signal.
type Config struct {
	ServiceName    string
	ServiceVersion string
	LogLevel       string
}

// Telemetry holds the logger and metrics registry a service uses.
type Telemetry struct {
	Logger   *slog.Logger
	Registry *prometheus.Registry
	shutdown []func(context.Context) error
}

// Setup installs the global tracer provider, propagators and default logger.
func Setup(ctx context.Context, cfg Config) (*Telemetry, error) {
	res, err := resource.New(ctx,
		resource.WithAttributes(
			attribute.String("service.name", cfg.ServiceName),
			attribute.String("service.version", cfg.ServiceVersion),
		),
		resource.WithFromEnv(),
		resource.WithTelemetrySDK(),
		resource.WithHost(),
	)
	if err != nil {
		return nil, err
	}
	t := &Telemetry{}
	otlp := os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") != ""

	// Traces. Without an exporter spans are still created, so logs and
	// exemplars carry trace ids even before the collector exists.
	tpOpts := []sdktrace.TracerProviderOption{sdktrace.WithResource(res)}
	if otlp {
		exp, err := otlptracegrpc.New(ctx)
		if err != nil {
			return nil, err
		}
		tpOpts = append(tpOpts, sdktrace.WithBatcher(exp))
	}
	tp := sdktrace.NewTracerProvider(tpOpts...)
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))
	t.shutdown = append(t.shutdown, tp.Shutdown)

	// Logs: JSON on stdout always; OTLP to the collector when configured.
	var level slog.Level
	if err := level.UnmarshalText([]byte(cfg.LogLevel)); err != nil {
		level = slog.LevelInfo
	}
	handlers := []slog.Handler{traceHandler{slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level})}}
	if otlp {
		exp, err := otlploggrpc.New(ctx)
		if err != nil {
			return nil, errors.Join(err, t.Shutdown(ctx))
		}
		lp := sdklog.NewLoggerProvider(sdklog.WithResource(res), sdklog.WithProcessor(sdklog.NewBatchProcessor(exp)))
		global.SetLoggerProvider(lp)
		t.shutdown = append(t.shutdown, lp.Shutdown)
		handlers = append(handlers, otelslog.NewHandler(cfg.ServiceName, otelslog.WithLoggerProvider(lp)))
	}
	t.Logger = slog.New(fanout{level: level, handlers: handlers}).With("service", cfg.ServiceName)
	slog.SetDefault(t.Logger)

	// Metrics: a dedicated registry instead of the global default, so every
	// metric a service exposes is registered explicitly.
	t.Registry = prometheus.NewRegistry()
	t.Registry.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	return t, nil
}

// Nop returns telemetry for tests: discarded logs, empty registry, no tracing.
func Nop() *Telemetry {
	reg := prometheus.NewRegistry()
	reg.MustRegister(collectors.NewGoCollector())
	return &Telemetry{Logger: slog.New(slog.DiscardHandler), Registry: reg}
}

// MetricsHandler serves OpenMetrics so exemplars (trace ids) are exposed.
func (t *Telemetry) MetricsHandler() http.Handler {
	return promhttp.HandlerFor(t.Registry, promhttp.HandlerOpts{EnableOpenMetrics: true, Registry: t.Registry})
}

// Shutdown flushes exporters in reverse order of creation.
func (t *Telemetry) Shutdown(ctx context.Context) error {
	var errs []error
	for i := len(t.shutdown) - 1; i >= 0; i-- {
		errs = append(errs, t.shutdown[i](ctx))
	}
	return errors.Join(errs...)
}
