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
			(task_id, upstream_id, user_id, api_key_id, group_id, account_id, snapshot, state, duration_ms, next_attempt_at)
		VALUES ($1,NULLIF($2,''),$3,$4,$5,$6,$7,$8,$9,NOW() + INTERVAL '10 seconds')
		ON CONFLICT DO NOTHING`,
		t.ID, t.UpstreamID, t.UserID, t.APIKeyID, t.GroupID, t.AccountID, string(data), t.State, t.DurationMS)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}

const audioTaskColumns = "task_id, COALESCE(upstream_id,''), user_id, api_key_id, group_id, account_id, snapshot, state, duration_ms"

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
		UPDATE audio_generation_tasks SET state=$3, duration_ms=$4, next_attempt_at=NOW()+INTERVAL '20 seconds'
		WHERE task_id=$1 AND state=$2 RETURNING `+audioTaskColumns, id, from, to, durationMS))
	if err != nil || t != nil {
		return t, err
	}
	return r.Get(ctx, id)
}

// Serialize only the bounded Redis refresh/release against state changes. A
// late refresh must never recreate a hold after the final release. Both Redis
// operations are idempotent if this transaction fails after running the callback.
func (r *audioTaskRepository) SyncReservation(ctx context.Context, id string, update func(terminal bool) error) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var terminal, released bool
	err = tx.QueryRowContext(ctx, `
		SELECT state IN ('settled','failed'), released_at IS NOT NULL
		FROM audio_generation_tasks WHERE task_id=$1 FOR UPDATE`, id).Scan(&terminal, &released)
	if err != nil || released {
		return err
	}
	if err = update(terminal); err != nil {
		return err
	}
	if terminal {
		if _, err = tx.ExecContext(ctx, "UPDATE audio_generation_tasks SET released_at=NOW() WHERE task_id=$1", id); err != nil {
			return err
		}
	}
	return tx.Commit()
}
