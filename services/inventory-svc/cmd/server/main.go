// Command server is the inventory-svc composition root: it loads config, wires
// tracing, sets up the JetStream durable consumer for order.created, and serves
// REST health endpoints until signalled.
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
	"github.com/dpcat237/kilao/services/inventory-svc/config"
	"github.com/dpcat237/kilao/services/inventory-svc/internal/feature/reservation"
	"github.com/dpcat237/kilao/services/inventory-svc/internal/platform/httpserver"
	"github.com/dpcat237/kilao/services/inventory-svc/internal/platform/jetstream"
	"github.com/dpcat237/kilao/services/inventory-svc/internal/platform/natsclient"
)

const serviceName = "inventory-svc"

func main() {
	if err := run(); err != nil {
		slog.Error("inventory-svc exited with error", slog.Any("err", err))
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

	publisher, closePublisher, err := natsclient.New(cfg.NATS.URL, serviceName+"-publisher")
	if err != nil {
		return fmt.Errorf("setting up nats publisher: %w", err)
	}
	defer closePublisher()

	filterSubjects := []string{events.SubjectReserveInventory, events.SubjectReleaseInventory}
	consumer, cons, err := jetstream.Setup(ctx, cfg.NATS.URL, serviceName, cfg.JetStream.Stream, filterSubjects, cfg.JetStream.Consumer)
	if err != nil {
		return fmt.Errorf("setting up jetstream consumer: %w", err)
	}
	defer consumer.Stop()

	if err := consumer.Start(cons, reservation.NewHandler(publisher)); err != nil {
		return fmt.Errorf("starting consumer: %w", err)
	}

	srv := &nethttp.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Server.Port),
		Handler:           httpserver.NewHandler(consumer),
		ReadHeaderTimeout: 5 * time.Second,
	}

	serveErr := make(chan error, 1)
	go func() {
		slog.LogAttrs(ctx, slog.LevelInfo, "inventory-svc serving",
			slog.String("addr", srv.Addr),
			slog.String("nats_url", cfg.NATS.URL),
			slog.String("stream", cfg.JetStream.Stream),
			slog.String("consumer", cfg.JetStream.Consumer),
		)
		serveErr <- srv.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		slog.Info("shutdown signal received, stopping inventory-svc")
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
