package rest

import (
	"github.com/gin-gonic/gin"

	paymentv1 "paylens/gen/paylens/payment/v1"
	"paylens/internal/platform/sign"
)

type createOrderRequest struct {
	AppID       string `json:"app_id" binding:"required"`
	AppTransID  string `json:"app_trans_id" binding:"required"`
	AppUser     string `json:"app_user" binding:"required"`
	Amount      int64  `json:"amount" binding:"required,gt=0"`
	Description string `json:"description"`
	CallbackURL string `json:"callback_url" binding:"omitempty,url"`
	MAC         string `json:"mac" binding:"required"`
}

func (h *handler) createOrder(c *gin.Context) {
	var req createOrderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeOutcome(c, outcomeInvalidArgument)
		return
	}
	fields := sign.CreateOrderFields(req.AppID, req.AppTransID, req.AppUser, req.Amount, req.Description)
	if !h.verifyMAC(c, req.AppID, req.MAC, fields) {
		return
	}
	resp, err := h.payment.CreateOrder(c.Request.Context(), &paymentv1.CreateOrderRequest{
		AppId: req.AppID, AppTransId: req.AppTransID, AppUser: req.AppUser,
		Amount: req.Amount, Description: req.Description, CallbackUrl: req.CallbackURL,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	sub := subSuccess
	if resp.GetDuplicate() {
		sub = subDuplicate
	}
	writeOK(c, sub, toOrderView(resp.GetOrder()))
}

type queryOrderRequest struct {
	AppID      string `json:"app_id" binding:"required"`
	AppTransID string `json:"app_trans_id" binding:"required"`
	MAC        string `json:"mac" binding:"required"`
}

func (h *handler) queryOrder(c *gin.Context) {
	var req queryOrderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeOutcome(c, outcomeInvalidArgument)
		return
	}
	if !h.verifyMAC(c, req.AppID, req.MAC, sign.QueryOrderFields(req.AppID, req.AppTransID)) {
		return
	}
	resp, err := h.payment.QueryOrder(c.Request.Context(), &paymentv1.QueryOrderRequest{
		AppId: req.AppID, AppTransId: req.AppTransID,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	writeOK(c, subSuccess, toOrderView(resp.GetOrder()))
}
