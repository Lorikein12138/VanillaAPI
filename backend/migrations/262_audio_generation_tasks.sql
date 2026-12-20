-- The immutable snapshot contains only billing data. Upstream credentials and
-- generated URLs are deliberately excluded. Terminal rows retain ownership and
-- protect against replay after the Redis session expires.
CREATE TABLE IF NOT EXISTS audio_generation_tasks (
    task_id VARCHAR(255) PRIMARY KEY,
    upstream_id VARCHAR(128),
    user_id BIGINT NOT NULL,
    api_key_id BIGINT NOT NULL,
    group_id BIGINT NOT NULL,
    account_id BIGINT NOT NULL,
    snapshot JSONB NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('pending','ready','settled','failed')),
    duration_ms BIGINT NOT NULL DEFAULT 0,
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    released_at TIMESTAMPTZ,
    CHECK ((state IN ('pending','failed') AND duration_ms = 0) OR
           (state IN ('ready','settled') AND duration_ms BETWEEN 1 AND 2160000)),
    CHECK (released_at IS NULL OR state IN ('settled','failed'))
);

-- Synchronous settlements have no upstream task lookup. Async retries compete
-- on the frozen account and owner identity, and reuse the winning public ID.
CREATE UNIQUE INDEX IF NOT EXISTS audio_generation_tasks_upstream_identity_idx
    ON audio_generation_tasks (account_id, user_id, api_key_id, group_id, upstream_id)
    WHERE upstream_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS audio_generation_tasks_due_idx
    ON audio_generation_tasks (next_attempt_at) WHERE released_at IS NULL;
