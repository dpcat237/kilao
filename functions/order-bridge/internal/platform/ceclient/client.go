// Package ceclient wires order-bridge's CloudEvents HTTP emitter: a client that
// POSTs events to a fixed target (the Knative Broker ingress), instrumented with
// the CloudEvents OpenTelemetry observability service so send spans join the
// trace. It lives in the platform layer; the bridge feature declares the minimal
// Emitter interface it consumes.
package ceclient

import (
	"context"
	"fmt"

	ceotel "github.com/cloudevents/sdk-go/observability/opentelemetry/v2/client"
	cloudevents "github.com/cloudevents/sdk-go/v2"
	cehttp "github.com/cloudevents/sdk-go/v2/protocol/http"
)

// Emitter posts CloudEvents to a fixed target over HTTP.
type Emitter struct {
	client cloudevents.Client
}

// New builds an Emitter targeting brokerURL (the Broker ingress path URL).
func New(brokerURL string) (*Emitter, error) {
	c, err := ceotel.NewClientHTTP([]cehttp.Option{cehttp.WithTarget(brokerURL)}, nil)
	if err != nil {
		return nil, fmt.Errorf("building cloudevents client: %w", err)
	}
	return &Emitter{client: c}, nil
}

// Send posts event to the configured target and returns an error unless the sink
// ACKs it (a Knative Broker replies 202 Accepted).
func (e *Emitter) Send(ctx context.Context, event cloudevents.Event) error {
	if result := e.client.Send(ctx, event); !cloudevents.IsACK(result) {
		return fmt.Errorf("broker did not accept event: %w", result)
	}
	return nil
}
