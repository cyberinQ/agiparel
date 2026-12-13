-- Author: Sunil Jain, CyberinQ LLC
-- Migration 0029: Complete Operation Bulletin PRD Schema (v70)
-- Covers multi-factory tenancy, 7-state + revision/cancel/withdraw lifecycle,
-- 5-role RBAC + Separation-of-Duties user accounts, all 13 soft-deactivate master tables,
-- IE per-factory settings, Cutting allowed Left/Right bundle joins, idempotent RFID/NFC/Card
-- reader events with repeat-tap prevention, operator card sessions, external downtime bridge,
-- checker manual-tap inspections & alteration loop, in-app notifications, and append-only audit trail.

BEGIN;

-- ============================================================================
-- 1. Extend public.operation_bulletins_v59 for full PRD Header, Multi-Line & 7-State Lifecycle
-- ============================================================================
ALTER TABLE public.operation_bulletins_v59
    DROP CONSTRAINT IF EXISTS operation_bulletins_v59_status_check;

ALTER TABLE public.operation_bulletins_v59
    ADD CONSTRAINT operation_bulletins_v59_status_check
    CHECK (status IN (
        'DRAFT',
        'SUBMITTED',
        'MANAGER_REVIEWED',
        'RETURNED',
        'APPROVED',
        'IN_PRODUCTION',
        'CHANGE_FOR_APPROVAL',
        'COMPLETED',
        'CANCELLED',
        'WITHDRAWN'
    ));

ALTER TABLE public.operation_bulletins_v59
    ADD COLUMN IF NOT EXISTS bulletin_code varchar(32) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS factory_id varchar(64) NOT NULL DEFAULT 'FAC-01',
    ADD COLUMN IF NOT EXISTS line_id varchar(64) NOT NULL DEFAULT 'LINE-01',
    ADD COLUMN IF NOT EXISTS product_type_id varchar(64) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS cutting_allowance_pct numeric(6,2) NOT NULL DEFAULT 0
        CHECK (cutting_allowance_pct >= 0 AND cutting_allowance_pct <= 100),
    ADD COLUMN IF NOT EXISTS planned_cut_qty integer NOT NULL DEFAULT 0
        CHECK (planned_cut_qty >= 0),
    ADD COLUMN IF NOT EXISTS target_per_hour numeric(10,2) NOT NULL DEFAULT 0
        CHECK (target_per_hour >= 0),
    ADD COLUMN IF NOT EXISTS startup_hours numeric(8,2) NOT NULL DEFAULT 0
        CHECK (startup_hours >= 0),
    ADD COLUMN IF NOT EXISTS working_hours_per_day numeric(6,2) NOT NULL DEFAULT 8.00
        CHECK (working_hours_per_day > 0 AND working_hours_per_day <= 24),
    ADD COLUMN IF NOT EXISTS total_planned_hours integer NOT NULL DEFAULT 0
        CHECK (total_planned_hours >= 0),
    ADD COLUMN IF NOT EXISTS delivery_date date,
    ADD COLUMN IF NOT EXISTS working_calendar jsonb NOT NULL DEFAULT '{}'::jsonb,
    ADD COLUMN IF NOT EXISTS line_plans jsonb NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS rejection_comment text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS parent_approved_id uuid,
    ADD COLUMN IF NOT EXISTS proposed_by varchar(64) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS proposed_at timestamptz,
    ADD COLUMN IF NOT EXISTS released_at timestamptz,
    ADD COLUMN IF NOT EXISTS cancel_reason text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS cancelled_by varchar(64) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS cancelled_at timestamptz;

CREATE INDEX IF NOT EXISTS idx_operation_bulletins_v59_factory_line_status
    ON public.operation_bulletins_v59 (tenant_id, factory_id, line_id, status, valid_from, valid_to);

CREATE INDEX IF NOT EXISTS idx_operation_bulletins_v59_bulletin_code
    ON public.operation_bulletins_v59 (tenant_id, factory_id, bulletin_code);

-- Ensure operation_bulletin_v69_meta has formal DDL, factory_id, RLS, and GRANT
CREATE TABLE IF NOT EXISTS public.operation_bulletin_v69_meta (
    tenant_id      text NOT NULL,
    bulletin_id    uuid NOT NULL,
    review_comment text NOT NULL DEFAULT '',
    calendar_plan  jsonb NOT NULL DEFAULT '{}'::jsonb,
    line_plans     jsonb NOT NULL DEFAULT '[]'::jsonb,
    updated_at     timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (tenant_id, bulletin_id)
);

