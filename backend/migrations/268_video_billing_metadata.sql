-- NULL preserves the distinction between historical estimates and explicitly unknown costs.
ALTER TABLE usage_logs
    ADD COLUMN IF NOT EXISTS video_request_resolution varchar(24),
    ADD COLUMN IF NOT EXISTS video_request_duration_seconds integer,
    ADD COLUMN IF NOT EXISTS video_pricing_unit varchar(24),
    ADD COLUMN IF NOT EXISTS video_actual_resolution varchar(24),
    ADD COLUMN IF NOT EXISTS video_actual_duration_seconds integer,
    ADD COLUMN IF NOT EXISTS account_stats_cost_unknown boolean,
    ADD COLUMN IF NOT EXISTS video_profit_deviation boolean;
