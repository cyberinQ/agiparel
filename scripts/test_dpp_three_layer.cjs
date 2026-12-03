// Author: Sunil Jain, CyberinQ LLC — Verify 3-Layer DPP (IE-Default -> FH Adjusted -> Actual) variance & reason rules.
'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

class El {
  constructor(tag = 'div') {
    this.tagName = tag; this.children = []; this.events = {}; this.textContent = '';
    this.value = ''; this.checked = false; this.disabled = false; this.style = {}; this.className = '';
  }
  appendChild(c) { this.children.push(c); }
  replaceChildren(...c) { this.children = [...c]; }
  addEventListener(n, fn) { (this.events[n] ??= []).push(fn); }
  fire(n) { for (const fn of this.events[n] || []) fn({ preventDefault() {} }); }
}

const ids = [
  'dpp-three-layer-panel', 'dpp-date', 'dpp-line', 'dpp-po', 'dpp-stage',
  'dpp-ie', 'dpp-adj', 'dpp-actual', 'dpp-reason', 'dpp-note', 'dpp-midday',
  'dpp-save', 'dpp-export', 'dpp-summary', 'dpp-status', 'dpp-body'
];
const nodes = Object.fromEntries(ids.map(id => [id, new El()]));
const storage = new Map();
const ctx = vm.createContext({
  document: { getElementById: id => nodes[id] || null, createElement: tag => new El(tag) },
  localStorage: { getItem: k => storage.get(k) || null, setItem: (k, v) => storage.set(k, v) },
  Number, String, Array, Object, Date, JSON, console
});

const src = fs.readFileSync(path.join(__dirname, '../services/edge-daemon/internal/web/static/dpp_three_layer.js'), 'utf8');
vm.runInContext(src, ctx, { filename: 'dpp_three_layer.js' });

// 1. Block adjustment without reason code
nodes['dpp-date'].value = '2026-12-03';
nodes['dpp-line'].value = 'LINE-01';
nodes['dpp-po'].value = '02-BC-3853';
nodes['dpp-stage'].value = 'SEWING';
nodes['dpp-ie'].value = '1000';
nodes['dpp-adj'].value = '850';
nodes['dpp-actual'].value = '820';
nodes['dpp-reason'].value = 'NONE';
nodes['dpp-save'].fire('click');
assert.match(nodes['dpp-status'].textContent, /Reason code is mandatory/);
assert.equal(nodes['dpp-body'].children.length, 0);

// 2. Save with valid reason code + mid-day override -> computes Realism (-150), Execution (-30), Total (-180)
nodes['dpp-reason'].value = 'OPERATOR_ABSENCE';
nodes['dpp-note'].value = '4 sewing operators absent';
nodes['dpp-midday'].checked = true;
nodes['dpp-save'].fire('click');
assert.equal(nodes['dpp-body'].children.length, 1);
assert.match(nodes['dpp-summary'].textContent, /Realism: -150/);
assert.match(nodes['dpp-summary'].textContent, /Execution: -30/);
assert.match(nodes['dpp-summary'].textContent, /Total: -180/);
assert.match(nodes['dpp-summary'].textContent, /Mid-day Overrides: 1/);

console.log('PASS: 3-Layer DPP enforces reason codes, logs mid-day overrides, and computes Realism/Execution/Total variances');
