package order

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"

	"github.com/dpcat237/kilao/pkg/events"
)

// seedOrder puts an order in the given status into the fake store.
func seedOrder(store *fakeStore, id, status string) {
	store.orders[id] = Order{ID: id, CustomerID: "cust_1", AmountCents: 4200, Status: status}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return b
}

func TestCoordinator_Forward(t *testing.T) {
	tests := []struct {
		name          string
		seedStatus    string
		subject       string
		payload       any
		wantPublished string
		wantStatuses  []string
		wantNoPublish bool
	}{
		{
			name:          "inventory reserved advances to RESERVED and charges",
			seedStatus:    events.StatusPending,
			subject:       events.SubjectInventoryReserved,
			payload:       events.InventoryReserved{OrderID: "ord_1"},
			wantPublished: events.SubjectChargePayment,
			wantStatuses:  []string{events.StatusReserved},
		},
		{
			name:          "payment charged confirms and republishes order.created",
			seedStatus:    events.StatusReserved,
			subject:       events.SubjectPaymentCharged,
			payload:       events.PaymentCharged{OrderID: "ord_1", PaymentID: "pay_1"},
			wantPublished: events.SubjectOrderCreated,
			wantStatuses:  []string{events.StatusCharged, events.StatusConfirmed},
		},
		{
			name:          "payment failed releases inventory and cancels",
			seedStatus:    events.StatusReserved,
			subject:       events.SubjectPaymentFailed,
			payload:       events.PaymentFailed{OrderID: "ord_1", Reason: "declined"},
			wantPublished: events.SubjectReleaseInventory,
			wantStatuses:  []string{events.StatusCancelled},
		},
		{
			name:          "inventory failed cancels with no compensation publish",
			seedStatus:    events.StatusPending,
			subject:       events.SubjectInventoryFailed,
			payload:       events.InventoryFailed{OrderID: "ord_1", Reason: "oos"},
			wantStatuses:  []string{events.StatusCancelled},
			wantNoPublish: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeStore()
			seedOrder(store, "ord_1", tt.seedStatus)
			pub := &fakePublisher{}
			c := NewCoordinator(pub, store)

			err := c.Handle(context.Background(), tt.subject, make(nats.Header), mustJSON(t, tt.payload))
			require.NoError(t, err)

			gotStatuses := make([]string, len(store.updates))
			for i, u := range store.updates {
				gotStatuses[i] = u.status
			}
			require.Equal(t, tt.wantStatuses, gotStatuses)

			if tt.wantNoPublish {
				require.Zero(t, pub.calls, "no compensation publish expected")
			} else {
				require.Equal(t, tt.wantPublished, pub.subject)
			}
		})
	}
}

func TestCoordinator_ChargePaymentCarriesOrderFacts(t *testing.T) {
	store := newFakeStore()
	seedOrder(store, "ord_1", events.StatusPending)
	pub := &fakePublisher{}
	c := NewCoordinator(pub, store)

	err := c.Handle(context.Background(), events.SubjectInventoryReserved,
		make(nats.Header), mustJSON(t, events.InventoryReserved{OrderID: "ord_1"}))
	require.NoError(t, err)

	var cmd events.ChargePayment
	require.NoError(t, json.Unmarshal(pub.data, &cmd))
	require.Equal(t, "ord_1", cmd.OrderID)
	require.Equal(t, "cust_1", cmd.CustomerID)
	require.Equal(t, int64(4200), cmd.AmountCents)
}

func TestCoordinator_PaymentChargedRecordsPaymentID(t *testing.T) {
	store := newFakeStore()
	seedOrder(store, "ord_1", events.StatusReserved)
	pub := &fakePublisher{}
	c := NewCoordinator(pub, store)

	err := c.Handle(context.Background(), events.SubjectPaymentCharged,
		make(nats.Header), mustJSON(t, events.PaymentCharged{OrderID: "ord_1", PaymentID: "pay_1"}))
	require.NoError(t, err)

	// Both CHARGED and CONFIRMED carry the payment id so it is persisted.
	require.Equal(t, "pay_1", store.updates[len(store.updates)-1].paymentID)
	require.Equal(t, events.StatusConfirmed, store.orders["ord_1"].Status)
	require.Equal(t, "pay_1", store.orders["ord_1"].PaymentID)

	var evt events.OrderCreated
	require.NoError(t, json.Unmarshal(pub.data, &evt))
	require.Equal(t, "ord_1", evt.OrderID)
	require.Equal(t, int64(4200), evt.AmountCents)
}

// TestCoordinator_Idempotency asserts a reply for an order already in a terminal
// state is a no-op: no status update and no publish.
func TestCoordinator_Idempotency(t *testing.T) {
	tests := []struct {
		name       string
		seedStatus string
		subject    string
		payload    any
	}{
		{
			name:       "reserved reply on confirmed order is ignored",
			seedStatus: events.StatusConfirmed,
			subject:    events.SubjectInventoryReserved,
			payload:    events.InventoryReserved{OrderID: "ord_1"},
		},
		{
			name:       "charged reply on confirmed order is ignored",
			seedStatus: events.StatusConfirmed,
			subject:    events.SubjectPaymentCharged,
			payload:    events.PaymentCharged{OrderID: "ord_1", PaymentID: "pay_1"},
		},
		{
			name:       "payment failed on cancelled order is ignored",
			seedStatus: events.StatusCancelled,
			subject:    events.SubjectPaymentFailed,
			payload:    events.PaymentFailed{OrderID: "ord_1", Reason: "x"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeStore()
			seedOrder(store, "ord_1", tt.seedStatus)
			pub := &fakePublisher{}
			c := NewCoordinator(pub, store)

			err := c.Handle(context.Background(), tt.subject, make(nats.Header), mustJSON(t, tt.payload))
			require.NoError(t, err)

			require.Empty(t, store.updates, "terminal-order reply must not update status")
			require.Zero(t, pub.calls, "terminal-order reply must not publish")
		})
	}
}

// TestCoordinator_UnknownSubject acks (nil error) without touching the store.
func TestCoordinator_UnknownSubject(t *testing.T) {
	store := newFakeStore()
	pub := &fakePublisher{}
	c := NewCoordinator(pub, store)

	err := c.Handle(context.Background(), "some.other.subject", make(nats.Header), []byte(`{}`))
	require.NoError(t, err)
	require.Empty(t, store.updates)
	require.Zero(t, pub.calls)
}

// TestCoordinator_UnknownOrder treats a reply for a missing order as a no-op ack.
func TestCoordinator_UnknownOrder(t *testing.T) {
	store := newFakeStore()
	pub := &fakePublisher{}
	c := NewCoordinator(pub, store)

	err := c.Handle(context.Background(), events.SubjectInventoryReserved,
		make(nats.Header), mustJSON(t, events.InventoryReserved{OrderID: "ghost"}))
	require.NoError(t, err)
	require.Empty(t, store.updates)
	require.Zero(t, pub.calls)
}
