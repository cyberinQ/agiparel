// Author: Sunil Jain, CyberinQ LLC
// Contract test for reusable physical RFID workflows: bulk commission, TRIM/ROLL/BUNDLE mapping,
// in-place Edit/Reconfigure, one-step Reassign (cycle increment), Physical Scan/Move, and Faulty Recovery.
'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

class El {
  constructor(tag = 'div') {
    this.tagName = tag; this.children = []; this.events = {}; this.textContent = '';
    this.value = ''; this.checked = true; this.disabled = false; this.hidden = false;
    this.style = {}; this.className = ''; this.dataset = {};
    this.classList = { toggle: () => {}, add: () => {}, remove: () => {} };
  }
  appendChild(c) { this.children.push(c); return c; }
  replaceChildren(...c) { this.children = [...c]; }
  addEventListener(n, fn) { (this.events[n] ??= []).push(fn); }
  fire(n, ev = {}) { for (const fn of this.events[n] || []) fn({ preventDefault() {}, ...ev }); }
}

const ids = [
  'kpi-total', 'kpi-unused', 'kpi-mapped', 'kpi-retired', 'kpi-events', 'rfid-export', 'rfid-status', 'rfid-material-strip',
  'comm-type', 'comm-epc', 'comm-btn', 'comm-reusable', 'comm-human', 'comm-bulk', 'comm-bulk-btn',
  'map-epc', 'map-target-type', 'map-target-id', 'map-po', 'map-style', 'map-color', 'map-size', 'map-qty', 'map-uom', 'map-zone', 'map-bulletin', 'map-mode', 'map-btn',
  'edit-epc', 'edit-tag-type', 'edit-reusable', 'edit-human', 'edit-target-type', 'edit-target-id', 'edit-po', 'edit-style', 'edit-color', 'edit-size', 'edit-qty', 'edit-uom', 'edit-zone', 'edit-bulletin', 'edit-mode', 'edit-reason', 'edit-btn', 'reassign-btn',
  'scan-epc', 'scan-bulletin', 'scan-op', 'scan-reader', 'scan-station', 'scan-zone', 'scan-mode', 'scan-qty', 'scan-reason', 'scan-btn',
  'remap-old', 'remap-new', 'remap-disp', 'remap-reason', 'remap-btn',
  'split-parent', 'split-child-a', 'split-qty-a', 'split-child-b', 'split-qty-b', 'split-reason', 'split-btn',
  'comb-src-a', 'comb-src-b', 'comb-dest', 'comb-target-id', 'comb-reason', 'comb-btn',
  'ret-epc', 'ret-action', 'ret-reason', 'ret-btn',
  'rfid-search', 'rfid-filter-status', 'rfid-filter-target', 'rfid-refresh', 'rfid-pool-body', 'rfid-audit-body',
  'pane-commission', 'pane-map', 'pane-edit', 'pane-scan', 'pane-remap', 'pane-split', 'pane-combine', 'pane-return'
];
const nodes = Object.fromEntries(ids.map(id => [id, new El()]));
nodes['comm-type'].value = 'UHF_TRIM';
nodes['comm-reusable'].checked = true;
nodes['map-target-type'].value = 'TRIM';
nodes['map-uom'].value = 'PCS';
nodes['map-mode'].value = 'TRIM_ISSUE';
nodes['remap-disp'].value = 'FAULTY';
nodes['ret-action'].value = 'RECOVER';
nodes['rfid-filter-status'].value = 'ALL';
nodes['rfid-filter-target'].value = 'ALL';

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

// 1. Bulk commission 3 reusable tags
nodes['comm-human'].value = 'TRM';
nodes['comm-bulk'].value = 'E280A001, E280A002\nE280A003';
nodes['comm-bulk-btn'].fire('click');
assert.equal(nodes['kpi-total'].textContent, '3');
assert.equal(nodes['kpi-unused'].textContent, '3');

// 2. Map E280A001 to a TRIM box (500 PCS)
nodes['map-epc'].value = 'E280A001';
nodes['map-target-id'].value = 'ZIP-YKK-01';
nodes['map-po'].value = '02-BC-3853';
nodes['map-style'].value = 'SWBS9064';
nodes['map-qty'].value = '500';
nodes['map-zone'].value = 'TRIM_STORE';
nodes['map-btn'].fire('click');
assert.equal(nodes['kpi-mapped'].textContent, '1');

// 3. Re-edit E280A001 in-place (adjust qty 500 -> 480, zone -> SEWING_PREP)
nodes['edit-epc'].value = 'E280A001';
nodes['edit-tag-type'].value = 'UHF_TRIM';
nodes['edit-reusable'].checked = true;
nodes['edit-target-type'].value = 'TRIM';
nodes['edit-target-id'].value = 'ZIP-YKK-01';
nodes['edit-po'].value = '02-BC-3853';
nodes['edit-style'].value = 'SWBS9064';
nodes['edit-qty'].value = '480';
nodes['edit-uom'].value = 'PCS';
nodes['edit-zone'].value = 'SEWING_PREP';
nodes['edit-reason'].value = 'Issued 20 pcs to sampling';
nodes['edit-btn'].fire('click');
assert.match(nodes['rfid-status'].textContent, /Saved reconfiguration/);

// 4. Record Physical Scan / Move at Bulletin Reader NFC-1 / Op PB199
nodes['scan-epc'].value = 'E280A001';
nodes['scan-reader'].value = 'NFC-1';
nodes['scan-station'].value = 'A1031';
nodes['scan-zone'].value = 'BACK_SECTION';
nodes['scan-mode'].value = 'TRIM_ISSUE';
nodes['scan-btn'].fire('click');
assert.match(nodes['rfid-status'].textContent, /Recorded physical scan/);

// 5. One-step Reassign reusable tag E280A001 from TRIM to a BUNDLE (cycle #2)
nodes['edit-target-type'].value = 'BUNDLE';
nodes['edit-target-id'].value = 'B-101';
nodes['edit-qty'].value = '25';
nodes['edit-zone'].value = 'CUTTING';
nodes['reassign-btn'].fire('click');
assert.match(nodes['rfid-status'].textContent, /cycle #2/);

// 6. Remap faulty E280A001 -> E280A002, then Recover E280A001 back to UNUSED!
nodes['remap-old'].value = 'E280A001';
nodes['remap-new'].value = 'E280A002';
nodes['remap-btn'].fire('click');
assert.equal(nodes['kpi-retired'].textContent, '1');

nodes['ret-epc'].value = 'E280A001';
nodes['ret-action'].value = 'RECOVER';
nodes['ret-btn'].fire('click');
assert.equal(nodes['kpi-retired'].textContent, '0');
assert.equal(nodes['kpi-unused'].textContent, '2'); // E280A001 recovered + E280A003 unused

console.log('PASS: Reusable RFID workflows (Bulk Commission, TRIM Map, Edit/Reconfigure, Physical Scan/Move, One-Step Reassign, Faulty Recover)');
