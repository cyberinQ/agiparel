// Author: Sunil Jain, CyberinQ LLC — Verify USB-HID CF-RU5202 cursor-driven sequential tag mapper.
'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

class El {
  constructor(tag = 'div') {
    this.tagName = tag; this.children = []; this.events = {}; this.textContent = '';
    this.value = ''; this.hidden = false; this.disabled = false; this.style = {};
  }
  appendChild(c) { this.children.push(c); }
  replaceChildren(...c) { this.children = [...c]; }
  addEventListener(n, fn) { (this.events[n] ??= []).push(fn); }
  focus() {}
  fire(n, ev = {}) { for (const fn of this.events[n] || []) fn({ preventDefault() {}, ...ev }); }
}

const ids = [
  'hid-tag-mapper', 'hid-progress', 'hid-active-bundle', 'hid-scan-input',
  'hid-undo', 'hid-mark-faulty', 'hid-slice-start', 'hid-slice-end',
  'hid-apply-slice', 'hid-export', 'hid-status', 'hid-queue-body'
];
const nodes = Object.fromEntries(ids.map(id => [id, new El()]));
nodes['hid-tag-mapper'].hidden = true;
const docHandlers = {};
const storage = new Map();
const ctx = vm.createContext({
  document: {
    getElementById: id => nodes[id] || null,
    createElement: tag => new El(tag),
    addEventListener: (n, fn) => (docHandlers[n] ??= []).push(fn)
  },
  localStorage: {
    getItem: k => storage.get(k) || null,
    setItem: (k, v) => storage.set(k, v)
  },
  Number, String, Array, Object, JSON, Math, console
});

const src = fs.readFileSync(path.join(__dirname, '../services/edge-daemon/internal/web/static/cutting_hid_mapper.js'), 'utf8');
vm.runInContext(src, ctx, { filename: 'cutting_hid_mapper.js' });

const draft = {
  draft_id: '11111111-1111-4111-8111-111111111111',
  cut_no: 1,
  bundles: [
    { label_code: 'CB08-0001', color_code: 'BLACK', size_code: '32/30', part_code: 'FRONT', ply_start: 1, ply_end: 25, piece_count: 25 },
    { label_code: 'CB08-0002', color_code: 'BLACK', size_code: '32/30', part_code: 'BACK', ply_start: 1, ply_end: 25, piece_count: 25 },
    { label_code: 'CB08-0003', color_code: 'BLACK', size_code: '32/30', part_code: 'WAIST', ply_start: 1, ply_end: 25, piece_count: 25 }
  ]
};

for (const fn of docHandlers['cut-draft-selected'] || []) fn({ detail: { draft } });
assert.equal(nodes['hid-tag-mapper'].hidden, false);
assert.match(nodes['hid-active-bundle'].textContent, /CB08-0001/);

nodes['hid-scan-input'].value = 'E280117000000201';
nodes['hid-scan-input'].fire('keydown', { key: 'Enter' });
assert.match(nodes['hid-progress'].textContent, /Mapped 1 \/ 3/);
assert.match(nodes['hid-active-bundle'].textContent, /CB08-0002/);

nodes['hid-scan-input'].value = 'E280117000000201';
nodes['hid-scan-input'].fire('keydown', { key: 'Enter' });
assert.match(nodes['hid-status'].textContent, /Duplicate scan blocked/);
assert.match(nodes['hid-active-bundle'].textContent, /CB08-0002/);

nodes['hid-undo'].fire('click');
assert.match(nodes['hid-progress'].textContent, /Mapped 0 \/ 3/);
assert.match(nodes['hid-active-bundle'].textContent, /CB08-0001/);

nodes['hid-slice-start'].value = '2';
nodes['hid-slice-end'].value = '3';
nodes['hid-apply-slice'].fire('click');
assert.match(nodes['hid-progress'].textContent, /Mapped 0 \/ 2/);
assert.match(nodes['hid-active-bundle'].textContent, /CB08-0002/);

console.log('PASS: USB-HID CF-RU5202 cursor-driven sequential tag mapper (auto-advance, dedup, undo, helper slice)');
