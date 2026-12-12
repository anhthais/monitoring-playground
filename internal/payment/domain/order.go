// Package domain holds merchant apps and the payment order state machine.
package domain

import (
	"errors"
	"regexp"
	"time"
)

// Status is an order's lifecycle state.
type Status string

const (
	StatusPending   Status = "PENDING"
	StatusSucceeded Status = "SUCCEEDED"
	StatusFailed    Status = "FAILED"
)

// CanTransitionTo reports whether an order may move to next: only PENDING
// orders move, and only to a final state.
func (s Status) CanTransitionTo(next Status) bool {
	return s == StatusPending && (next == StatusSucceeded || next == StatusFailed)
}

const FailReasonInsufficientFunds = "INSUFFICIENT_FUNDS"

// App is a merchant integration with its signing keys.
type App struct {
	ID   string
	Name string
	Key1 string
	Key2 string
}

// Order is a merchant's request to be paid.
type Order struct {
	Token        string
	AppID        string
	AppTransID   string
	AppUser      string
	Amount       int64
	Description  string
	CallbackURL  string
	Status       Status
	FailReason   string
	PaidByUserID string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

var (
	ErrInvalidArgument   = errors.New("invalid argument")
	ErrAppNotFound       = errors.New("app not found")
	ErrOrderNotFound     = errors.New("order not found")
	ErrOrderFinalized    = errors.New("order already finalized")
	ErrInsufficientFunds = errors.New("insufficient funds")
)

// app_trans_id = yymmdd_<merchant reference>
var appTransIDPattern = regexp.MustCompile(`^\d{6}_[A-Za-z0-9-]{1,32}$`)

// ValidateNewOrder checks the merchant's input for a new order.
func ValidateNewOrder(appTransID, appUser string, amount int64) error {
	if amount <= 0 || appUser == "" || !appTransIDPattern.MatchString(appTransID) {
		return ErrInvalidArgument
	}
	return nil
}
