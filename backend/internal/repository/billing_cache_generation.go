package repository

import (
	"context"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// Capture all relevant scopes in one Redis round trip before the SQL operation.
// Tokens are random so expiry, eviction and Redis restarts cannot recycle an old
// generation. Expiry during slow SQL or queueing simply forces a cache miss.
var billingCaptureScript = redis.NewScript(`
	local versions = redis.call('MGET', unpack(KEYS))
	for i, key in ipairs(KEYS) do
		if not versions[i] then
			redis.call('SET', key, ARGV[1], 'EX', 600)
			versions[i] = ARGV[1]
		end
	end
	return versions
`)

// A new snapshot may already include this charge, or the charge could have
// committed after that snapshot was read. In either case require a fresh SQL
// read. On a cache miss also cancel any pending fill from before the charge.
const billingDeltaGuard = `
	local expected = ARGV[#ARGV]
	if (expected ~= '' and redis.call('GET', KEYS[2]) ~= expected)
		or redis.call('EXISTS', KEYS[1]) == 0 then
		redis.call('DEL', KEYS[1], KEYS[2])
		return 0
	end
`

// Fill only the miss observed before SELECT. Retire the old token atomically
// so late deltas cannot be applied to a value reloaded from committed SQL.
var billingFillScript = redis.NewScript(`
	if ARGV[1] ~= '' and (redis.call('GET', KEYS[2]) ~= ARGV[1]
		or redis.call('EXISTS', KEYS[1]) ~= 0) then
		return 0
	end
	if #ARGV == 3 then
		redis.call('SET', KEYS[1], ARGV[3], 'PX', ARGV[2])
	else
		redis.call('HSET', KEYS[1], unpack(ARGV, 3))
		redis.call('PEXPIRE', KEYS[1], ARGV[2])
	end
	redis.call('DEL', KEYS[2])
	return 1
`)

func billingVersionKey(key string) string { return "billing:version:" + key }

func billingWriteKeys(key string) []string { return []string{key, billingVersionKey(key)} }

// ForBillingWrite returns a per-operation adapter. A failed capture never
// blocks SQL, but its writes can only skip a refill or invalidate a delta.
func (c *billingCache) ForBillingWrite(ctx context.Context, userID, groupID, keyID int64) service.BillingCache {
	keys := make([]string, 0, 2)
	if userID > 0 {
		key := billingBalanceKey(userID)
		if groupID > 0 {
			key = billingSubKey(userID, groupID)
		}
		keys = append(keys, billingVersionKey(key))
	}
	if keyID > 0 {
		keys = append(keys, billingVersionKey(billingRateLimitKey(keyID)))
	}
	target := &billingCache{rdb: c.rdb, versions: make(map[string]string, len(keys))}
	if len(keys) > 0 {
		captureCtx, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
		defer cancel()
		deadline, _ := captureCtx.Deadline()
		timeout := time.Until(deadline)
		if timeout <= 0 || captureCtx.Err() != nil {
			return target
		}
		// The shared client does not necessarily honor context deadlines on
		// socket I/O. Limit only capture reads/writes and keep the shared pool.
		capture := c.rdb.WithTimeout(timeout)
		values, err := billingCaptureScript.Run(captureCtx, capture, keys, uuid.NewString()).StringSlice()
		if err == nil && captureCtx.Err() == nil && len(values) == len(keys) {
			for i, key := range keys {
				target.versions[key] = values[i]
			}
		}
	}
	return target
}

func (c *billingCache) version(key string) string {
	if c.versions == nil {
		return "" // Direct, unconditional writes outside the SQL cache service.
	}
	if token := c.versions[billingVersionKey(key)]; token != "" {
		return token
	}
	return "unavailable"
}

// Do not let a request arriving after a remote invalidation join a SELECT
// started in the prior generation. Without a token, avoid sharing the read.
func (c *billingCache) BalanceReadGeneration(userID int64) string {
	if version := c.versions[billingVersionKey(billingBalanceKey(userID))]; version != "" {
		return version
	}
	return uuid.NewString()
}

func (c *billingCache) fillBillingCache(ctx context.Context, key string, ttl time.Duration, fields ...any) error {
	args := append([]any{c.version(key), ttl.Milliseconds()}, fields...)
	return billingFillScript.Run(ctx, c.rdb, billingWriteKeys(key), args...).Err()
}
