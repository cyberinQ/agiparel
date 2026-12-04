// Author: Sunil Jain, CyberinQ LLC — Verify Chapter 10 Hide/Unhide collapsible tray without deleting originals.
'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

class E {
  constructor(tag = 'div') {
    this.tagName = tag; this.children = []; this.listeners = {}; this._text = '';
    this.value = ''; this.hidden = false; this.disabled = false; this.open = false;
    this.className = ''; this.attributes = {}; this.style = {}; this.parentElement = null;
  }
  set textContent(v) { this._text = String(v ?? ''); this.children = []; }
  get textContent() { return this._text + this.children.map(c => c.textContent).join(''); }
  append(...nodes) { for (const n of nodes) { this.children.push(n); n.parentElement = this; } }
  replaceChildren(...nodes) { this._text = ''; this.children = []; this.append(...nodes); }
  remove() { if (this.parentElement) this.parentElement.children = this.parentElement.children.filter(x => x !== this); }
  addEventListener(name, cb) { (this.listeners[name] ??= []).push(cb); }
  fire(name, extra = {}) { for (const cb of this.listeners[name] || []) cb({ target: this, preventDefault() {}, ...extra }); }
  setAttribute(k, v) { this.attributes[k] = v; }
  querySelector(sel) {
    const cls = sel.startsWith('.') ? sel.slice(1) : '';
    return this.children.find(c => cls && c.className.split(/\s+/).includes(cls)) || null;
  }
  scrollIntoView() {}
}

const libPanel = new E('section');
const ids = ['feedback','files','selection','upload','drop','show-history','doc-list','total','library-progress','library-more','source-more','sort-by','sort-direction','refresh','source-details','inspect-title','inspect-desc','inspect-sha','inspect-readiness','download-source','search','evidence-message','segments','review-submit'];
const nodes = Object.fromEntries(ids.map(id => [id, new E()]));
libPanel.append(nodes['library-more']);

const storage = new Map();
const d = n => ({ id: `DOC-${n}`, filename: `SWB5906${n}-PO.pdf`, captured_at: '2026-12-03T10:00:00Z', version: 1, version_count: 1, current_version: true, format: 'pdf', status: 'EXTRACTED', segment_count: 2, sha256: 'a'.repeat(64) });
const source = fs.readFileSync(path.join(__dirname, '../services/edge-daemon/internal/web/static/documents.js'), 'utf8');

const ctx = vm.createContext({
  document: { getElementById: id => nodes[id] || null, createElement: tag => new E(tag), dispatchEvent() {} },
  localStorage: { getItem: k => storage.get(k) || null, setItem: (k, v) => storage.set(k, v) },
  fetch: async () => ({ ok: true, json: async () => ({ items: [d(1), d(2)], next_cursor: '', has_more: false }) }),
  URLSearchParams, window: { location: { search: '', hash: '' } }, setInterval() {},
  CustomEvent: class { constructor(type, opts) { this.type = type; this.detail = opts.detail; } },
  console, Array, String, Number, Map, Set, Date, JSON, Error, encodeURIComponent
});

vm.runInContext(source, ctx, { filename: 'documents.js' });

(async () => {
  for (let i = 0; i < 20; i++) await Promise.resolve();
  assert.equal(nodes['doc-list'].children.length, 2);
  assert.equal(libPanel.querySelector('.hidden-files-workbench'), null);

  // Click Hide on the first row
  const firstActionCell = nodes['doc-list'].children[0].children[2];
  const hideBtn = firstActionCell.children[1];
  assert.equal(hideBtn.textContent, 'Hide');
  hideBtn.fire('click');

  assert.equal(nodes['doc-list'].children.length, 1);
  assert.match(nodes.total.textContent, /1 loaded \(1 hidden\)/);
  const hiddenDrawer = libPanel.querySelector('.hidden-files-workbench');
  assert(hiddenDrawer, 'hidden files drawer should appear');
  assert.equal(hiddenDrawer.open, false, 'hidden files drawer must start collapsed');

  // Click Unhide all
  const unhideAll = hiddenDrawer.children[1].children[1];
  assert.equal(unhideAll.textContent, 'Unhide all');
  unhideAll.fire('click');

  assert.equal(nodes['doc-list'].children.length, 2);
  assert.equal(libPanel.querySelector('.hidden-files-workbench'), null);
  console.log('PASS: Chapter 10 Hide/Unhide collapsible drawer declutters active view without losing data');
})().catch(e => { console.error(e); process.exitCode = 1; });
