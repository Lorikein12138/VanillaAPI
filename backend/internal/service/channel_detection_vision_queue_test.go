package service

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestChannelDetectionVisionConcurrency(t *testing.T) {
	s := newDetectionFixture(t)
	cfg, err := s.Config(t.Context())
	require.NoError(t, err)
	require.Equal(t, 1, *cfg.VisionConcurrency)
	for _, n := range []int{0, -1, 5} {
		s.cfg.VisionConcurrency = &n
		require.ErrorIs(t, s.Save(t.Context(), s.cfg), errDetectionConfig)
	}
	s.cfg.VisionConcurrency = new(3)
	require.NoError(t, s.Save(t.Context(), s.cfg))
	s.cfg.VisionConcurrency = nil
	require.NoError(t, s.Save(t.Context(), s.cfg))
	cfg, err = s.Config(t.Context())
	require.NoError(t, err)
	require.Equal(t, 3, *cfg.VisionConcurrency)
}

func TestChannelDetectionVisionQueueRecovery(t *testing.T) {
	s := newDetectionFixture(t)
	s.cfg.Groups = s.cfg.Groups[:1]
	s.cfg.VisionReviewer = &ChannelDetectionVisionConfig{BaseURL: "https://8.8.8.8", Protocol: detectionVisionOpenAI, Model: "review"}
	s.cfg.VisionAPIKey = "test-only-key"
	var calls atomic.Int32
	s.vision = channelDetectionVisionReviewer{accounts: detectionTestVisionAccounts{}, encryptor: detectionTestVisionEncryptor{},
		customBudget: detectionTestVisionBudget(func(context.Context) (func(), error) { return nil, ErrDetectionVisionBusy }),
		upstream: detectionRoundTripFunc(func(*http.Request) (*http.Response, error) {
			code := 200
			if calls.Add(1) == 1 {
				code = 429
			}
			return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(`{"choices":[{"finish_reason":"stop","message":{"content":"normal"}}]}`))}, nil
		})}
	require.NoError(t, s.Save(t.Context(), s.cfg))
	s.tickAndWait(t.Context(), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { writeDetectionSVG(t, w) }))
	groups, err := s.PublicGroups(t.Context())
	require.NoError(t, err)
	require.Equal(t, detectionReviewPending, groups[0].LatestReview.Status)
	require.Zero(t, calls.Load())
	next := newDetectionFixture(t)
	next.settings, next.coordinator = s.storage, s.storage
	next.vision = s.vision
	next.vision.customBudget = detectionTestVisionBudget(func(context.Context) (func(), error) { return func() {}, nil })
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	next.tickAndWait(ctx, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("repeated generation") }))
	require.Equal(t, int32(2), calls.Load())
	groups, err = next.PublicGroups(ctx)
	require.NoError(t, err)
	require.Equal(t, detectionReviewComplete, groups[0].LatestReview.Status)
	require.Equal(t, detectionQualityNormal, groups[0].LatestReview.Final)
}

func TestChannelDetectionVisionRetryLimit(t *testing.T) {
	for _, reason := range []channelDetectionVisionFailure{detectionVisionTransient, detectionVisionTimeout} {
		item := &ChannelDetectionSample{Review: &ChannelDetectionReview{}, VisionJob: &detectionVisionJob{}}
		for n := 1; n <= 3; n++ {
			item.VisionJob.Attempts = n
			item.Review.Status = detectionReviewReviewing
			before := time.Now()
			item.finishReview("", reason)
			if n < 3 {
				require.Equal(t, detectionReviewPending, item.Review.Status)
				require.False(t, item.VisionJob.ReadyAt.Before(before.Add(time.Second<<n)))
			}
		}
		require.Nil(t, item.VisionJob)
		require.Equal(t, detectionReviewFailed, item.Review.Status)
		require.Empty(t, item.Review.Final)
	}
	for _, reason := range []channelDetectionVisionFailure{detectionVisionResponse, detectionVisionRequest, detectionVisionAccount} {
		item := &ChannelDetectionSample{Review: &ChannelDetectionReview{}, VisionJob: &detectionVisionJob{Attempts: 1}}
		item.finishReview("", reason)
		require.Nil(t, item.VisionJob)
		require.Equal(t, reason, item.VisionFailure)
	}
}

