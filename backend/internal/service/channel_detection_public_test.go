package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

func TestChannelDetectionPublicCooldownUsesSharedCompletion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		s := newDetectionFixture(t)
		next := newDetectionFixture(t)
		next.settings, next.coordinator = s.storage, s.storage
		s.cfg.Enabled = false
		s.cfg.PublicManualEnabled = new(true)
		s.cfg.PublicManualCooldownEnabled = new(true)
		s.cfg.SuspensionEnabled = new(true)
		s.cfg.AutoConfirmMissingSVG = new(true)
		require.NoError(t, s.Save(ctx, s.cfg))
		_, _, snapshot, err := s.state(ctx, true)
		require.NoError(t, err)
		prior := time.Now().UTC().Add(-2 * time.Hour)
		snapshot.AttemptedAt[1] = prior
		snapshot.LastSlot = map[int64]time.Time{1: prior}
		raw, err := json.Marshal(snapshot)
		require.NoError(t, err)
		require.NoError(t, s.storage.Set(ctx, SettingKeyChannelDetectionLatest, string(raw)))

		inFlight := make(chan struct{})
		resume := make(chan struct{})
		s.Start(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			binding := detectionBindingFromContext(req.Context())
			_, settle := observeDetectionAttempt(req, binding.budget, &Account{ID: 123})
			close(inFlight)
			select {
			case <-resume:
			case <-req.Context().Done():
				settle(nil)
				return
			}
			settle(&http.Response{StatusCode: http.StatusServiceUnavailable})
			w.WriteHeader(http.StatusServiceUnavailable)
		}))
		next.Start(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			_, settle := observeDetectionAttempt(req, detectionBindingFromContext(req.Context()).budget, &Account{ID: 123})
			settle(&http.Response{StatusCode: http.StatusServiceUnavailable})
			w.WriteHeader(http.StatusServiceUnavailable)
		}))
		defer func() { require.NoError(t, next.Stop(context.Background())) }()
		defer func() { require.NoError(t, s.Stop(context.Background())) }()
		synctest.Wait()
		cards, err := s.PublicGroups(ctx)
		require.NoError(t, err)
		require.Len(t, cards, 2)
		require.Equal(t, int64(1), cards[0].GroupID)
		_, err = s.TriggerPublic(ctx, 999)
		require.ErrorIs(t, err, errDetectionPublicManualDisabled)
		_, err = s.Trigger(ctx, 1)
		require.ErrorIs(t, err, errDetectionDisabled)

		id, err := s.TriggerPublic(ctx, 1)
		require.NoError(t, err)
		require.NotEmpty(t, id)
		<-inFlight
		_, err = next.TriggerPublic(ctx, 1)
		require.ErrorIs(t, err, ErrDetectionBusy)
		time.Sleep(time.Minute)
		close(resume)
		synctest.Wait()
		_, _, snapshot, err = s.state(ctx, true)
		require.NoError(t, err)
		require.Equal(t, time.Now().UTC(), snapshot.PublicManualCompletedAt[1])
		require.Equal(t, prior, snapshot.AttemptedAt[1])
		require.Equal(t, prior, snapshot.LastSlot[1])
		require.Empty(t, snapshot.Proofs[1].SuspensionRevision)

		_, err = next.TriggerPublic(ctx, 2)
		require.NoError(t, err)
		synctest.Wait()
		acquired, err := s.storage.TryAcquire(ctx, 1, "vision-worker", time.Minute)
		require.NoError(t, err)
		require.True(t, acquired)
		_, err = next.TriggerPublic(ctx, 1)
		require.ErrorIs(t, err, errDetectionPublicCooldown)
		require.NoError(t, s.storage.Release(ctx, 1, "vision-worker"))
		time.Sleep(59 * time.Minute)
		_, err = next.TriggerPublic(ctx, 1)
		require.ErrorIs(t, err, errDetectionPublicCooldown)
		time.Sleep(time.Minute)
		_, err = next.TriggerPublic(ctx, 1)
		require.NoError(t, err)
		synctest.Wait()
		_, _, snapshot, err = next.state(ctx, true)
		require.NoError(t, err)
		completed := snapshot.PublicManualCompletedAt[1]
		time.Sleep(time.Minute)

		require.NoError(t, s.Stop(ctx))
		s.cfg.Enabled = true
		require.NoError(t, s.Save(ctx, s.cfg))
		next.tick(ctx)
		synctest.Wait()
		_, _, snapshot, err = next.state(ctx, true)
		require.NoError(t, err)
		require.Equal(t, "automatic", snapshot.Proofs[1].Source)
		require.Equal(t, completed, snapshot.PublicManualCompletedAt[1])
		require.True(t, completed.Before(snapshot.AttemptedAt[1]))
		_, err = next.TriggerPublic(ctx, 1)
		require.ErrorIs(t, err, errDetectionPublicCooldown)
	})
}

