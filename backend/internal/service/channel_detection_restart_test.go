package service

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

func TestChannelDetectionRestartPrivateDiagnostics(t *testing.T) {
	ctx := context.Background()
	s := newDetectionFixture(t)
	s.cfg.Groups = s.cfg.Groups[:1]
	s.cfg.PublicManualEnabled = new(true)
	require.NoError(t, s.Save(ctx, s.cfg))
	_, _, latest, err := s.state(ctx, true)
	require.NoError(t, err)
	for _, reason := range []string{"timeout", "svg_rejected", "upstream", "interrupted", "invalid_response", "unknown"} {
		latest.Samples[1] = &ChannelDetectionSample{Pelican: "error", GenerationFailure: reason}
		latest.Images[1] = channelDetectionImage{Model: s.cfg.Groups[0].Model, ChannelDetectionSample: ChannelDetectionSample{Pelican: "generated", SVG: testDetectionSVG, GenerationFailure: reason}}
		data, err := json.Marshal(latest)
		require.NoError(t, err)
		require.NoError(t, s.storage.Set(ctx, SettingKeyChannelDetectionLatest, string(data)))
		admin, err := s.AdminGroups(ctx)
		require.NoError(t, err)
		if reason == "unknown" {
			require.Empty(t, admin[0].GenerationFailure)
		} else {
			require.Equal(t, reason, admin[0].GenerationFailure)
		}
		public, err := s.PublicGroups(ctx)
		require.NoError(t, err)
		require.NotEmpty(t, public[0].Sample.SVG)
		data, err = json.Marshal(public)
		require.NoError(t, err)
		require.NotContains(t, string(data), "generation_failure")
	}
}

func TestChannelDetectionRestartGeneration(t *testing.T) {
	for _, mode := range []string{"manual", "scheduled"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx := context.Background()
				s := newDetectionFixture(t)
				s.cfg.Groups = s.cfg.Groups[:1]
				require.NoError(t, s.Save(ctx, s.cfg))
				_, _, latest, err := s.state(ctx, true)
				require.NoError(t, err)
				latest.AttemptedAt[1] = time.Now()
				latest.RunningByGroup[1] = channelDetectionRun{GroupID: 1, Owner: "lost", SampleID: "aborted", Source: "automatic"}
				latest.Samples[1] = &ChannelDetectionSample{Pelican: "generated", CheckedAt: time.Now().Add(-time.Hour), SVG: testDetectionSVG,
					Review: &ChannelDetectionReview{Status: detectionReviewComplete, Final: detectionQualityObvious}}
				latest.rememberImage(s.cfg.Groups[0], latest.Samples[1])
				latest.Proofs = map[int64]ChannelDetectionProof{1: {SampleID: "previous"}}
				data, err := json.Marshal(latest)
				require.NoError(t, err)
				require.NoError(t, s.storage.Set(ctx, SettingKeyChannelDetectionLatest, string(data)))
				calls := 0
				s.Start(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					calls++
					w.WriteHeader(http.StatusServiceUnavailable)
				}))
				defer func() { require.NoError(t, s.Stop(ctx)) }()
				synctest.Wait()
				require.Zero(t, calls)
				admin, err := s.AdminGroups(ctx)
				require.NoError(t, err)
				require.Equal(t, "idle", admin[0].TriggerState)
				data, err = json.Marshal(admin[0])
				require.NoError(t, err)
				require.Contains(t, string(data), `"generation_failure":"interrupted"`)
				require.Empty(t, admin[0].SampleID)
				require.Equal(t, "error", admin[0].Latest.Pelican)
				public, err := s.PublicGroups(ctx)
				require.NoError(t, err)
				require.NotEmpty(t, public[0].Sample.SVG)
				require.Equal(t, detectionReviewDetectionFailed, public[0].LatestReview.Status)
				require.Empty(t, public[0].LatestReview.Final)
				data, err = json.Marshal(public)
				require.NoError(t, err)
				require.NotContains(t, string(data), "generation_failure")
				if mode == "manual" {
					_, err = s.Trigger(ctx, 1)
					require.NoError(t, err)
				} else {
					time.Sleep(time.Hour)
				}
				synctest.Wait()
				require.Positive(t, calls)
				_, _, latest, err = s.state(ctx, true)
				require.NoError(t, err)
				require.Empty(t, latest.RunningByGroup)
			})
		})
	}
}
