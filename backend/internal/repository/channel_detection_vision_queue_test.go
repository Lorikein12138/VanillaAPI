package repository

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestChannelDetectionVisionQueue(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	a, b := NewChannelDetectionVisionBudget(client), NewChannelDetectionVisionBudget(client)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	now := time.Now()
	release, err := a.Acquire(ctx, time.Minute, 1, now)
	require.NoError(t, err)
	ready := make(chan int, 2)
	for i := 1; i <= 2; i++ {
		go func() {
			free, e := b.Acquire(ctx, time.Minute, 1, now.Add(time.Duration(i)*time.Second))
			if e == nil {
				ready <- i
				free()
			}
		}()
		require.Eventually(t, func() bool { return client.ZCard(ctx, detectionVisionQueueKey).Val() == int64(i) }, time.Second, 5*time.Millisecond)
	}
	require.Empty(t, ready)
	release()
	for i := 1; i <= 2; i++ {
		select {
		case got := <-ready:
			require.Equal(t, i, got)
		case <-ctx.Done():
			t.Fatal("queue stalled")
		}
	}
	require.Zero(t, client.ZCard(ctx, detectionVisionQueueKey).Val())
}

func TestChannelDetectionVisionCancelAndRecover(t *testing.T) {
	server := miniredis.RunT(t)
	now := time.Now()
	server.SetTime(now)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	b := NewChannelDetectionVisionBudget(client)
	ctx := t.Context()
	_, err := b.Acquire(ctx, time.Minute, 1, now)
	require.NoError(t, err)
	waiter, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := b.Acquire(waiter, time.Minute, 1, now); done <- err }()
	require.Eventually(t, func() bool { return client.ZCard(ctx, detectionVisionQueueKey).Val() == 1 }, time.Second, 5*time.Millisecond)
	cancel()
	require.ErrorIs(t, <-done, context.Canceled)
	require.Zero(t, client.ZCard(ctx, detectionVisionQueueKey).Val())
	require.Zero(t, client.ZCard(ctx, detectionVisionWaitKey).Val())
	require.EqualValues(t, 1, client.ZCard(ctx, detectionVisionSendKey).Val())
	server.SetTime(now.Add(time.Minute + time.Second))
	free, err := b.Acquire(ctx, time.Minute, 1, time.Time{})
	require.NoError(t, err)
	free()
}
