ALTER TABLE groups
    ADD COLUMN IF NOT EXISTS model_plaza_original_price_source VARCHAR(7) NOT NULL DEFAULT 'channel'
        CHECK (model_plaza_original_price_source IN ('channel', 'catalog'));
