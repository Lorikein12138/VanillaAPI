//go:build integration

package repository

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestWorkbenchRestoresIDFromExistingLedgerWithoutReposting(t *testing.T) {
	r, e := wbTestExecution(t)
	ctx := context.Background()
	e.Kind, e.Operation, e.Protocol = "audio", "audio", "ark_audio"
	_, err := r.Enqueue(ctx, e)
	require.NoError(t, err)
	job, err := r.Claim(ctx)
	require.NoError(t, err)
	require.NotNil(t, job)
	require.NoError(t, r.Permit(ctx, job))
	_, err = integrationDB.Exec(`UPDATE workbench_jobs SET lease_until=NOW()-interval '1 minute' WHERE id=$1`, job.ID)
	require.NoError(t, err)
	_, err = integrationDB.Exec(`INSERT INTO audio_generation_tasks(task_id,upstream_id,user_id,api_key_id,group_id,account_id,snapshot,state)
   VALUES ('seedance:va-audio:'||$1::text,'mock-upstream',$2,$3,$4,1,jsonb_build_object('WorkbenchJobID',$1::text),'pending'),
   ('seedance:va-audio:foreign-'||$1::text,'mock-upstream',$2::bigint+1,$3,$4,1,jsonb_build_object('WorkbenchJobID',$1::text),'pending')`, job.ID, job.UserID, job.APIKeyID, job.GroupID)
	require.NoError(t, err)
	require.NoError(t, r.Sweep(ctx))
	resumed, err := r.Claim(ctx)
	require.NoError(t, err)
	require.NotNil(t, resumed)
	require.Equal(t, "processing", resumed.Status)
	require.Equal(t, "va-audio:"+job.ID, resumed.UpstreamID)
	require.Error(t, r.Permit(ctx, resumed))
}

func TestWorkbenchRecoverOnlySameUsersExistingResult(t *testing.T) {
	r, e := wbTestExecution(t)
	ctx := context.Background()
	e.Kind, e.Operation, e.Protocol = "video", "video", "compatible_video"
	_, err := r.Enqueue(ctx, e)
	require.NoError(t, err)
	_, err = r.Recover(ctx, e.UserID, e.ID)
	require.Error(t, err)
	job, err := r.Claim(ctx)
	require.NoError(t, err)
	require.NotNil(t, job)
	require.NoError(t, r.Permit(ctx, job))
	require.NoError(t, r.Finish(ctx, job, service.WorkbenchOutcome{Status: "processing", UpstreamID: "task-origin", TransferRetry: true}))
	_, err = integrationDB.Exec("UPDATE workbench_jobs SET next_poll_at=NOW() WHERE id=$1", e.ID)
	require.NoError(t, err)
	job, err = r.Claim(ctx)
	require.NoError(t, err)
	require.NotNil(t, job)
	require.Equal(t, 1, job.TransferAttempts)
	require.NoError(t, r.Finish(ctx, job, service.WorkbenchOutcome{Status: "failed", ErrorCode: "WORKBENCH_MEDIA_UNAVAILABLE", UpstreamID: "task-origin"}))
	row, err := r.Job(ctx, e.UserID, e.ID)
	require.NoError(t, err)
	require.True(t, row.CanRecover)
	_, err = r.Recover(ctx, e.UserID+1, e.ID)
	require.Error(t, err)
	_, err = integrationDB.Exec("UPDATE settings SET value='false' WHERE key='creation_workbench_enabled'")
	require.NoError(t, err)
	for i := 0; i < 3; i++ {
		resumed, err := r.Recover(ctx, e.UserID, e.ID)
		require.NoError(t, err)
		require.Equal(t, e.ID, resumed.ID)
		require.Equal(t, "processing", resumed.Status)
		require.False(t, resumed.CanRecover)
		_, err = r.Recover(ctx, e.UserID, e.ID)
		require.Error(t, err)
		claimed, err := r.Claim(ctx)
		require.NoError(t, err)
		require.NotNil(t, claimed)
		require.Equal(t, "task-origin", claimed.UpstreamID)
		require.Zero(t, claimed.TransferAttempts)
		require.Error(t, r.Permit(ctx, claimed))
		require.NoError(t, r.Finish(ctx, claimed, service.WorkbenchOutcome{Status: "failed", ErrorCode: "WORKBENCH_MEDIA_UNAVAILABLE", UpstreamID: "task-origin"}))
	}
	row, err = r.Job(ctx, e.UserID, e.ID)
	require.NoError(t, err)
	require.False(t, row.CanRecover)
	_, err = r.Recover(ctx, e.UserID, e.ID)
	require.Error(t, err)
}
