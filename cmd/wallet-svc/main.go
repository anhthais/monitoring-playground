package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"time"

	walletv1 "paylens/gen/paylens/wallet/v1"
	"paylens/internal/platform/config"
	"paylens/internal/platform/grpcx"
	"paylens/internal/platform/mysqlx"
	"paylens/internal/platform/obs"
	"paylens/internal/platform/runner"
	walletgrpc "paylens/internal/wallet/adapter/grpc"
	walletmysql "paylens/internal/wallet/adapter/mysql"
	"paylens/internal/wallet/adapter/prom"
	"paylens/internal/wallet/usecase"
)

type settings struct {
	config.Common
	GRPCAddr            string        `env:"GRPC_ADDR" envDefault:":9090"`
	MySQLDSN            string        `env:"MYSQL_DSN,required,notEmpty"`
	LedgerCheckInterval time.Duration `env:"LEDGER_CHECK_INTERVAL" envDefault:"30s"`
}

func main() {
	if err := run(); err != nil {
		slog.Error("wallet-svc exited", "err", err)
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

	db, err := mysqlx.Open(ctx, cfg.MySQLDSN, "wallet", tel.Registry)
	if err != nil {
		return err
	}
	defer db.Close()

	svc := usecase.NewService(walletmysql.NewRepository(db), prom.New(tel.Registry))
	gs := grpcx.NewServer(tel)
	walletv1.RegisterWalletServiceServer(gs, walletgrpc.NewServer(svc, tel.Logger))
	admin := &http.Server{Addr: cfg.HTTPAddr, Handler: obs.AdminHandler(tel, db.PingContext), ReadHeaderTimeout: 5 * time.Second}

	return runner.Run(ctx, tel.Logger,
		runner.GRPC("grpc", cfg.GRPCAddr, gs),
		runner.HTTP("admin", admin),
		runner.Every("ledger-check", cfg.LedgerCheckInterval, func(ctx context.Context) {
			if err := svc.CheckLedger(ctx); err != nil {
				tel.Logger.ErrorContext(ctx, "ledger check failed", "err", err)
			}
		}),
	)
}
