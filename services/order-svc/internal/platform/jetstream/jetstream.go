// Package jetstream wires order-svc's JetStream durable consumer: it creates the
// stream and a named durable consumer idempotently at startup, then delivers each
// saga-reply message to a handler and acks it explicitly (at-least-once). Because
// the durable name is stable across restarts, replies published while the service
// is down are replayed on reconnect. This is a platform-layer package: it never
// imports internal/feature; cmd/server wires the saga coordinator in through the
// consumer-defined MessageHandler interface (structurally satisfied by the
// coordinator).
package jetstream

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/dpcat237/kilao/pkg/events"
	"github.com/dpcat237/kilao/pkg/natsx"
)

// MessageHandler processes a delivered saga reply; returning nil means Ack.
// subject is the message's NATS subject so a handler bound to multiple filter
// subjects can dispatch on it. The order-svc saga Coordinator satisfies it.
type MessageHandler interface {
	Handle(ctx context.Context, subject string, header nats.Header, data []byte) error
}

// Consumer owns the NATS connection and the running JetStream consume context.
type Consumer struct {
	conn *nats.Conn
	cctx jetstream.ConsumeContext
}

// Setup connects to NATS, ensures the stream + durable consumer exist, and binds
// them. The stream is created with the authoritative events.StreamSubjects set so
// concurrent service boots converge idempotently. filterSubjects scopes what the
// durable consumer receives (jetstream v2 supports multiple). Call Start to begin
// consuming. streamName/consumerName must be stable so the durable survives
// restarts. name labels the NATS connection.
func Setup(ctx context.Context, url, name, streamName string, filterSubjects []string, consumerName string) (*Consumer, jetstream.Consumer, error) {
	nc, err := natsx.Connect(url, name)
	if err != nil {
		return nil, nil, err
	}

	js, err := jetstream.New(nc)
	if err != nil {
		nc.Close()
		return nil, nil, fmt.Errorf("creating jetstream context: %w", err)
	}

	// Idempotently create-or-update the stream carrying the whole saga subject set.
	stream, err := js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name:      streamName,
		Subjects:  events.StreamSubjects,
		Storage:   jetstream.FileStorage,
		Retention: jetstream.LimitsPolicy,
	})
	if err != nil {
		nc.Close()
		return nil, nil, fmt.Errorf("ensuring stream %s: %w", streamName, err)
	}

	// Idempotently create-or-update the named durable consumer. Explicit ack +
	// deliver-all so replies published while down are replayed on restart.
	cons, err := stream.CreateOrUpdateConsumer(ctx, jetstream.ConsumerConfig{
		Durable:        consumerName,
		Name:           consumerName,
		AckPolicy:      jetstream.AckExplicitPolicy,
		DeliverPolicy:  jetstream.DeliverAllPolicy,
		FilterSubjects: filterSubjects,
	})
	if err != nil {
		nc.Close()
		return nil, nil, fmt.Errorf("ensuring durable consumer %s: %w", consumerName, err)
	}

	return &Consumer{conn: nc}, cons, nil
}

// Start begins consuming from cons, dispatching each message to handler and
// acking on success. It returns once the consume loop is established; delivery
// happens on background goroutines until Stop.
func (c *Consumer) Start(cons jetstream.Consumer, handler MessageHandler) error {
	cctx, err := cons.Consume(func(msg jetstream.Msg) {
		// The consume span is started inside handler.Handle from the extracted
		// trace context; context.Background is the base for that extraction.
		if hErr := handler.Handle(context.Background(), msg.Subject(), msg.Headers(), msg.Data()); hErr != nil {
			slog.Error("handling saga reply; leaving unacked for redelivery",
				slog.String("subject", msg.Subject()),
				slog.Any("err", hErr),
			)
			if nakErr := msg.Nak(); nakErr != nil {
				slog.Error("nak failed", slog.Any("err", nakErr))
			}
			return
		}
		if ackErr := msg.Ack(); ackErr != nil {
			slog.Error("ack failed", slog.Any("err", ackErr))
		}
	})
	if err != nil {
		return fmt.Errorf("starting consume: %w", err)
	}
	c.cctx = cctx
	return nil
}

// Ready reports whether the NATS connection is currently connected.
func (c *Consumer) Ready() bool {
	return c.conn != nil && c.conn.IsConnected()
}

// Stop halts consumption and closes the NATS connection.
func (c *Consumer) Stop() {
	if c.cctx != nil {
		c.cctx.Stop()
	}
	if c.conn != nil {
		c.conn.Close()
	}
}
