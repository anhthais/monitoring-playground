package usecase

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"paylens/internal/payment/domain"
)

type fakeRepo struct {
	mu     sync.Mutex
	apps   map[string]domain.App
	orders map[string]domain.Order // by token
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{apps: map[string]domain.App{"1001": {ID: "1001", Key1: "k1", Key2: "k2"}}, orders: map[string]domain.Order{}}
}

func (f *fakeRepo) GetApp(_ context.Context, appID string) (domain.App, error) {
	a, ok := f.apps[appID]
	if !ok {
		return domain.App{}, domain.ErrAppNotFound
	}
	return a, nil
}

func (f *fakeRepo) InsertOrder(_ context.Context, o domain.Order) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, e := range f.orders {
		if e.AppID == o.AppID && e.AppTransID == o.AppTransID {
			return ErrDuplicateOrder
		}
	}
	f.orders[o.Token] = o
	return nil
}

func (f *fakeRepo) OrderByAppTrans(_ context.Context, appID, appTransID string) (domain.Order, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, o := range f.orders {
		if o.AppID == appID && o.AppTransID == appTransID {
			return o, nil
		}
	}
	return domain.Order{}, domain.ErrOrderNotFound
}

func (f *fakeRepo) OrderByToken(_ context.Context, token string) (domain.Order, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	o, ok := f.orders[token]
	if !ok {
		return domain.Order{}, domain.ErrOrderNotFound
	}
	return o, nil
}

func (f *fakeRepo) FinalizeOrder(_ context.Context, token string, st domain.Status, reason, userID string, at time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	o := f.orders[token]
	if o.Status != domain.StatusPending {
		return false, nil
	}
	o.Status, o.FailReason, o.PaidByUserID, o.UpdatedAt = st, reason, userID, at
	f.orders[token] = o
	return true, nil
}

type fakeWallet struct {
	err   error
	calls []string // refs
}

func (w *fakeWallet) Pay(_ context.Context, _, _ string, _ int64, ref string) error {
	w.calls = append(w.calls, ref)
	return w.err
}

type nopMetrics struct{}

func (nopMetrics) OrderCreated(string)    {}
func (nopMetrics) Payment(string, string) {}

func newTestService(w *fakeWallet) (*Service, *fakeRepo) {
	repo := newFakeRepo()
	return NewService(repo, w, nopMetrics{}), repo
}

var validInput = CreateOrderInput{AppID: "1001", AppTransID: "261211_order-1", AppUser: "u1", Amount: 30_000, Description: "coffee"}

func TestCreateOrderIsIdempotent(t *testing.T) {
	svc, _ := newTestService(&fakeWallet{})
	ctx := context.Background()
	first, dup, err := svc.CreateOrder(ctx, validInput)
	if err != nil || dup || first.Status != domain.StatusPending || len(first.Token) != 32 {
		t.Fatalf("first = %+v, dup %v, err %v", first, dup, err)
	}
	again, dup, err := svc.CreateOrder(ctx, validInput)
	if err != nil || !dup || again.Token != first.Token {
		t.Fatalf("again = %+v, dup %v, err %v", again, dup, err)
	}
}

func TestCreateOrderRejectsInvalidInputAndUnknownApp(t *testing.T) {
	svc, _ := newTestService(&fakeWallet{})
	ctx := context.Background()
	bad := validInput
	bad.Amount = 0
	if _, _, err := svc.CreateOrder(ctx, bad); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("invalid input err = %v", err)
	}
	unknown := validInput
	unknown.AppID = "9999"
	if _, _, err := svc.CreateOrder(ctx, unknown); !errors.Is(err, domain.ErrAppNotFound) {
		t.Fatalf("unknown app err = %v", err)
	}
}

func TestPayOrderSucceeds(t *testing.T) {
	w := &fakeWallet{}
	svc, _ := newTestService(w)
	ctx := context.Background()
	o, _, _ := svc.CreateOrder(ctx, validInput)

	paid, err := svc.PayOrder(ctx, o.Token, "user-1")
	if err != nil || paid.Status != domain.StatusSucceeded || paid.PaidByUserID != "user-1" {
		t.Fatalf("paid = %+v, err %v", paid, err)
	}
	if len(w.calls) != 1 || w.calls[0] != o.Token {
		t.Fatalf("wallet must be charged once with ref = order token, calls %v", w.calls)
	}
	if _, err := svc.PayOrder(ctx, o.Token, "user-1"); !errors.Is(err, domain.ErrOrderFinalized) {
		t.Fatalf("second pay err = %v", err)
	}
}

func TestPayOrderInsufficientFundsFailsOrder(t *testing.T) {
	svc, repo := newTestService(&fakeWallet{err: domain.ErrInsufficientFunds})
	ctx := context.Background()
	o, _, _ := svc.CreateOrder(ctx, validInput)

	got, err := svc.PayOrder(ctx, o.Token, "user-1")
	if !errors.Is(err, domain.ErrInsufficientFunds) || got.Status != domain.StatusFailed {
		t.Fatalf("got %+v, err %v", got, err)
	}
	stored, _ := repo.OrderByToken(ctx, o.Token)
	if stored.Status != domain.StatusFailed || stored.FailReason != domain.FailReasonInsufficientFunds {
		t.Fatalf("stored = %+v", stored)
	}
}

func TestPayOrderWalletOutageKeepsPending(t *testing.T) {
	svc, repo := newTestService(&fakeWallet{err: errors.New("wallet unavailable")})
	ctx := context.Background()
	o, _, _ := svc.CreateOrder(ctx, validInput)

	if _, err := svc.PayOrder(ctx, o.Token, "user-1"); err == nil {
		t.Fatal("expected error")
	}
	if stored, _ := repo.OrderByToken(ctx, o.Token); stored.Status != domain.StatusPending {
		t.Fatalf("status = %s, want PENDING so the pay can be retried", stored.Status)
	}
}
