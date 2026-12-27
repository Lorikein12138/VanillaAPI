package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

type audioTaskRepository struct{ db *sql.DB }

func NewAudioTaskRepository(db *sql.DB) service.AudioTaskRepository {
	return &audioTaskRepository{db}
}

func (r *audioTaskRepository) Insert(ctx context.Context, t *service.AudioTask) (bool, error) {
	data, err := json.Marshal(t.Snapshot)
	if err != nil {
		return false, err
	}
	result, err := r.db.ExecContext(ctx, `
		INSERT INTO audio_generation_tasks
			(task_id, upstream_id, user_id, api_key_id, group_id, account_id, snapshot, state, duration_ms, video_protocol, next_attempt_at)
		VALUES ($1,NULLIF($2,''),$3,$4,$5,$6,$7,$8,CASE WHEN $10::text='' THEN $9::bigint END,NULLIF($10,''),NOW() + INTERVAL '10 seconds')
		ON CONFLICT DO NOTHING`,
		t.ID, t.UpstreamID, t.UserID, t.APIKeyID, t.GroupID, t.AccountID, string(data), t.State, t.DurationMS, t.VideoProtocol())
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}

const audioTaskColumns = "task_id, COALESCE(video_upstream_id,upstream_id,''),COALESCE(video_id,''), user_id, api_key_id, group_id, account_id, snapshot, state, COALESCE(duration_ms,0)"

func scanAudioTask(row *sql.Row) (*service.AudioTask, error) {
	var t service.AudioTask
	var data []byte
	err := row.Scan(&t.ID, &t.UpstreamID, &t.PublicID, &t.UserID, &t.APIKeyID, &t.GroupID, &t.AccountID, &data, &t.State, &t.DurationMS)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(data, &t.Snapshot); err != nil {
		return nil, err
	}
	return &t, nil
}

func (r *audioTaskRepository) Get(ctx context.Context, id string) (*service.AudioTask, error) {
	return scanAudioTask(r.db.QueryRowContext(ctx, "SELECT "+audioTaskColumns+" FROM audio_generation_tasks WHERE task_id=$1", id))
}

func (r *audioTaskRepository) GetByUpstreamIdentity(ctx context.Context, t *service.AudioTask) (*service.AudioTask, error) {
	return scanAudioTask(r.db.QueryRowContext(ctx, "SELECT "+audioTaskColumns+` FROM audio_generation_tasks
		WHERE account_id=$1 AND user_id=$2 AND api_key_id=$3 AND group_id=$4 AND upstream_id=$5`,
		t.AccountID, t.UserID, t.APIKeyID, t.GroupID, t.UpstreamID))
}

// ClaimDue leaves a time-bounded lease, never a DB transaction, around network I/O.
// Stale probes cannot reverse another observer's decision (see Transition).
func (r *audioTaskRepository) ClaimDue(ctx context.Context) (*service.AudioTask, error) {
	return scanAudioTask(r.db.QueryRowContext(ctx, `
		UPDATE audio_generation_tasks SET next_attempt_at = NOW() + CASE
			WHEN created_at < NOW() - INTERVAL '1 hour' THEN INTERVAL '5 minutes'
			WHEN created_at < NOW() - INTERVAL '5 minutes' THEN INTERVAL '1 minute'
			ELSE INTERVAL '20 seconds' END
		WHERE task_id = (
			SELECT task_id FROM audio_generation_tasks
			WHERE released_at IS NULL AND next_attempt_at <= NOW()
			ORDER BY next_attempt_at LIMIT 1 FOR UPDATE SKIP LOCKED
		) RETURNING `+audioTaskColumns))
}

func (r *audioTaskRepository) Transition(ctx context.Context, id, from, to string, durationMS int64) (*service.AudioTask, error) {
	t, err := scanAudioTask(r.db.QueryRowContext(ctx, `
		UPDATE audio_generation_tasks SET state=$3, duration_ms=CASE WHEN video_protocol IS NULL THEN $4::bigint END, next_attempt_at=NOW()+INTERVAL '20 seconds'
		WHERE task_id=$1 AND state=$2 RETURNING `+audioTaskColumns, id, from, to, durationMS))
	if err != nil || t != nil {
		return t, err
	}
	return r.Get(ctx, id)
}

