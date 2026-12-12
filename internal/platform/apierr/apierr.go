// Package apierr carries a machine-readable reason across gRPC boundaries
// (google.rpc.ErrorInfo). Reasons are the contract between services and the
// gateway, which maps them to return_code / sub_return_code.
package apierr

import (
	"context"
	"errors"
	"log/slog"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const domain = "paylens"

// Reasons shared by all services.
const (
	InvalidArgument    = "INVALID_ARGUMENT"
	InsufficientFunds  = "INSUFFICIENT_FUNDS"
	AccountNotFound    = "ACCOUNT_NOT_FOUND"
	RefConflict        = "REF_CONFLICT"
	PhoneTaken         = "PHONE_TAKEN"
	InvalidCredentials = "INVALID_CREDENTIALS"
	AccountLocked      = "ACCOUNT_LOCKED"
	UserNotFound       = "USER_NOT_FOUND"
	AppNotFound        = "APP_NOT_FOUND"
	OrderNotFound      = "ORDER_NOT_FOUND"
	OrderFinalized     = "ORDER_FINALIZED"
)

// New returns a gRPC status error carrying reason.
func New(code codes.Code, reason, msg string) error {
	st := status.New(code, msg)
	withInfo, err := st.WithDetails(&errdetails.ErrorInfo{Reason: reason, Domain: domain})
	if err != nil {
		return st.Err()
	}
	return withInfo.Err()
}

// ReasonOf returns the paylens reason attached to err, or "" if there is none.
func ReasonOf(err error) string {
	st, ok := status.FromError(err)
	if !ok {
		return ""
	}
	for _, d := range st.Details() {
		if info, ok := d.(*errdetails.ErrorInfo); ok && info.GetDomain() == domain {
			return info.GetReason()
		}
	}
	return ""
}

// Unexpected converts an error with no domain meaning into a gRPC status.
// Outages and abandoned calls keep their code, unlogged, so callers and
// metrics can tell "down" from "bug"; everything else is logged and hidden
// behind Internal.
func Unexpected(ctx context.Context, log *slog.Logger, err error) error {
	switch code := status.Code(err); {
	case errors.Is(err, context.DeadlineExceeded):
		return status.Error(codes.DeadlineExceeded, "deadline exceeded")
	case errors.Is(err, context.Canceled):
		return status.Error(codes.Canceled, "canceled")
	case code == codes.Unavailable || code == codes.DeadlineExceeded || code == codes.Canceled:
		return status.Error(code, "dependency unavailable")
	}
	log.ErrorContext(ctx, "unexpected error", "err", err)
	return status.Error(codes.Internal, "internal error")
}
