ALTER TABLE channel_model_pricing
    ADD COLUMN IF NOT EXISTS video_request_price_tiers JSONB NOT NULL DEFAULT '[]'::jsonb;

ALTER TABLE channel_account_stats_model_pricing
    ADD COLUMN IF NOT EXISTS video_request_price_tiers JSONB NOT NULL DEFAULT '[]'::jsonb;
