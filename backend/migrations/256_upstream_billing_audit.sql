-- 上游扣费异常台账与上游对账结果。
--
-- upstream_billing_anomalies：网关未向下游扣费、但上游很可能已计量的请求（流在客户端收到内容前中断、
-- 上游原因导致流不完整、上游流内错误事件等），供管理员向上游供应商核对 / 申诉。
-- upstream_billing_reconciliations：按账号 + 自然日，比对上游 /v1/usage 报告的用量费用与本地记录。

CREATE TABLE IF NOT EXISTS upstream_billing_anomalies (
    id BIGSERIAL PRIMARY KEY,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    account_id BIGINT NOT NULL,
    user_id BIGINT,
    api_key_id BIGINT,
    group_id BIGINT,
    usage_log_id BIGINT,
    request_id VARCHAR(128),
    upstream_request_id VARCHAR(128),
    model VARCHAR(128),
    kind VARCHAR(48) NOT NULL,
    detail TEXT,
    input_tokens BIGINT NOT NULL DEFAULT 0,
    output_tokens BIGINT NOT NULL DEFAULT 0,
    cache_creation_tokens BIGINT NOT NULL DEFAULT 0,
    cache_read_tokens BIGINT NOT NULL DEFAULT 0,
    -- 按本地价格表估算的上游标准成本（未乘上游倍率）；无法估算时为 NULL。
    estimated_upstream_cost NUMERIC(20,10),
    -- 本应向下游收取、实际免扣的金额（已含下游倍率）。
    waived_downstream_cost NUMERIC(20,10) NOT NULL DEFAULT 0,
    status VARCHAR(16) NOT NULL DEFAULT 'open',
    note TEXT,
    resolved_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_upstream_billing_anomalies_account_created
    ON upstream_billing_anomalies (account_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_upstream_billing_anomalies_created
    ON upstream_billing_anomalies (created_at DESC);
CREATE INDEX IF NOT EXISTS idx_upstream_billing_anomalies_request
    ON upstream_billing_anomalies (request_id);

CREATE TABLE IF NOT EXISTS upstream_billing_reconciliations (
    account_id BIGINT NOT NULL,
    usage_date DATE NOT NULL,
    upstream_requests BIGINT NOT NULL DEFAULT 0,
    upstream_cost NUMERIC(20,10) NOT NULL DEFAULT 0,
    upstream_actual_cost NUMERIC(20,10) NOT NULL DEFAULT 0,
    upstream_balance NUMERIC(20,10),
    local_requests BIGINT NOT NULL DEFAULT 0,
    local_cost NUMERIC(20,10) NOT NULL DEFAULT 0,
    local_waived_requests BIGINT NOT NULL DEFAULT 0,
    local_waived_cost NUMERIC(20,10) NOT NULL DEFAULT 0,
    anomaly_requests BIGINT NOT NULL DEFAULT 0,
    expected_rate NUMERIC(10,4),
    observed_rate NUMERIC(10,4),
    status VARCHAR(24) NOT NULL,
    message TEXT,
    checked_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (account_id, usage_date)
);

CREATE INDEX IF NOT EXISTS idx_upstream_billing_reconciliations_date
    ON upstream_billing_reconciliations (usage_date DESC);
