package handler

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/upstreamrefusal"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestUpstreamRefusalDoesNotCommitHTTPHeadersWhileWaitingForUserSlot(t *testing.T) {
	for _, test := range []struct {
		name        string
		mode        string
		waitAccount bool
		wantStatus  int
	}{
		{"enforced user cooldown", upstreamrefusal.ModeEnforce, false, http.StatusForbidden},
		{"disabled policy", upstreamrefusal.ModeOff, false, http.StatusOK},
		{"post-selection account wait", upstreamrefusal.ModeEnforce, true, http.StatusOK},
	} {
		t.Run(test.name, func(t *testing.T) {
			redisServer := miniredis.RunT(t)
			redisClient := redis.NewClient(&redis.Options{Addr: redisServer.Addr()})
			t.Cleanup(func() { require.NoError(t, redisClient.Close()) })
			rules := upstreamrefusal.NewService(redisClient)
			t.Cleanup(func() { require.NoError(t, rules.Close()) })
			config := upstreamrefusal.DefaultConfig()
			config.Mode = test.mode
			_, err := rules.SaveConfig(context.Background(), config)
			require.NoError(t, err)
			const user, account, group int64 = 9, 8, 7
			sent := httptest.NewRequest(http.MethodPost, "https://upstream.test/v1/messages", nil)
			if test.wantStatus == http.StatusForbidden {
				rules.Observe(context.Background(), &http.Response{StatusCode: 200}, sent, user, account, group).
					JSON([]byte(`{"stop_reason":"refusal","stop_details":{"type":"refusal"}}`))
			}
			cache := &helperConcurrencyCacheStub{userSeq: []bool{false, true}, accountSeq: []bool{false, true}, waitAllowed: true}
			helper := NewConcurrencyHelper(service.NewConcurrencyService(cache), SSEPingFormatClaude, 5*time.Millisecond)
			router := gin.New()
			gateway := &GatewayHandler{}
			router.POST("/v1/messages", func(c *gin.Context) {
				ctx := upstreamrefusal.WithService(c.Request.Context(), rules)
				c.Request = c.Request.WithContext(ctx)
				started := false
				release, err := helper.AcquireUserSlotWithWait(c, user, 1, true, &started)
				if err != nil {
					c.Status(http.StatusInternalServerError)
					return
				}
				defer release()
				candidates := rules.Candidates(ctx, user, group)
				if candidates.Skip(account, group) {
					limited := refusalSelectionError(c, candidates.Failure())
					gateway.handleStreamingAwareError(c, http.StatusForbidden, "permission_error", limited.Error(), started)
					return
				}
				if test.waitAccount {
					releaseAccount, acquireErr := helper.AcquireAccountSlotWithWait(c, account, 1, true, &started)
					if acquireErr != nil {
						c.Status(http.StatusInternalServerError)
						return
					}
					defer releaseAccount()
				}
				_, _ = fmt.Fprint(c.Writer, "data: [DONE]\n\n")
			})
			server := httptest.NewServer(router)
			t.Cleanup(server.Close)
			client := server.Client()
			client.Timeout = 5 * time.Second
			resp, err := client.Post(server.URL+"/v1/messages", "application/json", nil)
			require.NoError(t, err)
			defer func() { _ = resp.Body.Close() }()
			body, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			require.Equal(t, test.wantStatus, resp.StatusCode)
			if test.wantStatus == http.StatusForbidden {
				require.Equal(t, "300", resp.Header.Get("Retry-After"))
				require.NotContains(t, string(body), string(SSEPingFormatClaude))
				require.Contains(t, string(body), "permission_error")
			} else {
				require.Contains(t, string(body), string(SSEPingFormatClaude))
				require.Contains(t, string(body), "data: [DONE]")
			}
		})
	}
}

func TestConcurrencyWaitPingInterval(t *testing.T) {
	for _, slotType := range []string{"user", "account"} {
		for _, format := range []SSEPingFormat{SSEPingFormatClaude, SSEPingFormatComment} {
			for _, interval := range []time.Duration{0, time.Millisecond} {
				t.Run(slotType+"/"+string(format)+"/"+interval.String(), func(t *testing.T) {
					cache := &helperConcurrencyCacheStub{}
					helper := NewConcurrencyHelper(service.NewConcurrencyService(cache), format, interval)
					require.Equal(t, interval, helper.pingInterval)
					recorder := httptest.NewRecorder()
					c, _ := gin.CreateTestContext(recorder)
					c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
					started := false
					_, err := helper.waitForSlotWithPingTimeout(c, slotType, 1, 1, 150*time.Millisecond, true, &started, false)
					var concurrencyErr *ConcurrencyError
					require.ErrorAs(t, err, &concurrencyErr)
					require.True(t, concurrencyErr.IsTimeout)
					if interval == 0 {
						require.False(t, started)
						require.False(t, c.Writer.Written())
						require.False(t, recorder.Flushed)
						require.Empty(t, recorder.Body.String())
						require.Empty(t, recorder.Header().Get("Content-Type"))
						c.JSON(http.StatusTooManyRequests, gin.H{"error": "busy"})
						require.Equal(t, http.StatusTooManyRequests, recorder.Code)
					} else {
						require.True(t, started)
						require.True(t, recorder.Flushed)
						require.Contains(t, recorder.Body.String(), string(format))
					}
				})
			}
		}
	}
}

func TestConcurrencyWaitWithoutPingAcquiresSlot(t *testing.T) {
	for _, slotType := range []string{"user", "account"} {
		t.Run(slotType, func(t *testing.T) {
			cache := &helperConcurrencyCacheStub{userSeq: []bool{true}, accountSeq: []bool{true}}
			helper := NewConcurrencyHelper(service.NewConcurrencyService(cache), SSEPingFormatClaude, 0)
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
			started := false
			release, err := helper.waitForSlotWithPingTimeout(c, slotType, 1, 1, time.Second, true, &started, false)
			require.NoError(t, err)
			require.NotNil(t, release)
			release()
			require.False(t, started)
			require.False(t, c.Writer.Written())
			require.Empty(t, recorder.Body.String())
		})
	}
}
