-- Author: Sunil Jain, CyberinQ LLC, 2026-11-28
-- Migration 0010: End-to-end Cut-SOP-2 (§3-§10) schema alignment, v52/v53 grants,
-- and removal of unguarded 1-arg telemetry pruning overload from 0003.
BEGIN;

-- 1. Remove unguarded 1-arg overload from 0003 so only watermark-guarded 0004 signature exists
DROP FUNCTION IF EXISTS public.prune_ambient_rf_telemetry_v45(integer);

-- 2. Align cut_sop2_schedule_versions_v46 with SOP-2 §5.2 daily cut plan persistence
ALTER TABLE public.cut_sop2_schedule_versions_v46
  ADD COLUMN IF NOT EXISTS plan_date date,
  ADD COLUMN IF NOT EXISTS sewing_plan_version varchar(64) NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS daily_capacity_minutes bigint NOT NULL DEFAULT 0,
  ADD COLUMN IF NOT EXISTS items jsonb NOT NULL DEFAULT '[]'::jsonb,
  ADD COLUMN IF NOT EXISTS request_key varchar(128),
  ADD COLUMN IF NOT EXISTS request_sha256 char(64),
  ADD COLUMN IF NOT EXISTS actor_note varchar(128) NOT NULL DEFAULT '';

ALTER TABLE public.cut_sop2_schedule_versions_v46
  ALTER COLUMN factory_date DROP NOT NULL,
  ALTER COLUMN source_sewing_plan_sha256 DROP NOT NULL,
  ALTER COLUMN capacity_snapshot_sha256 DROP NOT NULL,
  ALTER COLUMN accepted_plan DROP NOT NULL,
  ALTER COLUMN created_by DROP NOT NULL;

CREATE UNIQUE INDEX IF NOT EXISTS idx_sop2_sched_req_key_v55
  ON public.cut_sop2_schedule_versions_v46(tenant_id, request_key)
  WHERE request_key IS NOT NULL;

-- 3. Align cut_sop2_material_reconciliations_v46 with SOP-2 §9.2 5-bucket fabric balance
ALTER TABLE public.cut_sop2_material_reconciliations_v46
  DROP COLUMN IF EXISTS difference_mm;

ALTER TABLE public.cut_sop2_material_reconciliations_v46
  ADD COLUMN IF NOT EXISTS id uuid DEFAULT public.uuid_generate_v4(),
  ADD COLUMN IF NOT EXISTS intake_id varchar(40),
  ADD COLUMN IF NOT EXISTS cut_no int,
  ADD COLUMN IF NOT EXISTS short_lays_mm bigint NOT NULL DEFAULT 0 CHECK (short_lays_mm >= 0),
  ADD COLUMN IF NOT EXISTS request_key varchar(128),
  ADD COLUMN IF NOT EXISTS actor_note varchar(128) NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS difference_mm bigint GENERATED ALWAYS AS
    (issued_mm - (plies_mm + reserve_used_mm + short_lays_mm + reserve_returned_mm + endbits_mm + defects_mm)) STORED,
  ADD COLUMN IF NOT EXISTS balanced boolean GENERATED ALWAYS AS
    ((issued_mm - (plies_mm + reserve_used_mm + short_lays_mm + reserve_returned_mm + endbits_mm + defects_mm)) = 0) STORED;

ALTER TABLE public.cut_sop2_material_reconciliations_v46
  DROP CONSTRAINT IF EXISTS cut_sop2_material_reconciliations_v46_pkey;

ALTER TABLE public.cut_sop2_material_reconciliations_v46
  ALTER COLUMN spread_id DROP NOT NULL,
  ALTER COLUMN recorded_by DROP NOT NULL;

CREATE UNIQUE INDEX IF NOT EXISTS idx_sop2_recon_id_v55
  ON public.cut_sop2_material_reconciliations_v46(tenant_id, id);

CREATE UNIQUE INDEX IF NOT EXISTS idx_sop2_recon_req_v55
  ON public.cut_sop2_material_reconciliations_v46(tenant_id, request_key)
  WHERE request_key IS NOT NULL;

-- 4. Align cut_sop2_change_requests_v46 & cut_sop2_change_approvals_v46 with SOP-2 §9.3
ALTER TABLE public.cut_sop2_change_requests_v46
  ADD COLUMN IF NOT EXISTS intake_id varchar(40),
  ADD COLUMN IF NOT EXISTS plan_kind varchar(32),
  ADD COLUMN IF NOT EXISTS target_ref varchar(128),
  ADD COLUMN IF NOT EXISTS reason varchar(1000),
  ADD COLUMN IF NOT EXISTS affected_roles jsonb NOT NULL DEFAULT '[]'::jsonb,
  ADD COLUMN IF NOT EXISTS proposed_payload jsonb NOT NULL DEFAULT '{}'::jsonb,
  ADD COLUMN IF NOT EXISTS status varchar(24) NOT NULL DEFAULT 'PENDING'
    CHECK (status IN ('PENDING', 'APPROVED', 'REJECTED', 'APPLIED')),
  ADD COLUMN IF NOT EXISTS applied_version int,
  ADD COLUMN IF NOT EXISTS request_key varchar(128),
  ADD COLUMN IF NOT EXISTS requested_by varchar(128);

ALTER TABLE public.cut_sop2_change_requests_v46
  ALTER COLUMN resource_type DROP NOT NULL,
  ALTER COLUMN resource_id DROP NOT NULL,
  ALTER COLUMN old_version DROP NOT NULL,
  ALTER COLUMN proposed_version DROP NOT NULL,
  ALTER COLUMN reason_code DROP NOT NULL,
  ALTER COLUMN required_roles DROP NOT NULL,
  ALTER COLUMN proposed_payload_sha256 DROP NOT NULL;

