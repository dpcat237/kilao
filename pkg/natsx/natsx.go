// Package natsx holds the shared NATS platform helpers for kilao services: a
// connection helper and a propagation.TextMapCarrier adapter over nats.Header.
//
// NATS has no official OpenTelemetry auto-instrumentation, so trace context
// propagation is manual: producers Inject the W3C traceparent into a message
// header via HeaderCarrier and consumers Extract it back out. This keeps the
// async fan-out on the same distributed trace as the sync gRPC path.
package natsx

import (
	"fmt"
	"time"

	"github.com/nats-io/nats.go"
	"go.opentelemetry.io/otel/propagation"
)

// Connect opens a NATS connection to url with reconnection enabled so a broker
// restart doesn't permanently drop consumers. name labels the connection for
// server-side observability.
func Connect(url, name string) (*nats.Conn, error) {
	nc, err := nats.Connect(url,
		nats.Name(name),
		nats.RetryOnFailedConnect(true),
		nats.MaxReconnects(-1),
		nats.ReconnectWait(time.Second),
	)
	if err != nil {
		return nil, fmt.Errorf("connecting to NATS at %s: %w", url, err)
	}
	return nc, nil
}

// HeaderCarrier adapts a nats.Header to propagation.TextMapCarrier so the OTel
// propagator can Inject/Extract trace context over NATS messages. The header
// must be non-nil before Inject (nats.Msg{Header: make(nats.Header)}).
type HeaderCarrier nats.Header

// compile-time check that HeaderCarrier satisfies the carrier contract.
var _ propagation.TextMapCarrier = HeaderCarrier(nil)

// Get returns the first value associated with key, or "" if absent.
func (c HeaderCarrier) Get(key string) string {
	return nats.Header(c).Get(key)
}

// Set stores a single value for key, replacing any existing values.
func (c HeaderCarrier) Set(key, value string) {
	nats.Header(c).Set(key, value)
}

// Keys lists the header keys present in the carrier.
func (c HeaderCarrier) Keys() []string {
	keys := make([]string, 0, len(c))
	for k := range c {
		keys = append(keys, k)
	}
	return keys
}
