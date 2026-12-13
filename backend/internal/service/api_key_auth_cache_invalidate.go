package service

import (
	"context"
	"log/slog"
)

// InvalidateAuthCacheByKey 清除指定 API Key 的认证缓存
func (s *APIKeyService) InvalidateAuthCacheByKey(ctx context.Context, key string) {
	if key == "" {
		return
	}
	cacheKey := s.authCacheKey(key)
	s.deleteAuthCache(ctx, cacheKey)
}

// InvalidateAuthCacheByUserID 清除用户相关的 API Key 认证缓存
func (s *APIKeyService) InvalidateAuthCacheByUserID(ctx context.Context, userID int64) {
	if userID <= 0 {
		return
	}
	keys, err := s.apiKeyRepo.ListKeysByUserID(ctx, userID)
	if err != nil {
		return
	}
	s.deleteAuthCacheByKeys(ctx, keys)
}

// InvalidateAuthCacheByGroupID 清除分组相关的 API Key 认证缓存
func (s *APIKeyService) InvalidateAuthCacheByGroupID(ctx context.Context, groupID int64) {
	if groupID <= 0 {
		return
	}
	keys, err := s.apiKeyRepo.ListKeysByGroupID(ctx, groupID)
	if err != nil {
		return
	}
	s.deleteAuthCacheByKeys(ctx, keys)
}

// Optional so existing cache adapters can keep using single-key invalidation.
type authCacheBatchInvalidator interface {
	InvalidateAuthCacheBatch(context.Context, []string) error
}

func (s *APIKeyService) deleteAuthCacheByKeys(ctx context.Context, keys []string) {
	const batchSize = 100
	cache, ok := s.cache.(authCacheBatchInvalidator)
	if !ok {
		for _, key := range keys {
			s.InvalidateAuthCacheByKey(ctx, key)
		}
		return
	}
	batch := make([]string, 0, min(batchSize, len(keys)))
	for i, key := range keys {
		if key != "" {
			batch = append(batch, s.authCacheKey(key))
		}
		if len(batch) == 0 || (len(batch) < batchSize && i+1 < len(keys)) {
			continue
		}
		for _, k := range batch {
			s.invalidateLocalAuthCache(k)
		}
		// Replaying a partially delivered batch is safe. Never turn a Redis outage
		// into a separate retry for every key.
		err := cache.InvalidateAuthCacheBatch(ctx, batch)
		if err != nil && ctx.Err() == nil {
			err = cache.InvalidateAuthCacheBatch(ctx, batch)
		}
		if err != nil {
			slog.Warn("auth cache batch invalidation failed", "count", len(batch))
		}
		// A concurrent local lookup may have read L2 before the pipeline completed.
		for _, k := range batch {
			s.invalidateLocalAuthCache(k)
		}
		batch = batch[:0]
	}
}
