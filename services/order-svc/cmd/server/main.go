// Command server is the order-svc composition root: it loads config, wires
// tracing, Postgres, Redis, the gRPC server, the transactional-outbox relay, and
// the orchestration saga coordinator (a JetStream durable consumer of the four
// saga reply subjects).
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

	"github.com/dpcat237/kilao/pkg/events"
	"github.com/dpcat237/kilao/pkg/otel"
	"github.com/dpcat237/kilao/services/order-svc/config"
	"github.com/dpcat237/kilao/services/order-svc/internal/feature/order"
	"github.com/dpcat237/kilao/services/order-svc/internal/platform/cache"
	"github.com/dpcat237/kilao/services/order-svc/internal/platform/db"
	"github.com/dpcat237/kilao/services/order-svc/internal/platform/grpcserver"
	"github.com/dpcat237/kilao/services/order-svc/internal/platform/jetstream"
	"github.com/dpcat237/kilao/services/order-svc/internal/platform/natsclient"
	"github.com/dpcat237/kilao/services/order-svc/internal/platform/outbox"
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
	order.NewHandler(repo, redisCache, cfg.Cache.TTL, order.Fault{
		Enabled: cfg.Fault.Enabled,
		Mode:    cfg.Fault.Mode,
		Delay:   cfg.Fault.Delay,
	}).Register(srv)

	// The transactional-outbox relay drains committed-but-unpublished events on
	// its own poll loop, tied to the server context so it stops on shutdown.
	relay := outbox.NewRelay(
		outboxStore{repo: repo},
		publisher,
		cfg.Outbox.PollInterval,
		outbox.Fault{Enabled: cfg.Outbox.Fault.Enabled},
	)
	go relay.Run(ctx)

	// The saga coordinator consumes the four reply subjects and drives each order
	// to CONFIRMED or CANCELLED. It is wired into the platform JetStream consumer
	// via the consumer-defined MessageHandler interface (the coordinator lives in
	// the feature package and never touches platform; depguard holds).
	coordinator := order.NewCoordinator(publisher, repo)
	replySubjects := []string{
		events.SubjectInventoryReserved,
		events.SubjectInventoryFailed,
		events.SubjectPaymentCharged,
		events.SubjectPaymentFailed,
	}
	consumer, cons, err := jetstream.Setup(ctx, cfg.NATS.URL, serviceName+"-saga",
		cfg.JetStream.Stream, replySubjects, cfg.JetStream.Consumer)
	if err != nil {
		return fmt.Errorf("setting up saga consumer: %w", err)
	}
	defer consumer.Stop()
	if err := consumer.Start(cons, coordinator); err != nil {
		return fmt.Errorf("starting saga consumer: %w", err)
	}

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
			slog.String("stream", cfg.JetStream.Stream),
			slog.String("consumer", cfg.JetStream.Consumer),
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

// outboxStore adapts the order repo to the outbox.Store interface, mapping the
// feature's OutboxRow to the platform's Row. It keeps the outbox package
// feature-agnostic (depguard forbids platform → feature imports); this
// composition root is the only place both layers meet.
type outboxStore struct {
	repo *order.Repo
}

// FetchUnsent returns unsent outbox rows as outbox.Row values.
func (s outboxStore) FetchUnsent(ctx context.Context, limit int) ([]outbox.Row, error) {
	rows, err := s.repo.FetchUnsentOutbox(ctx, limit)
	if err != nil {
		return nil, err
	}
	out := make([]outbox.Row, len(rows))
	for i, r := range rows {
		out[i] = outbox.Row{ID: r.ID, Subject: r.Subject, Headers: r.Headers, Payload: r.Payload}
	}
	return out, nil
}

// MarkSent marks the outbox row with the given id as published.
func (s outboxStore) MarkSent(ctx context.Context, id string) error {
	return s.repo.MarkOutboxSent(ctx, id)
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
