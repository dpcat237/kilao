// Package natsclient wires inventory-svc's NATS publisher: a concrete client that
// publishes JSON reply events with a caller-supplied header (carrying the injected
// W3C traceparent). It lives in the platform layer; the reservation feature declares
// the minimal Publisher interface it consumes.
package natsclient

import (
	"context"
	"fmt"

	"github.com/nats-io/nats.go"

	"github.com/dpcat237/kilao/pkg/natsx"
)

// Publisher publishes an event body under subject with the given header.
type Publisher struct {
	conn *nats.Conn
}

// New opens a NATS connection to url (labelled name) and returns a Publisher
// plus a close func for graceful shutdown.
func New(url, name string) (*Publisher, func(), error) {
	nc, err := natsx.Connect(url, name)
	if err != nil {
		return nil, nil, err
	}
	return &Publisher{conn: nc}, nc.Close, nil
}

// Ready reports whether the underlying NATS connection is currently connected;
// it backs the readiness probe.
func (p *Publisher) Ready() bool {
	return p.conn.IsConnected()
}

// Publish sends data on subject with header attached. The context is accepted
// for cancellation/tracing symmetry with the consumer side; core NATS publish
// is fire-and-forget so the send itself is non-blocking.
func (p *Publisher) Publish(_ context.Context, subject string, header nats.Header, data []byte) error {
	msg := &nats.Msg{Subject: subject, Header: header, Data: data}
	if err := p.conn.PublishMsg(msg); err != nil {
		return fmt.Errorf("publishing to %s: %w", subject, err)
	}
	return nil
}
