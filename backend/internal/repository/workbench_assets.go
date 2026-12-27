package repository

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

const workbenchAssetColumns = `id,kind,name,mime,size,created_at,expires_at`

func (r *workbenchRepository) Storage(ctx context.Context, uid int64) (service.WorkbenchStorage, error) {
	s := service.WorkbenchStorage{MaxConversations: service.WorkbenchMaxConversations, ConversationRetentionDays: service.WorkbenchConversationRetentionDays, LimitBytes: service.WorkbenchQuotaBytes, RetentionDays: service.WorkbenchRetentionDays, MaxGenerations: service.WorkbenchMaxGenerations, UploadRetentionDays: service.WorkbenchUploadRetentionDays}
	var raw, conversations []byte
	err := r.db.QueryRowContext(ctx, `SELECT
     (SELECT COALESCE(SUM(size),0) FROM workbench_assets WHERE user_id=$1 AND NOT staged AND expires_at>NOW()),
     COALESCE((SELECT jsonb_agg(j.id ORDER BY j.completed_at DESC,j.id DESC) FROM (
          SELECT id,completed_at FROM workbench_jobs WHERE user_id=$1 AND kind<>'text' AND status='succeeded' AND deleted_at IS NULL AND expires_at>NOW()
          ORDER BY completed_at DESC,id DESC LIMIT $2
        ) j),'[]'::jsonb),
 COALESCE((SELECT jsonb_agg(c.id ORDER BY c.last_active_at DESC,c.id DESC)
 FROM workbench_conversations c WHERE user_id=$1 AND expires_at>NOW()),'[]'::jsonb)`, uid, service.WorkbenchMaxGenerations).Scan(&s.UsedBytes, &raw, &conversations)
	if err == nil {
		err = json.Unmarshal(raw, &s.RetainedGenerationIDs)
	}
	if err == nil {
		err = json.Unmarshal(conversations, &s.RetainedConversationIDs)
	}
	return s, err
}

// Keep room for the maximum output of every unfinished media job. No billing
// is initiated for a request that cannot store a valid result.
func workbenchCapacity(ctx context.Context, tx *sql.Tx, uid int64, additional int64) error {
	var used int64
	err := tx.QueryRowContext(ctx, `SELECT
  (SELECT COALESCE(SUM(size),0) FROM workbench_assets WHERE user_id=$1 AND NOT staged AND expires_at>NOW())+
  (SELECT COUNT(*) FROM workbench_jobs WHERE user_id=$1 AND status IN ('queued','running','processing') AND kind<>'text')*$2::bigint`,
		uid, service.WorkbenchFileLimit).Scan(&used)
	if err != nil {
		return err
	}
	if additional <= 0 || additional > service.WorkbenchFileLimit || used+additional > service.WorkbenchQuotaBytes {
		return service.ErrWorkbenchStorage
	}
	return nil
}

func insertWorkbenchFile(ctx context.Context, tx *sql.Tx, uid int64, jobID string, file service.WorkbenchFile, staged bool) (service.WorkbenchAsset, error) {
	a := file.WorkbenchAsset
	a.Size = int64(len(file.Content))
	err := tx.QueryRowContext(ctx, `INSERT INTO workbench_assets(id,user_id,job_id,kind,name,mime,size,content,staged)
  VALUES($1,$2,NULLIF($3,'')::uuid,$4,$5,$6,$7,$8,$9) RETURNING created_at,expires_at`,
		a.ID, uid, jobID, a.Kind, a.Name, a.MIME, a.Size, file.Content, staged).Scan(&a.CreatedAt, &a.ExpiresAt)
	return a, err
}

func (r *workbenchRepository) SaveAsset(ctx context.Context, uid int64, file service.WorkbenchFile) (service.WorkbenchAsset, error) {
	var a service.WorkbenchAsset
	err := r.withOwner(ctx, uid, func(tx *sql.Tx, _ float64) error {
		if err := workbenchAccepts(ctx, tx); err != nil {
			return err
		}
		if err := workbenchCapacity(ctx, tx, uid, int64(len(file.Content))); err != nil {
			return err
		}
		var err error
		a, err = insertWorkbenchFile(ctx, tx, uid, "", file, false)
		return err
	})
	return a, err
}

