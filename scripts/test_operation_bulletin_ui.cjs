// Author: Sunil Jain, CyberinQ LLC
// Contract test verifying client-side Operation Breakdown Bulletin IE formulas,
// 21-type machinery + 3-category manual summary, and CSV export match backend & PDF spec.
'use strict';

const assert = require('assert');
const path = require('path');

const ob = require(path.join(
  __dirname,
  '..',
  'services/edge-daemon/internal/web/static/operation_bulletin.js'
));

const sampleOps = [
  { section: 'Back Section', operation_id: 'PB199', description: 'Back Panel Serging', frequency: 2, reader_id: 'NFC-1', machine_type: '3T O/L', skill_grade: 'B', sam: 0.75, no_of_ws: 2.0, track_bundle_alone: true },
  { section: 'Back Section', operation_id: 'PB045', description: 'Back Welt Pocket Make', frequency: 2, reader_id: 'NFC-5', machine_type: 'APW', skill_grade: 'A', sam: 6.49, no_of_ws: 16.0, track_bundle_alone: true },
  { section: 'Back Section', operation_id: 'PR-B1', description: 'Back Pocket Pressing', frequency: 2, reader_id: 'NFC-8', machine_type: 'I-TABLE', skill_grade: 'B', sam: 1.30, no_of_ws: 3.5, track_bundle_alone: true },
  { section: 'Back Section', operation_id: 'CH1', description: 'Back Section Checking', frequency: 1, reader_id: 'NFC-10', machine_type: 'CHECKER', skill_grade: 'B', sam: 0.00, no_of_ws: 2.0, track_validate: true },
  { section: 'Front Section', operation_id: 'PF002', description: 'Front Pocket & Fly Stitch', frequency: 2, reader_id: 'NFC-15', machine_type: 'SNLS', skill_grade: 'A', sam: 8.50, no_of_ws: 22.0, track_bundle_alone: true },
  { section: 'Front Section', operation_id: 'HF01', description: 'Front Pocket Turning', frequency: 2, reader_id: 'NFC-18', machine_type: 'HELPER', skill_grade: 'C', sam: 3.15, no_of_ws: 8.0, track_bundle_alone: true },
  { section: 'Waist Band Section', operation_id: 'PW01', description: 'Waistband Attach', frequency: 1, reader_id: 'NFC-32', machine_type: 'DNCS', skill_grade: 'A', sam: 4.50, no_of_ws: 12.0, track_bundle_alone: true },
  { section: 'Assembly', operation_id: 'PA005', description: 'Side Seam & Inseam', frequency: 2, reader_id: 'UHF-1', machine_type: '5T O/L', skill_grade: 'B', sam: 4.00, no_of_ws: 11.0, track_bundle_with_bundle: true },
  { section: 'Assembly', operation_id: 'PA040', description: 'Bartack & Keyhole', frequency: 7, reader_id: 'UHF-12', machine_type: 'BARTACK', skill_grade: 'B', sam: 2.00, no_of_ws: 5.0, track_single_pc: true },
  { section: 'Assembly', operation_id: 'PA055', description: 'Thread Trim', frequency: 1, reader_id: 'UHF-20', machine_type: 'HELPER', skill_grade: 'C', sam: 3.00, no_of_ws: 7.5, track_single_pc: true },
  { section: 'Assembly', operation_id: 'PA060', description: 'Final Steam Pressing', frequency: 1, reader_id: 'UHF-30', machine_type: 'I-TABLE', skill_grade: 'B', sam: 2.00, no_of_ws: 5.0, track_single_pc: true },
  { section: 'Assembly', operation_id: 'CH4', description: 'Final Quality Inspection', frequency: 1, reader_id: 'UHF-37', machine_type: 'CHECKER', skill_grade: 'A', sam: 0.00, no_of_ws: 6.0, track_validate: true }
];

