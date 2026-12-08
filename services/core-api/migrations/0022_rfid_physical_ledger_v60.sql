-- Author: Sunil Jain, CyberinQ LLC
-- Migration 0022: End-to-End Reusable Physical RFID Ledger & Movement Audit (v60).
-- Extends public.rfid_tag_lifecycle_v56 non-destructively for trims, sub-assemblies,
-- trolleys, style/color/size/UOM, reusable flag, and live Operation Bulletin reader/op
-- location tracking, and adds server-persisted public.rfid_movement_events_v60.
BEGIN;

ALTER TABLE IF EXISTS public.rfid_tag_lifecycle_v56
    ADD COLUMN IF NOT EXISTS reusable boolean NOT NULL DEFAULT true,
    ADD COLUMN IF NOT EXISTS human_code text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS style_code text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS color_code text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS size_code text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS uom text NOT NULL DEFAULT 'PCS',
    ADD COLUMN IF NOT EXISTS bulletin_id uuid,
    ADD COLUMN IF NOT EXISTS current_operation_id text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS current_reader_id text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS current_station_id text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS tracking_mode text NOT NULL DEFAULT 'BUNDLE_ALONE',
    ADD COLUMN IF NOT EXISTS last_seen_at timestamptz,
    ADD COLUMN IF NOT EXISTS notes text NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_rfid_tag_lifecycle_v56_po_style
    ON public.rfid_tag_lifecycle_v56 (tenant_id, po_number, style_code, status);

CREATE INDEX IF NOT EXISTS idx_rfid_tag_lifecycle_v56_bulletin
    ON public.rfid_tag_lifecycle_v56 (tenant_id, bulletin_id, current_operation_id)
    WHERE bulletin_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS public.rfid_movement_events_v60 (
    id uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id text NOT NULL,
    epc_hex text NOT NULL,
    event_type text NOT NULL CHECK (event_type IN (
        'COMMISSION', 'MAP', 'EDIT_CONFIG', 'REASSIGN', 'REMAP',
        'SPLIT', 'COMBINE', 'SCAN_MOVE', 'COUNT_VERIFY',
        'RETURN_UNUSED', 'RECOVER', 'RETIRE'
    )),
    from_status text NOT NULL DEFAULT '',
    to_status text NOT NULL DEFAULT '',
    target_type text NOT NULL DEFAULT '',
    target_id text NOT NULL DEFAULT '',
    po_number text NOT NULL DEFAULT '',
    style_code text NOT NULL DEFAULT '',
    bulletin_id uuid,
    operation_id text NOT NULL DEFAULT '',
    reader_id text NOT NULL DEFAULT '',
    station_id text NOT NULL DEFAULT '',
    zone text NOT NULL DEFAULT '',
    qty numeric(14,3),
    uom text NOT NULL DEFAULT 'PCS',
    tracking_mode text NOT NULL DEFAULT '',
    related_epcs jsonb NOT NULL DEFAULT '[]'::jsonb,
    actor_id text NOT NULL DEFAULT '',
    reason text NOT NULL DEFAULT '',
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS idx_rfid_movement_events_v60_recent
    ON public.rfid_movement_events_v60 (tenant_id, recorded_at DESC);

CREATE INDEX IF NOT EXISTS idx_rfid_movement_events_v60_epc
    ON public.rfid_movement_events_v60 (tenant_id, epc_hex, recorded_at DESC);

CREATE INDEX IF NOT EXISTS idx_rfid_movement_events_v60_bulletin
    ON public.rfid_movement_events_v60 (tenant_id, bulletin_id, operation_id, recorded_at DESC)
    WHERE bulletin_id IS NOT NULL;

ALTER TABLE public.rfid_movement_events_v60 ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.rfid_movement_events_v60 FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS rfid_movement_events_v60_tenant_isolation ON public.rfid_movement_events_v60;
CREATE POLICY rfid_movement_events_v60_tenant_isolation ON public.rfid_movement_events_v60
    USING (tenant_id = current_setting('app.current_tenant_id', true))
    WITH CHECK (tenant_id = current_setting('app.current_tenant_id', true));

GRANT SELECT, INSERT, UPDATE, DELETE ON public.rfid_movement_events_v60 TO agiparel_app;

COMMIT;
