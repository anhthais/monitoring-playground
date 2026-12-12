package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"time"

	paymentv1 "paylens/gen/paylens/payment/v1"
	userv1 "paylens/gen/paylens/user/v1"
	walletv1 "paylens/gen/paylens/wallet/v1"
	"paylens/internal/gateway/adapter/prom"
	"paylens/internal/gateway/adapter/rest"
	"paylens/internal/platform/authjwt"
	"paylens/internal/platform/config"
	"paylens/internal/platform/grpcx"
	"paylens/internal/platform/httpx"
	"paylens/internal/platform/obs"
	"paylens/internal/platform/runner"
)

type settings struct {
	config.Common
	PaymentAddr      string        `env:"PAYMENT_ADDR,required,notEmpty"`
	UserAddr         string        `env:"USER_ADDR,required,notEmpty"`
	WalletAddr       string        `env:"WALLET_ADDR,required,notEmpty"`
	JWTPublicKeyPath string        `env:"JWT_PUBLIC_KEY_PATH,required,notEmpty"`
	AppKeyTTL        time.Duration `env:"APP_KEY_CACHE_TTL" envDefault:"60s"`
	RequestTimeout   time.Duration `env:"REQUEST_TIMEOUT" envDefault:"5s"`
}

func main() {
	if err := run(); err != nil {
		slog.Error("api-gateway exited", "err", err)
		os.Exit(1)
	}
}

func run() error {
	ctx := context.Background()
	cfg, err := config.Load[settings]()
	if err != nil {
		return err
	}
	tel, err := obs.Setup(ctx, cfg.Obs())
	if err != nil {
		return err
	}
	defer tel.Shutdown(context.Background()) //nolint:errcheck

	pubPEM, err := os.ReadFile(cfg.JWTPublicKeyPath)
	if err != nil {
		return err
	}
	verifier, err := authjwt.NewVerifier(pubPEM)
	if err != nil {
		return err
	}

	dialer := grpcx.NewDialer(tel)
	paymentConn, err := dialer.Dial(cfg.PaymentAddr)
	if err != nil {
		return err
	}
	defer paymentConn.Close()
	userConn, err := dialer.Dial(cfg.UserAddr)
	if err != nil {
		return err
	}
	defer userConn.Close()
	walletConn, err := dialer.Dial(cfg.WalletAddr)
	if err != nil {
		return err
	}
	defer walletConn.Close()

	engine, api := httpx.New(tel, cfg.ServiceName, nil)
	rest.Register(api, rest.Deps{
		Payment:        paymentv1.NewPaymentServiceClient(paymentConn),
		User:           userv1.NewUserServiceClient(userConn),
		Wallet:         walletv1.NewWalletServiceClient(walletConn),
		Verifier:       verifier,
		Metrics:        prom.New(tel.Registry),
		AppKeyTTL:      cfg.AppKeyTTL,
		RequestTimeout: cfg.RequestTimeout,
	})
	srv := &http.Server{Addr: cfg.HTTPAddr, Handler: engine, ReadHeaderTimeout: 5 * time.Second}

	return runner.Run(ctx, tel.Logger, runner.HTTP("http", srv))
}
