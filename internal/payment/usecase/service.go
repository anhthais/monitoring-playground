// Package usecase implements the payment order flow on top of the ports
// declared in ports.go.
package usecase

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"paylens/internal/payment/domain"
)

// Payment results, used as a bounded metric label.
const (
	PaymentSucceeded         = "succeeded"
	PaymentInsufficientFunds = "insufficient_funds"
	PaymentError             = "error"
)

// Service runs payment use cases.
type Service struct {
	repo    Repository
	wallet  WalletClient
	metrics Metrics
	now     func() time.Time
}

// NewService returns a Service using repo for storage and wallet for charging.
func NewService(repo Repository, wallet WalletClient, m Metrics) *Service {
	return &Service{repo: repo, wallet: wallet, metrics: m, now: time.Now}
}

// CreateOrderInput is a merchant's create-order request.
type CreateOrderInput struct {
	AppID       string
	AppTransID  string
	AppUser     string
	Amount      int64
	Description string
	CallbackURL string
}

// GetApp returns the merchant app with its keys.
func (s *Service) GetApp(ctx context.Context, appID string) (domain.App, error) {
	return s.repo.GetApp(ctx, appID)
}

// CreateOrder creates a PENDING order. Repeating (app_id, app_trans_id)
// returns the stored order with duplicate = true.
func (s *Service) CreateOrder(ctx context.Context, in CreateOrderInput) (order domain.Order, duplicate bool, err error) {
	if err := domain.ValidateNewOrder(in.AppTransID, in.AppUser, in.Amount); err != nil {
		return domain.Order{}, false, err
	}
	if _, err := s.repo.GetApp(ctx, in.AppID); err != nil {
		return domain.Order{}, false, err
	}
	now := s.now().UTC().Truncate(time.Millisecond)
	o := domain.Order{
		Token: newToken(), AppID: in.AppID, AppTransID: in.AppTransID, AppUser: in.AppUser,
		Amount: in.Amount, Description: in.Description, CallbackURL: in.CallbackURL,
		Status: domain.StatusPending, CreatedAt: now, UpdatedAt: now,
	}
	err = s.repo.InsertOrder(ctx, o)
	if errors.Is(err, ErrDuplicateOrder) {
		existing, err := s.repo.OrderByAppTrans(ctx, in.AppID, in.AppTransID)
		return existing, true, err
	}
	if err != nil {
		return domain.Order{}, false, err
	}
	s.metrics.OrderCreated(in.AppID)
	return o, false, nil
}

// PayOrder charges userID's wallet for the order and finalizes it.
func (s *Service) PayOrder(ctx context.Context, token, userID string) (domain.Order, error) {
	if token == "" || userID == "" {
		return domain.Order{}, domain.ErrInvalidArgument
	}
	o, err := s.repo.OrderByToken(ctx, token)
	if err != nil {
		return domain.Order{}, err
	}
	if o.Status != domain.StatusPending {
		return o, domain.ErrOrderFinalized
	}

	// The order token is the wallet ref, so a retried or concurrent pay can
	// never charge twice.
	payErr := s.wallet.Pay(ctx, userID, o.AppID, o.Amount, o.Token)
	next, reason := domain.StatusSucceeded, ""
	switch {
	case payErr == nil:
	case errors.Is(payErr, domain.ErrInsufficientFunds):
		next, reason = domain.StatusFailed, domain.FailReasonInsufficientFunds
	default:
		// Includes ErrOrderFinalized (another user's pay won the ref) and
		// outages; the order stays PENDING and the outcome is decided later.
		s.metrics.Payment(o.AppID, PaymentError)
		return o, payErr
	}
	if !o.Status.CanTransitionTo(next) {
		return o, domain.ErrOrderFinalized
	}

	now := s.now().UTC().Truncate(time.Millisecond)
	ok, err := s.repo.FinalizeOrder(ctx, token, next, reason, userID, now)
	if err != nil {
		return o, err
	}
	if !ok {
		cur, err := s.repo.OrderByToken(ctx, token)
		if err != nil {
			return o, err
		}
		return cur, domain.ErrOrderFinalized
	}
	o.Status, o.FailReason, o.PaidByUserID, o.UpdatedAt = next, reason, userID, now
	if next == domain.StatusFailed {
		s.metrics.Payment(o.AppID, PaymentInsufficientFunds)
		return o, domain.ErrInsufficientFunds
	}
	s.metrics.Payment(o.AppID, PaymentSucceeded)
	return o, nil
}

// QueryOrder returns the merchant's order by app_trans_id.
func (s *Service) QueryOrder(ctx context.Context, appID, appTransID string) (domain.Order, error) {
	return s.repo.OrderByAppTrans(ctx, appID, appTransID)
}

func newToken() string {
	return strings.ReplaceAll(uuid.Must(uuid.NewV7()).String(), "-", "")
}
