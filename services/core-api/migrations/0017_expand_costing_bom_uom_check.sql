-- Author: Sunil Jain, CyberinQ LLC
-- Align costing_bom_lines_v52_uom_check with pkg/costing/uom.go canonical SI/MKS/FPS/discrete UOM registry.
BEGIN;

ALTER TABLE IF EXISTS public.costing_bom_lines_v52
  DROP CONSTRAINT IF EXISTS costing_bom_lines_v52_uom_check;

ALTER TABLE IF EXISTS public.costing_bom_lines_v52
  ADD CONSTRAINT costing_bom_lines_v52_uom_check
  CHECK (uom IN (
    'M','CM','MM','IN','FT','YD',
    'KG','G','OZ','LB',
    'SQM','SQFT','SQYD',
    'PCS','DZ','GROSS',
    'CONE','SET','ROLL','PAIR'
  ));

COMMIT;
