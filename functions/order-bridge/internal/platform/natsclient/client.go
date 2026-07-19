// Package natsclient wires order-bridge's core NATS subscriber: it opens a
// connection and Subscribes to a subject, delivering each message to a handler.
// Core NATS is fire-and-forget; the bridge forwards each live order.created to
// the Knative Broker as it arrives.
package natsclient

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/nats-io/nats.go"

	"github.com/dpcat237/kilao/pkg/natsx"
)

// MessageHandler processes a delivered event, receiving the raw NATS header so
// the trace context can be extracted.
type MessageHandler interface {
	Handle(ctx context.Context, header nats.Header, data []byte) error
}

// Subscriber owns the NATS connection and the core subscription.
type Subscriber struct {
	conn *nats.Conn
	sub  *nats.Subscription
}

// New opens a core NATS connection to url (labelled name).
func New(url, name string) (*Subscriber, error) {
	nc, err := natsx.Connect(url, name)
	if err != nil {
		return nil, err
	}
	return &Subscriber{conn: nc}, nil
}

// Subscribe starts an async core subscription on subject, dispatching each
// message to handler.
func (s *Subscriber) Subscribe(subject string, handler MessageHandler) error {
	sub, err := s.conn.Subscribe(subject, func(msg *nats.Msg) {
		if hErr := handler.Handle(context.Background(), msg.Header, msg.Data); hErr != nil {
			slog.Error("handling core NATS message", slog.Any("err", hErr))
		}
	})
	if err != nil {
		return fmt.Errorf("subscribing to %s: %w", subject, err)
	}
	s.sub = sub
	return nil
}

// Ready reports whether the NATS connection is currently connected.
func (s *Subscriber) Ready() bool {
	return s.conn != nil && s.conn.IsConnected()
}

// Stop drains the subscription and closes the connection.
func (s *Subscriber) Stop() {
	if s.sub != nil {
		_ = s.sub.Unsubscribe()
	}
	if s.conn != nil {
		s.conn.Close()
	}
}
