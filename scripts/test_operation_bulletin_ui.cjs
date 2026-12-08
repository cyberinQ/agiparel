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

console.log('PASS: test_operation_bulletin_ui (IE formulas, 21-type machinery rollup, manual summary, CSV export)');
