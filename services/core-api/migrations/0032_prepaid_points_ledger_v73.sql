-- Author: Sunil Jain, CyberinQ LLC
-- Migration 0032: Prepaid Points Ledger v73 (replaces recursive gainshare baselines).
-- Tenants purchase prepaid points upfront, consume idempotently per PACKAGED_GARMENT
-- or RFID_SCAN_EVENT, alert on low balance, and enforce commercial-boundary gates with
-- a configurable grace buffer so active sewing lines never halt mid-shift.

BEGIN;

CREATE TABLE IF NOT EXISTS public.billing_point_accounts_v73 (
    id                    uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id             varchar(64) NOT NULL,
    factory_id            varchar(64) NOT NULL DEFAULT 'FAC-01',
    balance_points        bigint NOT NULL DEFAULT 0,
    low_alert_threshold   bigint NOT NULL DEFAULT 5000 CHECK (low_alert_threshold >= 0),
    grace_points          bigint NOT NULL DEFAULT 1000 CHECK (grace_points >= 0),
    auto_recharge_enabled boolean NOT NULL DEFAULT false,
    recharge_pack_points  bigint NOT NULL DEFAULT 50000 CHECK (recharge_pack_points > 0),
    per_garment_points    integer NOT NULL DEFAULT 1 CHECK (per_garment_points >= 0),
    per_rfid_scan_points  integer NOT NULL DEFAULT 0 CHECK (per_rfid_scan_points >= 0),
    status                varchar(24) NOT NULL DEFAULT 'ACTIVE'
        CHECK (status IN ('ACTIVE', 'LOW_BALANCE', 'GRACE_ACTIVE', 'SUSPENDED')),
    updated_at            timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (tenant_id, factory_id)
);

CREATE TABLE IF NOT EXISTS public.billing_point_ledger_v73 (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id       varchar(64) NOT NULL,
    factory_id      varchar(64) NOT NULL DEFAULT 'FAC-01',
    idempotency_key varchar(160) NOT NULL,
    event_type      varchar(40) NOT NULL
        CHECK (event_type IN (
            'TOPUP_VOUCHER',
            'TOPUP_ADMIN',
            'CONSUME_PACKAGED_GARMENT',
            'CONSUME_RFID_SCAN',
            'ADJUSTMENT'
        )),
    delta_points    bigint NOT NULL,
    balance_after   bigint NOT NULL,
    ref_type        varchar(48) NOT NULL DEFAULT '',
    ref_id          varchar(128) NOT NULL DEFAULT '',
    actor_id        varchar(128) NOT NULL DEFAULT '',
    created_at      timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (tenant_id, idempotency_key)
);

CREATE INDEX IF NOT EXISTS idx_billing_point_ledger_v73_tenant_time
    ON public.billing_point_ledger_v73 (tenant_id, factory_id, created_at DESC);

CREATE TABLE IF NOT EXISTS public.billing_redeemed_vouchers_v73 (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id     varchar(64) NOT NULL,
    factory_id    varchar(64) NOT NULL,
    nonce         varchar(128) NOT NULL,
    credits       bigint NOT NULL CHECK (credits > 0),
    redeemed_by   varchar(128) NOT NULL DEFAULT '',
    redeemed_at   timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (tenant_id, nonce)
);

CREATE TABLE IF NOT EXISTS public.billing_point_alerts_v73 (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id       varchar(64) NOT NULL,
    factory_id      varchar(64) NOT NULL DEFAULT 'FAC-01',
    alert_type      varchar(32) NOT NULL
        CHECK (alert_type IN ('LOW_BALANCE', 'GRACE_ACTIVE', 'EXHAUSTED', 'RECHARGED')),
    balance_points  bigint NOT NULL,
    threshold       bigint NOT NULL,
    acknowledged_at timestamptz,
    created_at      timestamptz NOT NULL DEFAULT clock_timestamp()
);

-- Enforce tenant-scoped RLS across all v73 billing tables.
DO $$
DECLARE tbl text;
BEGIN
    FOREACH tbl IN ARRAY ARRAY[
        'billing_point_accounts_v73',
        'billing_point_ledger_v73',
        'billing_redeemed_vouchers_v73',
        'billing_point_alerts_v73'
    ] LOOP
        EXECUTE format('ALTER TABLE public.%I ENABLE ROW LEVEL SECURITY', tbl);
        EXECUTE format('ALTER TABLE public.%I FORCE ROW LEVEL SECURITY', tbl);
        EXECUTE format('DROP POLICY IF EXISTS %I_tenant_iso ON public.%I', tbl, tbl);
        EXECUTE format(
            'CREATE POLICY %I_tenant_iso ON public.%I USING (tenant_id = current_setting(''app.current_tenant_id'', true)) WITH CHECK (tenant_id = current_setting(''app.current_tenant_id'', true))',
            tbl, tbl
        );
    END LOOP;
END $$;

COMMIT;
