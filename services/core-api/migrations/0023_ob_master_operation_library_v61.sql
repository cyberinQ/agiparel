-- Author: Sunil Jain, CyberinQ LLC
-- Migration 0023: Generic Multi-Garment Master Operation Library (v61)
-- Tenant-owned GSD/IE master operation catalog with garment families, mutually-exclusive
-- construction feature slots, dynamic BOM/size frequency sources, and RFID stage roles.
BEGIN;

CREATE TABLE IF NOT EXISTS public.ob_master_operations_v61 (
    id uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id varchar(64) NOT NULL,
    op_code varchar(40) NOT NULL,
    op_name text NOT NULL,
    garment_families text[] NOT NULL DEFAULT ARRAY['ALL']::text[],
    section_name varchar(64) NOT NULL DEFAULT 'Assembly',
    section_stage integer NOT NULL DEFAULT 30,
    feature_slot varchar(64) NOT NULL DEFAULT '',
    feature_value varchar(64) NOT NULL DEFAULT '',
    required_tags text[] NOT NULL DEFAULT ARRAY[]::text[],
    excluded_tags text[] NOT NULL DEFAULT ARRAY[]::text[],
    machine_type varchar(40) NOT NULL DEFAULT 'SNLS',
    skill_grade varchar(8) NOT NULL DEFAULT 'B' CHECK (skill_grade IN ('A','B','C')),
    base_sam numeric(8,3) NOT NULL DEFAULT 0.500 CHECK (base_sam >= 0),
    freq_source varchar(32) NOT NULL DEFAULT 'FIXED',
    default_freq integer NOT NULL DEFAULT 1 CHECK (default_freq >= 1),
    sam_scales_with_freq boolean NOT NULL DEFAULT false,
    rfid_role varchar(24) NOT NULL DEFAULT 'SINGLE_PC'
        CHECK (rfid_role IN ('BUNDLE','MERGE','SINGLE_PC','QC_GATE')),
    notes text NOT NULL DEFAULT '',
    active boolean NOT NULL DEFAULT true,
    updated_by varchar(64) NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (tenant_id, op_code)
);

CREATE INDEX IF NOT EXISTS idx_ob_master_ops_v61_tenant_active
    ON public.ob_master_operations_v61 (tenant_id, active, section_stage, op_code);

ALTER TABLE public.ob_master_operations_v61 ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.ob_master_operations_v61 FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS tenant_iso_ob_master_ops_v61 ON public.ob_master_operations_v61;
CREATE POLICY tenant_iso_ob_master_ops_v61 ON public.ob_master_operations_v61
    USING (tenant_id = current_setting('app.current_tenant_id', true))
    WITH CHECK (tenant_id = current_setting('app.current_tenant_id', true));

GRANT SELECT, INSERT, UPDATE, DELETE ON public.ob_master_operations_v61 TO agiparel_app;

COMMIT;
