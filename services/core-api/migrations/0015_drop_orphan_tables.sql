-- Author: Sunil Jain, CyberinQ LLC
-- Drop 20 verified-empty tables with zero references in Go services, tests, or contract scripts.
BEGIN;

DROP TABLE IF EXISTS public.style_assembly_dag;
DROP TABLE IF EXISTS public.operation_master;
DROP TABLE IF EXISTS public.bom_trim_requirements;
DROP TABLE IF EXISTS public.carton_pack_manifests;
DROP TABLE IF EXISTS public.costing_capacity_checks_v52;
DROP TABLE IF EXISTS public.costing_cost_lines_v52;
DROP TABLE IF EXISTS public.costing_daily_ramps_v52;
DROP TABLE IF EXISTS public.costing_machine_checks_v52;
DROP TABLE IF EXISTS public.costing_material_checks_v52;
DROP TABLE IF EXISTS public.costing_skill_checks_v52;
DROP TABLE IF EXISTS public.cut_lay_rolls;
DROP TABLE IF EXISTS public.document_assertions_v65;
DROP TABLE IF EXISTS public.hangtag_binds;
DROP TABLE IF EXISTS public.ocr_records;
DROP TABLE IF EXISTS public.order_sku_matrix;
DROP TABLE IF EXISTS public.plant_hardware_assets;
DROP TABLE IF EXISTS public.post_sewing_processes;
DROP TABLE IF EXISTS public.store_issuances;
DROP TABLE IF EXISTS public.workforce_oidc_requests_v16;
DROP TABLE IF EXISTS s02_device.registered_devices;

COMMIT;
