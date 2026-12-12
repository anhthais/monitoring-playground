package domain

import (
	"errors"
	"testing"
)

func TestStatusTransitions(t *testing.T) {
	tests := []struct {
		from, to Status
		want     bool
	}{
		{StatusPending, StatusSucceeded, true},
		{StatusPending, StatusFailed, true},
		{StatusPending, StatusPending, false},
		{StatusSucceeded, StatusFailed, false},
		{StatusFailed, StatusSucceeded, false},
	}
	for _, tt := range tests {
		if got := tt.from.CanTransitionTo(tt.to); got != tt.want {
			t.Errorf("%s -> %s = %v, want %v", tt.from, tt.to, got, tt.want)
		}
	}
}

func TestValidateNewOrder(t *testing.T) {
	tests := []struct {
		appTransID, appUser string
		amount              int64
		wantErr             error
	}{
		{"261211_order-1", "u1", 30_000, nil},
		{"order-1", "u1", 30_000, ErrInvalidArgument},
		{"261211_", "u1", 30_000, ErrInvalidArgument},
		{"261211_order-1", "", 30_000, ErrInvalidArgument},
		{"261211_order-1", "u1", 0, ErrInvalidArgument},
	}
	for _, tt := range tests {
		if err := ValidateNewOrder(tt.appTransID, tt.appUser, tt.amount); !errors.Is(err, tt.wantErr) {
			t.Errorf("ValidateNewOrder(%q, %q, %d) = %v", tt.appTransID, tt.appUser, tt.amount, err)
		}
	}
}
