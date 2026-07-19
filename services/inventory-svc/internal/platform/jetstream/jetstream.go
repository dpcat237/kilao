// Package jetstream wires inventory-svc's JetStream durable consumer: it creates
// the stream and a named durable consumer idempotently at startup, then delivers
// each message to a handler and acks it explicitly (at-least-once). Because the
// durable name is stable across restarts, messages published while the service
// is down are replayed on reconnect.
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

// MessageHandler processes a delivered event; returning nil means Ack.
type MessageHandler interface {
	Handle(ctx context.Context, header nats.Header, data []byte) error
}

// Consumer owns the NATS connection and the running JetStream consume context.
type Consumer struct {
	conn *nats.Conn
	cctx jetstream.ConsumeContext
}

// Setup connects to NATS, ensures the stream + durable consumer exist, and binds
// them. Call Start to begin consuming. streamName/consumerName must be stable so
// the durable survives restarts (R7 replay). name labels the NATS connection.
func Setup(ctx context.Context, url, name, streamName, consumerName string) (*Consumer, jetstream.Consumer, error) {
	nc, err := natsx.Connect(url, name)
	if err != nil {
		return nil, nil, err
	}

	js, err := jetstream.New(nc)
	if err != nil {
		nc.Close()
		return nil, nil, fmt.Errorf("creating jetstream context: %w", err)
	}

	// Idempotently create-or-update the stream carrying order.created.
	stream, err := js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name:      streamName,
		Subjects:  []string{events.SubjectOrderCreated},
		Storage:   jetstream.FileStorage,
		Retention: jetstream.LimitsPolicy,
	})
	if err != nil {
		nc.Close()
		return nil, nil, fmt.Errorf("ensuring stream %s: %w", streamName, err)
	}

	// Idempotently create-or-update the named durable consumer. Explicit ack +
	// deliver-all so events published while down are replayed on restart.
	cons, err := stream.CreateOrUpdateConsumer(ctx, jetstream.ConsumerConfig{
		Durable:       consumerName,
		Name:          consumerName,
		AckPolicy:     jetstream.AckExplicitPolicy,
		DeliverPolicy: jetstream.DeliverAllPolicy,
		FilterSubject: events.SubjectOrderCreated,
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
		// trace context; ctx here is the base for that extraction.
		if hErr := handler.Handle(context.Background(), msg.Headers(), msg.Data()); hErr != nil {
			slog.Error("handling order.created; leaving unacked for redelivery", slog.Any("err", hErr))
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
