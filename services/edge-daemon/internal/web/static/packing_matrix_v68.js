// Author: Sunil Jain, CyberinQ LLC — Export Packing Matrix & CBM Calculator UI (v68)
(() => {
  'use strict';
  const $ = id => document.getElementById(id);
  const btn = $('pm-calc-btn');
  if (!btn) return;

  function parseKV(raw) {
    const out = {};
    for (const part of String(raw || '').split(/[,;\s]+/)) {
      const [k, v] = part.split(':');
      const n = Number(v);
      if (k && Number.isFinite(n) && n > 0) out[k.trim().toUpperCase()] = Math.round(n);
    }
    return out;
  }

  btn.addEventListener('click', async () => {
    const outEl = $('pm-result-body');
    const sumEl = $('pm-summary');
    const breakdown = parseKV($('pm-sizes')?.value);
    const ratio = parseKV($('pm-ratio')?.value);
    const ordered = Object.values(breakdown).reduce((a, b) => a + b, 0);
    const payload = {
      po_number: ($('pm-po')?.value || '').trim(),
      style_code: ($('pm-style')?.value || '').trim(),
      ordered_qty: ordered,
      lines: [{
        color: ($('pm-color')?.value || 'SOLID').trim(),
        assortment: $('pm-assort')?.value || 'SOLID',
        pcs_per_carton: Number($('pm-pcs-box')?.value) || 24,
        size_breakdown: breakdown,
        ratio_per_box: ratio,
        length_cm: Number($('pm-len')?.value) || 60,
        width_cm: Number($('pm-wid')?.value) || 40,
        height_cm: Number($('pm-hgt')?.value) || 30,
        garment_net_kg: Number($('pm-net-kg')?.value) || 0.25,
        carton_tare_kg: Number($('pm-tare-kg')?.value) || 0.80
      }]
    };
    try {
      const res = await fetch('/api/v1/packing/matrix/calculate', {
        method: 'POST', credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload)
      });
      if (!res.ok) {
        if (sumEl) sumEl.textContent = 'Error: ' + await res.text();
        return;
      }
      const d = await res.json();
      if (sumEl) {
        sumEl.textContent = `Cartons: ${d.total_cartons} · Packed: ${d.packed_qty}/${d.ordered_qty} pcs (${d.conservation_match ? 'EXACT MATCH' : 'MISMATCH'}) · Net: ${d.total_net_kg} kg · Gross: ${d.total_gross_kg} kg · Total CBM: ${d.total_cbm} m³`;
      }
      if (outEl) {
        outEl.innerHTML = (d.rows || []).map(r => `<tr>
          <td>#${r.carton_from}–#${r.carton_to} (${r.carton_count})</td>
          <td>${r.color} · ${r.assortment}</td>
          <td>${Object.entries(r.size_per_carton || {}).map(([k, v]) => `${k}:${v}`).join(' ')}</td>
          <td>${r.pcs_per_carton}</td>
          <td>${r.total_pcs}</td>
          <td>${r.net_weight_kg} / ${r.gross_weight_kg} kg</td>
          <td>${r.cbm} m³</td>
        </tr>`).join('');
      }
    } catch (e) {
      if (sumEl) sumEl.textContent = 'Network error: ' + e.message;
    }
  });
})();
