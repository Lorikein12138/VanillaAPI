package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

type workbenchRepository struct{ db *sql.DB }

func NewWorkbenchRepository(db *sql.DB) service.WorkbenchRepository {
	return &workbenchRepository{db: db}
}

type workbenchQuery interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

type workbenchScanner interface{ Scan(...any) error }

func workbenchFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return service.ErrWorkbenchMissing
	}
	return err
}

func workbenchUpdated(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return service.ErrWorkbenchMissing
	}
	return err
}

// All quota changes and job submissions serialize with each other per user.
// Take the user lock before any job lock, as in the billing transaction.
func (r *workbenchRepository) withOwner(ctx context.Context, userID int64, fn func(*sql.Tx, float64) error) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var balance float64
	if err = tx.QueryRowContext(ctx, "SELECT balance FROM users WHERE id=$1 AND deleted_at IS NULL FOR UPDATE", userID).Scan(&balance); err != nil {
		return workbenchFound(err)
	}
	if err = fn(tx, balance); err != nil {
		return err
	}
	return tx.Commit()
}

func workbenchAccepts(ctx context.Context, tx *sql.Tx) error {
	var enabled bool
	err := tx.QueryRowContext(ctx, "SELECT value='true' FROM settings WHERE key=$1 FOR SHARE", service.SettingKeyCreationWorkbenchEnabled).Scan(&enabled)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !enabled) {
		return service.ErrWorkbenchDisabled
	}
	return err
}

func workbenchAccess(ctx context.Context, tx *sql.Tx, uid, gid int64) error {
	if err := workbenchAccepts(ctx, tx); err != nil {
		return err
	}
	var allowed bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(
   SELECT 1 FROM users u JOIN groups g ON g.id=$2
   WHERE u.id=$1 AND u.deleted_at IS NULL AND u.status='active'
     AND g.deleted_at IS NULL AND g.status='active' AND g.subscription_type=$3 AND NOT g.claude_code_only
     AND ((NOT g.is_exclusive AND NOT u.restrict_public_groups) OR
       EXISTS(SELECT 1 FROM user_allowed_groups a WHERE a.user_id=u.id AND a.group_id=g.id))
 )`, uid, gid, service.SubscriptionTypeStandard).Scan(&allowed)
	if err == nil && !allowed {
		return service.ErrWorkbenchOption
	}
	return err
}

func workbenchPage(f service.WorkbenchFilter) (int, int) {
	page, size := f.Page, f.PageSize
	if size < 1 || size > 50 {
		size = 20
	}
	if page < 1 || page > 1000000 {
		page = 1
	}
	return size, (page - 1) * size
}

func (r *workbenchRepository) HasContent(ctx context.Context, uid int64) (bool, error) {
	var ok bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1`+workbenchVisible+`) OR
  EXISTS(SELECT 1 FROM workbench_assets WHERE user_id=$1 AND expires_at>NOW()) OR
  EXISTS(SELECT 1 FROM workbench_drafts WHERE user_id=$1 AND updated_at>NOW()-INTERVAL '30 days')`, uid).Scan(&ok)
	return ok, err
}

func (r *workbenchRepository) Drafts(ctx context.Context, uid int64) ([]service.WorkbenchDraft, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT kind,revision,data,updated_at FROM workbench_drafts
  WHERE user_id=$1 AND updated_at>NOW()-INTERVAL '30 days' ORDER BY kind`, uid)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]service.WorkbenchDraft, 0)
	for rows.Next() {
		var d service.WorkbenchDraft
		if err := rows.Scan(&d.Kind, &d.Revision, &d.Data, &d.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (r *workbenchRepository) SaveDraft(ctx context.Context, uid int64, d service.WorkbenchDraft) (service.WorkbenchDraft, error) {
	err := r.withOwner(ctx, uid, func(tx *sql.Tx, _ float64) error {
		if err := workbenchAccepts(ctx, tx); err != nil {
			return err
		}
		var row *sql.Row
		if d.Revision == 0 {
			row = tx.QueryRowContext(ctx, `INSERT INTO workbench_drafts(user_id,kind,data,revision) VALUES($1,$2,$3::jsonb,1)
    ON CONFLICT(user_id,kind) DO UPDATE SET data=excluded.data,revision=workbench_drafts.revision+1,updated_at=NOW()
    WHERE workbench_drafts.updated_at<=NOW()-INTERVAL '30 days' RETURNING revision,updated_at`, uid, d.Kind, string(d.Data))
		} else {
			row = tx.QueryRowContext(ctx, `UPDATE workbench_drafts SET data=$3::jsonb,revision=revision+1,updated_at=NOW()
    WHERE user_id=$1 AND kind=$2 AND revision=$4 AND updated_at>NOW()-INTERVAL '30 days' RETURNING revision,updated_at`, uid, d.Kind, string(d.Data), d.Revision)
		}
		err := row.Scan(&d.Revision, &d.UpdatedAt)
		if errors.Is(err, sql.ErrNoRows) {
			return service.ErrWorkbenchDraftConflict
		}
		return err
	})
	return d, err
}

func (r *workbenchRepository) DeleteDraft(ctx context.Context, uid int64, kind string) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM workbench_drafts WHERE user_id=$1 AND kind=$2", uid, kind)
	return err
}
