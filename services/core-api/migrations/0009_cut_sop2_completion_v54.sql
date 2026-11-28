-- Migration 0009: Complete Cut-SOP-2 Control Plane (§3–§10)
-- Additive-only: preserves append-only v46/v8 tables and grants SELECT, INSERT to agiparel_app.
BEGIN;

ALTER TABLE public.cut_sop2_roll_inspections_v46
  DROP CONSTRAINT IF EXISTS cut_sop2_roll_inspections_v46_decision_check,
  ADD CONSTRAINT cut_sop2_roll_inspections_v46_decision_check
    CHECK (decision IN ('PASS', 'HOLD', 'ACCEPTED', 'REJECTED'));

ALTER TABLE public.cut_sop2_target_versions_v46
  ADD COLUMN IF NOT EXISTS po_min_extra_pcs bigint,
  ADD COLUMN IF NOT EXISTS po_max_extra_pcs bigint,
  ADD COLUMN IF NOT EXISTS group_by_shade boolean NOT NULL DEFAULT true,
  ADD COLUMN IF NOT EXISTS colour_order jsonb NOT NULL DEFAULT '[]'::jsonb;

ALTER TABLE public.cut_sop2_target_skus_v46
  ADD COLUMN IF NOT EXISTS min_extra_pcs bigint,
  ADD COLUMN IF NOT EXISTS max_extra_pcs bigint;

CREATE TABLE IF NOT EXISTS public.cut_sop2_roll_overrides_v54 (
  id uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
  tenant_id varchar(64) NOT NULL,
  inspection_id uuid NOT NULL REFERENCES public.cut_sop2_roll_inspections_v46(id),
  roll_id varchar(64) NOT NULL,
  accepted_by varchar(128) NOT NULL,
  reason varchar(1000) NOT NULL CHECK (length(btrim(reason)) >= 12),
  keep_supplier_rejected_flag boolean NOT NULL DEFAULT true CHECK (keep_supplier_rejected_flag = true),
  accepted_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, inspection_id)
);

CREATE TABLE IF NOT EXISTS public.cut_sop2_style_settings_v54 (
  id uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
  tenant_id varchar(64) NOT NULL,
  style_code varchar(64) NOT NULL,
  version int NOT NULL CHECK (version >= 1),
  lead_days int NOT NULL CHECK (lead_days >= 0 AND lead_days <= 365),
  lead_breakdown jsonb NOT NULL DEFAULT '[]'::jsonb,
  marriage_template jsonb NOT NULL DEFAULT '[]'::jsonb,
  uncarded_small_parts jsonb NOT NULL DEFAULT '[]'::jsonb,
  outside_process_parts jsonb NOT NULL DEFAULT '[]'::jsonb,
  change_request_id uuid,
  set_by varchar(128) NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, style_code, version)
);

CREATE TABLE IF NOT EXISTS public.cut_sop2_plan_cuts_v54 (
  id uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
  tenant_id varchar(64) NOT NULL,
  intake_id varchar(40) NOT NULL REFERENCES public.order_intakes_v5(id),
  target_version int NOT NULL,
  plan_version int NOT NULL DEFAULT 1,
  colour_code varchar(64) NOT NULL,
  cut_seq int NOT NULL CHECK (cut_seq >= 1),
  marker_id varchar(64) NOT NULL,
  marker_length_mm bigint NOT NULL CHECK (marker_length_mm > 0),
  usable_width_mm bigint NOT NULL CHECK (usable_width_mm > 0),
  marker_positions jsonb NOT NULL,
  planned_plies int NOT NULL CHECK (planned_plies >= 1 AND planned_plies <= 210),
  bundle_min_pcs int NOT NULL CHECK (bundle_min_pcs >= 1),
  bundle_max_pcs int NOT NULL CHECK (bundle_max_pcs >= bundle_min_pcs),
  reserve_length_mm bigint NOT NULL DEFAULT 0 CHECK (reserve_length_mm >= 0),
  garment_no_start bigint NOT NULL CHECK (garment_no_start >= 1),
  garment_no_end bigint NOT NULL CHECK (garment_no_end >= garment_no_start),
  bundle_no_start int NOT NULL CHECK (bundle_no_start >= 1),
  bundle_no_end int NOT NULL CHECK (bundle_no_end >= bundle_no_start),
  change_request_id uuid,
  frozen_by varchar(128) NOT NULL,
  frozen_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, intake_id, plan_version, cut_seq)
);

CREATE TABLE IF NOT EXISTS public.cut_sop2_bundle_allocations_v54 (
  id uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
  tenant_id varchar(64) NOT NULL,
  intake_id varchar(40) NOT NULL REFERENCES public.order_intakes_v5(id),
  plan_version int NOT NULL DEFAULT 1,
  cut_seq int NOT NULL,
  colour_code varchar(64) NOT NULL,
  marker_position int NOT NULL,
  size_code varchar(32) NOT NULL,
  bundle_no int NOT NULL CHECK (bundle_no >= 1),
  ply_start int NOT NULL CHECK (ply_start >= 1),
  ply_end int NOT NULL CHECK (ply_end >= ply_start),
  garment_no_start bigint NOT NULL CHECK (garment_no_start >= 1),
  garment_no_end bigint NOT NULL CHECK (garment_no_end >= garment_no_start),
  quantity_pcs int NOT NULL CHECK (quantity_pcs = (garment_no_end - garment_no_start + 1)),
  UNIQUE (tenant_id, intake_id, plan_version, bundle_no)
);

