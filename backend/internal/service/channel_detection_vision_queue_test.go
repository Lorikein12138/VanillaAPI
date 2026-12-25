package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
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
	t.Run("rate limit", func(t *testing.T) {
		testChannelDetectionVisionQueueRecovery(t, func() (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusTooManyRequests, Body: http.NoBody}, nil
		})
	})
	t.Run("connection closed before response", func(t *testing.T) {
		testChannelDetectionVisionQueueRecovery(t, func() (*http.Response, error) {
			return nil, &url.Error{Op: "Post", Err: io.EOF}
		})
	})
}

func testChannelDetectionVisionQueueRecovery(t *testing.T, firstReply func() (*http.Response, error)) {
	t.Helper()
	s := newDetectionFixture(t)
	s.cfg.Groups = s.cfg.Groups[:1]
	s.cfg.VisionReviewer = &ChannelDetectionVisionConfig{BaseURL: "https://8.8.8.8", Protocol: detectionVisionOpenAI, Model: "review"}
	s.cfg.VisionAPIKey = "test-only-key"
	var calls atomic.Int32
	s.vision = channelDetectionVisionReviewer{accounts: detectionTestVisionAccounts{}, encryptor: detectionTestVisionEncryptor{},
		customBudget: detectionTestVisionBudget(func(context.Context) (func(), error) { return nil, ErrDetectionVisionBusy }),
		upstream: detectionRoundTripFunc(func(*http.Request) (*http.Response, error) {
			if calls.Add(1) == 1 {
				return firstReply()
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"choices":[{"finish_reason":"stop","message":{"content":"coherent,long,tail,pair,joined,pedal,seen,mounted,both,grip"}}]}`))}, nil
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
	require.Equal(t, detectionQualitySuspected, groups[0].LatestReview.Final)
}

func TestChannelDetectionVisionRequestDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		s := newDetectionFixture(t)
		s.cfg.Groups = s.cfg.Groups[:1]
		s.cfg.VisionReviewer = &ChannelDetectionVisionConfig{BaseURL: "https://8.8.8.8", Protocol: detectionVisionOpenAI, Model: "review"}
		s.cfg.VisionAPIKey = "test-only-key"
		calls := 0
		s.vision = channelDetectionVisionReviewer{
			accounts: detectionTestVisionAccounts{}, encryptor: detectionTestVisionEncryptor{},
			customBudget: detectionTestVisionBudget(func(context.Context) (func(), error) { return func() {}, nil }),
			upstream: detectionRoundTripFunc(func(req *http.Request) (*http.Response, error) {
				calls++
				deadline, ok := req.Context().Deadline()
				if !ok || time.Until(deadline) != 60*time.Second {
					t.Errorf("visual review deadline = %v, want 60s", time.Until(deadline))
					return nil, context.DeadlineExceeded
				}
				if calls == 1 {
					<-req.Context().Done()
					return nil, req.Context().Err()
				}
				time.Sleep(59 * time.Second)
				if err := req.Context().Err(); err != nil {
					return nil, err
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"choices":[{"finish_reason":"stop","message":{"content":"coherent,long,tail,pair,joined,pedal,seen,mounted,both,grip"}}]}`))}, nil
			}),
		}
		require.NoError(t, s.Save(ctx, s.cfg))
		started := time.Now()
		s.tickAndWait(ctx, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { writeDetectionSVG(t, w) }))

		require.Equal(t, 2, calls)
		require.Equal(t, 121*time.Second, time.Since(started))
		groups, err := s.PublicGroups(ctx)
		require.NoError(t, err)
		require.Len(t, groups, 1)
		require.NotNil(t, groups[0].LatestReview)
		require.Equal(t, detectionReviewComplete, groups[0].LatestReview.Status)
		require.Equal(t, detectionQualitySuspected, groups[0].LatestReview.Final)
	})
}

