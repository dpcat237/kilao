// Package config loads and validates order-svc runtime configuration.
package config

import (
	"errors"
	"fmt"
	"time"

	"github.com/kelseyhightower/envconfig"
)

// Settings holds validated order-svc configuration sourced from APP_* env vars.
type Settings struct {
	Server struct {
		Port int
	} `split_words:"true"`
	OTEL struct {
		Endpoint string
	}
	PaymentSvc struct {
		Addr string
	} `split_words:"true"`
	NATS struct {
		URL string
	}
	JetStream struct {
		Stream   string
		Consumer string
	} `split_words:"true"`
	DB struct {
		// DSN is the full Postgres connection string; it is secret (carries
		// credentials) and must never be logged.
		DSN string
	}
	Redis struct {
		Addr string
	}
	Cache struct {
		TTL time.Duration
	} `split_words:"true"`
	// Outbox configures the transactional-outbox relay: how often it polls for
	// unsent rows and a fault toggle that suppresses publishing for the
	// resilience demo (restart with the fault off republishes the backlog).
	Outbox struct {
		PollInterval time.Duration `split_words:"true"`
		Fault        struct {
			Enabled bool
		}
	}
	// Fault injects a deterministic downstream failure for the resilience demo
	// (task 15, R6/R7). Disabled by default; toggled via env at demo time.
	Fault Fault
}

// Fault configures order-svc's injected-fault toggle. Mode is "error" (return
// codes.Unavailable before any side effect) or "hang" (sleep past the gateway
// timeout, honouring ctx).
type Fault struct {
	Enabled bool
	Mode    string
	Delay   time.Duration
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
	if s.PaymentSvc.Addr == "" {
		return errors.New("APP_PAYMENT_SVC_ADDR is required")
	}
	if s.NATS.URL == "" {
		return errors.New("APP_NATS_URL is required")
	}
	if s.JetStream.Stream == "" {
		return errors.New("APP_JET_STREAM_STREAM is required")
	}
	if s.JetStream.Consumer == "" {
		return errors.New("APP_JET_STREAM_CONSUMER is required")
	}
	if s.DB.DSN == "" {
		return errors.New("APP_DB_DSN is required")
	}
	if s.Redis.Addr == "" {
		return errors.New("APP_REDIS_ADDR is required")
	}
	if s.Cache.TTL <= 0 {
		return errors.New("APP_CACHE_TTL must be a positive duration")
	}
	if s.Outbox.PollInterval <= 0 {
		return errors.New("APP_OUTBOX_POLL_INTERVAL must be a positive duration")
	}
	if s.Fault.Enabled {
		switch s.Fault.Mode {
		case "error", "hang":
		default:
			return errors.New(`APP_FAULT_MODE must be "error" or "hang" when APP_FAULT_ENABLED is true`)
		}
	}
	return nil
}
