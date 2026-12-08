-- Author: Sunil Jain, CyberinQ LLC
-- Migration 0024: Unified Materials & Stores Control Tower, Multi-Vendor Lots,
-- Optional RFID/Manual Tracking, Buyer-Supplied Ownership, Real-Time OB Soft/Hard Locking,
-- Pragmatic Exceptions/ECOs/Over-Runs, and Hash-Chained Inventory Ledger (v62).
BEGIN;

CREATE TABLE IF NOT EXISTS public.inventory_items_v62 (
    id uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id varchar(64) NOT NULL,
    sku_code varchar(80) NOT NULL,
    name text NOT NULL,
    category varchar(32) NOT NULL DEFAULT 'FABRIC'
        CHECK (category IN ('FABRIC','INTERLINING','BUTTON','ZIPPER','THREAD','LABEL_TAG','ELASTIC_TAPE','HARDWARE','PACKAGING','OTHER')),
    uom varchar(24) NOT NULL DEFAULT 'm',
    default_wastage_pct numeric(5,2) NOT NULL DEFAULT 3.00 CHECK (default_wastage_pct >= 0 AND default_wastage_pct <= 50),
    min_usable_remnant numeric(10,3) NOT NULL DEFAULT 3.000 CHECK (min_usable_remnant >= 0),
    hs_code varchar(32) NOT NULL DEFAULT '',
    default_ownership varchar(32) NOT NULL DEFAULT 'FACTORY_OWNED'
        CHECK (default_ownership IN ('FACTORY_OWNED','BUYER_SUPPLIED_FOC','BUYER_ON_LOAN','CONSIGNMENT')),
    notes text NOT NULL DEFAULT '',
    active boolean NOT NULL DEFAULT true,
    updated_by varchar(64) NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (tenant_id, sku_code)
);

CREATE TABLE IF NOT EXISTS public.material_vendor_options_v62 (
    id uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id varchar(64) NOT NULL,
    sku_code varchar(80) NOT NULL,
    vendor_name varchar(160) NOT NULL,
    vendor_code varchar(64) NOT NULL DEFAULT '',
    unit_cost numeric(12,4) NOT NULL DEFAULT 0 CHECK (unit_cost >= 0),
    currency varchar(8) NOT NULL DEFAULT 'USD',
    fx_rate_to_usd numeric(12,6) NOT NULL DEFAULT 1.000000 CHECK (fx_rate_to_usd > 0),
    moq numeric(12,3) NOT NULL DEFAULT 0 CHECK (moq >= 0),
    lead_time_days integer NOT NULL DEFAULT 14 CHECK (lead_time_days >= 0),
    payment_terms varchar(64) NOT NULL DEFAULT 'NET 30',
    incoterms varchar(32) NOT NULL DEFAULT 'FOB',
    country_of_origin varchar(64) NOT NULL DEFAULT '',
    quality_rating varchar(16) NOT NULL DEFAULT 'A',
    preferred_rank integer NOT NULL DEFAULT 1,
    compliance_certs text NOT NULL DEFAULT '',
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (tenant_id, sku_code, vendor_name)
);

CREATE TABLE IF NOT EXISTS public.inventory_lots_v62 (
    id uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id varchar(64) NOT NULL,
    lot_code varchar(80) NOT NULL,
    sku_code varchar(80) NOT NULL,
    vendor_name varchar(160) NOT NULL DEFAULT '',
    supplier_po_no varchar(64) NOT NULL DEFAULT '',
    shade_band varchar(32) NOT NULL DEFAULT '',
    color_code varchar(48) NOT NULL DEFAULT '',
    usable_width_mm integer NOT NULL DEFAULT 0 CHECK (usable_width_mm >= 0),
    received_qty numeric(12,3) NOT NULL DEFAULT 0 CHECK (received_qty >= 0),
    remaining_qty numeric(12,3) NOT NULL DEFAULT 0 CHECK (remaining_qty >= 0),
    uom varchar(24) NOT NULL DEFAULT 'm',
    unit_cost numeric(12,4) NOT NULL DEFAULT 0 CHECK (unit_cost >= 0),
    currency varchar(8) NOT NULL DEFAULT 'USD',
    fx_rate_to_usd numeric(12,6) NOT NULL DEFAULT 1.000000 CHECK (fx_rate_to_usd > 0),
    declared_customs_value numeric(12,2) NOT NULL DEFAULT 0 CHECK (declared_customs_value >= 0),
    ownership_type varchar(32) NOT NULL DEFAULT 'FACTORY_OWNED'
        CHECK (ownership_type IN ('FACTORY_OWNED','BUYER_SUPPLIED_FOC','BUYER_ON_LOAN','CONSIGNMENT')),
    owner_buyer varchar(128) NOT NULL DEFAULT '',
    qc_status varchar(24) NOT NULL DEFAULT 'ACCEPTED'
        CHECK (qc_status IN ('PENDING_QC','ACCEPTED','CONDITIONAL_PASS','QUARANTINED','REJECTED_RTV','SCRAP')),
    qc_four_point_score numeric(6,2) NOT NULL DEFAULT 0,
    tracking_mode varchar(24) NOT NULL DEFAULT 'MANUAL_COUNT'
        CHECK (tracking_mode IN ('RFID_TAGGED','MANUAL_COUNT')),
    rfid_epc varchar(64) NOT NULL DEFAULT '',
    bin_location varchar(64) NOT NULL DEFAULT 'MAIN-STORE',
    warehouse_unit varchar(32) NOT NULL DEFAULT 'UNIT-01',
    is_remnant boolean NOT NULL DEFAULT false,
    mill_country_of_origin varchar(64) NOT NULL DEFAULT '',
    compliance_certs text NOT NULL DEFAULT '',
    notes text NOT NULL DEFAULT '',
    updated_by varchar(64) NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (tenant_id, lot_code)
);

