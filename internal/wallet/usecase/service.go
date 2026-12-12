// Package usecase implements the wallet's application services on top of
// the ports declared in ports.go.
package usecase

import (
	"context"
	"errors"

	"paylens/internal/wallet/domain"
)

// Transfer results, used as a bounded metric label.
const (
	ResultOK                = "ok"
	ResultReplayed          = "replayed"
	ResultInsufficientFunds = "insufficient_funds"
	ResultInvalid           = "invalid"
	ResultAccountNotFound   = "account_not_found"
	ResultRefConflict       = "ref_conflict"
	ResultError             = "error"
)

// Service runs wallet use cases.
type Service struct {
	repo    Repository
	metrics Metrics
}

// NewService returns a Service using repo for storage.
func NewService(repo Repository, m Metrics) *Service {
	return &Service{repo: repo, metrics: m}
}

// Result reports the transfer and the user's balance after it.
type Result struct {
	TransferID int64
	Balance    int64
	Replayed   bool // ref was already processed; nothing moved this time
}

type transferSpec struct {
	typ      domain.TransferType
	from, to domain.Owner
	user     domain.Owner // whose balance is reported back
	amount   int64
	ref      string
}

// OpenAccount creates the owner's account, or returns the existing one.
func (s *Service) OpenAccount(ctx context.Context, owner domain.Owner) (int64, error) {
	if owner.ID == "" {
		return 0, domain.ErrInvalidArgument
	}
	return s.repo.OpenAccount(ctx, owner)
}

// Topup moves money from bank clearing to the user. Idempotent on ref.
func (s *Service) Topup(ctx context.Context, userID string, amount int64, ref string) (Result, error) {
	user := domain.Owner{Type: domain.OwnerUser, ID: userID}
	bank := domain.Owner{Type: domain.OwnerSystem, ID: domain.BankClearing}
	return s.transfer(ctx, transferSpec{typ: domain.TransferTopup, from: bank, to: user, user: user, amount: amount, ref: ref})
}

// Pay moves money from the user to the merchant app. Idempotent on ref.
func (s *Service) Pay(ctx context.Context, userID, appID string, amount int64, ref string) (Result, error) {
	user := domain.Owner{Type: domain.OwnerUser, ID: userID}
	merchant := domain.Owner{Type: domain.OwnerMerchant, ID: appID}
	return s.transfer(ctx, transferSpec{typ: domain.TransferPayment, from: user, to: merchant, user: user, amount: amount, ref: ref})
}

func (s *Service) transfer(ctx context.Context, sp transferSpec) (res Result, err error) {
	defer func() { s.metrics.TransferDone(sp.typ, sp.amount, transferResult(res, err)) }()
	if sp.amount <= 0 || sp.ref == "" || sp.user.ID == "" {
		return Result{}, domain.ErrInvalidArgument
	}
	// Two requests with the same ref can both pass FindTransfer; the loser
	// gets ErrDuplicateRef on insert and one retry replays the winner.
	res, err = s.transferOnce(ctx, sp)
	if errors.Is(err, ErrDuplicateRef) {
		res, err = s.transferOnce(ctx, sp)
	}
	return res, err
}

func (s *Service) transferOnce(ctx context.Context, sp transferSpec) (Result, error) {
	var res Result
	err := s.repo.InTx(ctx, func(tx Tx) error {
		fromID, err := tx.AccountID(ctx, sp.from)
		if err != nil {
			return err
		}
		toID, err := tx.AccountID(ctx, sp.to)
		if err != nil {
			return err
		}
		accts, err := tx.LockAccounts(ctx, fromID, toID)
		if err != nil {
			return err
		}
		userAcct := accts[fromID]
		if sp.user == sp.to {
			userAcct = accts[toID]
		}

		want := domain.Transfer{Type: sp.typ, Ref: sp.ref, FromID: fromID, ToID: toID, Amount: sp.amount}
		prev, found, err := tx.FindTransfer(ctx, sp.typ, sp.ref)
		if err != nil {
			return err
		}
		if found {
			if !prev.Matches(want) {
				return domain.ErrRefConflict
			}
			res = Result{TransferID: prev.ID, Balance: userAcct.Balance, Replayed: true}
			return nil
		}

		entries, err := domain.PlanTransfer(accts[fromID], accts[toID], sp.amount)
		if err != nil {
			return err
		}
		id, err := tx.SaveTransfer(ctx, want, entries)
		if err != nil {
			return err
		}
		balance := userAcct.Balance
		for _, e := range entries {
			if e.AccountID == userAcct.ID {
				balance += e.Amount
			}
		}
		res = Result{TransferID: id, Balance: balance}
		return nil
	})
	if err != nil {
		return Result{}, err
	}
	return res, nil
}

// GetBalance returns the user's balance.
func (s *Service) GetBalance(ctx context.Context, userID string) (int64, error) {
	return s.repo.Balance(ctx, domain.Owner{Type: domain.OwnerUser, ID: userID})
}

// ListTransactions returns the user's latest transactions, newest first.
func (s *Service) ListTransactions(ctx context.Context, userID string, limit int) ([]domain.Transaction, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	return s.repo.Transactions(ctx, domain.Owner{Type: domain.OwnerUser, ID: userID}, limit)
}

// CheckLedger publishes the sum of all balances, which must always be 0.
func (s *Service) CheckLedger(ctx context.Context) error {
	sum, err := s.repo.SumBalances(ctx)
	if err != nil {
		return err
	}
	s.metrics.LedgerImbalance(sum)
	return nil
}

func transferResult(res Result, err error) string {
	switch {
	case err == nil && res.Replayed:
		return ResultReplayed
	case err == nil:
		return ResultOK
	case errors.Is(err, domain.ErrInsufficientFunds):
		return ResultInsufficientFunds
	case errors.Is(err, domain.ErrInvalidArgument):
		return ResultInvalid
	case errors.Is(err, domain.ErrAccountNotFound):
		return ResultAccountNotFound
	case errors.Is(err, domain.ErrRefConflict):
		return ResultRefConflict
	default:
		return ResultError
	}
}
