-- max_uses = 0 保留原有单次兑换逻辑；正数表示自定义余额码的总领取上限。
ALTER TABLE redeem_codes
    ADD COLUMN IF NOT EXISTS max_uses INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS used_count INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS internal_credit BOOLEAN NOT NULL DEFAULT FALSE,
    ADD CONSTRAINT redeem_codes_shared_balance_check CHECK (
        (max_uses = 0 AND used_count = 0) OR
        (max_uses BETWEEN 1 AND 100000 AND used_count BETWEEN 0 AND max_uses
         AND type = 'balance' AND value > 0 AND used_by IS NULL AND NOT internal_credit)
    );

-- 内部流水继续用于支付幂等和后台账务核对。原有随机余额码按订单实际关联识别。
UPDATE redeem_codes AS r SET internal_credit = TRUE
 WHERE NOT r.internal_credit
   AND (r.type IN ('admin_balance', 'admin_concurrency')
        OR (r.type = 'balance' AND EXISTS (
            SELECT 1 FROM payment_orders AS o
             WHERE o.recharge_code <> '' AND o.recharge_code = r.code
        )));

CREATE TABLE IF NOT EXISTS redeem_code_usages (
    id BIGSERIAL PRIMARY KEY,
    redeem_code_id BIGINT NOT NULL REFERENCES redeem_codes(id),
    user_id BIGINT NOT NULL REFERENCES users(id),
    value DECIMAL(20,8) NOT NULL CHECK (value > 0),
    used_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (redeem_code_id, user_id)
);
CREATE INDEX IF NOT EXISTS redeemcodeusage_user_id_used_at ON redeem_code_usages (user_id, used_at);
CREATE INDEX IF NOT EXISTS redeemcodeusage_redeem_code_id_used_at_id ON redeem_code_usages (redeem_code_id, used_at, id);
