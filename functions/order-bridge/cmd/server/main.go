// Command server is the order-bridge composition root: it loads config, wires
// tracing and the CloudEvents emitter, subscribes to order.created over core
// NATS, and forwards each event to the Knative Broker until signalled. It runs
// as an always-on Deployment.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	nethttp "net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/dpcat237/kilao/pkg/events"
	"github.com/dpcat237/kilao/pkg/otel"

	"github.com/dpcat237/kilao/functions/order-bridge/config"
	"github.com/dpcat237/kilao/functions/order-bridge/internal/feature/bridge"
	"github.com/dpcat237/kilao/functions/order-bridge/internal/platform/ceclient"
	"github.com/dpcat237/kilao/functions/order-bridge/internal/platform/httpserver"
	"github.com/dpcat237/kilao/functions/order-bridge/internal/platform/natsclient"
)

const serviceName = "order-bridge"

func main() {
	if err := run(); err != nil {
		slog.Error("order-bridge exited with error", slog.Any("err", err))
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

	emitter, err := ceclient.New(cfg.Broker.URL)
	if err != nil {
		return fmt.Errorf("building cloudevents emitter: %w", err)
	}

	subscriber, err := natsclient.New(cfg.NATS.URL, serviceName)
	if err != nil {
		return fmt.Errorf("connecting to NATS: %w", err)
	}
	defer subscriber.Stop()

	if err := subscriber.Subscribe(events.SubjectOrderCreated, bridge.NewHandler(emitter)); err != nil {
		return fmt.Errorf("subscribing to %s: %w", events.SubjectOrderCreated, err)
	}

	srv := &nethttp.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Server.Port),
		Handler:           httpserver.NewHandler(subscriber),
		ReadHeaderTimeout: 5 * time.Second,
	}

	serveErr := make(chan error, 1)
	go func() {
		slog.LogAttrs(ctx, slog.LevelInfo, "order-bridge serving",
			slog.String("addr", srv.Addr),
			slog.String("nats_url", cfg.NATS.URL),
			slog.String("broker_url", cfg.Broker.URL),
		)
		serveErr <- srv.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		slog.Info("shutdown signal received, stopping order-bridge")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("graceful shutdown: %w", err)
		}
		return nil
	case err := <-serveErr:
		if err != nil && !errors.Is(err, nethttp.ErrServerClosed) {
			return fmt.Errorf("serving HTTP: %w", err)
		}
		return nil
	}
}
