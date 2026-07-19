package http

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

// okHandler is a trivial next-handler that always returns 200 so the test can
// distinguish "passed through" (200) from "throttled" (429).
func okHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
}

func TestRateLimit_BusinessRoutes(t *testing.T) {
	// rps=1, burst=1: exactly one request fits in the bucket before it empties.
	// Sequential calls with no refill window are deterministic (no time.Sleep).
	tests := []struct {
		name       string
		requests   int
		wantCodes  []int
		burstAfter int
	}{
		{
			name:      "single request within burst passes",
			requests:  1,
			wantCodes: []int{http.StatusOK},
		},
		{
			name:      "burst beyond capacity is throttled",
			requests:  3,
			wantCodes: []int{http.StatusOK, http.StatusTooManyRequests, http.StatusTooManyRequests},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := RateLimit(okHandler(), 1, 1)

			got := make([]int, 0, tt.requests)
			for i := 0; i < tt.requests; i++ {
				rec := httptest.NewRecorder()
				req := httptest.NewRequest(http.MethodPost, "/orders", nil)
				h.ServeHTTP(rec, req)
				got = append(got, rec.Code)
			}

			require.Equal(t, tt.wantCodes, got)
		})
	}
}

func TestRateLimit_ProbesNeverThrottled(t *testing.T) {
	// A flood of probe requests under an already-exhausted limiter must still
	// pass: /healthz and /readyz are exempt.
	for _, path := range []string{"/healthz", "/readyz"} {
		t.Run(path, func(t *testing.T) {
			h := RateLimit(okHandler(), 1, 1)

			for i := 0; i < 20; i++ {
				rec := httptest.NewRecorder()
				req := httptest.NewRequest(http.MethodGet, path, nil)
				h.ServeHTTP(rec, req)
				require.Equal(t, http.StatusOK, rec.Code, "probe %s request %d must not be throttled", path, i)
			}
		})
	}
}
