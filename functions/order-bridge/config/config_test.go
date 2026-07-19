package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func setValid(t *testing.T) {
	t.Helper()
	t.Setenv("APP_SERVER_PORT", "8082")
	t.Setenv("APP_OTEL_ENDPOINT", "collector:4317")
	t.Setenv("APP_NATS_URL", "nats://nats:4222")
	t.Setenv("APP_BROKER_URL", "http://broker-ingress/kilao/default")
}

func TestLoad_Valid_Succeeds(t *testing.T) {
	setValid(t)

	got, err := Load()
	require.NoError(t, err)
	require.Equal(t, 8082, got.Server.Port)
	require.Equal(t, "nats://nats:4222", got.NATS.URL)
	require.Equal(t, "http://broker-ingress/kilao/default", got.Broker.URL)
}

func TestLoad_Invalid_ReturnsError(t *testing.T) {
	tests := []struct {
		name  string
		unset string
	}{
		{name: "missing broker url", unset: "APP_BROKER_URL"},
		{name: "missing nats url", unset: "APP_NATS_URL"},
		{name: "missing otel endpoint", unset: "APP_OTEL_ENDPOINT"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setValid(t)
			t.Setenv(tt.unset, "")

			_, err := Load()
			require.Error(t, err)
		})
	}
}
