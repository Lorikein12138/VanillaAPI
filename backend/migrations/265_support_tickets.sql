-- Support ticket history, private attachments, per-principal reads and outbox.
CREATE TABLE IF NOT EXISTS support_ticket_categories (
    id BIGSERIAL PRIMARY KEY,
    name varchar(200) NOT NULL,
    description text NOT NULL DEFAULT '',
    enabled boolean NOT NULL DEFAULT true,
    sort_order integer NOT NULL DEFAULT 0,
    default_priority varchar(16) NOT NULL DEFAULT 'normal' CHECK (default_priority IN ('low','normal','high','urgent')),
    default_assignee_id bigint,
    seed_key varchar(50) UNIQUE
);
CREATE INDEX IF NOT EXISTS support_ticket_categories_enabled_sort_order_idx ON support_ticket_categories(enabled, sort_order);
CREATE TABLE IF NOT EXISTS support_tickets (
    id BIGSERIAL PRIMARY KEY,
    number varchar(50) NOT NULL UNIQUE,
    user_id bigint NOT NULL,
    category_id bigint NOT NULL REFERENCES support_ticket_categories(id),
    category_name varchar(200) NOT NULL,
    subject varchar(200) NOT NULL,
    status varchar(20) NOT NULL CHECK (status IN ('pending','in_progress','waiting_user','resolved','closed')),
    priority varchar(16) NOT NULL CHECK (priority IN ('low','normal','high','urgent')),
    assignee_id bigint,
    reference_snapshot jsonb NOT NULL DEFAULT '[]',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    public_updated_at timestamptz NOT NULL DEFAULT now(),
    last_public_reply_at timestamptz,
    waiting_since timestamptz NOT NULL DEFAULT now(),
    first_response_at timestamptz,
    first_resolved_at timestamptz,
    resolved_at timestamptz,
    closed_at timestamptz,
    version bigint NOT NULL DEFAULT 1 CHECK (version>0),
    public_version bigint NOT NULL DEFAULT 1 CHECK (public_version>0),
    last_sequence bigint NOT NULL DEFAULT 0 CHECK (last_sequence>=0),
    last_public_sequence bigint NOT NULL DEFAULT 0 CHECK (last_public_sequence>=0 AND last_public_sequence<=last_sequence),
    attachment_bytes bigint NOT NULL DEFAULT 0 CHECK (attachment_bytes >= 0)
);
CREATE INDEX IF NOT EXISTS support_tickets_user_id_created_at_idx ON support_tickets(user_id, created_at);
CREATE INDEX IF NOT EXISTS support_tickets_status_updated_at_idx ON support_tickets(status, updated_at);
CREATE INDEX IF NOT EXISTS support_tickets_assignee_id_status_idx ON support_tickets(assignee_id, status);
CREATE INDEX IF NOT EXISTS support_tickets_category_id_idx ON support_tickets(category_id);
CREATE INDEX IF NOT EXISTS support_tickets_updated_at_idx ON support_tickets(updated_at);
CREATE INDEX IF NOT EXISTS support_tickets_status_resolved_at_idx ON support_tickets(status, resolved_at);
CREATE TABLE IF NOT EXISTS support_ticket_messages (
    id BIGSERIAL PRIMARY KEY,
    ticket_id bigint NOT NULL REFERENCES support_tickets(id),
    sequence bigint NOT NULL CHECK (sequence>0),
    public_sequence bigint CHECK (public_sequence>0 AND public_sequence<=sequence),
    author_id bigint NOT NULL,
    author_role varchar(16) NOT NULL CHECK (author_role IN ('user','admin','system')),
    author_name varchar(255) NOT NULL,
    actor_scope varchar(200) NOT NULL,
    visibility varchar(16) NOT NULL CHECK (visibility IN ('public','internal')),
    body text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK ((visibility='public')=(public_sequence IS NOT NULL))
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_ticket_messages_public_sequence ON support_ticket_messages(ticket_id,public_sequence);
CREATE UNIQUE INDEX IF NOT EXISTS support_ticket_messages_ticket_id_sequence_idx ON support_ticket_messages(ticket_id, sequence);
CREATE INDEX IF NOT EXISTS support_ticket_messages_ticket_id_visibility_sequence_idx ON support_ticket_messages(ticket_id, visibility, sequence);
CREATE TABLE IF NOT EXISTS support_ticket_attachments (
    id BIGSERIAL PRIMARY KEY,
    message_id bigint NOT NULL REFERENCES support_ticket_messages(id),
    filename varchar(255) NOT NULL,
    mime_type varchar(100) NOT NULL,
    size bigint NOT NULL CHECK (size > 0),
    digest varchar(64) NOT NULL,
    content bytea NOT NULL CHECK (octet_length(content)=size)
);
CREATE INDEX IF NOT EXISTS support_ticket_attachments_message_id_idx ON support_ticket_attachments(message_id);
CREATE TABLE IF NOT EXISTS support_ticket_events (
    id BIGSERIAL PRIMARY KEY,
    ticket_id bigint NOT NULL REFERENCES support_tickets(id),
    actor_id bigint NOT NULL,
    actor_scope varchar(200) NOT NULL,
    actor_name varchar(255) NOT NULL,
    key_id varchar(128) NOT NULL DEFAULT '',
    key_name varchar(255) NOT NULL DEFAULT '',
    event_type varchar(32) NOT NULL,
    label text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS support_ticket_events_ticket_id_created_at_idx ON support_ticket_events(ticket_id, created_at);
CREATE INDEX IF NOT EXISTS support_ticket_events_event_type_created_at_idx ON support_ticket_events(event_type, created_at);
CREATE TABLE IF NOT EXISTS support_ticket_reads (
    id BIGSERIAL PRIMARY KEY,
    ticket_id bigint NOT NULL REFERENCES support_tickets(id),
    actor_scope varchar(200) NOT NULL,
    sequence bigint NOT NULL CHECK (sequence>0),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS support_ticket_reads_ticket_id_actor_scope_idx ON support_ticket_reads(ticket_id, actor_scope);
CREATE TABLE IF NOT EXISTS support_ticket_reply_templates (
    id BIGSERIAL PRIMARY KEY,
    name varchar(200) NOT NULL,
    body text NOT NULL,
    category_id bigint REFERENCES support_ticket_categories(id),
    enabled boolean NOT NULL DEFAULT true,
    sort_order integer NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_ticket_templates_category_enabled_sort ON support_ticket_reply_templates(category_id, enabled, sort_order);
CREATE TABLE IF NOT EXISTS support_ticket_notification_jobs (
    id BIGSERIAL PRIMARY KEY,
    ticket_id bigint NOT NULL REFERENCES support_tickets(id),
    event_id bigint NOT NULL REFERENCES support_ticket_events(id),
    recipient_id bigint NOT NULL,
    notification_type varchar(32) NOT NULL,
    recipient_purpose varchar(16) NOT NULL CHECK (recipient_purpose IN ('owner','assignee')),
    status varchar(16) NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','leased','done','failed')),
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts>=0),
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    lease_token varchar(100) NOT NULL DEFAULT '',
    lease_until timestamptz
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_ticket_jobs_event_recipient_type ON support_ticket_notification_jobs(event_id, recipient_id, notification_type);
CREATE INDEX IF NOT EXISTS idx_ticket_jobs_status_next_attempt ON support_ticket_notification_jobs(status, next_attempt_at);
CREATE TABLE IF NOT EXISTS support_ticket_requests (
    id BIGSERIAL PRIMARY KEY,
    actor_scope varchar(200) NOT NULL,
    operation varchar(40) NOT NULL,
    request_id varchar(128) NOT NULL,
    fingerprint varchar(64) NOT NULL,
    ticket_id bigint NOT NULL REFERENCES support_tickets(id),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_ticket_requests_actor_operation_id ON support_ticket_requests(actor_scope, operation, request_id);
INSERT INTO support_ticket_categories(name,description,sort_order,seed_key) VALUES
    ('API 调用','请提供请求时间、请求 ID、模型、错误码及复现步骤。',1,'api'),
    ('模型与分组','请提供模型、分组及问题现象。',2,'models'),
    ('充值与订单','请提供订单编号、金额和支付情况。',3,'orders'),
    ('账户与安全','请描述账户或密钥异常，请勿提供完整凭据。',4,'account'),
    ('功能建议','请描述建议和使用场景。',5,'feedback'),
    ('其他','请描述问题及所需帮助。',6,'other')
ON CONFLICT (seed_key) DO NOTHING;
