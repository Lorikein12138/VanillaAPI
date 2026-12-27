//go:build integration

package repository

import (
	"context"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestWorkbenchVideoRejectsExcessBeforeSupplement(t *testing.T) {
	ctx := context.Background()
	r, e := wbTestExecution(t)
	e.Kind, e.Operation, e.Protocol = "video", "video", "compatible_video"
	_, err := r.Enqueue(ctx, e)
	require.NoError(t, err)
	j, err := r.Claim(ctx)
	require.NoError(t, err)
	require.NotNil(t, j)
	require.NoError(t, r.Permit(ctx, j))
	f := service.WorkbenchFile{WorkbenchAsset: service.WorkbenchAsset{ID: uuid.NewString(), Kind: "video", Name: "private.mp4", MIME: "video/mp4"}, Content: []byte("example")}
	require.NoError(t, r.Finish(ctx, j, service.WorkbenchOutcome{Status: "succeeded", Files: []service.WorkbenchFile{f}}))
	ledger := &audioTaskRepository{db: integrationDB}
	v := &service.VideoTaskSnapshot{Protocol: service.VideoProtocolCompatible, Observation: &service.VideoObservation{Count: 1, Resolution: "720p", DurationSeconds: 5}, Quote: service.VideoQuote{
		Input: service.VideoPricingInput{Resolution: "720p", DurationSeconds: 5, Count: 1, RateMultiplier: 1}, ReservedAmount: .5, Customer: service.VideoPriceSelection{Matched: true, Unit: service.VideoPricingUnitPerSecond, UnitPrice: .1},
	}}
	task := &service.AudioTask{State: "ready", UserID: e.UserID, GroupID: e.GroupID, APIKeyID: j.APIKeyID, Snapshot: service.AudioTaskSnapshot{WorkbenchJobID: e.ID, Video: v}}
	state, err := ledger.WorkbenchReceipt(ctx, task)
	require.NoError(t, err)
	require.Equal(t, service.WorkbenchMediaReady, state)
	v.Observation.DurationSeconds = 6
	for range 2 {
		state, err = ledger.WorkbenchReceipt(ctx, task)
		require.NoError(t, err)
		require.Equal(t, service.WorkbenchMediaDiscard, state)
	}
	failed, err := r.Job(ctx, e.UserID, e.ID)
	require.NoError(t, err)
	require.Equal(t, "failed", failed.Status)
	require.Equal(t, "not_charged", failed.BillingStatus)
	require.Nil(t, failed.ActualCost)
	require.Nil(t, failed.UsageID)
	var n int
	require.NoError(t, integrationDB.QueryRow("SELECT count(*) FROM workbench_assets WHERE job_id=$1", e.ID).Scan(&n))
	require.Zero(t, n)
}
