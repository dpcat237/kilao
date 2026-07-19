package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// validEnv is the full set of APP_* vars a valid api-gateway config requires.
func validEnv() map[string]string {
	return map[string]string{
		"APP_SERVER_PORT":                  "8080",
		"APP_OTEL_ENDPOINT":                "collector:4317",
		"APP_ORDER_SVC_ADDR":               "order-svc:9091",
		"APP_RESILIENCE_TIMEOUT":           "2s",
		"APP_RESILIENCE_RETRIES":           "2",
		"APP_RESILIENCE_BACKOFF_BASE":      "100ms",
		"APP_RESILIENCE_BREAKER_THRESHOLD": "3",
		"APP_RESILIENCE_BREAKER_TIMEOUT":   "10s",
		"APP_DOWNSTREAM_TOKEN":             "demo-token",
		"APP_RATE_LIMIT_RPS":               "50",
		"APP_RATE_LIMIT_BURST":             "100",
	}
}

func TestLoad_ValidEnv_ResolvesAppVars(t *testing.T) {
	for k, v := range validEnv() {
		t.Setenv(k, v)
	}

	got, err := Load()

	require.NoError(t, err)
	require.Equal(t, 8080, got.Server.Port)
	require.Equal(t, "collector:4317", got.OTEL.Endpoint)
	require.Equal(t, "order-svc:9091", got.OrderSvc.Addr)
	require.Equal(t, 2*time.Second, got.Resilience.Timeout)
	require.Equal(t, 2, got.Resilience.Retries)
	require.Equal(t, 100*time.Millisecond, got.Resilience.BackoffBase)
	require.Equal(t, uint32(3), got.Resilience.BreakerThreshold)
	require.Equal(t, 10*time.Second, got.Resilience.BreakerTimeout)
	require.Equal(t, "demo-token", got.DownstreamToken)
	require.InEpsilon(t, 50.0, got.RateLimit.RPS, 0.0001)
	require.Equal(t, 100, got.RateLimit.Burst)
}

func TestLoad_EmptyToken_IsTolerated(t *testing.T) {
	for k, v := range validEnv() {
		t.Setenv(k, v)
	}
	t.Setenv("APP_DOWNSTREAM_TOKEN", "")

	got, err := Load()

	require.NoError(t, err)
	require.Empty(t, got.DownstreamToken)
}

func TestLoad_MissingOrInvalid_FailsFast(t *testing.T) {
	tests := []struct {
		name     string
		override map[string]string
	}{
		{name: "missing port", override: map[string]string{"APP_SERVER_PORT": ""}},
		{name: "missing otel", override: map[string]string{"APP_OTEL_ENDPOINT": ""}},
		{name: "missing order addr", override: map[string]string{"APP_ORDER_SVC_ADDR": ""}},
		{name: "missing resilience timeout", override: map[string]string{"APP_RESILIENCE_TIMEOUT": ""}},
		{name: "missing backoff base", override: map[string]string{"APP_RESILIENCE_BACKOFF_BASE": ""}},
		{name: "zero breaker threshold", override: map[string]string{"APP_RESILIENCE_BREAKER_THRESHOLD": "0"}},
		{name: "missing breaker timeout", override: map[string]string{"APP_RESILIENCE_BREAKER_TIMEOUT": ""}},
		{name: "zero rate limit rps", override: map[string]string{"APP_RATE_LIMIT_RPS": "0"}},
		{name: "zero rate limit burst", override: map[string]string{"APP_RATE_LIMIT_BURST": "0"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for k, v := range validEnv() {
				t.Setenv(k, v)
			}
			for k, v := range tt.override {
				t.Setenv(k, v)
			}

			_, err := Load()

			require.Error(t, err)
		})
	}
}
