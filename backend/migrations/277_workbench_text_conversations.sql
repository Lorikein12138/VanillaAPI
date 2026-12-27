-- Text belongs to a private thread. A successful job is the only copy of a
-- turn and keeps its original billing receipt when the thread is removed.
CREATE TABLE IF NOT EXISTS workbench_conversations (
    user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    id uuid NOT NULL,
    title text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 80),
    revision bigint NOT NULL CHECK (revision > 0),
    favorite boolean NOT NULL DEFAULT false,
    last_active_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    PRIMARY KEY (user_id, id)
);
CREATE INDEX IF NOT EXISTS workbench_conversations_recent
    ON workbench_conversations(user_id, last_active_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS workbench_conversations_expiry ON workbench_conversations(expires_at);

ALTER TABLE workbench_jobs
    ADD COLUMN IF NOT EXISTS retiring_conversation_id uuid,
    ADD COLUMN IF NOT EXISTS conversation_id uuid,
    ADD COLUMN IF NOT EXISTS conversation_turn bigint;
ALTER TABLE workbench_jobs
    ADD CONSTRAINT workbench_conversation_owner FOREIGN KEY (user_id, conversation_id)
        REFERENCES workbench_conversations(user_id, id) DEFERRABLE INITIALLY DEFERRED,
    ADD CONSTRAINT workbench_conversation_text CHECK (conversation_id IS NULL OR kind='text'),
    ADD CONSTRAINT workbench_conversation_valid_turn CHECK (conversation_turn IS NULL OR
        (conversation_id IS NOT NULL AND conversation_turn > 0 AND status='succeeded' AND billing_status='settled'));

-- Build indexes before touching old rows. Updating a deferred owner FK
-- queues trigger events that would block CREATE INDEX in this transaction.
CREATE UNIQUE INDEX IF NOT EXISTS workbench_turn_number
    ON workbench_jobs(user_id, conversation_id, conversation_turn) WHERE conversation_turn IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS workbench_turn_active
    ON workbench_jobs(user_id, conversation_id) WHERE conversation_id IS NOT NULL
      AND status IN ('queued','running','processing') AND deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS workbench_turn_members
    ON workbench_jobs(user_id, conversation_id) WHERE conversation_id IS NOT NULL;

-- The previous schema has no thread identity. Preserve each unexpired answer
-- with its original prefix. Never match histories by comparing user text.
INSERT INTO workbench_conversations(user_id,id,title,revision,favorite,last_active_at,expires_at)
SELECT user_id,id,COALESCE(NULLIF(left(btrim(regexp_replace(input->>'prompt','[[:space:]]+',' ','g')),48),''),'Chat'),
       1,favorite,COALESCE(completed_at,updated_at),expires_at
  FROM workbench_jobs
 WHERE kind='text' AND conversation_id IS NULL AND status='succeeded' AND billing_status='settled'
   AND deleted_at IS NULL AND expires_at>NOW()
ON CONFLICT (user_id,id) DO NOTHING;

UPDATE workbench_jobs j SET conversation_id=c.id,conversation_turn=1
  FROM workbench_conversations c
 WHERE j.user_id=c.user_id AND j.id=c.id AND j.conversation_id IS NULL AND j.deleted_at IS NULL;

-- Drafts retain only editable inputs, never copies of previous answers.
UPDATE workbench_drafts SET data=data-'messages'-'conversation_id'-'conversation_revision'
 WHERE kind='text' AND (data ? 'messages' OR data ? 'conversation_id' OR data ? 'conversation_revision');
