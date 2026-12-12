// Package grpcx builds gRPC servers and clients with Prometheus metrics,
// OTel tracing, health checks and panic recovery.
package grpcx

import (
	"context"
	"net"
	"runtime/debug"

	grpcprom "github.com/grpc-ecosystem/go-grpc-middleware/providers/prometheus"
	"github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/recovery"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"
	"google.golang.org/grpc/status"

	"paylens/internal/platform/obs"
)

var latencyBuckets = []float64{.001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2.5}

// Server is a gRPC server with health checks and metrics.
type Server struct {
	*grpc.Server
	Health  *health.Server
	metrics *grpcprom.ServerMetrics
}

// NewServer returns an instrumented server and registers its metrics.
func NewServer(tel *obs.Telemetry) *Server {
	m := grpcprom.NewServerMetrics(grpcprom.WithServerHandlingTimeHistogram(grpcprom.WithHistogramBuckets(latencyBuckets)))
	tel.Registry.MustRegister(m)

	onPanic := func(ctx context.Context, p any) error {
		tel.Logger.ErrorContext(ctx, "panic in grpc handler", "panic", p, "stack", string(debug.Stack()))
		return status.Error(codes.Internal, "internal error")
	}
	s := grpc.NewServer(
		grpc.StatsHandler(otelgrpc.NewServerHandler()),
		grpc.ChainUnaryInterceptor(
			m.UnaryServerInterceptor(grpcprom.WithExemplarFromContext(obs.ExemplarLabels)),
			recovery.UnaryServerInterceptor(recovery.WithRecoveryHandlerContext(onPanic)),
		),
	)
	hs := health.NewServer()
	healthpb.RegisterHealthServer(s, hs)
	reflection.Register(s) // lets `buf curl` / grpcurl call services without proto files
	return &Server{Server: s, Health: hs, metrics: m}
}

// Serve pre-creates zero-valued series for every registered method, so
// rate() and absent() behave from the first scrape, then serves.
func (s *Server) Serve(lis net.Listener) error {
	s.metrics.InitializeMetrics(s.Server)
	return s.Server.Serve(lis)
}

// Dialer shares one set of client metrics across all outgoing connections.
type Dialer struct {
	metrics *grpcprom.ClientMetrics
}

// NewDialer registers client metrics on tel.Registry.
func NewDialer(tel *obs.Telemetry) *Dialer {
	m := grpcprom.NewClientMetrics(grpcprom.WithClientHandlingTimeHistogram(grpcprom.WithHistogramBuckets(latencyBuckets)))
	tel.Registry.MustRegister(m)
	return &Dialer{metrics: m}
}

// Dial opens an instrumented, plaintext client connection.
func (d *Dialer) Dial(target string, opts ...grpc.DialOption) (*grpc.ClientConn, error) {
	base := []grpc.DialOption{
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithStatsHandler(otelgrpc.NewClientHandler()),
		grpc.WithChainUnaryInterceptor(d.metrics.UnaryClientInterceptor(grpcprom.WithExemplarFromContext(obs.ExemplarLabels))),
	}
	return grpc.NewClient(target, append(base, opts...)...)
}