// Serialize only the bounded Redis refresh/release against state changes. A
// late refresh must never recreate a hold after the final release. Both Redis
// operations are idempotent if this transaction fails after running the callback.
func (r *audioTaskRepository) SyncReservation(ctx context.Context, id string, update func(terminal bool, additional *service.TaskInflightReservation) error) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var terminal, released bool
	var data []byte
	var additional *service.TaskInflightReservation
	err = tx.QueryRowContext(ctx, `
		SELECT state IN ('settled','failed'), released_at IS NOT NULL, snapshot#>'{Video,Additional,Hold}'
		FROM audio_generation_tasks WHERE task_id=$1 FOR UPDATE`, id).Scan(&terminal, &released, &data)
	if err != nil || released {
		return err
	}
	if len(data) > 0 {
		if err = json.Unmarshal(data, &additional); err != nil {
			return err
		}
	}
	if err = update(terminal, additional); err != nil {
		return err
	}
	if terminal {
		if _, err = tx.ExecContext(ctx, "UPDATE audio_generation_tasks SET released_at=NOW() WHERE task_id=$1", id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *audioTaskRepository) FindVideo(ctx context.Context, protocol, id string, userID, keyID, groupID int64) (*service.AudioTask, error) {
	return scanAudioTask(r.db.QueryRowContext(ctx, "SELECT "+audioTaskColumns+` FROM audio_generation_tasks
 WHERE video_protocol=$1 AND video_id=$2 AND user_id=$3 AND api_key_id=$4 AND group_id=$5`, protocol, id, userID, keyID, groupID))
}

// Check only existence, never load another owner's snapshot. A positive
// account ID checks a legacy route against the provider's actual ID.
func (r *audioTaskRepository) VideoIdentityOccupied(ctx context.Context, protocol, id string, accountID int64) (bool, error) {
	var occupied bool
	if accountID > 0 {
		err := r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM audio_generation_tasks
 WHERE video_protocol=$1 AND video_upstream_id=$2 AND account_id=$3)`, protocol, id, accountID).Scan(&occupied)
		return occupied, err
	}
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM audio_generation_tasks
 WHERE video_protocol=$1 AND video_id=$2)`, protocol, id).Scan(&occupied)
	return occupied, err
}

func (r *audioTaskRepository) FindVideoReference(ctx context.Context, ref string) (*service.AudioTask, error) {
	return scanAudioTask(r.db.QueryRowContext(ctx, "SELECT "+audioTaskColumns+" FROM audio_generation_tasks WHERE video_protocol IS NOT NULL AND snapshot->>'ReconciliationID'=$1", ref))
}

// Only fill previously absent evidence. A lost acknowledgement or competing
// observation returns the durable winner without modifying its terms.
func (r *audioTaskRepository) SaveVideo(ctx context.Context, id string, change service.VideoTaskChange) (*service.AudioTask, error) {
	var query string
	var value any
	switch {
	case change.Arm || change.AbortPreparation:
		query = `snapshot=jsonb_set(snapshot,'{Video,Preparing}','false'),state=CASE WHEN $2::boolean THEN 'pending' ELSE 'failed' END
 WHERE state='pending' AND snapshot#>>'{Video,Preparing}'='true'`
		value = change.Arm
	case change.Unknown:
		query = `snapshot=jsonb_set(jsonb_set(snapshot,'{Video,Unknown}','true'),'{Video,CandidateID}',to_jsonb($2::text)) WHERE state='pending' AND video_id IS NULL AND COALESCE(snapshot#>>'{Video,CandidateID}','')=''`
		if change.SourceConflict {
			query = `snapshot=jsonb_set(jsonb_set(jsonb_set(snapshot,'{Video,Unknown}','true'),'{Video,CandidateID}',to_jsonb($2::text)),'{Video,CandidateSourceConflict}','true') WHERE state='pending' AND video_id IS NULL AND COALESCE(snapshot#>>'{Video,CandidateID}','') IN ('',$2::text)`
		}
		value = change.CandidateID
	case change.UpstreamID != "":
		query = `video_upstream_id=$2::text, video_id=CASE WHEN EXISTS (
 SELECT 1 FROM audio_generation_tasks prior WHERE prior.video_protocol=audio_generation_tasks.video_protocol
 AND prior.user_id=audio_generation_tasks.user_id AND prior.api_key_id=audio_generation_tasks.api_key_id
 AND prior.group_id=audio_generation_tasks.group_id AND prior.video_id=$2
 ) THEN 'va-video-' || (snapshot->>'ReconciliationID') ELSE $2 END
 WHERE video_id IS NULL AND state='pending'`
		if change.ForceAlias {
			query = `video_upstream_id=$2::text,video_id=CASE WHEN snapshot#>>'{Video,Quote,Media,Version}'='1' THEN 'va-media-' ELSE 'va-video-' END || (snapshot->>'ReconciliationID')
 WHERE video_id IS NULL AND state='pending'`
		}
		if change.Decision == nil || change.Decision.Reason == "" {
			query += ` AND snapshot#>>'{Video,CandidateSourceConflict}' IS DISTINCT FROM 'true'`
		}
		value = change.UpstreamID
	case change.Observation != nil:
		query = `snapshot=jsonb_set(snapshot,'{Video,Observation}',$2::jsonb),
			state=CASE WHEN ($2::jsonb->>'Failed')::boolean THEN 'failed' ELSE 'ready' END
			WHERE state='pending'`
		data, err := json.Marshal(change.Observation)
		if err != nil {
			return nil, err
		}
		value = string(data)
	case change.ReserveAdditional != nil:
		return r.reserveVideoSupplement(ctx, id, change.ReserveAdditional)
	default:
		return nil, errors.New("empty video task change")
	}
	args := []any{id, value}
	if change.Decision != nil {
		data, err := json.Marshal(change.Decision)
		if err != nil {
			return nil, err
		}
		// Manual reconciliation only ever applies to a dispatched, unbound intent.
		query = "snapshot=jsonb_set(snapshot,'{Video,Decision}',$3::jsonb)," + query
		if change.Observation != nil {
			query = `snapshot=jsonb_set(jsonb_set(snapshot,'{Video,Decision}',$3::jsonb),'{Video,Observation}',$2::jsonb),state='failed' WHERE state='pending'`
		}
		query += ` AND video_id IS NULL AND snapshot#>>'{Video,Preparing}' IS DISTINCT FROM 'true'
 AND (snapshot#>>'{Video,Unknown}'='true' OR created_at < NOW()-INTERVAL '1 hour') AND COALESCE(snapshot#>>'{Video,CandidateID}','') =$4::text`
		args = append(args, string(data), change.Decision.CandidateID)
	}
	t, err := scanAudioTask(r.db.QueryRowContext(ctx, "UPDATE audio_generation_tasks SET "+query+" AND task_id=$1 AND video_protocol IS NOT NULL RETURNING "+audioTaskColumns, args...))
	if err != nil || t != nil {
		return t, err
	}
	return r.Get(ctx, id)
}