func TestChannelDetectionGeminiQueue(t *testing.T) {
	const limited = `{"candidates":[{"finishReason":"MAX_TOKENS"}]}`
	const invalid = `{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"private-answer"}]}}]}`
	const valid = `{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"coherent,long,tail,pair,joined,pedal,seen,mounted,both,grip"}]}}]}`
	for _, tc := range []struct {
		name    string
		replies []string
		failure channelDetectionVisionFailure
	}{
		{"limit", []string{limited, limited, limited}, "token_limit"},
		{"verdict", []string{invalid, invalid, invalid}, "invalid_verdict"},
		{"recovery", []string{limited, invalid, valid}, ""},
		{"blocked", []string{`{"promptFeedback":{"blockReason":"SAFETY"}}`}, "invalid_response"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx := t.Context()
				s := newDetectionFixture(t)
				s.cfg.Groups = s.cfg.Groups[:1]
				s.cfg.VisionReviewer = &ChannelDetectionVisionConfig{BaseURL: "https://8.8.8.8", Protocol: detectionVisionGemini, Model: "gemini-helium"}
				s.cfg.VisionAPIKey = "test-only-key"
				var generations, calls, acquired, released int
				s.vision = channelDetectionVisionReviewer{
					accounts: detectionTestVisionAccounts{}, encryptor: detectionTestVisionEncryptor{},
					customBudget: detectionTestVisionBudget(func(context.Context) (func(), error) {
						acquired++
						return func() { released++ }, nil
					}),
					upstream: detectionRoundTripFunc(func(*http.Request) (*http.Response, error) {
						calls++
						if calls > len(tc.replies) {
							return nil, errDetectionVisionRequest
						}
						return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(tc.replies[calls-1]))}, nil
					}),
				}
				require.NoError(t, s.Save(ctx, s.cfg))
				s.tickAndWait(ctx, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					generations++
					writeDetectionSVG(t, w)
				}))
				require.Equal(t, 1, generations)
				require.Equal(t, len(tc.replies), calls)
				require.Equal(t, calls, acquired)
				require.Equal(t, calls, released)
				admin, err := s.AdminGroups(ctx)
				require.NoError(t, err)
				require.Equal(t, tc.failure, admin[0].VisionFailure)
				public, err := s.PublicGroups(ctx)
				require.NoError(t, err)
				if tc.failure == "" {
					require.Equal(t, detectionReviewComplete, public[0].LatestReview.Status)
				} else {
					require.Equal(t, detectionReviewFailed, public[0].LatestReview.Status)
					require.Empty(t, public[0].LatestReview.Final)
				}
				body, err := json.Marshal(public)
				require.NoError(t, err)
				for _, private := range []string{"vision_failure", "token_limit", "invalid_verdict", "private-answer"} {
					require.NotContains(t, string(body), private)
				}
			})
		})
	}
}

func TestChannelDetectionVisionRetryLimit(t *testing.T) {
	for _, reason := range []channelDetectionVisionFailure{detectionVisionTransient, detectionVisionTimeout} {
		item := &ChannelDetectionSample{Review: &ChannelDetectionReview{}, VisionJob: &detectionVisionJob{}}
		for n := 1; n <= 3; n++ {
			item.VisionJob.Attempts = n
			item.Review.Status = detectionReviewReviewing
			before := time.Now()
			item.finishReview(detectionReviewResult{}, reason)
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
		item.finishReview(detectionReviewResult{}, reason)
		require.Nil(t, item.VisionJob)
		require.Equal(t, reason, item.VisionFailure)
	}
}

func TestChannelDetectionVisionTransport(t *testing.T) {
	_, target, err := detectionVisionEndpoint(nil, ChannelDetectionVisionConfig{BaseURL: "https://8.8.8.8", Model: "vision"})
	require.NoError(t, err)
	require.Equal(t, 4, target.concurrency)
	networkErrors := []error{io.ErrUnexpectedEOF, io.EOF, syscall.ECONNRESET, syscall.EPIPE, context.DeadlineExceeded}
	if runtime.GOOS == "windows" {
		networkErrors = append(networkErrors, syscall.Errno(10054))
	}
	for _, networkErr := range networkErrors {
		reviewer := channelDetectionVisionReviewer{upstream: detectionRoundTripFunc(func(*http.Request) (*http.Response, error) {
			return nil, &url.Error{Op: "Post", Err: networkErr}
		})}
		_, err := reviewer.requestText(t.Context(), target, []byte{1}, "prompt")
		require.ErrorIs(t, err, errDetectionVisionTransient)
	}
	reviewer := channelDetectionVisionReviewer{upstream: detectionRoundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusUnauthorized, Body: http.NoBody}, nil
	})}
	_, err = reviewer.requestText(t.Context(), target, []byte{1}, "prompt")
	require.ErrorIs(t, err, errDetectionVisionRequest)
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
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"choices":[{"finish_reason":"stop","message":{"content":"coherent,long,tail,pair,joined,pedal,seen,mounted,both,grip"}}]}`))}, nil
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
