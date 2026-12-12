// Package runner runs a service's long-lived components and shuts them all
// down gracefully on SIGINT/SIGTERM or when any of them fails.
package runner

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"golang.org/x/sync/errgroup"

	"paylens/internal/platform/grpcx"
)

// Component is a long-lived part of a service.
type Component struct {
	Name  string
	Start func() error // blocks; returns nil after a graceful Stop
	Stop  func(ctx context.Context) error
}

// Run starts comps and stops them in reverse order when ctx ends, a signal
// arrives, or any component fails.
func Run(ctx context.Context, log *slog.Logger, comps ...Component) error {
	ctx, cancel := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer cancel()

	g, gctx := errgroup.WithContext(ctx)
	for _, c := range comps {
		g.Go(func() error {
			log.Info("component starting", "component", c.Name)
			if err := c.Start(); err != nil {
				return fmt.Errorf("%s: %w", c.Name, err)
			}
			return nil
		})
	}
	g.Go(func() error {
		<-gctx.Done()
		log.Info("shutting down")
		sctx, scancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer scancel()
		var errs []error
		for i := len(comps) - 1; i >= 0; i-- {
			if err := comps[i].Stop(sctx); err != nil {
				errs = append(errs, fmt.Errorf("stop %s: %w", comps[i].Name, err))
			}
		}
		return errors.Join(errs...)
	})
	return g.Wait()
}

// HTTP wraps an http.Server.
func HTTP(name string, srv *http.Server) Component {
	return Component{
		Name: name,
		Start: func() error {
			if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
				return err
			}
			return nil
		},
		Stop: srv.Shutdown,
	}
}

// GRPC serves s on addr; Stop drains in-flight calls until ctx expires.
func GRPC(name, addr string, s *grpcx.Server) Component {
	return Component{
		Name: name,
		Start: func() error {
			lis, err := net.Listen("tcp", addr)
			if err != nil {
				return err
			}
			return s.Serve(lis)
		},
		Stop: func(ctx context.Context) error {
			s.Health.Shutdown() // report NOT_SERVING first
			done := make(chan struct{})
			go func() { s.GracefulStop(); close(done) }()
			select {
			case <-done:
				return nil
			case <-ctx.Done():
				s.Stop()
				return ctx.Err()
			}
		},
	}
}

// Every calls fn immediately and then at each interval until stopped.
func Every(name string, interval time.Duration, fn func(context.Context)) Component {
	ctx, cancel := context.WithCancel(context.Background())
	return Component{
		Name: name,
		Start: func() error {
			t := time.NewTicker(interval)
			defer t.Stop()
			for {
				fn(ctx)
				select {
				case <-ctx.Done():
					return nil
				case <-t.C:
				}
			}
		},
		Stop: func(context.Context) error { cancel(); return nil },
	}
}
