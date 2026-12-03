// Author: Sunil Jain, CyberinQ LLC — Verify Supplier Roll-Sheet Upload & Short/Excess/Claim reconciliation.
'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

class El {
  constructor(tag = 'div') {
    this.tagName = tag; this.children = []; this.events = {}; this.textContent = '';
    this.value = ''; this.disabled = false; this.style = {};
  }
  appendChild(c) { this.children.push(c); }
  replaceChildren(...c) { this.children = [...c]; }
  addEventListener(n, fn) { (this.events[n] ??= []).push(fn); }
  focus() {}
  async fire(n, ev = {}) { for (const fn of this.events[n] || []) await fn({ preventDefault() {}, target: this, ...ev }); }
}

const ids = [
  'supplier-roll-sheet-panel', 'rs-po', 'rs-file', 'rs-template', 'rs-export',
  'rs-check-serial', 'rs-check-len', 'rs-check-wid', 'rs-check-epc', 'rs-map-btn',
  'rs-summary', 'rs-status', 'rs-body'
];
const nodes = Object.fromEntries(ids.map(id => [id, new El()]));
const storage = new Map();
const ctx = vm.createContext({
  document: { getElementById: id => nodes[id] || null, createElement: tag => new El(tag) },
  localStorage: { getItem: k => storage.get(k) || null, setItem: (k, v) => storage.set(k, v) },
  Number, String, Array, Object, JSON, Math, console
});

const src = fs.readFileSync(path.join(__dirname, '../services/edge-daemon/internal/web/static/stores_roll_sheet.js'), 'utf8');
vm.runInContext(src, ctx, { filename: 'stores_roll_sheet.js' });

(async () => {
  nodes['rs-po'].value = '02-BC-3853';
  const csv = [
    'serial_no,supplier_code,fabric_desc,color,width_cm,length_m,shade',
    'RL-001,SUP-01,Twill,BLACK,150,100.0,SHADE-A',
    'RL-002,SUP-01,Twill,BLACK,150,100.0,SHADE-A'
  ].join('\n');
  await nodes['rs-file'].fire('change', { target: { files: [{ text: async () => csv }] } });
  assert.match(nodes['rs-summary'].textContent, /Expected: 2 · Mapped: 0 · Short \(Missing\): 2/);

  // Map RL-001 within tolerance -> MAPPED
  nodes['rs-check-serial'].value = 'RL-001';
  nodes['rs-check-len'].value = '99.5';
  nodes['rs-check-wid'].value = '150';
  nodes['rs-check-epc'].value = 'E280117000000301';
  await nodes['rs-map-btn'].fire('click');
  assert.match(nodes['rs-summary'].textContent, /Mapped: 1 · Short \(Missing\): 1/);

  // Map RL-002 with >2% shortage -> CLAIM
  nodes['rs-check-serial'].value = 'RL-002';
  nodes['rs-check-len'].value = '94.0';
  nodes['rs-check-wid'].value = '150';
  nodes['rs-check-epc'].value = 'E280117000000302';
  await nodes['rs-map-btn'].fire('click');
  assert.match(nodes['rs-summary'].textContent, /Claims \(>2% \/ narrow\): 1/);

  // Map unlisted RL-999 -> EXCESS
  nodes['rs-check-serial'].value = 'RL-999';
  nodes['rs-check-len'].value = '80.0';
  nodes['rs-check-epc'].value = 'E280117000000303';
  await nodes['rs-map-btn'].fire('click');
  assert.match(nodes['rs-summary'].textContent, /Excess \(Unlisted\): 1/);

  console.log('PASS: Supplier roll-sheet upload, USB-HID tag mapping, Short/Excess/Claim reconciliation');
})();