func TestChannelDetectionPublicCooldownStartsWhenVisionFinishes(t *testing.T) {
	for _, tc := range []struct {
		name    string
		disable bool
	}{
		{name: "completed"},
		{name: "disabled during review", disable: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx := t.Context()
				s := newDetectionFixture(t)
				s.cfg.Enabled = false
				s.cfg.Groups = s.cfg.Groups[:1]
				s.cfg.PublicManualEnabled = new(true)
				s.cfg.PublicManualCooldownEnabled = new(true)
				s.cfg.VisionReviewer = &ChannelDetectionVisionConfig{BaseURL: "https://8.8.8.8", Protocol: detectionVisionOpenAI, Model: "review"}
				s.cfg.VisionAPIKey = "test-only-key"
				started := make(chan struct{})
				resume := make(chan struct{})
				s.vision = channelDetectionVisionReviewer{
					accounts: detectionTestVisionAccounts{}, encryptor: detectionTestVisionEncryptor{},
					customBudget: detectionTestVisionBudget(func(context.Context) (func(), error) { return func() {}, nil }),
					upstream: detectionRoundTripFunc(func(req *http.Request) (*http.Response, error) {
						close(started)
						select {
						case <-resume:
						case <-req.Context().Done():
							return nil, req.Context().Err()
						}
						const review = `{"choices":[{"finish_reason":"stop","message":{"content":"coherent,long,sag,pair,joined,pedal,seen,mounted,both,grip"}}]}`
						return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(review))}, nil
					}),
				}
				require.NoError(t, s.Save(ctx, s.cfg))
				s.Start(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
					_, settle := observeDetectionAttempt(req, detectionBindingFromContext(req.Context()).budget, &Account{ID: 123})
					settle(&http.Response{StatusCode: http.StatusOK})
					writeDetectionSVG(t, w)
				}))
				defer func() { require.NoError(t, s.Stop(context.Background())) }()

				_, err := s.TriggerPublic(ctx, 1)
				require.NoError(t, err)
				synctest.Wait()
				select {
				case <-started:
				default:
					t.Fatal("visual review did not start with scheduling disabled")
				}
				_, _, latest, err := s.state(ctx, true)
				require.NoError(t, err)
				require.Empty(t, latest.PublicManualCompletedAt)
				require.Equal(t, detectionReviewReviewing, latest.Samples[1].Review.Status)

				time.Sleep(30 * time.Second)
				if tc.disable {
					s.cfg.VisionAPIKey = ""
					s.cfg.PublicManualEnabled = new(false)
					require.NoError(t, s.Save(ctx, s.cfg))
				}
				close(resume)
				synctest.Wait()
				_, _, latest, err = s.state(ctx, true)
				require.NoError(t, err)
				if tc.disable {
					require.Empty(t, latest.PublicManualCompletedAt)
					require.Equal(t, detectionVisionInterrupted, latest.Samples[1].VisionFailure)
					_, err = s.TriggerPublic(ctx, 1)
					require.ErrorIs(t, err, errDetectionPublicManualDisabled)
				} else {
					require.Equal(t, time.Now().UTC(), latest.PublicManualCompletedAt[1])
					require.Equal(t, detectionReviewComplete, latest.Samples[1].Review.Status)
				}
			})
		})
	}
}

