// Package grpc exposes the user use cases as userv1.UserService.
package grpc

import (
	"context"
	"errors"
	"log/slog"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/types/known/timestamppb"

	userv1 "paylens/gen/paylens/user/v1"
	"paylens/internal/platform/apierr"
	"paylens/internal/user/domain"
	"paylens/internal/user/usecase"
)

// Server implements userv1.UserServiceServer.
type Server struct {
	userv1.UnimplementedUserServiceServer
	svc *usecase.Service
	log *slog.Logger
}

// NewServer returns a Server backed by svc.
func NewServer(svc *usecase.Service, log *slog.Logger) *Server {
	return &Server{svc: svc, log: log}
}

func (s *Server) Register(ctx context.Context, req *userv1.RegisterRequest) (*userv1.RegisterResponse, error) {
	u, err := s.svc.Register(ctx, req.GetPhone(), req.GetName(), req.GetPassword())
	if err != nil {
		return nil, s.toStatus(ctx, err)
	}
	return &userv1.RegisterResponse{User: toProto(u)}, nil
}

func (s *Server) Login(ctx context.Context, req *userv1.LoginRequest) (*userv1.LoginResponse, error) {
	tok, exp, err := s.svc.Login(ctx, req.GetPhone(), req.GetPassword())
	if err != nil {
		return nil, s.toStatus(ctx, err)
	}
	return &userv1.LoginResponse{AccessToken: tok, ExpiresAt: timestamppb.New(exp)}, nil
}

func (s *Server) GetUser(ctx context.Context, req *userv1.GetUserRequest) (*userv1.GetUserResponse, error) {
	u, err := s.svc.Get(ctx, req.GetId())
	if err != nil {
		return nil, s.toStatus(ctx, err)
	}
	return &userv1.GetUserResponse{User: toProto(u)}, nil
}

func toProto(u domain.User) *userv1.User {
	return &userv1.User{Id: u.ID, Phone: u.Phone, Name: u.Name, Status: u.Status, CreatedAt: timestamppb.New(u.CreatedAt)}
}

func (s *Server) toStatus(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, domain.ErrInvalidArgument):
		return apierr.New(codes.InvalidArgument, apierr.InvalidArgument, err.Error())
	case errors.Is(err, domain.ErrPhoneTaken):
		return apierr.New(codes.AlreadyExists, apierr.PhoneTaken, err.Error())
	case errors.Is(err, domain.ErrInvalidCredentials):
		return apierr.New(codes.Unauthenticated, apierr.InvalidCredentials, err.Error())
	case errors.Is(err, domain.ErrAccountLocked):
		return apierr.New(codes.PermissionDenied, apierr.AccountLocked, err.Error())
	case errors.Is(err, domain.ErrNotFound):
		return apierr.New(codes.NotFound, apierr.UserNotFound, err.Error())
	default:
		return apierr.Unexpected(ctx, s.log, err)
	}
}
