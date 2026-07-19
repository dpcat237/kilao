// Package order implements the api-gateway REST order-creation feature.
package order

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	orderv1 "github.com/dpcat237/kilao/proto/gen/order/v1"
)

// Client is the minimal order-service capability the gateway consumes.
// It is a consumer-defined interface satisfied by orderv1.OrderServiceClient.
type Client interface {
	CreateOrder(ctx context.Context, in *orderv1.CreateOrderRequest, opts ...grpc.CallOption) (*orderv1.CreateOrderResponse, error)
	GetOrder(ctx context.Context, in *orderv1.GetOrderRequest, opts ...grpc.CallOption) (*orderv1.GetOrderResponse, error)
}

// Handler exposes REST order endpoints backed by a gRPC order client.
type Handler struct {
	orders Client
}

// NewHandler constructs an order Handler backed by the given order client.
func NewHandler(orders Client) *Handler {
	return &Handler{orders: orders}
}

type createRequest struct {
	CustomerID  string `json:"customer_id"`
	SKU         string `json:"sku"`
	Quantity    int32  `json:"quantity"`
	AmountCents int64  `json:"amount_cents"`
}

type createResponse struct {
	OrderID string `json:"order_id"`
	Status  string `json:"status"`
}

type getResponse struct {
	OrderID     string `json:"order_id"`
	CustomerID  string `json:"customer_id"`
	AmountCents int64  `json:"amount_cents"`
	Status      string `json:"status"`
	PaymentID   string `json:"payment_id"`
}

// Register wires the order routes onto the given mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /orders", h.handleCreate)
	mux.HandleFunc("GET /orders/{id}", h.handleGet)
}

func (h *Handler) handleCreate(w http.ResponseWriter, r *http.Request) {
	var req createRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.CustomerID == "" || req.AmountCents <= 0 {
		writeError(w, r, http.StatusBadRequest, "customer_id and positive amount_cents are required")
		return
	}

	resp, err := h.orders.CreateOrder(r.Context(), &orderv1.CreateOrderRequest{
		CustomerId:  req.CustomerID,
		Sku:         req.SKU,
		Quantity:    req.Quantity,
		AmountCents: req.AmountCents,
	})
	if err != nil {
		writeError(w, r, statusFromGRPC(err), "failed to create order")
		return
	}

	// 202 Accepted: order-svc persists the order PENDING and drives the saga
	// asynchronously. The client polls GET /orders/{id} for the terminal status.
	writeJSON(w, r, http.StatusAccepted, createResponse{
		OrderID: resp.GetOrderId(),
		Status:  resp.GetStatus(),
	})
}

func (h *Handler) handleGet(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, r, http.StatusBadRequest, "order id is required")
		return
	}

	resp, err := h.orders.GetOrder(r.Context(), &orderv1.GetOrderRequest{OrderId: id})
	if err != nil {
		writeError(w, r, statusFromGRPC(err), "failed to get order")
		return
	}

	writeJSON(w, r, http.StatusOK, getResponse{
		OrderID:     resp.GetOrderId(),
		CustomerID:  resp.GetCustomerId(),
		AmountCents: resp.GetAmountCents(),
		Status:      resp.GetStatus(),
		PaymentID:   resp.GetPaymentId(),
	})
}

// statusFromGRPC maps a downstream gRPC status code to an HTTP status code. A
// tripped circuit breaker surfaces from the resilience wrapper as
// codes.Unavailable, so it already maps to a clean 503 here (never echoes internals).
func statusFromGRPC(err error) int {
	switch status.Code(err) {
	case codes.InvalidArgument:
		return http.StatusBadRequest
	case codes.NotFound:
		return http.StatusNotFound
	case codes.Unavailable, codes.DeadlineExceeded:
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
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
