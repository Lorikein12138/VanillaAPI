-- Generation retention is measured from delivery, not submission or the
-- latest view/favorite. Standalone uploads retain their separate lifetime.
ALTER TABLE workbench_jobs ADD COLUMN IF NOT EXISTS completed_at timestamptz;
ALTER TABLE workbench_jobs ALTER COLUMN expires_at SET DEFAULT (NOW() + INTERVAL '168 hours');

UPDATE workbench_jobs
SET completed_at=COALESCE(completed_at,updated_at),
    expires_at=LEAST(expires_at,COALESCE(completed_at,updated_at)+INTERVAL '168 hours')
WHERE deleted_at IS NULL AND status='succeeded';
UPDATE workbench_jobs SET expires_at=LEAST(expires_at,created_at+INTERVAL '168 hours')
WHERE deleted_at IS NULL AND status<>'succeeded';
UPDATE workbench_assets a SET expires_at=LEAST(a.expires_at,j.expires_at)
FROM workbench_jobs j WHERE a.job_id=j.id AND a.user_id=j.user_id;

-- Keep the billing link and replay protection, erase prompts and outputs.
WITH ranked AS (
  SELECT id, row_number() OVER (PARTITION BY user_id ORDER BY completed_at DESC,id DESC) AS position
  FROM workbench_jobs WHERE deleted_at IS NULL AND status='succeeded'
), retired AS (
  UPDATE workbench_jobs j
     SET deleted_at=NOW(),output_text='',input='{}',upstream_id='',quote_id='',favorite=false
    FROM ranked r WHERE j.id=r.id AND (r.position>10 OR j.expires_at<=NOW())
  RETURNING j.id
)
DELETE FROM workbench_assets a USING retired r WHERE a.job_id=r.id;

CREATE INDEX IF NOT EXISTS workbench_jobs_retained
    ON workbench_jobs (user_id,completed_at DESC,id DESC)
    WHERE deleted_at IS NULL AND status='succeeded';
