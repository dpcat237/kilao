package outbox

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"
)

// publishRecord captures one Publisher.Publish call for order/assertion.
type publishRecord struct {
	subject string
	header  nats.Header
	data    []byte
}

// fakePublisher records publishes and can be made to fail.
type fakePublisher struct {
	mu      sync.Mutex
	records []publishRecord
	err     error
}

func (f *fakePublisher) Publish(_ context.Context, subject string, header nats.Header, data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.records = append(f.records, publishRecord{subject: subject, header: header, data: data})
	return nil
}

func (f *fakePublisher) calls() []publishRecord {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]publishRecord(nil), f.records...)
}

// fakeStore serves a fixed set of unsent rows and records MarkSent ids in the
// order they occur, so tests can assert publish-then-mark sequencing.
type fakeStore struct {
	mu       sync.Mutex
	unsent   []Row
	fetchErr error
	sent     []string
	events   []string // interleaved "fetch"/"mark" log for ordering assertions
}

func (f *fakeStore) FetchUnsent(_ context.Context, limit int) ([]Row, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, "fetch")
	if f.fetchErr != nil {
		return nil, f.fetchErr
	}
	if limit < len(f.unsent) {
		return append([]Row(nil), f.unsent[:limit]...), nil
	}
	return append([]Row(nil), f.unsent...), nil
}

func (f *fakeStore) MarkSent(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, "mark")
	f.sent = append(f.sent, id)
	return nil
}

func (f *fakeStore) markedIDs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.sent...)
}

func (f *fakeStore) eventLog() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.events...)
}

func mustHeader(t *testing.T, h nats.Header) []byte {
	t.Helper()
	b, err := MarshalHeader(h)
	require.NoError(t, err)
	return b
}

func TestRelayDrain(t *testing.T) {
	traceHeader := nats.Header{"Traceparent": []string{"00-abc-def-01"}}

	tests := []struct {
		name          string
		fault         Fault
		publishErr    error
		wantPublished int
		wantMarked    []string
		wantOrder     []string
	}{
		{
			name:          "publishes then marks in order",
			wantPublished: 1,
			wantMarked:    []string{"ob_1"},
			wantOrder:     []string{"fetch", "mark"},
		},
		{
			name:          "fault enabled skips publish and mark",
			fault:         Fault{Enabled: true},
			wantPublished: 0,
			wantMarked:    nil,
			wantOrder:     nil, // fault returns before FetchUnsent
		},
		{
			name:          "publish error leaves row unsent",
			publishErr:    errors.New("nats down"),
			wantPublished: 0,
			wantMarked:    nil,
			wantOrder:     []string{"fetch"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeStore{unsent: []Row{{
				ID:      "ob_1",
				Subject: "order.created",
				Headers: mustHeader(t, traceHeader),
				Payload: []byte(`{"order_id":"ord_1"}`),
			}}}
			pub := &fakePublisher{err: tt.publishErr}
			relay := NewRelay(store, pub, 0, tt.fault)

			relay.drain(context.Background())

			calls := pub.calls()
			require.Len(t, calls, tt.wantPublished)
			require.Equal(t, tt.wantMarked, store.markedIDs())
			require.Equal(t, tt.wantOrder, store.eventLog())

			if tt.wantPublished == 1 {
				// Header (including traceparent) must round-trip to the publish.
				require.Equal(t, "order.created", calls[0].subject)
				require.Equal(t, "00-abc-def-01", calls[0].header.Get("Traceparent"))
				require.Equal(t, []byte(`{"order_id":"ord_1"}`), calls[0].data)
			}
		})
	}
}

func TestRelayRunStopsOnContextCancel(t *testing.T) {
	store := &fakeStore{}
	pub := &fakePublisher{}
	relay := NewRelay(store, pub, time.Millisecond, Fault{})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		relay.Run(ctx)
		close(done)
	}()

	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run did not stop after context cancel")
	}
}

func TestHeaderRoundTrip(t *testing.T) {
	in := nats.Header{
		"Traceparent": []string{"00-trace-span-01"},
		"Multi":       []string{"a", "b"},
	}

	data, err := MarshalHeader(in)
	require.NoError(t, err)

	out, err := UnmarshalHeader(data)
	require.NoError(t, err)
	require.Equal(t, "00-trace-span-01", out.Get("Traceparent"))
	require.Equal(t, []string{"a", "b"}, out["Multi"])
}