CREATE TABLE IF NOT EXISTS public.cut_sop2_roll_allocations_v54 (
  id uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
  tenant_id varchar(64) NOT NULL,
  intake_id varchar(40) NOT NULL,
  cut_seq int NOT NULL,
  roll_id varchar(64) NOT NULL,
  shade varchar(32) NOT NULL,
  usable_width_mm bigint NOT NULL,
  allocated_plies int NOT NULL CHECK (allocated_plies >= 1),
  fabric_mm bigint NOT NULL CHECK (fabric_mm > 0),
  reserve_mm bigint NOT NULL CHECK (reserve_mm >= 0),
  end_bit_mm bigint NOT NULL CHECK (end_bit_mm >= 0),
  allocated_by varchar(128) NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, intake_id, cut_seq, roll_id)
);

CREATE TABLE IF NOT EXISTS public.cut_sop2_remnants_v54 (
  id uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
  tenant_id varchar(64) NOT NULL,
  roll_id varchar(64) NOT NULL,
  shade varchar(32) NOT NULL,
  remnant_kind varchar(16) NOT NULL CHECK (remnant_kind IN ('RESERVE', 'END_BIT')),
  length_mm bigint NOT NULL CHECK (length_mm > 0),
  disposition varchar(24) NOT NULL CHECK (disposition IN ('HELD_FOR_RECUT', 'USED_SHORT_LAY', 'RETURNED_TO_STORE')),
  target_cut_seq int,
  recorded_by varchar(128) NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS public.cut_sop2_nfc_pool_events_v54 (
  id uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
  tenant_id varchar(64) NOT NULL,
  nfc_uid varchar(128) NOT NULL,
  status varchar(24) NOT NULL CHECK (status IN ('AVAILABLE', 'BOUND', 'FAULTY', 'OUTSIDE_VENDOR', 'IN_SEWING', 'RELEASED_TO_BOX', 'RETURNED_TO_CUTTING')),
  sub_bundle_code varchar(64),
  replaced_uid varchar(128),
  line_id varchar(64),
  challan_no varchar(64),
  actor_id varchar(128) NOT NULL,
  note varchar(500) NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_sop2_nfc_pool_uid ON public.cut_sop2_nfc_pool_events_v54(tenant_id, nfc_uid, created_at DESC);

CREATE TABLE IF NOT EXISTS public.cut_sop2_bundle_issues_v54 (
  id uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
  tenant_id varchar(64) NOT NULL,
  intake_id varchar(40) NOT NULL,
  family_id varchar(100) NOT NULL,
  bundle_no int NOT NULL,
  sewing_line_id varchar(64) NOT NULL,
  pieces_issued int NOT NULL CHECK (pieces_issued > 0),
  event_kind varchar(16) NOT NULL CHECK (event_kind IN ('ISSUED', 'BLOCKED', 'DISPUTED', 'RECTIFIED')),
  reason varchar(1000) NOT NULL DEFAULT '',
  actor_id varchar(128) NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS public.cut_sop2_recuts_v54 (
  id uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
  tenant_id varchar(64) NOT NULL,
  intake_id varchar(40) NOT NULL,
  sub_bundle_code varchar(64) NOT NULL,
  garment_no bigint NOT NULL CHECK (garment_no >= 1),
  part_code varchar(64) NOT NULL,
  original_roll_id varchar(64) NOT NULL,
  reserve_roll_id varchar(64) NOT NULL,
  shade varchar(32) NOT NULL,
  used_mm bigint NOT NULL CHECK (used_mm > 0),
  approved_by varchar(128) NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

DO $$
DECLARE tbl text;
BEGIN
  FOREACH tbl IN ARRAY ARRAY[
    'cut_sop2_roll_overrides_v54',
    'cut_sop2_style_settings_v54',
    'cut_sop2_plan_cuts_v54',
    'cut_sop2_bundle_allocations_v54',
    'cut_sop2_roll_allocations_v54',
    'cut_sop2_remnants_v54',
    'cut_sop2_nfc_pool_events_v54',
    'cut_sop2_bundle_issues_v54',
    'cut_sop2_recuts_v54'
  ] LOOP
    EXECUTE format('ALTER TABLE public.%I ENABLE ROW LEVEL SECURITY', tbl);
    EXECUTE format('ALTER TABLE public.%I FORCE ROW LEVEL SECURITY', tbl);
    EXECUTE format(
      'CREATE POLICY %I ON public.%I TO agiparel_app USING (tenant_id = nullif(current_setting(''app.current_tenant_id'', true), '''')) WITH CHECK (tenant_id = nullif(current_setting(''app.current_tenant_id'', true), ''''))',
      'sop2_tenant', tbl
    );
    EXECUTE format('GRANT SELECT, INSERT ON public.%I TO agiparel_app', tbl);
  END LOOP;
END $$;

COMMIT;