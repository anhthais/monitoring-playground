// Package config loads service settings from environment variables.
package config

import (
	"github.com/caarlos0/env/v11"

	"paylens/internal/platform/obs"
)

// Common is embedded in every service's settings struct.
type Common struct {
	ServiceName    string `env:"SERVICE_NAME,required,notEmpty"`
	ServiceVersion string `env:"SERVICE_VERSION" envDefault:"dev"`
	LogLevel       string `env:"LOG_LEVEL" envDefault:"info"`
	HTTPAddr       string `env:"HTTP_ADDR" envDefault:":8080"`
}

// Obs returns the telemetry settings.
func (c Common) Obs() obs.Config {
	return obs.Config{ServiceName: c.ServiceName, ServiceVersion: c.ServiceVersion, LogLevel: c.LogLevel}
}

// Load parses T from environment variables.
func Load[T any]() (T, error) {
	var cfg T
	err := env.Parse(&cfg)
	return cfg, err
}
