//go:build unit

package repository

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2/server"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestBillingCacheGenerationCaptureSocketDeadline(t *testing.T) {
	mr, cache, _ := newInflightTestEnv(t, false, 60)
	ctx := t.Context()
	require.False(t, cache.rdb.Options().ContextTimeoutEnabled)
	// Load the script and establish a connection before simulating a stalled reply.
	cache.ForBillingWrite(ctx, 1, 0, 0)
	entered := make(chan struct{}, 1)
	mr.Server().SetPreHook(func(_ *server.Peer, name string, _ ...string) bool {
		if name == "EVALSHA" {
			select {
			case entered <- struct{}{}:
			default:
			}
			time.Sleep(800 * time.Millisecond)
		}
		return false
	})
	defer mr.Server().SetPreHook(nil)
	start := time.Now()
	limited, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	target := cache.ForBillingWrite(limited, 1, 0, 0)
	cancel()
	require.Len(t, entered, 1)
	require.Less(t, time.Since(start), 600*time.Millisecond)
	mr.Server().SetPreHook(nil)
	// A timed-out capture cannot refill stale data, and ordinary operations
	// still use the original pool and its own timeouts.
	require.NoError(t, target.SetUserBalance(ctx, 1, 10))
	_, err := cache.GetUserBalance(ctx, 1)
	require.ErrorIs(t, err, redis.Nil)
	require.NoError(t, cache.SetUserBalance(ctx, 1, 20))
	value, err := cache.GetUserBalance(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, 20.0, value)
}

type billingGenerationUserRepo struct {
	service.UserRepository
	reads            atomic.Int32
	started, release chan struct{}
}

func (r *billingGenerationUserRepo) GetByID(ctx context.Context, userID int64) (*service.User, error) {
	if r.reads.Add(1) == 1 {
		close(r.started)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-r.release:
			return &service.User{ID: userID, Balance: 100}, nil
		}
	}
	return &service.User{ID: userID, Balance: 99}, nil
}

func TestBillingCacheGenerationSplitsInflightReadAfterCharge(t *testing.T) {
	mr, cache, _ := newInflightTestEnv(t, false, 60)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	remote := NewBillingCache(client)
	repo := &billingGenerationUserRepo{started: make(chan struct{}), release: make(chan struct{})}
	svc := service.NewBillingCacheService(cache, repo, nil, nil, nil, nil, &config.Config{}, nil)
	t.Cleanup(svc.Stop)
	ctx := t.Context()
	read := func() <-chan float64 {
		done := make(chan float64, 1)
		go func() {
			n, _ := svc.GetUserBalance(ctx, 1)
			done <- n
		}()
		return done
	}
	old := read()
	<-repo.started
	require.NoError(t, remote.InvalidateUserBalance(ctx, 1))
	var n float64
	select {
	case n = <-read():
	case <-time.After(time.Second):
	}
	close(repo.release)
	require.Equal(t, 100.0, <-old)
	require.Equal(t, 99.0, n, "a post-commit request must not share a pre-commit singleflight result")
	svc.Stop() // drain both real cache writes, including the delayed old fill
	balance, err := remote.GetUserBalance(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, 99.0, balance)
}

