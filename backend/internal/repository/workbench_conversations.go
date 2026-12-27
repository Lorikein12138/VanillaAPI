package repository

import (
	"context"
	"database/sql"
	"slices"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

const workbenchConversationSelect = `SELECT c.id,c.title,c.revision,c.favorite,c.last_active_at,c.expires_at,
 j.id,j.model,j.group_name,left(j.output_text,120),
 COALESCE((SELECT a.id::text FROM workbench_jobs a WHERE a.user_id=c.user_id AND a.conversation_id=c.id
   AND a.status IN ('queued','running','processing') AND a.deleted_at IS NULL),'')
 FROM workbench_conversations c
 JOIN workbench_jobs j ON j.user_id=c.user_id AND j.conversation_id=c.id AND j.conversation_turn=c.revision
 WHERE c.user_id=$1 AND c.expires_at>NOW() AND j.deleted_at IS NULL`

func scanWorkbenchConversation(row workbenchScanner) (service.WorkbenchConversation, error) {
	var c service.WorkbenchConversation
	err := row.Scan(&c.ID, &c.Title, &c.Revision, &c.Favorite, &c.LastActiveAt, &c.ExpiresAt, &c.LatestJobID, &c.Model, &c.GroupName, &c.Preview, &c.ActiveJobID)
	return c, workbenchFound(err)
}

func (r *workbenchRepository) Conversations(ctx context.Context, uid int64) ([]service.WorkbenchConversation, error) {
	rows, err := r.db.QueryContext(ctx, workbenchConversationSelect+" ORDER BY c.last_active_at DESC,c.id DESC LIMIT $2", uid, service.WorkbenchMaxConversations)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	result := make([]service.WorkbenchConversation, 0, service.WorkbenchMaxConversations)
	for rows.Next() {
		c, err := scanWorkbenchConversation(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, c)
	}
	return result, rows.Err()
}

// Use one snapshot for the header and its suffix. A concurrent completion
// must never pair a newer answer with the previous revision's signed quote.
func (r *workbenchRepository) Conversation(ctx context.Context, uid int64, id string, before int64, limit int) (service.WorkbenchConversationPage, error) {
	var page service.WorkbenchConversationPage
	if limit < 1 || limit > 50 || before < 0 {
		return page, service.ErrWorkbenchInvalid
	}
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return page, err
	}
	defer func() { _ = tx.Rollback() }()
	page.Conversation, err = scanWorkbenchConversation(tx.QueryRowContext(ctx, workbenchConversationSelect+" AND c.id=$2", uid, id))
	if err != nil {
		return page, err
	}
	if before == 0 || before > page.Conversation.Revision {
		before = page.Conversation.Revision + 1
	}
	rows, err := tx.QueryContext(ctx, "SELECT "+workbenchJobColumns+workbenchVisible+`
  AND j.conversation_id=$2 AND j.conversation_turn IS NOT NULL AND j.conversation_turn<$3
  ORDER BY j.conversation_turn DESC LIMIT $4`, uid, id, before, limit+1)
	if err != nil {
		return page, err
	}
	defer func() { _ = rows.Close() }()
	page.Items = make([]service.WorkbenchJob, 0, limit)
	for rows.Next() {
		if len(page.Items) == limit {
			page.HasMore = true
			break
		}
		job, err := scanWorkbenchJob(rows)
		if err != nil {
			return page, err
		}
		page.Items = append(page.Items, job)
	}
	if err = rows.Err(); err != nil {
		return page, err
	}
	slices.Reverse(page.Items)
	return page, nil
}

