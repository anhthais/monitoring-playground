package usecase

import (
	"context"
	"errors"

	"paylens/internal/wallet/domain"
)

// ErrDuplicateRef is returned by Tx.SaveTransfer when a concurrent
// transaction already stored the same (type, ref).
var ErrDuplicateRef = errors.New("duplicate transfer ref")

// Repository persists accounts and transfers. Missing accounts are
// reported as domain.ErrAccountNotFound.
type Repository interface {
	OpenAccount(ctx context.Context, owner domain.Owner) (int64, error)
	Balance(ctx context.Context, owner domain.Owner) (int64, error)
	Transactions(ctx context.Context, owner domain.Owner, limit int) ([]domain.Transaction, error)
	SumBalances(ctx context.Context) (int64, error)
	// InTx runs fn in one transaction and commits only if fn returns nil.
	InTx(ctx context.Context, fn func(Tx) error) error
}

// Tx is what a transfer needs inside one transaction.
type Tx interface {
	AccountID(ctx context.Context, owner domain.Owner) (int64, error)
	// LockAccounts row-locks both accounts in ascending id order, so two
	// transfers over the same pair cannot deadlock.
	LockAccounts(ctx context.Context, a, b int64) (map[int64]domain.Account, error)
	FindTransfer(ctx context.Context, typ domain.TransferType, ref string) (domain.Transfer, bool, error)
	// SaveTransfer stores t and its entries and applies them to balances.
	SaveTransfer(ctx context.Context, t domain.Transfer, entries []domain.Entry) (int64, error)
}

// Metrics records business outcomes.
type Metrics interface {
	TransferDone(typ domain.TransferType, amount int64, result string)
	LedgerImbalance(sum int64)
}
