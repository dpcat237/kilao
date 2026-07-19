// Package config loads and validates api-gateway runtime configuration.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/kelseyhightower/envconfig"
)

// Settings holds validated api-gateway configuration sourced from APP_* env vars.
type Settings struct {
	Server struct {
		Port int
	} `split_words:"true"`
	OTEL struct {
		Endpoint string
	}
	OrderSvc struct {
		Addr string
	} `split_words:"true"`
	// Resilience bounds each downstream order call (timeout + retry + breaker).
	Resilience struct {
		Timeout          time.Duration
		Retries          int
		BackoffBase      time.Duration `split_words:"true"`
		BreakerThreshold uint32        `split_words:"true"`
		BreakerTimeout   time.Duration `split_words:"true"`
	}
	// DownstreamToken is a demo credential materialised by ESO (R5), consumed via
	// secretKeyRef. It is a secret and must never be logged.
	DownstreamToken string `split_words:"true"`
	// RateLimit bounds inbound request throughput with a single global
	// token-bucket limiter (R6): RPS is the sustained rate, Burst the bucket
	// depth. Env: APP_RATE_LIMIT_RPS / APP_RATE_LIMIT_BURST.
	RateLimit struct {
		RPS   float64
		Burst int
	} `split_words:"true"`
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
	if s.OrderSvc.Addr == "" {
		return errors.New("APP_ORDER_SVC_ADDR is required")
	}
	if s.Resilience.Timeout <= 0 {
		return errors.New("APP_RESILIENCE_TIMEOUT must be a positive duration")
	}
	if s.Resilience.Retries < 0 {
		return errors.New("APP_RESILIENCE_RETRIES must not be negative")
	}
	if s.Resilience.BackoffBase <= 0 {
		return errors.New("APP_RESILIENCE_BACKOFF_BASE must be a positive duration")
	}
	if s.Resilience.BreakerThreshold == 0 {
		return errors.New("APP_RESILIENCE_BREAKER_THRESHOLD must be positive")
	}
	if s.Resilience.BreakerTimeout <= 0 {
		return errors.New("APP_RESILIENCE_BREAKER_TIMEOUT must be a positive duration")
	}
	if s.RateLimit.RPS <= 0 {
		return errors.New("APP_RATE_LIMIT_RPS must be a positive rate")
	}
	if s.RateLimit.Burst <= 0 {
		return errors.New("APP_RATE_LIMIT_BURST must be a positive integer")
	}
	// DownstreamToken is demo config: absence is tolerated but warned (the ESO
	// Secret may not have materialised yet). Its value is never logged.
	if s.DownstreamToken == "" {
		slog.Warn("APP_DOWNSTREAM_TOKEN is empty; ESO-materialised secret not yet present")
	}
	return nil
}
