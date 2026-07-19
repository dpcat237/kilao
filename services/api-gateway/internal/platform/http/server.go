// Package http bootstraps the api-gateway HTTP server, health endpoints, and
// OpenTelemetry HTTP instrumentation.
package http

import (
	"net/http"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

// Registrar registers routes onto a mux (satisfied by feature handlers).
type Registrar interface {
	Register(mux *http.ServeMux)
}

// NewHandler builds the root HTTP handler: health endpoints plus every feature
// route, wrapped in otelhttp so inbound requests start a trace that propagates
// to downstream gRPC calls.
func NewHandler(features ...Registrar) http.Handler {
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

	return otelhttp.NewHandler(mux, "api-gateway")
}
