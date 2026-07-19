// Command server is the order-svc composition root: it loads config, wires
// tracing, the payment client, Postgres, Redis, the gRPC server, and the order
// feature.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	grpchealth "google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"

	"github.com/dpcat237/kilao/pkg/otel"
	"github.com/dpcat237/kilao/services/order-svc/config"
	"github.com/dpcat237/kilao/services/order-svc/internal/feature/order"
	"github.com/dpcat237/kilao/services/order-svc/internal/platform/cache"
	"github.com/dpcat237/kilao/services/order-svc/internal/platform/db"
	"github.com/dpcat237/kilao/services/order-svc/internal/platform/grpcserver"
	"github.com/dpcat237/kilao/services/order-svc/internal/platform/natsclient"
	"github.com/dpcat237/kilao/services/order-svc/migrations"
)

const serviceName = "order-svc"

func main() {
	if err := run(); err != nil {
		slog.Error("order-svc exited with error", slog.Any("err", err))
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

	paymentClient, closePayment, err := grpcserver.DialPayment(cfg.PaymentSvc.Addr)
	if err != nil {
		return fmt.Errorf("connecting to payment service: %w", err)
	}
	defer func() {
		if cErr := closePayment(); cErr != nil {
			slog.Error("closing payment client", slog.Any("err", cErr))
		}
	}()

	publisher, closeNATS, err := natsclient.New(cfg.NATS.URL, serviceName)
	if err != nil {
		return fmt.Errorf("connecting to NATS: %w", err)
	}
	defer closeNATS()

	pool, closePool, err := db.Open(ctx, cfg.DB.DSN)
	if err != nil {
		return fmt.Errorf("opening database: %w", err)
	}
	defer closePool()

	// Apply schema migrations before serving so the repo never hits a missing
	// table; safe with replicaCount=1 (no concurrent-migration race).
	if err := db.Migrate(cfg.DB.DSN, migrations.FS); err != nil {
		return fmt.Errorf("running migrations: %w", err)
	}

	redisCache, closeCache, err := cache.New(cfg.Redis.Addr)
	if err != nil {
		return fmt.Errorf("opening cache: %w", err)
	}
	defer closeCache()

	srv, healthSrv := grpcserver.New()
	repo := order.NewRepo(pool)
	order.NewHandler(paymentClient, publisher, repo, redisCache, cfg.Cache.TTL, order.Fault{
		Enabled: cfg.Fault.Enabled,
		Mode:    cfg.Fault.Mode,
		Delay:   cfg.Fault.Delay,
	}).Register(srv)

	// Readiness stays NOT_SERVING until Postgres, Redis, and NATS are all
	// reachable; api-gateway's native gRPC readiness probe gates traffic on it.
	go updateReadiness(ctx, healthSrv, pool, redisCache, publisher)

	addr := fmt.Sprintf(":%d", cfg.Server.Port)
	lis, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listening on %s: %w", addr, err)
	}

	serveErr := make(chan error, 1)
	go func() {
		slog.LogAttrs(ctx, slog.LevelInfo, "order-svc serving",
			slog.String("addr", addr),
			slog.String("payment_addr", cfg.PaymentSvc.Addr),
		)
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

// readinessChecker is a dependency whose reachability gates readiness.
type readinessChecker interface {
	Ready(ctx context.Context) bool
}

// updateReadiness periodically flips the gRPC serving status from the health of
// the backing dependencies until ctx is cancelled.
func updateReadiness(ctx context.Context, hs *grpchealth.Server, pool *db.Pool, c readinessChecker, pub interface{ Ready() bool }) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	check := func() {
		pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		ready := db.Ready(pingCtx, pool) && c.Ready(pingCtx) && pub.Ready()
		st := healthpb.HealthCheckResponse_NOT_SERVING
		if ready {
			st = healthpb.HealthCheckResponse_SERVING
		}
		hs.SetServingStatus("", st)
	}

	check()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			check()
		}
	}
}
