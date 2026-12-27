-- A private input belongs only to the accepted job. No download, history or
-- billing lookup ever reads this table. Discard it as soon as dispatch starts.
CREATE TABLE IF NOT EXISTS workbench_job_inputs (
    job_id uuid NOT NULL REFERENCES workbench_jobs(id) ON DELETE CASCADE,
    asset_id uuid NOT NULL,
    kind text NOT NULL CHECK (kind IN ('image','video')),
    name text NOT NULL,
    mime text NOT NULL,
    content bytea NOT NULL CHECK (octet_length(content) BETWEEN 1 AND 52428800),
    PRIMARY KEY (job_id,asset_id)
);

INSERT INTO workbench_job_inputs(job_id,asset_id,kind,name,mime,content)
SELECT j.id,a.id,a.kind,a.name,a.mime,a.content
  FROM workbench_jobs j JOIN workbench_assets a ON a.user_id=j.user_id
   AND j.input->'assets' @> jsonb_build_array(jsonb_build_object('id',a.id::text))
 WHERE j.status IN ('queued','running') AND j.dispatch_at IS NULL
   AND j.deleted_at IS NULL AND j.expires_at>NOW()
   AND NOT a.staged AND a.expires_at>NOW() AND a.kind IN ('image','video')
ON CONFLICT DO NOTHING;
