package mysql_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"testing"

	_ "github.com/go-sql-driver/mysql"
	"github.com/google/uuid"

	"paylens/internal/wallet/adapter/mysql"
	"paylens/internal/wallet/domain"
	"paylens/internal/wallet/usecase"
)

type nopMetrics struct{}

func (nopMetrics) TransferDone(domain.TransferType, int64, string) {}
func (nopMetrics) LedgerImbalance(int64)                           {}

// Integration tests need `make up-infra` and run via `make test-integration`.
func newTestService(t *testing.T) (*usecase.Service, *sql.DB) {
	t.Helper()
	base := os.Getenv("PAYLENS_TEST_MYSQL")
	if base == "" {
		t.Skip("PAYLENS_TEST_MYSQL not set; run `make up-infra test-integration`")
	}
	db, err := sql.Open("mysql", base+"/paylens_wallet?parseTime=true&loc=UTC")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(20)
	t.Cleanup(func() { _ = db.Close() })
	return usecase.NewService(mysql.NewRepository(db), nopMetrics{}), db
}

func uniq(prefix string) string { return prefix + "-" + uuid.NewString()[:8] }

func openPair(t *testing.T, s *usecase.Service) (user, app string) {
	t.Helper()
	ctx := context.Background()
	user, app = uniq("user"), uniq("app")
	if _, err := s.OpenAccount(ctx, domain.Owner{Type: domain.OwnerUser, ID: user}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OpenAccount(ctx, domain.Owner{Type: domain.OwnerMerchant, ID: app}); err != nil {
		t.Fatal(err)
	}
	return user, app
}

func TestIntegrationTopupThenPay(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	user, app := openPair(t, s)

	if r, err := s.Topup(ctx, user, 100_000, uniq("topup")); err != nil || r.Balance != 100_000 {
		t.Fatalf("topup = %+v, %v", r, err)
	}
	if r, err := s.Pay(ctx, user, app, 30_000, uniq("order")); err != nil || r.Balance != 70_000 {
		t.Fatalf("pay = %+v, %v", r, err)
	}
	if _, err := s.Pay(ctx, user, app, 80_000, uniq("order")); !errors.Is(err, domain.ErrInsufficientFunds) {
		t.Fatalf("overdraft err = %v", err)
	}
	txs, err := s.ListTransactions(ctx, user, 10)
	if err != nil || len(txs) != 2 || txs[0].Amount != -30_000 || txs[1].Amount != 100_000 {
		t.Fatalf("transactions = %+v, %v", txs, err)
	}
	if b, err := s.GetBalance(ctx, user); err != nil || b != 70_000 {
		t.Fatalf("balance = %d, %v", b, err)
	}
	if _, err := s.GetBalance(ctx, uniq("nobody")); !errors.Is(err, domain.ErrAccountNotFound) {
		t.Fatalf("missing account err = %v", err)
	}
}

func TestIntegrationIdempotentRef(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	user, _ := openPair(t, s)
	ref := uniq("topup")

	first, err := s.Topup(ctx, user, 50_000, ref)
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.Topup(ctx, user, 50_000, ref)
	if err != nil || !again.Replayed || again.TransferID != first.TransferID || again.Balance != 50_000 {
		t.Fatalf("replay = %+v, %v", again, err)
	}
	if _, err := s.Topup(ctx, user, 60_000, ref); !errors.Is(err, domain.ErrRefConflict) {
		t.Fatalf("conflicting replay err = %v", err)
	}
}

func TestIntegrationOpenAccountIsIdempotent(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	owner := domain.Owner{Type: domain.OwnerUser, ID: uniq("user")}
	a, err1 := s.OpenAccount(ctx, owner)
	b, err2 := s.OpenAccount(ctx, owner)
	if err1 != nil || err2 != nil || a != b {
		t.Fatalf("ids %d, %d errs %v %v", a, b, err1, err2)
	}
}

func TestIntegrationConcurrentPaysNeverOverdraw(t *testing.T) {
	s, db := newTestService(t)
	ctx := context.Background()
	user, app := openPair(t, s)
	if _, err := s.Topup(ctx, user, 1_000_000, uniq("topup")); err != nil {
		t.Fatal(err)
	}

	var ok, insufficient atomic.Int64
	var wg sync.WaitGroup
	for range 120 {
		wg.Go(func() {
			_, err := s.Pay(ctx, user, app, 10_000, uniq("order"))
			switch {
			case err == nil:
				ok.Add(1)
			case errors.Is(err, domain.ErrInsufficientFunds):
				insufficient.Add(1)
			default:
				t.Errorf("pay: %v", err)
			}
		})
	}
	wg.Wait()

	if ok.Load() != 100 || insufficient.Load() != 20 {
		t.Fatalf("ok=%d insufficient=%d, want 100/20", ok.Load(), insufficient.Load())
	}
	var sum int64
	if err := db.QueryRowContext(ctx, `SELECT CAST(COALESCE(SUM(balance), 0) AS SIGNED) FROM accounts`).Scan(&sum); err != nil || sum != 0 {
		t.Fatalf("ledger sum = %d, %v", sum, err)
	}
}
