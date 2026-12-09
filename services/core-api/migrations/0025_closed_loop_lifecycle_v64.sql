-- Author: Sunil Jain, CyberinQ LLC
-- Migration 0025: Closed-Loop Apparel Factory Lifecycle (v64)
-- Block A: Prospect / RFQ Iterative Quote Negotiation & Quote-to-PO Diff
-- Block B: Daily Morning Shift Plans & 5-Level Situational Targets
-- Block C: Live Machine Status & Breakdown Event Log
-- Block D: Real-Time Optimization & Plan-Tweak Recommendation Engine

BEGIN;

-- 1. Block A: Iterative Buyer <-> Factory Negotiation Rounds & Quote-to-PO Diff
CREATE TABLE IF NOT EXISTS public.quote_negotiation_rounds_v64 (
    id                  uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id           varchar(64) NOT NULL,
    sheet_id            uuid,
    rfq_code            varchar(64) NOT NULL DEFAULT '',
    style_code          varchar(64) NOT NULL DEFAULT '',
    buyer_name          varchar(160) NOT NULL DEFAULT '',
    round_no            integer NOT NULL DEFAULT 1 CHECK (round_no >= 1),
    party               varchar(32) NOT NULL CHECK (party IN ('FACTORY_QUOTE','BUYER_COUNTER','CONVERGED_DEAL','PO_RECEIVED')),
    quoted_fob          numeric(12,4) NOT NULL DEFAULT 0 CHECK (quoted_fob >= 0),
    currency            varchar(8) NOT NULL DEFAULT 'USD',
    target_qty          integer NOT NULL DEFAULT 0 CHECK (target_qty >= 0),
    requested_ship_date date,
    incoterms           varchar(64) NOT NULL DEFAULT 'FOB',
    payment_terms       varchar(96) NOT NULL DEFAULT '',
    margin_pct          numeric(8,3) NOT NULL DEFAULT 0,
    notes               text NOT NULL DEFAULT '',
    linked_po_number    varchar(64) NOT NULL DEFAULT '',
    po_diff_json        jsonb NOT NULL DEFAULT '{}'::jsonb,
    status              varchar(32) NOT NULL DEFAULT 'OPEN' CHECK (status IN ('OPEN','COUNTERED','CONVERGED','CONVERTED_TO_PO','LOST')),
    actor_id            varchar(128) NOT NULL DEFAULT 'system',
    created_at          timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS idx_quote_neg_tenant_style ON public.quote_negotiation_rounds_v64 (tenant_id, style_code, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_quote_neg_tenant_sheet ON public.quote_negotiation_rounds_v64 (tenant_id, sheet_id, round_no DESC);

-- 2. Block B: Daily Morning Shift Situational Plans (5-Level Targets: Line/Day, Line/Hr, Op/Machine, Worker, Hourly Curve)
CREATE TABLE IF NOT EXISTS public.daily_shift_plans_v64 (
    id                           uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id                    varchar(64) NOT NULL,
    shift_date                   date NOT NULL DEFAULT CURRENT_DATE,
    line_id                      varchar(64) NOT NULL DEFAULT 'LINE-01',
    po_number                    varchar(64) NOT NULL DEFAULT '',
    style_code                   varchar(64) NOT NULL DEFAULT '',
    ob_id                        varchar(64) NOT NULL DEFAULT '',
    ob_version                   integer NOT NULL DEFAULT 1,
    shift_minutes                integer NOT NULL DEFAULT 480 CHECK (shift_minutes > 0),
    planned_efficiency_pct       numeric(6,2) NOT NULL DEFAULT 70.00,
    present_count                integer NOT NULL DEFAULT 0,
    late_count                   integer NOT NULL DEFAULT 0,
    absent_count                 integer NOT NULL DEFAULT 0,
    floater_count                integer NOT NULL DEFAULT 0,
    active_machines_count        integer NOT NULL DEFAULT 0,
    down_machines_count          integer NOT NULL DEFAULT 0,
    ie_line_target_day           integer NOT NULL DEFAULT 0,
    situational_line_target_day  integer NOT NULL DEFAULT 0,
    situational_line_target_hour numeric(10,2) NOT NULL DEFAULT 0,
    bottleneck_op_code           varchar(64) NOT NULL DEFAULT '',
    bottleneck_sam               numeric(10,4) NOT NULL DEFAULT 0,
    hourly_targets_json          jsonb NOT NULL DEFAULT '[]'::jsonb,
    station_worker_targets_json  jsonb NOT NULL DEFAULT '[]'::jsonb,
    status                       varchar(24) NOT NULL DEFAULT 'DRAFT' CHECK (status IN ('DRAFT','DEPLOYED')),
    reason_code                  varchar(64) NOT NULL DEFAULT 'NONE',
    notes                        text NOT NULL DEFAULT '',
    created_by                   varchar(128) NOT NULL DEFAULT 'system',
    updated_at                   timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (tenant_id, shift_date, line_id, po_number, style_code)
);

CREATE INDEX IF NOT EXISTS idx_daily_shift_plans_tenant_date ON public.daily_shift_plans_v64 (tenant_id, shift_date DESC, line_id);

-- 3. Block C: Live Machine Status & Breakdown Event Log
CREATE TABLE IF NOT EXISTS public.machine_status_events_v64 (
    id                  uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id           varchar(64) NOT NULL,
    machine_id          varchar(64) NOT NULL,
    machine_name        varchar(255) NOT NULL DEFAULT '',
    canonical_class     varchar(64) NOT NULL DEFAULT '',
    line_id             varchar(64) NOT NULL DEFAULT '',
    station_id          varchar(64) NOT NULL DEFAULT '',
    prev_status         varchar(32) NOT NULL DEFAULT 'ACTIVE',
    new_status          varchar(32) NOT NULL CHECK (new_status IN ('ACTIVE','IDLE','BREAKDOWN','MAINTENANCE')),
    fault_category      varchar(48) NOT NULL DEFAULT 'OTHER',
    severity            varchar(24) NOT NULL DEFAULT 'MEDIUM' CHECK (severity IN ('CRITICAL','HIGH','MEDIUM','LOW')),
    est_repair_minutes  integer NOT NULL DEFAULT 0 CHECK (est_repair_minutes >= 0),
    affected_po_numbers jsonb NOT NULL DEFAULT '[]'::jsonb,
    notes               text NOT NULL DEFAULT '',
    reported_by         varchar(128) NOT NULL DEFAULT 'system',
    created_at          timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS idx_machine_events_tenant_created ON public.machine_status_events_v64 (tenant_id, created_at DESC);

-- 4. Block D: Real-Time Optimization & Plan-Tweak Recommendation Queue
CREATE TABLE IF NOT EXISTS public.plan_tweak_recommendations_v64 (
    id                      uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
    tenant_id               varchar(64) NOT NULL,
    dedupe_key              varchar(160) NOT NULL DEFAULT '',
    trigger_type            varchar(48) NOT NULL CHECK (trigger_type IN ('ABSENTEEISM','MACHINE_BREAKDOWN','VENDOR_DELAY','PO_AMENDMENT','BOTTLENECK_DRIFT','MID_DAY_SHORTFALL','MATERIAL_SHORTAGE')),
    trigger_ref             varchar(128) NOT NULL DEFAULT '',
    po_number               varchar(64) NOT NULL DEFAULT '',
    style_code              varchar(64) NOT NULL DEFAULT '',
    line_id                 varchar(64) NOT NULL DEFAULT '',
    title                   varchar(200) NOT NULL,
    summary                 text NOT NULL DEFAULT '',
    option_rank             integer NOT NULL DEFAULT 1,
    action_type             varchar(48) NOT NULL CHECK (action_type IN ('REBALANCE_CLUB_OPS','FLOATER_REASSIGN','SUBSTITUTE_MACHINE_METHOD','BORROW_SOFT_LOCKED_MACHINE','SWITCH_APPROVED_VENDOR','RE_SEQUENCE_COLORWAY','ADJUST_TARGET_AND_OT','CONVERT_EXCESS_OVERRUN')),
    action_payload          jsonb NOT NULL DEFAULT '{}'::jsonb,
    profit_delta_usd        numeric(14,2) NOT NULL DEFAULT 0,
    efficiency_delta_pct    numeric(6,2) NOT NULL DEFAULT 0,
    delivery_days_delta     numeric(6,2) NOT NULL DEFAULT 0,
    worker_happiness_delta  integer NOT NULL DEFAULT 0,
    rationale               text NOT NULL DEFAULT '',
    status                  varchar(32) NOT NULL DEFAULT 'PROPOSED' CHECK (status IN ('PROPOSED','APPROVED_DEPLOYED','DISMISSED')),
    decided_by              varchar(128) NOT NULL DEFAULT '',
    decision_note           text NOT NULL DEFAULT '',
    deployed_result_json    jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at              timestamptz NOT NULL DEFAULT clock_timestamp(),
    decided_at              timestamptz
);

CREATE INDEX IF NOT EXISTS idx_plan_tweaks_tenant_status ON public.plan_tweak_recommendations_v64 (tenant_id, status, created_at DESC);

-- Ensure attendance_register can upsert cleanly per worker per shift_date
CREATE UNIQUE INDEX IF NOT EXISTS ux_attendance_register_tenant_worker_date
    ON public.attendance_register (tenant_id, worker_id, shift_date);

-- Enforce strict multi-tenant RLS on all new v64 tables + grant operational write on attendance_register, workers, machine_roster
DO $$
DECLARE
    tbl text;
BEGIN
    FOREACH tbl IN ARRAY ARRAY[
        'quote_negotiation_rounds_v64',
        'daily_shift_plans_v64',
        'machine_status_events_v64',
        'plan_tweak_recommendations_v64'
    ] LOOP
        EXECUTE format('ALTER TABLE public.%I ENABLE ROW LEVEL SECURITY', tbl);
        EXECUTE format('ALTER TABLE public.%I FORCE ROW LEVEL SECURITY', tbl);
        EXECUTE format('DROP POLICY IF EXISTS tenant_iso_%I ON public.%I', tbl, tbl);
        EXECUTE format('CREATE POLICY tenant_iso_%I ON public.%I USING (tenant_id = current_setting(''app.current_tenant_id'', true)) WITH CHECK (tenant_id = current_setting(''app.current_tenant_id'', true))', tbl, tbl);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON public.%I TO agiparel_app', tbl);
    END LOOP;
END $$;

GRANT SELECT, INSERT, UPDATE ON public.attendance_register TO agiparel_app;
GRANT SELECT, INSERT, UPDATE ON public.workers TO agiparel_app;
GRANT SELECT, INSERT, UPDATE ON public.machine_roster TO agiparel_app;

COMMIT;
