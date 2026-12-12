package grpcx

import (
	"context"
	"net"
	"testing"

	"google.golang.org/grpc"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/test/bufconn"

	"paylens/internal/platform/obs"
	"paylens/internal/platform/obs/obstest"
)

func TestServerAndDialerRecordMetrics(t *testing.T) {
	tel := obs.Nop()
	srv := NewServer(tel)
	lis := bufconn.Listen(1 << 20)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)

	conn, err := NewDialer(tel).Dial("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	resp, err := healthpb.NewHealthClient(conn).Check(context.Background(), &healthpb.HealthCheckRequest{})
	if err != nil || resp.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		t.Fatalf("health = %v, %v", resp, err)
	}

	labels := map[string]string{"grpc_method": "Check", "grpc_code": "OK"}
	if got := obstest.Value(t, tel.Registry, "grpc_server_handled_total", labels); got != 1 {
		t.Fatalf("grpc_server_handled_total = %v", got)
	}
	if got := obstest.Value(t, tel.Registry, "grpc_client_handled_total", labels); got != 1 {
		t.Fatalf("grpc_client_handled_total = %v", got)
	}
}
