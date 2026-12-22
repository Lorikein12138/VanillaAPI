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

const audioTaskColumns = "task_id, COALESCE(video_id,upstream_id,''), user_id, api_key_id, group_id, account_id, snapshot, state, COALESCE(duration_ms,0)"

func scanAudioTask(row *sql.Row) (*service.AudioTask, error) {
	var t service.AudioTask
	var data []byte
	err := row.Scan(&t.ID, &t.UpstreamID, &t.UserID, &t.APIKeyID, &t.GroupID, &t.AccountID, &data, &t.State, &t.DurationMS)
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

func (r *audioTaskRepository) FindVideo(ctx context.Context, protocol, id string) (*service.AudioTask, error) {
	return scanAudioTask(r.db.QueryRowContext(ctx, "SELECT "+audioTaskColumns+" FROM audio_generation_tasks WHERE video_protocol=$1 AND video_id=$2", protocol, id))
}

// Only fill previously absent evidence. A lost acknowledgement or competing
// observation returns the durable winner without modifying its terms.
func (r *audioTaskRepository) SaveVideo(ctx context.Context, id string, change service.VideoTaskChange) (*service.AudioTask, error) {
	var query string
	var value any
	switch {
	case change.UpstreamID != "":
		query = "video_id=$2 WHERE video_id IS NULL AND state='pending'"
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
	case change.Additional != nil:
		query = `snapshot=jsonb_set(snapshot,'{Video,Additional}',$2::jsonb)
			WHERE state='ready' AND snapshot#>'{Video,Additional}' IS NULL`
		data, err := json.Marshal(change.Additional)
		if err != nil {
			return nil, err
		}
		value = string(data)
	default:
		return nil, errors.New("empty video task change")
	}
	t, err := scanAudioTask(r.db.QueryRowContext(ctx, "UPDATE audio_generation_tasks SET "+query+" AND task_id=$1 AND video_protocol IS NOT NULL RETURNING "+audioTaskColumns, id, value))
	if err != nil || t != nil {
		return t, err
	}
	return r.Get(ctx, id)
}
