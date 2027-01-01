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
assert.ok(buyerHTML.includes('id="mode-rfq"') && buyerHTML.includes('id="mode-po"'), 'Module 02 missing Tech Pack Inquiry / Buyer PO toggle');
assert.ok(!buyerHTML.includes('id="rfq-inquiry-panel"'), 'Module 02 must not show redundant inquiry sub-panel');
assert.ok(buyerJS.includes('mode=rfq'), 'buyer_review.js missing Tech Pack inquiry mode');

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

// Migration 0025 + 0026 RLS check
const mig = read('services/core-api/migrations/0025_closed_loop_lifecycle_v64.sql');
for (const tbl of ['quote_negotiation_rounds_v64', 'daily_shift_plans_v64', 'machine_status_events_v64', 'plan_tweak_recommendations_v64']) {
  assert.ok(mig.includes(`CREATE TABLE IF NOT EXISTS public.${tbl}`), `Migration 0025 missing table ${tbl}`);
  assert.ok(mig.includes(`'${tbl}'`), `Migration 0025 missing RLS policy loop entry for ${tbl}`);
}
const mig26 = read('services/core-api/migrations/0026_operator_efficiency_history_v65.sql');
for (const tbl of ['operator_efficiency_history_v65', 'operator_efficiency_summary_v65']) {
  assert.ok(mig26.includes(`CREATE TABLE IF NOT EXISTS public.${tbl}`), `Migration 0026 missing table ${tbl}`);
  assert.ok(mig26.includes(`'${tbl}'`), `Migration 0026 missing RLS policy loop entry for ${tbl}`);
}

// v65 OB Factory Lingo: Op. Eff. % replaces Freq, Skill column removed, targets manager-editable, warnings include Suggested fix
const obHTML = read('services/edge-daemon/internal/web/static/operation_bulletin.html');
const obJS = read('services/edge-daemon/internal/web/static/operation_bulletin.js');
assert.ok(obHTML.includes('Op. Eff. %') || obHTML.includes('Line Eff. (%)'), 'OB HTML must include efficiency column/control');
assert.ok(!obHTML.includes('>Freq<') || obHTML.includes('class="col-num col-ie-only"') && obHTML.includes('>Freq<'), 'OB HTML Freq column must be restricted to IE-only mode (col-ie-only)');
assert.ok(!obHTML.includes('>Skill<'), 'OB HTML must NOT include Skill column');
assert.ok(obHTML.includes('Target / Day') || obHTML.includes('Target/Day'), 'OB HTML must include Target / Day');
assert.ok(obJS.includes('target_per_hr_override') && obJS.includes('target_per_day_override'), 'OB JS must support manager target overrides');
assert.ok(obJS.includes('/api/v1/operators/efficiency') && obJS.includes('Suggested fix:'), 'OB JS must load operator efficiency & include Suggested fixes');

console.log('PASS: Closed-Loop Lifecycle v64 & Factory Lingo / Operator Efficiency v65 contracts verified.');
