// Package echo implements the echo function's REST feature: a trivial handler
// that returns a JSON greeting and echoes a posted body. It exists to
// demonstrate a Knative Serving Service that scales to zero when idle and cold-
// starts on the first request; its span joins the caller's trace via otelhttp.
package echo

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

// Handler serves the echo REST endpoints.
type Handler struct{}

// NewHandler constructs an echo Handler.
func NewHandler() *Handler { return &Handler{} }

type rootResponse struct {
	Service string `json:"service"`
	Message string `json:"message"`
}

type echoRequest struct {
	Message string `json:"message"`
}

type echoResponse struct {
	Echo string `json:"echo"`
}

// Register wires the echo routes onto the given mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /", h.handleRoot)
	mux.HandleFunc("POST /echo", h.handleEcho)
}

func (h *Handler) handleRoot(w http.ResponseWriter, r *http.Request) {
	trace.SpanFromContext(r.Context()).SetAttributes(attribute.String("echo.route", "root"))
	writeJSON(w, r, http.StatusOK, rootResponse{Service: "echo", Message: "hello from a scale-to-zero function"})
}

func (h *Handler) handleEcho(w http.ResponseWriter, r *http.Request) {
	var req echoRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.Message == "" {
		writeError(w, r, http.StatusBadRequest, "message is required")
		return
	}

	trace.SpanFromContext(r.Context()).SetAttributes(
		attribute.String("echo.route", "echo"),
		attribute.Int("echo.message.len", len(req.Message)),
	)
	writeJSON(w, r, http.StatusOK, echoResponse{Echo: req.Message})
}

func writeJSON(w http.ResponseWriter, r *http.Request, code int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.LogAttrs(r.Context(), slog.LevelError, "encoding response", slog.Any("err", err))
	}
}

// writeError logs the cause and renders a safe JSON error body without leaking
// internal detail on 5xx responses.
func writeError(w http.ResponseWriter, r *http.Request, code int, msg string) {
	level := slog.LevelWarn
	if code >= http.StatusInternalServerError {
		level = slog.LevelError
	}
	slog.LogAttrs(r.Context(), level, "request failed",
		slog.Int("status", code),
		slog.String("detail", msg),
	)
	writeJSON(w, r, code, map[string]string{"error": msg})
}
