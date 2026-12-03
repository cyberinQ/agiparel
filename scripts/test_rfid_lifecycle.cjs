// Author: Sunil Jain, CyberinQ LLC — Verify RFID Tag Lifecycle Console (Commission, Map, Remap, Split, Combine, Return/Retire).
'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

class El {
  constructor(tag = 'div') {
    this.tagName = tag; this.children = []; this.events = {}; this.textContent = '';
    this.value = ''; this.disabled = false; this.style = {}; this.className = '';
  }
  appendChild(c) { this.children.push(c); }
  replaceChildren(...c) { this.children = [...c]; }
  addEventListener(n, fn) { (this.events[n] ??= []).push(fn); }
  fire(n, ev = {}) { for (const fn of this.events[n] || []) fn({ preventDefault() {}, ...ev }); }
}

const ids = [
  'kpi-total', 'kpi-unused', 'kpi-mapped', 'kpi-retired', 'kpi-events', 'rfid-export', 'rfid-status',
  'comm-type', 'comm-epc', 'comm-btn',
  'map-epc', 'map-target-type', 'map-target-id', 'map-po', 'map-qty', 'map-zone', 'map-btn',
  'remap-old', 'remap-new', 'remap-disp', 'remap-reason', 'remap-btn',
  'split-parent', 'split-child-a', 'split-qty-a', 'split-child-b', 'split-qty-b', 'split-reason', 'split-btn',
  'comb-src-a', 'comb-src-b', 'comb-dest', 'comb-target-id', 'comb-reason', 'comb-btn',
  'ret-epc', 'ret-action', 'ret-reason', 'ret-btn',
  'rfid-search', 'rfid-filter-status', 'rfid-pool-body', 'rfid-audit-body'
];
const nodes = Object.fromEntries(ids.map(id => [id, new El()]));
nodes['comm-type'].value = 'UHF_BUNDLE';
nodes['map-target-type'].value = 'BUNDLE';
nodes['remap-disp'].value = 'FAULTY';
nodes['ret-action'].value = 'UNUSED';
nodes['rfid-filter-status'].value = 'ALL';

const storage = new Map();
const ctx = vm.createContext({
  document: {
    getElementById: id => nodes[id] || null,
    createElement: tag => new El(tag),
    querySelectorAll: () => []
  },
  localStorage: { getItem: k => storage.get(k) || null, setItem: (k, v) => storage.set(k, v) },
  Number, String, Array, Object, Date, JSON, Math, console
});

const src = fs.readFileSync(path.join(__dirname, '../services/edge-daemon/internal/web/static/rfid_lifecycle.js'), 'utf8');
vm.runInContext(src, ctx, { filename: 'rfid_lifecycle.js' });

// 1. Commission 5 tags into UNUSED pool
for (const epc of ['E2800001', 'E2800002', 'E2800003', 'E2800004', 'E2800005']) {
  nodes['comm-epc'].value = epc;
  nodes['comm-btn'].fire('click');
}
assert.equal(nodes['kpi-total'].textContent, '5');
assert.equal(nodes['kpi-unused'].textContent, '5');

// 2. Map E2800001 to B-001 (25 pcs)
nodes['map-epc'].value = 'E2800001';
nodes['map-target-id'].value = 'B-001';
nodes['map-po'].value = '02-BC-3853';
nodes['map-qty'].value = '25';
nodes['map-zone'].value = 'CUTTING';
nodes['map-btn'].fire('click');
assert.equal(nodes['kpi-mapped'].textContent, '1');
assert.equal(nodes['kpi-unused'].textContent, '4');

// 3. Remap E2800001 (FAULTY) -> E2800002
nodes['remap-old'].value = 'E2800001';
nodes['remap-new'].value = 'E2800002';
nodes['remap-btn'].fire('click');
assert.equal(nodes['kpi-retired'].textContent, '1');
assert.equal(nodes['kpi-mapped'].textContent, '1');

// 4. Split E2800002 (25 pcs) -> E2800003 (23 pcs) + E2800004 (2 pcs)
nodes['split-parent'].value = 'E2800002';
nodes['split-child-a'].value = 'E2800003';
nodes['split-qty-a'].value = '23';
nodes['split-child-b'].value = 'E2800004';
nodes['split-qty-b'].value = '2';
nodes['split-btn'].fire('click');
assert.equal(nodes['kpi-mapped'].textContent, '2');
assert.equal(nodes['kpi-unused'].textContent, '2'); // E2800002 recycled + E2800005 unused

// 5. Combine E2800003 (23) + E2800004 (2) -> E2800005 (25)
nodes['comb-src-a'].value = 'E2800003';
nodes['comb-src-b'].value = 'E2800004';
nodes['comb-dest'].value = 'E2800005';
nodes['comb-target-id'].value = 'B-001-REJOINED';
nodes['comb-btn'].fire('click');
assert.equal(nodes['kpi-mapped'].textContent, '1');
assert.equal(nodes['kpi-unused'].textContent, '3');

// 6. Return E2800005 to UNUSED pool
nodes['ret-epc'].value = 'E2800005';
nodes['ret-action'].value = 'UNUSED';
nodes['ret-btn'].fire('click');
assert.equal(nodes['kpi-mapped'].textContent, '0');
assert.equal(nodes['kpi-unused'].textContent, '4');

console.log('PASS: RFID Tag Lifecycle Console (Commission, Map, Remap, Split, Combine, Return/Retire)');
