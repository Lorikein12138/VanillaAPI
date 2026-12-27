//go:build integration

package repository

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestWorkbenchSyncReceiptAndDeliveryAtomic(t *testing.T) {
	ctx := context.Background()
	r, e := wbTestExecution(t)
	_, err := r.Enqueue(ctx, e)
	require.NoError(t, err)
	job, err := r.Claim(ctx)
	require.NoError(t, err)
	require.NotNil(t, job)
	require.NoError(t, r.Permit(ctx, job))
	require.NoError(t, r.Progress(ctx, job, 7))
	// Even a legacy partial row must not expose a payment-free result.
	_, err = integrationDB.Exec("UPDATE workbench_jobs SET output_text='pending result' WHERE id=$1", job.ID)
	require.NoError(t, err)
	peek, err := r.Job(ctx, e.UserID, e.ID)
	require.NoError(t, err)
	require.Empty(t, peek.Text)
	require.Equal(t, 7, peek.ProgressChars)
	account := mustCreateAccount(t, integrationEntClient, &service.Account{Name: uuid.NewString(), Platform: service.PlatformOpenAI})
	billing := NewUsageBillingRepository(integrationEntClient, integrationDB)
	delivery := &service.WorkbenchDelivery{LeaseID: job.LeaseID, Outcome: service.WorkbenchOutcome{Status: "succeeded", Text: "one result"}}
	apply := func(cost float64) error {
		cmd := &service.UsageBillingCommand{AccountID: account.ID, UserID: e.UserID, APIKeyID: job.APIKeyID, RequestID: "wb-" + e.ID, WorkbenchJobID: e.ID, BalanceCost: cost, BillingType: service.BillingTypeBalance,
			WorkbenchUsage: &service.UsageLog{Model: e.Model, GroupID: &e.GroupID, RateMultiplier: 1}, WorkbenchDelivery: delivery}
		_, err := billing.Apply(ctx, cmd)
		return err
	}
	require.Error(t, apply(0.51), "confirmed ceiling is binding")
	require.Error(t, apply(0), "a missing price must not turn into free output")
	delivery.LeaseID = uuid.NewString()
	require.Error(t, apply(0.32), "an expired claim cannot settle")
	row, err := r.Job(ctx, e.UserID, e.ID)
	require.NoError(t, err)
	require.Nil(t, row.UsageID)
	require.Nil(t, row.ActualCost)
	require.Empty(t, row.Text)
	delivery.LeaseID = job.LeaseID
	require.NoError(t, apply(0.32))
	require.NoError(t, apply(0.32))
	row, err = r.Job(ctx, e.UserID, e.ID)
	require.NoError(t, err)
	require.NotNil(t, row.UsageID)
	require.Equal(t, "succeeded", row.Status)
	require.Equal(t, "one result", row.Text)
	require.Equal(t, "settled", row.BillingStatus)
	var balance float64
	require.NoError(t, integrationDB.QueryRow("SELECT balance FROM users WHERE id=$1", e.UserID).Scan(&balance))
	require.InDelta(t, 9.68, balance, 1e-9)
}