const owned = { SINGLE_NEEDLE_LOCKSTITCH: 30, OVERLOCK_5_THREAD: 10, BARTACK: 6 };
const { operations, summary } = ob.computeBulletin(sampleOps, 480, 100, 0, owned);

assert.strictEqual(summary.total_sam, 35.69);
assert.strictEqual(summary.machine_sam, 26.24);
assert.strictEqual(summary.manual_sam, 9.45);
assert.strictEqual(summary.basic_pitch_time, 0.39);
assert.strictEqual(summary.peak_target, 1237);
assert.strictEqual(summary.peak_pcs_per_mc, 18);
assert.strictEqual(summary.no_of_operators, 68);
assert.strictEqual(summary.no_of_helpers, 16);
assert.strictEqual(summary.no_of_press_men, 9);
assert.strictEqual(summary.no_of_checkers, 8);
assert.strictEqual(summary.total_manpower, 100);
assert.strictEqual(summary.machinery_summary.length, 21);
assert.strictEqual(summary.manual_summary.length, 3);
assert.strictEqual(operations[0].sl_no, 1);
assert.strictEqual(operations[4].sl_no, 1);
assert.strictEqual(operations[3].target_per_hr, 0);
assert.strictEqual(operations[3].target_per_day, 1237);

const row5T = summary.machinery_summary.find((r) => r.machine_type === '5T O/L');
assert.ok(row5T, '5T O/L must exist in machinery summary');
assert.strictEqual(row5T.no_of_machines, 11);
assert.strictEqual(row5T.owned_count, 10);
assert.strictEqual(row5T.gap, -1);

// Phase 1: Exact 1:1 machine roster matching (SNLS owned=30 must NOT double-count onto APW or SNCS)
const rowAPW = summary.machinery_summary.find((r) => r.machine_type === 'APW');
assert.strictEqual(rowAPW.owned_count, 0, 'APW must not inherit SINGLE_NEEDLE_LOCKSTITCH count');
const rowSNCS = summary.machinery_summary.find((r) => r.machine_type === 'SNCS');
assert.strictEqual(rowSNCS.owned_count, 0, 'SNCS must not inherit SINGLE_NEEDLE_LOCKSTITCH count');

// Phase 1: Canonical 5-stage ordering & Fabric GSM deduplication
assert.strictEqual(ob.sanitizeFabricLabel('100% POLYESTER · 189 GSM GSM'), '100% POLYESTER · 189 GSM');
const inv = ob.computeBulletin([
  { section: 'Assembly', operation_id: 'A1', description: 'Join', machine_type: 'SNCS', sam: 1.4, no_of_ws: 1 },
  { section: 'Prep & Fusing', operation_id: 'P1', description: 'Fuse', machine_type: 'FUSING', sam: 0.5, no_of_ws: 1 },
  { section: 'Back Section', operation_id: 'B1', description: 'Welt', machine_type: 'APW', sam: 1.5, no_of_ws: 1 }
], 480, 70, 0, { SINGLE_NEEDLE_LOCKSTITCH: 5 });
assert.deepStrictEqual(inv.operations.map((o) => o.section), ['Prep & Fusing', 'Back Section', 'Assembly']);
assert.strictEqual(inv.summary.achievable_target, 224);