func TestBillingCacheGenerationAcrossInstances(t *testing.T) {
	mr, first, _ := newInflightTestEnv(t, false, 60)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	second := &billingCache{rdb: client}
	ctx := t.Context()
	for _, tc := range []struct {
		name             string
		user, group, key int64
		load             func(service.BillingCache, float64) error
		read             func(service.BillingCache) (float64, error)
		delta            func(service.BillingCache) error
		invalidate       func(service.BillingCache) error
	}{
		{"balance", 1, 0, 0,
			func(c service.BillingCache, n float64) error { return c.SetUserBalance(ctx, 1, 100-n) },
			func(c service.BillingCache) (float64, error) { v, err := c.GetUserBalance(ctx, 1); return 100 - v, err },
			func(c service.BillingCache) error { return c.DeductUserBalance(ctx, 1, 1) },
			func(c service.BillingCache) error { return c.InvalidateUserBalance(ctx, 1) }},
		{"subscription", 1, 3, 0,
			func(c service.BillingCache, n float64) error {
				return c.SetSubscriptionCache(ctx, 1, 3, &service.SubscriptionCacheData{Status: "active", DailyUsage: n})
			},
			func(c service.BillingCache) (float64, error) {
				v, err := c.GetSubscriptionCache(ctx, 1, 3)
				if err != nil {
					return 0, err
				}
				return v.DailyUsage, nil
			},
			func(c service.BillingCache) error { return c.UpdateSubscriptionUsage(ctx, 1, 3, 1) },
			func(c service.BillingCache) error { return c.InvalidateSubscriptionCache(ctx, 1, 3) }},
		{"rate", 0, 0, 2,
			func(c service.BillingCache, n float64) error {
				return c.SetAPIKeyRateLimit(ctx, 2, &service.APIKeyRateLimitCacheData{Window7d: time.Now().Unix(), Usage7d: n})
			},
			func(c service.BillingCache) (float64, error) {
				v, err := c.GetAPIKeyRateLimit(ctx, 2)
				if err != nil {
					return 0, err
				}
				return v.Usage7d, nil
			},
			func(c service.BillingCache) error { return c.UpdateAPIKeyRateLimitUsage(ctx, 2, 1) },
			func(c service.BillingCache) error { return c.InvalidateAPIKeyRateLimit(ctx, 2) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			beforeSQL := func(c *billingCache) service.BillingCache { return c.ForBillingWrite(ctx, tc.user, tc.group, tc.key) }
			assertValue := func(want float64) {
				n, err := tc.read(second)
				require.NoError(t, err)
				require.InDelta(t, want, n, 1e-9)
			}
			assertMiss := func() {
				_, err := tc.read(second)
				require.ErrorIs(t, err, redis.Nil)
			}
			require.NoError(t, tc.invalidate(first))
			oldFill := beforeSQL(first)
			require.NoError(t, tc.invalidate(second)) // audio commit while SELECT is queued
			require.NoError(t, tc.load(oldFill, 1))
			assertMiss()
			require.NoError(t, tc.load(beforeSQL(second), 2))
			require.NoError(t, tc.delta(beforeSQL(first)))
			assertValue(3) // Ordinary delta in an unchanged generation.
			for _, committedBeforeReload := range []bool{true, false} {
				delayed := beforeSQL(first)
				require.NoError(t, tc.invalidate(second))
				reloaded := 4.0
				if committedBeforeReload {
					reloaded++
				}
				require.NoError(t, tc.load(beforeSQL(second), reloaded))
				require.NoError(t, tc.delta(delayed))
				// Either order is possible, so require another authoritative
				// read instead of guessing whether the SQL delta was included.
				assertMiss()
				require.NoError(t, tc.load(beforeSQL(second), 5))
				assertValue(5)
			}
			require.NoError(t, tc.invalidate(second))
			oldFill = beforeSQL(first)
			require.NoError(t, tc.delta(beforeSQL(second))) // SQL changed during cache miss
			require.NoError(t, tc.load(oldFill, 1))
			assertMiss()
			expired := beforeSQL(first)
			mr.FastForward(8 * 24 * time.Hour)
			require.NoError(t, tc.load(expired, 1))
			assertMiss()
			cancelled, cancel := context.WithCancel(ctx)
			cancel()
			unknown := first.ForBillingWrite(cancelled, tc.user, tc.group, tc.key)
			require.NoError(t, tc.load(unknown, 1))
			assertMiss()
			require.NoError(t, tc.load(beforeSQL(second), 5))
			require.NoError(t, tc.delta(unknown))
			assertMiss()
		})
	}
}
