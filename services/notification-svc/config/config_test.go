package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func setValidEnv(t *testing.T) {
	t.Helper()
	t.Setenv("APP_SERVER_PORT", "8082")
	t.Setenv("APP_OTEL_ENDPOINT", "collector:4317")
	t.Setenv("APP_NATS_URL", "nats://nats:4222")
}

func TestLoad_ValidEnv_ResolvesAppVars(t *testing.T) {
	setValidEnv(t)

	got, err := Load()

	require.NoError(t, err)
	require.Equal(t, 8082, got.Server.Port)
	require.Equal(t, "collector:4317", got.OTEL.Endpoint)
	require.Equal(t, "nats://nats:4222", got.NATS.URL)
}

func TestLoad_MissingRequired_FailsFast(t *testing.T) {
	tests := []struct {
		name  string
		unset string
	}{
		{name: "missing port", unset: "APP_SERVER_PORT"},
		{name: "missing otel", unset: "APP_OTEL_ENDPOINT"},
		{name: "missing nats url", unset: "APP_NATS_URL"},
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
