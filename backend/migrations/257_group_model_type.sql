ALTER TABLE groups
    ADD COLUMN IF NOT EXISTS model_type VARCHAR(20) NOT NULL DEFAULT 'text'
        CONSTRAINT groups_model_type_check CHECK (model_type IN ('text', 'image', 'audio', 'video'));
