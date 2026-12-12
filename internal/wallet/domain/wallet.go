// Package domain holds the wallet's double-entry rules: every transfer writes
// two entries that sum to zero, so all balances together sum to zero.
package domain

import (
	"errors"
	"time"
)

// OwnerType says who owns an account.
type OwnerType string

const (
	OwnerUser     OwnerType = "USER"
	OwnerMerchant OwnerType = "MERCHANT"
	OwnerSystem   OwnerType = "SYSTEM"
)

// BankClearing is the SYSTEM account that funds topups.
const BankClearing = "bank_clearing"

// TransferType is the business reason for a transfer.
type TransferType string

const (
	TransferTopup   TransferType = "TOPUP"
	TransferPayment TransferType = "PAYMENT"
)

// Owner identifies an account by who owns it.
type Owner struct {
	Type OwnerType
	ID   string
}

// Account holds a balance in VND.
type Account struct {
	ID      int64
	Owner   Owner
	Balance int64
}

// Entry is one leg of a transfer.
type Entry struct {
	AccountID int64
	Amount    int64
}

// Transfer moves Amount between two accounts; (Type, Ref) is unique.
type Transfer struct {
	ID     int64
	Type   TransferType
	Ref    string
	FromID int64
	ToID   int64
	Amount int64
}

// Matches reports whether t and o move the same money, ignoring ids.
func (t Transfer) Matches(o Transfer) bool {
	return t.Type == o.Type && t.Ref == o.Ref && t.FromID == o.FromID && t.ToID == o.ToID && t.Amount == o.Amount
}

// Transaction is a transfer seen from one account.
type Transaction struct {
	TransferID int64
	Type       TransferType
	Ref        string
	Amount     int64 // signed: negative is money out
	CreatedAt  time.Time
}

var (
	ErrInvalidArgument   = errors.New("invalid argument")
	ErrInsufficientFunds = errors.New("insufficient funds")
	ErrAccountNotFound   = errors.New("account not found")
	ErrRefConflict       = errors.New("ref already used with different parameters")
)

// PlanTransfer returns the two entries moving amount between accounts.
// SYSTEM accounts may go negative: they mirror money held outside the wallet.
func PlanTransfer(from, to Account, amount int64) ([]Entry, error) {
	if amount <= 0 || from.ID == to.ID {
		return nil, ErrInvalidArgument
	}
	if from.Owner.Type != OwnerSystem && from.Balance < amount {
		return nil, ErrInsufficientFunds
	}
	return []Entry{{AccountID: from.ID, Amount: -amount}, {AccountID: to.ID, Amount: amount}}, nil
}