func TestChannelDetectionVisionTransport(t *testing.T) {
	_, target, err := detectionVisionEndpoint(nil, ChannelDetectionVisionConfig{BaseURL: "https://8.8.8.8", Model: "vision"})
	require.NoError(t, err)
	require.Equal(t, 4, target.concurrency)
	for _, networkErr := range []error{io.ErrUnexpectedEOF, context.DeadlineExceeded} {
		reviewer := channelDetectionVisionReviewer{upstream: detectionRoundTripFunc(func(*http.Request) (*http.Response, error) { return nil, networkErr })}
		_, err := reviewer.requestText(t.Context(), target, []byte{1}, "prompt")
		require.ErrorIs(t, err, errDetectionVisionTransient)
	}
}

func TestChannelDetectionVisionSharedSlot(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	s := newDetectionFixture(t)
	s.cfg.VisionReviewer = &ChannelDetectionVisionConfig{BaseURL: "https://8.8.8.8", Protocol: detectionVisionOpenAI, Model: "review"}
	s.cfg.VisionAPIKey = "test-only-key"
	slot := make(chan struct{}, 1)
	var waiting, calls, inFlight atomic.Int32
	resume := make(chan struct{})
	s.vision = channelDetectionVisionReviewer{accounts: detectionTestVisionAccounts{}, encryptor: detectionTestVisionEncryptor{},
		customBudget: detectionTestVisionBudget(func(ctx context.Context) (func(), error) {
			waiting.Add(1)
			select {
			case slot <- struct{}{}:
				return func() { <-slot }, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}),
		upstream: detectionRoundTripFunc(func(request *http.Request) (*http.Response, error) {
			if inFlight.Add(1) != 1 {
				t.Error("overlapping visual requests")
			}
			defer inFlight.Add(-1)
			calls.Add(1)
			select {
			case <-resume:
			case <-request.Context().Done():
				return nil, request.Context().Err()
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"choices":[{"finish_reason":"stop","message":{"content":"normal"}}]}`))}, nil
		})}
	require.NoError(t, s.Save(ctx, s.cfg))
	s.worker, s.gateway = ctx, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { writeDetectionSVG(t, w) })
	defer s.runs.Wait()
	defer cancel()
	_, err := s.Trigger(ctx, 1)
	require.NoError(t, err)
	require.Eventually(t, func() bool { return calls.Load() == 1 }, 2*time.Second, 10*time.Millisecond)
	s.tick(ctx)
	require.Eventually(t, func() bool { return waiting.Load() == 2 }, 2*time.Second, 10*time.Millisecond)
	results, err := s.AdminGroups(ctx)
	require.NoError(t, err)
	require.Equal(t, detectionReviewReviewing, results[0].LatestReview.Status)
	require.Equal(t, detectionReviewPending, results[1].LatestReview.Status)
	_, err = s.Trigger(ctx, 2)
	require.ErrorIs(t, err, ErrDetectionBusy)
	done := make(chan error, 1)
	go func() {
		_, err := s.TestVision(ctx, ChannelDetectionVisionTestInput{Groups: s.cfg.Groups, VisionReviewer: ChannelDetectionVisionInput{ChannelDetectionVisionConfig: *s.cfg.VisionReviewer, APIKey: s.cfg.VisionAPIKey}})
		done <- err
	}()
	require.Eventually(t, func() bool { return waiting.Load() == 3 }, 2*time.Second, 10*time.Millisecond)
	require.EqualValues(t, 1, calls.Load())
	close(resume)
	require.NoError(t, <-done)
	s.runs.Wait()
	require.EqualValues(t, 3, calls.Load())
	results, err = s.AdminGroups(ctx)
	require.NoError(t, err)
	for _, group := range results {
		require.Equal(t, detectionReviewComplete, group.LatestReview.Status)
	}
}