ALTER TABLE public.operation_bulletin_v69_meta
    ADD COLUMN IF NOT EXISTS factory_id varchar(64) NOT NULL DEFAULT 'FAC-01';

-- ============================================================================
-- 2. Extend Existing Master Tables for PRD Fields, Multi-Factory & Soft-Deactivate
-- ============================================================================

-- 2a. Operation Master (ob_master_operations_v61)
ALTER TABLE public.ob_master_operations_v61
    ADD COLUMN IF NOT EXISTS factory_id varchar(64) NOT NULL DEFAULT 'FAC-01',
    ADD COLUMN IF NOT EXISTS product_type_id varchar(64) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS capable_machine_types text[] NOT NULL DEFAULT ARRAY[]::text[],
    ADD COLUMN IF NOT EXISTS desired_sam numeric(8,2),
    ADD COLUMN IF NOT EXISTS best_sam_achieved numeric(8,2) NOT NULL DEFAULT 0
        CHECK (best_sam_achieved >= 0),
    ADD COLUMN IF NOT EXISTS average_sam numeric(8,2) NOT NULL DEFAULT 0
        CHECK (average_sam >= 0),
    ADD COLUMN IF NOT EXISTS sam_sample_count integer NOT NULL DEFAULT 0
        CHECK (sam_sample_count >= 0),
    ADD COLUMN IF NOT EXISTS total_actual_minutes numeric(14,2) NOT NULL DEFAULT 0
        CHECK (total_actual_minutes >= 0),
    ADD COLUMN IF NOT EXISTS total_actual_pieces bigint NOT NULL DEFAULT 0
        CHECK (total_actual_pieces >= 0),
    ADD COLUMN IF NOT EXISTS tracking_mode varchar(24) NOT NULL DEFAULT 'NFC_BUNDLE'
        CHECK (tracking_mode IN ('NFC_BUNDLE', 'NFC_JOIN', 'UHF_SINGLE_PIECE', 'INLINE_CHECK', 'ENDLINE_CHECK')),
    ADD COLUMN IF NOT EXISTS join_input_part_a varchar(80) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS join_input_part_b varchar(80) NOT NULL DEFAULT '';

-- 2b. Operator Master (workers) + Efficiency Tables
ALTER TABLE public.workers
    ADD COLUMN IF NOT EXISTS factory_id varchar(64) NOT NULL DEFAULT 'FAC-01',
    ADD COLUMN IF NOT EXISTS operator_type varchar(32) NOT NULL DEFAULT 'MACHINE_OPERATOR'
        CHECK (operator_type IN ('MACHINE_OPERATOR', 'HAND_OPERATOR', 'IRON_OPERATOR', 'INLINE_CHECKER', 'ENDLINE_CHECKER')),
    ADD COLUMN IF NOT EXISTS status varchar(24) NOT NULL DEFAULT 'ACTIVE'
        CHECK (status IN ('ACTIVE', 'ON_LEAVE', 'LEFT', 'INACTIVE')),
    ADD COLUMN IF NOT EXISTS rfid_card_id varchar(64) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS active boolean NOT NULL DEFAULT true;

ALTER TABLE public.operator_efficiency_summary_v65
    ADD COLUMN IF NOT EXISTS factory_id varchar(64) NOT NULL DEFAULT 'FAC-01',
    ADD COLUMN IF NOT EXISTS active boolean NOT NULL DEFAULT true;

ALTER TABLE public.operator_efficiency_history_v65
    ADD COLUMN IF NOT EXISTS factory_id varchar(64) NOT NULL DEFAULT 'FAC-01',
    ADD COLUMN IF NOT EXISTS bulletin_id uuid;

-- 2c. Machine Master (machine_roster)
ALTER TABLE public.machine_roster
    DROP CONSTRAINT IF EXISTS machine_roster_status_check;

ALTER TABLE public.machine_roster
    ADD CONSTRAINT machine_roster_status_check
    CHECK (status IN ('ACTIVE', 'WORKING', 'IDLE', 'BREAKDOWN', 'UNDER_REPAIR', 'MAINTENANCE', 'INACTIVE'));

