-- Author: Sunil Jain, CyberinQ LLC
-- Migration 0019: Support per-color BOM entries on order_intake_bom_v5.
BEGIN;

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
