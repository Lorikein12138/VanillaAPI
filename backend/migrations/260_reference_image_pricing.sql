ALTER TABLE channel_model_pricing
    ADD COLUMN IF NOT EXISTS free_reference_images integer CHECK (free_reference_images >= 0),
    ADD COLUMN IF NOT EXISTS excess_image_price numeric(20,10) CHECK (excess_image_price >= 0);

ALTER TABLE usage_logs
    ADD COLUMN IF NOT EXISTS reference_image_count integer CHECK (reference_image_count >= 0),
    ADD COLUMN IF NOT EXISTS reference_image_cost numeric(20,10) NOT NULL DEFAULT 0 CHECK (reference_image_cost >= 0);
