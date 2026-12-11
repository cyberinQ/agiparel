-- Author: Sunil Jain, CyberinQ LLC
-- Migration 0027: Module 01 Operator/Checker Capabilities, Machine Efficiency/Shared/Repair Attributes,
-- Spare Parts Master, and In-Line QC Validation & Escalation Log (v66).

BEGIN;

-- 1. Extend public.workers with Operator/Checker profile, HRMS leave/OT, availability & QC zone attributes
ALTER TABLE public.workers
    ADD COLUMN IF NOT EXISTS role varchar(40) NOT NULL DEFAULT 'OPERATOR',
    ADD COLUMN IF NOT EXISTS unit_code varchar(64) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS date_of_joining date,
    ADD COLUMN IF NOT EXISTS default_efficiency_pct numeric(6,2) NOT NULL DEFAULT 100.00,
    ADD COLUMN IF NOT EXISTS cl_balance numeric(6,2) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS pl_balance numeric(6,2) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS sl_balance numeric(6,2) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS absent_days integer NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS overtime_hours numeric(8,2) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS unavailable_windows jsonb NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS check_zones jsonb NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS dhu_alert_threshold numeric(6,2) NOT NULL DEFAULT 3.00,
    ADD COLUMN IF NOT EXISTS escalate_to varchar(120) NOT NULL DEFAULT 'Line Supervisor',
    ADD COLUMN IF NOT EXISTS how_to_check_notes text NOT NULL DEFAULT '';

-- 2. Operator & Checker multi-operation capability & cumulative performance matrix
CREATE TABLE IF NOT EXISTS public.worker_operation_capabilities_v66 (
    id                  uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id           varchar(64) NOT NULL,
    worker_id           varchar(64) NOT NULL,
    operation_name      varchar(180) NOT NULL,
    operation_id        varchar(64) NOT NULL DEFAULT '',
    machine_type        varchar(64) NOT NULL DEFAULT 'SNLS',
    time_spent_minutes  numeric(12,2) NOT NULL DEFAULT 0 CHECK (time_spent_minutes >= 0),
    efficiency_pct      numeric(6,2) NOT NULL DEFAULT 100.00 CHECK (efficiency_pct >= 10 AND efficiency_pct <= 200),
    dhu                 numeric(6,2) NOT NULL DEFAULT 0.00 CHECK (dhu >= 0 AND dhu <= 100),
    score               numeric(6,2) NOT NULL DEFAULT 100.00 CHECK (score >= 0 AND score <= 100),
    updated_at          timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (tenant_id, worker_id, operation_name)
);

CREATE INDEX IF NOT EXISTS idx_worker_op_caps_v66_tenant_worker
    ON public.worker_operation_capabilities_v66 (tenant_id, worker_id);

-- 3. Extend public.machine_roster with individual Machine Efficiency %, Shared Multi-Line, Repair Crew & Availability
ALTER TABLE public.machine_roster
    ADD COLUMN IF NOT EXISTS efficiency_pct numeric(6,2) NOT NULL DEFAULT 100.00,
    ADD COLUMN IF NOT EXISTS breakdown_minutes numeric(12,2) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS minor_repair_minutes numeric(12,2) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS maintenance_minutes numeric(12,2) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS is_shared_resource boolean NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS shared_heads integer NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS shared_lines_served integer NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS mechanics_required integer NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS needs_helper_for_repair boolean NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS requires_spare_parts boolean NOT NULL DEFAULT true,
    ADD COLUMN IF NOT EXISTS repair_notes text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS unavailable_windows jsonb NOT NULL DEFAULT '[]'::jsonb;

-- 4. Machine Spare Parts Catalog (supports Mechanic "Need Machine Spare Parts" workflow)
CREATE TABLE IF NOT EXISTS public.machine_spare_parts_v66 (
    id                        uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id                 varchar(64) NOT NULL,
    part_code                 varchar(64) NOT NULL,
    part_name                 varchar(160) NOT NULL,
    compatible_machine_types  jsonb NOT NULL DEFAULT '["ALL"]'::jsonb,
    compatible_machine_ids    jsonb NOT NULL DEFAULT '[]'::jsonb,
    on_hand_qty               integer NOT NULL DEFAULT 0 CHECK (on_hand_qty >= 0),
    reorder_point             integer NOT NULL DEFAULT 5 CHECK (reorder_point >= 0),
    unit_cost                 numeric(12,4) NOT NULL DEFAULT 0 CHECK (unit_cost >= 0),
    notes                     text NOT NULL DEFAULT '',
    updated_at                timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (tenant_id, part_code)
);

CREATE INDEX IF NOT EXISTS idx_machine_spare_parts_v66_tenant
    ON public.machine_spare_parts_v66 (tenant_id, part_code);

-- 5. In-Line QC Manual Validation, Defect Attribution & Supervisor Escalation Log
CREATE TABLE IF NOT EXISTS public.qc_escalations_v66 (
    id                      uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id               varchar(64) NOT NULL,
    bulletin_id             uuid,
    style_code              varchar(64) NOT NULL DEFAULT '',
    po_number               varchar(64) NOT NULL DEFAULT '',
    line_id                 varchar(64) NOT NULL DEFAULT '',
    checker_worker_id       varchar(64) NOT NULL DEFAULT '',
    checker_name            varchar(160) NOT NULL DEFAULT '',
    checkpoint_op_id        varchar(64) NOT NULL DEFAULT '',
    attributed_op_id        varchar(64) NOT NULL DEFAULT '',
    attributed_op_name      varchar(180) NOT NULL DEFAULT '',
    attributed_operator_id  varchar(64) NOT NULL DEFAULT '',
    attributed_machine_id   varchar(64) NOT NULL DEFAULT '',
    status                  varchar(32) NOT NULL DEFAULT 'OPEN' CHECK (status IN ('OPEN','ESCALATED','ATTENDED','RESOLVED')),
    defect_type             varchar(120) NOT NULL DEFAULT '',
    defect_count            integer NOT NULL DEFAULT 1 CHECK (defect_count >= 0),
    checked_count           integer NOT NULL DEFAULT 1 CHECK (checked_count >= 1),
    escalate_to             varchar(120) NOT NULL DEFAULT 'Line Supervisor',
    notes                   text NOT NULL DEFAULT '',
    created_by              varchar(128) NOT NULL DEFAULT 'checker',
    created_at              timestamptz NOT NULL DEFAULT clock_timestamp(),
    resolved_at             timestamptz
);

CREATE INDEX IF NOT EXISTS idx_qc_escalations_v66_tenant_status
    ON public.qc_escalations_v66 (tenant_id, status, created_at DESC);

-- Enable & force RLS and grant to agiparel_app
DO $$
DECLARE
    tbl text;
BEGIN
    FOREACH tbl IN ARRAY ARRAY[
        'worker_operation_capabilities_v66',
        'machine_spare_parts_v66',
        'qc_escalations_v66'
    ] LOOP
        EXECUTE format('ALTER TABLE public.%I ENABLE ROW LEVEL SECURITY', tbl);
        EXECUTE format('ALTER TABLE public.%I FORCE ROW LEVEL SECURITY', tbl);
        EXECUTE format('DROP POLICY IF EXISTS tenant_iso_%I ON public.%I', tbl, tbl);
        EXECUTE format('CREATE POLICY tenant_iso_%I ON public.%I USING (tenant_id = current_setting(''app.current_tenant_id'', true)) WITH CHECK (tenant_id = current_setting(''app.current_tenant_id'', true))', tbl, tbl);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON public.%I TO agiparel_app', tbl);
    END LOOP;
END $$;

COMMIT;
