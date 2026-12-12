package repository

import (
	"context"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

type detectionVisionRedisBudget struct{ client *redis.Client }

func NewChannelDetectionVisionBudget(client *redis.Client) service.ChannelDetectionVisionBudget {
	return &detectionVisionRedisBudget{client: client}
}

const (
	detectionVisionLeaseKey  = "{channel-detection-vision}:leases"
	detectionVisionSendKey   = "{channel-detection-vision}:sends"
	detectionVisionQueueKey  = "{channel-detection-vision}:queue"
	detectionVisionWaitKey   = "{channel-detection-vision}:waiters"
	detectionVisionPerMinute = 24
)

// Waiters refresh their heartbeat while the durable sample remains in the
// detection snapshot. No credentials, prompts or images enter Redis.
var acquireDetectionVisionBudget = redis.NewScript(`
local t=redis.call('TIME')
local now=t[1]*1000+math.floor(t[2]/1000)
redis.call('ZREMRANGEBYSCORE',KEYS[1],'-inf',now)
redis.call('ZREMRANGEBYSCORE',KEYS[2],'-inf',now-60000)
for _,id in ipairs(redis.call('ZRANGEBYSCORE',KEYS[4],'-inf',now)) do
 redis.call('ZREM',KEYS[3],id)
end
redis.call('ZREMRANGEBYSCORE',KEYS[4],'-inf',now)
local id=ARGV[1]
redis.call('ZADD',KEYS[3],ARGV[5],id)
redis.call('ZADD',KEYS[4],now+5000,id)
redis.call('PEXPIRE',KEYS[3],10000)
redis.call('PEXPIRE',KEYS[4],10000)
if redis.call('ZRANK',KEYS[3],id) > 0 or redis.call('ZCARD',KEYS[1])>=tonumber(ARGV[2]) or redis.call('ZCARD',KEYS[2])>=tonumber(ARGV[3]) then
 return 0
end
redis.call('ZREM',KEYS[3],id)
redis.call('ZREM',KEYS[4],id)
redis.call('ZADD',KEYS[1],now+tonumber(ARGV[4]),id)
redis.call('PEXPIRE',KEYS[1],ARGV[4])
redis.call('ZADD',KEYS[2],now,id)
redis.call('PEXPIRE',KEYS[2],60000)
return 1
`)

func (b *detectionVisionRedisBudget) Acquire(ctx context.Context, lease time.Duration, limit int, queuedAt time.Time) (func(), error) {
	if b.client == nil || limit < 1 || limit > service.ChannelDetectionMaxVisionConcurrency || lease <= 0 {
		return nil, errors.New("visual review budget unavailable")
	}
	id := uuid.NewString()
	keys := []string{detectionVisionLeaseKey, detectionVisionSendKey, detectionVisionQueueKey, detectionVisionWaitKey}
	remove := func(targets ...string) {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		_, _ = b.client.Pipelined(cleanup, func(p redis.Pipeliner) error {
			for _, key := range targets {
				p.ZRem(cleanup, key, id)
			}
			return nil
		})
	}
	score := queuedAt.UnixMicro()
	if queuedAt.IsZero() {
		score = time.Now().UnixMicro()
	}
	for {
		acquired, err := acquireDetectionVisionBudget.Run(ctx, b.client, keys, id, limit, detectionVisionPerMinute, lease.Milliseconds(), score).Int()
		if err != nil {
			remove(keys[2:]...)
			return nil, err
		}
		if acquired == 1 {
			return func() { remove(detectionVisionLeaseKey) }, nil
		}
		if queuedAt.IsZero() {
			remove(keys[2:]...)
			return nil, service.ErrDetectionVisionBusy
		}
		select {
		case <-ctx.Done():
			remove(keys[2:]...)
			return nil, ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
}
