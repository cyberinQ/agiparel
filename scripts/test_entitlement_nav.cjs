// Author: Sunil Jain, CyberinQ LLC — Verify entitlement_nav.js surfaces RFID/Costing/CEO and badges locked routes.
'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

class El {
  constructor(tag = 'div') {
    this.tagName = tag; this.children = []; this.attrs = {}; this.dataset = {};
    this.style = {}; this.textContent = ''; this.className = ''; this.id = ''; this.title = '';
  }
  get firstChild() { return this.children[0] || null; }
  setAttribute(k, v) { this.attrs[k] = String(v); }
  getAttribute(k) { return this.attrs[k] || ''; }
  appendChild(c) { this.children.push(c); return c; }
  insertBefore(c) { this.children.unshift(c); return c; }
}

const body = new El('body');
const existingLink = new El('a');
existingLink.setAttribute('href', '/cutting/sop2');
existingLink.textContent = 'Cutting SOP-2';
body.appendChild(existingLink);

const byId = {};
const ctx = vm.createContext({
  document: {
    body,
    getElementById: id => byId[id] || null,
    querySelectorAll: sel => (sel === 'a[href]' ? [existingLink] : []),
    createElement: tag => {
      const el = new El(tag);
      return new Proxy(el, {
        set(target, prop, val) {
          target[prop] = val;
          if (prop === 'id' && val) byId[val] = target;
          return true;
        }
      });
    }
  },
  fetch: () => Promise.resolve({
    ok: true,
    json: () => Promise.resolve({
      bundle: 'floor_rfid',
      locked_routes: {
        '/cutting/sop2': 'cutting_profit',
        '/costing': 'commercial',
        '/static/ceo_dashboard.html': 'enterprise'
      }
    })
  }),
  URL, String, Object, Array, Promise, console
});

const src = fs.readFileSync(path.join(__dirname, '../services/edge-daemon/internal/web/static/entitlement_nav.js'), 'utf8');
vm.runInContext(src, ctx, { filename: 'entitlement_nav.js' });

setImmediate(() => {
  const strip = byId['ag-entitlement-strip'];
  assert(strip, 'entitlement strip was not mounted');
  assert.equal(byId['ag-entitlement-bundle-pill'].textContent, 'Bundle: floor_rfid');
  assert.equal(existingLink.dataset.entitlementLocked, 'cutting_profit');

  const links = strip.children[0].children;
  assert.equal(links.length, 3);
  assert.equal(links[0].getAttribute('href'), '/rfid-tags');
  assert.equal(links[0].dataset.entitlementLocked, undefined);
  assert.equal(links[1].getAttribute('href'), '/costing');
  assert.equal(links[1].dataset.entitlementLocked, 'commercial');
  assert.equal(links[2].getAttribute('href'), '/ceo');
  assert.equal(links[2].dataset.entitlementLocked, 'enterprise');

  console.log('PASS: Entitlement-aware nav surfaces RFID/Costing/CEO and badges locked bundle tiers');
});
