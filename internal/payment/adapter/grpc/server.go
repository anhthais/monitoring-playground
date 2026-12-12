// Package grpc exposes the payment use cases as paymentv1.PaymentService.
package grpc

import (
	"context"
	"errors"
	"log/slog"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/types/known/timestamppb"

	paymentv1 "paylens/gen/paylens/payment/v1"
	"paylens/internal/payment/domain"
	"paylens/internal/payment/usecase"
	"paylens/internal/platform/apierr"
)

// Server implements paymentv1.PaymentServiceServer.
type Server struct {
	paymentv1.UnimplementedPaymentServiceServer
	svc *usecase.Service
	log *slog.Logger
}

// NewServer returns a Server backed by svc.
func NewServer(svc *usecase.Service, log *slog.Logger) *Server {
	return &Server{svc: svc, log: log}
}

func (s *Server) GetApp(ctx context.Context, req *paymentv1.GetAppRequest) (*paymentv1.GetAppResponse, error) {
	a, err := s.svc.GetApp(ctx, req.GetAppId())
	if err != nil {
		return nil, s.toStatus(ctx, err)
	}
	return &paymentv1.GetAppResponse{App: &paymentv1.App{AppId: a.ID, Name: a.Name, Key1: a.Key1, Key2: a.Key2}}, nil
}

func (s *Server) CreateOrder(ctx context.Context, req *paymentv1.CreateOrderRequest) (*paymentv1.CreateOrderResponse, error) {
	o, dup, err := s.svc.CreateOrder(ctx, usecase.CreateOrderInput{
		AppID: req.GetAppId(), AppTransID: req.GetAppTransId(), AppUser: req.GetAppUser(),
		Amount: req.GetAmount(), Description: req.GetDescription(), CallbackURL: req.GetCallbackUrl(),
	})
	if err != nil {
		return nil, s.toStatus(ctx, err)
	}
	return &paymentv1.CreateOrderResponse{Order: toProto(o), Duplicate: dup}, nil
}

func (s *Server) PayOrder(ctx context.Context, req *paymentv1.PayOrderRequest) (*paymentv1.PayOrderResponse, error) {
	o, err := s.svc.PayOrder(ctx, req.GetOrderToken(), req.GetUserId())
	if err != nil {
		return nil, s.toStatus(ctx, err)
	}
	return &paymentv1.PayOrderResponse{Order: toProto(o)}, nil
}

func (s *Server) QueryOrder(ctx context.Context, req *paymentv1.QueryOrderRequest) (*paymentv1.QueryOrderResponse, error) {
	o, err := s.svc.QueryOrder(ctx, req.GetAppId(), req.GetAppTransId())
	if err != nil {
		return nil, s.toStatus(ctx, err)
	}
	return &paymentv1.QueryOrderResponse{Order: toProto(o)}, nil
}

var statusToProto = map[domain.Status]paymentv1.OrderStatus{
	domain.StatusPending:   paymentv1.OrderStatus_ORDER_STATUS_PENDING,
	domain.StatusSucceeded: paymentv1.OrderStatus_ORDER_STATUS_SUCCEEDED,
	domain.StatusFailed:    paymentv1.OrderStatus_ORDER_STATUS_FAILED,
}

func toProto(o domain.Order) *paymentv1.Order {
	return &paymentv1.Order{
		OrderToken: o.Token, AppId: o.AppID, AppTransId: o.AppTransID, AppUser: o.AppUser,
		Amount: o.Amount, Description: o.Description, CallbackUrl: o.CallbackURL,
		Status: statusToProto[o.Status], FailReason: o.FailReason, PaidByUserId: o.PaidByUserID,
		CreatedAt: timestamppb.New(o.CreatedAt), UpdatedAt: timestamppb.New(o.UpdatedAt),
	}
}

func (s *Server) toStatus(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, domain.ErrInvalidArgument):
		return apierr.New(codes.InvalidArgument, apierr.InvalidArgument, err.Error())
	case errors.Is(err, domain.ErrAppNotFound):
		return apierr.New(codes.NotFound, apierr.AppNotFound, err.Error())
	case errors.Is(err, domain.ErrOrderNotFound):
		return apierr.New(codes.NotFound, apierr.OrderNotFound, err.Error())
	case errors.Is(err, domain.ErrOrderFinalized):
		return apierr.New(codes.FailedPrecondition, apierr.OrderFinalized, err.Error())
	case errors.Is(err, domain.ErrInsufficientFunds):
		return apierr.New(codes.FailedPrecondition, apierr.InsufficientFunds, err.Error())
	default:
		return apierr.Unexpected(ctx, s.log, err)
	}
}
