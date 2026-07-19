package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func setValidEnv(t *testing.T) {
	t.Helper()
	t.Setenv("APP_SERVER_PORT", "9092")
	t.Setenv("APP_OTEL_ENDPOINT", "collector:4317")
	t.Setenv("APP_NATS_URL", "nats://nats:4222")
	t.Setenv("APP_JET_STREAM_STREAM", "ORDERS")
	t.Setenv("APP_JET_STREAM_CONSUMER", "payment-svc")
}

func TestLoad_ValidEnv_ResolvesAppVars(t *testing.T) {
	setValidEnv(t)
	t.Setenv("APP_FAULT_ENABLED", "true")
	t.Setenv("APP_FAULT_MODE", "fail")

	got, err := Load()

	require.NoError(t, err)
	require.Equal(t, 9092, got.Server.Port)
	require.Equal(t, "collector:4317", got.OTEL.Endpoint)
	require.Equal(t, "nats://nats:4222", got.NATS.URL)
	require.Equal(t, "ORDERS", got.JetStream.Stream)
	require.Equal(t, "payment-svc", got.JetStream.Consumer)
	require.True(t, got.Fault.Enabled)
	require.Equal(t, "fail", got.Fault.Mode)
}

func TestLoad_FaultDefaultsDisabled(t *testing.T) {
	setValidEnv(t)

	got, err := Load()

	require.NoError(t, err)
	require.False(t, got.Fault.Enabled)
	require.Empty(t, got.Fault.Mode)
}

func TestLoad_MissingRequired_FailsFast(t *testing.T) {
	tests := []struct {
		name  string
		unset string
	}{
		{name: "missing port", unset: "APP_SERVER_PORT"},
		{name: "missing otel", unset: "APP_OTEL_ENDPOINT"},
		{name: "missing nats url", unset: "APP_NATS_URL"},
		{name: "missing stream", unset: "APP_JET_STREAM_STREAM"},
		{name: "missing consumer", unset: "APP_JET_STREAM_CONSUMER"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setValidEnv(t)
			t.Setenv(tt.unset, "")

			_, err := Load()

			require.Error(t, err)
		})
	}
}
