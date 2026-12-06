ALTER TABLE usage_logs
    ADD COLUMN IF NOT EXISTS client_disconnected BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS delivered_output_tokens INTEGER,
    ADD COLUMN IF NOT EXISTS stream_billing_waive_reason TEXT;
