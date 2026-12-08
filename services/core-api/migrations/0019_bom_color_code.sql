-- Author: Sunil Jain, CyberinQ LLC
-- Migration 0019: Support per-color BOM entries on order_intake_bom_v5.
BEGIN;

ALTER TABLE IF EXISTS public.order_intake_bom_v5
  ADD COLUMN IF NOT EXISTS color_code varchar(64) NOT NULL DEFAULT '';

COMMIT;