func TestChannelDetectionPublicCooldownOnVisionRecoveryExhaustion(t *testing.T) {
	for _, tc := range []struct {
		name         string
		expiredModel bool
	}{
		{name: "exhausted"},
		{name: "selection changed", expiredModel: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			s := newDetectionFixture(t)
			s.cfg.Enabled = false
			s.cfg.Groups = s.cfg.Groups[:1]
			s.cfg.PublicManualEnabled = new(true)
			require.NoError(t, s.Save(ctx, s.cfg))
			_, config, latest, err := s.state(ctx, true)
			require.NoError(t, err)
			checkedAt := time.Now().UTC().Add(-time.Minute)
			latest.Samples[1] = &ChannelDetectionSample{
				CheckedAt: checkedAt, Pelican: "generated",
				Review: &ChannelDetectionReview{Status: detectionReviewReviewing},
				VisionJob: &detectionVisionJob{
					ID: "previous-vision-job", Source: channelDetectionPublicManualSource, Revision: config.VisionRevision,
					Attempts: detectionVisionAttempts, PublicSent: true,
				},
			}
			model := s.cfg.Groups[0].Model
			if tc.expiredModel {
				model = "previous-model"
			}
			latest.Images[1] = channelDetectionImage{
				Model: model, ChannelDetectionSample: ChannelDetectionSample{CheckedAt: checkedAt, SVG: testDetectionSVG},
			}
			raw, err := json.Marshal(latest)
			require.NoError(t, err)
			require.NoError(t, s.storage.Set(ctx, SettingKeyChannelDetectionLatest, string(raw)))

			s.processVisionJob(ctx, s.cfg.Groups[0], "previous-vision-job")
			_, _, latest, err = s.state(ctx, true)
			require.NoError(t, err)
			require.Nil(t, latest.Samples[1].VisionJob)
			require.Equal(t, detectionVisionInterrupted, latest.Samples[1].VisionFailure)
			if tc.expiredModel {
				require.Empty(t, latest.PublicManualCompletedAt)
			} else {
				require.True(t, latest.PublicManualCompletedAt[1].After(checkedAt))
			}
		})
	}
}

func TestChannelDetectionPublicPolicyChangesAndNoSend(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		s := newDetectionFixture(t)
		s.cfg.Enabled = false
		s.cfg.PublicManualEnabled = new(true)
		s.cfg.PublicManualCooldownEnabled = new(true)
		require.NoError(t, s.Save(ctx, s.cfg))
		sent := false
		s.Start(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			_, settle := observeDetectionAttempt(req, detectionBindingFromContext(req.Context()).budget, &Account{ID: 123})
			if sent {
				settle(&http.Response{StatusCode: http.StatusServiceUnavailable})
			} else {
				settle(nil)
			}
			w.WriteHeader(http.StatusServiceUnavailable)
		}))
		defer func() { require.NoError(t, s.Stop(context.Background())) }()
		_, err := s.TriggerPublic(ctx, 1)
		require.NoError(t, err)
		synctest.Wait()
		_, _, state, err := s.state(ctx, true)
		require.NoError(t, err)
		require.Empty(t, state.PublicManualCompletedAt)

		s.cfg.PublicManualCooldownEnabled = new(false)
		require.NoError(t, s.Save(ctx, s.cfg))
		sent = true
		for range 2 {
			_, err = s.TriggerPublic(ctx, 1)
			require.NoError(t, err)
			synctest.Wait()
		}
		s.cfg.PublicManualCooldownEnabled = new(true)
		require.NoError(t, s.Save(ctx, s.cfg))
		_, err = s.TriggerPublic(ctx, 1)
		require.ErrorIs(t, err, errDetectionPublicCooldown)
		s.groupRows[2].ModelAllowlist.Models = nil
		acquired, err := s.storage.TryAcquire(ctx, 2, "other-worker", time.Minute)
		require.NoError(t, err)
		require.True(t, acquired)
		_, err = s.TriggerPublic(ctx, 2)
		require.ErrorIs(t, err, errDetectionPublicManualDisabled)
		require.NoError(t, s.storage.Release(ctx, 2, "other-worker"))
		cards, err := s.PublicGroups(ctx)
		require.NoError(t, err)
		require.Len(t, cards, 1)

		s.cfg.Groups = s.cfg.Groups[1:]
		require.NoError(t, s.Save(ctx, s.cfg))
		_, _, state, err = s.state(ctx, true)
		require.NoError(t, err)
		require.Empty(t, state.PublicManualCompletedAt)
	})
}

