package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
)

// A new POST can only be sent after consuming a lease with Permit. An
// interrupted GET may be retried on another instance without creating a task.
func (r *workbenchRepository) Claim(ctx context.Context) (*service.WorkbenchExecution, error) {
	const q = `WITH candidate AS (
   SELECT id FROM workbench_jobs WHERE status IN ('queued','processing') AND next_poll_at<=NOW()
     AND deleted_at IS NULL AND expires_at>NOW() AND (lease_until IS NULL OR lease_until<NOW())
   ORDER BY next_poll_at,created_at,id LIMIT 1 FOR UPDATE SKIP LOCKED
  )
  UPDATE workbench_jobs j SET
    status=CASE WHEN j.status='queued' THEN 'running' ELSE 'processing' END,
    lease_id=$1,lease_until=NOW()+INTERVAL '12 minutes',updated_at=NOW()
  FROM candidate WHERE j.id=candidate.id RETURNING
    j.id,j.user_id,j.api_key_id,j.group_id,j.group_name,j.model,j.operation,j.kind,j.input,j.protocol,
    j.quote_id,j.status,j.upstream_id,j.poll_count,j.transfer_attempts,j.recovery_count,j.estimated_cost,j.reservation_cost,j.created_at,j.expires_at,COALESCE(j.retiring_conversation_id::text,'')`
	e := &service.WorkbenchExecution{LeaseID: uuid.NewString()}
	var raw []byte
	err := r.db.QueryRowContext(ctx, q, e.LeaseID).Scan(&e.ID, &e.UserID, &e.APIKeyID, &e.GroupID, &e.GroupName, &e.Model,
		&e.Operation, &e.Kind, &raw, &e.Protocol, &e.QuoteID, &e.Status, &e.UpstreamID, &e.PollCount, &e.TransferAttempts, &e.RecoveryCount, &e.EstimatedCost, &e.ReservationCost, &e.CreatedAt, &e.ExpiresAt, &e.RetiringConversationID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(raw, &e.Input); err != nil {
		return nil, err
	}
	return e, nil
}

func (r *workbenchRepository) Permit(ctx context.Context, e *service.WorkbenchExecution) error {
	return r.withOwner(ctx, e.UserID, func(tx *sql.Tx, balance float64) error {
		if err := workbenchAccess(ctx, tx, e.UserID, e.GroupID); err != nil {
			return err
		}
		if balance <= 0 || balance+1e-10 < e.ReservationCost {
			return service.ErrWorkbenchBalance
		}
		if e.Input.ConversationID != "" {
			var revision int64
			if err := tx.QueryRowContext(ctx, "SELECT revision FROM workbench_conversations WHERE user_id=$1 AND id=$2 AND expires_at>statement_timestamp() FOR UPDATE", e.UserID, e.Input.ConversationID).Scan(&revision); err != nil {
				return workbenchFound(err)
			}
			if revision != e.Input.ConversationRevision {
				return service.ErrWorkbenchConversationChanged
			}
		}
		if err := workbenchUpdated(tx.ExecContext(ctx, `UPDATE workbench_jobs SET dispatch_at=NOW()
    WHERE id=$1 AND user_id=$2 AND lease_id=$3 AND lease_until>NOW() AND status='running' AND dispatch_at IS NULL`,
			e.ID, e.UserID, e.LeaseID)); err != nil {
			return err
		}
		return releaseWorkbenchInputs(ctx, tx, e)
	})
}

func (r *workbenchRepository) Progress(ctx context.Context, e *service.WorkbenchExecution, chars int) error {
	return workbenchUpdated(r.db.ExecContext(ctx, `UPDATE workbench_jobs SET progress_chars=$4,updated_at=NOW()
  WHERE id=$1 AND user_id=$2 AND lease_id=$3 AND status='running' AND dispatch_at IS NOT NULL`,
		e.ID, e.UserID, e.LeaseID, chars))
}

func (r *workbenchRepository) Finish(ctx context.Context, e *service.WorkbenchExecution, out service.WorkbenchOutcome) error {
	switch out.Status {
	case "succeeded", "failed", "unknown":
		if out.Status != "failed" || out.ErrorCode != "WORKBENCH_MEDIA_UNAVAILABLE" {
			out.UpstreamID = ""
		}
	case "processing":
		if out.UpstreamID == "" || len(out.Files) != 0 || out.NoCharge {
			return service.ErrWorkbenchInvalid
		}
		if out.RetryAfter < time.Second {
			out.RetryAfter = time.Second
		}
	default:
		return service.ErrWorkbenchInvalid
	}
	if out.Status != "succeeded" && len(out.Files) > 0 {
		return service.ErrWorkbenchInvalid
	}
	var size int
	for _, f := range out.Files {
		size += len(f.Content)
		if e.Kind == "text" || f.Kind != e.Kind || size > service.WorkbenchFileLimit {
			return service.ErrWorkbenchInvalid
		}
	}
	return r.withOwner(ctx, e.UserID, func(tx *sql.Tx, _ float64) error {
		if out.Status == "succeeded" {
			if !e.HasMediaLedger() || len(out.Files) == 0 || out.NoCharge {
				return service.ErrWorkbenchInvalid
			}
			return stageWorkbenchMedia(ctx, tx, e, out.Files)
		}
		if err := finishWorkbenchInTx(ctx, tx, e, out); err != nil {
			return err
		}
		return releaseWorkbenchInputs(ctx, tx, e)
	})
}

func finishWorkbenchInTx(ctx context.Context, tx *sql.Tx, e *service.WorkbenchExecution, out service.WorkbenchOutcome) error {
	err := workbenchUpdated(tx.ExecContext(ctx, `UPDATE workbench_jobs SET
    status=$4,progress_chars=0,output_text=CASE WHEN $4='succeeded' THEN $5 ELSE '' END,error_code=$6,upstream_id=$7,lease_id=NULL,lease_until=NULL,
    next_poll_at=NOW()+$8::double precision*INTERVAL '1 second',
    poll_count=poll_count+CASE WHEN $4='processing' AND NOT $10 THEN 1 ELSE 0 END,
    transfer_attempts=transfer_attempts+CASE WHEN $10 THEN 1 ELSE 0 END,
    billing_status=CASE WHEN billing_status='settled' THEN 'settled' WHEN $9 THEN 'not_charged'
      WHEN $4='unknown' THEN 'unknown' ELSE billing_status END,updated_at=NOW()
    WHERE id=$1 AND user_id=$2 AND lease_id=$3 AND status IN ('running','processing') AND deleted_at IS NULL`,
		e.ID, e.UserID, e.LeaseID, out.Status, out.Text, out.ErrorCode, out.UpstreamID, out.RetryAfter.Seconds(), out.NoCharge, out.TransferRetry))
	if err != nil {
		return err
	}
	for _, file := range out.Files {
		if _, err := insertWorkbenchFile(ctx, tx, e.UserID, e.ID, file, false); err != nil {
			return err
		}
	}
	return nil
}

// A crashed POST with no confirmed task ID is never automatically replayed.
// Its settlement can still arrive later through the durable billing pipeline.
func (r *workbenchRepository) Sweep(ctx context.Context) error {
	for _, q := range []string{
		// The provider may have accepted a POST just before the worker lost
		// its lease. Recover the public task ID from the existing media ledger
		// only on an exact, unique ownership and protocol match.
		`WITH lost AS (
			SELECT j.id, MIN(CASE WHEN j.protocol='ark_audio' THEN substr(t.task_id,10) ELSE t.video_id END) locator
			FROM workbench_jobs j JOIN audio_generation_tasks t ON t.user_id=j.user_id AND t.api_key_id=j.api_key_id
			AND t.group_id=j.group_id AND t.snapshot->>'WorkbenchJobID'=j.id::text
			WHERE j.dispatch_at IS NOT NULL AND j.deleted_at IS NULL AND j.expires_at>NOW()
			AND j.created_at>NOW()-INTERVAL '2 hours' AND j.upstream_id='' AND j.poll_count=0 AND j.billing_status<>'not_charged'
			AND ((j.status='running' AND j.lease_until<NOW()) OR j.status='unknown')
			AND t.state<>'failed' AND (
				(j.protocol='ark_audio' AND t.video_protocol IS NULL AND t.task_id LIKE 'seedance:va-audio:%' AND t.upstream_id IS NOT NULL)
				OR (t.video_id IS NOT NULL AND t.video_protocol=CASE j.protocol WHEN 'compatible_video' THEN 'video_generations'
				    WHEN 'ark_video' THEN 'seedance' WHEN 'grok_video' THEN 'grok' END))
			GROUP BY j.id HAVING COUNT(*)=1
		)
		UPDATE workbench_jobs j SET lease_id=NULL,lease_until=NULL,status='processing',updated_at=NOW(),next_poll_at=NOW(),
		  poll_count=1,upstream_id=lost.locator,error_code='',billing_status=CASE WHEN billing_status='settled' THEN 'settled' ELSE 'pending' END
		FROM lost WHERE j.id=lost.id AND ((j.status='running' AND j.lease_until<NOW()) OR j.status='unknown')
		  AND j.deleted_at IS NULL AND j.poll_count=0 AND j.upstream_id=''`,
		`UPDATE workbench_jobs SET lease_id=NULL,lease_until=NULL,updated_at=NOW(),
   progress_chars=0,status=CASE WHEN dispatch_at IS NULL THEN 'queued' ELSE 'unknown' END,
   billing_status=CASE WHEN billing_status='pending' AND dispatch_at IS NOT NULL THEN 'unknown' ELSE billing_status END,
   error_code=CASE WHEN dispatch_at IS NULL THEN '' ELSE 'WORKBENCH_OUTCOME_UNKNOWN' END
   WHERE status='running' AND lease_until<NOW()`,
		workbenchDiscardStaging,
		`UPDATE workbench_jobs SET billing_status='unknown' WHERE billing_status='pending'
    AND status IN ('succeeded','failed') AND updated_at<NOW()-INTERVAL '1 hour'`,
		`DELETE FROM workbench_assets WHERE id IN (SELECT id FROM workbench_assets WHERE expires_at<=NOW() ORDER BY expires_at LIMIT 100)`,
		`DELETE FROM workbench_drafts WHERE updated_at<=NOW()-INTERVAL '30 days'`,
		workbenchExpireJobs,
		workbenchExpireConversations,
		`DELETE FROM workbench_job_inputs i USING workbench_jobs j
  WHERE j.id=i.job_id AND (j.deleted_at IS NOT NULL OR j.expires_at<=NOW() OR j.dispatch_at IS NOT NULL OR j.status NOT IN ('queued','running'))`,
	} {
		if _, err := r.db.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return nil
}
