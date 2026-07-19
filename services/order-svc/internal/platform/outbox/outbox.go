// Package outbox drains the transactional-outbox table and publishes each row
// over NATS. It lives in the platform layer and stays feature-agnostic: it
// defines its own Row type and consumer-defined Store/Publisher interfaces, so
// it never imports internal/feature (depguard enforces this). cmd/server wires
// an adapter mapping the order repo's OutboxRow to outbox.Row.
package outbox

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/nats-io/nats.go"
)

// batchLimit bounds how many unsent rows the relay drains per tick so a large
// backlog can't monopolise a single poll cycle.
const batchLimit = 100

// Row is a single outbox record the relay publishes: the NATS subject plus the
// serialized headers and payload. Headers are JSON-encoded map[string][]string
// (see MarshalHeader) and decoded back to a nats.Header before publishing.
type Row struct {
	ID      string
	Subject string
	Headers []byte
	Payload []byte
}

// Publisher is the minimal NATS-publish capability the relay consumes. It is a
// consumer-defined interface satisfied by the platform natsclient.Publisher.
type Publisher interface {
	Publish(ctx context.Context, subject string, header nats.Header, data []byte) error
}

// Store is the minimal outbox persistence capability the relay consumes. It is
// a consumer-defined interface; cmd/server adapts the order repo to satisfy it
// so this package never imports the feature package.
type Store interface {
	FetchUnsent(ctx context.Context, limit int) ([]Row, error)
	MarkSent(ctx context.Context, id string) error
}

// Fault forces the relay to skip publishing while Enabled, leaving every row
// unsent. It drives the resilience demo: a restart with the fault off
// republishes the backlog, proving at-least-once delivery survives a crash
// between the domain commit and the publish.
type Fault struct {
	Enabled bool
}

// Relay polls the outbox on an interval and publishes unsent rows over NATS.
type Relay struct {
	store    Store
	pub      Publisher
	interval time.Duration
	fault    Fault
}

// NewRelay constructs a Relay that drains store via pub every interval. fault
// gates publishing for the resilience demo.
func NewRelay(store Store, pub Publisher, interval time.Duration, fault Fault) *Relay {
	return &Relay{store: store, pub: pub, interval: interval, fault: fault}
}

// Run drains the outbox on a ticker until ctx is cancelled. Each tick it
// fetches unsent rows and, for each, publishes THEN marks sent (never the
// reverse) so a crash between the two only ever risks a duplicate publish, not
// a lost event — at-least-once delivery. A publish error leaves the row unsent
// for the next tick. Run blocks until ctx.Done.
func (r *Relay) Run(ctx context.Context) {
	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.drain(ctx)
		}
	}
}

// drain publishes every currently-unsent row once. Errors are logged and left
// for the next tick; drain never aborts the whole batch on one bad row.
func (r *Relay) drain(ctx context.Context) {
	if r.fault.Enabled {
		return
	}

	rows, err := r.store.FetchUnsent(ctx, batchLimit)
	if err != nil {
		slog.LogAttrs(ctx, slog.LevelError, "outbox: fetching unsent rows", slog.Any("err", err))
		return
	}

	for _, row := range rows {
		header, err := UnmarshalHeader(row.Headers)
		if err != nil {
			slog.LogAttrs(ctx, slog.LevelError, "outbox: decoding headers",
				slog.String("id", row.ID), slog.Any("err", err))
			continue
		}
		if err := r.pub.Publish(ctx, row.Subject, header, row.Payload); err != nil {
			slog.LogAttrs(ctx, slog.LevelError, "outbox: publishing row",
				slog.String("id", row.ID), slog.String("subject", row.Subject), slog.Any("err", err))
			continue
		}
		if err := r.store.MarkSent(ctx, row.ID); err != nil {
			slog.LogAttrs(ctx, slog.LevelError, "outbox: marking row sent",
				slog.String("id", row.ID), slog.Any("err", err))
			continue
		}
	}
}

// MarshalHeader serializes a nats.Header (a map[string][]string) to JSON bytes
// for storage in the outbox. The enqueue side uses it so the exact header set —
// including the W3C traceparent — round-trips to the relay.
func MarshalHeader(h nats.Header) ([]byte, error) {
	data, err := json.Marshal(map[string][]string(h))
	if err != nil {
		return nil, fmt.Errorf("marshaling nats header: %w", err)
	}
	return data, nil
}

// UnmarshalHeader is the inverse of MarshalHeader: it decodes stored JSON bytes
// back into a nats.Header for publishing.
func UnmarshalHeader(data []byte) (nats.Header, error) {
	m := map[string][]string{}
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("unmarshaling nats header: %w", err)
	}
	return nats.Header(m), nil
}