CREATE TABLE IF NOT EXISTS public.supplier_purchase_orders_v62 (
    id uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id varchar(64) NOT NULL,
    supplier_po_no varchar(64) NOT NULL,
    supplier_name varchar(160) NOT NULL,
    sku_code varchar(80) NOT NULL,
    ownership_type varchar(32) NOT NULL DEFAULT 'FACTORY_OWNED'
        CHECK (ownership_type IN ('FACTORY_OWNED','BUYER_SUPPLIED_FOC','BUYER_ON_LOAN','CONSIGNMENT')),
    ordered_qty numeric(12,3) NOT NULL CHECK (ordered_qty > 0),
    received_qty numeric(12,3) NOT NULL DEFAULT 0 CHECK (received_qty >= 0),
    uom varchar(24) NOT NULL DEFAULT 'm',
    unit_cost numeric(12,4) NOT NULL DEFAULT 0 CHECK (unit_cost >= 0),
    currency varchar(8) NOT NULL DEFAULT 'USD',
    fx_rate_to_usd numeric(12,6) NOT NULL DEFAULT 1.000000 CHECK (fx_rate_to_usd > 0),
    eta_date date,
    status varchar(24) NOT NULL DEFAULT 'ORDERED'
        CHECK (status IN ('ORDERED','IN_TRANSIT','PARTIAL','RECEIVED','DELAYED','SHORT_CLOSED','CANCELLED')),
    linked_bulletin_id varchar(64) NOT NULL DEFAULT '',
    linked_po_number varchar(64) NOT NULL DEFAULT '',
    supersedes_po_id varchar(64) NOT NULL DEFAULT '',
    shade_approval_required boolean NOT NULL DEFAULT false,
    notes text NOT NULL DEFAULT '',
    updated_by varchar(64) NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (tenant_id, supplier_po_no, sku_code)
);

CREATE TABLE IF NOT EXISTS public.ob_resource_locks_v62 (
    id uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id varchar(64) NOT NULL,
    bulletin_id varchar(64) NOT NULL,
    style_code varchar(64) NOT NULL,
    po_number varchar(64) NOT NULL DEFAULT '',
    buyer varchar(128) NOT NULL DEFAULT '',
    resource_type varchar(24) NOT NULL CHECK (resource_type IN ('MATERIAL','MACHINE','SKILL')),
    resource_key varchar(80) NOT NULL,
    resource_label text NOT NULL DEFAULT '',
    uom varchar(24) NOT NULL DEFAULT 'pcs',
    planned_qty numeric(12,3) NOT NULL DEFAULT 0 CHECK (planned_qty >= 0),
    wastage_pct numeric(5,2) NOT NULL DEFAULT 0 CHECK (wastage_pct >= 0),
    reject_replenish_qty numeric(12,3) NOT NULL DEFAULT 0 CHECK (reject_replenish_qty >= 0),
    locked_qty numeric(12,3) NOT NULL DEFAULT 0 CHECK (locked_qty >= 0),
    issued_qty numeric(12,3) NOT NULL DEFAULT 0 CHECK (issued_qty >= 0),
    lock_tier varchar(16) NOT NULL DEFAULT 'SOFT_LOCK' CHECK (lock_tier IN ('SOFT_LOCK','HARD_LOCK')),
    status varchar(16) NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('ACTIVE','RELEASED','CONSUMED')),
    window_from date NOT NULL DEFAULT CURRENT_DATE,
    window_to date NOT NULL DEFAULT (CURRENT_DATE + INTERVAL '14 days')::date,
    contended boolean NOT NULL DEFAULT false,
    contended_note text NOT NULL DEFAULT '',
    pre_cut_lab_dip_ok boolean NOT NULL DEFAULT false,
    pre_cut_trim_card_ok boolean NOT NULL DEFAULT false,
    pre_cut_pp_sample_ok boolean NOT NULL DEFAULT false,
    updated_by varchar(64) NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (tenant_id, bulletin_id, resource_type, resource_key)
);

