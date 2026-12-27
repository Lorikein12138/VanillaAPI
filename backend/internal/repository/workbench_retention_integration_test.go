//go:build integration

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// Exercise the real balance + usage transaction. Count completed generations
// across all media, including favorites, not files or request attempts.
func TestWorkbenchRotationKeepsLastTenCompletedAndSevenDays(t *testing.T) {
	ctx := context.Background()
	r, e := wbTestExecution(t)
	account := mustCreateAccount(t, integrationEntClient, &service.Account{Name: uuid.NewString(), Platform: service.PlatformOpenAI})
	billing := NewUsageBillingRepository(integrationEntClient, integrationDB)
	upload := service.WorkbenchFile{WorkbenchAsset: service.WorkbenchAsset{ID: uuid.NewString(), Kind: "image", Name: "source.png", MIME: "image/png"}, Content: []byte("uploaded by user")}
	_, err := r.SaveAsset(ctx, e.UserID, upload)
	require.NoError(t, err)
	var ids, firstFiles []string
	var followup string
	for i := 0; i < 12; i++ {
		e.ID, e.IdempotencyKey = uuid.NewString(), uuid.NewString()
		e.Kind, e.Operation, e.Protocol = "image", "image", "images"
		out := service.WorkbenchOutcome{Status: "succeeded"}
		files := 1
		if i == 0 || i == 10 {
			files = 2
		}
		for n := 0; n < files; n++ {
			file := upload
			file.ID = uuid.NewString()
			if i == 0 {
				firstFiles = append(firstFiles, file.ID)
			}
			out.Files = append(out.Files, file)
		}
		_, err = r.Enqueue(ctx, e)
		require.NoError(t, err)
		job, err := r.Claim(ctx)
		require.NoError(t, err)
		require.NotNil(t, job)
		require.NoError(t, r.Permit(ctx, job))
		if i == 7 {
			require.NoError(t, r.Finish(ctx, job, service.WorkbenchOutcome{Status: "failed", NoCharge: true, ErrorCode: "WORKBENCH_NO_OUTPUT"}))
			continue
		}
		if i == 11 {
			edit := e
			followup = uuid.NewString()
			edit.ID, edit.IdempotencyKey, edit.Kind, edit.Operation, edit.Protocol = followup, uuid.NewString(), "image", "edit", "images"
			edit.Input.Assets = []service.WorkbenchReference{{ID: firstFiles[0], Role: "reference_image"}}
			_, err = r.Enqueue(ctx, edit)
			require.NoError(t, err)
		}
		ids = append(ids, e.ID)
		cmd := &service.UsageBillingCommand{AccountID: account.ID, UserID: e.UserID, APIKeyID: job.APIKeyID, RequestID: uuid.NewString(), WorkbenchJobID: e.ID, BalanceCost: .1, BillingType: service.BillingTypeBalance,
			WorkbenchUsage: &service.UsageLog{Model: e.Model, GroupID: &e.GroupID, RateMultiplier: 1}, WorkbenchDelivery: &service.WorkbenchDelivery{LeaseID: job.LeaseID, Outcome: out}}
		_, err = billing.Apply(ctx, cmd)
		require.NoError(t, err)
		result, err := r.Job(ctx, e.UserID, e.ID)
		require.NoError(t, err)
		require.WithinDuration(t, time.Now().Add(7*24*time.Hour), result.ExpiresAt, 5*time.Second)
		for _, a := range result.Assets {
			require.Equal(t, result.ExpiresAt.Unix(), a.ExpiresAt.Unix())
		}
		if i == 0 {
			_, err = r.Favorite(ctx, e.UserID, e.ID, true)
			require.NoError(t, err)
		}
		if i == 10 {
			_, err = r.Job(ctx, e.UserID, ids[0])
			require.NoError(t, err, "a failed job or multiple files may not evict another generation")
		}
	}
	_, err = r.Job(ctx, e.UserID, ids[0])
	require.ErrorIs(t, err, service.ErrWorkbenchMissing)
	for _, id := range firstFiles {
		_, err = r.File(ctx, e.UserID, id)
		require.ErrorIs(t, err, service.ErrWorkbenchMissing)
	}
	edit, err := r.Claim(ctx)
	require.NoError(t, err)
	require.NotNil(t, edit)
	require.Equal(t, followup, edit.ID)
	private, err := r.InputFile(ctx, edit, firstFiles[0])
	require.NoError(t, err)
	require.Equal(t, upload.Content, private.Content)
	_, err = r.InputFile(ctx, edit, firstFiles[1])
	require.ErrorIs(t, err, service.ErrWorkbenchMissing)
	imposter := *edit
	imposter.UserID++
	_, err = r.InputFile(ctx, &imposter, firstFiles[0])
	require.ErrorIs(t, err, service.ErrWorkbenchMissing)
	imposter = *edit
	imposter.LeaseID = uuid.NewString()
	_, err = r.InputFile(ctx, &imposter, firstFiles[0])
	require.ErrorIs(t, err, service.ErrWorkbenchMissing)
	require.NoError(t, r.Permit(ctx, edit))
	var pinned int
	require.NoError(t, integrationDB.QueryRow("SELECT count(*) FROM workbench_job_inputs WHERE job_id=$1", edit.ID).Scan(&pinned))
	require.Zero(t, pinned)
	require.NoError(t, r.Finish(ctx, edit, service.WorkbenchOutcome{Status: "failed", NoCharge: true}))
	_, err = r.File(ctx, e.UserID, upload.ID)
	require.NoError(t, err)
	var amount float64
	var count int
	require.NoError(t, integrationDB.QueryRow(`SELECT SUM(actual_cost),COUNT(*) FROM usage_logs WHERE user_id=$1`, e.UserID).Scan(&amount, &count))
	require.Equal(t, 11, count)
	require.InDelta(t, 1.1, amount, 1e-9)
	require.NoError(t, integrationDB.QueryRow(`SELECT COUNT(*) FROM workbench_assets WHERE job_id=$1`, ids[0]).Scan(&count))
	require.Zero(t, count)
	s, err := r.Storage(ctx, e.UserID)
	require.NoError(t, err)
	require.Equal(t, 7, s.RetentionDays)
	require.Equal(t, 10, s.MaxGenerations)
	require.Equal(t, 30, s.UploadRetentionDays)
	require.ElementsMatch(t, ids[1:], s.RetainedGenerationIDs)
	rows, _, err := r.Jobs(ctx, e.UserID, service.WorkbenchFilter{Page: 1, PageSize: 40})
	require.NoError(t, err)
	successes := 0
	for _, j := range rows {
		if j.Status == "succeeded" {
			successes++
		}
	}
	require.Equal(t, 10, successes)
	// Force two media jobs to expire, including an inconsistent old asset TTL.
	_, err = integrationDB.Exec(`UPDATE workbench_jobs SET expires_at=NOW()-INTERVAL '1 minute' WHERE id IN ($1,$2)`, ids[1], ids[9])
	require.NoError(t, err)
	require.NoError(t, r.Sweep(ctx))
	for _, id := range []string{ids[0], ids[1], ids[9]} {
		require.NoError(t, integrationDB.QueryRow(`SELECT COUNT(*) FROM workbench_jobs j WHERE j.id=$1 AND j.deleted_at IS NOT NULL AND j.output_text='' AND j.input='{}' AND j.quote_id='' AND j.billing_request_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM workbench_assets a WHERE a.job_id=j.id)`, id).Scan(&count))
		require.Equal(t, 1, count)
	}
}
