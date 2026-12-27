package repository

import (
	"context"
	"database/sql"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// Each admitted job gets its own immutable input. Only the worker holding its
// initial lease can read it. No dependence on the lifetime of the source work.
func pinWorkbenchInputs(ctx context.Context, tx *sql.Tx, e service.WorkbenchExecution) error {
	for _, ref := range e.Input.Assets {
		if err := workbenchUpdated(tx.ExecContext(ctx, `INSERT INTO workbench_job_inputs(job_id,asset_id,kind,name,mime,content)
    SELECT $1,id,kind,name,mime,content FROM workbench_assets
    WHERE id=$2 AND user_id=$3 AND NOT staged AND expires_at>NOW()`, e.ID, ref.ID, e.UserID)); err != nil {
			return err
		}
	}
	return nil
}

func (r *workbenchRepository) InputFile(ctx context.Context, e *service.WorkbenchExecution, id string) (service.WorkbenchFile, error) {
	var f service.WorkbenchFile
	err := r.db.QueryRowContext(ctx, `SELECT i.asset_id,i.kind,i.name,i.mime,octet_length(i.content),i.content
 FROM workbench_job_inputs i JOIN workbench_jobs j ON j.id=i.job_id
 WHERE i.job_id=$1 AND j.user_id=$2 AND j.lease_id=$3 AND i.asset_id=$4
   AND j.status='running' AND j.dispatch_at IS NULL AND j.lease_until>NOW() AND j.deleted_at IS NULL AND j.expires_at>NOW()`, e.ID, e.UserID, e.LeaseID, id).
		Scan(&f.ID, &f.Kind, &f.Name, &f.MIME, &f.Size, &f.Content)
	return f, workbenchFound(err)
}

func releaseWorkbenchInputs(ctx context.Context, tx *sql.Tx, e *service.WorkbenchExecution) error {
	if len(e.Input.Assets) == 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM workbench_job_inputs WHERE job_id=$1", e.ID)
	return err
}
