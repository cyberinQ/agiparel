'use strict';
// Author: Sunil Jain, CyberinQ LLC — Contract test for v67 OB Worksheet dropdowns,
// OB validity window/duration, Bundle to Single, dynamic RFID reader wiring, and Validator instructions.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const ob = require(path.join(__dirname, '..', 'services/edge-daemon/internal/web/static/operation_bulletin.js'));

// 1. OB Validity Duration calculation
const dur = ob.computeOBValidityDuration('2026-12-12T08:00', '2026-12-14T16:00', 480);
assert.equal(dur.minutes, 3360, 'Expected 56h = 3360 minutes');
assert.equal(dur.days, 2);
assert.equal(dur.hours, 56);
assert.equal(dur.shifts, 7);
assert.ok(dur.label.includes('2d 8h') && dur.label.includes('7.0 shifts'), `Unexpected label: ${dur.label}`);

const badDur = ob.computeOBValidityDuration('2026-12-14T16:00', '2026-12-12T08:00', 480);
assert.equal(badDur.minutes, 0, 'Inverted window must yield 0 minutes');

// 2. Availability filters for Operator ID, W/S ID, and Op ID
const availOp = { employee_code: 'OP-1', unavailable_windows: [] };
const busyOp = { employee_code: 'OP-2', unavailable_windows: [{ from_date: '2026-12-13', to_date: '2026-12-13', reason: 'Leave' }] };
assert.equal(ob.isOperatorAvailable(availOp, '2026-12-12T08:00', '2026-12-14T16:00', '', {}), true);
assert.equal(ob.isOperatorAvailable(availOp, '2026-12-12T08:00', '2026-12-14T16:00', '', { 'OP-1': 1.0 }), false, 'Fully allocated operator hidden');
assert.equal(ob.isOperatorAvailable(availOp, '2026-12-12T08:00', '2026-12-14T16:00', 'OP-1', { 'OP-1': 1.0 }), true, 'Currently selected operator remains visible');
assert.equal(ob.isOperatorAvailable(busyOp, '2026-12-12T08:00', '2026-12-14T16:00', '', {}), false, 'Unavailable operator hidden');

const activeMc = { id: 'MC-1', status: 'ACTIVE', unavailable_windows: [], is_shared_resource: false };
const downMc = { id: 'MC-2', status: 'BREAKDOWN', unavailable_windows: [], is_shared_resource: false };
const sharedMc = { id: 'EMB-10H', status: 'ACTIVE', unavailable_windows: [], is_shared_resource: true };
assert.equal(ob.isWorkstationAvailable(activeMc, '2026-12-12T08:00', '2026-12-14T16:00', '', {}), true);
assert.equal(ob.isWorkstationAvailable(downMc, '2026-12-12T08:00', '2026-12-14T16:00', '', {}), false, 'Breakdown machine hidden');
assert.equal(ob.isWorkstationAvailable(sharedMc, '2026-12-12T08:00', '2026-12-14T16:00', '', { 'EMB-10H': 1.0 }), true, 'Shared machine remains available');

const usedOps = new Set(['PF-001']);
assert.equal(ob.isOperationAvailable({ op_code: 'PF-001', active: true }, '', usedOps), false, 'Already-used op hidden');
assert.equal(ob.isOperationAvailable({ op_code: 'PF-001', active: true }, 'PF-001', usedOps), true, 'Current row op stays visible');
assert.equal(ob.isOperationAvailable({ op_code: 'PF-002', active: false }, '', usedOps), false, 'Inactive op hidden');

// 3. Dynamic RFID reader assignment only picks IN_SERVICE readers
const readers = [
  { reader_id: 'NFC-1', reader_type: 'NFC', status: 'OUT_OF_SERVICE' },
  { reader_id: 'NFC-2', reader_type: 'NFC', status: 'IN_SERVICE' },
  { reader_id: 'UHF-1', reader_type: 'UHF', status: 'MAINTENANCE' },
  { reader_id: 'UHF-2', reader_type: 'UHF', status: 'IN_SERVICE' }
];
const assigned = ob.autoAssignOBRFID([
  { section: 'Prep & Fusing', operation_id: 'PF-1', description: 'Fuse', machine_type: 'FUSING', sam: 0.4 },
  { section: 'Assembly', operation_id: 'AS-1', description: 'Join', machine_type: 'SNLS', sam: 0.8 }
], readers);
assert.equal(assigned[0].reader_id, 'NFC-2', 'Must skip OUT_OF_SERVICE NFC-1');
assert.equal(assigned[1].reader_id, 'UHF-2', 'Must skip MAINTENANCE UHF-1');

