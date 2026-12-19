-- 0031_po_canonical_superset_and_hitl.sql
-- Generic PO Canonical Superset, Self-Evolving Field/Alias Registry, and HITL Approval Gate

BEGIN;

-- 1. Upgrade order_intakes_v5: allow multi-PO PDFs & HITL approval lifecycle
ALTER TABLE public.order_intakes_v5
  DROP CONSTRAINT IF EXISTS order_intakes_v5_tenant_id_source_sha256_key;

ALTER TABLE public.order_intakes_v5
  ADD CONSTRAINT order_intakes_v5_tenant_sha_po_style_key
  UNIQUE (tenant_id, source_sha256, po_number, style_code);

ALTER TABLE public.order_intakes_v5
  DROP CONSTRAINT IF EXISTS order_intakes_v5_status_check;

ALTER TABLE public.order_intakes_v5
  ADD CONSTRAINT order_intakes_v5_status_check
  CHECK (status::text = ANY (ARRAY[
    'PROPOSED', 'IN_REVIEW', 'APPROVED', 'REJECTED', 'SUPERSEDED'
  ]::text[]));

ALTER TABLE public.order_intakes_v5
  ADD COLUMN IF NOT EXISTS version_no       integer NOT NULL DEFAULT 1,
  ADD COLUMN IF NOT EXISTS approved_by      character varying(64) NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS approved_at      timestamp with time zone,
  ADD COLUMN IF NOT EXISTS approval_digest  character varying(64) NOT NULL DEFAULT '';

-- 2. Extend order_intake_skus_v5: 2D sizes, prepack hierarchy, size-tiered cartons & pricing
ALTER TABLE public.order_intake_skus_v5
  ADD COLUMN IF NOT EXISTS dim_code          character varying(32) NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS prepack_code      character varying(32) NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS prepack_upc       character varying(64) NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS ratio_per_prepack integer NOT NULL DEFAULT 0,
  ADD COLUMN IF NOT EXISTS pcs_per_inner     integer NOT NULL DEFAULT 0,
  ADD COLUMN IF NOT EXISTS pcs_per_carton    integer NOT NULL DEFAULT 0,
  ADD COLUMN IF NOT EXISTS cases_qty         numeric(12,2) NOT NULL DEFAULT 0,
  ADD COLUMN IF NOT EXISTS unit_price        numeric(12,4) NOT NULL DEFAULT 0,
  ADD COLUMN IF NOT EXISTS msrp              numeric(12,4) NOT NULL DEFAULT 0,
  ADD COLUMN IF NOT EXISTS ship_date         date,
  ADD COLUMN IF NOT EXISTS ship_via          character varying(32) NOT NULL DEFAULT '';

ALTER TABLE public.order_intake_skus_v5
  DROP CONSTRAINT IF EXISTS order_intake_skus_v5_tenant_id_intake_id_color_code_size_co_key;

ALTER TABLE public.order_intake_skus_v5
  ADD CONSTRAINT order_intake_skus_v5_tenant_intake_matrix_key
  UNIQUE (tenant_id, intake_id, color_code, size_code, dim_code, prepack_code);

-- 3. Extend order_intake_bom_v5: unit cost, currency & lead time
ALTER TABLE public.order_intake_bom_v5
  ADD COLUMN IF NOT EXISTS unit_cost      numeric(12,4) NOT NULL DEFAULT 0,
  ADD COLUMN IF NOT EXISTS currency       character varying(8) NOT NULL DEFAULT 'USD',
  ADD COLUMN IF NOT EXISTS lead_time_days integer NOT NULL DEFAULT 0;

