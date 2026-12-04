package testutil

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/upstreamrefusal"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

// NewRedisGatewayCache returns a real Redis-backed gateway cache for tests.
func NewRedisGatewayCache(t *testing.T) service.GatewayCache {
	t.Helper()

	return repository.NewGatewayCache(newRedisClient(t))
}

// NewRedisUpstreamRefusal returns a cooldown service backed by Redis for tests.
func NewRedisUpstreamRefusal(t *testing.T) *upstreamrefusal.Service {
	t.Helper()

	rules := upstreamrefusal.NewService(newRedisClient(t))
	t.Cleanup(func() {
		if err := rules.Close(); err != nil {
			t.Errorf("close upstream refusal cooldown service: %v", err)
		}
	})
	return rules
}

func newRedisClient(t *testing.T) *redis.Client {
	t.Helper()

	redisServer := miniredis.RunT(t)
	redisClient := redis.NewClient(&redis.Options{Addr: redisServer.Addr()})
	t.Cleanup(func() { _ = redisClient.Close() })
	return redisClient
}
