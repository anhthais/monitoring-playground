package usecase

import (
	"context"
	"testing"

	"paylens/internal/wallet/domain"
)

type fakeRepo struct {
	Repository // methods this test does not use stay nil
	tx         *fakeTx
	calls      int
}

func (r *fakeRepo) InTx(_ context.Context, fn func(Tx) error) error {
	r.calls++
	return fn(r.tx)
}

type fakeTx struct {
	accounts     []domain.Account
	saved        []domain.Transfer
	racingInsert bool
}

func (f *fakeTx) AccountID(_ context.Context, o domain.Owner) (int64, error) {
	for _, a := range f.accounts {
		if a.Owner == o {
			return a.ID, nil
		}
	}
	return 0, domain.ErrAccountNotFound
}

func (f *fakeTx) LockAccounts(_ context.Context, a, b int64) (map[int64]domain.Account, error) {
	out := map[int64]domain.Account{}
	for _, acc := range f.accounts {
		if acc.ID == a || acc.ID == b {
			out[acc.ID] = acc
		}
	}
	return out, nil
}

func (f *fakeTx) FindTransfer(_ context.Context, typ domain.TransferType, ref string) (domain.Transfer, bool, error) {
	for _, t := range f.saved {
		if t.Type == typ && t.Ref == ref {
			return t, true, nil
		}
	}
	return domain.Transfer{}, false, nil
}

func (f *fakeTx) SaveTransfer(_ context.Context, t domain.Transfer, _ []domain.Entry) (int64, error) {
	t.ID = int64(len(f.saved) + 1)
	f.saved = append(f.saved, t)
	if f.racingInsert {
		f.racingInsert = false
		return 0, ErrDuplicateRef // a concurrent request committed this ref first
	}
	return t.ID, nil
}

type nopMetrics struct{}

func (nopMetrics) TransferDone(domain.TransferType, int64, string) {}
func (nopMetrics) LedgerImbalance(int64)                           {}

func TestTransferReplaysAfterConcurrentDuplicate(t *testing.T) {
	tx := &fakeTx{
		accounts: []domain.Account{
			{ID: 1, Owner: domain.Owner{Type: domain.OwnerSystem, ID: domain.BankClearing}},
			{ID: 2, Owner: domain.Owner{Type: domain.OwnerUser, ID: "u1"}},
		},
		racingInsert: true,
	}
	repo := &fakeRepo{tx: tx}
	res, err := NewService(repo, nopMetrics{}).Topup(context.Background(), "u1", 5_000, "ref-1")
	if err != nil || !res.Replayed || res.TransferID != 1 {
		t.Fatalf("Topup = %+v, %v; want replay of transfer 1", res, err)
	}
	if repo.calls != 2 {
		t.Fatalf("transactions = %d, want 2 (one retry)", repo.calls)
	}
}
