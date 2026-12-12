package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateRegistration(t *testing.T) {
	tests := []struct {
		phone, name, password string
		wantName              string
		wantErr               error
	}{
		{"0901234567", "  An  ", "secret123", "An", nil},
		{"09012345678", "An", "secret123", "An", nil},
		{"123", "An", "secret123", "", ErrInvalidArgument},
		{"0901234567", " ", "secret123", "", ErrInvalidArgument},
		{"0901234567", "An", "short", "", ErrInvalidArgument},
		{"0901234567", "An", strings.Repeat("x", 73), "", ErrInvalidArgument},
	}
	for _, tt := range tests {
		name, err := ValidateRegistration(tt.phone, tt.name, tt.password)
		if !errors.Is(err, tt.wantErr) || name != tt.wantName {
			t.Errorf("ValidateRegistration(%q, %q) = %q, %v", tt.phone, tt.name, name, err)
		}
	}
}
