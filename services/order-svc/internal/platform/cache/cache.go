// Package cache wires order-svc's Redis client for the cache-aside read path.
// It lives in the platform layer; the order feature declares the minimal Cache
// interface it consumes.
package cache

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// Client is the order-svc Redis client used for cache-aside reads.
type Client struct {
	rdb *redis.Client
}

// New builds a Redis client for addr and returns it plus a close func for
// graceful shutdown.
func New(addr string) (*Client, func(), error) {
	rdb := redis.NewClient(&redis.Options{Addr: addr})
	c := &Client{rdb: rdb}
	return c, func() { _ = rdb.Close() }, nil
}

// Ready reports whether Redis is reachable; it backs the readiness probe.
func (c *Client) Ready(ctx context.Context) bool {
	return c.rdb.Ping(ctx).Err() == nil
}

// Get returns the cached value for key. It reports found=false (nil error) on a
// cache miss, distinguishing an absent key from a transport failure.
func (c *Client) Get(ctx context.Context, key string) (value string, found bool, err error) {
	v, gErr := c.rdb.Get(ctx, key).Result()
	if gErr != nil {
		if errors.Is(gErr, redis.Nil) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("cache get %s: %w", key, gErr)
	}
	return v, true, nil
}

// Set stores value under key with the given ttl.
func (c *Client) Set(ctx context.Context, key, value string, ttl time.Duration) error {
	if err := c.rdb.Set(ctx, key, value, ttl).Err(); err != nil {
		return fmt.Errorf("cache set %s: %w", key, err)
	}
	return nil
}
