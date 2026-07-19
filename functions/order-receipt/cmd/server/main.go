// Command server is the order-receipt composition root: it loads config, wires
// tracing, and runs a CloudEvents HTTP receiver until signalled. Deployed as a
// Knative Serving Service subscribed to the Broker via a Trigger, it scales to
// zero when idle and cold-starts when an event arrives.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	ceotel "github.com/cloudevents/sdk-go/observability/opentelemetry/v2/client"
	cehttp "github.com/cloudevents/sdk-go/v2/protocol/http"

	"github.com/dpcat237/kilao/pkg/otel"

	"github.com/dpcat237/kilao/functions/order-receipt/config"
	"github.com/dpcat237/kilao/functions/order-receipt/internal/feature/receipt"
)

const serviceName = "order-receipt"

func main() {
	if err := run(); err != nil {
		slog.Error("order-receipt exited with error", slog.Any("err", err))
		os.Exit(1)
	}
}

func run() error {
	slog.SetDefault(slog.Default().With(slog.String("service", serviceName)))

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	shutdownOTel, err := otel.Setup(ctx, serviceName, cfg.OTEL.Endpoint)
	if err != nil {
		return fmt.Errorf("setting up tracing: %w", err)
	}
	defer func() {
		if sErr := shutdownOTel(context.Background()); sErr != nil {
			slog.Error("shutting down tracer provider", slog.Any("err", sErr))
		}
	}()

	client, err := ceotel.NewClientHTTP([]cehttp.Option{cehttp.WithPort(cfg.Server.Port)}, nil)
	if err != nil {
		return fmt.Errorf("building cloudevents receiver: %w", err)
	}

	slog.LogAttrs(ctx, slog.LevelInfo, "order-receipt receiving",
		slog.Int("port", cfg.Server.Port),
	)

	// StartReceiver blocks until ctx is cancelled, then returns nil.
	if err := client.StartReceiver(ctx, receipt.NewHandler().Handle); err != nil {
		return fmt.Errorf("running cloudevents receiver: %w", err)
	}
	return nil
}
