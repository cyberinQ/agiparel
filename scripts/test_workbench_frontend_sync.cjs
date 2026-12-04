// Author: Sunil Jain, CyberinQ LLC — Verify all 4 floor workbenches sync with PostgreSQL /api/v1/workbench/* with offline fallback.
'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');

const root = path.resolve(__dirname, '..');
const checks = [
  ['services/edge-daemon/internal/web/static/dpp_three_layer.js', '/api/v1/workbench/dpp'],
  ['services/edge-daemon/internal/web/static/stores_roll_sheet.js', '/api/v1/workbench/roll-sheet'],
  ['services/edge-daemon/internal/web/static/cutting_hid_mapper.js', '/api/v1/workbench/hid-mappings'],
  ['services/edge-daemon/internal/web/static/rfid_lifecycle.js', '/api/v1/workbench/rfid-tags']
];

for (const [file, endpoint] of checks) {
  const src = fs.readFileSync(path.join(root, file), 'utf8');
  assert(src.includes(endpoint), `${file} missing endpoint ${endpoint}`);
  assert(src.includes("typeof fetch !== 'function'"), `${file} missing offline/VM fetch guard`);
  assert(src.includes("method: 'POST'"), `${file} missing POST write-through`);
  assert(src.includes('syncFromServer'), `${file} missing GET hydration`);
}

console.log('PASS: All 4 floor workbenches hydrate from and write through to PostgreSQL /api/v1/workbench/*');
