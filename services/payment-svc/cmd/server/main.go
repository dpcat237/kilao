// Command server is the payment-svc composition root: it loads config, wires
// tracing, the gRPC server (sync Charge RPC), and the NATS/JetStream saga charge
// consumer, then serves both until signalled.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"

	"github.com/dpcat237/kilao/pkg/events"
	"github.com/dpcat237/kilao/pkg/otel"
	"github.com/dpcat237/kilao/services/payment-svc/config"
	"github.com/dpcat237/kilao/services/payment-svc/internal/feature/payment"
	"github.com/dpcat237/kilao/services/payment-svc/internal/platform/grpcserver"
	"github.com/dpcat237/kilao/services/payment-svc/internal/platform/jetstream"
	"github.com/dpcat237/kilao/services/payment-svc/internal/platform/natsclient"
)

const serviceName = "payment-svc"

func main() {
	if err := run(); err != nil {
		slog.Error("payment-svc exited with error", slog.Any("err", err))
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

	filterSubjects := []string{events.SubjectChargePayment}
	consumer, cons, err := jetstream.Setup(ctx, cfg.NATS.URL, serviceName, cfg.JetStream.Stream, filterSubjects, cfg.JetStream.Consumer)
	if err != nil {
		return fmt.Errorf("setting up jetstream consumer: %w", err)
	}
	defer consumer.Stop()

	chargeHandler := payment.NewChargeHandler(publisher, payment.Fault{Enabled: cfg.Fault.Enabled, Mode: cfg.Fault.Mode})
	if err := consumer.Start(cons, chargeHandler); err != nil {
		return fmt.Errorf("starting consumer: %w", err)
	}

	srv := grpcserver.New()
	payment.NewHandler().Register(srv)

	addr := fmt.Sprintf(":%d", cfg.Server.Port)
	lis, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listening on %s: %w", addr, err)
	}

	serveErr := make(chan error, 1)
	go func() {
		slog.LogAttrs(ctx, slog.LevelInfo, "payment-svc serving",
			slog.String("addr", addr),
			slog.String("nats_url", cfg.NATS.URL),
			slog.String("stream", cfg.JetStream.Stream),
			slog.String("consumer", cfg.JetStream.Consumer),
		)
		serveErr <- srv.Serve(lis)
	}()

	select {
	case <-ctx.Done():
		slog.Info("shutdown signal received, stopping payment-svc")
		srv.GracefulStop()
		return nil
	case err := <-serveErr:
		if err != nil && !errors.Is(err, net.ErrClosed) {
			return fmt.Errorf("serving gRPC: %w", err)
		}
		return nil
	}
}
