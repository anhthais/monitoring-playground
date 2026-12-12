// Package grpc exposes the wallet use cases as walletv1.WalletService.
package grpc

import (
	"context"
	"errors"
	"log/slog"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/types/known/timestamppb"

	walletv1 "paylens/gen/paylens/wallet/v1"
	"paylens/internal/platform/apierr"
	"paylens/internal/wallet/domain"
	"paylens/internal/wallet/usecase"
)

// Server implements walletv1.WalletServiceServer.
type Server struct {
	walletv1.UnimplementedWalletServiceServer
	svc *usecase.Service
	log *slog.Logger
}

// NewServer returns a Server backed by svc.
func NewServer(svc *usecase.Service, log *slog.Logger) *Server {
	return &Server{svc: svc, log: log}
}

// SYSTEM accounts are seeded, never opened over the API.
var ownerTypes = map[walletv1.OwnerType]domain.OwnerType{
	walletv1.OwnerType_OWNER_TYPE_USER:     domain.OwnerUser,
	walletv1.OwnerType_OWNER_TYPE_MERCHANT: domain.OwnerMerchant,
}

func (s *Server) OpenAccount(ctx context.Context, req *walletv1.OpenAccountRequest) (*walletv1.OpenAccountResponse, error) {
	t, ok := ownerTypes[req.GetOwnerType()]
	if !ok {
		return nil, s.toStatus(ctx, domain.ErrInvalidArgument)
	}
	id, err := s.svc.OpenAccount(ctx, domain.Owner{Type: t, ID: req.GetOwnerId()})
	if err != nil {
		return nil, s.toStatus(ctx, err)
	}
	return &walletv1.OpenAccountResponse{AccountId: id}, nil
}

func (s *Server) Topup(ctx context.Context, req *walletv1.TopupRequest) (*walletv1.TopupResponse, error) {
	r, err := s.svc.Topup(ctx, req.GetUserId(), req.GetAmount(), req.GetRef())
	if err != nil {
		return nil, s.toStatus(ctx, err)
	}
	return &walletv1.TopupResponse{TransferId: r.TransferID, Balance: r.Balance}, nil
}

func (s *Server) Pay(ctx context.Context, req *walletv1.PayRequest) (*walletv1.PayResponse, error) {
	r, err := s.svc.Pay(ctx, req.GetUserId(), req.GetAppId(), req.GetAmount(), req.GetRef())
	if err != nil {
		return nil, s.toStatus(ctx, err)
	}
	return &walletv1.PayResponse{TransferId: r.TransferID, Balance: r.Balance}, nil
}

func (s *Server) GetBalance(ctx context.Context, req *walletv1.GetBalanceRequest) (*walletv1.GetBalanceResponse, error) {
	b, err := s.svc.GetBalance(ctx, req.GetUserId())
	if err != nil {
		return nil, s.toStatus(ctx, err)
	}
	return &walletv1.GetBalanceResponse{Balance: b, Currency: "VND"}, nil
}

func (s *Server) ListTransactions(ctx context.Context, req *walletv1.ListTransactionsRequest) (*walletv1.ListTransactionsResponse, error) {
	txs, err := s.svc.ListTransactions(ctx, req.GetUserId(), int(req.GetLimit()))
	if err != nil {
		return nil, s.toStatus(ctx, err)
	}
	out := make([]*walletv1.Transaction, 0, len(txs))
	for _, t := range txs {
		out = append(out, &walletv1.Transaction{
			TransferId: t.TransferID,
			Type:       string(t.Type),
			Ref:        t.Ref,
			Amount:     t.Amount,
			CreatedAt:  timestamppb.New(t.CreatedAt),
		})
	}
	return &walletv1.ListTransactionsResponse{Transactions: out}, nil
}

func (s *Server) toStatus(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, domain.ErrInvalidArgument):
		return apierr.New(codes.InvalidArgument, apierr.InvalidArgument, err.Error())
	case errors.Is(err, domain.ErrInsufficientFunds):
		return apierr.New(codes.FailedPrecondition, apierr.InsufficientFunds, err.Error())
	case errors.Is(err, domain.ErrAccountNotFound):
		return apierr.New(codes.NotFound, apierr.AccountNotFound, err.Error())
	case errors.Is(err, domain.ErrRefConflict):
		return apierr.New(codes.AlreadyExists, apierr.RefConflict, err.Error())
	default:
		return apierr.Unexpected(ctx, s.log, err)
	}
}
