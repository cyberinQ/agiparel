-- Author: Sunil Jain, CyberinQ LLC
-- Migration 0020:
--   1. Idempotently restore public.costing_cost_lines_v52 and public.workforce_oidc_requests_v16
--      (still used by internal/commercial and workforce_browser.go OIDC functions) if dropped by 0015.
--   2. Create public.buyer_work_drafts_v56 with forced RLS and agiparel_app grants (instead of runtime DDL).
--   3. Ensure order_intake_bom_v5 unique constraint includes color_code for per-color BOMs.
BEGIN;

-- 1a. Restore costing_cost_lines_v52 if missing
CREATE TABLE IF NOT EXISTS public.costing_cost_lines_v52 (
    id uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id varchar(64) NOT NULL,
    version_id uuid NOT NULL,
    cost_type varchar(32) NOT NULL
        CHECK (cost_type IN ('WASH','EMBELLISHMENT','TESTING','PACKING_MATERIAL','RFID_TAGS','FREIGHT','OVERHEAD','COMMISSION','MARGIN','OTHER')),
    basis varchar(16) NOT NULL CHECK (basis IN ('RATE','MANUAL')),
    rate_ref varchar(64),
    amount_per_pc numeric(18,6) NOT NULL,
    note text NOT NULL DEFAULT '',
    created_by varchar(64) NOT NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT chk_cost_line_manual_note_v52 CHECK (basis = 'RATE' OR length(btrim(note)) >= 5),
    FOREIGN KEY (tenant_id, version_id) REFERENCES public.costing_versions_v52(tenant_id, id) ON DELETE RESTRICT
);

ALTER TABLE public.costing_cost_lines_v52 ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.costing_cost_lines_v52 FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_iso_costing_cost_lines_v52 ON public.costing_cost_lines_v52;
CREATE POLICY tenant_iso_costing_cost_lines_v52 ON public.costing_cost_lines_v52
    USING (tenant_id = current_setting('app.current_tenant_id', true))
    WITH CHECK (tenant_id = current_setting('app.current_tenant_id', true));
GRANT SELECT, INSERT, UPDATE, DELETE ON public.costing_cost_lines_v52 TO agiparel_app;

-- 1b. Restore workforce_oidc_requests_v16 if missing (accessed only via SECURITY DEFINER functions)
CREATE TABLE IF NOT EXISTS public.workforce_oidc_requests_v16 (
    state_hash bytea PRIMARY KEY,
    browser_hash bytea NOT NULL,
    nonce text NOT NULL,
    pkce_verifier text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    CONSTRAINT workforce_oidc_requests_v16_browser_hash_check CHECK (octet_length(browser_hash) = 32),
    CONSTRAINT workforce_oidc_requests_v16_check CHECK (expires_at > created_at),
    CONSTRAINT workforce_oidc_requests_v16_nonce_check CHECK (length(nonce) >= 32 AND length(nonce) <= 128),
    CONSTRAINT workforce_oidc_requests_v16_pkce_verifier_check CHECK (length(pkce_verifier) >= 43 AND length(pkce_verifier) <= 128),
    CONSTRAINT workforce_oidc_requests_v16_state_hash_check CHECK (octet_length(state_hash) = 32)
);

CREATE INDEX IF NOT EXISTS workforce_oidc_requests_expire_v16
    ON public.workforce_oidc_requests_v16 USING btree (expires_at);
ALTER TABLE public.workforce_oidc_requests_v16 ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.workforce_oidc_requests_v16 FORCE ROW LEVEL SECURITY;
REVOKE ALL ON TABLE public.workforce_oidc_requests_v16 FROM PUBLIC, agiparel_app, agiparel_doc_worker;

-- 2. Proper migration + forced RLS for buyer_work_drafts_v56
CREATE TABLE IF NOT EXISTS public.buyer_work_drafts_v56 (
    tenant_id varchar(64) NOT NULL,
    po_document_id varchar(64) NOT NULL,
    bom_document_id varchar(64) NOT NULL,
    po_number varchar(64) NOT NULL,
    payload jsonb NOT NULL DEFAULT '{}'::jsonb,
    updated_by varchar(64) NOT NULL DEFAULT 'dev1',
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (tenant_id, po_document_id, bom_document_id, po_number)
);

ALTER TABLE public.buyer_work_drafts_v56 ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.buyer_work_drafts_v56 FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_iso_buyer_work_drafts_v56 ON public.buyer_work_drafts_v56;
CREATE POLICY tenant_iso_buyer_work_drafts_v56 ON public.buyer_work_drafts_v56
    USING (tenant_id = current_setting('app.current_tenant_id', true))
    WITH CHECK (tenant_id = current_setting('app.current_tenant_id', true));
GRANT SELECT, INSERT, UPDATE, DELETE ON public.buyer_work_drafts_v56 TO agiparel_app;

-- 3. Ensure order_intake_bom_v5 unique constraint includes color_code
ALTER TABLE IF EXISTS public.order_intake_bom_v5
    ADD COLUMN IF NOT EXISTS color_code varchar(64) NOT NULL DEFAULT '';
ALTER TABLE IF EXISTS public.order_intake_bom_v5
    DROP CONSTRAINT IF EXISTS order_intake_bom_v5_tenant_id_intake_id_material_sku_catego_key;
ALTER TABLE IF EXISTS public.order_intake_bom_v5
    DROP CONSTRAINT IF EXISTS order_intake_bom_v5_tenant_intake_color_sku_cat_uom_key;
ALTER TABLE IF EXISTS public.order_intake_bom_v5
    ADD CONSTRAINT order_intake_bom_v5_tenant_intake_color_sku_cat_uom_key
    UNIQUE (tenant_id, intake_id, color_code, material_sku, category, uom);

COMMIT;
