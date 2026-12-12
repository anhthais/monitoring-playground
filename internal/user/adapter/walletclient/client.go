// Package walletclient calls wallet-svc for user-svc.
package walletclient

import (
	"context"

	walletv1 "paylens/gen/paylens/wallet/v1"
)

// Client implements usecase.WalletClient.
type Client struct {
	c walletv1.WalletServiceClient
}

// New returns a Client over c.
func New(c walletv1.WalletServiceClient) *Client { return &Client{c: c} }

// OpenUserAccount opens the user's wallet account; it is idempotent.
func (w *Client) OpenUserAccount(ctx context.Context, userID string) error {
	_, err := w.c.OpenAccount(ctx, &walletv1.OpenAccountRequest{
		OwnerType: walletv1.OwnerType_OWNER_TYPE_USER,
		OwnerId:   userID,
	})
	return err
}
