// Package mysql implements the wallet repository on MySQL.
package mysql

import (
	"context"
	"database/sql"
	"errors"

	"paylens/internal/platform/mysqlx"
	"paylens/internal/wallet/domain"
	"paylens/internal/wallet/usecase"
)

var _ usecase.Repository = (*Repository)(nil)

// Repository implements usecase.Repository.
type Repository struct {
	db *sql.DB
}

// NewRepository returns a Repository on db (database paylens_wallet).
func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

// OpenAccount inserts the account or returns the existing id.
func (r *Repository) OpenAccount(ctx context.Context, owner domain.Owner) (int64, error) {
	// LAST_INSERT_ID(id) makes the existing id come back on duplicates.
	res, err := r.db.ExecContext(ctx,
		`INSERT INTO accounts (owner_type, owner_id) VALUES (?, ?)
		 ON DUPLICATE KEY UPDATE id = LAST_INSERT_ID(id)`, owner.Type, owner.ID)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// Balance returns the owner's balance.
func (r *Repository) Balance(ctx context.Context, owner domain.Owner) (int64, error) {
	var b int64
	err := r.db.QueryRowContext(ctx,
		`SELECT balance FROM accounts WHERE owner_type = ? AND owner_id = ?`, owner.Type, owner.ID).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, domain.ErrAccountNotFound
	}
	return b, err
}

// Transactions returns the owner's latest ledger entries, newest first.
func (r *Repository) Transactions(ctx context.Context, owner domain.Owner, limit int) ([]domain.Transaction, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT t.id, t.type, t.ref, e.amount, t.created_at
		   FROM accounts a
		   JOIN ledger_entries e ON e.account_id = a.id
		   JOIN transfers t ON t.id = e.transfer_id
		  WHERE a.owner_type = ? AND a.owner_id = ?
		  ORDER BY e.id DESC
		  LIMIT ?`, owner.Type, owner.ID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Transaction
	for rows.Next() {
		var tr domain.Transaction
		if err := rows.Scan(&tr.TransferID, &tr.Type, &tr.Ref, &tr.Amount, &tr.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, tr)
	}
	return out, rows.Err()
}

// SumBalances returns the sum of every account balance.
func (r *Repository) SumBalances(ctx context.Context) (int64, error) {
	var sum int64
	err := r.db.QueryRowContext(ctx, `SELECT CAST(COALESCE(SUM(balance), 0) AS SIGNED) FROM accounts`).Scan(&sum)
	return sum, err
}

// InTx runs fn in one transaction and commits only if fn returns nil.
func (r *Repository) InTx(ctx context.Context, fn func(usecase.Tx) error) error {
	sqlTx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx{sqlTx}); err != nil {
		_ = sqlTx.Rollback()
		return err
	}
	return sqlTx.Commit()
}

type tx struct {
	tx *sql.Tx
}

func (t tx) AccountID(ctx context.Context, o domain.Owner) (int64, error) {
	var id int64
	err := t.tx.QueryRowContext(ctx,
		`SELECT id FROM accounts WHERE owner_type = ? AND owner_id = ?`, o.Type, o.ID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, domain.ErrAccountNotFound
	}
	return id, err
}

func (t tx) LockAccounts(ctx context.Context, a, b int64) (map[int64]domain.Account, error) {
	rows, err := t.tx.QueryContext(ctx,
		`SELECT id, owner_type, owner_id, balance FROM accounts WHERE id IN (?, ?) ORDER BY id FOR UPDATE`, a, b)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[int64]domain.Account, 2)
	for rows.Next() {
		var acc domain.Account
		if err := rows.Scan(&acc.ID, &acc.Owner.Type, &acc.Owner.ID, &acc.Balance); err != nil {
			return nil, err
		}
		out[acc.ID] = acc
	}
	return out, rows.Err()
}

func (t tx) FindTransfer(ctx context.Context, typ domain.TransferType, ref string) (domain.Transfer, bool, error) {
	tr := domain.Transfer{Type: typ, Ref: ref}
	err := t.tx.QueryRowContext(ctx,
		`SELECT id, from_account_id, to_account_id, amount FROM transfers WHERE type = ? AND ref = ?`, typ, ref).
		Scan(&tr.ID, &tr.FromID, &tr.ToID, &tr.Amount)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Transfer{}, false, nil
	}
	return tr, err == nil, err
}

func (t tx) SaveTransfer(ctx context.Context, tr domain.Transfer, entries []domain.Entry) (int64, error) {
	res, err := t.tx.ExecContext(ctx,
		`INSERT INTO transfers (type, ref, from_account_id, to_account_id, amount) VALUES (?, ?, ?, ?, ?)`,
		tr.Type, tr.Ref, tr.FromID, tr.ToID, tr.Amount)
	if mysqlx.IsDuplicateKey(err) {
		return 0, usecase.ErrDuplicateRef
	}
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	for _, e := range entries {
		if _, err := t.tx.ExecContext(ctx,
			`INSERT INTO ledger_entries (transfer_id, account_id, amount) VALUES (?, ?, ?)`, id, e.AccountID, e.Amount); err != nil {
			return 0, err
		}
		if _, err := t.tx.ExecContext(ctx,
			`UPDATE accounts SET balance = balance + ? WHERE id = ?`, e.Amount, e.AccountID); err != nil {
			return 0, err
		}
	}
	return id, nil
}
