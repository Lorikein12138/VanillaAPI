-- Display metadata only. Existing prices inherit the site currency.
ALTER TABLE channel_model_pricing
    ADD COLUMN IF NOT EXISTS original_currency VARCHAR(3) NOT NULL DEFAULT ''
    CHECK (original_currency IN ('', 'USD', 'CNY'));
