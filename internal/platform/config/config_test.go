package config

import (
	"testing"
	"time"
)

type sample struct {
	Common
	Timeout time.Duration `env:"TIMEOUT" envDefault:"5s"`
}

func TestLoad(t *testing.T) {
	t.Setenv("SERVICE_NAME", "wallet-svc")
	t.Setenv("TIMEOUT", "2s")
	cfg, err := Load[sample]()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ServiceName != "wallet-svc" || cfg.HTTPAddr != ":8080" || cfg.Timeout != 2*time.Second {
		t.Fatalf("unexpected config: %+v", cfg)
	}
}

func TestLoadRequiresServiceName(t *testing.T) {
	t.Setenv("SERVICE_NAME", "")
	if _, err := Load[sample](); err == nil {
		t.Fatal("expected error when SERVICE_NAME is empty")
	}
}
