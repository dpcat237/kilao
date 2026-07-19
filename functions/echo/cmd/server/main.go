// Command server is the echo function's composition root: it loads config, wires
// tracing, builds the HTTP handler, and serves REST until signalled. Deployed as
// a Knative Serving Service, it scales to zero when idle and cold-starts on the
// first request.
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

	"github.com/dpcat237/kilao/functions/echo/config"
	"github.com/dpcat237/kilao/functions/echo/internal/feature/echo"
	platformhttp "github.com/dpcat237/kilao/functions/echo/internal/platform/http"
)

const serviceName = "echo"

func main() {
	if err := run(); err != nil {
		slog.Error("echo exited with error", slog.Any("err", err))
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

	handler := platformhttp.NewHandler(serviceName, echo.NewHandler())

	srv := &nethttp.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Server.Port),
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	serveErr := make(chan error, 1)
	go func() {
		slog.LogAttrs(ctx, slog.LevelInfo, "echo serving", slog.String("addr", srv.Addr))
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
