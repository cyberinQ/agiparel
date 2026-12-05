-- Author: Sunil Jain, CyberinQ LLC
-- Production hardening:
-- 1. Enable RLS on tables that had FORCE RLS or missing RLS.
-- 2. Enforce single active revision per (tenant_id, po_number, style_code) in order_intakes_v5.
BEGIN;

-- 1. Close RLS gaps on v45 provenance tables (policies already exist) and orphan operation_master
ALTER TABLE IF EXISTS public.aerolake_mesh_contracts_v45 ENABLE ROW LEVEL SECURITY;
ALTER TABLE IF EXISTS public.garment_provenance_stories_v45 ENABLE ROW LEVEL SECURITY;

DO $$
BEGIN
  IF to_regclass('public.operation_master') IS NOT NULL THEN
    ALTER TABLE public.operation_master ENABLE ROW LEVEL SECURITY;
    IF NOT EXISTS (
      SELECT 1 FROM pg_policies
      WHERE schemaname = 'public' AND tablename = 'operation_master' AND policyname = 'rls_operation_master_ro'
    ) THEN
      CREATE POLICY rls_operation_master_ro ON public.operation_master
        FOR SELECT TO agiparel_app USING (true);
    END IF;
    REVOKE INSERT, UPDATE, DELETE ON public.operation_master FROM agiparel_app;
  END IF;
END $$;

-- 2. Add atomic supersession columns to order_intakes_v5
ALTER TABLE IF EXISTS public.order_intakes_v5
  ADD COLUMN IF NOT EXISTS is_current BOOLEAN NOT NULL DEFAULT true,
  ADD COLUMN IF NOT EXISTS superseded_by TEXT;

-- Backfill: keep only the latest captured_at per (tenant_id, po_number, style_code) as is_current = true
WITH ranked AS (
  SELECT id,
         FIRST_VALUE(id) OVER (
           PARTITION BY tenant_id, po_number, style_code
           ORDER BY captured_at DESC, id DESC
         ) AS latest_id,
         ROW_NUMBER() OVER (
           PARTITION BY tenant_id, po_number, style_code
           ORDER BY captured_at DESC, id DESC
         ) AS rn
  FROM public.order_intakes_v5
)
UPDATE public.order_intakes_v5 o
SET is_current = false,
    superseded_by = r.latest_id
FROM ranked r
WHERE o.id = r.id
  AND r.rn > 1
  AND o.is_current = true;

-- Trigger: any new current PO intake atomically supersedes prior current row for the same (tenant, PO, style)
CREATE OR REPLACE FUNCTION public.fn_order_intakes_v5_supersede()
RETURNS TRIGGER
LANGUAGE plpgsql
SECURITY DEFINER
AS $$
BEGIN
  IF NEW.is_current THEN
    UPDATE public.order_intakes_v5
       SET is_current = false,
           superseded_by = NEW.id
     WHERE tenant_id = NEW.tenant_id
       AND po_number = NEW.po_number
       AND style_code = NEW.style_code
       AND is_current = true
       AND id <> NEW.id;
  END IF;
  RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS trg_order_intakes_v5_supersede ON public.order_intakes_v5;
CREATE TRIGGER trg_order_intakes_v5_supersede
  BEFORE INSERT ON public.order_intakes_v5
  FOR EACH ROW
  EXECUTE FUNCTION public.fn_order_intakes_v5_supersede();

-- Partial unique index: guarantees zero duplicate active POs at the database level
CREATE UNIQUE INDEX IF NOT EXISTS uq_order_intakes_v5_current
  ON public.order_intakes_v5 (tenant_id, po_number, style_code)
  WHERE is_current = true;

COMMIT;
