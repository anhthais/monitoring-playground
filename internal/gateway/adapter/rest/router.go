// Package rest is the public HTTP API: merchant routes authenticated by MAC
// (key1) and app routes authenticated by JWT. It authenticates, translates
// to gRPC and maps results to return_code / sub_return_code.
package rest

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"

	paymentv1 "paylens/gen/paylens/payment/v1"
	userv1 "paylens/gen/paylens/user/v1"
	walletv1 "paylens/gen/paylens/wallet/v1"
	"paylens/internal/platform/authjwt"
)

// Metrics records authentication failures.
type Metrics interface {
	MACFailed(appID string)
	JWTFailed(reason string)
}

// Deps are the upstream clients and settings the routes need.
type Deps struct {
	Payment        paymentv1.PaymentServiceClient
	User           userv1.UserServiceClient
	Wallet         walletv1.WalletServiceClient
	Verifier       *authjwt.Verifier
	Metrics        Metrics
	AppKeyTTL      time.Duration
	RequestTimeout time.Duration
}

type handler struct {
	payment  paymentv1.PaymentServiceClient
	user     userv1.UserServiceClient
	wallet   walletv1.WalletServiceClient
	verifier *authjwt.Verifier
	metrics  Metrics
	keys     *appKeys
}

// Register mounts the merchant and app routes on r.
func Register(r *gin.RouterGroup, d Deps) {
	h := &handler{
		payment: d.Payment, user: d.User, wallet: d.Wallet,
		verifier: d.Verifier, metrics: d.Metrics, keys: newAppKeys(d.Payment, d.AppKeyTTL),
	}
	r.Use(withTimeout(d.RequestTimeout))

	merchant := r.Group("/merchant/v2")
	merchant.POST("/orders", h.createOrder)
	merchant.POST("/orders/query", h.queryOrder)

	app := r.Group("/app/v1")
	app.POST("/auth/register", h.register)
	app.POST("/auth/login", h.login)

	authed := app.Group("", h.requireUser)
	authed.GET("/me", h.me)
	authed.GET("/me/balance", h.balance)
	authed.GET("/me/transactions", h.transactions)
	authed.POST("/topup", h.topup)
	authed.POST("/orders/:order_token/pay", h.payOrder)
}

// withTimeout bounds every upstream call made while serving the request.
func withTimeout(d time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), d)
		defer cancel()
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}
}
