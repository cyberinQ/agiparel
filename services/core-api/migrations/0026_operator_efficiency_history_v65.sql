-- Author: Sunil Jain, CyberinQ LLC
-- Migration 0026: Operator Historical Efficiency Engine (v65)
-- Every new operator starts at 100.0% efficiency and modulates smoothly per operation
-- and overall as completed shift/batch output accumulates.

BEGIN;

CREATE TABLE IF NOT EXISTS public.operator_efficiency_history_v65 (
    id                  uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id           varchar(64) NOT NULL,
    worker_id           varchar(64) NOT NULL,
    employee_code       varchar(64) NOT NULL DEFAULT '',
    operator_name       varchar(160) NOT NULL DEFAULT '',
    operation_id        varchar(64) NOT NULL DEFAULT 'ALL',
    machine_type        varchar(64) NOT NULL DEFAULT '',
    shift_date          date NOT NULL DEFAULT CURRENT_DATE,
    sam_minutes         numeric(10,4) NOT NULL DEFAULT 0 CHECK (sam_minutes >= 0),
    pieces_completed    integer NOT NULL DEFAULT 0 CHECK (pieces_completed >= 0),
    minutes_worked      numeric(10,2) NOT NULL DEFAULT 480 CHECK (minutes_worked > 0),
    earned_minutes      numeric(12,4) NOT NULL DEFAULT 0 CHECK (earned_minutes >= 0),
    shift_eff_pct       numeric(6,2) NOT NULL DEFAULT 100.00 CHECK (shift_eff_pct >= 1 AND shift_eff_pct <= 250),
    source              varchar(32) NOT NULL DEFAULT 'SHIFT_LOG' CHECK (source IN ('SHIFT_LOG','RFID_SCAN','SUPERVISOR_ENTRY','BASELINE')),
    notes               text NOT NULL DEFAULT '',
    recorded_by         varchar(128) NOT NULL DEFAULT 'system',
    created_at          timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS idx_op_eff_hist_tenant_worker
    ON public.operator_efficiency_history_v65 (tenant_id, worker_id, operation_id, shift_date DESC);

CREATE TABLE IF NOT EXISTS public.operator_efficiency_summary_v65 (
    id                  uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id           varchar(64) NOT NULL,
    worker_id           varchar(64) NOT NULL,
    employee_code       varchar(64) NOT NULL DEFAULT '',
    operator_name       varchar(160) NOT NULL DEFAULT '',
    operation_key       varchar(64) NOT NULL DEFAULT 'ALL',
    machine_type        varchar(64) NOT NULL DEFAULT '',
    sample_count        integer NOT NULL DEFAULT 0 CHECK (sample_count >= 0),
    total_pieces        bigint NOT NULL DEFAULT 0 CHECK (total_pieces >= 0),
    total_earned_min    numeric(14,4) NOT NULL DEFAULT 0,
    total_worked_min    numeric(14,2) NOT NULL DEFAULT 0,
    current_eff_pct     numeric(6,2) NOT NULL DEFAULT 100.00 CHECK (current_eff_pct >= 10 AND current_eff_pct <= 200),
    last_shift_eff_pct  numeric(6,2) NOT NULL DEFAULT 100.00,
    updated_at          timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (tenant_id, worker_id, operation_key)
);

CREATE INDEX IF NOT EXISTS idx_op_eff_sum_tenant_worker
    ON public.operator_efficiency_summary_v65 (tenant_id, worker_id);

DO $$
DECLARE
    tbl text;
BEGIN
    FOREACH tbl IN ARRAY ARRAY[
        'operator_efficiency_history_v65',
        'operator_efficiency_summary_v65'
    ] LOOP
        EXECUTE format('ALTER TABLE public.%I ENABLE ROW LEVEL SECURITY', tbl);
        EXECUTE format('ALTER TABLE public.%I FORCE ROW LEVEL SECURITY', tbl);
        EXECUTE format('DROP POLICY IF EXISTS tenant_iso_%I ON public.%I', tbl, tbl);
        EXECUTE format('CREATE POLICY tenant_iso_%I ON public.%I USING (tenant_id = current_setting(''app.current_tenant_id'', true)) WITH CHECK (tenant_id = current_setting(''app.current_tenant_id'', true))', tbl, tbl);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON public.%I TO agiparel_app', tbl);
    END LOOP;
END $$;

COMMIT;