// Phase 2: Generic Auto-Balancer & Workstation Clubbing Solver + Delivery Feasibility
const bal = ob.autoBalanceOperations([
  { section: 'Back Section', operation_id: 'B1', description: 'Dart', machine_type: 'SNLS', sam: 0.30, no_of_ws: 1 },
  { section: 'Back Section', operation_id: 'B2', description: 'Tack', machine_type: 'SNLS', sam: 0.35, no_of_ws: 1 },
  { section: 'Back Section', operation_id: 'B3', description: 'Welt', machine_type: 'APW', sam: 1.50, no_of_ws: 1 },
  { section: 'Assembly', operation_id: 'A1', description: 'Outseam', machine_type: 'SNCS', sam: 1.40, no_of_ws: 1 },
  { section: 'Quality & Pressing', operation_id: 'Q1', description: 'QC', machine_type: 'CHECKER', sam: 0.00, no_of_ws: 1 }
], { shift_minutes: 480, target_efficiency_pct: 70, mode: 'target', order_qty: 16800, available_days: 30, line_count: 2, minute_cost: 0.08, fob_price: 6.90 }, null);
assert.ok(bal.after_balance_eff_pct > bal.before_balance_eff_pct, 'Auto-balance must lift line balance efficiency');
assert.ok(bal.after_balance_eff_pct >= 75, `Expected balanced efficiency >= 75%, got ${bal.after_balance_eff_pct}`);
assert.ok(bal.clubbed_workstations >= 1, 'Expected at least 1 clubbed shared workstation');
assert.ok(bal.delivery_plan && bal.delivery_plan.estimated_sewing_days > 0 && bal.delivery_plan.cm_cost_per_piece > 0);

const csv = ob.exportToCSV({
  style_code: 'SWBS-9064',
  po_number: '02-BC-3853',
  version_no: 1,
  status: 'APPROVED',
  buyer: 'Perry Ellis',
  ref_no: 'SAVANE',
  size_range: '28-44',
  fabric: '100% Polyester',
  shift_minutes: 480,
  target_efficiency_pct: 100,
  planned_target_per_day: 0,
  operations: sampleOps
});
assert.ok(csv.includes('OPERATION BREAKDOWN,SWBS-9064,02-BC-3853,v1,APPROVED'));
assert.ok(csv.includes('MACHINERY REQUIREMENT'));
assert.ok(csv.includes('MANUAL WORK'));
assert.ok(csv.includes('PB199,Back Panel Serging'));

// Verify Publish to Floor (Assigned OB) payload builder & canonical ID sanitization
const floorPayload = ob.buildAssignedOBPayload({
  style_code: 'SWBS-9064',
  po_number: '02-BC-3853',
  version_no: 2,
  status: 'APPROVED',
  shift_minutes: 480,
  target_efficiency_pct: 100,
  planned_target_per_day: 0,
  operations: [
    { section: 'Back Section', operation_id: 'PB199', description: 'Back Panel Serging', operator_id: '9991', workstation_id: 'A1031', reader_id: 'NFC-1', machine_type: '3T O/L', sam: 0.75, no_of_ws: 2.0 },
    { section: 'Assembly', operation_id: 'CH4', description: 'Final Inspection', operator_id: '', workstation_id: '', reader_id: 'UHF-37', machine_type: 'CHECKER', sam: 0.0, no_of_ws: 1.0 }
  ]
}, { unitID: 'UNIT-01', blockFrom: '2026-12-08', blockTo: '2026-12-22', actor: 'dev', canApprove: true });
assert.strictEqual(floorPayload.po_id, '02-BC-3853');
assert.strictEqual(floorPayload.ob_id, 'OB-SWBS-9064-V2');
assert.strictEqual(floorPayload.changer_role, 'FACTORY_MANAGER');
assert.strictEqual(floorPayload.operations.length, 2);
const canonicalRe = /^[A-Za-z0-9_-]{2,64}$/;
for (const op of floorPayload.operations) {
  assert.ok(canonicalRe.test(op.operator_id), `invalid operator_id ${op.operator_id}`);
  assert.ok(canonicalRe.test(op.machine_id), `invalid machine_id ${op.machine_id}`);
  assert.ok(op.target_qty > 0, `target_qty must be positive`);
}
assert.strictEqual(floorPayload.operations[0].operator_id, '9991');
assert.strictEqual(floorPayload.operations[0].machine_id, 'A1031');
assert.strictEqual(floorPayload.operations[1].operator_id, 'OP-OPEN-02');
assert.strictEqual(floorPayload.operations[1].machine_id, 'UHF-37');

