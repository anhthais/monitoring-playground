package grpc

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"paylens/internal/payment/domain"
	"paylens/internal/platform/apierr"
)

func TestToStatus(t *testing.T) {
	s := NewServer(nil, slog.New(slog.DiscardHandler))
	tests := []struct {
		err    error
		code   codes.Code
		reason string
	}{
		{domain.ErrInvalidArgument, codes.InvalidArgument, apierr.InvalidArgument},
		{domain.ErrAppNotFound, codes.NotFound, apierr.AppNotFound},
		{domain.ErrOrderNotFound, codes.NotFound, apierr.OrderNotFound},
		{domain.ErrOrderFinalized, codes.FailedPrecondition, apierr.OrderFinalized},
		{domain.ErrInsufficientFunds, codes.FailedPrecondition, apierr.InsufficientFunds},
		{errors.New("sql: boom"), codes.Internal, ""},
	}
	for _, tt := range tests {
		err := s.toStatus(context.Background(), tt.err)
		if status.Code(err) != tt.code || apierr.ReasonOf(err) != tt.reason {
			t.Errorf("toStatus(%v) = %v / %q", tt.err, status.Code(err), apierr.ReasonOf(err))
		}
	}
}
