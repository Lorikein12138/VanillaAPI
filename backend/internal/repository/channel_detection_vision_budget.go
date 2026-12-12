package repository

import (
	"context"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

type detectionVisionRedisBudget struct {
	client *redis.Client
}

func NewChannelDetectionVisionBudget(client *redis.Client) service.ChannelDetectionVisionBudget {
	return &detectionVisionRedisBudget{client: client}
}

const (
	detectionVisionLeaseKey   = "{channel-detection-vision}:leases"
	detectionVisionSendKey    = "{channel-detection-vision}:sends"
	detectionVisionConcurrent = 4
	detectionVisionPerMinute  = 24
)

// One budget covers both scheduled reviews and administrator image tests.
// Expiring leases recover lost workers. Redis time is shared by all workers.
var acquireDetectionVisionBudget = redis.NewScript(`
local nowTime = redis.call("TIME")
local now = nowTime[1] * 1000 + math.floor(nowTime[2] / 1000)
redis.call("ZREMRANGEBYSCORE", KEYS[1], "-inf", now)
redis.call("ZREMRANGEBYSCORE", KEYS[2], "-inf", now - 60000)
if redis.call("ZCARD", KEYS[1]) >= tonumber(ARGV[2]) or redis.call("ZCARD", KEYS[2]) >= tonumber(ARGV[3]) then
	return 0
end
redis.call("ZADD", KEYS[1], now + tonumber(ARGV[4]), ARGV[1])
redis.call("PEXPIRE", KEYS[1], ARGV[4])
redis.call("ZADD", KEYS[2], now, ARGV[1])
redis.call("PEXPIRE", KEYS[2], 60000)
return 1
`)

func (b *detectionVisionRedisBudget) Acquire(ctx context.Context, leaseDuration time.Duration) (func(), error) {
	if b.client == nil {
		return nil, errors.New("visual review budget unavailable")
	}
	id := uuid.NewString()
	acquired, err := acquireDetectionVisionBudget.Run(ctx, b.client,
		[]string{detectionVisionLeaseKey, detectionVisionSendKey}, id,
		detectionVisionConcurrent, detectionVisionPerMinute, leaseDuration.Milliseconds()).Int()
	if err != nil {
		return nil, err
	}
	if acquired != 1 {
		return nil, service.ErrDetectionVisionBusy
	}
	return func() {
		releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		_ = b.client.ZRem(releaseCtx, detectionVisionLeaseKey, id).Err()
	}, nil
}