func TestChannelDetectionPublicYieldsToDueScheduledGroup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		s := newDetectionFixture(t)
		s.cfg.Enabled = false
		s.cfg.PublicManualEnabled = new(true)
		require.NoError(t, s.Save(ctx, s.cfg))
		started := make(chan struct{})
		resume := make(chan struct{})
		runs := map[int64]int{}
		s.Start(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			id := detectionBindingFromContext(req.Context()).selection.GroupID
			runs[id]++
			if id == 1 && runs[id] == 1 {
				close(started)
				select {
				case <-resume:
				case <-req.Context().Done():
					return
				}
			}
			w.WriteHeader(http.StatusServiceUnavailable)
		}))
		defer func() { require.NoError(t, s.Stop(context.Background())) }()
		synctest.Wait()

		s.cfg.Enabled = true
		require.NoError(t, s.Save(ctx, s.cfg))
		_, plan, latest, err := s.state(ctx, true)
		require.NoError(t, err)
		latest.AttemptedAt[2] = time.Now().UTC()
		raw, err := json.Marshal(latest)
		require.NoError(t, err)
		require.NoError(t, s.storage.Set(ctx, SettingKeyChannelDetectionLatest, string(raw)))
		_, err = s.admit(ctx, s.cfg.Groups[0], latest.guard(plan), channelDetectionPublicManualSource)
		require.ErrorIs(t, err, ErrDetectionBusy)
		synctest.Wait()
		select {
		case <-started:
		default:
			t.Fatal("public admission did not wake scheduling for the due group")
		}
		for range 12 {
			_, err = s.TriggerPublic(ctx, 1)
			require.ErrorIs(t, err, ErrDetectionBusy)
		}
		_, err = s.TriggerPublic(ctx, 2)
		require.NoError(t, err)
		close(resume)
		synctest.Wait()
		_, _, latest, err = s.state(ctx, true)
		require.NoError(t, err)
		require.Equal(t, map[int64]int{1: 1, 2: 1}, runs)
		require.Equal(t, "automatic", latest.Proofs[1].Source)
		require.Equal(t, channelDetectionPublicManualSource, latest.Proofs[2].Source)

		_, err = s.TriggerPublic(ctx, 1)
		require.NoError(t, err)
		synctest.Wait()
	})
}

func TestChannelDetectionCancelFirstScheduledAttemptIgnoresPublicSample(t *testing.T) {
	ctx := t.Context()
	s := newDetectionFixture(t)
	s.cfg.PublicManualEnabled = new(true)
	require.NoError(t, s.Save(ctx, s.cfg))
	_, _, latest, err := s.state(ctx, true)
	require.NoError(t, err)
	latest.Samples[1] = &ChannelDetectionSample{CheckedAt: time.Now().UTC().Add(-time.Minute)}
	latest.Proofs = map[int64]ChannelDetectionProof{1: {Source: channelDetectionPublicManualSource}}
	latest.RunningByGroup[1] = channelDetectionRun{GroupID: 1, Owner: "other-worker", Source: "automatic"}
	latest.AttemptedAt[1] = time.Now().UTC()
	raw, err := json.Marshal(latest)
	require.NoError(t, err)
	require.NoError(t, s.storage.Set(ctx, SettingKeyChannelDetectionLatest, string(raw)))
	s.cfg.IntervalMinutes = 120
	require.NoError(t, s.Save(ctx, s.cfg))

	_, _, latest, err = s.state(ctx, true)
	require.NoError(t, err)
	require.Empty(t, latest.RunningByGroup)
	require.Empty(t, latest.AttemptedAt)
}

func TestChannelDetectionAdminCardTrigger(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		s := newDetectionFixture(t)
		s.cfg.Groups = s.cfg.Groups[:1]
		s.cfg.PublicManualCooldownEnabled = new(true)
		require.NoError(t, s.Save(ctx, s.cfg))
		_, _, latest, err := s.state(ctx, true)
		require.NoError(t, err)
		latest.AttemptedAt[1] = time.Now().UTC()
		latest.recordPublicCompletion(1, time.Now().Add(-time.Minute))
		raw, err := json.Marshal(latest)
		require.NoError(t, err)
		require.NoError(t, s.storage.Set(ctx, SettingKeyChannelDetectionLatest, string(raw)))
		cards, err := s.PublicGroups(ctx)
		require.NoError(t, err)
		require.Zero(t, cards[0].GroupID)
		cards, err = s.AdminCards(ctx)
		require.NoError(t, err)
		require.Equal(t, int64(1), cards[0].GroupID)
		s.Start(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			_, settle := observeDetectionAttempt(req, detectionBindingFromContext(req.Context()).budget, &Account{ID: 456})
			settle(&http.Response{StatusCode: http.StatusOK})
			writeDetectionSVG(t, w)
		}))
		defer func() { require.NoError(t, s.Stop(context.Background())) }()
		_, err = s.TriggerPublic(ctx, 1)
		require.ErrorIs(t, err, errDetectionPublicManualDisabled)
		_, err = s.TriggerAdminCard(ctx, 1)
		require.NoError(t, err)
		synctest.Wait()
		_, _, after, err := s.state(ctx, true)
		require.NoError(t, err)
		require.Equal(t, time.Now().UTC(), after.PublicManualCompletedAt[1])
		s.cfg.PublicManualEnabled = new(true)
		require.NoError(t, s.Save(ctx, s.cfg))
		time.Sleep(time.Minute)
		_, err = s.TriggerAdminCard(ctx, 1)
		require.NoError(t, err)
		synctest.Wait()
		_, _, after, err = s.state(ctx, true)
		require.NoError(t, err)
		require.Equal(t, time.Now().UTC(), after.PublicManualCompletedAt[1])
		_, err = s.TriggerPublic(ctx, 1)
		require.ErrorIs(t, err, errDetectionPublicCooldown)
		require.NoError(t, s.storage.Set(ctx, SettingKeyChannelDetectionFeature, ""))
		_, err = s.TriggerAdminCard(ctx, 1)
		require.ErrorIs(t, err, errDetectionPublicManualDisabled)
	})
}

func TestChannelDetectionRecheckRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		s := newDetectionFixture(t)
		s.cfg.Groups = s.cfg.Groups[:1]
		s.cfg.PublicManualEnabled, s.cfg.PublicManualCooldownEnabled, s.cfg.SuspensionEnabled = new(true), new(true), new(true)
		require.NoError(t, s.Save(ctx, s.cfg))
		_, _, latest, err := s.state(ctx, true)
		require.NoError(t, err)
		now := time.Now().UTC()
		latest.recordPublicCompletion(1, now)
		latest.AttemptedAt[1] = now
		latest.Samples[1] = &ChannelDetectionSample{CheckedAt: now, Pelican: "generated", SVG: testDetectionSVG}
		proof := ChannelDetectionProof{Version: 2, SampleID: "abc", AccountID: 123, Sends: 1, CompletedAt: &now, RouteFingerprint: strings.Repeat("a", 64)}
		latest.Proofs = map[int64]ChannelDetectionProof{1: proof}
		save := func() {
			raw, err := json.Marshal(latest)
			require.NoError(t, err)
			require.NoError(t, s.storage.Set(ctx, SettingKeyChannelDetectionLatest, string(raw)))
		}
		save()
		_, err = s.MarkObvious(ctx, 1, s.cfg.Groups[0].Model, proof.SampleID)
		require.NoError(t, err)
		require.NoError(t, s.storage.Set(ctx, SettingKeyChannelDetectionFeature, "rotated"))
		_, err = s.MarkObvious(ctx, 1, s.cfg.Groups[0].Model, proof.SampleID)
		require.NoError(t, err)
		_, _, latest, err = s.state(ctx, true)
		require.NoError(t, err)
		var stored channelDetectionSnapshot
		require.NoError(t, json.Unmarshal([]byte(latest.stored), &stored))
		require.Equal(t, "rotated", stored.Feature)
		proof.RecheckUntil = new(now.Add(time.Minute))
		latest.Proofs[1] = proof
		save()
		s.Start(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if ChannelDetectionExcludedAccount(req.Context()) != 0 {
				t.Error("recovered account must not be excluded")
			}
			writeDetectionSVG(t, w)
		}))
		defer func() { require.NoError(t, s.Stop(context.Background())) }()
		synctest.Wait()
		held, err := s.storage.TryAcquire(ctx, 1, "busy", time.Minute)
		require.NoError(t, err)
		require.True(t, held)
		_, err = s.TriggerPublic(ctx, 1)
		require.ErrorIs(t, err, errDetectionPublicCooldown)
		require.NoError(t, s.storage.Release(ctx, 1, "busy"))
		s.storage.recoverAtReservation = true
		s.storage.suspensions = map[int64]time.Time{123: *proof.RecheckUntil}
		_, err = s.TriggerPublic(ctx, 1)
		require.ErrorIs(t, err, errDetectionPublicCooldown)
		s.storage.suspensions = map[int64]time.Time{123: *proof.RecheckUntil}
		_, err = s.TriggerAdminCard(ctx, 1)
		require.NoError(t, err)
		synctest.Wait()
		_, _, after, err := s.state(ctx, true)
		require.NoError(t, err)
		require.Equal(t, channelDetectionAdminCardSource, after.Proofs[1].Source)
	})
}

