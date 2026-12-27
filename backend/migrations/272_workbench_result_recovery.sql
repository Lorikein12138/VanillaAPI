-- A long render must not consume the retry budget for its final download.
-- A manual recovery can read only an already issued task, never submit it.
ALTER TABLE workbench_jobs
    ADD COLUMN IF NOT EXISTS transfer_attempts integer NOT NULL DEFAULT 0 CHECK (transfer_attempts >= 0),
    ADD COLUMN IF NOT EXISTS recovery_count integer NOT NULL DEFAULT 0 CHECK (recovery_count BETWEEN 0 AND 3);
