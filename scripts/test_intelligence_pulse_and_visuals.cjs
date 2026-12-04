// Author: Sunil Jain, CyberinQ LLC — Verify Module 09 live pulse API, SVG stage funnel, and CEO 3-Layer DPP SVG bar.
'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');

const root = path.resolve(__dirname, '..');
const read = p => fs.readFileSync(path.join(root, p), 'utf8');

const go = read('services/edge-daemon/cmd/server/workbench_persistence_v56.go');
assert(go.includes('/api/v1/workbench/intelligence-pulse'), 'missing intelligence-pulse route');
assert(go.includes('SAVEPOINT sp_cnt'), 'missing SAVEPOINT protection in tenant table count');

const pulseJs = read('services/edge-daemon/internal/web/static/intelligence_pulse.js');
assert(pulseJs.includes('/api/v1/workbench/intelligence-pulse'), 'intelligence_pulse.js not wired to API');
assert(pulseJs.includes('<svg viewBox='), 'intelligence_pulse.js missing SVG funnel');

const intelHtml = read('services/edge-daemon/internal/web/static/factory_intelligence.html');
assert(intelHtml.includes('intelligence_pulse.js'), 'factory_intelligence.html missing intelligence_pulse.js');

const ceoHtml = read('services/edge-daemon/internal/web/static/ceo_dashboard.html');
assert(ceoHtml.includes('id="dpp-visual-bar"'), 'ceo_dashboard.html missing dpp-visual-bar');

const dppJs = read('services/edge-daemon/internal/web/static/dpp_three_layer.js');
assert(dppJs.includes('dpp-visual-bar') && dppJs.includes('<svg viewBox='), 'dpp_three_layer.js missing SVG variance bar');

console.log('PASS: Module 09 live PostgreSQL pulse + SVG funnel and CEO 3-Layer DPP SVG variance bar');
