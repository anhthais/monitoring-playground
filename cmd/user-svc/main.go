package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"time"

	userv1 "paylens/gen/paylens/user/v1"
	walletv1 "paylens/gen/paylens/wallet/v1"
	"paylens/internal/platform/authjwt"
	"paylens/internal/platform/config"
	"paylens/internal/platform/grpcx"
	"paylens/internal/platform/mysqlx"
	"paylens/internal/platform/obs"
	"paylens/internal/platform/runner"
	usergrpc "paylens/internal/user/adapter/grpc"
	usermysql "paylens/internal/user/adapter/mysql"
	"paylens/internal/user/adapter/prom"
	"paylens/internal/user/adapter/walletclient"
	"paylens/internal/user/usecase"
)

type settings struct {
	config.Common
	GRPCAddr          string        `env:"GRPC_ADDR" envDefault:":9090"`
	MySQLDSN          string        `env:"MYSQL_DSN,required,notEmpty"`
	WalletAddr        string        `env:"WALLET_ADDR,required,notEmpty"`
	JWTPrivateKeyPath string        `env:"JWT_PRIVATE_KEY_PATH,required,notEmpty"`
	JWTTTL            time.Duration `env:"JWT_TTL" envDefault:"15m"`
	BcryptCost        int           `env:"BCRYPT_COST" envDefault:"10"`
}

func main() {
	if err := run(); err != nil {
		slog.Error("user-svc exited", "err", err)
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

	keyPEM, err := os.ReadFile(cfg.JWTPrivateKeyPath)
	if err != nil {
		return err
	}
	issuer, err := authjwt.NewIssuer(keyPEM, cfg.JWTTTL)
	if err != nil {
		return err
	}
	db, err := mysqlx.Open(ctx, cfg.MySQLDSN, "user", tel.Registry)
	if err != nil {
		return err
	}
	defer db.Close()
	walletConn, err := grpcx.NewDialer(tel).Dial(cfg.WalletAddr)
	if err != nil {
		return err
	}
	defer walletConn.Close()

	svc, err := usecase.NewService(usermysql.NewRepository(db), walletclient.New(walletv1.NewWalletServiceClient(walletConn)),
		issuer, prom.New(tel.Registry), cfg.BcryptCost)
	if err != nil {
		return err
	}
	gs := grpcx.NewServer(tel)
	userv1.RegisterUserServiceServer(gs, usergrpc.NewServer(svc, tel.Logger))
	admin := &http.Server{Addr: cfg.HTTPAddr, Handler: obs.AdminHandler(tel, db.PingContext), ReadHeaderTimeout: 5 * time.Second}

	return runner.Run(ctx, tel.Logger, runner.GRPC("grpc", cfg.GRPCAddr, gs), runner.HTTP("admin", admin))
}
