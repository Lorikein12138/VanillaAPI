package service

import (
	"cmp"
	"context"
	"log/slog"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

type adaptiveRankingKey struct{}
type adaptiveNativeBindingKey struct{}
type adaptiveRankingMediaKey struct{}

// Keep the extra media guard local to ranking so it cannot change historical
// health keys, sticky eligibility, or the administrator score.
func adaptiveRankingTextInput(payload gjson.Result) bool {
	for _, v := range payload.Get("modalities").Array() {
		if v.Str != "text" {
			return false
		}
	}
	for _, field := range []string{"input", "messages", "contents"} {
		entries := payload.Get(field)
		if entries.Type == gjson.String {
			continue
		}
		for _, item := range entries.Array() {
			if output := item.Get("output"); output.Exists() && !adaptiveRankingTextOutput(output, 0) {
				return false
			}
			switch item.Get("type").Str {
			case "input_image", "input_audio", "input_video", "input_file", "image_url", "video_url":
				return false
			}
			for _, part := range item.Get("content").Array() {
				switch part.Get("type").Str {
				case "tool_result":
					if !adaptiveRankingTextOutput(part, 0) {
						return false
					}
				case "", "text", "input_text", "output_text", "tool_use", "thinking", "redacted_thinking", "refusal":
				default:
					return false
				}
			}
			for _, part := range item.Get("parts").Array() {
				if part.Get("inlineData").Exists() || part.Get("fileData").Exists() {
					return false
				}
			}
		}
	}
	return true
}

// Tool output may be an array, a content wrapper, a JSON string or a data URL.
// Limit traversal to tool outputs, and skip ambiguous or excessively deep values.
func adaptiveRankingTextOutput(value gjson.Result, depth int) bool {
	if depth > 8 {
		return false
	}
	if value.Type == gjson.String {
		s := strings.TrimSpace(value.Str)
		if strings.HasPrefix(s, "[") || strings.HasPrefix(s, "{") {
			return adaptiveRankingTextOutput(gjson.Parse(s), depth+1)
		}
		return len(s) < 5 || !strings.EqualFold(s[:5], "data:")
	}
	if !value.IsArray() && !value.IsObject() {
		return true
	}
	text := true
	value.ForEach(func(field, child gjson.Result) bool {
		switch field.Str {
		case "", "content", "output":
			text = adaptiveRankingTextOutput(child, depth+1)
		case "type":
			switch child.Str {
			case "text", "input_text", "output_text", "tool_result":
			default:
				text = false
			}
		case "image_url", "image", "input_image", "audio", "input_audio", "video", "video_url", "file", "file_id", "file_data", "attachments", "inlineData", "fileData":
			text = false
		}
		return text
	})
	return text
}

func withAdaptiveRanking(ctx context.Context, state adaptiveBindingState, eligible bool) context.Context {
	route, enabled := gatewayAdaptiveRoute(ctx)
	if !enabled || route.transport != "sse" || !adaptiveTextStream(route) {
		return ctx
	}
	_, guardian := openAIGuardianParentAffinityFromContext(ctx)
	allowed := eligible && state == adaptiveBindingMiss && !guardian && !route.protected &&
		ctx.Value(adaptiveNativeBindingKey{}) == nil && ctx.Value(adaptiveStickyTrialKey{}) == nil && ctx.Value(adaptiveRankingMediaKey{}) == nil
	// A repeated lookup cannot turn an earlier cache error into a new session.
	if prior, ok := ctx.Value(adaptiveRankingKey{}).(bool); ok && !prior {
		return ctx
	}
	if shape, ok := ctx.Value(adaptiveWorkloadKey{}).(adaptiveChatShape); ok {
		allowed = allowed && !shape.nonText && shape.work != adaptiveWorkUnknown && shape.work & ^adaptiveWorkSortable == 0
	}
	return context.WithValue(ctx, adaptiveRankingKey{}, allowed)
}

// Only finalized protected attempts enter this ring. It has no history writer,
// recovery state transitions, or connection to the administrator score.
func (t *adaptiveTelemetry) observeProtected(ctx context.Context, route adaptiveRoute, key adaptiveSampleKey, sample adaptiveSample) {
	if !route.protected || route.transport != "sse" || !adaptiveTextStream(route) ||
		ctx.Value(adaptiveRankingMediaKey{}) != nil ||
		key.groupID <= 0 || key.accountID <= 0 || key.scoreOnly || key.model == "" || len(key.model) > 128 || key.route.tier == "unknown" ||
		(sample.success && (sample.latency <= 0 || sample.latency > adaptiveMaxSuccessLatency)) {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if series := adaptiveObservationSeries(&t.protectedSeries, key, sample.at); series != nil {
		insertAdaptiveSample(series.samples[:], &series.next, sample)
	}
}

type adaptiveRankingEvidence struct {
	weight, success, reliability float64
	median, fastestRecent        time.Duration
	ordinary                     int
	recentFailure                bool
}

func (e adaptiveRankingEvidence) sufficient() bool   { return e.weight >= adaptiveMinimum }
func (e adaptiveRankingEvidence) latencyKnown() bool { return e.success >= 3 && e.median > 0 }

// Called with t.mu held, in the same snapshot as the original health scores.
func (t *adaptiveTelemetry) rankingEvidence(key adaptiveSampleKey, now time.Time) adaptiveRankingEvidence {
	var e adaptiveRankingEvidence
	type point struct {
		latency time.Duration
		weight  float64
	}
	var values [adaptiveSamples + 8]point
	count := 0
	add := func(s adaptiveSample, weight float64) {
		e.weight += weight
		if s.success {
			e.success += weight
			values[count] = point{s.latency, weight}
			count++
		}
	}
	ordinary := t.series[key]
	var recovered time.Time
	if ordinary != nil {
		recovered = ordinary.health.RecoveredAt
		for _, s := range ordinary.samples {
			if !s.at.After(recovered) || s.at.After(now) || now.Sub(s.at) >= adaptiveRecentWindow {
				continue
			}
			e.ordinary++
			e.recentFailure = e.recentFailure || !s.success
			if s.success && (e.fastestRecent == 0 || s.latency < e.fastestRecent) {
				e.fastestRecent = s.latency
			}
			add(s, 1)
		}
	}
	// Don't dilute a recent ordinary failure with protected successes.
	if series := t.protectedSeries[key]; series != nil && e.ordinary < adaptiveMinimum && !e.recentFailure {
		taken := 0
		for offset := 1; offset <= adaptiveSamples && taken < 8; offset++ {
			s := series.samples[(series.next+adaptiveSamples-offset)%adaptiveSamples]
			if !s.at.After(recovered) || s.at.After(now) || now.Sub(s.at) >= adaptiveRecentWindow {
				continue
			}
			e.recentFailure = e.recentFailure || !s.success
			add(s, 0.5)
			taken++
		}
	}
	if ordinary != nil && !e.sufficient() {
		for _, s := range ordinary.samples {
			age := now.Sub(s.at)
			if !s.at.After(recovered) || age < adaptiveRecentWindow || age >= adaptiveWindow {
				continue
			}
			add(s, math.Exp2(-float64(age)/float64(adaptiveHalfLife)))
		}
	}
	if e.weight > 0 {
		e.reliability = e.success / e.weight
	}
	slices.SortFunc(values[:count], func(a, b point) int { return cmp.Compare(a.latency, b.latency) })
	var cumulative float64
	for i, v := range values[:count] {
		cumulative += v.weight
		if cumulative >= e.success/2 {
			e.median = v.latency
			if cumulative == e.success/2 && i+1 < count {
				e.median += (values[i+1].latency - v.latency) / 2
			}
			break
		}
	}
	return e
}

func adaptiveRankingPeers(a, b *Account, keys map[int64]adaptiveSampleKey, peers adaptivePeerMatch) bool {
	return a.Platform == b.Platform && keys[a.ID].model != "" && keys[a.ID].model == keys[b.ID].model &&
		validAdaptiveStreamRate(a) && validAdaptiveStreamRate(b) && peers(a, b)
}

// Pick against common reference points instead of using non-transitive
// pairwise tolerances in sort.Less. Preserve fallback order within each pool.
func rankAdaptiveEvidence[T any](pool []T, account func(T) *Account, peers adaptivePeerMatch, scores map[int64]adaptiveScore, evidence map[int64]adaptiveRankingEvidence) string {
	seen := make([]bool, len(pool))
	reason := "insufficient"
	for i, item := range pool {
		base := account(item)
		if seen[i] || !scores[base.ID].health.allowsAlternative() {
			continue
		}
		positions := []int{i}
		for j := i + 1; j < len(pool); j++ {
			candidate := account(pool[j])
			if !seen[j] && scores[candidate.ID].health.allowsAlternative() && peers(base, candidate) {
				positions = append(positions, j)
				seen[j] = true
			}
		}
		if len(positions) < 2 {
			continue
		}
		at := func(pos int) adaptiveRankingEvidence { return evidence[account(pool[positions[pos]]).ID] }
		winner, why := adaptiveRankingWinner(len(positions), at)
		if i == 0 {
			reason = why
		}
		selected := pool[positions[winner]]
		for j := winner; j > 0; j-- {
			pool[positions[j]] = pool[positions[j-1]]
		}
		pool[i] = selected
	}
	return reason
}

func adaptiveRankingWinner(count int, at func(int) adaptiveRankingEvidence) (int, string) {
	base := at(0)
	if !base.sufficient() {
		if base.ordinary >= 2 && !base.recentFailure {
			winner := 0
			for i := 1; i < count; i++ {
				e := at(i)
				if e.sufficient() && !e.recentFailure && e.latencyKnown() && e.median < 20*time.Second &&
					adaptiveLatencyRegression(base.fastestRecent, e.median) && (winner == 0 || e.median < at(winner).median) {
					winner = i
				}
			}
			if winner > 0 {
				return winner, "first_output"
			}
		}
		return 0, "insufficient"
	}
	best, known := base.reliability, 1
	for i := 1; i < count; i++ {
		if e := at(i); e.sufficient() {
			best = math.Max(best, e.reliability)
			known++
		}
	}
	if known == 1 {
		return 0, "insufficient"
	}
	winner, fastest := -1, -1
	for i := 0; i < count; i++ {
		e := at(i)
		if !e.sufficient() || best-e.reliability >= 0.05-1e-12 {
			continue
		}
		if winner < 0 {
			winner = i
		}
		if e.latencyKnown() && e.median < 20*time.Second && (fastest < 0 || e.median < at(fastest).median) {
			fastest = i
		}
	}
	reason := "close"
	if winner != 0 {
		reason = "reliability"
	}
	if fastest >= 0 && at(winner).latencyKnown() && adaptiveLatencyRegression(at(winner).median, at(fastest).median) {
		if winner == 0 {
			reason = "first_output"
		}
		winner = fastest
	}
	return winner, reason
}

// The scheduler builds several pools synchronously. Keep the first intent
// through refresh, overflow and wait passes, then report the actual result.
type adaptiveDecisionKey struct{}
type adaptiveDecision struct {
	preferred, probe    int64
	reason, probeReason string
	evidence            adaptiveRankingEvidence
}

func (d *adaptiveDecision) log(ctx context.Context, group int64, decision OpenAIAccountScheduleDecision, selection *AccountSelectionResult) {
	var selected int64
	if selection != nil && selection.Account != nil {
		selected = selection.Account.ID
	}
	wait := selection != nil && selection.WaitPlan != nil
	reason := d.reason
	level := slog.LevelDebug
	switch {
	case decision.StickyPreviousHit:
		reason = "previous"
	case decision.StickySessionHit:
		reason = "sticky"
	case d.probe > 0 && d.probe == selected && !wait:
		reason = d.probeReason
	case d.probe > 0 || d.preferred > 0 && d.preferred != selected:
		reason = "slot_or_eligibility_fallback"
	}
	if wait || d.probe > 0 || reason == "slot_or_eligibility_fallback" || reason == "first_output" || reason == "reliability" || reason == "health" || reason == "observations" {
		level = slog.LevelInfo
	}
	slog.Log(ctx, level, "gateway.adaptive_decision", "group_id", group, "preferred_id", d.preferred,
		"selected_id", selected, "waiting", wait, "reason", reason, "preferred_reason", d.reason,
		"probe_id", d.probe, "probe_reason", d.probeReason, "weight", d.evidence.weight, "success_weight", d.evidence.success,
		"median_ms", d.evidence.median.Milliseconds())
}
