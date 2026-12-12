package usecase

import (
	"context"
	"time"

	"paylens/internal/user/domain"
)

// Repository persists users. Missing users are reported as domain.ErrNotFound
// and a taken phone as domain.ErrPhoneTaken.
type Repository interface {
	// CreateWith inserts u and commits only if afterInsert succeeds.
	CreateWith(ctx context.Context, u domain.User, afterInsert func(context.Context) error) error
	ByPhone(ctx context.Context, phone string) (domain.User, error)
	ByID(ctx context.Context, id string) (domain.User, error)
	// RecordLoginFailure increments the counter atomically, locks the user
	// once it reaches max, and returns the resulting status.
	RecordLoginFailure(ctx context.Context, id string, max int) (string, error)
	ResetLoginFailures(ctx context.Context, id string) error
}

// WalletClient opens the user's wallet account.
type WalletClient interface {
	OpenUserAccount(ctx context.Context, userID string) error
}

// TokenIssuer issues access tokens.
type TokenIssuer interface {
	Issue(userID string) (string, time.Time, error)
}

// Metrics records login outcomes.
type Metrics interface {
	Login(result string)
	AccountLocked()
}
