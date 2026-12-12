package rest

import (
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	paymentv1 "paylens/gen/paylens/payment/v1"
	userv1 "paylens/gen/paylens/user/v1"
	walletv1 "paylens/gen/paylens/wallet/v1"
)

type userView struct {
	ID        string    `json:"id"`
	Phone     string    `json:"phone"`
	Name      string    `json:"name"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

func toUserView(u *userv1.User) userView {
	return userView{ID: u.GetId(), Phone: u.GetPhone(), Name: u.GetName(), Status: u.GetStatus(), CreatedAt: u.GetCreatedAt().AsTime()}
}

type registerRequest struct {
	Phone    string `json:"phone" binding:"required"`
	Name     string `json:"name" binding:"required"`
	Password string `json:"password" binding:"required"`
}

func (h *handler) register(c *gin.Context) {
	var req registerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeOutcome(c, outcomeInvalidArgument)
		return
	}
	resp, err := h.user.Register(c.Request.Context(), &userv1.RegisterRequest{Phone: req.Phone, Name: req.Name, Password: req.Password})
	if err != nil {
		writeError(c, err)
		return
	}
	writeOK(c, subSuccess, toUserView(resp.GetUser()))
}

type loginRequest struct {
	Phone    string `json:"phone" binding:"required"`
	Password string `json:"password" binding:"required"`
}

func (h *handler) login(c *gin.Context) {
	var req loginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeOutcome(c, outcomeInvalidArgument)
		return
	}
	resp, err := h.user.Login(c.Request.Context(), &userv1.LoginRequest{Phone: req.Phone, Password: req.Password})
	if err != nil {
		writeError(c, err)
		return
	}
	writeOK(c, subSuccess, gin.H{"access_token": resp.GetAccessToken(), "expires_at": resp.GetExpiresAt().AsTime()})
}

func (h *handler) me(c *gin.Context) {
	resp, err := h.user.GetUser(c.Request.Context(), &userv1.GetUserRequest{Id: c.GetString(userIDKey)})
	if err != nil {
		writeError(c, err)
		return
	}
	writeOK(c, subSuccess, toUserView(resp.GetUser()))
}

func (h *handler) balance(c *gin.Context) {
	resp, err := h.wallet.GetBalance(c.Request.Context(), &walletv1.GetBalanceRequest{UserId: c.GetString(userIDKey)})
	if err != nil {
		writeError(c, err)
		return
	}
	writeOK(c, subSuccess, gin.H{"balance": resp.GetBalance(), "currency": resp.GetCurrency()})
}

func (h *handler) transactions(c *gin.Context) {
	limit, _ := strconv.Atoi(c.Query("limit")) // 0 → server default
	resp, err := h.wallet.ListTransactions(c.Request.Context(), &walletv1.ListTransactionsRequest{
		UserId: c.GetString(userIDKey), Limit: int32(limit),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	out := make([]gin.H, 0, len(resp.GetTransactions()))
	for _, t := range resp.GetTransactions() {
		out = append(out, gin.H{"transfer_id": t.GetTransferId(), "type": t.GetType(), "ref": t.GetRef(),
			"amount": t.GetAmount(), "created_at": t.GetCreatedAt().AsTime()})
	}
	writeOK(c, subSuccess, gin.H{"transactions": out})
}

type topupRequest struct {
	Amount int64  `json:"amount" binding:"required,gt=0"`
	Ref    string `json:"ref" binding:"required,max=64"`
}

func (h *handler) topup(c *gin.Context) {
	var req topupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeOutcome(c, outcomeInvalidArgument)
		return
	}
	resp, err := h.wallet.Topup(c.Request.Context(), &walletv1.TopupRequest{
		UserId: c.GetString(userIDKey), Amount: req.Amount, Ref: req.Ref,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	writeOK(c, subSuccess, gin.H{"transfer_id": resp.GetTransferId(), "balance": resp.GetBalance()})
}

func (h *handler) payOrder(c *gin.Context) {
	resp, err := h.payment.PayOrder(c.Request.Context(), &paymentv1.PayOrderRequest{
		OrderToken: c.Param("order_token"), UserId: c.GetString(userIDKey),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	writeOK(c, subSuccess, toOrderView(resp.GetOrder()))
}
