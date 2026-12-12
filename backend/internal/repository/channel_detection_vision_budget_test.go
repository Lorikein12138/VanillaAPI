package repository

import (
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestChannelDetectionVisionRedisGlobalBudget(t *testing.T) {
	server := miniredis.RunT(t)
	now := time.Now()
	server.SetTime(now)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	firstWorker, secondWorker := NewChannelDetectionVisionBudget(client), NewChannelDetectionVisionBudget(client)
	const lease = 20 * time.Second
	var releases []func()
	for range detectionVisionConcurrent {
		release, err := firstWorker.Acquire(t.Context(), lease)
		require.NoError(t, err)
		releases = append(releases, release)
	}
	_, err := secondWorker.Acquire(t.Context(), lease)
	require.ErrorIs(t, err, service.ErrDetectionVisionBusy)
	for _, release := range releases {
		release()
	}
	for range detectionVisionPerMinute - detectionVisionConcurrent {
		release, err := secondWorker.Acquire(t.Context(), lease)
		require.NoError(t, err)
		release()
	}
	_, err = firstWorker.Acquire(t.Context(), lease)
	require.ErrorIs(t, err, service.ErrDetectionVisionBusy)
	server.SetTime(now.Add(time.Minute + time.Millisecond))
	release, err := firstWorker.Acquire(t.Context(), lease)
	require.NoError(t, err)
	release()
}
