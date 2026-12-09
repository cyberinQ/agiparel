// Author: Sunil Jain, CyberinQ LLC
// Unified Materials & Stores Control Tower (Module 03 — v62):
// Live Fabric + Trim Balance Sheet, Multi-Vendor Lots, Optional RFID/Manual Count,
// Buyer-Supplied Segregation, Awaited Supplier POs (ETA), and Real-Time Soft/Hard OB Locks.
(function () {
  'use strict';

  function computeSKUSummaryBadges(row) {
    const r = row || {};
    const freeHard = Number(r.free_excess_qty || 0);
    const freeSoft = Number(r.free_after_soft_qty || 0);
    const awaited = Number(r.awaited_eta_qty || 0);
    const status = String(r.readiness_status || 'READY');
    const tracking = `${Number(r.rfid_tagged_lots || 0)} RFID · ${Number(r.manual_count_lots || 0)} Manual`;
    return { freeHard, freeSoft, awaited, status, tracking };
  }

  if (typeof module !== 'undefined' && module.exports) {
    module.exports = { computeSKUSummaryBadges };
    return;
  }

  const $ = (id) => document.getElementById(id);
  const esc = (v) => String(v ?? '').replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');

  const state = {
    data: null,
    exceptions: [],
    canApprove: false,
    bulletins: [],
    catFilter: 'ALL',
    ownFilter: 'ALL',
    search: ''
  };

  function setCTStatus(msg, isErr) {
    const el = $('ct-status-msg');
    if (!el) return;
    el.textContent = msg || '';
    el.style.color = isErr ? '#b91c1c' : '#166534';
  }

  async function apiJSON(url, opts) {
    const res = await fetch(url, Object.assign({ credentials: 'same-origin', cache: 'no-store' }, opts || {}));
    const txt = await res.text();
    let json = null;
    try { json = JSON.parse(txt); } catch {}
    if (!res.ok) throw new Error((json && json.error) || txt || `HTTP ${res.status}`);
    return json;
  }

  async function refreshControlTower() {
    try {
      const [ct, obList, excOut] = await Promise.all([
        apiJSON('/api/v1/stores/control-tower'),
        apiJSON('/api/v1/operation-bulletin').catch(() => ({ bulletins: [] })),
        apiJSON('/api/v1/stores/exceptions').catch(() => ({ exceptions: [] }))
      ]);
      state.data = ct;
      state.canApprove = !!ct.can_approve;
      state.bulletins = obList.bulletins || [];
      state.exceptions = excOut.exceptions || [];
      renderControlTower();
      renderOBLocksTab();
      renderExceptionsTable();
      populateBulletinSelects();
    } catch (e) {
      setCTStatus(`Could not load Control Tower: ${e.message}`, true);
    }
  }

  function populateBulletinSelects() {
    const sels = ['ct-lock-bulletin', 'ct-po-bulletin', 'ct-exc-bulletin'];
    for (const id of sels) {
      const sel = $(id);
      if (!sel) continue;
      const cur = sel.value;
      sel.replaceChildren();
      const blank = document.createElement('option');
      blank.value = '';
      blank.textContent = id === 'ct-po-bulletin' ? 'Optional: Link to OB…' : 'Select Operation Bulletin…';
      sel.appendChild(blank);
      for (const b of state.bulletins) {
        const o = document.createElement('option');
        o.value = b.id;
        o.textContent = `${b.style_code}${b.po_number ? ' · PO ' + b.po_number : ''} (v${b.version_no} · ${b.status})`;
        if (b.id === cur) o.selected = true;
        sel.appendChild(o);
      }
    }
  }

  function statusBadgeHTML(st) {
    const map = {
      READY: ['#dcfce7', '#166534', 'READY'],
      COVERED_BY_ETA: ['#dbeafe', '#1e40af', 'COVERED BY ETA'],
      LATE_ETA_RISK: ['#fef3c7', '#92400e', 'LATE ETA RISK'],
      SHORTAGE: ['#fee2e2', '#991b1b', 'SHORTAGE']
    };
    const [bg, fg, lbl] = map[st] || ['#e2e8f0', '#334155', st || '—'];
    return `<span style="display:inline-block;padding:2px 7px;border-radius:999px;font-size:10px;font-weight:800;background:${bg};color:${fg};">${esc(lbl)}</span>`;
  }

  function renderControlTower() {
    const d = state.data;
    if (!d) return;
    const s = d.summary || {};
    if ($('ct-kpi-skus')) $('ct-kpi-skus').textContent = String(s.total_skus || 0);
    if ($('ct-kpi-locks')) $('ct-kpi-locks').textContent = String(s.active_ob_commitments || 0);
    if ($('ct-kpi-short')) $('ct-kpi-short').textContent = String((s.shortage_skus || 0) + (s.late_eta_skus || 0));
    if ($('ct-kpi-pos')) $('ct-kpi-pos').textContent = String(s.open_supplier_pos || 0);
    if ($('ct-kpi-buyer')) $('ct-kpi-buyer').textContent = String(s.buyer_supplied_skus || 0);

    const tbody = $('ct-inv-tbody');
    if (tbody) {
      const q = state.search.toLowerCase();
      const rows = (d.inventory_balance || []).filter((r) => {
        if (state.catFilter !== 'ALL' && r.category !== state.catFilter) return false;
        if (state.ownFilter === 'BUYER_SUPPLIED' && !(r.buyer_supplied_qty > 0 || r.default_ownership !== 'FACTORY_OWNED')) return false;
        if (state.ownFilter === 'FACTORY_OWNED' && r.default_ownership !== 'FACTORY_OWNED' && r.factory_owned_qty <= 0) return false;
        if (q && !`${r.sku_code} ${r.name} ${r.category} ${r.hs_code || ''}`.toLowerCase().includes(q)) return false;
        return true;
      });
      tbody.replaceChildren();
      if (!rows.length) {
        tbody.innerHTML = `<tr><td colspan="9" style="text-align:center;padding:16px;color:#64748b;">No Fabric or Trim SKUs recorded yet. Use <strong>+ Receive Fabric / Trim Lot</strong> or <strong>+ Log Awaited Supplier PO</strong> below.</td></tr>`;
      } else {
        for (const r of rows) {
          const tr = document.createElement('tr');
          const obList = (r.ob_allocations || []).map((a) =>
            `<div style="font-size:11px;"><strong>${esc(a.style_code)}</strong> (${a.lock_tier === 'HARD_LOCK' ? '🔒 Locked' : '🟡 Reserved'}): ${Number(a.remaining_lock_qty || 0).toFixed(1)} ${esc(r.uom)}${a.contended ? ' <span style="color:#b91c1c;font-weight:800;">SHORT</span>' : ''}</div>`
          ).join('') || '<span style="color:#94a3b8;font-size:11px;">Free stock</span>';

          const fixHint = r.readiness_status === 'SHORTAGE'
            ? '<div style="font-size:10px;color:#0f766e;margin-top:3px;"><strong>Fix:</strong> Order shortfall from backup supplier, or swap BOM item.</div>'
            : r.readiness_status === 'LATE_ETA_RISK'
            ? '<div style="font-size:10px;color:#0f766e;margin-top:3px;"><strong>Fix:</strong> Cut ready color first, or switch to faster backup supplier.</div>'
            : r.readiness_status === 'SOFT_CONTENDED'
            ? '<div style="font-size:10px;color:#0f766e;margin-top:3px;"><strong>Fix:</strong> Split stock by ship date or order top-up lot before approving OB.</div>'
            : '';

          const etaList = (r.awaited_orders || []).map((p) =>
            `<div style="font-size:11px;"><strong>${esc(p.supplier_po_no)}</strong> (${esc(p.supplier_name)}): ${Number(p.pending_qty || 0).toFixed(1)} · ETA ${esc(p.eta_date || 'TBD')}</div>`
          ).join('') || '<span style="color:#94a3b8;font-size:11px;">None</span>';

          const ownTag = r.buyer_supplied_qty > 0
            ? `<div style="font-size:10px;color:#6d28d9;font-weight:700;">Buyer-Supplied: ${Number(r.buyer_supplied_qty).toFixed(1)} ${esc(r.uom)}</div>`
            : '';
          const trackTag = `<div style="font-size:10px;color:#475569;">${r.rfid_tagged_lots || 0} RFID · ${r.manual_count_lots || 0} Manual</div>`;
          const costTag = r.weighted_unit_cost_usd > 0
            ? `<div style="font-size:10px;color:#0f766e;">Avg $${Number(r.weighted_unit_cost_usd).toFixed(3)}/${esc(r.uom)}</div>`
            : '';

          tr.innerHTML = `
            <td><strong>${esc(r.sku_code)}</strong><div style="font-size:11px;color:#475569;">${esc(r.name)}</div><span style="font-size:10px;padding:1px 5px;border-radius:4px;background:#f1f5f9;color:#334155;font-weight:700;">${esc(r.category)}</span>${r.hs_code ? ` <span style="font-size:10px;color:#64748b;">HS ${esc(r.hs_code)}</span>` : ''}${costTag}</td>
            <td style="text-align:right;font-variant-numeric:tabular-nums;"><strong>${Number(r.usable_on_hand_qty || 0).toFixed(2)} ${esc(r.uom)}</strong>${r.quarantined_qty > 0 ? `<div style="font-size:10px;color:#b91c1c;">QC Hold: ${Number(r.quarantined_qty).toFixed(1)}</div>` : ''}${r.remnant_qty > 0 ? `<div style="font-size:10px;color:#92400e;">Remnant: ${Number(r.remnant_qty).toFixed(1)}</div>` : ''}${ownTag}${trackTag}</td>
            <td style="text-align:right;font-variant-numeric:tabular-nums;color:#1e3a8a;font-weight:700;">${Number(r.hard_locked_qty || 0).toFixed(2)}</td>
            <td style="text-align:right;font-variant-numeric:tabular-nums;color:#92400e;font-weight:700;">${Number(r.soft_locked_qty || 0).toFixed(2)}</td>
            <td style="text-align:right;font-variant-numeric:tabular-nums;font-weight:800;color:${r.free_excess_qty < 0 ? '#b91c1c' : '#166534'};">${Number(r.free_excess_qty || 0).toFixed(2)}<div style="font-size:10px;font-weight:600;color:#64748b;">After reserved: ${Number(r.free_after_soft_qty || 0).toFixed(1)}</div></td>
            <td>${obList}</td>
            <td><strong>${Number(r.awaited_eta_qty || 0).toFixed(1)} ${esc(r.uom)}</strong>${etaList}</td>
            <td>${statusBadgeHTML(r.readiness_status)}${fixHint}</td>
            <td><button type="button" class="secondary ct-prefill-lot" data-sku="${esc(r.sku_code)}" data-uom="${esc(r.uom)}" data-cat="${esc(r.category)}" style="font-size:11px;padding:3px 7px;">+ Lot</button></td>
          `;
          tbody.appendChild(tr);
        }
        tbody.querySelectorAll('.ct-prefill-lot').forEach((btn) => {
          btn.addEventListener('click', () => {
            if ($('ct-lot-sku')) $('ct-lot-sku').value = btn.dataset.sku || '';
            if ($('ct-lot-uom')) $('ct-lot-uom').value = btn.dataset.uom || 'm';
            if ($('ct-lot-cat')) $('ct-lot-cat').value = btn.dataset.cat || 'FABRIC';
            $('ct-lot-form')?.scrollIntoView({ behavior: 'smooth', block: 'center' });
          });
        });
      }
    }

    // Awaited Supplier POs Table
    const poTbody = $('ct-po-tbody');
    if (poTbody) {
      const pos = d.purchase_orders || [];
      poTbody.replaceChildren();
      if (!pos.length) {
        poTbody.innerHTML = `<tr><td colspan="8" style="text-align:center;padding:12px;color:#64748b;">No supplier purchase orders logged yet.</td></tr>`;
      } else {
        for (const p of pos) {
          const tr = document.createElement('tr');
          const canRec = ['ORDERED', 'IN_TRANSIT', 'PARTIAL', 'DELAYED'].includes(p.status) && p.pending_qty > 0;
          tr.innerHTML = `
            <td><strong>${esc(p.supplier_po_no)}</strong></td>
            <td>${esc(p.supplier_name)}</td>
            <td><strong>${esc(p.sku_code)}</strong> <span style="font-size:10px;color:#64748b;">(${esc(p.ownership_type)})</span></td>
            <td style="text-align:right;">${Number(p.ordered_qty).toFixed(1)} ${esc(p.uom)}</td>
            <td style="text-align:right;">${Number(p.received_qty).toFixed(1)} / <strong>${Number(p.pending_qty).toFixed(1)} left</strong></td>
            <td>${esc(p.eta_date || 'TBD')}</td>
            <td><strong>${esc(p.status)}</strong>${p.shade_approval_required ? ' <span style="color:#b45309;font-size:10px;">(Shade Check)</span>' : ''}</td>
            <td>${canRec ? `<button type="button" class="primary ct-recv-po-btn" data-id="${esc(p.id)}" data-qty="${p.pending_qty}" style="font-size:11px;padding:3px 8px;">Mark Arrived → Receive</button>` : '—'}</td>
          `;
          poTbody.appendChild(tr);
        }
        poTbody.querySelectorAll('.ct-recv-po-btn').forEach((btn) => {
          btn.addEventListener('click', async () => {
            try {
              const out = await apiJSON('/api/v1/stores/purchase-orders', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ action: 'receive', id: btn.dataset.id, receive_qty: Number(btn.dataset.qty) || 0, tracking_mode: 'MANUAL_COUNT' })
              });
              setCTStatus(`Received PO into store lot ${out.lot_code} (${out.received_qty} units).`);
              await refreshControlTower();
            } catch (e) { setCTStatus(e.message, true); }
          });
        });
      }
    }

    // Populate Open Supplier PO dropdown for In-Flight Vendor Switch
    const oldPOSel = $('ct-exc-old-po');
    if (oldPOSel) {
      const cur = oldPOSel.value;
      oldPOSel.replaceChildren();
      const blank = document.createElement('option');
      blank.value = ''; blank.textContent = 'Optional PO…';
      oldPOSel.appendChild(blank);
      for (const p of (d.purchase_orders || [])) {
        if (['ORDERED', 'IN_TRANSIT', 'PARTIAL', 'DELAYED'].includes(p.status) && p.pending_qty > 0) {
          const o = document.createElement('option');
          o.value = p.id;
          o.textContent = `${p.supplier_po_no} · ${p.supplier_name} (${p.sku_code} · ${Number(p.pending_qty).toFixed(1)} ${p.uom})`;
          if (p.id === cur) o.selected = true;
          oldPOSel.appendChild(o);
        }
      }
    }

    // Lots Drill-Down Table with 1-Click RFID <-> Manual Count Manager's Prerogative Toggle
    const lotsTb = $('ct-lots-tbody');
    if (lotsTb) {
      const allLots = [];
      for (const r of (d.inventory_balance || [])) {
        for (const l of (r.lots || [])) allLots.push(l);
      }
      lotsTb.replaceChildren();
      if (!allLots.length) {
        lotsTb.innerHTML = `<tr><td colspan="8" style="text-align:center;padding:10px;color:#64748b;">No lots received yet.</td></tr>`;
      } else {
        for (const l of allLots) {
          const tr = document.createElement('tr');
          const isRFID = l.tracking_mode === 'RFID_TAGGED';
          tr.innerHTML = `
            <td><strong>${esc(l.lot_code)}</strong></td>
            <td>${esc(l.sku_code)}</td>
            <td style="font-size:11px;">${esc(l.vendor_name || '—')}${l.shade_band ? ' · ' + esc(l.shade_band) : ''}${l.mill_country_of_origin ? ' · ' + esc(l.mill_country_of_origin) : ''}</td>
            <td style="text-align:right;"><strong>${Number(l.remaining_qty).toFixed(2)} ${esc(l.uom)}</strong></td>
            <td style="font-size:11px;">${esc(l.ownership_type)}</td>
            <td><strong>${esc(l.qc_status)}</strong></td>
            <td>${isRFID ? `<span style="color:#1d4ed8;font-weight:700;">RFID</span> <code style="font-size:10px;">${esc(l.rfid_epc)}</code>` : '<span style="color:#475569;font-weight:700;">Manual Count</span>'}</td>
            <td><button type="button" class="secondary ct-toggle-track-btn" data-lot="${esc(l.lot_code)}" data-mode="${isRFID ? 'MANUAL_COUNT' : 'RFID_TAGGED'}" style="font-size:10px;padding:2px 6px;">${isRFID ? 'Switch → Manual' : 'Attach RFID'}</button></td>
          `;
          lotsTb.appendChild(tr);
        }
        lotsTb.querySelectorAll('.ct-toggle-track-btn').forEach((btn) => {
          btn.addEventListener('click', async () => {
            const nextMode = btn.dataset.mode;
            let epc = '';
            if (nextMode === 'RFID_TAGGED') {
              epc = window.prompt(`Scan or enter reusable RFID EPC for lot ${btn.dataset.lot}:`, '') || '';
              if (!epc.trim()) return;
            }
            try {
              await apiJSON('/api/v1/stores/lots', {
                method: 'POST', headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ action: 'toggle_tracking', lot_code: btn.dataset.lot, tracking_mode: nextMode, rfid_epc: epc.trim() })
              });
              setCTStatus(`Lot ${btn.dataset.lot} switched to ${nextMode} (synced with RFID Pool).`);
              await refreshControlTower();
            } catch (e) { setCTStatus(e.message, true); }
          });
        });
      }
    }

    // Buyer-Supplied Segregation Table
    const bsTbody = $('ct-buyer-tbody');
    if (bsTbody) {
      const rows = d.buyer_supplied_report || [];
      bsTbody.replaceChildren();
      if (!rows.length) {
        bsTbody.innerHTML = `<tr><td colspan="6" style="text-align:center;padding:10px;color:#64748b;">No Buyer-Supplied (FOC / On-Loan / Consignment) stock received yet.</td></tr>`;
      } else {
        for (const r of rows) {
          const tr = document.createElement('tr');
          tr.innerHTML = `
            <td><strong>${esc(r.ownership_type)}</strong></td>
            <td>${esc(r.owner_buyer || 'Unassigned Buyer')}</td>
            <td><strong>${esc(r.sku_code)}</strong></td>
            <td style="text-align:right;">${Number(r.total_received_qty).toFixed(2)} ${esc(r.uom)}</td>
            <td style="text-align:right;">${Number(r.consumed_qty).toFixed(2)} / <strong style="color:#6d28d9;">${Number(r.remaining_on_hand_qty).toFixed(2)} rem.</strong></td>
            <td style="text-align:right;">$${Number(r.declared_customs_usd).toFixed(2)}</td>
          `;
          bsTbody.appendChild(tr);
        }
      }
    }
  }

  function renderOBLocksTab() {
    const d = state.data;
    if (!d) return;

    // Machine & Skill Pools
    const renderPool = (tbodyId, rows) => {
      const tb = $(tbodyId);
      if (!tb) return;
      tb.replaceChildren();
      if (!rows || !rows.length) {
        tb.innerHTML = `<tr><td colspan="6" style="text-align:center;padding:10px;color:#64748b;">No active locks or roster rows yet.</td></tr>`;
        return;
      }
      for (const r of rows) {
        const tr = document.createElement('tr');
        const obStr = (r.allocations || []).map((a) => `${esc(a.style_code)}(${a.lock_tier === 'HARD_LOCK' ? '🔒' : '🟡'}${a.locked_qty})`).join(', ') || '—';
        tr.innerHTML = `
          <td><strong>${esc(r.resource_label)}</strong></td>
          <td style="text-align:right;">${r.owned_count}</td>
          <td style="text-align:right;color:#1e3a8a;font-weight:700;">${r.hard_locked_qty}</td>
          <td style="text-align:right;color:#92400e;font-weight:700;">${r.soft_locked_qty}</td>
          <td style="text-align:right;font-weight:800;color:${r.free_after_soft < 0 ? '#b91c1c' : '#166534'};">${r.free_after_hard} <span style="font-size:10px;color:#64748b;">(after soft: ${r.free_after_soft})</span></td>
          <td style="font-size:11px;">${obStr}</td>
        `;
        tb.appendChild(tr);
      }
    };
    renderPool('ct-mach-pool-tbody', d.machine_pool);
    renderPool('ct-skill-pool-tbody', d.skill_pool);

    // OB Commitment Cards
    const host = $('ct-ob-commitments-list');
    if (!host) return;
    host.replaceChildren();
    const list = d.ob_commitments || [];
    if (!list.length) {
      host.innerHTML = `<p style="color:#64748b;">No active OB resource locks yet. Save or Approve an Operation Bulletin — or sync one above.</p>`;
      return;
    }
    for (const c of list) {
      const card = document.createElement('div');
      const isHard = c.lock_tier === 'HARD_LOCK';
      card.style.cssText = `border:1px solid ${isHard ? '#86efac' : '#fcd34d'};background:${isHard ? '#f0fdf4' : '#fffbeb'};border-radius:8px;padding:10px 12px;margin-bottom:10px;`;
      const matSummary = (c.material_locks || []).map((m) =>
        `<li><strong>${esc(m.resource_key)}</strong> (${esc(m.resource_label)}): Locked <strong>${Number(m.locked_qty).toFixed(1)}</strong> · Issued ${Number(m.issued_qty).toFixed(1)} ${esc(m.uom)} <button type="button" class="secondary ct-issue-mat-btn" data-bul="${esc(c.bulletin_id)}" data-sku="${esc(m.resource_key)}" data-rem="${m.remaining_lock_qty}" style="font-size:10px;padding:1px 6px;margin-left:6px;">Issue to Floor</button></li>`
      ).join('') || '<li style="color:#64748b;">No fabric/trim SKU locked to this OB yet — add one below.</li>';

      card.innerHTML = `
        <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:8px;">
          <div>
            <strong>${esc(c.style_code)}</strong>${c.po_number ? ` · PO ${esc(c.po_number)}` : ''}${c.buyer ? ` · ${esc(c.buyer)}` : ''}
            <span style="margin-left:6px;padding:2px 8px;border-radius:999px;font-size:10px;font-weight:800;background:${isHard ? '#15803d' : '#d97706'};color:#fff;">${isHard ? '🔒 HARD LOCK (APPROVED)' : '🟡 SOFT LOCK (PRE-APPROVED)'}</span>
            ${c.contended_count > 0 ? `<span style="margin-left:6px;padding:2px 7px;border-radius:999px;font-size:10px;font-weight:800;background:#dc2626;color:#fff;">⚠ ${c.contended_count} CONTENDED</span>` : ''}
            <div style="font-size:11px;color:#475569;margin-top:2px;">Window: ${esc(c.window_from)} → ${esc(c.window_to)} · Machines locked: ${c.machine_locks.length} types · Skill pools locked: ${c.skill_locks.length}</div>
          </div>
          <div style="display:flex;gap:6px;flex-wrap:wrap;align-items:center;">
            <label style="font-size:11px;"><input type="checkbox" class="ct-gate-chk" data-bul="${esc(c.bulletin_id)}" data-gate="lab" ${c.pre_cut_lab_dip_ok ? 'checked' : ''}> Lab-Dip</label>
            <label style="font-size:11px;"><input type="checkbox" class="ct-gate-chk" data-bul="${esc(c.bulletin_id)}" data-gate="trim" ${c.pre_cut_trim_card_ok ? 'checked' : ''}> Trim Card</label>
            <label style="font-size:11px;"><input type="checkbox" class="ct-gate-chk" data-bul="${esc(c.bulletin_id)}" data-gate="pp" ${c.pre_cut_pp_sample_ok ? 'checked' : ''}> PP Sample</label>
            <button type="button" class="secondary ct-release-btn" data-bul="${esc(c.bulletin_id)}" style="font-size:11px;padding:3px 8px;color:#b91c1c;">Release Lock</button>
          </div>
        </div>
        <ul style="margin:6px 0 0 18px;font-size:12px;">${matSummary}</ul>
      `;
      host.appendChild(card);
    }

    host.querySelectorAll('.ct-gate-chk').forEach((chk) => {
      chk.addEventListener('change', async () => {
        const bul = chk.dataset.bul;
        const box = chk.closest('div');
        const lab = box.querySelector('[data-gate="lab"]')?.checked || false;
        const trim = box.querySelector('[data-gate="trim"]')?.checked || false;
        const pp = box.querySelector('[data-gate="pp"]')?.checked || false;
        try {
          await apiJSON('/api/v1/stores/locks', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ action: 'precut_gates', bulletin_id: bul, pre_cut_lab_dip_ok: lab, pre_cut_trim_card_ok: trim, pre_cut_pp_sample_ok: pp })
          });
          setCTStatus(`Updated Pre-Cut Approval Gates (${lab && trim && pp ? 'READY TO CUT' : 'HOLD'}).`);
          await refreshControlTower();
        } catch (e) { setCTStatus(e.message, true); }
      });
    });

    host.querySelectorAll('.ct-release-btn').forEach((btn) => {
      btn.addEventListener('click', async () => {
        try {
          await apiJSON('/api/v1/stores/locks', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ action: 'release', bulletin_id: btn.dataset.bul, reason: 'Released from Materials & Stores Control Tower' })
          });
          setCTStatus('Released OB resource lock; unused stock, machines & skills returned to Free Pool.');
          await refreshControlTower();
        } catch (e) { setCTStatus(e.message, true); }
      });
    });

    host.querySelectorAll('.ct-issue-mat-btn').forEach((btn) => {
      btn.addEventListener('click', async () => {
        const qtyStr = window.prompt(`Issue quantity of ${btn.dataset.sku} to floor (remaining lock: ${btn.dataset.rem}):`, btn.dataset.rem || '10');
        if (!qtyStr) return;
        const qty = Number(qtyStr);
        if (!(qty > 0)) return;
        try {
          const out = await apiJSON('/api/v1/stores/locks', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ action: 'issue', bulletin_id: btn.dataset.bul, sku_code: btn.dataset.sku, issue_qty: qty })
          });
          setCTStatus(`Issued ${out.issued_qty} from lot ${out.lot_code} (remaining in lot: ${out.remaining_in_lot}${out.auto_scrap_remnant ? ' · auto-classified SCRAP' : ''}).`);
          await refreshControlTower();
        } catch (e) { setCTStatus(e.message, true); }
      });
    });
  }

  function renderExceptionsTable() {
    const tb = $('ct-exc-tbody');
    if (!tb) return;
    tb.replaceChildren();
    if (!state.exceptions.length) {
      tb.innerHTML = `<tr><td colspan="8" style="text-align:center;padding:10px;color:#64748b;">No exceptions, in-flight changes, or excess over-run requests logged yet.</td></tr>`;
      return;
    }
    for (const e of state.exceptions) {
      const tr = document.createElement('tr');
      const canAppOverrun = state.canApprove && e.event_type === 'EXCESS_OVERRUN_REQUEST' && e.status === 'REQUESTED_FROM_BUYER';
      tr.innerHTML = `
        <td><strong>${esc(e.event_type)}</strong></td>
        <td>${esc(e.style_code || '—')}${e.po_number ? ' · ' + esc(e.po_number) : ''}</td>
        <td>${esc(e.sku_code || '—')}${e.lot_code ? ' / ' + esc(e.lot_code) : ''}</td>
        <td style="text-align:right;">${e.qty_delta ? Number(e.qty_delta).toFixed(1) : ''}${e.extra_pcs ? ` +${e.extra_pcs} pcs` : ''}</td>
        <td style="text-align:right;font-weight:700;">$${Number(e.cost_impact_usd || 0).toFixed(2)}</td>
        <td><strong>${esc(e.status)}</strong></td>
        <td style="font-size:11px;">${esc(e.root_cause || '')}${e.buyer_consent_ref ? ` (Ref: ${esc(e.buyer_consent_ref)})` : ''}</td>
        <td>${canAppOverrun ? `<button type="button" class="primary ct-app-overrun-btn" data-id="${esc(e.id)}" style="font-size:11px;padding:2px 7px;">Approve Over-Run</button>` : '—'}</td>
      `;
      tb.appendChild(tr);
    }
    tb.querySelectorAll('.ct-app-overrun-btn').forEach((btn) => {
      btn.addEventListener('click', async () => {
        const ref = window.prompt('Enter Buyer Consent / Email Ref for extra pieces:', 'BUYER-WAIVER-OK') || '';
        try {
          await apiJSON('/api/v1/stores/exceptions', {
            method: 'POST', headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ action: 'excess_overrun_approve', exception_id: btn.dataset.id, buyer_consent_ref: ref })
          });
          setCTStatus('Approved buyer-consented extra-piece over-run and extended OB material locks.');
          await refreshControlTower();
        } catch (err) { setCTStatus(err.message, true); }
      });
    });
  }

  function bindControlTowerEvents() {
    if ($('ct-refresh-btn')) $('ct-refresh-btn').addEventListener('click', refreshControlTower);
    if ($('ct-cat-filter')) $('ct-cat-filter').addEventListener('change', (e) => { state.catFilter = e.target.value; renderControlTower(); });
    if ($('ct-own-filter')) $('ct-own-filter').addEventListener('change', (e) => { state.ownFilter = e.target.value; renderControlTower(); });
    if ($('ct-search')) $('ct-search').addEventListener('input', (e) => { state.search = e.target.value.trim(); renderControlTower(); });

    const lotForm = $('ct-lot-form');
    if (lotForm) {
      lotForm.addEventListener('submit', async (ev) => {
        ev.preventDefault();
        try {
          const epc = ($('ct-lot-epc')?.value || '').trim();
          const payload = {
            sku_code: ($('ct-lot-sku')?.value || '').trim(),
            item_name: ($('ct-lot-name')?.value || '').trim(),
            item_category: $('ct-lot-cat')?.value || 'FABRIC',
            lot_code: ($('ct-lot-code')?.value || '').trim(),
            vendor_name: ($('ct-lot-vendor')?.value || '').trim(),
            received_qty: Number($('ct-lot-qty')?.value) || 0,
            uom: ($('ct-lot-uom')?.value || 'm').trim(),
            unit_cost: Number($('ct-lot-cost')?.value) || 0,
            currency: ($('ct-lot-curr')?.value || 'USD').trim(),
            fx_rate_to_usd: Number($('ct-lot-fx')?.value) || 1,
            ownership_type: $('ct-lot-own')?.value || 'FACTORY_OWNED',
            owner_buyer: ($('ct-lot-buyer')?.value || '').trim(),
            declared_customs_value: Number($('ct-lot-customs')?.value) || 0,
            tracking_mode: $('ct-lot-track')?.value || (epc ? 'RFID_TAGGED' : 'MANUAL_COUNT'),
            rfid_epc: epc,
            shade_band: ($('ct-lot-shade')?.value || '').trim(),
            bin_location: ($('ct-lot-bin')?.value || 'MAIN-STORE').trim(),
            qc_status: $('ct-lot-qc')?.value || 'ACCEPTED',
            mill_country_of_origin: ($('ct-lot-coo')?.value || '').trim()
          };
          const out = await apiJSON('/api/v1/stores/lots', {
            method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(payload)
          });
          setCTStatus(`Saved lot ${out.lot.lot_code} (${out.lot.ownership_type} · ${out.lot.tracking_mode}) · Ledger hash ${String(out.event_hash || '').slice(0, 10)}.`);
          lotForm.reset();
          await refreshControlTower();
        } catch (e) { setCTStatus(e.message, true); }
      });
    }

    const poForm = $('ct-po-form');
    if (poForm) {
      poForm.addEventListener('submit', async (ev) => {
        ev.preventDefault();
        try {
          const payload = {
            supplier_po_no: ($('ct-po-no')?.value || '').trim(),
            supplier_name: ($('ct-po-vendor')?.value || '').trim(),
            sku_code: ($('ct-po-sku')?.value || '').trim(),
            item_category: $('ct-po-cat')?.value || 'FABRIC',
            ownership_type: $('ct-po-own')?.value || 'FACTORY_OWNED',
            ordered_qty: Number($('ct-po-qty')?.value) || 0,
            uom: ($('ct-po-uom')?.value || 'm').trim(),
            unit_cost: Number($('ct-po-cost')?.value) || 0,
            currency: ($('ct-po-curr')?.value || 'USD').trim(),
            fx_rate_to_usd: Number($('ct-po-fx')?.value) || 1,
            eta_date: ($('ct-po-eta')?.value || '').trim(),
            status: $('ct-po-status')?.value || 'ORDERED',
            linked_bulletin_id: $('ct-po-bulletin')?.value || ''
          };
          await apiJSON('/api/v1/stores/purchase-orders', {
            method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(payload)
          });
          setCTStatus(`Logged awaited Supplier PO ${payload.supplier_po_no} (ETA ${payload.eta_date || 'TBD'}).`);
          poForm.reset();
          await refreshControlTower();
        } catch (e) { setCTStatus(e.message, true); }
      });
    }

    const lockForm = $('ct-lock-form');
    if (lockForm) {
      lockForm.addEventListener('submit', async (ev) => {
        ev.preventDefault();
        const bulID = $('ct-lock-bulletin')?.value || '';
        if (!bulID) { setCTStatus('Choose an Operation Bulletin to lock.', true); return; }
        const sku = ($('ct-lock-sku')?.value || '').trim();
        const qty = Number($('ct-lock-qty')?.value) || 0;
        const matLines = sku && qty > 0 ? [{
          sku_code: sku,
          label: ($('ct-lock-label')?.value || sku).trim(),
          uom: ($('ct-lock-uom')?.value || 'm').trim(),
          planned_qty: qty,
          wastage_pct: Number($('ct-lock-waste')?.value) || 3
        }] : [];
        try {
          const out = await apiJSON('/api/v1/stores/locks', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({
              action: 'sync',
              bulletin_id: bulID,
              window_from: $('ct-lock-from')?.value || '',
              window_to: $('ct-lock-to')?.value || '',
              material_lines: matLines
            })
          });
          setCTStatus(`Synced OB locks (${out.lock_tier}) across materials, machines & skills.`);
          await refreshControlTower();
        } catch (e) { setCTStatus(e.message, true); }
      });
    }

    const vendorForm = $('ct-vendor-form');
    if (vendorForm) {
      vendorForm.addEventListener('submit', async (ev) => {
        ev.preventDefault();
        try {
          const payload = {
            sku_code: ($('ct-v-sku')?.value || '').trim(),
            name: ($('ct-v-name')?.value || '').trim(),
            category: $('ct-v-cat')?.value || 'FABRIC',
            hs_code: ($('ct-v-hs')?.value || '').trim(),
            vendor_options: [{
              vendor_name: ($('ct-v-vendor')?.value || '').trim(),
              unit_cost: Number($('ct-v-cost')?.value) || 0,
              currency: ($('ct-v-curr')?.value || 'USD').trim(),
              fx_rate_to_usd: Number($('ct-v-fx')?.value) || 1,
              lead_time_days: Number($('ct-v-lead')?.value) || 14,
              country_of_origin: ($('ct-v-coo')?.value || '').trim(),
              quality_rating: 'A'
            }]
          };
          await apiJSON('/api/v1/stores/items', {
            method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(payload)
          });
          setCTStatus(`Saved multi-vendor quote for ${payload.sku_code} (${payload.vendor_options[0].vendor_name}).`);
          vendorForm.reset();
          await refreshControlTower();
        } catch (e) { setCTStatus(e.message, true); }
      });
    }

    if ($('ct-overrun-calc-btn')) {
      $('ct-overrun-calc-btn').addEventListener('click', async () => {
        const rows = (state.data && state.data.inventory_balance) || [];
        const comps = rows.filter((r) => r.free_excess_qty > 0).map((r) => ({
          sku_code: r.sku_code,
          uom: r.uom,
          excess_qty: r.free_excess_qty,
          consumption_per_pc: r.category === 'FABRIC' ? 1.25 : (r.category === 'BUTTON' ? 4 : 1)
        }));
        if (!comps.length) { setCTStatus('No free excess inventory available to calculate extra buildable pieces.', true); return; }
        const price = Number($('ct-exc-price')?.value) || 6.90;
        try {
          const est = await apiJSON('/api/v1/stores/exceptions', {
            method: 'POST', headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ action: 'excess_overrun_calc', agreed_unit_price: price, components: comps })
          });
          if ($('ct-exc-pcs')) $('ct-exc-pcs').value = String(est.max_extra_pcs || 0);
          if ($('ct-exc-action')) $('ct-exc-action').value = 'excess_overrun_request';
          setCTStatus(`Excess Over-Run Estimate: up to ${est.max_extra_pcs} extra pcs (bottleneck: ${est.bottleneck_sku || 'none'}) · Recoverable revenue $${Number(est.recoverable_revenue_usd || 0).toFixed(2)} @ $${price.toFixed(2)}/pc.`);
        } catch (e) { setCTStatus(e.message, true); }
      });
    }

    const excForm = $('ct-exc-form');
    if (excForm) {
      excForm.addEventListener('submit', async (ev) => {
        ev.preventDefault();
        const action = $('ct-exc-action')?.value || '';
        const qty = Number($('ct-exc-qty')?.value) || 0;
        const rawVendorPO = ($('ct-exc-new-vendor')?.value || '').trim();
        const [newVendor, newPONo] = rawVendorPO.split(/[·|,]/).map((s) => s.trim());
        const payload = {
          action,
          bulletin_id: $('ct-exc-bulletin')?.value || '',
          old_po_id: $('ct-exc-old-po')?.value || '',
          new_supplier_name: newVendor || '',
          new_supplier_po_no: newPONo || (newVendor ? `SPO-SW-${Date.now() % 10000}` : ''),
          new_unit_cost: Number($('ct-exc-price')?.value) || 0,
          sku_code: ($('ct-exc-sku')?.value || '').trim(),
          new_sku_code: ($('ct-exc-new-sku')?.value || '').trim(),
          lot_code: ($('ct-exc-lot')?.value || '').trim(),
          qty_delta: qty,
          physical_qty: qty,
          new_total_qty: qty,
          extra_pcs: Number($('ct-exc-pcs')?.value) || 0,
          agreed_unit_price: Number($('ct-exc-price')?.value) || 0,
          buyer_consent_ref: ($('ct-exc-reason')?.value || '').trim(),
          root_cause: ($('ct-exc-reason')?.value || '').trim()
        };
        try {
          await apiJSON('/api/v1/stores/exceptions', {
            method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(payload)
          });
          setCTStatus(`Applied ${action} successfully.`);
          excForm.reset();
          await refreshControlTower();
        } catch (e) { setCTStatus(e.message, true); }
      });
    }
  }

  document.addEventListener('DOMContentLoaded', () => {
    bindControlTowerEvents();
    refreshControlTower();
  });
})();
