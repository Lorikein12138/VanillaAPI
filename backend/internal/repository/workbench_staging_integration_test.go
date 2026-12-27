//go:build integration

package repository

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestWorkbenchMediaOnlyDeliveredInSettlement(t *testing.T) {
	ctx := context.Background()
	r, e := wbTestExecution(t)
	e.Kind, e.Operation, e.Protocol = "video", "video", "ark_video"
	_, err := r.Enqueue(ctx, e)
	require.NoError(t, err)
	j, err := r.Claim(ctx)
	require.NoError(t, err)
	require.NotNil(t, j)
	require.NoError(t, r.Permit(ctx, j))
	account := mustCreateAccount(t, integrationEntClient, &service.Account{Name: uuid.NewString(), Platform: service.PlatformOpenAI})
	billing := NewUsageBillingRepository(integrationEntClient, integrationDB)
	apply := func(cost float64) error {
		_, err := billing.Apply(ctx, &service.UsageBillingCommand{AccountID: account.ID, UserID: e.UserID, APIKeyID: j.APIKeyID, RequestID: "wb-" + e.ID, WorkbenchJobID: e.ID, BalanceCost: cost, BillingType: service.BillingTypeBalance, WorkbenchUsage: &service.UsageLog{Model: e.Model, GroupID: &e.GroupID, RateMultiplier: 1}})
		return err
	}
	require.Error(t, apply(.3), "observing an upstream success alone cannot charge the user")
	f := service.WorkbenchFile{WorkbenchAsset: service.WorkbenchAsset{ID: uuid.NewString(), Kind: "video", Name: "output.mp4", MIME: "video/mp4"}, Content: []byte("saved result")}
	require.NoError(t, r.Finish(ctx, j, service.WorkbenchOutcome{Status: "succeeded", Files: []service.WorkbenchFile{f}}))
	require.Error(t, apply(.6))
	pending, err := r.Job(ctx, e.UserID, e.ID)
	require.NoError(t, err)
	require.Equal(t, "processing", pending.Status)
	require.Empty(t, pending.Assets)
	require.Nil(t, pending.UsageID)
	require.Nil(t, pending.ActualCost)
	_, err = r.File(ctx, e.UserID, f.ID)
	require.Error(t, err)
	_, total, err := r.Assets(ctx, e.UserID, service.WorkbenchFilter{})
	require.NoError(t, err)
	require.Zero(t, total)
	require.Error(t, r.CheckAssets(ctx, e.UserID, []service.WorkbenchReference{{ID: f.ID, Role: "reference_video"}}))
	require.Error(t, r.DeleteAsset(ctx, e.UserID, f.ID))
	again, err := r.Claim(ctx)
	require.NoError(t, err)
	require.Nil(t, again)
	require.NoError(t, apply(.3))
	require.NoError(t, apply(.3))
	got, err := r.Job(ctx, e.UserID, e.ID)
	require.NoError(t, err)
	require.Equal(t, "settled", got.BillingStatus)
	require.Equal(t, "succeeded", got.Status)
	require.NotNil(t, got.UsageID)
	require.Len(t, got.Assets, 1)
	saved, err := r.File(ctx, e.UserID, f.ID)
	require.NoError(t, err)
	require.Equal(t, f.Content, saved.Content)
	var balance float64
	require.NoError(t, integrationDB.QueryRow("SELECT balance FROM users WHERE id=$1", e.UserID).Scan(&balance))
	require.InDelta(t, 9.7, balance, 1e-9)
}
