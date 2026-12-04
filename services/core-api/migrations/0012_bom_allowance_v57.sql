-- Author: Sunil Jain, CyberinQ LLC — Separate situational wastage/buffer from base per-garment BOM spec.
BEGIN;
ALTER TABLE IF EXISTS public.order_intake_bom_v5
  ADD COLUMN IF NOT EXISTS allowance_value NUMERIC(10,3) NOT NULL DEFAULT 0,
  ADD COLUMN IF NOT EXISTS allowance_mode  TEXT NOT NULL DEFAULT 'PCT';
COMMIT;
GRANT UPDATE (description, supplier_name, allowance_value, allowance_mode) ON public.order_intake_bom_v5 TO agiparel_app;
