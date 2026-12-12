// Package mysql implements the payment repository on MySQL.
package mysql

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"paylens/internal/payment/domain"
	"paylens/internal/payment/usecase"
	"paylens/internal/platform/mysqlx"
)

var _ usecase.Repository = (*Repository)(nil)

// Repository implements usecase.Repository.
type Repository struct {
	db *sql.DB
}

// NewRepository returns a Repository on db (database paylens_payment).
func NewRepository(db *sql.DB) *Repository { return &Repository{db: db} }

const orderColumns = `order_token, app_id, app_trans_id, app_user, amount, description, callback_url,
	status, fail_reason, paid_by_user_id, created_at, updated_at`

// GetApp returns the app with its keys.
func (r *Repository) GetApp(ctx context.Context, appID string) (domain.App, error) {
	var a domain.App
	err := r.db.QueryRowContext(ctx, `SELECT app_id, name, key1, key2 FROM apps WHERE app_id = ?`, appID).
		Scan(&a.ID, &a.Name, &a.Key1, &a.Key2)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.App{}, domain.ErrAppNotFound
	}
	return a, err
}

// InsertOrder stores a new order.
func (r *Repository) InsertOrder(ctx context.Context, o domain.Order) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO orders (order_token, app_id, app_trans_id, app_user, amount, description, callback_url,
		                     status, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		o.Token, o.AppID, o.AppTransID, o.AppUser, o.Amount, o.Description, o.CallbackURL,
		o.Status, o.CreatedAt, o.UpdatedAt)
	if mysqlx.IsDuplicateKey(err) {
		return usecase.ErrDuplicateOrder
	}
	return err
}

// OrderByAppTrans returns the order for the merchant's app_trans_id.
func (r *Repository) OrderByAppTrans(ctx context.Context, appID, appTransID string) (domain.Order, error) {
	return scanOrder(r.db.QueryRowContext(ctx,
		`SELECT `+orderColumns+` FROM orders WHERE app_id = ? AND app_trans_id = ?`, appID, appTransID))
}

// OrderByToken returns the order with token.
func (r *Repository) OrderByToken(ctx context.Context, token string) (domain.Order, error) {
	return scanOrder(r.db.QueryRowContext(ctx, `SELECT `+orderColumns+` FROM orders WHERE order_token = ?`, token))
}

func scanOrder(row *sql.Row) (domain.Order, error) {
	var o domain.Order
	err := row.Scan(&o.Token, &o.AppID, &o.AppTransID, &o.AppUser, &o.Amount, &o.Description, &o.CallbackURL,
		&o.Status, &o.FailReason, &o.PaidByUserID, &o.CreatedAt, &o.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Order{}, domain.ErrOrderNotFound
	}
	return o, err
}

// FinalizeOrder updates only a still-PENDING order.
func (r *Repository) FinalizeOrder(ctx context.Context, token string, status domain.Status, failReason, userID string, at time.Time) (bool, error) {
	res, err := r.db.ExecContext(ctx,
		`UPDATE orders SET status = ?, fail_reason = ?, paid_by_user_id = ?, updated_at = ?
		  WHERE order_token = ? AND status = ?`,
		status, failReason, userID, at, token, domain.StatusPending)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}