-- 4. Canonical PO Commercial & Logistics Header (1:1 with order_intakes_v5)
CREATE TABLE IF NOT EXISTS public.po_commercial_headers_v72 (
  tenant_id                character varying(64) NOT NULL,
  intake_id                character varying(40) NOT NULL,
  buyer_org                character varying(128) NOT NULL DEFAULT '',
  po_date                  date,
  ex_factory_date          date,
  ex_port_date             date,
  eta_port_date            date,
  delivery_date            date,
  in_whse_date             date,
  mabd_date                date,
  cancel_date              date,
  valid_from_date          date,
  incoterms                character varying(64) NOT NULL DEFAULT '',
  payment_terms            character varying(64) NOT NULL DEFAULT '',
  currency                 character varying(8) NOT NULL DEFAULT 'USD',
  ship_mode                character varying(32) NOT NULL DEFAULT '',
  port_of_exit             character varying(128) NOT NULL DEFAULT '',
  port_of_entry            character varying(128) NOT NULL DEFAULT '',
  country_of_origin        character varying(64) NOT NULL DEFAULT '',
  hts_code                 character varying(64) NOT NULL DEFAULT '',
  season                   character varying(64) NOT NULL DEFAULT '',
  item_description         text NOT NULL DEFAULT '',
  fabric_ref               character varying(128) NOT NULL DEFAULT '',
  fabric_content           text NOT NULL DEFAULT '',
  fabric_construction      text NOT NULL DEFAULT '',
  fabric_gsm               numeric(8,2) NOT NULL DEFAULT 0,
  wash_finish              text NOT NULL DEFAULT '',
  unit_cost                numeric(12,4) NOT NULL DEFAULT 0,
  msrp                     numeric(12,4) NOT NULL DEFAULT 0,
  total_order_value        numeric(14,2) NOT NULL DEFAULT 0,
  total_cases              numeric(12,2) NOT NULL DEFAULT 0,
  shortage_tol_pct         numeric(6,2) NOT NULL DEFAULT 0,
  overage_tol_pct          numeric(6,2) NOT NULL DEFAULT 0,
  late_penalty_pct_per_day numeric(6,3) NOT NULL DEFAULT 0,
  ext_attributes           jsonb NOT NULL DEFAULT '{}'::jsonb,
  source_labels            jsonb NOT NULL DEFAULT '{}'::jsonb,
  updated_at               timestamp with time zone NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, intake_id),
  FOREIGN KEY (tenant_id, intake_id)
    REFERENCES public.order_intakes_v5 (tenant_id, id) ON DELETE CASCADE
);

