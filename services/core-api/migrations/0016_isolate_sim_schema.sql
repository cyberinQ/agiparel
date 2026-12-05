-- Author: Sunil Jain, CyberinQ LLC
-- Isolate all 16 simulation tables (*_sim_*) out of public into a dedicated sim schema.
-- Production deployments can revoke USAGE on schema sim without touching public.
BEGIN;

CREATE SCHEMA IF NOT EXISTS sim;
GRANT USAGE ON SCHEMA sim TO agiparel_app;

DO $$
DECLARE
  t TEXT;
  sim_tables TEXT[] := ARRAY[
    'intel_sim_snapshots_v12',
    'pack_sim_cartons_v11',
    'pack_sim_events_v11',
    'pack_sim_items_v11',
    'pack_sim_manifest_cartons_v11',
    'pack_sim_manifests_v11',
    'qc_sim_buyer_bindings_v10',
    'qc_sim_events_v10',
    'qc_sim_routes_v10',
    'qc_sim_units_v10',
    'sew_sim_credits_v9',
    'sew_sim_cycle_inputs_v9',
    'sew_sim_cycles_v9',
    'sew_sim_events_v9',
    'sew_sim_operations_v9',
    'sew_sim_scans_v9'
  ];
BEGIN
  FOREACH t IN ARRAY sim_tables LOOP
    IF to_regclass('public.' || t) IS NOT NULL THEN
      EXECUTE format('ALTER TABLE public.%I SET SCHEMA sim', t);
    END IF;
  END LOOP;
END $$;

ALTER ROLE agiparel_app SET search_path = public, sim;

COMMIT;