CREATE TABLE IF NOT EXISTS public.ob_change_and_overrun_v62 (
    id uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id varchar(64) NOT NULL,
    event_type varchar(32) NOT NULL CHECK (event_type IN (
        'PROD_REJECT_RECUT','STORE_QC_REJECT_RTV','VENDOR_SWITCH','BOM_ECO_SWAP',
        'PO_AMENDMENT','EXCESS_OVERRUN_REQUEST','OVERRIDE_TRANSFER','CYCLE_COUNT_ADJ',
        'SUBCONTRACT_OUTWARD','SUBCONTRACT_INWARD'
    )),
    bulletin_id varchar(64) NOT NULL DEFAULT '',
    style_code varchar(64) NOT NULL DEFAULT '',
    po_number varchar(64) NOT NULL DEFAULT '',
    sku_code varchar(80) NOT NULL DEFAULT '',
    lot_code varchar(80) NOT NULL DEFAULT '',
    qty_delta numeric(12,3) NOT NULL DEFAULT 0,
    extra_pcs integer NOT NULL DEFAULT 0,
    cost_impact_usd numeric(12,2) NOT NULL DEFAULT 0,
    buyer_consent_ref varchar(128) NOT NULL DEFAULT '',
    agreed_unit_price numeric(12,4) NOT NULL DEFAULT 0,
    status varchar(32) NOT NULL DEFAULT 'OPEN'
        CHECK (status IN ('OPEN','REQUESTED_FROM_BUYER','APPROVED','APPLIED','REJECTED')),
    root_cause text NOT NULL DEFAULT '',
    payload jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_by varchar(64) NOT NULL DEFAULT 'system',
    approved_by varchar(64) NOT NULL DEFAULT '',
    approved_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE TABLE IF NOT EXISTS public.inventory_ledger_events_v62 (
    id uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id varchar(64) NOT NULL,
    event_type varchar(32) NOT NULL,
    sku_code varchar(80) NOT NULL DEFAULT '',
    lot_code varchar(80) NOT NULL DEFAULT '',
    bulletin_id varchar(64) NOT NULL DEFAULT '',
    style_code varchar(64) NOT NULL DEFAULT '',
    po_number varchar(64) NOT NULL DEFAULT '',
    qty_delta numeric(12,3) NOT NULL DEFAULT 0,
    uom varchar(24) NOT NULL DEFAULT '',
    ownership_type varchar(32) NOT NULL DEFAULT 'FACTORY_OWNED',
    tracking_mode varchar(24) NOT NULL DEFAULT 'MANUAL_COUNT',
    rfid_epc varchar(64) NOT NULL DEFAULT '',
    actor varchar(64) NOT NULL DEFAULT 'system',
    reason text NOT NULL DEFAULT '',
    metadata jsonb NOT NULL DEFAULT '{}'::jsonb,
    prev_hash varchar(64) NOT NULL DEFAULT '',
    event_hash varchar(64) NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS idx_inv_lots_v62_sku ON public.inventory_lots_v62 (tenant_id, sku_code, qc_status);
CREATE INDEX IF NOT EXISTS idx_sup_po_v62_sku ON public.supplier_purchase_orders_v62 (tenant_id, sku_code, status, eta_date);
CREATE INDEX IF NOT EXISTS idx_ob_locks_v62_res ON public.ob_resource_locks_v62 (tenant_id, status, resource_type, resource_key);
CREATE INDEX IF NOT EXISTS idx_ob_locks_v62_bul ON public.ob_resource_locks_v62 (tenant_id, bulletin_id);
CREATE INDEX IF NOT EXISTS idx_ob_chg_v62_bul ON public.ob_change_and_overrun_v62 (tenant_id, event_type, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_inv_evt_v62_chain ON public.inventory_ledger_events_v62 (tenant_id, created_at DESC);

DO $$
DECLARE
    tbl text;
BEGIN
    FOREACH tbl IN ARRAY ARRAY[
        'inventory_items_v62',
        'material_vendor_options_v62',
        'inventory_lots_v62',
        'supplier_purchase_orders_v62',
        'ob_resource_locks_v62',
        'ob_change_and_overrun_v62',
        'inventory_ledger_events_v62'
    ] LOOP
        EXECUTE format('ALTER TABLE public.%I ENABLE ROW LEVEL SECURITY', tbl);
        EXECUTE format('ALTER TABLE public.%I FORCE ROW LEVEL SECURITY', tbl);
        EXECUTE format('DROP POLICY IF EXISTS tenant_iso_%I ON public.%I', tbl, tbl);
        EXECUTE format('CREATE POLICY tenant_iso_%I ON public.%I USING (tenant_id = current_setting(''app.current_tenant_id'', true)) WITH CHECK (tenant_id = current_setting(''app.current_tenant_id'', true))', tbl, tbl);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON public.%I TO agiparel_app', tbl);
    END LOOP;
END $$;

COMMIT;
