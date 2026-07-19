package order

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// fakeCache is a hand-written in-memory Cache fake.
type fakeCache struct {
	data    map[string]string
	getErr  error
	setErr  error
	getHits int
	setHits int
}

func newFakeCache() *fakeCache { return &fakeCache{data: map[string]string{}} }

func (f *fakeCache) Get(_ context.Context, key string) (string, bool, error) {
	f.getHits++
	if f.getErr != nil {
		return "", false, f.getErr
	}
	v, ok := f.data[key]
	return v, ok, nil
}

func (f *fakeCache) Set(_ context.Context, key, value string, _ time.Duration) error {
	f.setHits++
	if f.setErr != nil {
		return f.setErr
	}
	f.data[key] = value
	return nil
}

// fakeStore is a hand-written Store fake counting GetByID calls.
type fakeStore struct {
	orders   map[string]Order
	getCalls int
}

func newFakeStore() *fakeStore { return &fakeStore{orders: map[string]Order{}} }

func (f *fakeStore) Insert(_ context.Context, o Order) error {
	f.orders[o.ID] = o
	return nil
}

func (f *fakeStore) GetByID(_ context.Context, id string) (Order, error) {
	f.getCalls++
	o, ok := f.orders[id]
	if !ok {
		return Order{}, ErrNotFound
	}
	return o, nil
}

func newHandlerForTest(store Store, c Cache) *Handler {
	return NewHandler(nil, nil, store, c, time.Minute, Fault{})
}

func TestGet_CacheMiss_LoadsFromStoreAndPopulatesCache(t *testing.T) {
	store := newFakeStore()
	want := Order{ID: "ord_1", CustomerID: "cust_1", AmountCents: 4200, Status: "CONFIRMED", PaymentID: "pay_1"}
	store.orders[want.ID] = want
	c := newFakeCache()
	h := newHandlerForTest(store, c)

	got, err := h.get(context.Background(), "ord_1")

	require.NoError(t, err)
	require.Equal(t, want, got)
	require.Equal(t, 1, store.getCalls, "miss must load from the store")
	require.Equal(t, 1, c.setHits, "miss must populate the cache")

	var cached Order
	require.NoError(t, json.Unmarshal([]byte(c.data[cacheKey("ord_1")]), &cached))
	require.Equal(t, want, cached)
}

func TestGet_CacheHit_SkipsStore(t *testing.T) {
	store := newFakeStore()
	want := Order{ID: "ord_2", CustomerID: "cust_2", AmountCents: 100, Status: "CONFIRMED", PaymentID: "pay_2"}
	c := newFakeCache()
	body, err := json.Marshal(want)
	require.NoError(t, err)
	c.data[cacheKey("ord_2")] = string(body)
	h := newHandlerForTest(store, c)

	got, err := h.get(context.Background(), "ord_2")

	require.NoError(t, err)
	require.Equal(t, want, got)
	require.Equal(t, 0, store.getCalls, "hit must not touch the store")
	require.Equal(t, 0, c.setHits, "hit must not re-populate the cache")
}

func TestGet_MissingOrder_ReturnsErrNotFound(t *testing.T) {
	store := newFakeStore() // empty
	c := newFakeCache()
	h := newHandlerForTest(store, c)

	_, err := h.get(context.Background(), "missing")

	require.ErrorIs(t, err, ErrNotFound)
	require.Equal(t, 1, store.getCalls)
	require.Equal(t, 0, c.setHits, "a not-found order must not be cached")
}

func TestGet_CacheGetError_FallsBackToStore(t *testing.T) {
	store := newFakeStore()
	want := Order{ID: "ord_3", CustomerID: "cust_3", AmountCents: 55, Status: "CONFIRMED"}
	store.orders[want.ID] = want
	c := newFakeCache()
	c.getErr = errors.New("redis down")
	h := newHandlerForTest(store, c)

	got, err := h.get(context.Background(), "ord_3")

	require.NoError(t, err)
	require.Equal(t, want, got)
	require.Equal(t, 1, store.getCalls, "a cache read failure must fall back to the store")
}
