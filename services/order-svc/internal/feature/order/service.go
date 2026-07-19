package order

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

// cacheKey returns the Redis key an order is cached under.
func cacheKey(id string) string {
	return "order:" + id
}

// get serves an order cache-aside: it checks the cache first, and on a miss
// loads from the store and populates the cache with the configured TTL. The
// hit/miss outcome is recorded as the cache.hit span attribute and logged, so
// the cached read is observable in the Jaeger trace.
func (h *Handler) get(ctx context.Context, id string) (Order, error) {
	span := trace.SpanFromContext(ctx)

	if raw, found, err := h.cache.Get(ctx, cacheKey(id)); err == nil && found {
		var o Order
		if uErr := json.Unmarshal([]byte(raw), &o); uErr == nil {
			span.SetAttributes(attribute.Bool("cache.hit", true))
			slog.LogAttrs(ctx, slog.LevelInfo, "order cache hit", slog.String("order_id", id))
			return o, nil
		}
		// A corrupt cache entry falls through to the store rather than failing.
	}

	span.SetAttributes(attribute.Bool("cache.hit", false))
	slog.LogAttrs(ctx, slog.LevelInfo, "order cache miss", slog.String("order_id", id))

	o, err := h.store.GetByID(ctx, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Order{}, ErrNotFound
		}
		return Order{}, fmt.Errorf("loading order %s: %w", id, err)
	}

	if body, mErr := json.Marshal(o); mErr == nil {
		if sErr := h.cache.Set(ctx, cacheKey(id), string(body), h.cacheTTL); sErr != nil {
			// A cache-population failure must not fail the read.
			slog.LogAttrs(ctx, slog.LevelWarn, "populating cache failed",
				slog.String("order_id", id), slog.Any("err", sErr))
		}
	}

	return o, nil
}
