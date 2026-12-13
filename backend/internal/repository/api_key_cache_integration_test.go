//go:build integration

package repository

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
)

type ApiKeyCacheSuite struct {
	IntegrationRedisSuite
}

func (s *ApiKeyCacheSuite) TestCreateAttemptCount() {
	tests := []struct {
		name string
		fn   func(ctx context.Context, rdb *redis.Client, cache *apiKeyCache)
	}{
		{
			name: "missing_key_returns_zero_nil",
			fn: func(ctx context.Context, rdb *redis.Client, cache *apiKeyCache) {
				userID := int64(1)

				count, err := cache.GetCreateAttemptCount(ctx, userID)

				require.NoError(s.T(), err, "expected nil error for missing key")
				require.Equal(s.T(), 0, count, "expected zero count for missing key")
			},
		},
		{
			name: "increment_increases_count_and_sets_ttl",
			fn: func(ctx context.Context, rdb *redis.Client, cache *apiKeyCache) {
				userID := int64(1)
				key := fmt.Sprintf("%s%d", apiKeyRateLimitKeyPrefix, userID)

				require.NoError(s.T(), cache.IncrementCreateAttemptCount(ctx, userID), "IncrementCreateAttemptCount")
				require.NoError(s.T(), cache.IncrementCreateAttemptCount(ctx, userID), "IncrementCreateAttemptCount 2")

				count, err := cache.GetCreateAttemptCount(ctx, userID)
				require.NoError(s.T(), err, "GetCreateAttemptCount")
				require.Equal(s.T(), 2, count, "count mismatch")

				ttl, err := rdb.TTL(ctx, key).Result()
				require.NoError(s.T(), err, "TTL")
				s.AssertTTLWithin(ttl, 1*time.Second, apiKeyRateLimitDuration)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			// 每个 case 重新获取隔离资源
			rdb := testRedis(s.T())
			cache := &apiKeyCache{rdb: rdb}
			ctx := context.Background()

			tt.fn(ctx, rdb, cache)
		})
	}
}

func (s *ApiKeyCacheSuite) TestDailyUsage() {
	tests := []struct {
		name string
		fn   func(ctx context.Context, rdb *redis.Client, cache *apiKeyCache)
	}{
		{
			name: "increment_increases_count",
			fn: func(ctx context.Context, rdb *redis.Client, cache *apiKeyCache) {
				dailyKey := "daily:sk-test"

				require.NoError(s.T(), cache.IncrementDailyUsage(ctx, dailyKey), "IncrementDailyUsage")
				require.NoError(s.T(), cache.IncrementDailyUsage(ctx, dailyKey), "IncrementDailyUsage 2")

				n, err := rdb.Get(ctx, dailyKey).Int()
				require.NoError(s.T(), err, "Get dailyKey")
				require.Equal(s.T(), 2, n, "expected daily usage=2")
			},
		},
		{
			name: "set_expiry_sets_ttl",
			fn: func(ctx context.Context, rdb *redis.Client, cache *apiKeyCache) {
				dailyKey := "daily:sk-test-expiry"

				require.NoError(s.T(), cache.IncrementDailyUsage(ctx, dailyKey))
				require.NoError(s.T(), cache.SetDailyUsageExpiry(ctx, dailyKey, 1*time.Hour), "SetDailyUsageExpiry")

				ttl, err := rdb.TTL(ctx, dailyKey).Result()
				require.NoError(s.T(), err, "TTL dailyKey")
				require.Greater(s.T(), ttl, time.Duration(0), "expected ttl > 0")
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			rdb := testRedis(s.T())
			cache := &apiKeyCache{rdb: rdb}
			ctx := context.Background()

			tt.fn(ctx, rdb, cache)
		})
	}
}

func TestApiKeyCacheSuite(t *testing.T) {
	suite.Run(t, new(ApiKeyCacheSuite))
}

type authPipelineCounter struct{ calls atomic.Int32 }

func (h *authPipelineCounter) DialHook(next redis.DialHook) redis.DialHook          { return next }
func (h *authPipelineCounter) ProcessHook(next redis.ProcessHook) redis.ProcessHook { return next }
func (h *authPipelineCounter) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return func(ctx context.Context, cmds []redis.Cmder) error {
		if len(cmds) > 0 && cmds[0].Name() == "del" {
			h.calls.Add(1)
		}
		return next(ctx, cmds)
	}
}

type authBatchKeyRepo struct {
	service.APIKeyRepository
	keys []string
}

func (r authBatchKeyRepo) ListKeysByUserID(context.Context, int64) ([]string, error) {
	return r.keys, nil
}

func TestAuthCacheBatchRedis(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	rdb := testRedis(t)
	counter := new(authPipelineCounter)
	rdb.AddHook(counter)
	sub := rdb.Subscribe(ctx, authCacheInvalidateChannel)
	defer sub.Close()
	_, err := sub.Receive(ctx)
	require.NoError(t, err)
	repo := authBatchKeyRepo{}
	var stored []string
	for i := range 205 {
		key := fmt.Sprintf("batch-test-%d", i)
		repo.keys = append(repo.keys, key)
		redisKey := apiKeyAuthCacheKey(baselineV0219AuthCacheKey(key))
		stored = append(stored, redisKey)
		require.NoError(t, rdb.Set(ctx, redisKey, "fixture", time.Minute).Err())
	}
	before, err := rdb.MGet(ctx, stored...).Result()
	require.NoError(t, err)
	require.Len(t, before, len(stored))
	for _, value := range before {
		require.Equal(t, "fixture", value)
	}
	svc := service.NewAPIKeyService(repo, nil, nil, nil, nil, NewAPIKeyCache(rdb), nil)
	svc.InvalidateAuthCacheByUserID(ctx, 1)
	require.EqualValues(t, 3, counter.calls.Load())
	entries, err := rdb.MGet(ctx, stored...).Result()
	require.NoError(t, err)
	require.Equal(t, make([]any, len(stored)), entries)
	messages := sub.Channel()
	for _, key := range repo.keys {
		select {
		case msg := <-messages:
			require.NotNil(t, msg)
			require.Equal(t, baselineV0219AuthCacheKey(key), msg.Payload)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}
