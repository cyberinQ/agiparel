-- Author: Sunil Jain, CyberinQ LLC
-- Migration 0028: OB Validity Window (valid_from, valid_to, allowed_duration_minutes, order_qty)
-- and Dynamic RFID Reader Service Registry & Scan-Mode Wiring (v67).

BEGIN;

-- 1. Extend operation_bulletins_v59 with validity dates, allowed duration, and PO order quantity
ALTER TABLE public.operation_bulletins_v59
    ADD COLUMN IF NOT EXISTS valid_from timestamptz,
    ADD COLUMN IF NOT EXISTS valid_to timestamptz,
    ADD COLUMN IF NOT EXISTS allowed_duration_minutes integer NOT NULL DEFAULT 0 CHECK (allowed_duration_minutes >= 0),
    ADD COLUMN IF NOT EXISTS order_qty integer NOT NULL DEFAULT 0 CHECK (order_qty >= 0);

-- 2. Dynamic RFID Reader Service Registry & Scan-Mode Wiring (readers go IN_SERVICE / OUT_OF_SERVICE dynamically)
CREATE TABLE IF NOT EXISTS public.rfid_readers_v67 (
    id                 uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id          varchar(64) NOT NULL,
    reader_id          varchar(64) NOT NULL,
    reader_type        varchar(16) NOT NULL DEFAULT 'NFC' CHECK (reader_type IN ('NFC', 'UHF')),
    status             varchar(24) NOT NULL DEFAULT 'IN_SERVICE' CHECK (status IN ('IN_SERVICE', 'OUT_OF_SERVICE', 'MAINTENANCE')),
    station_id         varchar(64) NOT NULL DEFAULT '',
    operation_id       varchar(64) NOT NULL DEFAULT '',
    bulletin_id        uuid,
    scan_mode          varchar(32) NOT NULL DEFAULT 'IDLE'
        CHECK (scan_mode IN ('IDLE', 'SINGLE_BUNDLE', 'BUNDLE_WITH_BUNDLE', 'BUNDLE_TO_SINGLE', 'SINGLE_PC', 'VALIDATE')),
    notes              text NOT NULL DEFAULT '',
    last_heartbeat_at  timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at         timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (tenant_id, reader_id)
);

CREATE INDEX IF NOT EXISTS idx_rfid_readers_v67_tenant_status
    ON public.rfid_readers_v67 (tenant_id, status, reader_type, reader_id);

ALTER TABLE public.rfid_readers_v67 ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.rfid_readers_v67 FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS tenant_iso_rfid_readers_v67 ON public.rfid_readers_v67;
CREATE POLICY tenant_iso_rfid_readers_v67 ON public.rfid_readers_v67
    USING (tenant_id = current_setting('app.current_tenant_id', true))
    WITH CHECK (tenant_id = current_setting('app.current_tenant_id', true));

GRANT SELECT, INSERT, UPDATE, DELETE ON public.rfid_readers_v67 TO agiparel_app;

COMMIT;
