// Command server is the payment-svc composition root: it loads config, wires
// tracing, the gRPC server, and the payment feature, then serves until signalled.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"

	"github.com/dpcat237/kilao/pkg/otel"
	"github.com/dpcat237/kilao/services/payment-svc/config"
	"github.com/dpcat237/kilao/services/payment-svc/internal/feature/payment"
	"github.com/dpcat237/kilao/services/payment-svc/internal/platform/grpcserver"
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

	srv := grpcserver.New()
	payment.NewHandler().Register(srv)

	addr := fmt.Sprintf(":%d", cfg.Server.Port)
	lis, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listening on %s: %w", addr, err)
	}

	serveErr := make(chan error, 1)
	go func() {
		slog.LogAttrs(ctx, slog.LevelInfo, "payment-svc serving", slog.String("addr", addr))
		serveErr <- srv.Serve(lis)
	}()

	select {
	case <-ctx.Done():
		slog.Info("shutdown signal received, stopping gRPC server")
		srv.GracefulStop()
		return nil
	case err := <-serveErr:
		if err != nil {
			return fmt.Errorf("serving gRPC: %w", err)
		}
		return nil
	}
}