func (r *workbenchRepository) UpdateConversation(ctx context.Context, uid int64, id string, patch service.WorkbenchConversationChange) (service.WorkbenchConversation, error) {
	var c service.WorkbenchConversation
	err := r.withOwner(ctx, uid, func(tx *sql.Tx, _ float64) error {
		if err := workbenchAccepts(ctx, tx); err != nil {
			return err
		}
		if err := workbenchUpdated(tx.ExecContext(ctx, `UPDATE workbench_conversations SET title=COALESCE($3,title),favorite=COALESCE($4,favorite)
    WHERE user_id=$1 AND id=$2 AND expires_at>NOW()`, uid, id, patch.Title, patch.Favorite)); err != nil {
			return err
		}
		var err error
		c, err = scanWorkbenchConversation(tx.QueryRowContext(ctx, workbenchConversationSelect+" AND c.id=$2", uid, id))
		return err
	})
	return c, err
}

// Called under the same user lock as admission, completion and deletion.
// Keep the quoted eviction target stable at capacity. Away from capacity two
// independent threads may run concurrently as before. An expired thread with
// an in-flight reply is hidden but reserves its slot until that reply settles.
func admitWorkbenchText(ctx context.Context, tx *sql.Tx, e service.WorkbenchExecution) error {
	uid, id := e.UserID, e.Input.ConversationID
	var total int
	var oldest string
	var hasNew, hasText bool
	if err := tx.QueryRowContext(ctx, `SELECT count(*),COALESCE((array_agg(id ORDER BY last_active_at,id))[1]::text,''),
  EXISTS(SELECT 1 FROM workbench_jobs WHERE user_id=$1 AND kind='text' AND conversation_id IS NULL
   AND status IN ('queued','running','processing') AND deleted_at IS NULL),
  EXISTS(SELECT 1 FROM workbench_jobs WHERE user_id=$1 AND kind='text'
   AND status IN ('queued','running','processing') AND deleted_at IS NULL)
  FROM workbench_conversations c WHERE c.user_id=$1 AND (c.expires_at>NOW() OR EXISTS(
   SELECT 1 FROM workbench_jobs j WHERE j.user_id=c.user_id AND j.conversation_id=c.id
    AND j.status IN ('queued','running','processing') AND j.deleted_at IS NULL))`, uid).Scan(&total, &oldest, &hasNew, &hasText); err != nil {
		return err
	}
	if id == "" {
		if total >= service.WorkbenchMaxConversations && hasText || total >= service.WorkbenchMaxConversations-1 && hasNew {
			return service.ErrWorkbenchInUse
		}
		if total < service.WorkbenchMaxConversations {
			oldest = ""
		}
		if e.RetiringConversationID != oldest {
			return service.ErrWorkbenchConversationChanged
		}
		return nil
	}
	var revision int64
	var active bool
	if err := tx.QueryRowContext(ctx, `SELECT revision, EXISTS(SELECT 1 FROM workbench_jobs WHERE user_id=$1 AND conversation_id=$2
    AND status IN ('queued','running','processing') AND deleted_at IS NULL)
   FROM workbench_conversations WHERE user_id=$1 AND id=$2 AND expires_at>NOW() FOR UPDATE`, uid, id).Scan(&revision, &active); err != nil {
		return workbenchFound(err)
	}
	if revision != e.Input.ConversationRevision {
		return service.ErrWorkbenchConversationChanged
	}
	if active || (total >= service.WorkbenchMaxConversations && hasNew) {
		return service.ErrWorkbenchInUse
	}
	return nil
}

func (r *workbenchRepository) DeleteConversation(ctx context.Context, uid int64, id string) error {
	return r.withOwner(ctx, uid, func(tx *sql.Tx, _ float64) error {
		var busy bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM workbench_jobs WHERE user_id=$1 AND conversation_id=$2
      AND status IN ('queued','running','processing') AND deleted_at IS NULL)
    FROM workbench_conversations WHERE user_id=$1 AND id=$2 AND expires_at>NOW() FOR UPDATE`, uid, id).Scan(&busy); err != nil {
			return workbenchFound(err)
		}
		if busy {
			return service.ErrWorkbenchInUse
		}
		return workbenchUpdated(tx.ExecContext(ctx, eraseWorkbenchConversation+" WHERE user_id=$1 AND id=$2"+eraseWorkbenchMembers, uid, id))
	})
}
