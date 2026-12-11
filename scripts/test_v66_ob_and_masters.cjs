'use strict';
// Author: Sunil Jain, CyberinQ LLC — Contract & math test for v66 Module 01 Masters & OB Engine
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const ob = require(path.join(__dirname, '..', 'services/edge-daemon/internal/web/static/operation_bulletin.js'));

// 1. Dual cumulative efficiency (Op. Eff. % * Mc. Eff. %), fractional allocation, SAM-driven occupation hours
const ops = [
  { section: 'Back Section', operation_id: 'PB015', description: 'Dart Making', operator_id: 'NGOK-32189', machine_id: 'MC-37', machine_type: 'SNLS', sam: 0.40, operator_eff_pct: 90, machine_eff_pct: 95, operator_alloc: 0.5, no_of_ws: 0.5 },
  { section: 'Back Section', operation_id: 'PB022', description: 'Welt Facing', operator_id: 'NGOK-32189', machine_id: 'MC-37', machine_type: 'SNLS', sam: 0.40, operator_eff_pct: 100, machine_eff_pct: 100, operator_alloc: 0.5, no_of_ws: 0.5 },
  { section: 'Prep & Fusing', operation_id: 'EMB-01', description: '10-Head Logo Embroidery (4 lines)', machine_id: 'EMB-10H-01', machine_type: 'EMBROIDERY-10H', sam: 2.50, operator_eff_pct: 100, machine_eff_pct: 100, operator_alloc: 1.0, no_of_ws: 1.0, is_shared_decoupled: true, target_per_hr_override: 240, target_per_day_override: 1920, manual_duration_hrs: 40 },
  { section: 'Quality & Pressing', operation_id: 'CH1', description: 'Back Panel 100% Inspection', operator_id: 'NGOK-85852', machine_type: 'CHECKER', sam: 0, no_of_ws: 1, track_validate: true }
];

const res = ob.computeBulletin(ops, 480, 100, 0, null, 12000);
const dart = res.operations.find((o) => o.operation_id === 'PB015');
const emb = res.operations.find((o) => o.operation_id === 'EMB-01');
assert.ok(dart, 'PB015 present');
// 60 / 0.40 * 0.90 * 0.95 = 128.25 -> 128/hr
assert.equal(dart.target_per_hr, 128, 'Dual Op Eff (90%) x Mc Eff (95%) must govern Target/Hr');
// Occupation hours = 12000 * 0.40 / (60 * 0.5 * 0.90 * 0.95) = 4800 / 25.65 = 187.1h
assert.ok(dart.occupied_hours > 180 && dart.occupied_hours < 195, `Expected ~187.1h occupation, got ${dart.occupied_hours}`);
// Shared / Decoupled embroidery must NOT be marked bottleneck and must NOT inflate line Total SAM
assert.equal(emb.is_bottleneck, false, 'Shared/Decoupled op must not be single-line bottleneck');
assert.equal(emb.occupied_hours, 40, 'Shared/Decoupled op must honor manual duration');
assert.equal(res.summary.total_sam, 0.80, 'Total line SAM excludes decoupled shared op');
// NGOK-32189 has 0.5 + 0.5 = 1.00 total allocation -> zero over-allocation warning
assert.ok(!res.summary.governance_warnings.some((w) => w.includes('NGOK-32189') && w.includes('>1.00')), '1.00 fractional sum must not trigger over-allocation');

// 2. Over-allocation > 1.00 triggers clear warning with Suggested fix
ops[1].operator_alloc = 0.75;
const resOver = ob.computeBulletin(ops, 480, 100, 0, null, 12000);
assert.ok(resOver.summary.governance_warnings.some((w) => w.includes('NGOK-32189') && w.includes('1.25') && w.includes('Suggested fix:')), 'Operator > 1.00 fractional allocation must warn with Suggested fix');

// 3. Static asset contract checks for Module 01 & OB v66
const root = path.resolve(__dirname, '..');
const fHtml = fs.readFileSync(path.join(root, 'services/edge-daemon/internal/web/static/factory_setup.html'), 'utf8');
const obHtml = fs.readFileSync(path.join(root, 'services/edge-daemon/internal/web/static/operation_bulletin.html'), 'utf8');
assert.ok(fHtml.includes('factory_masters_v66.js') && fHtml.includes('Spare Parts Catalog') && fHtml.includes('Operation Capabilities'), 'Module 01 missing v66 Operators/Machines/Spares UI');
assert.ok(obHtml.includes('Machine ID') && obHtml.includes('Mc. Eff. %') && obHtml.includes('Op. Alloc.') && obHtml.includes('Occ. (Hrs/d)') && obHtml.includes('ob-qc-dialog'), 'OB HTML missing v66 columns & QC escalation modal');

console.log('PASS: v66 Module 01 Operators/Checkers/Machines/Spares & OB dual-eff/fractional/shared/QC contracts verified.');
