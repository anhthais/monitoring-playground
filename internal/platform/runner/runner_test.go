package runner

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"
)

func blocking(stopped *atomic.Bool) Component {
	done := make(chan struct{})
	return Component{
		Name:  "blocking",
		Start: func() error { <-done; return nil },
		Stop:  func(context.Context) error { stopped.Store(true); close(done); return nil },
	}
}

func TestRunStopsComponentsWhenContextEnds(t *testing.T) {
	var stopped atomic.Bool
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := Run(ctx, slog.New(slog.DiscardHandler), blocking(&stopped)); err != nil {
		t.Fatalf("Run = %v", err)
	}
	if !stopped.Load() {
		t.Fatal("component was not stopped")
	}
}

func TestRunReturnsFirstFailureAndStopsOthers(t *testing.T) {
	var stopped atomic.Bool
	boom := Component{
		Name:  "boom",
		Start: func() error { return errors.New("port in use") },
		Stop:  func(context.Context) error { return nil },
	}
	err := Run(context.Background(), slog.New(slog.DiscardHandler), blocking(&stopped), boom)
	if err == nil || !stopped.Load() {
		t.Fatalf("err = %v, stopped = %v", err, stopped.Load())
	}
}
