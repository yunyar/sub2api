-- 上游对账按「上游地址 + key」合并本地账号；记录我方已发出、未拿到用量就结束的请求数。
ALTER TABLE upstream_billing_reconciliations
    ADD COLUMN IF NOT EXISTS member_account_ids BIGINT[] NOT NULL DEFAULT '{}',
    ADD COLUMN IF NOT EXISTS cut_requests BIGINT NOT NULL DEFAULT 0;

CREATE INDEX IF NOT EXISTS idx_upstream_billing_anomalies_kind_created
    ON upstream_billing_anomalies (kind, created_at DESC);
