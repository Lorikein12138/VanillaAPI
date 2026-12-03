//go:build unit

package repository

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/alicebob/miniredis/v2/server"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestAdaptiveMinuteWriters(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer client.Close()
	ctx := context.Background()
	s := &adaptiveHistoryStore{minutes: client}
	minute := time.Now().Unix() / 60
	batch := []service.AdaptiveMinute{{Identity: "a", Minute: minute, Count: 5000, Weight: 5000, Points: 500000}, {Identity: "a", Minute: minute - 1440, Count: 1, Weight: 1}}
	for _, writer := range []string{"one", "two", "one"} {
		require.NoError(t, s.MergeMinutes(ctx, writer, 1, batch))
	}
	restarted := &adaptiveHistoryStore{minutes: client}
	total := 0
	require.NoError(t, restarted.ReadMinutes(ctx, []string{"a"}, func(m service.AdaptiveMinute) { total += m.Count }))
	require.Equal(t, 10000, total)
	server.FastForward(24 * time.Hour)
	require.False(t, server.Exists(minutePrefix+"a"))
}

func TestAdaptiveMinuteSocketDeadline(t *testing.T) {
	srv := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: srv.Addr()})
	defer client.Close()
	store := ProvideAdaptiveHistoryStore(client).(*adaptiveHistoryStore)
	require.False(t, client.Options().ContextTimeoutEnabled)
	require.NotNil(t, client.GetMaintNotificationsManager())
	require.Nil(t, store.minutes.GetMaintNotificationsManager())
	require.NotSame(t, client.Options().PushNotificationProcessor, store.minutes.Options().PushNotificationProcessor)
	require.NotNil(t, client.Options().PushNotificationProcessor.GetHandler("MOVING"))
	require.Nil(t, store.minutes.Options().PushNotificationProcessor.GetHandler("MOVING"))
	ctx := context.Background()
	batch := []service.AdaptiveMinute{{Identity: "a", Minute: time.Now().Unix() / 60, Count: 1, Weight: 1}}
	for _, cmd := range []string{"HVALS", "EVAL"} {
		require.NoError(t, store.minutes.Ping(ctx).Err())
		entered := make(chan struct{}, 1)
		srv.Server().SetPreHook(func(_ *server.Peer, name string, _ ...string) bool {
			if strings.EqualFold(name, cmd) {
				entered <- struct{}{}
				time.Sleep(400 * time.Millisecond)
			}
			return false
		})
		start := time.Now()
		limited, cancel := context.WithTimeout(ctx, 60*time.Millisecond)
		var err error
		if cmd == "HVALS" {
			err = store.ReadMinutes(limited, []string{"a"}, func(service.AdaptiveMinute) {})
		} else {
			err = store.MergeMinutes(limited, "one", 1, batch)
		}
		cancel()
		require.Error(t, err)
		require.Less(t, time.Since(start), 300*time.Millisecond)
		require.Len(t, entered, 1)
		srv.Server().SetPreHook(nil)
	}
	require.NoError(t, store.MergeMinutes(ctx, "one", 1, batch))
	count := 0
	require.NoError(t, store.ReadMinutes(ctx, []string{"a"}, func(m service.AdaptiveMinute) { count += m.Count }))
	require.Equal(t, 1, count)
	require.NoError(t, store.CloseMinutes())
	require.NoError(t, client.Ping(ctx).Err())
}
