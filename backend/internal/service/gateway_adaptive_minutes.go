package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"sync"
	"time"
)

// Weight and points are relative to the minute start, preserving sub-minute decay.
type AdaptiveMinute struct {
	Identity        string
	Minute          int64
	Count, Failures int
	Weight, Points  float64
}

func (m *AdaptiveMinute) merge(old AdaptiveMinute) {
	m.Count += old.Count
	m.Failures += old.Failures
	m.Weight += old.Weight
	m.Points += old.Points
}

type AdaptiveMinuteStore interface {
	MergeMinutes(context.Context, string, uint64, []AdaptiveMinute) error
	ReadMinutes(context.Context, []string, func(AdaptiveMinute)) error
}

func minuteIdentity(group, id int64, platform, kind, config string) string {
	b, _ := json.Marshal([]any{group, id, platform, kind, config})
	return fmt.Sprintf("%x", sha256.Sum256(b))
}
func minuteSample(k adaptiveSampleKey, s adaptiveSample) AdaptiveMinute {
	var a adaptiveAccountOverallScore
	a.add(s, s.at.Truncate(time.Minute).Sub(s.at), adaptiveTextStream(k.route))
	m := AdaptiveMinute{minuteIdentity(k.groupID, k.accountID, k.platform, k.accountType, k.config), s.at.Unix() / 60, 1, 0, a.weight, a.points}
	if !s.success {
		m.Failures++
	}
	return m
}

type minuteSlot struct {
	id   string
	slot int64
}
type adaptiveMinutes struct {
	sync.Mutex
	store AdaptiveMinuteStore
	local map[minuteSlot]AdaptiveMinute
	lost  time.Time
}

func (t *adaptiveTelemetry) recordMinute(k adaptiveSampleKey, s adaptiveSample) {
	if k.groupID <= 0 || k.accountID <= 0 || k.model == "" || len(k.model) > 128 || (s.success && (s.latency <= 0 || s.latency > adaptiveMaxSuccessLatency)) {
		return
	}
	a := &t.minutes
	if a.store != nil {
		t.scoreHistory.enqueue(k, s)
		return
	}
	m := minuteSample(k, s)
	slot := minuteSlot{m.Identity, m.Minute % 1440}
	a.Lock()
	defer a.Unlock()
	if a.local == nil {
		a.local = make(map[minuteSlot]AdaptiveMinute)
	}
	old, ok := a.local[slot]
	if ok && old.Minute > m.Minute {
		return
	}
	if ok && old.Minute == m.Minute {
		m.merge(old)
	}
	if !ok && len(a.local) >= 65536 {
		for key, v := range a.local {
			if v.Minute <= m.Minute-1440 {
				delete(a.local, key)
			}
		}
		if len(a.local) >= 65536 {
			a.lost = s.at
			return
		}
	}
	a.local[slot] = m
}
func (t *adaptiveTelemetry) readOverall(group int64, members map[int64]adaptiveScoreMembership, now time.Time, result *AdaptiveAccountScoresSnapshot) []adaptiveAccountOverallScore {
	totals := make([]adaptiveAccountOverallScore, len(result.Items))
	ids := make([]string, 0, len(members))
	positions := make(map[string]int, len(members))
	for id, v := range members {
		key := minuteIdentity(group, id, v.platform, v.kind, v.config)
		ids = append(ids, key)
		positions[key] = v.position
	}
	consume := func(m AdaptiveMinute) {
		i, ok := positions[m.Identity]
		if !ok || m.Minute > now.Unix()/60 || m.Minute <= now.Unix()/60-1440 {
			return
		}
		start := time.Unix(m.Minute*60, 0).UTC()
		a := &totals[i]
		factor := math.Exp2(-float64(now.Sub(start)) / float64(adaptiveHalfLife))
		a.count += m.Count
		a.weight += factor * m.Weight
		a.points += factor * m.Points
		row := &result.Items[i]
		row.OverallFailures += m.Failures
		if row.OverallSince == nil || start.Before(*row.OverallSince) {
			row.OverallSince = &start
		}
	}
	a := &t.minutes
	if a.store != nil {
		result.OverallScope = "shared"
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := a.store.ReadMinutes(ctx, ids, consume); err != nil {
			clear(totals)
			for i := range result.Items {
				result.Items[i].OverallFailures = 0
				result.Items[i].OverallSince = nil
			}
			result.OverallScope = "unavailable"
		}
		result.OverallPartial = t.scoreHistory.lost.Load() > now.Add(-adaptiveWindow).Unix() || t.scoreHistory.failed.Load()
	} else {
		result.OverallScope = "local"
		a.Lock()
		defer a.Unlock()
		for _, m := range a.local {
			consume(m)
		}
		result.OverallPartial = a.lost.After(now.Add(-adaptiveWindow))
	}
	return totals
}
