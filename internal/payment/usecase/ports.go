package usecase

import (
	"context"
	"errors"
	"time"

	"paylens/internal/payment/domain"
)

// ErrDuplicateOrder is returned by Repository.InsertOrder when
// (app_id, app_trans_id) already exists.
var ErrDuplicateOrder = errors.New("duplicate app_trans_id")

// Repository persists apps and orders. Missing rows are reported as
// domain.ErrAppNotFound / domain.ErrOrderNotFound.
type Repository interface {
	GetApp(ctx context.Context, appID string) (domain.App, error)
	InsertOrder(ctx context.Context, o domain.Order) error
	OrderByAppTrans(ctx context.Context, appID, appTransID string) (domain.Order, error)
	OrderByToken(ctx context.Context, token string) (domain.Order, error)
	// FinalizeOrder moves a PENDING order to status; false means it was no
	// longer PENDING.
	FinalizeOrder(ctx context.Context, token string, status domain.Status, failReason, userID string, at time.Time) (bool, error)
}

// WalletClient charges the user's wallet.
type WalletClient interface {
	// Pay returns domain.ErrInsufficientFunds or domain.ErrOrderFinalized
	// for business outcomes; anything else is an infrastructure error.
	Pay(ctx context.Context, userID, appID string, amount int64, ref string) error
}

// Metrics records order and payment outcomes.
type Metrics interface {
	OrderCreated(appID string)
	Payment(appID, result string)
}
