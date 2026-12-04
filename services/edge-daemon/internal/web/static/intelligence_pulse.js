// Author: Sunil Jain, CyberinQ LLC — Minimalist live PostgreSQL signal bar & SVG stage funnel for Module 09.
(() => {
  'use strict';
  const host = document.getElementById('intel-funnel-bar');
  if (!host) return;

  function renderPulse(data) {
    const m = (data && data.metrics) || {};
    const stages = [
      { label: '01 Setup', val: m.setup_facts, href: '/factory-setup' },
      { label: '02 Orders', val: m.buyer_orders, href: '/buyer-review' },
      { label: '04 Rolls', val: m.mill_rolls, href: '/stores' },
      { label: '05 Cuts', val: m.cut_drafts, href: '/cutting' },
      { label: 'HID Maps', val: m.hid_bundle_maps, href: '/cutting' },
      { label: 'RFID Pool', val: m.rfid_tags_total, href: '/rfid-tags' },
      { label: 'DPP Plans', val: m.dpp_entries, href: '/ceo' }
    ];

    const numericVals = stages.map(s => (typeof s.val === 'number' ? s.val : 0));
    const maxVal = Math.max(1, ...numericVals);

    const bars = stages.map((st, idx) => {
      const known = typeof st.val === 'number';
      const v = known ? st.val : 0;
      const pct = known ? Math.max(4, Math.round((v / maxVal) * 100)) : 0;
      const x = idx * 112 + 8;
      const barH = Math.round((pct / 100) * 52);
      const y = 62 - barH;
      const fill = known ? (v > 0 ? '#167e88' : '#cbd5e1') : '#e2e8f0';
      const txt = known ? String(v) : '—';
      return `<g transform="translate(${x},0)">
        <rect x="14" y="${y}" width="64" height="${barH}" rx="4" fill="${fill}"></rect>
        <text x="46" y="${Math.max(12, y - 5)}" text-anchor="middle" font-size="12" font-weight="700" fill="#0f172a">${txt}</text>
        <text x="46" y="78" text-anchor="middle" font-size="10" font-weight="600" fill="#475569">${st.label}</text>
      </g>`;
    }).join('');

    const links = stages.map(st => {
      const valTxt = typeof st.val === 'number' ? st.val : '—';
      return `<a href="${st.href}" style="text-decoration:none;color:#0f172a;background:#f8fafc;border:1px solid #e2e8f0;border-radius:6px;padding:4px 9px;font-size:12px;font-weight:700;">${st.label}: <span style="color:#167e88;">${valTxt}</span></a>`;
    }).join('');

    host.innerHTML = `
      <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:8px;margin-bottom:8px;">
        <strong style="font-size:13px;color:#0f172a;">Live Factory Telemetry Pulse (PostgreSQL · Tenant-Scoped)</strong>
        <div style="display:flex;gap:8px;font-size:12px;font-weight:700;">
          <a href="/rfid-tags" style="color:#167e88;text-decoration:none;">RFID Pool →</a>
          <a href="/ceo" style="color:#167e88;text-decoration:none;">CEO Tower →</a>
        </div>
      </div>
      <div style="overflow-x:auto;">
        <svg viewBox="0 0 792 88" width="100%" height="88" role="img" aria-label="Live factory stage counts" style="max-width:792px;display:block;">
          ${bars}
        </svg>
      </div>
      <div style="display:flex;flex-wrap:wrap;gap:6px;margin-top:8px;">${links}</div>
    `;
  }

  if (typeof fetch !== 'function') return;
  fetch('/api/v1/workbench/intelligence-pulse', { credentials: 'same-origin', cache: 'no-store' })
    .then(r => r.ok ? r.json() : null)
    .then(data => { if (data) renderPulse(data); })
    .catch(() => {});
})();
