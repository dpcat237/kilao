package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoad_Valid_Succeeds(t *testing.T) {
	t.Setenv("APP_SERVER_PORT", "8080")
	t.Setenv("APP_OTEL_ENDPOINT", "collector:4317")

	got, err := Load()
	require.NoError(t, err)
	require.Equal(t, 8080, got.Server.Port)
	require.Equal(t, "collector:4317", got.OTEL.Endpoint)
}

func TestLoad_Invalid_ReturnsError(t *testing.T) {
	tests := []struct {
		name string
		port string
		otel string
	}{
		{name: "missing port", port: "", otel: "collector:4317"},
		{name: "zero port", port: "0", otel: "collector:4317"},
		{name: "negative port", port: "-1", otel: "collector:4317"},
		{name: "missing otel endpoint", port: "8080", otel: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("APP_SERVER_PORT", tt.port)
			t.Setenv("APP_OTEL_ENDPOINT", tt.otel)

			_, err := Load()
			require.Error(t, err)
		})
	}
}
