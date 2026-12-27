package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
)

// Only an already dispatched task whose result could not be downloaded can
// be resumed. Every attempt is a read against the original task identity.
const workbenchRecoverable = `(j.status='failed' AND j.upstream_id<>'' AND j.error_code='WORKBENCH_MEDIA_UNAVAILABLE'
  AND j.billing_status<>'not_charged' AND (j.billing_status='settled' OR j.updated_at>NOW()-INTERVAL '15 minutes')
  AND j.recovery_count<3 AND j.created_at>NOW()-INTERVAL '24 hours' AND j.dispatch_at IS NOT NULL
  AND j.protocol IN ('compatible_video','ark_audio','ark_video','grok_video'))`

// In-flight continuations contain only this request, never a copy of the
// old conversation. Their status must remain pollable across the old deadline.
const workbenchExpiry = `CASE WHEN j.conversation_turn IS NOT NULL THEN wc.expires_at
 WHEN j.status IN ('queued','running','processing') THEN j.expires_at
 WHEN j.conversation_id IS NOT NULL THEN LEAST(wc.expires_at,j.expires_at) ELSE j.expires_at END`
const workbenchJobColumns = `j.id,COALESCE(j.conversation_id::text,''),COALESCE(j.conversation_turn,0),j.kind,j.group_id,j.group_name,j.model,j.operation,j.input,j.status,
 CASE WHEN j.status='succeeded' AND j.billing_status='settled' THEN j.output_text ELSE '' END,
 CASE WHEN j.status='running' THEN j.progress_chars ELSE 0 END,` + workbenchRecoverable + `,
 CASE WHEN j.conversation_turn IS NOT NULL THEN wc.favorite ELSE j.favorite END,
 j.estimated_cost,j.actual_cost,j.billing_status,j.error_code,j.created_at,` + workbenchExpiry + `,
 (SELECT u.id FROM usage_logs u WHERE u.api_key_id=j.api_key_id AND u.user_id=j.user_id AND u.request_id=j.billing_request_id LIMIT 1),
 COALESCE((SELECT jsonb_agg(jsonb_build_object('id',a.id,'kind',a.kind,'name',a.name,'mime',a.mime,
   'size',a.size,'created_at',a.created_at,'expires_at',a.expires_at) ORDER BY a.created_at,a.id)
   FROM workbench_assets a WHERE a.job_id=j.id AND a.user_id=j.user_id AND NOT a.staged AND a.expires_at>NOW()),'[]'::jsonb)`

const workbenchVisible = ` FROM workbench_jobs j LEFT JOIN workbench_conversations wc ON wc.user_id=j.user_id AND wc.id=j.conversation_id
 WHERE j.user_id=$1 AND j.deleted_at IS NULL AND ` + workbenchExpiry + `>NOW()`

func scanWorkbenchJob(row workbenchScanner) (service.WorkbenchJob, error) {
	var j service.WorkbenchJob
	var raw, assets []byte
	err := row.Scan(&j.ID, &j.ConversationID, &j.ConversationTurn, &j.Kind, &j.GroupID, &j.GroupName, &j.Model, &j.Operation, &raw, &j.Status, &j.Text, &j.ProgressChars, &j.CanRecover, &j.Favorite,
		&j.EstimatedCost, &j.ActualCost, &j.BillingStatus, &j.ErrorCode, &j.CreatedAt, &j.ExpiresAt, &j.UsageID, &assets)
	if err != nil {
		return j, workbenchFound(err)
	}
	if err = json.Unmarshal(raw, &j.Input); err != nil {
		return j, err
	}
	err = json.Unmarshal(assets, &j.Assets)
	return j, err
}

func getWorkbenchJob(ctx context.Context, q workbenchQuery, uid int64, id string) (service.WorkbenchJob, error) {
	return scanWorkbenchJob(q.QueryRowContext(ctx, "SELECT "+workbenchJobColumns+workbenchVisible+" AND j.id=$2", uid, id))
}

func (r *workbenchRepository) Job(ctx context.Context, uid int64, id string) (service.WorkbenchJob, error) {
	return getWorkbenchJob(ctx, r.db, uid, id)
}

func (r *workbenchRepository) Jobs(ctx context.Context, uid int64, f service.WorkbenchFilter) ([]service.WorkbenchJob, int, error) {
	limit, offset := workbenchPage(f)
	where := workbenchVisible + ` AND ($2='' OR j.kind=$2) AND (NOT $3 OR CASE WHEN j.conversation_turn IS NOT NULL THEN wc.favorite ELSE j.favorite END)`
	if f.History {
		where += " AND j.conversation_turn IS NULL"
	}
	var total int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*)"+where, uid, f.Kind, f.Favorite).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.db.QueryContext(ctx, "SELECT "+workbenchJobColumns+where+" ORDER BY j.created_at DESC,j.id DESC LIMIT $4 OFFSET $5", uid, f.Kind, f.Favorite, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	jobs := make([]service.WorkbenchJob, 0, limit)
	for rows.Next() {
		j, err := scanWorkbenchJob(rows)
		if err != nil {
			return nil, 0, err
		}
		jobs = append(jobs, j)
	}
	return jobs, total, rows.Err()
}

