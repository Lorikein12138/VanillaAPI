-- video_id remains the client-facing ID. Scope it to the authenticated owner.
-- Only the first collision on another account needs a new public alias.
ALTER TABLE audio_generation_tasks ADD COLUMN IF NOT EXISTS video_upstream_id VARCHAR(128);
UPDATE audio_generation_tasks SET video_upstream_id=video_id
 WHERE video_id IS NOT NULL AND video_upstream_id IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS media_video_owner_idx
    ON audio_generation_tasks(video_protocol,video_id,user_id,api_key_id,group_id)
    WHERE video_id IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS media_video_source_idx
    ON audio_generation_tasks(video_protocol,account_id,video_upstream_id)
    WHERE video_upstream_id IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS media_video_ref_idx
    ON audio_generation_tasks((snapshot->>'ReconciliationID'))
    WHERE video_protocol IS NOT NULL;
DROP INDEX IF EXISTS media_video_public_identity_idx;

ALTER TABLE usage_dashboard_hourly ADD COLUMN IF NOT EXISTS account_cost_unknown_count BIGINT NOT NULL DEFAULT 0;
ALTER TABLE usage_dashboard_daily ADD COLUMN IF NOT EXISTS account_cost_unknown_count BIGINT NOT NULL DEFAULT 0;
