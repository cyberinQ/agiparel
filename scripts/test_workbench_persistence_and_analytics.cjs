// Author: Sunil Jain, CyberinQ LLC — Verify workbench persistence routes, entitlement gate, and minimal high-signal analytics.
'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');

const root = path.resolve(__dirname, '..');
const read = p => fs.readFileSync(path.join(root, p), 'utf8');

const sql = read('services/core-api/migrations/0006_workbench_persistence_v56.sql');
for (const tbl of ['dpp_three_layer_v56', 'supplier_roll_sheet_v56', 'hid_bundle_mappings_v56', 'rfid_tag_lifecycle_v56']) {
  assert(sql.includes(`CREATE TABLE IF NOT EXISTS public.${tbl}`), `missing table ${tbl}`);
  assert(sql.includes(`'${tbl}'`) && sql.includes('CREATE POLICY %I_tenant_isolation') && sql.includes('FORCE ROW LEVEL SECURITY'), `missing RLS policy on ${tbl}`);
}

const go = read('services/edge-daemon/cmd/server/workbench_persistence_v56.go');
for (const ep of ['/api/v1/workbench/dpp', '/api/v1/workbench/roll-sheet', '/api/v1/workbench/hid-mappings', '/api/v1/workbench/rfid-tags', '/api/v1/workbench/entitlement-summary']) {
  assert(go.includes(ep), `missing endpoint ${ep}`);
}

const mainGo = read('services/edge-daemon/cmd/server/main.go');
assert(read('services/edge-daemon/cmd/server/entitlements.go').includes('func entitlementGate('), 'entitlementGate missing in entitlements.go');
assert(mainGo.includes('registerWorkbenchRoutesV56(mux, server)'), 'workbench routes not registered');

const ceoHtml = read('services/edge-daemon/internal/web/static/ceo_dashboard.html');
assert(ceoHtml.includes('id="ceo-pulse-strip"') && ceoHtml.includes('id="kpi-attainment"'));

const intelHtml = read('services/edge-daemon/internal/web/static/factory_intelligence.html');
assert(intelHtml.includes('id="intel-funnel-bar"'));

console.log('PASS: PostgreSQL workbench schema/RLS, entitlement gate wiring, and Module 09 / CEO high-signal analytics');
