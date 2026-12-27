-- The workbench never stores a usable token. Each billing identity points to
-- an inactive, soft-deleted FK row. A user key with the same name is unrelated.
CREATE TABLE IF NOT EXISTS workbench_identities (
    user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    group_id bigint NOT NULL,
    api_key_id bigint NOT NULL UNIQUE REFERENCES api_keys(id) ON DELETE CASCADE,
    PRIMARY KEY (user_id, group_id)
);

-- Only the server-side worker sees the protocol, upstream locator and lease.
-- On deletion or expiry the billing and deduplication record survives without
-- any prompt, generated content, private locator or signed quote.
CREATE TABLE IF NOT EXISTS workbench_jobs (
    id uuid PRIMARY KEY,
    user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    api_key_id bigint NOT NULL REFERENCES api_keys(id) ON DELETE CASCADE,
    group_id bigint NOT NULL,
    group_name text NOT NULL,
    kind text NOT NULL CHECK (kind IN ('text','image','audio','video')),
    model text NOT NULL,
    operation text NOT NULL,
    protocol text NOT NULL,
    input jsonb NOT NULL,
    idempotency_key text NOT NULL,
    fingerprint text NOT NULL,
    quote_id text NOT NULL,
    status text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','running','processing','succeeded','failed','cancelled','unknown')),
    output_text text NOT NULL DEFAULT '',
    error_code text NOT NULL DEFAULT '',
    billing_status text NOT NULL DEFAULT 'pending' CHECK (billing_status IN ('pending','settled','not_charged','unknown')),
    reservation_cost numeric(24,10) NOT NULL CHECK (reservation_cost >= 0),
    estimated_cost numeric(24,10) NOT NULL CHECK (estimated_cost >= 0),
    actual_cost numeric(24,10) CHECK (actual_cost >= 0),
    billing_request_id text,
    favorite boolean NOT NULL DEFAULT false,
    upstream_id text NOT NULL DEFAULT '',
    lease_id uuid,
    lease_until timestamptz,
    dispatch_at timestamptz,
    next_poll_at timestamptz NOT NULL DEFAULT NOW(),
    poll_count integer NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT NOW(),
    updated_at timestamptz NOT NULL DEFAULT NOW(),
    expires_at timestamptz NOT NULL DEFAULT NOW() + INTERVAL '30 days',
    deleted_at timestamptz,
    UNIQUE (user_id, idempotency_key),
    UNIQUE (api_key_id, billing_request_id),
    UNIQUE (user_id, id)
);
CREATE INDEX IF NOT EXISTS workbench_jobs_owner ON workbench_jobs (user_id, created_at DESC, id DESC) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS workbench_jobs_ready ON workbench_jobs (next_poll_at, created_at) WHERE status IN ('queued','processing');
CREATE INDEX IF NOT EXISTS workbench_jobs_running ON workbench_jobs (lease_until) WHERE status = 'running';
CREATE INDEX IF NOT EXISTS workbench_jobs_expiry ON workbench_jobs (expires_at) WHERE deleted_at IS NULL;

-- Bytea keeps private media, ownership, quotas and job completion atomic on
-- single and replicated application deployments. No public static file path.
CREATE TABLE IF NOT EXISTS workbench_assets (
    id uuid PRIMARY KEY,
    user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    job_id uuid,
    kind text NOT NULL CHECK (kind IN ('image','audio','video')),
    name text NOT NULL,
    mime text NOT NULL,
    size bigint NOT NULL CHECK (size > 0 AND size <= 52428800),
    content bytea NOT NULL CHECK (octet_length(content) = size),
    created_at timestamptz NOT NULL DEFAULT NOW(),
    expires_at timestamptz NOT NULL DEFAULT NOW() + INTERVAL '30 days',
    FOREIGN KEY (user_id, job_id) REFERENCES workbench_jobs (user_id, id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS workbench_assets_owner ON workbench_assets (user_id, created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS workbench_assets_job ON workbench_assets (job_id) WHERE job_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS workbench_assets_expiry ON workbench_assets (expires_at);

CREATE TABLE IF NOT EXISTS workbench_drafts (
    user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind text NOT NULL,
    revision bigint NOT NULL CHECK (revision > 0),
    data jsonb NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, kind)
);
CREATE INDEX IF NOT EXISTS workbench_drafts_expiry ON workbench_drafts (updated_at);
