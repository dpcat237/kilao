// Command server is the api-gateway composition root: it loads config, wires
// tracing, the order gRPC client, the HTTP router, and serves REST until signalled.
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

	"github.com/dpcat237/kilao/pkg/otel"
	"github.com/dpcat237/kilao/services/api-gateway/config"
	"github.com/dpcat237/kilao/services/api-gateway/internal/feature/order"
	"github.com/dpcat237/kilao/services/api-gateway/internal/platform/grpcclient"
	platformhttp "github.com/dpcat237/kilao/services/api-gateway/internal/platform/http"
	"github.com/dpcat237/kilao/services/api-gateway/internal/platform/resilience"
)

const serviceName = "api-gateway"

func main() {
	if err := run(); err != nil {
		slog.Error("api-gateway exited with error", slog.Any("err", err))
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

	orderClient, closeOrder, err := grpcclient.DialOrder(cfg.OrderSvc.Addr)
	if err != nil {
		return fmt.Errorf("connecting to order service: %w", err)
	}
	defer func() {
		if cErr := closeOrder(); cErr != nil {
			slog.Error("closing order client", slog.Any("err", cErr))
		}
	}()

	// Decorate the downstream client with the timeout+retry+circuit-breaker
	// policy. resilientClient structurally satisfies order.Client.
	resilientClient := resilience.New(orderClient, resilience.Settings{
		Timeout:          cfg.Resilience.Timeout,
		Retries:          cfg.Resilience.Retries,
		BackoffBase:      cfg.Resilience.BackoffBase,
		BreakerThreshold: cfg.Resilience.BreakerThreshold,
		BreakerTimeout:   cfg.Resilience.BreakerTimeout,
	})

	// Log only the PRESENCE of the ESO-materialised token, never its value.
	slog.LogAttrs(ctx, slog.LevelInfo, "downstream token loaded",
		slog.Bool("present", cfg.DownstreamToken != ""),
	)

	handler := platformhttp.NewHandler(cfg.RateLimit.RPS, cfg.RateLimit.Burst, order.NewHandler(resilientClient))

	srv := &nethttp.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Server.Port),
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	serveErr := make(chan error, 1)
	go func() {
		slog.LogAttrs(ctx, slog.LevelInfo, "api-gateway serving",
			slog.String("addr", srv.Addr),
			slog.String("order_addr", cfg.OrderSvc.Addr),
		)
		serveErr <- srv.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		slog.Info("shutdown signal received, stopping HTTP server")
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