ALTER TABLE public.machine_roster
    ADD COLUMN IF NOT EXISTS factory_id varchar(64) NOT NULL DEFAULT 'FAC-01',
    ADD COLUMN IF NOT EXISTS machine_type_id varchar(64) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS active boolean NOT NULL DEFAULT true;

-- 2d. Reader Master (rfid_readers_v67)
ALTER TABLE public.rfid_readers_v67
    DROP CONSTRAINT IF EXISTS rfid_readers_v67_status_check;

ALTER TABLE public.rfid_readers_v67
    ADD CONSTRAINT rfid_readers_v67_status_check
    CHECK (status IN ('IN_SERVICE', 'WORKING', 'OUT_OF_SERVICE', 'FAULTY', 'MAINTENANCE', 'INACTIVE'));

ALTER TABLE public.rfid_readers_v67
    ADD COLUMN IF NOT EXISTS factory_id varchar(64) NOT NULL DEFAULT 'FAC-01',
    ADD COLUMN IF NOT EXISTS operator_id varchar(64) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS active boolean NOT NULL DEFAULT true;

-- 2e. Tag Master (rfid_tag_lifecycle_v56)
ALTER TABLE public.rfid_tag_lifecycle_v56
    ADD COLUMN IF NOT EXISTS factory_id varchar(64) NOT NULL DEFAULT 'FAC-01',
    ADD COLUMN IF NOT EXISTS bundle_number varchar(64) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS part_code varchar(80) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS part_side varchar(16) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS bundle_family_id varchar(64) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS line_id varchar(64) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS completed_operations jsonb NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS tag_lifecycle_state varchar(24) NOT NULL DEFAULT 'REUSABLE'
        CHECK (tag_lifecycle_state IN ('ACTIVE', 'FINISHED', 'REUSABLE', 'INACTIVE')),
    ADD COLUMN IF NOT EXISTS active boolean NOT NULL DEFAULT true;

-- ============================================================================
-- 3. Multi-Factory & 5-Role RBAC User Registry
-- ============================================================================
CREATE TABLE IF NOT EXISTS public.ob_factories_v70 (
    id          uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id   varchar(64) NOT NULL,
    factory_id  varchar(64) NOT NULL,
    name        varchar(160) NOT NULL,
    address     text NOT NULL DEFAULT '',
    timezone    varchar(64) NOT NULL DEFAULT 'Asia/Kolkata',
    active      boolean NOT NULL DEFAULT true,
    created_at  timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at  timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (tenant_id, factory_id)
);

CREATE TABLE IF NOT EXISTS public.ob_users_v70 (
    id                   uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id            varchar(64) NOT NULL,
    user_id              varchar(64) NOT NULL,
    username             varchar(128) NOT NULL,
    display_name         varchar(160) NOT NULL DEFAULT '',
    email                varchar(160) NOT NULL DEFAULT '',
    roles                text[] NOT NULL DEFAULT ARRAY['VIEWER']::text[],
    allowed_factory_ids  text[] NOT NULL DEFAULT ARRAY['FAC-01']::text[],
    active               boolean NOT NULL DEFAULT true,
    updated_by           varchar(64) NOT NULL DEFAULT 'system',
    created_at           timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at           timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (tenant_id, user_id)
);

-- ============================================================================
-- 4. Remaining PRD Master Lists (Lines, Product Types, Sections, Machine Types,
--    Holiday Calendar, Fault Types, and IE Settings) — All Soft-Deactivate Only
-- ============================================================================
CREATE TABLE IF NOT EXISTS public.ob_lines_v70 (
    id                     uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id              varchar(64) NOT NULL,
    factory_id             varchar(64) NOT NULL DEFAULT 'FAC-01',
    line_id                varchar(64) NOT NULL,
    name                   varchar(160) NOT NULL,
    workstation_count      integer NOT NULL DEFAULT 36 CHECK (workstation_count >= 1),
    default_working_hours  numeric(5,2) NOT NULL DEFAULT 8.00 CHECK (default_working_hours > 0 AND default_working_hours <= 24),
    notes                  text NOT NULL DEFAULT '',
    active                 boolean NOT NULL DEFAULT true,
    updated_by             varchar(64) NOT NULL DEFAULT 'system',
    created_at             timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at             timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (tenant_id, factory_id, line_id)
);

