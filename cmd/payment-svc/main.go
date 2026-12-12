package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"time"

	paymentv1 "paylens/gen/paylens/payment/v1"
	walletv1 "paylens/gen/paylens/wallet/v1"
	paymentgrpc "paylens/internal/payment/adapter/grpc"
	paymentmysql "paylens/internal/payment/adapter/mysql"
	"paylens/internal/payment/adapter/prom"
	"paylens/internal/payment/adapter/walletclient"
	"paylens/internal/payment/usecase"
	"paylens/internal/platform/config"
	"paylens/internal/platform/grpcx"
	"paylens/internal/platform/mysqlx"
	"paylens/internal/platform/obs"
	"paylens/internal/platform/runner"
)

type settings struct {
	config.Common
	GRPCAddr   string `env:"GRPC_ADDR" envDefault:":9090"`
	MySQLDSN   string `env:"MYSQL_DSN,required,notEmpty"`
	WalletAddr string `env:"WALLET_ADDR,required,notEmpty"`
}

func main() {
	if err := run(); err != nil {
		slog.Error("payment-svc exited", "err", err)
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

	db, err := mysqlx.Open(ctx, cfg.MySQLDSN, "payment", tel.Registry)
	if err != nil {
		return err
	}
	defer db.Close()
	walletConn, err := grpcx.NewDialer(tel).Dial(cfg.WalletAddr)
	if err != nil {
		return err
	}
	defer walletConn.Close()

	svc := usecase.NewService(paymentmysql.NewRepository(db),
		walletclient.New(walletv1.NewWalletServiceClient(walletConn)), prom.New(tel.Registry))
	gs := grpcx.NewServer(tel)
	paymentv1.RegisterPaymentServiceServer(gs, paymentgrpc.NewServer(svc, tel.Logger))
	admin := &http.Server{Addr: cfg.HTTPAddr, Handler: obs.AdminHandler(tel, db.PingContext), ReadHeaderTimeout: 5 * time.Second}

	return runner.Run(ctx, tel.Logger, runner.GRPC("grpc", cfg.GRPCAddr, gs), runner.HTTP("admin", admin))
}
