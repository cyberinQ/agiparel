-- Migration 0030: Operation Bulletin & Cut-SOP-2 Line-by-Line Hardening (v71)
-- Fixes critical schema constraints, unique indexes, IE settings defaults, and Cut-SOP-2 roll reconciliation/change-control columns.
BEGIN;

-- 1. Fix SQLSTATE 42P10 crash on ON CONFLICT (tenant_id, id) in ob_masters_v70.go
CREATE UNIQUE INDEX IF NOT EXISTS uq_machine_roster_tenant_id_id
  ON public.machine_roster (tenant_id, id);

CREATE UNIQUE INDEX IF NOT EXISTS uq_workers_tenant_id_id
  ON public.workers (tenant_id, id);

-- 2. Fix OB IE Settings defaults & seed to match PRD pp. 8-9 (90% 2nd op, 80% 3rd op, 100% green, 90% amber)
ALTER TABLE public.ob_ie_settings_v70
  DROP CONSTRAINT IF EXISTS ob_ie_settings_v70_green_min_pct_check;

ALTER TABLE public.ob_ie_settings_v70
  ADD CONSTRAINT ob_ie_settings_v70_green_min_pct_check
  CHECK (green_min_pct > 0 AND green_min_pct <= 200);

ALTER TABLE public.ob_ie_settings_v70
  ALTER COLUMN second_op_pct SET DEFAULT 90.00,
  ALTER COLUMN third_op_pct SET DEFAULT 80.00,
  ALTER COLUMN green_min_pct SET DEFAULT 100.00,
  ALTER COLUMN amber_min_pct SET DEFAULT 90.00;

UPDATE public.ob_ie_settings_v70
SET second_op_pct = 90.00,
    third_op_pct  = 80.00,
    green_min_pct = 100.00,
    amber_min_pct = 90.00,
    updated_at    = NOW()
WHERE second_op_pct = 85.00
  AND third_op_pct  = 75.00
  AND green_min_pct = 85.00
  AND amber_min_pct = 60.00;

-- 3. Scope repeat-tap credit dedup index by bulletin_id so reused NFC tags are NOT permanently bricked on future bulletins
DROP INDEX IF EXISTS public.idx_ob_reader_events_v70_dedup_credit;
CREATE UNIQUE INDEX IF NOT EXISTS idx_ob_reader_events_v70_dedup_credit
  ON public.ob_reader_events_v70 (tenant_id, bulletin_id, tag_id, operation_id)
  WHERE event_kind IN ('PIECE_SCAN', 'JOIN_SCAN') AND tag_id <> '' AND operation_id <> '';

-- 4. Allow CHANGE_REJECTED status on operation_bulletins_v59 so rejected change proposals release provisional holds immediately
DO $$
DECLARE
  con_name text;
BEGIN
  FOR con_name IN
    SELECT c.conname
    FROM pg_constraint c
    JOIN pg_class t ON t.oid = c.conrelid
    JOIN pg_namespace n ON n.oid = t.relnamespace
    WHERE n.nspname = 'public'
      AND t.relname = 'operation_bulletins_v59'
      AND c.contype = 'c'
      AND pg_get_constraintdef(c.oid) ILIKE '%status%'
  LOOP
    EXECUTE format('ALTER TABLE public.operation_bulletins_v59 DROP CONSTRAINT IF EXISTS %I', con_name);
  END LOOP;
END $$;

ALTER TABLE public.operation_bulletins_v59
  ADD CONSTRAINT operation_bulletins_v59_status_check
  CHECK (status IN (
    'DRAFT', 'SUBMITTED', 'RETURNED', 'APPROVED', 'IN_PRODUCTION',
    'CHANGE_FOR_APPROVAL', 'CHANGE_REJECTED', 'COMPLETED', 'CANCELLED', 'WITHDRAWN', 'SUPERSEDED'
  ));

-- 5. Cut-SOP-2 §3.1 & §6.1: Persist normalized ASTM D5430 points_per_100_sq_yd and defect_count on roll inspections
ALTER TABLE public.cut_sop2_roll_inspections_v46
  ADD COLUMN IF NOT EXISTS points_per_100_sq_yd numeric(10,2) DEFAULT 0,
  ADD COLUMN IF NOT EXISTS defect_count integer DEFAULT 0;

-- 6. Cut-SOP-2 §9.2: Add roll_id to cut_sop2_material_reconciliations_v46 for roll-by-roll 5-bucket reconciliation
ALTER TABLE public.cut_sop2_material_reconciliations_v46
  ADD COLUMN IF NOT EXISTS roll_id text NOT NULL DEFAULT '';

-- 7. Cut-SOP-2 §9.3: Drop rigid resource_type CHECK on cut_sop2_change_requests_v46 so CUT_PLAN and all frozen plan kinds work
DO $$
DECLARE
  con_name text;
BEGIN
  FOR con_name IN
    SELECT c.conname
    FROM pg_constraint c
    JOIN pg_class t ON t.oid = c.conrelid
    JOIN pg_namespace n ON n.oid = t.relnamespace
    WHERE n.nspname = 'public'
      AND t.relname = 'cut_sop2_change_requests_v46'
      AND c.contype = 'c'
      AND pg_get_constraintdef(c.oid) ILIKE '%resource_type%'
  LOOP
    EXECUTE format('ALTER TABLE public.cut_sop2_change_requests_v46 DROP CONSTRAINT IF EXISTS %I', con_name);
  END LOOP;
END $$;

-- 8. Cut-SOP-2 §6.4: Allow agiparel_app to update remnant disposition (HELD_FOR_RECUT -> USED_SHORT_LAY / RETURNED_TO_STORE)
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'agiparel_app') THEN
    GRANT UPDATE ON public.cut_sop2_remnants_v54 TO agiparel_app;
  END IF;
END $$;

COMMIT;
