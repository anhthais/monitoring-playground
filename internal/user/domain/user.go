// Package domain holds wallet-user rules: registration input, account
// status and the login lockout threshold.
package domain

import (
	"errors"
	"regexp"
	"strings"
	"time"
)

const (
	StatusActive    = "ACTIVE"
	StatusLocked    = "LOCKED"
	MaxFailedLogins = 5
)

// User is a wallet user.
type User struct {
	ID           string
	Phone        string
	Name         string
	PasswordHash string
	Status       string
	FailedLogins int
	CreatedAt    time.Time
}

var (
	ErrInvalidArgument    = errors.New("invalid argument")
	ErrPhoneTaken         = errors.New("phone already registered")
	ErrInvalidCredentials = errors.New("invalid phone or password")
	ErrAccountLocked      = errors.New("account locked")
	ErrNotFound           = errors.New("user not found")
)

// Vietnamese mobile numbers: leading 0 + 9 or 10 digits.
var phonePattern = regexp.MustCompile(`^0\d{9,10}$`)

// ValidateRegistration checks the sign-up input and returns the trimmed name.
func ValidateRegistration(phone, name, password string) (string, error) {
	name = strings.TrimSpace(name)
	// bcrypt only uses the first 72 bytes; reject longer passwords.
	if !phonePattern.MatchString(phone) || name == "" || len(password) < 6 || len(password) > 72 {
		return "", ErrInvalidArgument
	}
	return name, nil
}