// 4. RFID mode derivation (incl. Single Bundle & Bundle to Single)
assert.equal(ob.deriveRowRFIDMode({ track_bundle_alone: true }), 'SINGLE_BUNDLE');
assert.equal(ob.deriveRowRFIDMode({ track_bundle_with_bundle: true }), 'BUNDLE_WITH_BUNDLE');
assert.equal(ob.deriveRowRFIDMode({ track_bundle_to_single: true }), 'BUNDLE_TO_SINGLE');
assert.equal(ob.deriveRowRFIDMode({ track_single_pc: true }), 'SINGLE_PC');
assert.equal(ob.deriveRowRFIDMode({ track_validate: true }), 'VALIDATE');

// 5. Auto-populate No. of W/S from PO Qty + Available Days
const pop = ob.autoPopulateWorkstationsFromPO([
  { section: 'Prep & Fusing', operation_id: 'PF-1', description: 'Fuse', machine_type: 'FUSING', sam: 0.50, operator_eff_pct: 100, machine_eff_pct: 100 }
], 480, 70, 5000, 10, 0);
assert.ok(pop[0].no_of_ws >= 0.5 && pop[0].operator_alloc === pop[0].no_of_ws, 'W/S auto-populated from PO data');

// 6. Validator instruction auto-generation & CSV export columns
const bul = ob.computeBulletin([
  { section: 'Prep & Fusing', operation_id: 'PF-1', description: 'Fuse WB', machine_type: 'FUSING', sam: 0.5, track_bundle_to_single: true, track_validate: true }
], 480, 70, 0, null, 1000);
assert.ok(bul.operations[0].validator_instruction.includes('Fuse WB'), 'Validator instruction must be populated');
const csv = ob.exportToCSV({ style_code: 'ST-1', operations: bul.operations, shift_minutes: 480, target_efficiency_pct: 70 });
assert.ok(csv.includes('Single Bundle') && csv.includes('Bundle to Single'), 'CSV must include Single Bundle and Bundle to Single headers');

// 7. Operator/Machine idle capacity & multi-operator sub-row splitting (e.g. 1200 target across 3 operators)
const capAvail = ob.computeRemainingOperatorCap({ employee_code: 'OP-1' }, { 'OP-1': 0.5 }, '');
assert.equal(capAvail, 0.5, '50% idle operator capacity must remain available for next ops');
const mcCapAvail = ob.computeRemainingMachineCap({ id: 'MC-1', is_shared_resource: false }, { 'MC-1': 0.5 }, '');
assert.equal(mcCapAvail, 0.5, '50% idle machine capacity must remain available');
const split = ob.splitOperationByAllocations(
  { section: 'Back Section', operation_id: 'PB015', description: 'Dart Making', sam: 0.50, machine_type: 'SNLS' },
  [
    { operator_id: 'OP-1', eff_pct: 100, avail_cap: 1.0 },
    { operator_id: 'OP-2', eff_pct: 90, avail_cap: 1.0 },
    { operator_id: 'OP-3', eff_pct: 100, avail_cap: 1.0 }
  ],
  [],
  1200,
  336
);
assert.equal(split.length, 3, 'Must split into 3 sub-rows for 3 selected operators');
assert.equal(split[0].operator_id, 'OP-1');
assert.equal(split[2]._sub_total, 3);

// 8. Static HTML contract checks
const obHtml = fs.readFileSync(path.join(__dirname, '..', 'services/edge-daemon/internal/web/static/operation_bulletin.html'), 'utf8');
['inp-valid-from', 'inp-valid-to', 'ob-validity-duration', 'Single Bundle', 'Bundle to Single', 'ob-op-alloc-dialog', 'ob-ws-alloc-dialog', 'Workstation Description', 'Operator Allocation', 'btn-sync-latest-wip'].forEach((tok) => {
  assert.ok(obHtml.includes(tok), `operation_bulletin.html missing ${tok}`);
});

console.log('PASS: v67 OB worksheet validity, availability dropdowns, dynamic RFID reader wiring, Bundle to Single & Validator contracts verified.');
