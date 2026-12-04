package upstreamrefusal

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func newCooldownTestStore(t *testing.T) (*Service, *miniredis.Miniredis) {
	t.Helper()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	rules := NewService(client)
	t.Cleanup(func() { require.NoError(t, rules.Close()) })
	return rules, server
}

func TestRedisCooldownCountsFixedWindowAndOverflow(t *testing.T) {
	s, server := newCooldownTestStore(t)
	ctx := context.Background()
	now := time.Now().Truncate(time.Millisecond)
	server.SetTime(now)
	config := DefaultConfig()
	config.Mode = ModeEnforce
	config, err := s.SaveConfig(ctx, config)
	require.NoError(t, err)
	event := observation{version: config.Version, user: 1, account: 2, group: 3, category: "cyber", observed: now}
	steps := []int64{5, 10, 15, 30, 60, 1440}
	for index, step := range steps {
		result, err := s.store.record(ctx, event)
		require.NoError(t, err)
		require.Equal(t, []int64{int64(index + 1), now.Add(time.Duration(step) * time.Minute).UnixMilli()}, result)
		if index == 0 {
			now = now.Add(17 * time.Minute)
			server.FastForward(17 * time.Minute)
			server.SetTime(now)
			event.observed = now
		}
	}
	counter := redisPrefix + "count:enforce:account:1:2"
	require.Equal(t, 3*time.Hour-17*time.Minute, server.TTL(counter))
	active, total, err := s.List(ctx, 0, 20)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Equal(t, ActiveRecord{
		ID: "account:1:2", UserID: 1, Scope: ScopeAccount, TargetID: 2, UntilMS: now.Add(24 * time.Hour).UnixMilli(),
		RetrySeconds: 24 * 3600, Category: "cyber", Count: 6, AccountID: 2, GroupID: 3,
	}, active[0])
	local := s.Candidates(ctx, 1, 3)
	require.True(t, local.Skip(2, 9))
	require.False(t, local.Skip(7, 3))
	require.Equal(t, &Limited{Scope: ScopeAccount, Seconds: 86400}, local.Failure())
	require.Nil(t, s.Candidates(ctx, 9, 3))

	require.NoError(t, s.Clear(ctx, active[0].ID))
	result, err := s.store.record(ctx, event)
	require.NoError(t, err)
	require.Equal(t, []int64{0, 0}, result)
	require.False(t, server.Exists(counter))
	require.Nil(t, s.Candidates(ctx, 1, 3))
	_, total, err = s.List(ctx, 0, 20)
	require.NoError(t, err)
	require.Zero(t, total)
}

func TestRedisCooldownGroupAndSiteExemptions(t *testing.T) {
	s, server := newCooldownTestStore(t)
	ctx := context.Background()
	now := time.Now().Truncate(time.Millisecond)
	server.SetTime(now)
	config := DefaultConfig()
	config.Mode, config.Scope, config.AllowedCount = ModeEnforce, ScopeGroup, 1
	config, err := s.SaveConfig(ctx, config)
	require.NoError(t, err)
	event := observation{version: config.Version, user: 1, account: 2, group: 3, category: "bio", observed: now}
	_, err = s.store.record(ctx, event)
	require.NoError(t, err)
	event.account = 4
	_, err = s.store.record(ctx, event)
	require.NoError(t, err)
	active, total, err := s.List(ctx, 0, 20)
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Equal(t, []string{"group:1:3", "account:1:4"}, []string{active[0].ID, active[1].ID})
	local := s.Candidates(ctx, 1, 3)
	require.True(t, local.Skip(4, 3))
	require.True(t, local.Skip(2, 3))
	require.False(t, local.Skip(2, 9))
	require.Equal(t, &Limited{Scope: ScopeGroup, Seconds: 300}, local.Failure())
	require.Nil(t, s.CheckSite(ctx, 1))
	require.NoError(t, s.Clear(ctx, "account:1:4"))
	require.False(t, server.Exists(redisPrefix+"count:enforce:group:1:3"))

	config.OverflowScope, config.SiteExemptUsers, config.AllowedCount = ScopeSite, []int64{8}, 0
	config, err = s.SaveConfig(ctx, config)
	require.NoError(t, err)
	now = now.Add(time.Second)
	server.FastForward(time.Second)
	server.SetTime(now)
	event.version, event.user, event.observed = config.Version, 7, now
	_, err = s.store.record(ctx, event)
	require.NoError(t, err)
	require.Equal(t, &Limited{Scope: ScopeSite, Seconds: 86400}, s.CheckSite(ctx, 7))
	event.user, event.siteExempt = 8, true
	_, err = s.store.record(ctx, event)
	require.NoError(t, err)
	require.Nil(t, s.CheckSite(ctx, 8))
	local = s.Candidates(ctx, 8, 3)
	require.True(t, local.Skip(5, 3))
	require.Equal(t, &Limited{Scope: ScopeGroup, Seconds: 3600}, local.Failure())
	require.NoError(t, s.Clear(ctx, "site:7:0"))
	require.False(t, server.Exists(redisPrefix+"count:enforce:group:7:3"))
	require.Nil(t, s.CheckSite(ctx, 7))
}