ALTER TABLE public.cut_sop2_change_approvals_v46
  ADD COLUMN IF NOT EXISTS id uuid DEFAULT public.uuid_generate_v4(),
  ADD COLUMN IF NOT EXISTS change_request_id uuid,
  ADD COLUMN IF NOT EXISTS role_code varchar(64),
  ADD COLUMN IF NOT EXISTS decision varchar(16) CHECK (decision IN ('APPROVED', 'REJECTED')),
  ADD COLUMN IF NOT EXISTS note varchar(1000) NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS approved_by varchar(128);

ALTER TABLE public.cut_sop2_change_approvals_v46
  DROP CONSTRAINT IF EXISTS cut_sop2_change_approvals_v46_pkey;

ALTER TABLE public.cut_sop2_change_approvals_v46
  ALTER COLUMN change_id DROP NOT NULL,
  ALTER COLUMN role DROP NOT NULL,
  ALTER COLUMN actor_subject DROP NOT NULL,
  ALTER COLUMN proof_id DROP NOT NULL;

CREATE UNIQUE INDEX IF NOT EXISTS idx_sop2_change_app_unique_v55
  ON public.cut_sop2_change_approvals_v46(tenant_id, change_request_id, role_code)
  WHERE change_request_id IS NOT NULL AND role_code IS NOT NULL;

-- 5. Line cut-stock ledger (§5.2, §8) & NFC/UHF return tally (§7.6, §10.3)
CREATE TABLE IF NOT EXISTS public.cut_sop2_line_stock_v55 (
  tenant_id varchar(64) NOT NULL,
  line_id varchar(64) NOT NULL,
  intake_id varchar(40) NOT NULL,
  colour_code varchar(64) NOT NULL DEFAULT 'ALL',
  min_stock_pcs bigint NOT NULL DEFAULT 0 CHECK (min_stock_pcs >= 0),
  available_pcs bigint NOT NULL DEFAULT 0 CHECK (available_pcs >= 0),
  updated_by varchar(128) NOT NULL DEFAULT 'system',
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, line_id, intake_id, colour_code)
);

CREATE TABLE IF NOT EXISTS public.cut_sop2_nfc_handovers_v55 (
  id uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
  tenant_id varchar(64) NOT NULL,
  line_id varchar(64) NOT NULL,
  issued_cards int NOT NULL CHECK (issued_cards >= 0),
  returned_cards int NOT NULL CHECK (returned_cards >= 0),
  issued_uhf int NOT NULL DEFAULT 0 CHECK (issued_uhf >= 0),
  returned_uhf int NOT NULL DEFAULT 0 CHECK (returned_uhf >= 0),
  delta_cards int GENERATED ALWAYS AS (issued_cards - returned_cards) STORED,
  delta_uhf int GENERATED ALWAYS AS (issued_uhf - returned_uhf) STORED,
  line_handover_by varchar(128) NOT NULL,
  cutting_receiver_by varchar(128) NOT NULL,
  recorded_at timestamptz NOT NULL DEFAULT now()
);

-- 6. RLS and runtime role grants across v52, v53, and v55 tables
DO $$
DECLARE tbl text;
BEGIN
  FOREACH tbl IN ARRAY ARRAY[
    'cut_sop2_line_stock_v55',
    'cut_sop2_nfc_handovers_v55'
  ] LOOP
    EXECUTE format('ALTER TABLE public.%I ENABLE ROW LEVEL SECURITY', tbl);
    EXECUTE format('ALTER TABLE public.%I FORCE ROW LEVEL SECURITY', tbl);
    EXECUTE format('DROP POLICY IF EXISTS sop2_tenant ON public.%I', tbl);
    EXECUTE format(
      'CREATE POLICY sop2_tenant ON public.%I TO agiparel_app USING (tenant_id = nullif(current_setting(''app.current_tenant_id'', true), '''')) WITH CHECK (tenant_id = nullif(current_setting(''app.current_tenant_id'', true), ''''))',
      tbl
    );
  END LOOP;

  FOREACH tbl IN ARRAY ARRAY[
    'cut_sop2_line_stock_v55',
    'cut_sop2_nfc_handovers_v55',
    'cut_sop2_change_requests_v46',
    'cost_rates_v52','costing_sheets_v52','costing_versions_v52','costing_order_matrix_lines_v52',
    'costing_bom_lines_v52','costing_ob_pins_v52','costing_cost_lines_v52','costing_price_summaries_v52',
    'costing_scenarios_v52','costing_preview_runs_v52','costing_material_checks_v52',
    'costing_machine_checks_v52','costing_skill_checks_v52','costing_capacity_checks_v52',
    'costing_daily_ramps_v52','costing_capacity_holds_v52','costing_replan_records_v52',
    'costing_approvals_v52','planning_baselines_v52','costing_audit_events_v52',
    'ob_assignments_v52','roll_tag_mappings_v52','workstation_stoppages_v52',
    'operator_defect_ledger_v52','outside_process_challans_v52',
    'costing_cut_previews_v53','costing_carton_plans_v53','costing_sampling_tna_v53',
    'costing_ocr_actuals_v53','factory_stage_daily_plan_v53','cloud_sync_outbox_v53',
    'cloud_sync_factory_status_v53'
  ] LOOP
    IF to_regclass('public.' || tbl) IS NOT NULL THEN
      EXECUTE format('GRANT SELECT, INSERT, UPDATE ON public.%I TO agiparel_app', tbl);
    END IF;
  END LOOP;
END $$;

COMMIT;
