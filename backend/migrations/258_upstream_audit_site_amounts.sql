ALTER TABLE upstream_billing_reconciliations
    ADD COLUMN IF NOT EXISTS site_actual_cost NUMERIC(24, 10),
    ADD COLUMN IF NOT EXISTS site_waived_cost NUMERIC(24, 10);
