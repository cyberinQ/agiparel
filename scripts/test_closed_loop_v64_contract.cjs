'use strict';
// Author: Sunil Jain, CyberinQ LLC — Contract test for Closed-Loop Lifecycle v64 (Blocks A, B, C & D)
const fs = require('fs');
const path = require('path');
const assert = require('assert');

const root = path.resolve(__dirname, '..');
const read = rel => fs.readFileSync(path.join(root, rel), 'utf8');

// Block A: Prospect / RFQ Mode in Module 02 + Negotiation Loop & PO Diff in Costing
const buyerHTML = read('services/edge-daemon/internal/web/static/buyer_review.html');
const buyerJS = read('services/edge-daemon/internal/web/static/buyer_review.js');
assert.ok(buyerHTML.includes('id="mode-rfq"') && buyerHTML.includes('id="rfq-inquiry-panel"'), 'Module 02 missing Prospect/RFQ toggle');
assert.ok(buyerJS.includes('mode=rfq') && buyerJS.includes('rfq_buyer'), 'buyer_review.js missing RFQ query parameters');

const costingHTML = read('services/edge-daemon/internal/web/static/costing.html');
const costingJS = read('services/edge-daemon/internal/web/static/costing.js');
assert.ok(costingHTML.includes('id="negotiation-panel"') && costingHTML.includes('id="btn-link-po-diff"'), 'Costing missing Negotiation & Quote-to-PO panel');
assert.ok(costingJS.includes('/api/v1/costing/negotiations') && costingJS.includes('/api/v1/costing/link-po-diff'), 'costing.js missing negotiation/PO-diff API wiring');
assert.ok(costingJS.includes('/api/v1/costing/scenarios'), 'costing.js must persist scenarios to /api/v1/costing/scenarios');

// Blocks B & C: Morning Roll-Call, 5-Level Daily Targets & Live Machine Breakdowns in Module 05
const sewHTML = read('services/edge-daemon/internal/web/static/sewing_execution.html');
const fcJS = read('services/edge-daemon/internal/web/static/floor_control_v64.js');
assert.ok(sewHTML.includes('id="fc-v64-root"') && sewHTML.includes('/static/floor_control_v64.js'), 'Module 05 missing Morning Shift Command deck');
assert.ok(sewHTML.includes('id="fc-pane-att"') && sewHTML.includes('id="fc-pane-targets"') && sewHTML.includes('id="fc-pane-machines"') && sewHTML.includes('id="fc-pane-tweaks"'), 'Module 05 missing 4-tab Floor Command panels');
assert.ok(fcJS.includes('/api/v1/floor/attendance') && fcJS.includes('/api/v1/floor/daily-plan') && fcJS.includes('/api/v1/floor/machines/status'), 'floor_control_v64.js missing B/C API wiring');

// Block D: Real-Time Optimization & Plan-Tweak Recommendation Engine on CEO Tower + Module 05
const ceoHTML = read('services/edge-daemon/internal/web/static/ceo_dashboard.html');
const ceoJS = read('services/edge-daemon/internal/web/static/ceo_dashboard.js');
assert.ok(ceoHTML.includes('id="ceo-tweaks-panel"') && ceoHTML.includes('id="ceo-scan-tweaks"') && ceoHTML.includes('id="kpi-floor-health"'), 'CEO Tower missing Plan Tweaks panel & Morning Floor KPI');
assert.ok(ceoJS.includes('/api/v1/recommendations/generate') && ceoJS.includes('/api/v1/recommendations/decide') && ceoJS.includes('APPROVE_DEPLOY'), 'ceo_dashboard.js missing Plan Tweaks Approve & Deploy wiring');

// Migration 0025 + RLS check
const mig = read('services/core-api/migrations/0025_closed_loop_lifecycle_v64.sql');
for (const tbl of ['quote_negotiation_rounds_v64', 'daily_shift_plans_v64', 'machine_status_events_v64', 'plan_tweak_recommendations_v64']) {
  assert.ok(mig.includes(`CREATE TABLE IF NOT EXISTS public.${tbl}`), `Migration 0025 missing table ${tbl}`);
  assert.ok(mig.includes(`'${tbl}'`), `Migration 0025 missing RLS policy loop entry for ${tbl}`);
}

console.log('PASS: Closed-Loop Lifecycle v64 (Blocks A, B, C & D) contracts verified.');
