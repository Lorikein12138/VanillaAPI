//go:build unit

package service

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

type batchAuthCacheStub struct {
	authCacheStub
	batches  [][]string
	failures int
}

func (c *batchAuthCacheStub) InvalidateAuthCacheBatch(_ context.Context, keys []string) error {
	c.batches = append(c.batches, append([]string(nil), keys...))
	if len(c.batches) <= c.failures {
		return errors.New("redis unavailable")
	}
	return nil
}

func TestAuthCacheBulkInvalidation(t *testing.T) {
	for _, failures := range []int{0, 1, 2} {
		t.Run(fmt.Sprint(failures), func(t *testing.T) {
			cache := &batchAuthCacheStub{failures: failures}
			keys := []string{""}
			for i := range 205 {
				keys = append(keys, fmt.Sprintf("test-key-%d", i))
			}
			repo := &authRepoStub{listKeysByGroupID: func(context.Context, int64) ([]string, error) { return keys, nil }}
			svc := NewAPIKeyService(repo, nil, nil, nil, nil, cache, &config.Config{APIKeyAuth: config.APIKeyAuthCacheConfig{L1Size: 1000, L1TTLSeconds: 60, NegativeTTLSeconds: 30}})
			var hashed []string
			for _, k := range keys[1:] {
				hashed = append(hashed, svc.authCacheKey(k))
			}
			svc.setAuthCacheL1(hashed[0], &APIKeyAuthCacheEntry{})
			svc.setAuthCacheL1(hashed[204], &APIKeyAuthCacheEntry{NotFound: true})
			svc.authCacheL1.Wait()
			svc.authNegativeCacheL1.Wait()
			_, ok := svc.authCacheL1.Get(hashed[0])
			require.True(t, ok)
			_, ok = svc.authNegativeCacheL1.Get(hashed[204])
			require.True(t, ok)
			svc.InvalidateAuthCacheByGroupID(context.Background(), 7)
			want := [][]string{hashed[:100], hashed[100:200], hashed[200:]}
			if failures > 0 {
				want = append([][]string{hashed[:100]}, want...)
			}
			require.Len(t, cache.batches, len(want))
			require.Equal(t, want, cache.batches)
			require.Empty(t, cache.deleteAuthKeys)
			_, ok = svc.authCacheL1.Get(hashed[0])
			require.False(t, ok)
			_, ok = svc.authNegativeCacheL1.Get(hashed[204])
			require.False(t, ok)
		})
	}
}
