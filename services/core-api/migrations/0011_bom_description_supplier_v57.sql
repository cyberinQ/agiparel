-- Author: Sunil Jain, CyberinQ LLC — Add editable material description & supplier_name to order_intake_bom_v5.
BEGIN;
ALTER TABLE IF EXISTS public.order_intake_bom_v5
  ADD COLUMN IF NOT EXISTS description TEXT NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS supplier_name TEXT NOT NULL DEFAULT '';
COMMIT;
