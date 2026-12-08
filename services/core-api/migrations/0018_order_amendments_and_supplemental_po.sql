-- Author: Sunil Jain, CyberinQ LLC
-- Migration 0018:
--   1. Link supplemental/follow-on POs via parent_intake_id on order_intakes_v5.
--   2. Append-only, RLS-enforced order_amendments_v58 for post-intake/post-confirm
--      quantity increases (excess BOM consumption) and partial cancellations.
BEGIN;

ALTER TABLE IF EXISTS public.order_intakes_v5
  ADD COLUMN IF NOT EXISTS parent_intake_id text;

CREATE TABLE IF NOT EXISTS public.order_amendments_v58 (
  id uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
  tenant_id varchar(64) NOT NULL,
  intake_id text NOT NULL,
  po_number varchar(64) NOT NULL,
  style_code varchar(64) NOT NULL,
  kind varchar(32) NOT NULL CHECK (kind IN ('INCREASE_EXCESS_BOM','INCREASE_BUYER_ADD','DECREASE_CANCEL','SUPPLEMENTAL_PO')),
  supplemental_intake_id text,
  delta_qty bigint NOT NULL CHECK (delta_qty <> 0),
  effective_qty bigint NOT NULL CHECK (effective_qty > 0),
  floor_protected_qty bigint NOT NULL DEFAULT 0 CHECK (floor_protected_qty >= 0),
  excess_bom_item varchar(128) NOT NULL DEFAULT '',
  excess_bom_qty numeric(18,4) NOT NULL DEFAULT 0 CHECK (excess_bom_qty >= 0),
  buyer_ref varchar(128) NOT NULL,
  reason text NOT NULL CHECK (length(btrim(reason)) >= 12),
  created_by varchar(64) NOT NULL,
  created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  UNIQUE (tenant_id, id)
);

ALTER TABLE IF EXISTS public.order_amendments_v58 ENABLE ROW LEVEL SECURITY;
ALTER TABLE IF EXISTS public.order_amendments_v58 FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_iso_order_amendments_v58 ON public.order_amendments_v58;
CREATE POLICY tenant_iso_order_amendments_v58 ON public.order_amendments_v58
  USING (tenant_id = current_setting('app.current_tenant_id', true))
  WITH CHECK (tenant_id = current_setting('app.current_tenant_id', true));

GRANT SELECT, INSERT ON public.order_amendments_v58 TO agiparel_app;
GRANT UPDATE (parent_intake_id) ON public.order_intakes_v5 TO agiparel_app;

COMMIT;
