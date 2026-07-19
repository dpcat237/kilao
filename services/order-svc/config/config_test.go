package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestLoad_ValidEnv_ResolvesAppVars(t *testing.T) {
	t.Setenv("APP_SERVER_PORT", "9091")
	t.Setenv("APP_OTEL_ENDPOINT", "collector:4317")
	t.Setenv("APP_PAYMENT_SVC_ADDR", "payment-svc:9092")
	t.Setenv("APP_NATS_URL", "nats://nats:4222")
	t.Setenv("APP_JET_STREAM_STREAM", "ORDERS")
	t.Setenv("APP_JET_STREAM_CONSUMER", "order-saga")
	t.Setenv("APP_DB_DSN", "postgres://user:pass@order-db:5432/orders")
	t.Setenv("APP_REDIS_ADDR", "redis:6379")
	t.Setenv("APP_CACHE_TTL", "5m")
	t.Setenv("APP_OUTBOX_POLL_INTERVAL", "2s")

	got, err := Load()

	require.NoError(t, err)
	require.Equal(t, 9091, got.Server.Port)
	require.Equal(t, "collector:4317", got.OTEL.Endpoint)
	require.Equal(t, "payment-svc:9092", got.PaymentSvc.Addr)
	require.Equal(t, "nats://nats:4222", got.NATS.URL)
	require.Equal(t, "ORDERS", got.JetStream.Stream)
	require.Equal(t, "order-saga", got.JetStream.Consumer)
	require.Equal(t, "postgres://user:pass@order-db:5432/orders", got.DB.DSN)
	require.Equal(t, "redis:6379", got.Redis.Addr)
	require.Equal(t, 5*time.Minute, got.Cache.TTL)
	require.Equal(t, 2*time.Second, got.Outbox.PollInterval)
	// Fault is disabled by default when APP_FAULT_* is unset.
	require.False(t, got.Fault.Enabled)
	require.False(t, got.Outbox.Fault.Enabled)
}

func TestLoad_FaultToggle(t *testing.T) {
	base := map[string]string{
		"APP_SERVER_PORT":          "9091",
		"APP_OTEL_ENDPOINT":        "c:4317",
		"APP_PAYMENT_SVC_ADDR":     "p:9092",
		"APP_NATS_URL":             "nats://n:4222",
		"APP_JET_STREAM_STREAM":    "ORDERS",
		"APP_JET_STREAM_CONSUMER":  "order-saga",
		"APP_DB_DSN":               "postgres://u:p@db:5432/orders",
		"APP_REDIS_ADDR":           "redis:6379",
		"APP_CACHE_TTL":            "5m",
		"APP_OUTBOX_POLL_INTERVAL": "2s",
	}

	t.Run("enabled with valid mode loads", func(t *testing.T) {
		for k, v := range base {
			t.Setenv(k, v)
		}
		t.Setenv("APP_FAULT_ENABLED", "true")
		t.Setenv("APP_FAULT_MODE", "error")
		t.Setenv("APP_FAULT_DELAY", "3s")

		got, err := Load()

		require.NoError(t, err)
		require.True(t, got.Fault.Enabled)
		require.Equal(t, "error", got.Fault.Mode)
		require.Equal(t, 3*time.Second, got.Fault.Delay)
	})

	t.Run("enabled with invalid mode fails fast", func(t *testing.T) {
		for k, v := range base {
			t.Setenv(k, v)
		}
		t.Setenv("APP_FAULT_ENABLED", "true")
		t.Setenv("APP_FAULT_MODE", "bogus")

		_, err := Load()

		require.Error(t, err)
	})
}

func TestLoad_MissingRequired_FailsFast(t *testing.T) {
	full := map[string]string{
		"APP_SERVER_PORT":          "9091",
		"APP_OTEL_ENDPOINT":        "c:4317",
		"APP_PAYMENT_SVC_ADDR":     "p:9092",
		"APP_NATS_URL":             "nats://n:4222",
		"APP_JET_STREAM_STREAM":    "ORDERS",
		"APP_JET_STREAM_CONSUMER":  "order-saga",
		"APP_DB_DSN":               "postgres://u:p@db:5432/orders",
		"APP_REDIS_ADDR":           "redis:6379",
		"APP_CACHE_TTL":            "5m",
		"APP_OUTBOX_POLL_INTERVAL": "2s",
	}
	keys := []string{
		"APP_SERVER_PORT", "APP_OTEL_ENDPOINT", "APP_PAYMENT_SVC_ADDR",
		"APP_NATS_URL", "APP_JET_STREAM_STREAM", "APP_JET_STREAM_CONSUMER",
		"APP_DB_DSN", "APP_REDIS_ADDR", "APP_CACHE_TTL",
		"APP_OUTBOX_POLL_INTERVAL",
	}

	tests := []struct {
		name    string
		missing string
	}{
		{name: "missing port", missing: "APP_SERVER_PORT"},
		{name: "missing otel", missing: "APP_OTEL_ENDPOINT"},
		{name: "missing payment addr", missing: "APP_PAYMENT_SVC_ADDR"},
		{name: "missing nats url", missing: "APP_NATS_URL"},
		{name: "missing jetstream stream", missing: "APP_JET_STREAM_STREAM"},
		{name: "missing jetstream consumer", missing: "APP_JET_STREAM_CONSUMER"},
		{name: "missing db dsn", missing: "APP_DB_DSN"},
		{name: "missing redis addr", missing: "APP_REDIS_ADDR"},
		{name: "missing cache ttl", missing: "APP_CACHE_TTL"},
		{name: "missing outbox poll interval", missing: "APP_OUTBOX_POLL_INTERVAL"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, k := range keys {
				if k == tt.missing {
					t.Setenv(k, "")
					continue
				}
				t.Setenv(k, full[k])
			}

			_, err := Load()

			require.Error(t, err)
		})
	}
}
