package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoad_ValidEnv_ResolvesAppVars(t *testing.T) {
	t.Setenv("APP_SERVER_PORT", "9092")
	t.Setenv("APP_OTEL_ENDPOINT", "collector:4317")

	got, err := Load()

	require.NoError(t, err)
	require.Equal(t, 9092, got.Server.Port)
	require.Equal(t, "collector:4317", got.OTEL.Endpoint)
}

func TestLoad_MissingRequired_FailsFast(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
	}{
		{name: "missing port", env: map[string]string{"APP_OTEL_ENDPOINT": "c:4317"}},
		{name: "missing otel", env: map[string]string{"APP_SERVER_PORT": "9092"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("APP_SERVER_PORT", "")
			t.Setenv("APP_OTEL_ENDPOINT", "")
			for k, v := range tt.env {
				t.Setenv(k, v)
			}

			_, err := Load()

			require.Error(t, err)
		})
	}
}
