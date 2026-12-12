// Package usecase implements user registration and login on top of the
// ports declared in ports.go.
package usecase

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"paylens/internal/user/domain"
)

// Login results, used as a bounded metric label.
const (
	LoginSuccess            = "success"
	LoginInvalidCredentials = "invalid_credentials"
	LoginLocked             = "locked"
	LoginError              = "error"
)

// Service runs user use cases.
type Service struct {
	repo       Repository
	wallet     WalletClient
	tokens     TokenIssuer
	metrics    Metrics
	bcryptCost int
	dummyHash  []byte
}

// NewService returns a Service hashing passwords at bcryptCost.
func NewService(repo Repository, wallet WalletClient, tokens TokenIssuer, m Metrics, bcryptCost int) (*Service, error) {
	dummy, err := bcrypt.GenerateFromPassword([]byte("paylens-dummy-password"), bcryptCost)
	if err != nil {
		return nil, err
	}
	return &Service{repo: repo, wallet: wallet, tokens: tokens, metrics: m, bcryptCost: bcryptCost, dummyHash: dummy}, nil
}

// Register creates the user and opens their wallet account atomically.
func (s *Service) Register(ctx context.Context, phone, name, password string) (domain.User, error) {
	name, err := domain.ValidateRegistration(phone, name, password)
	if err != nil {
		return domain.User{}, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), s.bcryptCost)
	if err != nil {
		return domain.User{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return domain.User{}, err
	}
	u := domain.User{
		ID: id.String(), Phone: phone, Name: name, PasswordHash: string(hash),
		Status: domain.StatusActive, CreatedAt: time.Now().UTC().Truncate(time.Millisecond),
	}
	err = s.repo.CreateWith(ctx, u, func(ctx context.Context) error {
		return s.wallet.OpenUserAccount(ctx, u.ID)
	})
	if err != nil {
		return domain.User{}, err
	}
	return u, nil
}

// Login checks the password and returns an access token. The account locks
// after domain.MaxFailedLogins consecutive failures.
func (s *Service) Login(ctx context.Context, phone, password string) (token string, expiresAt time.Time, err error) {
	defer func() { s.metrics.Login(loginResult(err)) }()

	u, err := s.repo.ByPhone(ctx, phone)
	if errors.Is(err, domain.ErrNotFound) {
		// Spend the same bcrypt time as a real check so response latency
		// does not reveal which phone numbers are registered.
		_ = bcrypt.CompareHashAndPassword(s.dummyHash, []byte(password))
		return "", time.Time{}, domain.ErrInvalidCredentials
	}
	if err != nil {
		return "", time.Time{}, err
	}
	if u.Status == domain.StatusLocked {
		return "", time.Time{}, domain.ErrAccountLocked
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) != nil {
		status, ferr := s.repo.RecordLoginFailure(ctx, u.ID, domain.MaxFailedLogins)
		if ferr != nil {
			return "", time.Time{}, ferr
		}
		if status == domain.StatusLocked {
			s.metrics.AccountLocked()
			return "", time.Time{}, domain.ErrAccountLocked
		}
		return "", time.Time{}, domain.ErrInvalidCredentials
	}
	if u.FailedLogins > 0 {
		if err := s.repo.ResetLoginFailures(ctx, u.ID); err != nil {
			return "", time.Time{}, err
		}
	}
	return s.tokens.Issue(u.ID)
}

// Get returns the user with id.
func (s *Service) Get(ctx context.Context, id string) (domain.User, error) {
	return s.repo.ByID(ctx, id)
}

func loginResult(err error) string {
	switch {
	case err == nil:
		return LoginSuccess
	case errors.Is(err, domain.ErrInvalidCredentials):
		return LoginInvalidCredentials
	case errors.Is(err, domain.ErrAccountLocked):
		return LoginLocked
	default:
		return LoginError
	}
}
