package domain

import (
	"errors"
	"testing"
)

func TestPlanTransfer(t *testing.T) {
	user := Account{ID: 10, Owner: Owner{OwnerUser, "u1"}, Balance: 50_000}
	merchant := Account{ID: 2, Owner: Owner{OwnerMerchant, "1001"}}
	bank := Account{ID: 1, Owner: Owner{OwnerSystem, BankClearing}, Balance: -1_000_000}

	tests := []struct {
		name     string
		from, to Account
		amount   int64
		wantErr  error
	}{
		{"user pays merchant", user, merchant, 30_000, nil},
		{"user pays whole balance", user, merchant, 50_000, nil},
		{"insufficient funds", user, merchant, 50_001, ErrInsufficientFunds},
		{"system may go negative", bank, user, 100_000, nil},
		{"zero amount", user, merchant, 0, ErrInvalidArgument},
		{"negative amount", user, merchant, -1, ErrInvalidArgument},
		{"same account", user, user, 1, ErrInvalidArgument},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entries, err := PlanTransfer(tt.from, tt.to, tt.amount)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if err != nil {
				return
			}
			var sum int64
			for _, e := range entries {
				sum += e.Amount
			}
			if len(entries) != 2 || sum != 0 {
				t.Fatalf("entries %v must be two legs summing to 0", entries)
			}
			if entries[0] != (Entry{tt.from.ID, -tt.amount}) || entries[1] != (Entry{tt.to.ID, tt.amount}) {
				t.Fatalf("unexpected entries %v", entries)
			}
		})
	}
}

func TestTransferMatchesIgnoresID(t *testing.T) {
	a := Transfer{ID: 1, Type: TransferTopup, Ref: "r", FromID: 1, ToID: 2, Amount: 5}
	b := a
	b.ID = 0
	if !a.Matches(b) {
		t.Fatal("same money movement must match")
	}
	b.Amount = 6
	if a.Matches(b) {
		t.Fatal("different amount must not match")
	}
}
