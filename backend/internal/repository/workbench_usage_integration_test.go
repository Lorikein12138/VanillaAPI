//go:build integration

package repository

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestWorkbenchUsageMatchesSettledJobNotKeyName(t *testing.T) {
	r, e := wbTestExecution(t)
	ctx := context.Background()
	_, err := r.Enqueue(ctx, e)
	require.NoError(t, err)
	claim, err := r.Claim(ctx)
	require.NoError(t, err)
	require.NotNil(t, claim)
	require.NoError(t, r.Permit(ctx, claim))
	account := mustCreateAccount(t, integrationEntClient, &service.Account{Name: uuid.NewString(), Platform: service.PlatformOpenAI})
	key := mustCreateApiKey(t, integrationEntClient, &service.APIKey{UserID: e.UserID, Name: service.WorkbenchKeyName, GroupID: &e.GroupID})
	cmd := &service.UsageBillingCommand{UserID: e.UserID, APIKeyID: claim.APIKeyID, RequestID: uuid.NewString(), BalanceCost: .27, WorkbenchJobID: e.ID, BillingType: service.BillingTypeBalance, AccountID: account.ID}
	cmd.WorkbenchUsage = &service.UsageLog{Model: "public", GroupID: &e.GroupID, RateMultiplier: 1}
	cmd.WorkbenchDelivery = &service.WorkbenchDelivery{LeaseID: claim.LeaseID, Outcome: service.WorkbenchOutcome{Status: "succeeded", Text: "hello"}}
	billing := NewUsageBillingRepository(integrationEntClient, integrationDB)
	results, err := billing.(service.UsageBillingBatchRepository).ApplyBatch(ctx, []*service.UsageBillingCommand{cmd})
	require.NoError(t, err)
	require.True(t, results[0].Result.Applied)
	for _, id := range []int64{key.ID} {
		_, err = integrationDB.Exec(`INSERT INTO usage_logs(user_id,api_key_id,account_id,request_id,model,actual_cost) VALUES($1,$2,$3,$4,'public',0.27)`, e.UserID, id, account.ID, cmd.RequestID)
		require.NoError(t, err)
	}

	job, err := r.Job(ctx, e.UserID, e.ID)
	require.NoError(t, err)
	require.NotNil(t, job.UsageID)
	require.NoError(t, r.DeleteConversation(ctx, e.UserID, job.ConversationID))
	logs := NewUsageLogRepository(integrationEntClient, integrationDB)
	filter := UsageLogFilters{UserID: e.UserID, Source: "workbench", WorkbenchJobID: e.ID}
	params := pagination.PaginationParams{Page: 1, PageSize: 10}
	rows, total, err := logs.ListWithFilters(ctx, params, filter)
	require.NoError(t, err)
	require.EqualValues(t, 1, total.Total)
	require.Len(t, rows, 1)
	require.Equal(t, *job.UsageID, rows[0].ID)
	require.Equal(t, e.ID, rows[0].WorkbenchJobID)
	require.NotNil(t, rows[0].APIKey)
	require.Equal(t, service.WorkbenchKeyName, rows[0].APIKey.Name)
	require.Empty(t, rows[0].APIKey.Key)
	stats, err := logs.GetStatsWithFilters(ctx, filter)
	require.NoError(t, err)
	require.EqualValues(t, 1, stats.TotalRequests)
	require.InDelta(t, .27, stats.TotalActualCost, 1e-9)
	filter.WorkbenchJobID = uuid.NewString()
	rows, _, err = logs.ListWithFilters(ctx, params, filter)
	require.NoError(t, err)
	require.Empty(t, rows)
	filter.WorkbenchJobID = ""
	filter.Source = ""
	rows, _, err = logs.ListWithFilters(ctx, params, filter)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	for _, row := range rows {
		if row.APIKeyID == key.ID {
			require.Empty(t, row.WorkbenchJobID)
		}
	}
}
