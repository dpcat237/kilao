package order

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	orderv1 "github.com/dpcat237/kilao/proto/gen/order/v1"
)

// fakeOrder is a hand-written fake satisfying the Client interface.
type fakeOrder struct {
	resp    *orderv1.CreateOrderResponse
	err     error
	got     *orderv1.CreateOrderRequest
	getResp *orderv1.GetOrderResponse
	getErr  error
	gotID   string
}

func (f *fakeOrder) CreateOrder(_ context.Context, in *orderv1.CreateOrderRequest, _ ...grpc.CallOption) (*orderv1.CreateOrderResponse, error) {
	f.got = in
	return f.resp, f.err
}

func (f *fakeOrder) GetOrder(_ context.Context, in *orderv1.GetOrderRequest, _ ...grpc.CallOption) (*orderv1.GetOrderResponse, error) {
	f.gotID = in.GetOrderId()
	return f.getResp, f.getErr
}

func doPost(t *testing.T, h *Handler, body string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	h.Register(mux)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/orders", strings.NewReader(body))
	mux.ServeHTTP(rec, req)
	return rec
}

func TestHandleCreate_ValidRequest_Returns202(t *testing.T) {
	fake := &fakeOrder{resp: &orderv1.CreateOrderResponse{
		OrderId: "ord_1", Status: "PENDING",
	}}
	rec := doPost(t, NewHandler(fake),
		`{"customer_id":"cust_1","sku":"widget","quantity":2,"amount_cents":4200}`)

	// The create path is async: order-svc returns PENDING and the gateway
	// answers 202 Accepted; the client polls GET for the terminal status.
	require.Equal(t, http.StatusAccepted, rec.Code)

	var got createResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	require.Equal(t, "ord_1", got.OrderID)
	require.Equal(t, "PENDING", got.Status)
	require.Equal(t, int64(4200), fake.got.GetAmountCents())
}

func TestHandleCreate_InvalidBody_Returns400(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "malformed json", body: `{not json`},
		{name: "missing customer", body: `{"amount_cents":100}`},
		{name: "non-positive amount", body: `{"customer_id":"c","amount_cents":0}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := doPost(t, NewHandler(&fakeOrder{}), tt.body)
			require.Equal(t, http.StatusBadRequest, rec.Code)
		})
	}
}

func TestHandleCreate_DownstreamUnavailable_Returns503(t *testing.T) {
	fake := &fakeOrder{err: status.Error(codes.Unavailable, "order svc down")}
	rec := doPost(t, NewHandler(fake), `{"customer_id":"c","amount_cents":100}`)
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
}

func doGet(t *testing.T, h *Handler, id string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	h.Register(mux)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/orders/"+id, nil)
	mux.ServeHTTP(rec, req)
	return rec
}

func TestHandleGet_Found_Returns200(t *testing.T) {
	fake := &fakeOrder{getResp: &orderv1.GetOrderResponse{
		OrderId: "ord_1", CustomerId: "cust_1", AmountCents: 4200, Status: "CONFIRMED", PaymentId: "pay_1",
	}}
	rec := doGet(t, NewHandler(fake), "ord_1")

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "ord_1", fake.gotID)

	var got getResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	require.Equal(t, "ord_1", got.OrderID)
	require.Equal(t, int64(4200), got.AmountCents)
	require.Equal(t, "pay_1", got.PaymentID)
}

func TestHandleGet_NotFound_Returns404(t *testing.T) {
	fake := &fakeOrder{getErr: status.Error(codes.NotFound, "order not found")}
	rec := doGet(t, NewHandler(fake), "missing")
	require.Equal(t, http.StatusNotFound, rec.Code)
}