CREATE TABLE IF NOT EXISTS public.ob_product_types_v70 (
    id               uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id        varchar(64) NOT NULL,
    factory_id       varchar(64) NOT NULL DEFAULT 'FAC-01',
    product_type_id  varchar(64) NOT NULL,
    name             varchar(160) NOT NULL,
    description      text NOT NULL DEFAULT '',
    active           boolean NOT NULL DEFAULT true,
    updated_by       varchar(64) NOT NULL DEFAULT 'system',
    created_at       timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at       timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (tenant_id, factory_id, product_type_id)
);

CREATE TABLE IF NOT EXISTS public.ob_sections_v70 (
    id           uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id    varchar(64) NOT NULL,
    factory_id   varchar(64) NOT NULL DEFAULT 'FAC-01',
    section_id   varchar(64) NOT NULL,
    name         varchar(160) NOT NULL,
    stage_order  integer NOT NULL DEFAULT 30,
    active       boolean NOT NULL DEFAULT true,
    updated_by   varchar(64) NOT NULL DEFAULT 'system',
    created_at   timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at   timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (tenant_id, factory_id, section_id)
);

CREATE TABLE IF NOT EXISTS public.ob_machine_types_v70 (
    id               uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id        varchar(64) NOT NULL,
    factory_id       varchar(64) NOT NULL DEFAULT 'FAC-01',
    machine_type_id  varchar(64) NOT NULL,
    name             varchar(160) NOT NULL,
    canonical_class  varchar(80) NOT NULL DEFAULT '',
    is_manual        boolean NOT NULL DEFAULT false,
    active           boolean NOT NULL DEFAULT true,
    updated_by       varchar(64) NOT NULL DEFAULT 'system',
    created_at       timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at       timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (tenant_id, factory_id, machine_type_id)
);

CREATE TABLE IF NOT EXISTS public.ob_holiday_calendar_v70 (
    id             uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id      varchar(64) NOT NULL,
    factory_id     varchar(64) NOT NULL DEFAULT 'FAC-01',
    holiday_date   date NOT NULL,
    description    varchar(200) NOT NULL DEFAULT '',
    is_weekly_off  boolean NOT NULL DEFAULT false,
    active         boolean NOT NULL DEFAULT true,
    updated_by     varchar(64) NOT NULL DEFAULT 'system',
    created_at     timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at     timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (tenant_id, factory_id, holiday_date)
);

CREATE TABLE IF NOT EXISTS public.ob_fault_types_v70 (
    id                     uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id              varchar(64) NOT NULL,
    factory_id             varchar(64) NOT NULL DEFAULT 'FAC-01',
    fault_type_id          varchar(64) NOT NULL,
    code                   varchar(32) NOT NULL DEFAULT '',
    description            varchar(240) NOT NULL,
    severity               varchar(24) NOT NULL DEFAULT 'MAJOR'
        CHECK (severity IN ('MINOR', 'MAJOR', 'CRITICAL')),
    applicable_operations  text[] NOT NULL DEFAULT ARRAY['ALL']::text[],
    active                 boolean NOT NULL DEFAULT true,
    updated_by             varchar(64) NOT NULL DEFAULT 'system',
    created_at             timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at             timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (tenant_id, factory_id, fault_type_id)
);

CREATE TABLE IF NOT EXISTS public.ob_ie_settings_v70 (
    id                      uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id               varchar(64) NOT NULL,
    factory_id              varchar(64) NOT NULL DEFAULT 'FAC-01',
    second_op_pct           numeric(5,2) NOT NULL DEFAULT 85.00 CHECK (second_op_pct > 0 AND second_op_pct <= 100),
    third_op_pct            numeric(5,2) NOT NULL DEFAULT 75.00 CHECK (third_op_pct > 0 AND third_op_pct <= 100),
    green_min_pct           numeric(5,2) NOT NULL DEFAULT 85.00 CHECK (green_min_pct > 0 AND green_min_pct <= 100),
    amber_min_pct           numeric(5,2) NOT NULL DEFAULT 60.00 CHECK (amber_min_pct >= 0 AND amber_min_pct <= 100),
    default_eff_pct         numeric(5,2) NOT NULL DEFAULT 75.00 CHECK (default_eff_pct > 0 AND default_eff_pct <= 200),
    min_steady_sam_minutes  numeric(6,2) NOT NULL DEFAULT 60.00 CHECK (min_steady_sam_minutes > 0),
    weekly_off_days         integer[] NOT NULL DEFAULT ARRAY[0]::integer[],
    updated_by              varchar(64) NOT NULL DEFAULT 'system',
    updated_at              timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (tenant_id, factory_id)
);

