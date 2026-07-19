// Package httpserver builds inventory-svc's health HTTP server: /healthz for
// liveness and /readyz for readiness (backed by a real NATS connection check),
// so Kubernetes only routes traffic once the consumer is connected.
package httpserver

import "net/http"

// ReadyChecker reports whether the service's dependencies (the NATS connection)
// are healthy; it backs the readiness probe.
type ReadyChecker interface {
	Ready() bool
}

// NewHandler builds the health handler for a REST-only service.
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
