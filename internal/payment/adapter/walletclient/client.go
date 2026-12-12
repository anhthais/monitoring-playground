// Package walletclient calls wallet-svc for payment-svc.
package walletclient

import (
	"context"

	walletv1 "paylens/gen/paylens/wallet/v1"
	"paylens/internal/payment/domain"
	"paylens/internal/platform/apierr"
)

// Client implements usecase.WalletClient.
type Client struct {
	c walletv1.WalletServiceClient
}

// New returns a Client over c.
func New(c walletv1.WalletServiceClient) *Client { return &Client{c: c} }

// Pay charges the user, translating wallet reasons into payment errors.
func (w *Client) Pay(ctx context.Context, userID, appID string, amount int64, ref string) error {
	_, err := w.c.Pay(ctx, &walletv1.PayRequest{UserId: userID, AppId: appID, Amount: amount, Ref: ref})
	switch apierr.ReasonOf(err) {
	case apierr.InsufficientFunds:
		return domain.ErrInsufficientFunds
	case apierr.RefConflict:
		// The order token was already charged with different parameters,
		// i.e. another user paid this order first.
		return domain.ErrOrderFinalized
	}
	return err
}
