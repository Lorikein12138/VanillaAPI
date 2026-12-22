-- Reuse the media task worker, leases and terminal-release transaction.
-- An unbound pending video represents a possible POST, never a retry job.
ALTER TABLE audio_generation_tasks
    ADD COLUMN IF NOT EXISTS video_protocol TEXT,
    ADD COLUMN IF NOT EXISTS video_id VARCHAR(128),
    ALTER COLUMN duration_ms DROP NOT NULL;

-- NULL duration is reserved for videos. The legacy audio duration constraint
-- continues to apply unchanged to every audio row.
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint
        WHERE conrelid = 'audio_generation_tasks'::regclass
          AND conname = 'media_task_kind_check') THEN
        ALTER TABLE audio_generation_tasks ADD CONSTRAINT media_task_kind_check CHECK (
            (video_protocol IS NULL AND video_id IS NULL AND duration_ms IS NOT NULL)
            OR (video_protocol IS NOT NULL AND duration_ms IS NULL AND upstream_id IS NULL
                AND snapshot->'Video'->>'Protocol' IS NOT DISTINCT FROM video_protocol)
        );
    END IF;
END $$;

CREATE UNIQUE INDEX IF NOT EXISTS media_video_public_identity_idx
    ON audio_generation_tasks(video_protocol, video_id) WHERE video_id IS NOT NULL;
