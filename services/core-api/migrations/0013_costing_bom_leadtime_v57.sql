-- Author: Sunil Jain, CyberinQ LLC — Persist per-BOM supplier lead time for FR-5 material feasibility.
BEGIN;
ALTER TABLE IF EXISTS public.costing_bom_lines_v52
  ADD COLUMN IF NOT EXISTS lead_time_days INTEGER NOT NULL DEFAULT 21 CHECK (lead_time_days >= 0);
COMMIT;
