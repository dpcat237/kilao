// Package config loads and validates the order-receipt runtime configuration.
package config

import (
	"errors"
	"fmt"

	"github.com/kelseyhightower/envconfig"
)

// Settings holds validated order-receipt configuration sourced from APP_* env
// vars. Server.Port is set explicitly (APP_SERVER_PORT) to match the ksvc
// containerPort; Knative's injected PORT is not relied upon.
type Settings struct {
	Server struct {
		Port int
	} `split_words:"true"`
	OTEL struct {
		Endpoint string
	}
}

// Load reads configuration from APP_* environment variables and validates it.
func Load() (Settings, error) {
	var s Settings
	if err := envconfig.Process("app", &s); err != nil {
		return Settings{}, fmt.Errorf("processing env config: %w", err)
	}
	if err := s.validate(); err != nil {
		return Settings{}, fmt.Errorf("validating config: %w", err)
	}
	return s, nil
}

func (s Settings) validate() error {
	if s.Server.Port <= 0 {
		return errors.New("APP_SERVER_PORT must be a positive port number")
	}
	if s.OTEL.Endpoint == "" {
		return errors.New("APP_OTEL_ENDPOINT is required")
	}
	return nil
}
