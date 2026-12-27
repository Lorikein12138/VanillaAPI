package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// The existing durable media worker owns the charge, including synchronous
// Ark audio. It must see an intact private copy before initiating settlement.
// The polling worker never reissues POST, even after a process restart.
func (r *audioTaskRepository) WorkbenchReceipt(ctx context.Context, t *service.AudioTask) (service.WorkbenchMediaState, error) {
	var state service.WorkbenchMediaState
	var authorized float64
	err := r.db.QueryRowContext(ctx, `SELECT CASE
    WHEN j.billing_status='settled' THEN 'settled'
    WHEN j.deleted_at IS NOT NULL OR j.expires_at<=NOW() OR j.billing_status='not_charged' THEN 'discard'
    WHEN j.status='processing' AND j.lease_id IS NULL AND EXISTS (
      SELECT 1 FROM workbench_assets a WHERE a.staged AND a.job_id=j.id AND a.user_id=j.user_id AND a.expires_at>NOW()
    ) THEN 'ready' ELSE 'waiting' END,j.reservation_cost
   FROM workbench_jobs j WHERE j.id=$1 AND j.user_id=$2 AND j.group_id=$3 AND j.api_key_id=$4
     AND j.protocol IN ('ark_audio','ark_video','compatible_video','grok_video') AND j.dispatch_at IS NOT NULL`,
		t.Snapshot.WorkbenchJobID, t.UserID, t.GroupID, t.APIKeyID).Scan(&state, &authorized)
	if errors.Is(err, sql.ErrNoRows) {
		return service.WorkbenchMediaDiscard, nil
	}
	if err == nil && state == service.WorkbenchMediaReady && t.ExceedsWorkbenchVideoLimit(authorized) {
		// Only a still-unpaid, staged job can be rejected. A concurrent
		// settlement must never lose its receipt or its retained outputs.
		var rejected bool
		err = r.db.QueryRowContext(ctx, `WITH denied AS (
		  UPDATE workbench_jobs SET status='failed',billing_status='not_charged',
		    error_code='WORKBENCH_QUOTE_CHANGED',updated_at=NOW(),upstream_id=''
		  WHERE id=$1 AND user_id=$2 AND api_key_id=$3 AND group_id=$4
		    AND billing_status IN ('pending','unknown') AND status='processing' AND lease_id IS NULL
		    AND deleted_at IS NULL RETURNING id
		), discarded AS (
		  DELETE FROM workbench_assets a USING denied d WHERE a.job_id=d.id AND a.staged
		) SELECT EXISTS(SELECT 1 FROM denied)`, t.Snapshot.WorkbenchJobID, t.UserID, t.APIKeyID, t.GroupID).Scan(&rejected)
		if err != nil {
			return "", err
		}
		if !rejected {
			return "", service.ErrUsageBillingRequestConflict
		}
		return service.WorkbenchMediaDiscard, nil
	}
	return state, err
}

func stageWorkbenchMedia(ctx context.Context, tx *sql.Tx, e *service.WorkbenchExecution, files []service.WorkbenchFile) error {
	var paid bool
	err := tx.QueryRowContext(ctx, `SELECT billing_status='settled' FROM workbench_jobs
  WHERE id=$1 AND user_id=$2 AND api_key_id=$3 AND group_id=$4 AND lease_id=$5
    AND status IN ('running','processing') AND dispatch_at IS NOT NULL AND billing_status<>'not_charged'
    AND deleted_at IS NULL AND expires_at>NOW() FOR UPDATE`, e.ID, e.UserID, e.APIKeyID, e.GroupID, e.LeaseID).Scan(&paid)
	if err != nil {
		return workbenchFound(err)
	}
	if paid {
		// A pre-upgrade job which previously paid can still recover its files.
		if err := finishWorkbenchInTx(ctx, tx, e, service.WorkbenchOutcome{Status: "succeeded", Files: files}); err != nil {
			return err
		}
		return completeWorkbenchGeneration(ctx, tx, e.UserID, e.ID)
	}
	for _, file := range files {
		if _, err := insertWorkbenchFile(ctx, tx, e.UserID, e.ID, file, true); err != nil {
			return err
		}
	}
	if err := workbenchUpdated(tx.ExecContext(ctx, `UPDATE workbench_jobs SET
    status='processing',billing_status='pending',lease_id=NULL,lease_until=NULL,
    next_poll_at=expires_at,updated_at=NOW(),error_code='',upstream_id=''
    WHERE id=$1 AND user_id=$2 AND lease_id=$3`, e.ID, e.UserID, e.LeaseID)); err != nil {
		return err
	}
	// Wake the durable task worker after the files and the job commit together.
	_, err = tx.ExecContext(ctx, `UPDATE audio_generation_tasks SET next_attempt_at=NOW()
   WHERE snapshot->>'WorkbenchJobID'=$1 AND user_id=$2 AND api_key_id=$3 AND group_id=$4
    AND state='ready' AND released_at IS NULL`, e.ID, e.UserID, e.APIKeyID, e.GroupID)
	return err
}

func publishWorkbenchMedia(ctx context.Context, tx *sql.Tx, uid int64, id string) error {
	result, err := tx.ExecContext(ctx, `UPDATE workbench_assets SET staged=false
   WHERE staged AND job_id=$1 AND user_id=$2 AND expires_at>NOW()`, id, uid)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count < 1 || count > 4 {
		return service.ErrUsageBillingRequestConflict
	}
	return workbenchUpdated(tx.ExecContext(ctx, `UPDATE workbench_jobs SET status='succeeded',updated_at=NOW()
   WHERE id=$1 AND user_id=$2 AND status='processing' AND lease_id IS NULL AND deleted_at IS NULL AND billing_status='settled'`, id, uid))
}

// Avoid indefinite balance holds when a provider never returns a retrievable
// file or the approved charge cannot be committed. Manual recovery gets a
// short window before releasing the hold. A late debit cannot win after that.
const workbenchDiscardStaging = `WITH abandoned AS (
 UPDATE workbench_jobs SET status='failed',billing_status='not_charged',upstream_id='',
   error_code=CASE WHEN status='failed' THEN error_code ELSE 'WORKBENCH_MEDIA_UNAVAILABLE' END,
   updated_at=NOW(),lease_id=NULL,lease_until=NULL
 WHERE protocol IN ('ark_audio','ark_video','compatible_video','grok_video')
  AND billing_status IN ('pending','unknown') AND (
    (status='failed' AND (upstream_id='' OR recovery_count>=3 OR updated_at<=NOW()-INTERVAL '15 minutes')) OR
    (status='unknown' AND updated_at<=NOW()-INTERVAL '15 minutes') OR
    (status='processing' AND next_poll_at=expires_at AND lease_id IS NULL AND updated_at<=NOW()-INTERVAL '15 minutes'))
 RETURNING id
) DELETE FROM workbench_assets a USING abandoned j WHERE a.job_id=j.id AND a.staged`
