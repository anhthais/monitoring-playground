package apierr

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestReasonRoundTrip(t *testing.T) {
	err := New(codes.FailedPrecondition, InsufficientFunds, "balance too low")
	if got := ReasonOf(err); got != InsufficientFunds {
		t.Fatalf("ReasonOf = %q, want %q", got, InsufficientFunds)
	}
	if got := status.Code(err); got != codes.FailedPrecondition {
		t.Fatalf("code = %v", got)
	}
	if got := ReasonOf(fmt.Errorf("wrapped: %w", err)); got != InsufficientFunds {
		t.Fatalf("wrapped ReasonOf = %q", got)
	}
}

func TestReasonOfWithoutDetails(t *testing.T) {
	if got := ReasonOf(errors.New("plain")); got != "" {
		t.Fatalf("plain error reason = %q", got)
	}
	if got := ReasonOf(status.Error(codes.Unavailable, "down")); got != "" {
		t.Fatalf("status without details reason = %q", got)
	}
}

func TestUnexpectedKeepsOutageCodes(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	ctx := context.Background()
	tests := []struct {
		err  error
		want codes.Code
	}{
		{status.Error(codes.Unavailable, "wallet down"), codes.Unavailable},
		{fmt.Errorf("call: %w", context.DeadlineExceeded), codes.DeadlineExceeded},
		{status.Error(codes.Canceled, "caller gave up"), codes.Canceled},
		{errors.New("sql: boom"), codes.Internal},
	}
	for _, tt := range tests {
		if got := status.Code(Unexpected(ctx, log, tt.err)); got != tt.want {
			t.Errorf("Unexpected(%v) code = %v, want %v", tt.err, got, tt.want)
		}
	}
}
