// Package httpserver builds order-bridge's health HTTP server: /healthz for
// liveness and /readyz for readiness (backed by a real NATS connection check).
// order-bridge is an always-on Deployment (it must stay subscribed to NATS), so
// it exposes standard probes rather than running as a scale-to-zero ksvc.
package httpserver

import "net/http"

// ReadyChecker reports whether the NATS connection is healthy; it backs /readyz.
type ReadyChecker interface {
	Ready() bool
}

// NewHandler builds the health handler for the always-on bridge.
func NewHandler(ready ReadyChecker) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		if !ready.Ready() {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("not ready"))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ready"))
	})

	return mux
}
