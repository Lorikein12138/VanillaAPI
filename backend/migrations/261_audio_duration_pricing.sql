ALTER TABLE channel_model_pricing
    ADD COLUMN IF NOT EXISTS audio_second_price numeric(20,10) CHECK (audio_second_price >= 0),
    ADD COLUMN IF NOT EXISTS audio_reference_video_second_price numeric(20,10) CHECK (audio_reference_video_second_price >= 0);
ALTER TABLE usage_logs
    ADD COLUMN IF NOT EXISTS audio_duration_ms bigint CHECK (audio_duration_ms > 0),
    ADD COLUMN IF NOT EXISTS audio_reference_video boolean;
ALTER TABLE channel_account_stats_model_pricing
    ADD COLUMN IF NOT EXISTS audio_second_price numeric(20,10) CHECK (audio_second_price >= 0),
    ADD COLUMN IF NOT EXISTS audio_reference_video_second_price numeric(20,10) CHECK (audio_reference_video_second_price >= 0);