func findWorkbenchSubmission(ctx context.Context, q workbenchQuery, uid int64, key, fingerprint string) (*service.WorkbenchJob, error) {
	var id, hash string
	err := q.QueryRowContext(ctx, "SELECT id,fingerprint FROM workbench_jobs WHERE user_id=$1 AND idempotency_key=$2", uid, key).Scan(&id, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if hash != fingerprint {
		return nil, service.ErrWorkbenchConflict
	}
	j, err := getWorkbenchJob(ctx, q, uid, id)
	if err != nil {
		return nil, err
	}
	return &j, nil
}

func (r *workbenchRepository) Submission(ctx context.Context, uid int64, key string) (*service.WorkbenchJob, error) {
	j, err := scanWorkbenchJob(r.db.QueryRowContext(ctx, "SELECT "+workbenchJobColumns+workbenchVisible+" AND j.idempotency_key=$2", uid, key))
	if errors.Is(err, service.ErrWorkbenchMissing) {
		// Acknowledging retirement of the caller's own idempotency key lets
		// a disconnected client stop retrying without revealing other jobs.
		var expired bool
		if readErr := r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM workbench_jobs
		   WHERE user_id=$1 AND idempotency_key=$2 AND (deleted_at IS NOT NULL OR expires_at<=NOW()))`, uid, key).Scan(&expired); readErr != nil {
			return nil, readErr
		}
		if expired {
			return nil, service.ErrWorkbenchMissing
		}
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &j, nil
}

func (r *workbenchRepository) FindSubmission(ctx context.Context, uid int64, key, fingerprint string) (*service.WorkbenchJob, error) {
	return findWorkbenchSubmission(ctx, r.db, uid, key, fingerprint)
}

func workbenchIdentity(ctx context.Context, tx *sql.Tx, uid, gid int64) (int64, error) {
	var id int64
	err := tx.QueryRowContext(ctx, "SELECT api_key_id FROM workbench_identities WHERE user_id=$1 AND group_id=$2", uid, gid).Scan(&id)
	if !errors.Is(err, sql.ErrNoRows) {
		return id, err
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO api_keys(user_id,group_id,key,name,status,deleted_at)
  VALUES($1,$2,$3,$4,'disabled',NOW()) RETURNING id`, uid, gid, "!workbench:"+uuid.NewString(), service.WorkbenchKeyName).Scan(&id)
	if err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO workbench_identities(user_id,group_id,api_key_id) VALUES($1,$2,$3)", uid, gid, id)
	return id, err
}

func (r *workbenchRepository) Enqueue(ctx context.Context, e service.WorkbenchExecution) (service.WorkbenchJob, error) {
	var result service.WorkbenchJob
	err := r.withOwner(ctx, e.UserID, func(tx *sql.Tx, balance float64) error {
		existing, err := findWorkbenchSubmission(ctx, tx, e.UserID, e.IdempotencyKey, e.Fingerprint)
		if err != nil {
			return err
		}
		if existing != nil {
			result = *existing
			return nil
		}
		if err := workbenchAccess(ctx, tx, e.UserID, e.GroupID); err != nil {
			return err
		}
		var active, videos int
		var awaiting float64
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*),COUNT(*) FILTER(WHERE kind='video'),
   COALESCE(SUM(reservation_cost) FILTER(WHERE billing_status='pending'),0)
   FROM workbench_jobs WHERE user_id=$1 AND status IN ('queued','running','processing')`, e.UserID).
			Scan(&active, &videos, &awaiting); err != nil {
			return err
		}
		if active >= 2 || (e.Kind == "video" && videos > 0) {
			return service.ErrWorkbenchBusy
		}
		if e.ReservationCost < e.EstimatedCost {
			e.ReservationCost = e.EstimatedCost
		}
		if balance <= 0 || balance+1e-10 < awaiting+e.ReservationCost {
			return service.ErrWorkbenchBalance
		}
		if e.Kind == "text" {
			if err := admitWorkbenchText(ctx, tx, e); err != nil {
				return err
			}
		} else {
			if err := workbenchCapacity(ctx, tx, e.UserID, service.WorkbenchFileLimit); err != nil {
				return err
			}
		}
		if err := workbenchCheckAssets(ctx, tx, e.UserID, e.Input.Assets); err != nil {
			return err
		}
		keyID, err := workbenchIdentity(ctx, tx, e.UserID, e.GroupID)
		if err != nil {
			return err
		}
		data, err := json.Marshal(e.Input)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO workbench_jobs(id,user_id,api_key_id,group_id,group_name,kind,model,operation,
    protocol,input,idempotency_key,fingerprint,quote_id,estimated_cost,reservation_cost,conversation_id,retiring_conversation_id)
    VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::jsonb,$11,$12,$13,$14,$15,NULLIF($16,'')::uuid,NULLIF($17,'')::uuid)`,
			e.ID, e.UserID, keyID, e.GroupID, e.GroupName, e.Kind, e.Model, e.Operation, e.Protocol, string(data),
			e.IdempotencyKey, e.Fingerprint, e.QuoteID, e.EstimatedCost, e.ReservationCost, e.Input.ConversationID, e.RetiringConversationID)
		if err != nil {
			return err
		}
		if err := pinWorkbenchInputs(ctx, tx, e); err != nil {
			return err
		}
		result, err = getWorkbenchJob(ctx, tx, e.UserID, e.ID)
		return err
	})
	return result, err
}