func TestChannelDetectionPublicRecheck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		s := newDetectionFixture(t)
		s.cfg.Groups = s.cfg.Groups[:1]
		s.cfg.PublicManualEnabled, s.cfg.PublicManualCooldownEnabled, s.cfg.SuspensionEnabled = new(true), new(true), new(true)
		require.NoError(t, s.Save(ctx, s.cfg))
		_, _, latest, err := s.state(ctx, true)
		require.NoError(t, err)
		now := time.Now().UTC()
		latest.recordPublicCompletion(1, now)
		latest.AttemptedAt[1] = now
		latest.Samples[1] = &ChannelDetectionSample{CheckedAt: now, Pelican: "generated", SVG: testDetectionSVG}
		latest.rememberImage(s.cfg.Groups[0], latest.Samples[1])
		latest.Samples[1].SVG = ""
		proof := ChannelDetectionProof{Version: 2, SampleID: "original", AccountID: 123, Sends: 1, CompletedAt: &now, RouteFingerprint: strings.Repeat("a", 64)}
		latest.Proofs = map[int64]ChannelDetectionProof{1: proof}
		save := func() {
			raw, err := json.Marshal(latest)
			require.NoError(t, err)
			require.NoError(t, s.storage.Set(ctx, SettingKeyChannelDetectionLatest, string(raw)))
		}
		save()
		_, err = s.MarkObvious(ctx, 1, s.cfg.Groups[0].Model, proof.SampleID)
		require.NoError(t, err)
		_, _, latest, err = s.state(ctx, true)
		require.NoError(t, err)
		require.Empty(t, latest.Samples[1].SVG)
		resume := make(chan struct{})
		s.Start(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if ChannelDetectionExcludedAccount(req.Context()) != 123 {
				t.Error("suspended account was not excluded")
			}
			req.Header.Set("X-Api-Key", "fixture")
			_, settle := observeDetectionAttempt(req, detectionBindingFromContext(req.Context()).budget, &Account{ID: 456, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "fixture"}})
			<-resume
			settle(&http.Response{StatusCode: http.StatusOK})
			writeDetectionSVG(t, w)
		}))
		defer func() { require.NoError(t, s.Stop(context.Background())) }()
		synctest.Wait()
		_, err = s.TriggerPublic(ctx, 1)
		require.ErrorIs(t, err, errDetectionPublicCooldown, "mark alone")
		proof.RecheckUntil = new(now.Add(time.Minute))
		latest.Proofs[1] = proof
		save()
		cards, err := s.PublicGroups(ctx)
		require.NoError(t, err)
		require.False(t, cards[0].CanRecheck, "early manual recovery")
		_, err = s.TriggerPublic(ctx, 1)
		require.ErrorIs(t, err, errDetectionPublicCooldown)
		s.storage.suspensions = map[int64]time.Time{123: *proof.RecheckUntil}
		cards, err = s.PublicGroups(ctx)
		require.NoError(t, err)
		require.True(t, cards[0].CanRecheck)
		require.NoError(t, s.storage.Set(ctx, SettingKeyChannelDetectionFeature, "enable-two"))
		_, _, rotated, err := s.state(ctx, true)
		require.NoError(t, err)
		require.Nil(t, rotated.Proofs[1].RecheckUntil)
		require.NoError(t, s.storage.Set(ctx, SettingKeyChannelDetectionFeature, "enable-one"))
		held, err := s.storage.TryAcquire(ctx, 1, "busy", time.Minute)
		require.NoError(t, err)
		require.True(t, held)
		_, err = s.TriggerPublic(ctx, 1)
		require.ErrorIs(t, err, ErrDetectionBusy)
		require.NoError(t, s.storage.Release(ctx, 1, "busy"))
		results := make(chan error, 2)
		for range 2 {
			go func() { _, err := s.TriggerPublic(ctx, 1); results <- err }()
		}
		a, b := <-results, <-results
		if a != nil {
			a, b = b, a
		}
		_, contended := s.TriggerPublic(ctx, 1)
		close(resume)
		require.NoError(t, a)
		require.ErrorIs(t, b, ErrDetectionBusy)
		require.ErrorIs(t, contended, ErrDetectionBusy)
		synctest.Wait()
		_, _, after, err := s.state(ctx, true)
		require.NoError(t, err)
		require.Nil(t, after.Proofs[1].RecheckUntil)
		require.Equal(t, int64(456), after.Proofs[1].AccountID)
		_, err = s.TriggerPublic(ctx, 1)
		require.ErrorIs(t, err, errDetectionPublicCooldown)
	})
}
