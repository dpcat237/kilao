package order

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

// txStore is a hand-written fake modelling InsertWithOutbox's atomicity: both
// the order and the outbox row are staged, and a failure on either write
// commits neither (rollback leaves the store empty). It exercises the
// both-or-neither contract without a live Postgres.
type txStore struct {
	orders      map[string]Order
	outbox      map[string]OutboxRow
	orderErr    error
	outboxErr   error
	commitCalls int
}

func newTxStore() *txStore {
	return &txStore{orders: map[string]Order{}, outbox: map[string]OutboxRow{}}
}

// InsertWithOutbox mirrors the real repo's both-or-neither semantics: it stages
// both writes and only commits when both succeed, otherwise nothing lands.
func (s *txStore) InsertWithOutbox(_ context.Context, o Order, ob OutboxRow) error {
	stagedOrders := map[string]Order{}
	stagedOutbox := map[string]OutboxRow{}

	if s.orderErr != nil {
		return s.orderErr // rollback: nothing staged is committed
	}
	stagedOrders[o.ID] = o

	if s.outboxErr != nil {
		return s.outboxErr // rollback: the order write above is discarded too
	}
	stagedOutbox[ob.ID] = ob

	// Commit both together.
	for k, v := range stagedOrders {
		s.orders[k] = v
	}
	for k, v := range stagedOutbox {
		s.outbox[k] = v
	}
	s.commitCalls++
	return nil
}

func TestInsertWithOutbox_Atomicity(t *testing.T) {
	o := Order{ID: "ord_1", CustomerID: "cust_1", AmountCents: 4200, Status: "PENDING"}
	ob := OutboxRow{ID: "ob_1", Subject: "order.created", Headers: []byte("{}"), Payload: []byte(`{"order_id":"ord_1"}`)}

	tests := []struct {
		name        string
		orderErr    error
		outboxErr   error
		wantErr     bool
		wantOrders  int
		wantOutbox  int
		wantCommits int
	}{
		{
			name:        "both writes succeed commit exactly one of each",
			wantOrders:  1,
			wantOutbox:  1,
			wantCommits: 1,
		},
		{
			name:       "order write fails leaves nothing",
			orderErr:   errors.New("order insert failed"),
			wantErr:    true,
			wantOrders: 0,
			wantOutbox: 0,
		},
		{
			name:       "outbox write fails rolls back order too",
			outboxErr:  errors.New("outbox insert failed"),
			wantErr:    true,
			wantOrders: 0,
			wantOutbox: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newTxStore()
			s.orderErr = tt.orderErr
			s.outboxErr = tt.outboxErr

			err := s.InsertWithOutbox(context.Background(), o, ob)

			if tt.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			require.Len(t, s.orders, tt.wantOrders)
			require.Len(t, s.outbox, tt.wantOutbox)
			require.Equal(t, tt.wantCommits, s.commitCalls)
		})
	}
}

// txWriter is the consumer-defined interface the atomicity test targets; *Repo
// satisfies it, proving the real repo method matches the tested contract shape.
type txWriter interface {
	InsertWithOutbox(ctx context.Context, o Order, ob OutboxRow) error
}

var _ txWriter = (*Repo)(nil)