func (r *workbenchRepository) Assets(ctx context.Context, uid int64, f service.WorkbenchFilter) ([]service.WorkbenchAsset, int, error) {
	limit, offset := workbenchPage(f)
	const where = ` FROM workbench_assets WHERE user_id=$1 AND NOT staged AND expires_at>NOW() AND ($2='' OR kind=$2)`
	var total int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*)"+where, uid, f.Kind).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.db.QueryContext(ctx, "SELECT "+workbenchAssetColumns+where+" ORDER BY created_at DESC,id DESC LIMIT $3 OFFSET $4", uid, f.Kind, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	items := make([]service.WorkbenchAsset, 0, limit)
	for rows.Next() {
		var a service.WorkbenchAsset
		if err := rows.Scan(&a.ID, &a.Kind, &a.Name, &a.MIME, &a.Size, &a.CreatedAt, &a.ExpiresAt); err != nil {
			return nil, 0, err
		}
		items = append(items, a)
	}
	return items, total, rows.Err()
}

func (r *workbenchRepository) File(ctx context.Context, uid int64, id string) (service.WorkbenchFile, error) {
	var f service.WorkbenchFile
	err := r.db.QueryRowContext(ctx, "SELECT "+workbenchAssetColumns+",content FROM workbench_assets WHERE id=$1 AND user_id=$2 AND NOT staged AND expires_at>NOW()", id, uid).
		Scan(&f.ID, &f.Kind, &f.Name, &f.MIME, &f.Size, &f.CreatedAt, &f.ExpiresAt, &f.Content)
	return f, workbenchFound(err)
}

func workbenchRemoveFiles(ctx context.Context, tx *sql.Tx, uid int64, id string, byJob bool) error {
	key := "a.id"
	if byJob {
		key = "a.job_id"
	}
	where := "a.user_id=$1 AND " + key + "=$2"
	if !byJob {
		where += " AND NOT a.staged"
	}
	var used bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM workbench_assets a
   JOIN workbench_jobs j ON j.user_id=a.user_id AND j.status IN ('queued','running','processing')
   AND j.input->'assets' @> jsonb_build_array(jsonb_build_object('id',a.id::text))
   WHERE `+where+")", uid, id).Scan(&used)
	if err != nil {
		return err
	}
	if used {
		return service.ErrWorkbenchInUse
	}
	result, err := tx.ExecContext(ctx, "DELETE FROM workbench_assets a WHERE "+where, uid, id)
	if byJob {
		return err
	}
	return workbenchUpdated(result, err)
}

func (r *workbenchRepository) DeleteAsset(ctx context.Context, uid int64, id string) error {
	return r.withOwner(ctx, uid, func(tx *sql.Tx, _ float64) error {
		return workbenchRemoveFiles(ctx, tx, uid, id, false)
	})
}

func (r *workbenchRepository) CheckAssets(ctx context.Context, uid int64, refs []service.WorkbenchReference) error {
	return workbenchCheckAssets(ctx, r.db, uid, refs)
}

func workbenchCheckAssets(ctx context.Context, tx workbenchQuery, uid int64, refs []service.WorkbenchReference) error {
	var total int64
	if len(refs) > 4 {
		return service.ErrWorkbenchInvalid
	}
	for _, ref := range refs {
		var size int64
		var kind string
		if err := tx.QueryRowContext(ctx, `SELECT size,kind FROM workbench_assets
   WHERE user_id=$1 AND id=$2 AND NOT staged AND expires_at>NOW() FOR SHARE`, uid, ref.ID).Scan(&size, &kind); err != nil {
			return workbenchFound(err)
		}
		total += size
		expected := "image"
		if ref.Role == "reference_video" {
			expected = "video"
		}
		if kind != expected || total > service.WorkbenchFileLimit || kind == "image" && size > service.WorkbenchImageLimit {
			return service.ErrWorkbenchInvalid
		}
	}
	return nil
}
