package rest

import (
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	paymentv1 "paylens/gen/paylens/payment/v1"
	"paylens/internal/platform/apierr"
)

// return_code: what happened to the business operation.
const (
	rcSuccess    = 1
	rcFail       = 2
	rcProcessing = 3 // outcome unknown; the merchant must query later
)

// sub_return_code: the detailed reason. Positive = accepted, negative = rejected.
const (
	subSuccess            = 1
	subDuplicate          = 2
	subInvalidArgument    = -2
	subInvalidMAC         = -3
	subAppNotFound        = -4
	subOrderNotFound      = -5
	subOrderFinalized     = -6
	subInsufficientFunds  = -7
	subUnauthenticated    = -8
	subInvalidCredentials = -9
	subAccountLocked      = -10
	subPhoneTaken         = -11
	subRefConflict        = -12
	subAccountNotFound    = -13
	subUserNotFound       = -14
	subSystemError        = -99
)

type outcome struct {
	httpStatus int
	rc, sub    int
	msg        string
}

var (
	outcomeInvalidArgument = outcome{http.StatusBadRequest, rcFail, subInvalidArgument, "invalid argument"}
	outcomeInvalidMAC      = outcome{http.StatusBadRequest, rcFail, subInvalidMAC, "invalid mac"}
	outcomeUnauthenticated = outcome{http.StatusUnauthorized, rcFail, subUnauthenticated, "missing or invalid access token"}
	outcomeSystemError     = outcome{http.StatusServiceUnavailable, rcProcessing, subSystemError, "system busy, query the result later"}
)

var outcomeByReason = map[string]outcome{
	apierr.InvalidArgument:    outcomeInvalidArgument,
	apierr.AppNotFound:        {http.StatusBadRequest, rcFail, subAppNotFound, "app not found"},
	apierr.OrderNotFound:      {http.StatusNotFound, rcFail, subOrderNotFound, "order not found"},
	apierr.OrderFinalized:     {http.StatusConflict, rcFail, subOrderFinalized, "order already finalized"},
	apierr.InsufficientFunds:  {http.StatusOK, rcFail, subInsufficientFunds, "insufficient funds"},
	apierr.InvalidCredentials: {http.StatusUnauthorized, rcFail, subInvalidCredentials, "invalid phone or password"},
	apierr.AccountLocked:      {http.StatusForbidden, rcFail, subAccountLocked, "account locked"},
	apierr.PhoneTaken:         {http.StatusConflict, rcFail, subPhoneTaken, "phone already registered"},
	apierr.RefConflict:        {http.StatusConflict, rcFail, subRefConflict, "ref reused with different parameters"},
	apierr.AccountNotFound:    {http.StatusNotFound, rcFail, subAccountNotFound, "wallet account not found"},
	apierr.UserNotFound:       {http.StatusNotFound, rcFail, subUserNotFound, "user not found"},
}

type envelopeBody struct {
	ReturnCode    int    `json:"return_code"`
	SubReturnCode int    `json:"sub_return_code"`
	ReturnMessage string `json:"return_message"`
	Data          any    `json:"data,omitempty"`
}

func writeOK(c *gin.Context, sub int, data any) {
	c.JSON(http.StatusOK, envelopeBody{rcSuccess, sub, "success", data})
}

func writeOutcome(c *gin.Context, o outcome) {
	c.JSON(o.httpStatus, envelopeBody{o.rc, o.sub, o.msg, nil})
}

// writeError maps an upstream gRPC error to the public envelope. Errors
// without a known reason are infrastructure trouble: logged, 503, rc=3.
func writeError(c *gin.Context, err error) {
	o, ok := outcomeByReason[apierr.ReasonOf(err)]
	if !ok {
		slog.ErrorContext(c.Request.Context(), "upstream call failed", "err", err, "route", c.FullPath())
		o = outcomeSystemError
	}
	writeOutcome(c, o)
}

type orderView struct {
	OrderToken  string    `json:"order_token"`
	AppID       string    `json:"app_id"`
	AppTransID  string    `json:"app_trans_id"`
	AppUser     string    `json:"app_user"`
	Amount      int64     `json:"amount"`
	Description string    `json:"description"`
	Status      string    `json:"status"`
	FailReason  string    `json:"fail_reason,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func toOrderView(o *paymentv1.Order) orderView {
	return orderView{
		OrderToken: o.GetOrderToken(), AppID: o.GetAppId(), AppTransID: o.GetAppTransId(), AppUser: o.GetAppUser(),
		Amount: o.GetAmount(), Description: o.GetDescription(),
		Status:     strings.TrimPrefix(o.GetStatus().String(), "ORDER_STATUS_"),
		FailReason: o.GetFailReason(),
		CreatedAt:  o.GetCreatedAt().AsTime(), UpdatedAt: o.GetUpdatedAt().AsTime(),
	}
}
