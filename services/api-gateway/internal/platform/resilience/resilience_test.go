package resilience

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	orderv1 "github.com/dpcat237/kilao/proto/gen/order/v1"
)

// fakeInner is a hand-written fake satisfying the package-local inner interface.
// It counts CreateOrder invocations and lets each test drive the returned result.
type fakeInner struct {
	calls    atomic.Int32
	resp     *orderv1.CreateOrderResponse
	err      error
	blockFor time.Duration // if >0, the call sleeps (honouring ctx) before returning.
}

func (f *fakeInner) CreateOrder(ctx context.Context, _ *orderv1.CreateOrderRequest, _ ...grpc.CallOption) (*orderv1.CreateOrderResponse, error) {
	f.calls.Add(1)
	if f.blockFor > 0 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(f.blockFor):
		}
	}
	return f.resp, f.err
}

func (f *fakeInner) GetOrder(_ context.Context, _ *orderv1.GetOrderRequest, _ ...grpc.CallOption) (*orderv1.GetOrderResponse, error) {
	f.calls.Add(1)
	return nil, f.err
}

// fastSettings gives a large timeout and tiny backoff so retry timing is quick.
func fastSettings(retries int, threshold uint32) Settings {
	return Settings{
		Timeout:          time.Second,
		Retries:          retries,
		BackoffBase:      time.Millisecond,
		BreakerThreshold: threshold,
		BreakerTimeout:   time.Minute,
	}
}

func TestClient_Success_PassesThrough(t *testing.T) {
	fake := &fakeInner{resp: &orderv1.CreateOrderResponse{OrderId: "ord_1"}}
	c := New(fake, fastSettings(2, 3))

	resp, err := c.CreateOrder(context.Background(), &orderv1.CreateOrderRequest{})

	require.NoError(t, err)
	require.Equal(t, "ord_1", resp.GetOrderId())
	require.Equal(t, int32(1), fake.calls.Load(), "success must not retry")
}

func TestClient_Timeout_ReturnsAtDeadline(t *testing.T) {
	// The attempt blocks longer than the per-attempt timeout; with 0 retries the
	// call returns a context deadline error at the deadline, not later.
	fake := &fakeInner{blockFor: time.Second, resp: &orderv1.CreateOrderResponse{}}
	cfg := fastSettings(0, 3)
	cfg.Timeout = 50 * time.Millisecond
	c := New(fake, cfg)

	start := time.Now()
	_, err := c.CreateOrder(context.Background(), &orderv1.CreateOrderRequest{})
	elapsed := time.Since(start)

	require.Error(t, err)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Less(t, elapsed, 500*time.Millisecond, "must return near the deadline")
}

func TestClient_Retry_InvokesOnePlusRetriesThenGivesUp(t *testing.T) {
	wantErr := errors.New("downstream boom")
	fake := &fakeInner{err: wantErr}
	const retries = 2
	c := New(fake, fastSettings(retries, 99)) // high threshold so breaker stays closed

	_, err := c.CreateOrder(context.Background(), &orderv1.CreateOrderRequest{})

	require.ErrorIs(t, err, wantErr)
	require.Equal(t, int32(1+retries), fake.calls.Load(), "must attempt exactly 1+retries times")
}

func TestClient_BreakerOpens_FastFailsWithoutInner(t *testing.T) {
	fake := &fakeInner{err: errors.New("downstream boom")}
	const threshold = 3
	// No retries so each call is exactly one breaker observation.
	c := New(fake, fastSettings(0, threshold))

	// Drive `threshold` consecutive logical failures to trip the breaker.
	for i := 0; i < threshold; i++ {
		_, err := c.CreateOrder(context.Background(), &orderv1.CreateOrderRequest{})
		require.Error(t, err)
	}
	require.Equal(t, int32(threshold), fake.calls.Load())

	// The next call must fast-fail with ErrCircuitOpen WITHOUT touching the inner.
	_, err := c.CreateOrder(context.Background(), &orderv1.CreateOrderRequest{})
	require.ErrorIs(t, err, ErrCircuitOpen)
	require.Equal(t, int32(threshold), fake.calls.Load(), "open circuit must not invoke the inner client")
}

func TestClient_CtxCancelled_HonouredDuringBackoff(t *testing.T) {
	fake := &fakeInner{err: errors.New("boom")}
	cfg := fastSettings(5, 99)
	cfg.BackoffBase = 100 * time.Millisecond
	c := New(fake, cfg)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	_, err := c.CreateOrder(ctx, &orderv1.CreateOrderRequest{})

	require.Error(t, err)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	// It must have stopped early rather than running all 6 attempts.
	require.Less(t, fake.calls.Load(), int32(6))
}
