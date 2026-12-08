-- Author: Sunil Jain, CyberinQ LLC
-- Migration 0021: Versioned Operation Breakdown (OB) Bulletins with IE summary,
-- RFID/NFC/UHF reader mapping, machinery/manual rollups, and manager/CEO sign-off.
BEGIN;

CREATE TABLE IF NOT EXISTS public.operation_bulletins_v59 (
    id uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id varchar(64) NOT NULL,
    style_code varchar(64) NOT NULL,
    po_number varchar(64) NOT NULL DEFAULT '',
    version_no integer NOT NULL DEFAULT 1 CHECK (version_no >= 1),
    status varchar(24) NOT NULL DEFAULT 'DRAFT'
        CHECK (status IN ('DRAFT', 'MANAGER_REVIEWED', 'APPROVED')),
    buyer varchar(128) NOT NULL DEFAULT '',
    ref_no varchar(64) NOT NULL DEFAULT '',
    size_range varchar(64) NOT NULL DEFAULT '',
    description text NOT NULL DEFAULT '',
    fabric text NOT NULL DEFAULT '',
    shift_minutes integer NOT NULL DEFAULT 480
        CHECK (shift_minutes > 0 AND shift_minutes <= 1440),
    target_efficiency_pct numeric(6,2) NOT NULL DEFAULT 100.00
        CHECK (target_efficiency_pct > 0 AND target_efficiency_pct <= 200),
    planned_target_per_day integer NOT NULL DEFAULT 0
        CHECK (planned_target_per_day >= 0),
    operations jsonb NOT NULL DEFAULT '[]'::jsonb,
    summary jsonb NOT NULL DEFAULT '{}'::jsonb,
    prepared_by varchar(64) NOT NULL DEFAULT '',
    reviewed_by varchar(64) NOT NULL DEFAULT '',
    reviewed_at timestamptz,
    approved_by varchar(64) NOT NULL DEFAULT '',
    approved_at timestamptz,
    approval_note text NOT NULL DEFAULT '',
    approval_digest varchar(64) NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (tenant_id, style_code, po_number, version_no)
);

CREATE INDEX IF NOT EXISTS idx_operation_bulletins_v59_lookup
    ON public.operation_bulletins_v59 (tenant_id, style_code, po_number, version_no DESC);

CREATE INDEX IF NOT EXISTS idx_operation_bulletins_v59_updated
    ON public.operation_bulletins_v59 (tenant_id, updated_at DESC);

ALTER TABLE public.operation_bulletins_v59 ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.operation_bulletins_v59 FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS tenant_iso_operation_bulletins_v59 ON public.operation_bulletins_v59;
CREATE POLICY tenant_iso_operation_bulletins_v59 ON public.operation_bulletins_v59
    USING (tenant_id = current_setting('app.current_tenant_id', true))
    WITH CHECK (tenant_id = current_setting('app.current_tenant_id', true));

GRANT SELECT, INSERT, UPDATE, DELETE ON public.operation_bulletins_v59 TO agiparel_app;

COMMIT;