func (r *workbenchRepository) Recover(ctx context.Context, uid int64, id string) (service.WorkbenchJob, error) {
	var job service.WorkbenchJob
	err := r.withOwner(ctx, uid, func(tx *sql.Tx, _ float64) error {
		var active int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM workbench_jobs WHERE user_id=$1 AND status IN ('queued','running','processing')`, uid).Scan(&active); err != nil {
			return err
		}
		if active >= 2 {
			return service.ErrWorkbenchBusy
		}
		if err := workbenchCapacity(ctx, tx, uid, service.WorkbenchFileLimit); err != nil {
			return err
		}
		if err := workbenchUpdated(tx.ExecContext(ctx, `UPDATE workbench_jobs j SET status='processing',error_code='',poll_count=0,
		transfer_attempts=0,recovery_count=recovery_count+1,next_poll_at=NOW(),updated_at=NOW()
		WHERE j.user_id=$1 AND j.id=$2 AND j.deleted_at IS NULL AND j.expires_at>NOW() AND `+workbenchRecoverable, uid, id)); err != nil {
			return err
		}
		var err error
		job, err = getWorkbenchJob(ctx, tx, uid, id)
		return err
	})
	return job, err
}

func (r *workbenchRepository) Favorite(ctx context.Context, uid int64, id string, on bool) (service.WorkbenchJob, error) {
	if err := workbenchUpdated(r.db.ExecContext(ctx, `UPDATE workbench_jobs SET favorite=$3
  WHERE user_id=$1 AND id=$2 AND deleted_at IS NULL AND expires_at>NOW() AND conversation_turn IS NULL`, uid, id, on)); err != nil {
		return service.WorkbenchJob{}, err
	}
	return r.Job(ctx, uid, id)
}

func (r *workbenchRepository) Cancel(ctx context.Context, uid int64, id string) (service.WorkbenchJob, error) {
	var j service.WorkbenchJob
	var n int
	err := r.db.QueryRowContext(ctx, `WITH cancelled AS (
   UPDATE workbench_jobs SET status='cancelled',billing_status='not_charged',updated_at=NOW()
   WHERE user_id=$1 AND id=$2 AND status='queued' AND deleted_at IS NULL AND expires_at>NOW() RETURNING id
 ), released AS (
   DELETE FROM workbench_job_inputs i USING cancelled c WHERE i.job_id=c.id
 ) SELECT COUNT(*) FROM cancelled`, uid, id).Scan(&n)
	if err != nil {
		return j, err
	}
	j, err = r.Job(ctx, uid, id)
	if err == nil && n == 0 && j.Status != "cancelled" {
		return service.WorkbenchJob{}, service.ErrWorkbenchInUse
	}
	return j, err
}

const workbenchErase = `UPDATE workbench_jobs SET deleted_at=NOW(),progress_chars=0,output_text='',input='{}',upstream_id='',quote_id='',favorite=false,retiring_conversation_id=NULL,conversation_id=NULL,conversation_turn=NULL `

func (r *workbenchRepository) DeleteJob(ctx context.Context, uid int64, id string) error {
	return r.withOwner(ctx, uid, func(tx *sql.Tx, _ float64) error {
		var active, isTurn bool
		if err := tx.QueryRowContext(ctx, `SELECT status IN ('queued','running','processing'),conversation_turn IS NOT NULL FROM workbench_jobs
    WHERE id=$1 AND user_id=$2 AND deleted_at IS NULL FOR UPDATE`, id, uid).Scan(&active, &isTurn); err != nil {
			return workbenchFound(err)
		}
		if isTurn {
			return service.ErrWorkbenchConversationTurn
		}
		if active {
			return service.ErrWorkbenchInUse
		}
		if err := workbenchRemoveFiles(ctx, tx, uid, id, true); err != nil {
			return err
		}
		return workbenchUpdated(tx.ExecContext(ctx, workbenchErase+"WHERE user_id=$1 AND id=$2", uid, id))
	})
}