// Serialize supplemental admission and attachment with other observers and
// final release across gateway instances. No usage debit runs under this lock.
func (r *audioTaskRepository) reserveVideoSupplement(ctx context.Context, id string, reserve func(context.Context, *service.AudioTask, service.MediaChargeAdmissionReader) (*service.VideoSupplement, func(), error)) (*service.AudioTask, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	current, err := scanAudioTask(tx.QueryRowContext(ctx, "SELECT "+audioTaskColumns+
		" FROM audio_generation_tasks WHERE task_id=$1 AND video_protocol IS NOT NULL FOR UPDATE", id))
	if err != nil || current == nil {
		return current, err
	}
	if current.Snapshot.Video == nil {
		return nil, errors.New("video task snapshot missing")
	}
	// A synchronous result has no retrieval path. Secure the supplement
	// before the worker can ever see a billable observation.
	synchronous := current.State == "pending" && current.IsProtocolMedia() && current.UpstreamID == "" && !current.Snapshot.Video.Preparing
	if current.State != "ready" && !synchronous || current.Snapshot.Video.Additional != nil {
		return current, nil
	}
	supplement, rollback, err := reserve(ctx, current, mediaChargeAdmissionReader{tx: tx})
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(supplement)
	if err != nil {
		rollback()
		return nil, err
	}
	current, err = scanAudioTask(tx.QueryRowContext(ctx, `
		UPDATE audio_generation_tasks SET snapshot=jsonb_set(snapshot,'{Video,Additional}',$2::jsonb)
		WHERE task_id=$1 RETURNING `+audioTaskColumns, id, string(data)))
	if err != nil || current == nil {
		rollback()
		return current, errors.Join(err, errors.New("video supplement attachment failed"))
	}
	// A commit error can be ambiguous. Leave the hold intact for recovery
	// using the same candidate identity instead of releasing committed funds.
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return current, nil
}

// These ordinary reads share the row-lock transaction's connection so
// concurrent admissions cannot exhaust the pool whilst waiting for a second
// connection. READ COMMITTED refreshes the financial state for each query.
type mediaChargeAdmissionReader struct{ tx *sql.Tx }

func (r mediaChargeAdmissionReader) UserBalance(ctx context.Context, id int64) (float64, error) {
	var balance float64
	err := r.tx.QueryRowContext(ctx, "SELECT balance FROM users WHERE id=$1 AND deleted_at IS NULL", id).Scan(&balance)
	return balance, err
}

func (r mediaChargeAdmissionReader) ActiveSubscription(ctx context.Context, userID, groupID int64) (*service.UserSubscription, error) {
	sub := &service.UserSubscription{}
	err := r.tx.QueryRowContext(ctx, `
		SELECT daily_usage_usd, weekly_usage_usd, monthly_usage_usd FROM user_subscriptions
		WHERE user_id=$1 AND group_id=$2 AND status=$3 AND expires_at>clock_timestamp() AND deleted_at IS NULL
	`, userID, groupID, service.SubscriptionStatusActive).Scan(&sub.DailyUsageUSD, &sub.WeeklyUsageUSD, &sub.MonthlyUsageUSD)
	return sub, err
}

func (r mediaChargeAdmissionReader) GetRateLimitData(ctx context.Context, id int64) (*service.APIKeyRateLimitData, error) {
	return readAPIKeyRateLimitData(ctx, r.tx, id)
}

// RefreshMediaLimits locks only the original owner's key for the duration
// of admission. Limit changes apply to the extra amount without changing
// the task's identity, prices, original entitlement or quota platform.
func (r mediaChargeAdmissionReader) RefreshMediaLimits(ctx context.Context, key *service.APIKey) error {
	return r.tx.QueryRowContext(ctx, `SELECT quota,rate_limit_5h,rate_limit_1d,rate_limit_7d
 FROM api_keys WHERE id=$1 AND user_id=$2 AND deleted_at IS NULL FOR SHARE`, key.ID, key.UserID).Scan(&key.Quota, &key.RateLimit5h, &key.RateLimit1d, &key.RateLimit7d)
}
