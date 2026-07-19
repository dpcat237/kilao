// Package http bootstraps the echo function's HTTP handler: health endpoints
// plus the feature routes, wrapped in otelhttp so an inbound request starts (or
// continues, from the W3C traceparent header) a trace span.
package http

import (
	"net/http"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

// Registrar registers routes onto a mux (satisfied by feature handlers).
type Registrar interface {
	Register(mux *http.ServeMux)
}

// NewHandler builds the root HTTP handler: /healthz + /readyz plus every feature
// route, wrapped in otelhttp under the given operation name.
func NewHandler(operation string, features ...Registrar) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ready"))
	})

	for _, f := range features {
		f.Register(mux)
	}

	return otelhttp.NewHandler(mux, operation)
}
