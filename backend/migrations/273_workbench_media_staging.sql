-- Until settlement succeeds, a file is private even from its owner.
-- Flip the bit inside the usage and balance transaction. The bytes never
-- need to be copied between a staging table and a second public table.
ALTER TABLE workbench_assets
    ADD COLUMN IF NOT EXISTS staged boolean NOT NULL DEFAULT false;
CREATE INDEX IF NOT EXISTS workbench_assets_staged_job
    ON workbench_assets(job_id) WHERE staged;
CREATE INDEX IF NOT EXISTS media_workbench_job
    ON audio_generation_tasks ((snapshot->>'WorkbenchJobID'))
    WHERE snapshot->>'WorkbenchJobID' IS NOT NULL;
CREATE INDEX IF NOT EXISTS workbench_jobs_unsettled_media
    ON workbench_jobs (updated_at)
    WHERE protocol IN ('ark_audio','ark_video','compatible_video','grok_video')
      AND billing_status IN ('pending','unknown');
