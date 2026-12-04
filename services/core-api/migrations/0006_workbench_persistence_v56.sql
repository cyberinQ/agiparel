-- Author: Sunil Jain, CyberinQ LLC — Tenant-isolated persistence for 3-Layer DPP, Roll-Sheet, HID Mapper & RFID Lifecycle.
BEGIN;

CREATE TABLE IF NOT EXISTS public.dpp_three_layer_v56 (
  id uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
  tenant_id text NOT NULL,
  entry_key text NOT NULL,
  plan_date date NOT NULL,
  line_id text NOT NULL,
  po_id text NOT NULL,
  stage text NOT NULL,
  ie_default integer NOT NULL CHECK (ie_default > 0),
  fh_adjusted integer NOT NULL CHECK (fh_adjusted >= 0),
  actual_qty integer NOT NULL CHECK (actual_qty >= 0),
  reason_code text NOT NULL DEFAULT 'NONE',
  note text NOT NULL DEFAULT '',
  mid_day_override boolean NOT NULL DEFAULT false,
  updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  UNIQUE (tenant_id, entry_key)
);

CREATE TABLE IF NOT EXISTS public.supplier_roll_sheet_v56 (
  id uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
  tenant_id text NOT NULL,
  po_number text NOT NULL DEFAULT '',
  serial_no text NOT NULL,
  supplier_code text NOT NULL DEFAULT '',
  fabric_desc text NOT NULL DEFAULT '',
  color text NOT NULL DEFAULT '',
  shade text NOT NULL DEFAULT '',
  width_cm numeric(10,2) NOT NULL DEFAULT 0,
  length_m numeric(12,3) NOT NULL CHECK (length_m > 0),
  actual_length_m numeric(12,3),
  actual_width_cm numeric(10,2),
  tag_epc text NOT NULL DEFAULT '',
  status text NOT NULL DEFAULT 'SHORT',
  updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  UNIQUE (tenant_id, serial_no)
);

CREATE TABLE IF NOT EXISTS public.hid_bundle_mappings_v56 (
  id uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
  tenant_id text NOT NULL,
  draft_id uuid NOT NULL,
  label_code text NOT NULL,
  epc_hex text NOT NULL,
  faulty boolean NOT NULL DEFAULT false,
  mapped_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  UNIQUE (tenant_id, draft_id, label_code),
  UNIQUE (tenant_id, draft_id, epc_hex)
);

CREATE TABLE IF NOT EXISTS public.rfid_tag_lifecycle_v56 (
  id uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
  tenant_id text NOT NULL,
  epc_hex text NOT NULL,
  tag_type text NOT NULL,
  status text NOT NULL DEFAULT 'UNUSED',
  target_type text NOT NULL DEFAULT '',
  target_id text NOT NULL DEFAULT '',
  po_number text NOT NULL DEFAULT '',
  qty numeric(14,3),
  zone text NOT NULL DEFAULT 'TAG_STORE',
  parents jsonb NOT NULL DEFAULT '[]'::jsonb,
  cycles integer NOT NULL DEFAULT 0,
  updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  UNIQUE (tenant_id, epc_hex)
);

DO $$
DECLARE tbl text;
BEGIN
  FOREACH tbl IN ARRAY ARRAY[
    'dpp_three_layer_v56',
    'supplier_roll_sheet_v56',
    'hid_bundle_mappings_v56',
    'rfid_tag_lifecycle_v56'
  ] LOOP
    EXECUTE format('ALTER TABLE public.%I ENABLE ROW LEVEL SECURITY', tbl);
    EXECUTE format('ALTER TABLE public.%I FORCE ROW LEVEL SECURITY', tbl);
    EXECUTE format('DROP POLICY IF EXISTS %I_tenant_isolation ON public.%I', tbl, tbl);
    EXECUTE format(
      'CREATE POLICY %I_tenant_isolation ON public.%I USING (tenant_id = current_setting(''app.current_tenant_id'', true)) WITH CHECK (tenant_id = current_setting(''app.current_tenant_id'', true))',
      tbl, tbl
    );
    EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON public.%I TO agiparel_app', tbl);
  END LOOP;
END $$;

COMMIT;