func TestRedisCooldownObserveConfigChangesAndConcurrency(t *testing.T) {
	s, server := newCooldownTestStore(t)
	ctx := context.Background()
	otherShared := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { require.NoError(t, otherShared.Close()) })
	other := NewService(otherShared)
	t.Cleanup(func() { require.NoError(t, other.Close()) })
	require.Equal(t, ModeOff, other.snapshot(ctx).Mode)
	require.Eventually(t, func() bool {
		subscribers, err := otherShared.PubSubNumSub(ctx, configChannel).Result()
		return err == nil && subscribers[configChannel] == 2
	}, time.Second, time.Millisecond)

	config := DefaultConfig()
	stale := config
	config.Mode = ModeObserve
	config, err := s.SaveConfig(ctx, config)
	require.NoError(t, err)
	require.Eventually(t, func() bool { return other.snapshot(ctx).Mode == ModeObserve }, time.Second, time.Millisecond)
	_, err = other.SaveConfig(ctx, stale)
	require.ErrorIs(t, err, ErrConflict)
	event := observation{version: config.Version, user: 7, account: 8, group: 9, category: "frontier_llm", observed: time.Now()}
	var calls sync.WaitGroup
	for range 20 {
		calls.Go(func() {
			if _, err := s.store.record(ctx, event); err != nil {
				t.Error(err)
			}
		})
	}
	calls.Wait()
	count, err := server.Get(redisPrefix + "count:observe:account:7:8")
	require.NoError(t, err)
	require.Equal(t, "20", count)
	require.Nil(t, s.Candidates(ctx, 7, 9))

	config.Mode = ModeEnforce
	config, err = s.SaveConfig(ctx, config)
	require.NoError(t, err)
	old, err := s.store.record(ctx, event)
	require.NoError(t, err)
	require.Equal(t, []int64{0, 0}, old)
	event.version = config.Version
	current, err := s.store.record(ctx, event)
	require.NoError(t, err)
	require.EqualValues(t, 1, current[0])
}

func TestLocalCooldownFollowsCurrentAccountAndGroupFilters(t *testing.T) {
	s, _ := newCooldownTestStore(t)
	ctx := context.Background()
	config := DefaultConfig()
	config.Mode = ModeEnforce
	config.GroupIDs = []int64{3, 4}
	config.AccountIDs = []int64{2}
	config, err := s.SaveConfig(ctx, config)
	require.NoError(t, err)
	event := observation{version: config.Version, user: 1, account: 2, group: 3, category: "bio", observed: time.Now()}
	_, err = s.store.record(ctx, event)
	require.NoError(t, err)
	require.True(t, s.Candidates(ctx, 1, 3).Skip(2, 3))
	require.True(t, s.Candidates(ctx, 1, 4).Skip(2, 4), "the account cooldown is shared across selected groups")
	require.Nil(t, s.Candidates(ctx, 1, 9), "an unselected group is outside local enforcement")

	config.GroupIDs = []int64{3}
	config.AccountIDs = []int64{8}
	config, err = s.SaveConfig(ctx, config)
	require.NoError(t, err)
	require.False(t, s.Candidates(ctx, 1, 3).Skip(2, 3), "deselection takes effect with the existing record intact")
	require.Nil(t, s.Candidates(ctx, 1, 4))
	config.Scope = ScopeGroup
	config, err = s.SaveConfig(ctx, config)
	require.NoError(t, err)
	event.version, event.account = config.Version, 8
	_, err = s.store.record(ctx, event)
	require.NoError(t, err)
	require.True(t, s.Candidates(ctx, 1, 3).Skip(9, 3), "group cooling applies to all candidates in a selected group")
	require.Nil(t, s.Candidates(ctx, 1, 4))
}

func TestQueuedRefusalUsesRedisTimeAcrossApplicationClockSkew(t *testing.T) {
	s, server := newCooldownTestStore(t)
	ctx := context.Background()
	redisNow := time.Now().Add(-8 * time.Minute)
	server.SetTime(redisNow)
	config := DefaultConfig()
	config.Mode = ModeEnforce
	_, err := s.SaveConfig(ctx, config)
	require.NoError(t, err)
	request := httptest.NewRequest(http.MethodPost, "https://example.test/v1/messages", nil)
	response := &http.Response{StatusCode: http.StatusOK}
	queueObservation := func() observation {
		o := s.Observe(ctx, response, request, 7, 8, 9)
		require.NotNil(t, o)
		queue := make(chan observation, 1)
		o.service = &Service{queue: queue}
		o.SSELine([]byte("data: "+testRefusalDelta), false, 1000)
		o.SSELine(nil, false, 1000)
		select {
		case event := <-queue:
			return event
		default:
			t.Fatal("expected a queued event")
			return observation{}
		}
	}
	old := queueObservation()
	require.WithinDuration(t, redisNow, old.observed, time.Second)
	// The application clock was already several minutes ahead when this event
	// entered the queue. It must remain older than the Redis-side clear fence.
	server.SetTime(redisNow.Add(time.Second))
	require.NoError(t, s.Clear(ctx, "account:7:8"))
	result, err := s.store.record(ctx, old)
	require.NoError(t, err)
	require.Equal(t, []int64{0, 0}, result)
	require.Nil(t, s.Candidates(ctx, 7, 9))

	server.SetTime(redisNow.Add(2 * time.Second))
	s.cache.Store(&cachedConfig{config: DefaultConfig()}) // Sample the test server's new time.
	newEvent := queueObservation()
	result, err = s.store.record(ctx, newEvent)
	require.NoError(t, err)
	require.EqualValues(t, 1, result[0])
}
