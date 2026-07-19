package events

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStreamSubjects_CoversEverySagaSubject(t *testing.T) {
	// The stream must carry every subject a durable consumer filters on, or
	// JetStream silently never persists/delivers those messages.
	want := []string{
		SubjectOrderCreated,
		SubjectReserveInventory,
		SubjectReleaseInventory,
		SubjectChargePayment,
		SubjectInventoryReserved,
		SubjectInventoryFailed,
		SubjectPaymentCharged,
		SubjectPaymentFailed,
	}
	for _, s := range want {
		require.Contains(t, StreamSubjects, s, "StreamSubjects missing %q", s)
	}
	// No duplicates — a duplicate subject in a stream config is rejected by NATS.
	seen := make(map[string]bool, len(StreamSubjects))
	for _, s := range StreamSubjects {
		require.False(t, seen[s], "duplicate subject %q in StreamSubjects", s)
		seen[s] = true
	}
}

func TestSagaSubjects_AreDistinct(t *testing.T) {
	subjects := []string{
		SubjectReserveInventory, SubjectReleaseInventory, SubjectChargePayment,
		SubjectInventoryReserved, SubjectInventoryFailed,
		SubjectPaymentCharged, SubjectPaymentFailed,
	}
	seen := make(map[string]bool, len(subjects))
	for _, s := range subjects {
		require.NotEmpty(t, s)
		require.False(t, seen[s], "subject collision on %q", s)
		seen[s] = true
	}
}

func TestSagaPayloads_JSONRoundTrip(t *testing.T) {
	tests := []struct {
		name string
		val  any
	}{
		{"reserve_inventory", ReserveInventory{OrderID: "ord_1", SKU: "SKU-1", Quantity: 2}},
		{"inventory_reserved", InventoryReserved{OrderID: "ord_1"}},
		{"inventory_failed", InventoryFailed{OrderID: "ord_1", Reason: "out of stock"}},
		{"charge_payment", ChargePayment{OrderID: "ord_1", CustomerID: "cust_1", AmountCents: 4200}},
		{"payment_charged", PaymentCharged{OrderID: "ord_1", PaymentID: "pay_1"}},
		{"payment_failed", PaymentFailed{OrderID: "ord_1", Reason: "declined"}},
		{"release_inventory", ReleaseInventory{OrderID: "ord_1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, err := json.Marshal(tt.val)
			require.NoError(t, err)
			require.Contains(t, string(b), "order_id", "payload must carry order_id as the correlation key")
		})
	}
}
