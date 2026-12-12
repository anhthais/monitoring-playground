// Package mysql implements the user repository on MySQL.
package mysql

import (
	"context"
	"database/sql"
	"errors"

	"paylens/internal/platform/mysqlx"
	"paylens/internal/user/domain"
	"paylens/internal/user/usecase"
)

var _ usecase.Repository = (*Repository)(nil)

// Repository implements usecase.Repository.
type Repository struct {
	db *sql.DB
}

// NewRepository returns a Repository on db (database paylens_user).
func NewRepository(db *sql.DB) *Repository { return &Repository{db: db} }

const userColumns = `id, phone, name, password_hash, status, failed_logins, created_at`

// CreateWith keeps the user row uncommitted while afterInsert (opening the
// wallet over gRPC) runs, so a wallet failure leaves no orphan user.
func (r *Repository) CreateWith(ctx context.Context, u domain.User, afterInsert func(context.Context) error) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after Commit

	_, err = tx.ExecContext(ctx,
		`INSERT INTO users (id, phone, name, password_hash, status, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		u.ID, u.Phone, u.Name, u.PasswordHash, u.Status, u.CreatedAt)
	if mysqlx.IsDuplicateKey(err) {
		return domain.ErrPhoneTaken
	}
	if err != nil {
		return err
	}
	if err := afterInsert(ctx); err != nil {
		return err
	}
	return tx.Commit()
}

// ByPhone returns the user registered with phone.
func (r *Repository) ByPhone(ctx context.Context, phone string) (domain.User, error) {
	return scanUser(r.db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE phone = ?`, phone))
}

// ByID returns the user with id.
func (r *Repository) ByID(ctx context.Context, id string) (domain.User, error) {
	return scanUser(r.db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE id = ?`, id))
}

func scanUser(row *sql.Row) (domain.User, error) {
	var u domain.User
	err := row.Scan(&u.ID, &u.Phone, &u.Name, &u.PasswordHash, &u.Status, &u.FailedLogins, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.User{}, domain.ErrNotFound
	}
	return u, err
}

// RecordLoginFailure increments the counter and locks at max.
func (r *Repository) RecordLoginFailure(ctx context.Context, id string, max int) (string, error) {
	// MySQL applies SET assignments left to right, so the IF sees the
	// already-incremented counter.
	if _, err := r.db.ExecContext(ctx,
		`UPDATE users SET failed_logins = failed_logins + 1,
		                  status = IF(failed_logins >= ?, ?, status)
		  WHERE id = ?`, max, domain.StatusLocked, id); err != nil {
		return "", err
	}
	var status string
	err := r.db.QueryRowContext(ctx, `SELECT status FROM users WHERE id = ?`, id).Scan(&status)
	return status, err
}

// ResetLoginFailures sets the failure counter back to 0.
func (r *Repository) ResetLoginFailures(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE users SET failed_logins = 0 WHERE id = ?`, id)
	return err
}