-- ============================================================================
-- 5. Cutting Department Allowed Part Joins (Left/Right NFC Bundle-to-Bundle Validation)
-- ============================================================================
CREATE TABLE IF NOT EXISTS public.ob_allowed_joins_v70 (
    id                    uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id             varchar(64) NOT NULL,
    factory_id            varchar(64) NOT NULL DEFAULT 'FAC-01',
    style_code            varchar(64) NOT NULL,
    po_number             varchar(64) NOT NULL DEFAULT '',
    operation_id          varchar(64) NOT NULL,
    larger_part_code      varchar(80) NOT NULL,
    larger_part_side      varchar(16) NOT NULL DEFAULT 'NONE'
        CHECK (larger_part_side IN ('NONE', 'LEFT', 'RIGHT')),
    smaller_part_code     varchar(80) NOT NULL,
    smaller_part_side     varchar(16) NOT NULL DEFAULT 'NONE'
        CHECK (smaller_part_side IN ('NONE', 'LEFT', 'RIGHT')),
    output_assembly_code  varchar(80) NOT NULL DEFAULT '',
    active                boolean NOT NULL DEFAULT true,
    created_by            varchar(64) NOT NULL DEFAULT 'cutting',
    created_at            timestamptz NOT NULL DEFAULT clock_timestamp(),
    updated_at            timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (
        tenant_id, factory_id, style_code, po_number, operation_id,
        larger_part_code, larger_part_side, smaller_part_code, smaller_part_side
    )
);

