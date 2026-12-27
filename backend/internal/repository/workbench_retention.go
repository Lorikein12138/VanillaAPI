package repository

import (
	"context"
	"database/sql"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// The caller holds the same per-user row lock as both submission and billing.
// Only successful commits rotate the collection. Rank whole jobs so a set of
// images costs a single slot and a failed generation cannot remove any work.
func completeWorkbenchGeneration(ctx context.Context, tx *sql.Tx, uid int64, id string) error {
	var kind, conversationID string
	if err := tx.QueryRowContext(ctx, `UPDATE workbench_jobs
 SET completed_at=statement_timestamp(),expires_at=statement_timestamp()+
 (CASE WHEN kind='text' THEN $4::int ELSE $3::int END)*INTERVAL '24 hours'
 WHERE id=$1 AND user_id=$2 AND status='succeeded' AND deleted_at IS NULL AND billing_status='settled'
 RETURNING kind,COALESCE(conversation_id::text,'')`, id, uid, service.WorkbenchRetentionDays, service.WorkbenchConversationRetentionDays).Scan(&kind, &conversationID); err != nil {
		return workbenchFound(err)
	}
	if kind == "text" {
		return completeWorkbenchText(ctx, tx, uid, id, conversationID)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE workbench_assets a SET expires_at=j.expires_at
  FROM workbench_jobs j WHERE a.job_id=j.id AND j.id=$1 AND a.user_id=$2 AND j.user_id=$2`, id, uid); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `WITH retired AS (
  `+workbenchErase+`WHERE id IN (
     SELECT id FROM workbench_jobs WHERE user_id=$1 AND status='succeeded' AND kind<>'text' AND deleted_at IS NULL
     ORDER BY completed_at DESC,id DESC OFFSET $2
  ) RETURNING id
 ) DELETE FROM workbench_assets a USING retired r WHERE a.job_id=r.id`, uid, service.WorkbenchMaxGenerations)
	return err
}

// Every read checks expiry independently. Erase both text and the associated
// binary data in one transaction, even if a file has a mismatched older TTL.
const workbenchExpireJobs = `WITH expired AS (
 ` + workbenchErase + `WHERE conversation_turn IS NULL AND expires_at<=NOW() AND deleted_at IS NULL RETURNING id
) DELETE FROM workbench_assets a USING expired j WHERE a.job_id=j.id`

// Successful turns share one deadline. Never rewrite the entire transcript
// to extend a thread; access checks use the header even before cleanup runs.
func completeWorkbenchText(ctx context.Context, tx *sql.Tx, uid int64, id, conversationID string) error {
	first := conversationID == ""
	if first {
		conversationID = id
		if err := workbenchUpdated(tx.ExecContext(ctx, `INSERT INTO workbench_conversations(user_id,id,title,revision,favorite,last_active_at,expires_at)
   SELECT user_id,id,COALESCE(NULLIF(left(btrim(regexp_replace(input->>'prompt','[[:space:]]+',' ','g')),48),''),'Chat'),
    1,favorite,completed_at,expires_at FROM workbench_jobs WHERE user_id=$1 AND id=$2`, uid, id)); err != nil {
			return err
		}
	} else {
		if err := workbenchUpdated(tx.ExecContext(ctx, `UPDATE workbench_conversations c SET revision=c.revision+1,
   last_active_at=j.completed_at,expires_at=j.expires_at FROM workbench_jobs j
   WHERE c.user_id=$1 AND j.user_id=c.user_id AND c.id=j.conversation_id AND j.id=$2
     AND c.revision=(j.input->>'conversation_revision')::bigint`, uid, id)); err != nil {
			return err
		}
	}
	if err := workbenchUpdated(tx.ExecContext(ctx, `UPDATE workbench_jobs j SET conversation_id=c.id,conversation_turn=c.revision
   FROM workbench_conversations c WHERE j.id=$2 AND j.user_id=$1 AND c.user_id=j.user_id AND c.id=$3`, uid, id, conversationID)); err != nil {
		return err
	}
	// Never evict a different chat if the set changed during dispatch.
	// Revalidate inside the balance transaction, before exposing the result.
	var retired, confirmed string
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE((
   SELECT id::text FROM workbench_conversations WHERE user_id=$1 AND expires_at>statement_timestamp()
    ORDER BY last_active_at DESC,id DESC OFFSET $2 LIMIT 1
  ),''),COALESCE(retiring_conversation_id::text,'') FROM workbench_jobs WHERE user_id=$1 AND id=$3`, uid, service.WorkbenchMaxConversations, id).Scan(&retired, &confirmed); err != nil {
		return err
	}
	if retired == "" {
		return nil
	}
	if !first || retired != confirmed {
		return service.ErrWorkbenchConversationChanged
	}
	return workbenchUpdated(tx.ExecContext(ctx, eraseWorkbenchConversation+
		` WHERE user_id=$1 AND id=$2`+eraseWorkbenchMembers, uid, retired))
}

// The deferred owner FK permits erasing the header and all its members in
// one statement, leaving only non-content fields for receipts and retries.
const eraseWorkbenchConversation = `WITH removed AS (DELETE FROM workbench_conversations c `
const eraseWorkbenchMembers = ` RETURNING c.user_id,c.id) ` + workbenchErase +
	` WHERE (user_id,conversation_id) IN (SELECT user_id,id FROM removed)`
const workbenchExpireConversations = eraseWorkbenchConversation + `
 WHERE c.expires_at<=NOW() AND NOT EXISTS(SELECT 1 FROM workbench_jobs j
 WHERE j.user_id=c.user_id AND j.conversation_id=c.id AND j.deleted_at IS NULL
 AND j.status IN ('queued','running','processing'))` + eraseWorkbenchMembers
