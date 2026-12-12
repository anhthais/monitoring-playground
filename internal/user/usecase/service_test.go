package usecase

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"paylens/internal/user/domain"
)

type fakeRepo struct {
	mu    sync.Mutex
	users map[string]domain.User // by phone
}

func (f *fakeRepo) CreateWith(ctx context.Context, u domain.User, after func(context.Context) error) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.users[u.Phone]; ok {
		return domain.ErrPhoneTaken
	}
	if err := after(ctx); err != nil {
		return err // not stored: mimics rollback
	}
	f.users[u.Phone] = u
	return nil
}

func (f *fakeRepo) ByPhone(_ context.Context, phone string) (domain.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u, ok := f.users[phone]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return u, nil
}

func (f *fakeRepo) ByID(_ context.Context, id string) (domain.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, u := range f.users {
		if u.ID == id {
			return u, nil
		}
	}
	return domain.User{}, domain.ErrNotFound
}

func (f *fakeRepo) RecordLoginFailure(_ context.Context, id string, max int) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for p, u := range f.users {
		if u.ID == id {
			u.FailedLogins++
			if u.FailedLogins >= max {
				u.Status = domain.StatusLocked
			}
			f.users[p] = u
			return u.Status, nil
		}
	}
	return "", domain.ErrNotFound
}

func (f *fakeRepo) ResetLoginFailures(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for p, u := range f.users {
		if u.ID == id {
			u.FailedLogins = 0
			f.users[p] = u
		}
	}
	return nil
}

type fakeWallet struct {
	err    error
	opened []string
}

func (w *fakeWallet) OpenUserAccount(_ context.Context, userID string) error {
	if w.err != nil {
		return w.err
	}
	w.opened = append(w.opened, userID)
	return nil
}

type fakeTokens struct{}

func (fakeTokens) Issue(userID string) (string, time.Time, error) {
	return "token-" + userID, time.Now().Add(time.Minute), nil
}

type nopMetrics struct{}

func (nopMetrics) Login(string)   {}
func (nopMetrics) AccountLocked() {}

func newTestService(t *testing.T, w *fakeWallet) (*Service, *fakeRepo) {
	t.Helper()
	repo := &fakeRepo{users: map[string]domain.User{}}
	svc, err := NewService(repo, w, fakeTokens{}, nopMetrics{}, bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	return svc, repo
}

const phone, password = "0901234567", "secret123"

func TestRegisterOpensWallet(t *testing.T) {
	w := &fakeWallet{}
	svc, _ := newTestService(t, w)
	u, err := svc.Register(context.Background(), phone, "An", password)
	if err != nil {
		t.Fatal(err)
	}
	if u.Status != domain.StatusActive || len(w.opened) != 1 || w.opened[0] != u.ID {
		t.Fatalf("user %+v, opened %v", u, w.opened)
	}
	if u.PasswordHash == password {
		t.Fatal("password must be hashed")
	}
}

func TestRegisterRollsBackWhenWalletFails(t *testing.T) {
	svc, repo := newTestService(t, &fakeWallet{err: errors.New("wallet down")})
	if _, err := svc.Register(context.Background(), phone, "An", password); err == nil {
		t.Fatal("expected error")
	}
	if _, err := repo.ByPhone(context.Background(), phone); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("user must not be stored when wallet fails")
	}
}

func TestRegisterRejectsInvalidInputAndTakenPhone(t *testing.T) {
	svc, _ := newTestService(t, &fakeWallet{})
	ctx := context.Background()
	if _, err := svc.Register(ctx, "123", "An", password); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("invalid phone err = %v", err)
	}
	if _, err := svc.Register(ctx, phone, "An", password); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Register(ctx, phone, "Binh", password); !errors.Is(err, domain.ErrPhoneTaken) {
		t.Fatalf("duplicate phone err = %v", err)
	}
}

func TestLoginIssuesTokenAndResetsFailures(t *testing.T) {
	svc, repo := newTestService(t, &fakeWallet{})
	ctx := context.Background()
	u, _ := svc.Register(ctx, phone, "An", password)

	for range 2 {
		if _, _, err := svc.Login(ctx, phone, "wrong-pass"); !errors.Is(err, domain.ErrInvalidCredentials) {
			t.Fatalf("wrong password err = %v", err)
		}
	}
	tok, _, err := svc.Login(ctx, phone, password)
	if err != nil || tok != "token-"+u.ID {
		t.Fatalf("login = %q, %v", tok, err)
	}
	if got, _ := repo.ByPhone(ctx, phone); got.FailedLogins != 0 {
		t.Fatalf("failed logins = %d, want reset to 0", got.FailedLogins)
	}
}

func TestLoginLocksAfterMaxFailures(t *testing.T) {
	svc, _ := newTestService(t, &fakeWallet{})
	ctx := context.Background()
	_, _ = svc.Register(ctx, phone, "An", password)

	for i := 1; i < domain.MaxFailedLogins; i++ {
		if _, _, err := svc.Login(ctx, phone, "wrong-pass"); !errors.Is(err, domain.ErrInvalidCredentials) {
			t.Fatalf("attempt %d err = %v", i, err)
		}
	}
	if _, _, err := svc.Login(ctx, phone, "wrong-pass"); !errors.Is(err, domain.ErrAccountLocked) {
		t.Fatalf("attempt %d err = %v, want locked", domain.MaxFailedLogins, err)
	}
	if _, _, err := svc.Login(ctx, phone, password); !errors.Is(err, domain.ErrAccountLocked) {
		t.Fatalf("correct password on locked account err = %v", err)
	}
}

func TestLoginUnknownPhone(t *testing.T) {
	svc, _ := newTestService(t, &fakeWallet{})
	if _, _, err := svc.Login(context.Background(), "0999999999", password); !errors.Is(err, domain.ErrInvalidCredentials) {
		t.Fatalf("err = %v", err)
	}
}
