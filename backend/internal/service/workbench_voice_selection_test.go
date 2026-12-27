//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestWorkbenchVoiceSelectionFiltersBeforeRetryBudget(t *testing.T) {
	resetOpenAIAdvancedSchedulerSettingCacheForTest()
	ctx := context.WithValue(context.Background(), workbenchPrincipalKey{}, &APIKey{WorkbenchJobID: "voice", workbenchVoiceModel: "alias"})
	gid := int64(41)
	accounts := make([]Account, 5)
	for i := range accounts {
		a := wbAccount(PlatformGrok)
		a.Concurrency = 1
		a.Priority = i + 1
		a.ID = int64(i + 1)
		if i == 4 {
			a.Credentials["model_mapping"] = map[string]any{"alias": "tts"}
		}
		accounts[i] = a
	}
	svc := &OpenAIGatewayService{accountRepo: schedulerTestOpenAIAccountRepo{accounts: accounts}, cache: &schedulerTestGatewayCache{}, cfg: &config.Config{}, concurrencyService: NewConcurrencyService(schedulerTestConcurrencyCache{})}
	req := OpenAIAccountScheduleRequest{RequestedModel: "alias", RequiredCapability: OpenAIEndpointCapabilityChatCompletions}
	scheduler := &defaultOpenAIAccountScheduler{service: svc}
	for i := range accounts {
		eligible, reason := scheduler.isAccountRequestCompatibleReason(ctx, &accounts[i], req)
		require.Equal(t, i == 4, eligible, reason)
		eligible, _ = scheduler.isAccountRequestCompatibleReason(context.Background(), &accounts[i], req)
		require.True(t, eligible, "ordinary API alias not affected")
	}
	selection, _, err := svc.SelectAccountWithSchedulerForCapability(ctx, &gid, "", "", "alias", nil, OpenAIUpstreamTransportAny, OpenAIEndpointCapabilityChatCompletions, false, false, false, PlatformGrok)
	require.NoError(t, err)
	require.NotNil(t, selection)
	if selection.ReleaseFunc != nil {
		defer selection.ReleaseFunc()
	}
	require.Equal(t, int64(5), selection.Account.ID)
}