-- 5. Role-Based Supply Chain Parties (1:N)
CREATE TABLE IF NOT EXISTS public.po_parties_v72 (
  id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  tenant_id    character varying(64) NOT NULL,
  intake_id    character varying(40) NOT NULL,
  role_type    character varying(32) NOT NULL,
  party_code   character varying(64) NOT NULL DEFAULT '',
  alt_code     character varying(64) NOT NULL DEFAULT '',
  name         character varying(255) NOT NULL DEFAULT '',
  address      text NOT NULL DEFAULT '',
  contact_name character varying(128) NOT NULL DEFAULT '',
  phone        character varying(64) NOT NULL DEFAULT '',
  email        character varying(128) NOT NULL DEFAULT '',
  source_label character varying(128) NOT NULL DEFAULT '',
  FOREIGN KEY (tenant_id, intake_id)
    REFERENCES public.order_intakes_v5 (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_po_parties_v72_intake ON public.po_parties_v72 (tenant_id, intake_id);

-- 6. Operational, Packing, Labeling, Sample & Penalty Requirements (1:N)
CREATE TABLE IF NOT EXISTS public.po_requirements_v72 (
  id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  tenant_id     character varying(64) NOT NULL,
  intake_id     character varying(40) NOT NULL,
  gate_type     character varying(32) NOT NULL,
  title         character varying(255) NOT NULL DEFAULT '',
  due_date      date,
  rule_json     jsonb NOT NULL DEFAULT '{}'::jsonb,
  verbatim_text text NOT NULL DEFAULT '',
  source_label  character varying(128) NOT NULL DEFAULT '',
  FOREIGN KEY (tenant_id, intake_id)
    REFERENCES public.order_intakes_v5 (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_po_requirements_v72_intake ON public.po_requirements_v72 (tenant_id, intake_id);

-- 7. Self-Evolving Field Registry (canonical + user-added fields for all future POs)
CREATE TABLE IF NOT EXISTS public.po_field_registry_v72 (
  tenant_id    character varying(64) NOT NULL,
  field_key    character varying(96) NOT NULL,
  display_name character varying(128) NOT NULL,
  domain       character varying(32) NOT NULL DEFAULT 'HEADER',
  data_type    character varying(24) NOT NULL DEFAULT 'TEXT',
  is_core      boolean NOT NULL DEFAULT false,
  created_by   character varying(64) NOT NULL DEFAULT 'system',
  created_at   timestamp with time zone NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, field_key)
);

-- 8. Self-Learning Colloquial-to-Canonical Terminology Alias Dictionary
CREATE TABLE IF NOT EXISTS public.term_aliases_v72 (
  id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  tenant_id        character varying(64) NOT NULL,
  scope_org        character varying(128) NOT NULL DEFAULT '*',
  canonical_field  character varying(96) NOT NULL,
  colloquial_label character varying(160) NOT NULL,
  usage_count      integer NOT NULL DEFAULT 1,
  verified_by      character varying(64) NOT NULL DEFAULT '',
  updated_at       timestamp with time zone NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, scope_org, canonical_field, colloquial_label)
);
CREATE INDEX IF NOT EXISTS idx_term_aliases_v72_lookup
  ON public.term_aliases_v72 (tenant_id, lower(colloquial_label));

-- 9. Isolated HITL Staging Drafts (invisible to downstream planning until APPROVED)
CREATE TABLE IF NOT EXISTS public.po_staging_drafts_v72 (
  id                uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
  tenant_id         character varying(64) NOT NULL,
  source_document_id character varying(64) NOT NULL DEFAULT '',
  po_number         character varying(64) NOT NULL DEFAULT '',
  style_code        character varying(64) NOT NULL DEFAULT '',
  buyer_org         character varying(128) NOT NULL DEFAULT '',
  status            character varying(24) NOT NULL DEFAULT 'IN_REVIEW'
                    CHECK (status IN ('IN_REVIEW', 'APPROVED', 'REJECTED')),
  payload           jsonb NOT NULL DEFAULT '{}'::jsonb,
  math_report       jsonb NOT NULL DEFAULT '{}'::jsonb,
  updated_by        character varying(64) NOT NULL DEFAULT '',
  updated_at        timestamp with time zone NOT NULL DEFAULT now(),
  approved_intake_id character varying(40)
);
CREATE INDEX IF NOT EXISTS idx_po_staging_drafts_v72_status
  ON public.po_staging_drafts_v72 (tenant_id, status, updated_at DESC);

-- 10. Row-Level Security (RLS) on all new tables
ALTER TABLE public.po_commercial_headers_v72 ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.po_commercial_headers_v72 FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_iso_po_commercial_headers_v72 ON public.po_commercial_headers_v72;
CREATE POLICY tenant_iso_po_commercial_headers_v72 ON public.po_commercial_headers_v72
  USING ((tenant_id)::text = NULLIF(current_setting('app.current_tenant_id'::text, true), ''::text))
  WITH CHECK ((tenant_id)::text = NULLIF(current_setting('app.current_tenant_id'::text, true), ''::text));
ALTER TABLE public.po_parties_v72 ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.po_parties_v72 FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_iso_po_parties_v72 ON public.po_parties_v72;
CREATE POLICY tenant_iso_po_parties_v72 ON public.po_parties_v72
  USING ((tenant_id)::text = NULLIF(current_setting('app.current_tenant_id'::text, true), ''::text))
  WITH CHECK ((tenant_id)::text = NULLIF(current_setting('app.current_tenant_id'::text, true), ''::text));
ALTER TABLE public.po_requirements_v72 ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.po_requirements_v72 FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_iso_po_requirements_v72 ON public.po_requirements_v72;
CREATE POLICY tenant_iso_po_requirements_v72 ON public.po_requirements_v72
  USING ((tenant_id)::text = NULLIF(current_setting('app.current_tenant_id'::text, true), ''::text))
  WITH CHECK ((tenant_id)::text = NULLIF(current_setting('app.current_tenant_id'::text, true), ''::text));
ALTER TABLE public.po_field_registry_v72 ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.po_field_registry_v72 FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_iso_po_field_registry_v72 ON public.po_field_registry_v72;
CREATE POLICY tenant_iso_po_field_registry_v72 ON public.po_field_registry_v72
  USING ((tenant_id)::text = NULLIF(current_setting('app.current_tenant_id'::text, true), ''::text))
  WITH CHECK ((tenant_id)::text = NULLIF(current_setting('app.current_tenant_id'::text, true), ''::text));
ALTER TABLE public.term_aliases_v72 ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.term_aliases_v72 FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_iso_term_aliases_v72 ON public.term_aliases_v72;
CREATE POLICY tenant_iso_term_aliases_v72 ON public.term_aliases_v72
  USING ((tenant_id)::text = NULLIF(current_setting('app.current_tenant_id'::text, true), ''::text))
  WITH CHECK ((tenant_id)::text = NULLIF(current_setting('app.current_tenant_id'::text, true), ''::text));
ALTER TABLE public.po_staging_drafts_v72 ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.po_staging_drafts_v72 FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_iso_po_staging_drafts_v72 ON public.po_staging_drafts_v72;
CREATE POLICY tenant_iso_po_staging_drafts_v72 ON public.po_staging_drafts_v72
  USING ((tenant_id)::text = NULLIF(current_setting('app.current_tenant_id'::text, true), ''::text))
  WITH CHECK ((tenant_id)::text = NULLIF(current_setting('app.current_tenant_id'::text, true), ''::text));

COMMIT;