-- ============================================================================
-- 6. Real-Time RFID/NFC/Operator-Card Sessions, Idempotent Reader Events & Downtime Bridge
-- ============================================================================
CREATE TABLE IF NOT EXISTS public.ob_operator_work_sessions_v70 (
    id                         uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id                  varchar(64) NOT NULL,
    factory_id                 varchar(64) NOT NULL DEFAULT 'FAC-01',
    operator_id                varchar(64) NOT NULL,
    operator_card_id           varchar(64) NOT NULL DEFAULT '',
    reader_id                  varchar(64) NOT NULL,
    workstation_id             varchar(64) NOT NULL DEFAULT '',
    bulletin_id                uuid,
    line_id                    varchar(64) NOT NULL DEFAULT '',
    operation_id               varchar(64) NOT NULL DEFAULT '',
    started_at                 timestamptz NOT NULL DEFAULT clock_timestamp(),
    ended_at                   timestamptz,
    break_minutes              numeric(8,2) NOT NULL DEFAULT 0 CHECK (break_minutes >= 0),
    external_downtime_minutes  numeric(8,2) NOT NULL DEFAULT 0 CHECK (external_downtime_minutes >= 0),
    net_worked_minutes         numeric(10,2) NOT NULL DEFAULT 0 CHECK (net_worked_minutes >= 0),
    pieces_credited            integer NOT NULL DEFAULT 0 CHECK (pieces_credited >= 0),
    status                     varchar(16) NOT NULL DEFAULT 'OPEN'
        CHECK (status IN ('OPEN', 'CLOSED')),
    updated_at                 timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS idx_ob_op_work_sessions_v70_open
    ON public.ob_operator_work_sessions_v70 (tenant_id, factory_id, operator_id, reader_id, status);

CREATE TABLE IF NOT EXISTS public.ob_reader_events_v70 (
    id                uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id         varchar(64) NOT NULL,
    factory_id        varchar(64) NOT NULL DEFAULT 'FAC-01',
    event_id          varchar(128) NOT NULL,
    reader_id         varchar(64) NOT NULL,
    workstation_id    varchar(64) NOT NULL DEFAULT '',
    operator_id       varchar(64) NOT NULL DEFAULT '',
    operator_card_id  varchar(64) NOT NULL DEFAULT '',
    tag_id            varchar(128) NOT NULL DEFAULT '',
    secondary_tag_id  varchar(128) NOT NULL DEFAULT '',
    tag_kind          varchar(24) NOT NULL DEFAULT 'NFC_BUNDLE'
        CHECK (tag_kind IN ('NFC_BUNDLE', 'UHF_PIECE', 'OPERATOR_CARD')),
    bulletin_id       uuid,
    line_id           varchar(64) NOT NULL DEFAULT '',
    operation_id      varchar(64) NOT NULL DEFAULT '',
    event_kind        varchar(32) NOT NULL
        CHECK (event_kind IN (
            'PIECE_SCAN',
            'JOIN_SCAN',
            'CARD_START',
            'CARD_STOP',
            'REPEAT_IGNORED',
            'UNASSIGNED_FLAGGED',
            'JOIN_REJECTED',
            'SHORT_BUNDLE_FLAGGED'
        )),
    quantity          integer NOT NULL DEFAULT 0 CHECK (quantity >= 0),
    reader_timestamp  timestamptz NOT NULL DEFAULT clock_timestamp(),
    server_timestamp  timestamptz NOT NULL DEFAULT clock_timestamp(),
    clock_skew_ms     bigint NOT NULL DEFAULT 0,
    reason            text NOT NULL DEFAULT '',
    payload           jsonb NOT NULL DEFAULT '{}'::jsonb,
    UNIQUE (tenant_id, event_id)
);

-- Enforce strict repeat-tap prevention: a tag can only be credited once per operation
CREATE UNIQUE INDEX IF NOT EXISTS idx_ob_reader_events_v70_dedup_credit
    ON public.ob_reader_events_v70 (tenant_id, tag_id, operation_id)
    WHERE event_kind IN ('PIECE_SCAN', 'JOIN_SCAN') AND tag_id <> '';

CREATE INDEX IF NOT EXISTS idx_ob_reader_events_v70_live_bulletin
    ON public.ob_reader_events_v70 (tenant_id, factory_id, bulletin_id, line_id, operation_id, server_timestamp DESC);

-- Read-only bridge table populated from the factory's existing downtime application
CREATE TABLE IF NOT EXISTS public.ob_external_downtime_bridge_v70 (
    id                 uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id          varchar(64) NOT NULL,
    factory_id         varchar(64) NOT NULL DEFAULT 'FAC-01',
    external_event_id  varchar(128) NOT NULL,
    source_app         varchar(64) NOT NULL DEFAULT 'FACTORY_DOWNTIME_APP',
    line_id            varchar(64) NOT NULL DEFAULT '',
    workstation_id     varchar(64) NOT NULL DEFAULT '',
    machine_id         varchar(64) NOT NULL DEFAULT '',
    operator_id        varchar(64) NOT NULL DEFAULT '',
    reason_code        varchar(80) NOT NULL DEFAULT '',
    approved           boolean NOT NULL DEFAULT true,
    started_at         timestamptz NOT NULL,
    ended_at           timestamptz,
    duration_minutes   numeric(8,2) NOT NULL DEFAULT 0 CHECK (duration_minutes >= 0),
    synced_at          timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (tenant_id, external_event_id)
);

CREATE INDEX IF NOT EXISTS idx_ob_ext_downtime_v70_lookup
    ON public.ob_external_downtime_bridge_v70 (tenant_id, factory_id, operator_id, started_at);

-- ============================================================================
-- 7. Checker Manual-Tap Inspections & Operator Smart-Device Alteration Loop
-- ============================================================================
CREATE TABLE IF NOT EXISTS public.ob_checker_inspections_v70 (
    id               uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id        varchar(64) NOT NULL,
    factory_id       varchar(64) NOT NULL DEFAULT 'FAC-01',
    bulletin_id      uuid,
    line_id          varchar(64) NOT NULL DEFAULT '',
    operation_id     varchar(64) NOT NULL,
    operator_id      varchar(64) NOT NULL DEFAULT '',
    checker_id       varchar(64) NOT NULL,
    checker_type     varchar(16) NOT NULL DEFAULT 'INLINE'
        CHECK (checker_type IN ('INLINE', 'ENDLINE')),
    tag_id           varchar(128) NOT NULL DEFAULT '',
    manual_pass_tap  boolean NOT NULL DEFAULT true CHECK (manual_pass_tap = true),
    pieces_checked   integer NOT NULL CHECK (pieces_checked > 0),
    tag_piece_count  integer NOT NULL DEFAULT 0 CHECK (tag_piece_count >= 0),
    count_mismatch   boolean NOT NULL DEFAULT false,
    count_delta      integer NOT NULL DEFAULT 0,
    defects_found    integer NOT NULL DEFAULT 0 CHECK (defects_found >= 0),
    fault_type_id    varchar(64) NOT NULL DEFAULT '',
    dhu_pct          numeric(6,2) NOT NULL DEFAULT 0 CHECK (dhu_pct >= 0),
    inspected_at     timestamptz NOT NULL DEFAULT clock_timestamp(),
    notes            text NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_ob_checker_inspections_v70_dhu
    ON public.ob_checker_inspections_v70 (tenant_id, factory_id, bulletin_id, line_id, inspected_at DESC);

CREATE TABLE IF NOT EXISTS public.ob_alterations_v70 (
    id                    uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id             varchar(64) NOT NULL,
    factory_id            varchar(64) NOT NULL DEFAULT 'FAC-01',
    inspection_id         uuid,
    bulletin_id           uuid,
    line_id               varchar(64) NOT NULL DEFAULT '',
    operation_id          varchar(64) NOT NULL,
    operator_id           varchar(64) NOT NULL,
    checker_id            varchar(64) NOT NULL,
    tag_id                varchar(128) NOT NULL DEFAULT '',
    fault_type_id         varchar(64) NOT NULL DEFAULT '',
    fault_description     varchar(240) NOT NULL DEFAULT '',
    defect_qty            integer NOT NULL DEFAULT 1 CHECK (defect_qty >= 1),
    status                varchar(24) NOT NULL DEFAULT 'OPEN'
        CHECK (status IN ('OPEN', 'HANDED_BACK', 'CLOSED')),
    opened_at             timestamptz NOT NULL DEFAULT clock_timestamp(),
    handed_back_at        timestamptz,
    closed_at             timestamptz,
    closed_by_checker_id  varchar(64) NOT NULL DEFAULT '',
    closed_manual_tap     boolean NOT NULL DEFAULT false,
    notes                 text NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_ob_alterations_v70_operator_open
    ON public.ob_alterations_v70 (tenant_id, factory_id, operator_id, status, opened_at DESC);

-- ============================================================================
-- 8. In-App Notifications & Immutable Append-Only Audit Trail
-- ============================================================================
CREATE TABLE IF NOT EXISTS public.ob_notifications_v70 (
    id                 uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id          varchar(64) NOT NULL,
    factory_id         varchar(64) NOT NULL DEFAULT 'FAC-01',
    recipient_role     varchar(32) NOT NULL DEFAULT 'PRODUCTION_MANAGER',
    recipient_user_id  varchar(64) NOT NULL DEFAULT '',
    category           varchar(40) NOT NULL
        CHECK (category IN (
            'SUBMITTED_FOR_APPROVAL',
            'CHANGE_PROPOSED',
            'OVERRUN_DETECTED',
            'REJECTED_TO_IE',
            'APPROVED',
            'UNASSIGNED_TAP',
            'COUNT_MISMATCH',
            'JOIN_MISMATCH',
            'COMPLETION_PROMPT',
            'SHORT_BUNDLE'
        )),
    severity           varchar(16) NOT NULL DEFAULT 'INFO'
        CHECK (severity IN ('INFO', 'WARN', 'CRITICAL')),
    bulletin_id        uuid,
    title              varchar(200) NOT NULL,
    message            text NOT NULL DEFAULT '',
    read_at            timestamptz,
    created_at         timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS idx_ob_notifications_v70_inbox
    ON public.ob_notifications_v70 (tenant_id, factory_id, recipient_role, read_at, created_at DESC);

CREATE TABLE IF NOT EXISTS public.ob_audit_trail_v70 (
    id           uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id    varchar(64) NOT NULL,
    factory_id   varchar(64) NOT NULL DEFAULT 'FAC-01',
    bulletin_id  uuid,
    entity_type  varchar(40) NOT NULL DEFAULT 'BULLETIN',
    entity_id    varchar(128) NOT NULL DEFAULT '',
    action       varchar(32) NOT NULL
        CHECK (action IN (
            'CREATE',
            'EDIT',
            'SUBMIT',
            'APPROVE',
            'REJECT',
            'PROPOSE_CHANGE',
            'SWAP',
            'RELEASE',
            'COMPLETE',
            'WITHDRAW',
            'CANCEL',
            'DEACTIVATE',
            'IMPORT'
        )),
    actor_id     varchar(64) NOT NULL,
    actor_roles  text[] NOT NULL DEFAULT ARRAY[]::text[],
    old_value    jsonb NOT NULL DEFAULT '{}'::jsonb,
    new_value    jsonb NOT NULL DEFAULT '{}'::jsonb,
    comment      text NOT NULL DEFAULT '',
    recorded_at  timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS idx_ob_audit_trail_v70_bulletin
    ON public.ob_audit_trail_v70 (tenant_id, factory_id, bulletin_id, recorded_at DESC);

CREATE INDEX IF NOT EXISTS idx_ob_audit_trail_v70_entity
    ON public.ob_audit_trail_v70 (tenant_id, factory_id, entity_type, entity_id, recorded_at DESC);

CREATE OR REPLACE FUNCTION public.prevent_ob_audit_mutation_v70()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
    RAISE EXCEPTION 'ERR_AUDIT_IMMUTABLE: ob_audit_trail_v70 is append-only; % is forbidden', TG_OP;
END;
$$;

DROP TRIGGER IF EXISTS trg_ob_audit_trail_v70_immutable ON public.ob_audit_trail_v70;
CREATE TRIGGER trg_ob_audit_trail_v70_immutable
    BEFORE UPDATE OR DELETE ON public.ob_audit_trail_v70
    FOR EACH ROW EXECUTE FUNCTION public.prevent_ob_audit_mutation_v70();

-- ============================================================================
-- 9. Row-Level Security (Tenant Isolation) & Privileges for agiparel_app
-- ============================================================================
DO $$
DECLARE
    tbl text;
BEGIN
    FOREACH tbl IN ARRAY ARRAY[
        'operation_bulletin_v69_meta',
        'ob_factories_v70',
        'ob_users_v70',
        'ob_lines_v70',
        'ob_product_types_v70',
        'ob_sections_v70',
        'ob_machine_types_v70',
        'ob_holiday_calendar_v70',
        'ob_fault_types_v70',
        'ob_ie_settings_v70',
        'ob_allowed_joins_v70',
        'ob_operator_work_sessions_v70',
        'ob_reader_events_v70',
        'ob_external_downtime_bridge_v70',
        'ob_checker_inspections_v70',
        'ob_alterations_v70',
        'ob_notifications_v70'
    ] LOOP
        EXECUTE format('ALTER TABLE public.%I ENABLE ROW LEVEL SECURITY', tbl);
        EXECUTE format('ALTER TABLE public.%I FORCE ROW LEVEL SECURITY', tbl);
        EXECUTE format('DROP POLICY IF EXISTS tenant_iso_%I ON public.%I', tbl, tbl);
        EXECUTE format(
            'CREATE POLICY tenant_iso_%I ON public.%I USING (tenant_id = current_setting(''app.current_tenant_id'', true)) WITH CHECK (tenant_id = current_setting(''app.current_tenant_id'', true))',
            tbl, tbl
        );
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON public.%I TO agiparel_app', tbl);
    END LOOP;

    -- Audit trail is strictly SELECT + INSERT only (no UPDATE/DELETE privileges)
    ALTER TABLE public.ob_audit_trail_v70 ENABLE ROW LEVEL SECURITY;
    ALTER TABLE public.ob_audit_trail_v70 FORCE ROW LEVEL SECURITY;
    DROP POLICY IF EXISTS tenant_iso_ob_audit_trail_v70 ON public.ob_audit_trail_v70;
    CREATE POLICY tenant_iso_ob_audit_trail_v70 ON public.ob_audit_trail_v70
        USING (tenant_id = current_setting('app.current_tenant_id', true))
        WITH CHECK (tenant_id = current_setting('app.current_tenant_id', true));
    GRANT SELECT, INSERT ON public.ob_audit_trail_v70 TO agiparel_app;
END $$;

COMMIT;