// Regression test: Ch 02 "Save & Open Operation Bulletin" button opens tab synchronously
// before await fetch() and posts to /api/v1/operation-bulletin without throwing ReferenceError.
(async () => {
  const fs = require('fs');
  const vm = require('vm');
  const buyerSrc = fs.readFileSync(
    path.join(__dirname, '..', 'services/edge-daemon/internal/web/static/buyer_review.js'),
    'utf8'
  );
  class El {
    constructor(tag = 'div') {
      this.tagName = tag.toLowerCase(); this.children = []; this.dataset = {};
      this.listeners = {}; this.style = {}; this.attributes = {};
      this.hidden = false; this.value = ''; this.checked = false; this.disabled = false; this._text = '';
    }
    set value(v) { this._value = String(v); }
    get value() { return this._value; }
    set textContent(v) { this.replaceChildren(); this._text = String(v); }
    get textContent() { return this._text + this.children.map((x) => x.textContent).join(''); }
    set className(v) { this._className = v; }
    get className() { return this._className || ''; }
    append(...items) { for (const c of items) { this.children.push(c); c.parentElement = this; } }
    appendChild(c) { this.append(c); return c; }
    replaceChildren(...items) { this.children = []; this._text = ''; this.append(...items); }
    remove() { if (this.parentElement) this.parentElement.children = this.parentElement.children.filter((x) => x !== this); }
    setAttribute(k, v) { this.attributes[k] = String(v); }
    removeAttribute(k) { delete this.attributes[k]; }
    focus() {} scrollIntoView() {}
    addEventListener(n, fn) { (this.listeners[n] ??= []).push(fn); }
    dispatch(n, target = this) { return Promise.all((this.listeners[n] || []).map((fn) => fn({ target }))); }
    closest(sel) { let e = this; while (e) { if (e.matches(sel)) return e; e = e.parentElement; } return null; }
    matches(sel) {
      if (sel === '[data-field]') return Object.prototype.hasOwnProperty.call(this.dataset, 'field');
      const m = /^\[data-field="([^"]+)"\]$/.exec(sel);
      if (m) return this.dataset.field === m[1];
      if (sel.startsWith('.')) return (this.className || '').split(/\s+/).includes(sel.slice(1));
      return this.tagName === sel;
    }
    querySelectorAll(sel) {
      const out = [];
      const walk = (x) => { for (const c of x.children) { if (c.matches(sel)) out.push(c); walk(c); } };
      walk(this);
      return out;
    }
    querySelector(sel) { return this.querySelectorAll(sel)[0] ?? null; }
  }
  const ids = ['wip-progress-bar','wip-progress-fill','wip-progress-text','wip-resume-btn','bom-color-bar','wip-save-status','save-wip-btn','mod02-step-bar','po-source','bom-source','load-message','analyze','review','result','po-choice','multiple-po','po-number','style-code','sku-rows','bom-rows','review-note','acknowledged','coverage','order-summary','order-checks','issues','techpack-workbench','techpack-candidates','techpack-summary','po-evidence','bom-evidence','po-evidence-title','bom-evidence-title','stage-message','stage','result-title','result-message','add-sku','add-material','confirm-all-codes'];
  const nodes = Object.fromEntries(ids.map((id) => [id, new El()]));
  const doc = {
    getElementById: (id) => nodes[id] || null,
    createElement: (tag) => new El(tag),
    createTextNode: (t) => ({ textContent: String(t), children: [], matches: () => false })
  };
  let openedSyncBeforeFetch = false;
  let obPostCalled = false;
  let replacedUrl = '';
  const popupStub = {
    closed: false,
    document: { title: '', body: { innerHTML: '' } },
    location: { replace: (u) => { replacedUrl = u; } }
  };
  const winStub = {
    open: (url, target) => {
      if (!obPostCalled) openedSyncBeforeFetch = true;
      assert.strictEqual(url, 'about:blank');
      assert.strictEqual(target, '_blank');
      return popupStub;
    },
    location: { assign: () => {} },
    localStorage: { getItem: () => null, setItem: () => {} }
  };
  const fetchStub = async (url, opts = {}) => {
    if (url.startsWith('/api/v1/documents')) {
      return { ok: true, json: async () => ({ items: [{ id: 'DOC-A', filename: 'po.pdf', status: 'EXTRACTED' }, { id: 'DOC-B', filename: 'tp.pdf', status: 'EXTRACTED' }] }) };
    }
    if (url.startsWith('/api/v1/buyer-review') && !opts.method) {
      return {
        ok: true,
        json: async () => ({
          po_source: { id: 'DOC-A', filename: 'po.pdf', segments: [] },
          bom_source: { id: 'DOC-B', filename: 'tp.pdf', segments: [] },
          po_options: [{
            po_number: '02-BC-3853', style_code: 'SWBS9064',
            skus: [{ color: 'BLACK', size: '30', quantity: 100, source_ordinal: 1 }],
            details: { customer: 'PERRY ELLIS', fabric_content: '100% POLYESTER', fabric_weight_gsm: '189', accessories: { LABEL: 'SAVANE' } }
          }],
          materials: [], issues: [], techpack_material_hints: [],
          pre_ob_hints: [{ section: 'Back Section', operation_code: 'OP-WELT', operation_name: 'Back Welt Pocket', machine_class: 'SINGLE_NEEDLE_LOCKSTITCH', machine_type: 'APW', skill_grade: 'A', default_sam: '1.45', source_note: 'Test' }]
        })
      };
    }
    if (url === '/api/v1/operation-bulletin' && opts.method === 'POST') {
      obPostCalled = true;
      const body = JSON.parse(opts.body);
      assert.strictEqual(body.style_code, 'SWBS9064');
      assert.strictEqual(body.po_number, '02-BC-3853');
      assert.strictEqual(body.buyer, 'PERRY ELLIS');
      assert.strictEqual(body.operations.length, 1);
      return { ok: true, json: async () => ({ bulletin: { id: '11111111-2222-3333-4444-555555555555' } }) };
    }
    return { ok: true, json: async () => ({}) };
  };
  vm.runInNewContext(buyerSrc, { document: doc, window: winStub, fetch: fetchStub, URLSearchParams, encodeURIComponent, console, BigInt, Number, Array, String, Set, Map, Error }, { filename: 'buyer_review.js' });
  const tick = async () => { for (let i = 0; i < 10; i++) await Promise.resolve(); };
  await tick();
  nodes['po-source'].value = 'DOC-A';
  nodes['bom-source'].value = 'DOC-B';
  await nodes.analyze.dispatch('click');
  await tick();
  const buttons = nodes['multiple-po'].querySelectorAll('button');
  const openBtn = buttons.find((b) => b.textContent.includes('Save & Open Operation Bulletin'));
  assert.ok(openBtn, 'Save & Open Operation Bulletin button must be rendered');
  await openBtn.dispatch('click');
  await tick();
  assert.ok(openedSyncBeforeFetch, 'window.open must be invoked synchronously before fetch resolves to avoid popup blocking');
  assert.ok(obPostCalled, 'POST /api/v1/operation-bulletin must be called');
  assert.ok(replacedUrl.startsWith('/operation-bulletin?id=11111111-2222-3333-4444-555555555555'), `unexpected redirect URL: ${replacedUrl}`);
  assert.ok(replacedUrl.includes('order_qty=100'), 'order_qty must be forwarded to OB delivery planner');
  console.log('PASS: test_operation_bulletin_ui (IE formulas, exact 1:1 machinery roster, canonical flow, Auto-Balancer, delivery planner, CSV export, Ch 02 Save & Open)');
})().catch((err) => { console.error(err); process.exit(1); });
