// Author: Sunil Jain, CyberinQ LLC
// Module 01 Master Registers UI (v66):
// Operators & Checkers (Operation Name capabilities, Eff %, DHU, Score, HRMS/availability, QC zones),
// Machines (Machine Eff %, Shared Multi-Line, Repair Crew/Helper/Spare-Part flags, Breakdown logging),
// and Spare Parts Catalog.
(() => {
  'use strict';
  const $ = (id) => document.getElementById(id);
  const esc = (v) => String(v ?? '').replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');

  let operators = [];
  let machines = [];
  let spareParts = [];
  let activeTab = 'operators';
  let editingMachine = null;

  async function api(url, opts = {}) {
    const r = await fetch(url, Object.assign({ credentials: 'same-origin', headers: { Accept: 'application/json' } }, opts));
    if (!r.ok) throw new Error((await r.text()).trim().slice(0, 260) || `HTTP ${r.status}`);
    return r.json();
  }

  function setStatus(msg, isErr = false) {
    const el = $('fm-v66-status');
    if (!el) return;
    el.textContent = msg || '';
    el.style.color = isErr ? '#b91c1c' : '#15803d';
  }

  function switchTab(tab) {
    activeTab = tab;
    document.querySelectorAll('.fm-tab-btn').forEach((b) => {
      const on = b.dataset.fmTab === tab;
      b.classList.toggle('active', on);
      b.className = 'btn ' + (on ? 'primary' : 'secondary') + ' fm-tab-btn' + (on ? ' active' : '');
    });
    ['operators', 'machines', 'spares'].forEach((k) => {
      const p = $('fm-pane-' + k);
      if (p) p.hidden = k !== tab;
    });
  }

  function formatUnavail(list) {
    if (!Array.isArray(list) || !list.length) return '';
    return list.map((w) => [w.from_date, w.to_date ? '→ ' + w.to_date : '', w.hours_note, w.reason].filter(Boolean).join(' ')).join('; ');
  }

  function parseUnavail(text) {
    const s = String(text || '').trim();
    if (!s) return [];
    return [{ reason: s }];
  }

  function ensureStatusFilter(searchId, filterId, opts, onChange) {
    if ($(filterId)) return $(filterId);
    const searchEl = $(searchId);
    if (!searchEl || !searchEl.parentElement) return null;
    const sel = document.createElement('select');
    sel.id = filterId;
    sel.style.cssText = 'padding:6px 10px;border:1px solid #cbd5e1;border-radius:8px;font-size:12.5px;background:#fff;color:#0f172a;';
    for (const [val, label] of opts) {
      const o = document.createElement('option');
      o.value = val;
      o.textContent = label;
      sel.appendChild(o);
    }
    sel.addEventListener('change', onChange);
    searchEl.parentElement.insertBefore(sel, searchEl);
    return sel;
  }

  function renderOperators() {
    const tbody = $('fm-op-tbody');
    if (!tbody) return;
    const statusSel = ensureStatusFilter('fm-op-search', 'fm-op-status-filter', [
      ['ACTIVE_AND_LEAVE', 'Active & On Leave'],
      ['ON_LEAVE', 'On Leave Only'],
      ['INACTIVE', 'Off-Roster (Archived)'],
      ['ALL', 'All Staff'],
    ], renderOperators);
    const statusFilter = (statusSel?.value || 'ACTIVE_AND_LEAVE').toUpperCase();
    const roleFilter = ($('fm-op-role-filter')?.value || 'ALL').toUpperCase();
    const q = ($('fm-op-search')?.value || '').trim().toLowerCase();
    const activeCount = operators.filter((o) => String(o.status || 'ACTIVE').toUpperCase() !== 'INACTIVE').length;
    if ($('fm-op-count')) $('fm-op-count').textContent = String(activeCount);

    const rows = operators.filter((op) => {
      const st = String(op.status || 'ACTIVE').toUpperCase();
      if (roleFilter !== 'ALL' && (op.role || 'OPERATOR').toUpperCase() !== roleFilter) return false;
      const capText = (op.capabilities || []).map((c) => `${c.operation_name} ${c.operation_id} ${c.machine_type}`).join(' ');
      const matchesQ = !q || `${op.employee_code} ${op.name} ${op.role} ${st} ${capText}`.toLowerCase().includes(q);
      if (!matchesQ) return false;
      // Auto-surface matching Off-Roster workers whenever user searches by name/ID
      if (q) return true;
      if (statusFilter === 'ALL') return true;
      if (statusFilter === 'ON_LEAVE') return st === 'ON_LEAVE';
      if (statusFilter === 'INACTIVE') return st === 'INACTIVE';
      return st !== 'INACTIVE';
    });

    if (!rows.length) {
      tbody.innerHTML = '<tr><td colspan="6" style="padding:16px;color:#64748b;">No operators or checkers yet. Click <strong>+ Add Operator / Checker</strong> or sync your uploaded CSV roster above.</td></tr>';
      return;
    }

    tbody.replaceChildren();
    for (const op of rows) {
      const tr = document.createElement('tr');
      tr.style.borderBottom = '1px solid #eef2f6';
      const caps = (op.capabilities || []).length
        ? (op.capabilities || []).map((c) => {
            const effColor = c.efficiency_pct >= 90 ? '#166534' : c.efficiency_pct >= 75 ? '#1d4ed8' : '#b45309';
            return `<span style="display:inline-flex;align-items:center;gap:4px;padding:3px 8px;margin:2px 4px 2px 0;border-radius:999px;background:#f1f5f9;border:1px solid #cbd5e1;font-size:11.5px;"><strong>${esc(c.operation_name)}</strong>${c.operation_id ? ` <span style="color:#64748b;">(${esc(c.operation_id)})</span>` : ''} · <span style="color:${effColor};font-weight:750;">${Number(c.efficiency_pct || 100).toFixed(0)}%</span>${c.dhu > 0 ? ` · DHU ${Number(c.dhu).toFixed(2)}` : ''}</span>`;
          }).join('')
        : `<span style="color:#64748b;font-size:12px;">Default ${Number(op.default_efficiency_pct || 100).toFixed(0)}% · ${esc(op.primary_skill || 'No operation capabilities added yet')}</span>`;

      const unavail = formatUnavail(op.unavailable_windows);
      const hrms = `CL ${op.cl_balance || 0} · PL ${op.pl_balance || 0} · SL ${op.sl_balance || 0}${op.overtime_hours ? ` · OT ${op.overtime_hours}h` : ''}`;
      const qcCol = op.role === 'CHECKER'
        ? `<div style="font-size:12px;"><strong>Zones:</strong> ${esc((op.check_zones || []).join(', ') || 'All')}</div><div style="font-size:11.5px;color:#92400e;">Alert &gt; ${Number(op.dhu_alert_threshold || 3).toFixed(1)}% → ${esc(op.escalate_to || 'Line Supervisor')}</div>`
        : `<span style="color:#94a3b8;font-size:12px;">—</span>`;

      tr.innerHTML = `
        <td style="padding:10px;font-weight:750;white-space:nowrap;">${esc(op.employee_code || op.id)}</td>
        <td style="padding:10px;">
          <div style="font-weight:750;color:#0f172a;">${esc(op.name)}</div>
          <div style="font-size:11.5px;color:#475569;">${esc(op.role || 'OPERATOR')}${op.unit_code ? ' · ' + esc(op.unit_code) : ''}${op.date_of_joining ? ' · Joined ' + esc(op.date_of_joining) : ''}</div>
        </td>
        <td style="padding:10px;">${caps}</td>
        <td style="padding:10px;font-size:12px;">
          <div>${esc(hrms)}</div>
          ${(() => {
            const st = String(op.status || 'ACTIVE').toUpperCase();
            if (st === 'INACTIVE') return '<div style="display:inline-block;margin-top:3px;padding:2px 8px;border-radius:999px;background:#f1f5f9;color:#475569;font-weight:700;font-size:11px;">Off-Roster</div>';
            if (st === 'ON_LEAVE') return '<div style="display:inline-block;margin-top:3px;padding:2px 8px;border-radius:999px;background:#fef3c7;color:#92400e;font-weight:700;font-size:11px;">On Leave</div>';
            return unavail
              ? `<div style="color:#b91c1c;font-weight:700;font-size:11.5px;margin-top:2px;">⚠ ${esc(unavail)}</div>`
              : '<div style="color:#15803d;font-weight:600;font-size:11.5px;">Available</div>';
          })()}
        </td>
        <td style="padding:10px;">${qcCol}</td>
        <td style="padding:10px;text-align:right;white-space:nowrap;">
          ${String(op.status || 'ACTIVE').toUpperCase() !== 'ACTIVE'
            ? '<button type="button" class="btn secondary fm-return-op" style="min-height:32px;padding:4px 10px;font-size:12px;color:#065f46;border-color:#a7f3d0;background:#ecfdf5;">Return to Duty</button>'
            : ''}
          <button type="button" class="btn secondary fm-edit-op" style="min-height:32px;padding:4px 10px;font-size:12px;">Edit</button>
          <button type="button" class="btn secondary fm-del-op" style="min-height:32px;padding:4px 8px;font-size:12px;color:#b91c1c;">×</button>
        </td>`;
      tr.querySelector('.fm-return-op')?.addEventListener('click', async () => {
        try {
          await api(`/api/v1/factory/operators?worker_id=${encodeURIComponent(op.id)}&mode=reactivate`, { method: 'DELETE' });
          await loadAll();
          setStatus(`${op.name} returned to duty (Active).`);
        } catch (err) { setStatus(err.message, true); }
      });
      tr.querySelector('.fm-edit-op').addEventListener('click', () => openOpDialog(op));
      tr.querySelector('.fm-del-op').addEventListener('click', async () => {
        const isLeave = String(op.status || '').toUpperCase() === 'ON_LEAVE';
        const choice = window.prompt(
          `Update status for ${op.name} (${op.employee_code}):\n` +
          `• Type "return" — Return to Duty (Active)\n` +
          `• Type "leave" — Mark On Leave (temporary absence)\n` +
          `• Type "off-roster" — Move Off-Roster (keeps full history)\n` +
          `• Type "delete" — Permanently delete (unused/test record only)`,
          isLeave ? 'return' : 'leave'
        );
        if (!choice) return;
        const m = choice.trim().toLowerCase();
        const mode = (m === 'delete' || m === 'hard') ? 'hard'
          : (m === 'return' || m === 'active' || m === 'reinstate' || m === 'reactivate') ? 'reactivate'
          : (m === 'leave' || m === 'on-leave' || m === 'suspend') ? 'suspend'
          : 'deactivate';
        try {
          await api(`/api/v1/factory/operators?worker_id=${encodeURIComponent(op.id)}&mode=${mode}`, { method: 'DELETE' });
          await loadAll();
          const msg = mode === 'hard' ? `Permanently deleted ${op.name}.`
            : mode === 'reactivate' ? `${op.name} returned to duty (Active).`
            : mode === 'suspend' ? `${op.name} marked On Leave.`
            : `${op.name} moved Off-Roster.`;
          setStatus(msg);
        } catch (err) { setStatus(err.message, true); }
      });
      tbody.appendChild(tr);
    }
  }

  function renderMachines() {
    const tbody = $('fm-mc-tbody');
    if (!tbody) return;
    const q = ($('fm-mc-search')?.value || '').trim().toLowerCase();
    if ($('fm-mc-count')) $('fm-mc-count').textContent = String(machines.length);

    const rows = machines.filter((m) => !q || `${m.id} ${m.name} ${m.machine_type} ${m.line_id} ${m.station_id}`.toLowerCase().includes(q));
    if (!rows.length) {
      tbody.innerHTML = '<tr><td colspan="7" style="padding:16px;color:#64748b;">No machines yet. Click <strong>+ Add Machine</strong> or sync your uploaded machine roster CSV above.</td></tr>';
      return;
    }

    tbody.replaceChildren();
    for (const m of rows) {
      const tr = document.createElement('tr');
      tr.style.borderBottom = '1px solid #eef2f6';
      const eff = Number(m.efficiency_pct || 100);
      const effColor = eff >= 90 ? '#166534' : eff >= 75 ? '#1d4ed8' : '#b91c1c';
      const sharedHtml = m.is_shared_resource
        ? `<span style="padding:3px 8px;border-radius:999px;background:#f3e8ff;color:#6b21a8;font-weight:750;font-size:11.5px;">SHARED · ${m.shared_heads || 1}h / ${m.shared_lines_served || 1} lines</span>`
        : '<span style="color:#64748b;font-size:12px;">Single-line</span>';
      const repairParts = [];
      repairParts.push(m.requires_spare_parts !== false ? 'Spare parts: Yes' : 'Spare parts: No');
      repairParts.push(`${m.mechanics_required || 1} mech.${m.needs_helper_for_repair ? ' + Helper needed' : ''}`);
      const unavail = formatUnavail(m.unavailable_windows);

      tr.innerHTML = `
        <td style="padding:10px;font-weight:750;white-space:nowrap;">${esc(m.id)}</td>
        <td style="padding:10px;">
          <div style="font-weight:700;">${esc(m.machine_type || m.canonical_class)}</div>
          <div style="font-size:11.5px;color:#64748b;">${esc(m.name)} · ${esc(m.line_id)}${m.station_id && m.station_id !== m.id ? ' / ' + esc(m.station_id) : ''}</div>
        </td>
        <td style="padding:10px;">
          <strong style="color:${effColor};">${eff.toFixed(1)}%</strong>
          <div style="font-size:11px;color:#64748b;">BD ${Number(m.breakdown_minutes || 0).toFixed(0)}m · MR ${Number(m.minor_repair_minutes || 0).toFixed(0)}m · PM ${Number(m.maintenance_minutes || 0).toFixed(0)}m</div>
        </td>
        <td style="padding:10px;">${sharedHtml}</td>
        <td style="padding:10px;font-size:12px;">
          <div>${esc(repairParts.join(' · '))}</div>
          ${m.repair_notes ? `<div style="font-size:11px;color:#9a3412;">${esc(m.repair_notes)}</div>` : ''}
        </td>
        <td style="padding:10px;font-size:12px;">
          <span style="font-weight:750;color:${m.status === 'BREAKDOWN' ? '#b91c1c' : m.status === 'MAINTENANCE' ? '#b45309' : '#15803d'};">${esc(m.status)}</span>
          ${unavail ? `<div style="font-size:11px;color:#b91c1c;">⚠ ${esc(unavail)}</div>` : ''}
        </td>
        <td style="padding:10px;text-align:right;white-space:nowrap;">
          <button type="button" class="btn secondary fm-log-bd" style="min-height:32px;padding:4px 8px;font-size:11.5px;" title="Log breakdown / repair downtime &amp; spare parts used">Log Repair</button>
          <button type="button" class="btn secondary fm-edit-mc" style="min-height:32px;padding:4px 10px;font-size:12px;">Edit</button>
          <button type="button" class="btn secondary fm-del-mc" style="min-height:32px;padding:4px 8px;font-size:12px;color:#b91c1c;">×</button>
        </td>`;
      tr.querySelector('.fm-edit-mc').addEventListener('click', () => openMcDialog(m));
      tr.querySelector('.fm-log-bd').addEventListener('click', async () => {
        const minsStr = window.prompt(`Log breakdown / minor repair downtime (minutes) for ${m.id}:`, '20');
        if (minsStr === null) return;
        const mins = Math.max(0, Number(minsStr) || 0);
        try {
          const out = await api('/api/v1/factory/machines/repair-event', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ machine_id: m.id, event_type: 'BREAKDOWN', duration_minutes: mins, notes: 'Logged from Module 01' })
          });
          await loadAll();
          setStatus(`Logged ${mins}m downtime on ${m.id} → Machine Eff. updated to ${out.efficiency_pct}%.`);
        } catch (err) { setStatus(err.message, true); }
      });
      tr.querySelector('.fm-del-mc').addEventListener('click', async () => {
        const isMaint = String(m.status || '').toUpperCase() === 'MAINTENANCE';
        const choice = window.prompt(
          `Update status for machine ${m.id}:\n` +
          `• Type "return" — Return to Service (Active)\n` +
          `• Type "maintenance" — Mark In Maintenance (temporary hold)\n` +
          `• Type "retire" — Retire Off-Floor (keeps repair history)\n` +
          `• Type "delete" — Permanently delete (unused/test record only)`,
          isMaint ? 'return' : 'maintenance'
        );
        if (!choice) return;
        const c = choice.trim().toLowerCase();
        const mode = (c === 'delete' || c === 'hard') ? 'hard'
          : (c === 'return' || c === 'active' || c === 'reinstate' || c === 'reactivate') ? 'reactivate'
          : (c === 'maintenance' || c === 'repair' || c === 'suspend') ? 'suspend'
          : 'deactivate';
        try {
          await api(`/api/v1/factory/machines?machine_id=${encodeURIComponent(m.id)}&mode=${mode}`, { method: 'DELETE' });
          await loadAll();
          const msg = mode === 'hard' ? `Permanently deleted ${m.id}.`
            : mode === 'reactivate' ? `${m.id} returned to service (Active).`
            : mode === 'suspend' ? `${m.id} marked In Maintenance.`
            : `${m.id} retired from active floor.`;
          setStatus(msg);
        } catch (err) { setStatus(err.message, true); }
      });
      tbody.appendChild(tr);
    }
  }

  function renderSpares() {
    const tbody = $('fm-sp-tbody');
    if (!tbody) return;
    if ($('fm-sp-count')) $('fm-sp-count').textContent = String(spareParts.length);
    if (!spareParts.length) {
      tbody.innerHTML = '<tr><td colspan="7" style="padding:16px;color:#64748b;">No spare parts added yet (e.g., Spring, Balance Wheel, Shaft, Presser Foot). Click <strong>+ Add Spare Part</strong>.</td></tr>';
      return;
    }
    tbody.replaceChildren();
    for (const sp of spareParts) {
      const low = Number(sp.on_hand_qty || 0) <= Number(sp.reorder_point || 0);
      const tr = document.createElement('tr');
      tr.style.borderBottom = '1px solid #eef2f6';
      tr.innerHTML = `
        <td style="padding:10px;font-weight:750;">${esc(sp.part_code)}</td>
        <td style="padding:10px;font-weight:700;">${esc(sp.part_name)}${sp.notes ? `<div style="font-size:11px;color:#64748b;font-weight:400;">${esc(sp.notes)}</div>` : ''}</td>
        <td style="padding:10px;font-size:12px;">${esc((sp.compatible_machine_types || []).join(', '))}</td>
        <td style="padding:10px;white-space:nowrap;">
          <button type="button" class="btn secondary fm-sp-dec" style="min-height:28px;padding:2px 8px;font-size:12px;">−</button>
          <strong style="margin:0 8px;color:${low ? '#b91c1c' : '#0f172a'};">${sp.on_hand_qty}</strong>
          <button type="button" class="btn secondary fm-sp-inc" style="min-height:28px;padding:2px 8px;font-size:12px;">+</button>
          ${low ? '<span style="margin-left:6px;font-size:11px;color:#b91c1c;font-weight:750;">LOW</span>' : ''}
        </td>
        <td style="padding:10px;">${sp.reorder_point}</td>
        <td style="padding:10px;">$${Number(sp.unit_cost || 0).toFixed(2)}</td>
        <td style="padding:10px;text-align:right;white-space:nowrap;">
          <button type="button" class="btn secondary fm-sp-edit" style="min-height:32px;padding:4px 10px;font-size:12px;">Edit</button>
          <button type="button" class="btn secondary fm-sp-del" style="min-height:32px;padding:4px 8px;font-size:12px;color:#b91c1c;">×</button>
        </td>`;
      const adj = async (delta) => {
        try {
          await api('/api/v1/factory/spare-parts', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ part_code: sp.part_code, delta_qty: delta })
          });
          await loadAll();
        } catch (err) { setStatus(err.message, true); }
      };
      tr.querySelector('.fm-sp-dec').addEventListener('click', () => adj(-1));
      tr.querySelector('.fm-sp-inc').addEventListener('click', () => adj(1));
      tr.querySelector('.fm-sp-edit').addEventListener('click', () => openSpDialog(sp));
      tr.querySelector('.fm-sp-del').addEventListener('click', async () => {
        if (!window.confirm(`Delete spare part ${sp.part_name}?`)) return;
        try {
          await api(`/api/v1/factory/spare-parts?part_code=${encodeURIComponent(sp.part_code)}`, { method: 'DELETE' });
          await loadAll();
        } catch (err) { setStatus(err.message, true); }
      });
      tbody.appendChild(tr);
    }
  }

  function addCapRow(cap = {}) {
    const tbody = $('fmo-cap-tbody');
    if (!tbody) return;
    const tr = document.createElement('tr');
    tr.innerHTML = `
      <td style="padding:4px;"><input data-k="operation_name" value="${esc(cap.operation_name || '')}" placeholder="e.g. Bottom Hemming" style="min-height:32px;padding:4px 6px;font-size:12px;width:100%;" /></td>
      <td style="padding:4px;"><input data-k="operation_id" value="${esc(cap.operation_id || '')}" placeholder="219" style="min-height:32px;padding:4px 6px;font-size:12px;width:100%;" /></td>
      <td style="padding:4px;"><input data-k="machine_type" value="${esc(cap.machine_type || 'SNLS')}" placeholder="SNLS" style="min-height:32px;padding:4px 6px;font-size:12px;width:100%;" /></td>
      <td style="padding:4px;"><input data-k="time_spent_minutes" type="number" step="1" min="0" value="${cap.time_spent_minutes ?? 0}" style="min-height:32px;padding:4px 6px;font-size:12px;width:100%;text-align:right;" /></td>
      <td style="padding:4px;"><input data-k="efficiency_pct" type="number" step="0.5" min="10" max="200" value="${cap.efficiency_pct ?? 100}" style="min-height:32px;padding:4px 6px;font-size:12px;width:100%;text-align:right;" /></td>
      <td style="padding:4px;"><input data-k="dhu" type="number" step="0.05" min="0" max="100" value="${cap.dhu ?? 0}" style="min-height:32px;padding:4px 6px;font-size:12px;width:100%;text-align:right;" /></td>
      <td style="padding:4px;"><input data-k="score" type="number" step="1" min="0" max="100" value="${cap.score ?? 100}" style="min-height:32px;padding:4px 6px;font-size:12px;width:100%;text-align:right;" /></td>
      <td style="padding:4px;text-align:center;"><button type="button" class="btn secondary fmo-cap-del" style="min-height:28px;padding:2px 7px;font-size:12px;color:#b91c1c;">×</button></td>`;
    tr.querySelector('.fmo-cap-del').addEventListener('click', () => tr.remove());
    tbody.appendChild(tr);
  }

  function syncCheckerBox() {
    const box = $('fmo-checker-box');
    if (box) box.hidden = ($('fmo-role')?.value || 'OPERATOR') !== 'CHECKER';
  }

  function openOpDialog(op = null) {
    const dlg = $('fm-op-dialog');
    if (!dlg) return;
    $('fmo-id').value = op ? (op.employee_code || op.id) : '';
    $('fmo-name').value = op ? (op.name || '') : '';
    $('fmo-role').value = op ? (op.role || 'OPERATOR') : 'OPERATOR';
    $('fmo-unit').value = op ? (op.unit_code || '') : 'UNIT-01';
    if ($('fmo-doj')) $('fmo-doj').value = op ? (op.date_of_joining || '') : '';
    $('fmo-eff').value = op ? (op.default_efficiency_pct ?? 100) : 100;
    if ($('fmo-cl')) $('fmo-cl').value = op ? (op.cl_balance ?? 0) : 0;
    if ($('fmo-pl')) $('fmo-pl').value = op ? (op.pl_balance ?? 0) : 0;
    if ($('fmo-sl')) $('fmo-sl').value = op ? (op.sl_balance ?? 0) : 0;
    if ($('fmo-abs')) $('fmo-abs').value = op ? (op.absent_days ?? 0) : 0;
    if ($('fmo-ot')) $('fmo-ot').value = op ? (op.overtime_hours ?? 0) : 0;
    $('fmo-unavail').value = op ? formatUnavail(op.unavailable_windows) : '';
    $('fmo-zones').value = op ? (op.check_zones || []).join(', ') : '';
    $('fmo-dhu-limit').value = op ? (op.dhu_alert_threshold ?? 3.0) : 3.0;
    $('fmo-escalate-to').value = op ? (op.escalate_to || 'Line Supervisor') : 'Line Supervisor';
    $('fmo-how-check').value = op ? (op.how_to_check_notes || '') : '';
    syncCheckerBox();

    const tbody = $('fmo-cap-tbody');
    tbody.replaceChildren();
    const caps = (op && Array.isArray(op.capabilities) && op.capabilities.length) ? op.capabilities : [{ efficiency_pct: 100, dhu: 0, score: 100 }];
    caps.forEach(addCapRow);
    dlg.showModal();
  }

  function openMcDialog(m = null) {
    const dlg = $('fm-mc-dialog');
    if (!dlg) return;
    editingMachine = m || null;
    $('fmm-id').value = m ? m.id : '';
    $('fmm-name').value = m ? m.name : '';
    $('fmm-type').value = m ? (m.machine_type || m.canonical_class || 'SNLS') : 'SNLS';
    $('fmm-line').value = m ? (m.line_id || 'LINE_01') : 'LINE_01';
    $('fmm-station').value = m ? (m.station_id || '') : '';
    $('fmm-status').value = m ? (m.status || 'ACTIVE') : 'ACTIVE';
    $('fmm-eff').value = m ? (m.efficiency_pct ?? 100) : 100;
    if ($('fmm-uph')) $('fmm-uph').value = m ? (m.rated_capacity_uph ?? 100) : 100;
    $('fmm-shared').checked = Boolean(m && m.is_shared_resource);
    $('fmm-heads').value = m ? (m.shared_heads ?? 1) : 1;
    $('fmm-lines').value = m ? (m.shared_lines_served ?? 1) : 1;
    $('fmm-unavail').value = m ? formatUnavail(m.unavailable_windows) : '';
    if ($('fmm-mechs')) $('fmm-mechs').value = m ? (m.mechanics_required ?? 1) : 1;
    if ($('fmm-helper')) $('fmm-helper').checked = Boolean(m && m.needs_helper_for_repair);
    if ($('fmm-spares')) $('fmm-spares').checked = m ? m.requires_spare_parts !== false : true;
    if ($('fmm-repair-notes')) $('fmm-repair-notes').value = m ? (m.repair_notes || '') : '';
    dlg.showModal();
  }

  function openSpDialog(sp = null) {
    const dlg = $('fm-sp-dialog');
    if (!dlg) return;
    $('fms-code').value = sp ? sp.part_code : '';
    $('fms-name').value = sp ? sp.part_name : '';
    $('fms-types').value = sp ? (sp.compatible_machine_types || []).join(', ') : 'SNLS, DNLS, 3T O/L';
    $('fms-qty').value = sp ? (sp.on_hand_qty ?? 0) : 10;
    $('fms-reorder').value = sp ? (sp.reorder_point ?? 5) : 5;
    $('fms-cost').value = sp ? (sp.unit_cost ?? 0) : 0;
    $('fms-notes').value = sp ? (sp.notes || '') : '';
    dlg.showModal();
  }

  async function loadAll() {
    try {
      const [opRes, mcRes] = await Promise.all([
        api('/api/v1/factory/operators?include_inactive=1'),
        api('/api/v1/factory/machines?include_inactive=1')
      ]);
      operators = opRes.operators || [];
      machines = mcRes.machines || [];
      spareParts = mcRes.spare_parts || [];
      renderOperators();
      renderMachines();
      renderSpares();
    } catch (err) {
      setStatus('Could not load masters: ' + err.message, true);
    }
  }

  function init() {
    if (!$('factory-masters-v66')) return;
    document.querySelectorAll('.fm-tab-btn').forEach((b) => {
      b.addEventListener('click', () => switchTab(b.dataset.fmTab));
    });
    $('fm-op-role-filter')?.addEventListener('change', renderOperators);
    $('fm-op-search')?.addEventListener('input', renderOperators);
    $('fm-mc-search')?.addEventListener('input', renderMachines);

    $('fm-add-op-btn')?.addEventListener('click', () => openOpDialog(null));
    $('fm-add-mc-btn')?.addEventListener('click', () => openMcDialog(null));
    $('fm-add-sp-btn')?.addEventListener('click', () => openSpDialog(null));
    $('fmo-add-cap-btn')?.addEventListener('click', () => addCapRow({ efficiency_pct: 100, dhu: 0, score: 100 }));
    $('fmo-role')?.addEventListener('change', syncCheckerBox);

    $('fm-op-dlg-close')?.addEventListener('click', () => $('fm-op-dialog')?.close());
    $('fm-op-dlg-cancel')?.addEventListener('click', () => $('fm-op-dialog')?.close());
    $('fm-mc-dlg-close')?.addEventListener('click', () => $('fm-mc-dialog')?.close());
    $('fm-mc-dlg-cancel')?.addEventListener('click', () => $('fm-mc-dialog')?.close());
    $('fm-sp-dlg-close')?.addEventListener('click', () => $('fm-sp-dialog')?.close());
    $('fm-sp-dlg-cancel')?.addEventListener('click', () => $('fm-sp-dialog')?.close());

    $('fm-op-form')?.addEventListener('submit', async (e) => {
      e.preventDefault();
      const caps = Array.from($('fmo-cap-tbody').querySelectorAll('tr')).map((tr) => {
        const g = (k) => tr.querySelector(`[data-k="${k}"]`)?.value?.trim() || '';
        return {
          operation_name: g('operation_name'),
          operation_id: g('operation_id'),
          machine_type: g('machine_type') || 'SNLS',
          time_spent_minutes: Number(g('time_spent_minutes')) || 0,
          efficiency_pct: Number(g('efficiency_pct')) || 100,
          dhu: Number(g('dhu')) || 0,
          score: Number(g('score')) || 100
        };
      }).filter((c) => c.operation_name);

      const empCode = $('fmo-id').value.trim();
      const payload = {
        id: empCode,
        employee_code: empCode,
        name: $('fmo-name').value.trim(),
        role: $('fmo-role').value,
        unit_code: $('fmo-unit').value.trim(),
        date_of_joining: $('fmo-doj')?.value,
        default_efficiency_pct: Number($('fmo-eff').value) || 100,
        cl_balance: Number($('fmo-cl')?.value) || 0,
        pl_balance: Number($('fmo-pl')?.value) || 0,
        sl_balance: Number($('fmo-sl')?.value) || 0,
        absent_days: Number($('fmo-abs')?.value) || 0,
        overtime_hours: Number($('fmo-ot')?.value) || 0,
        unavailable_windows: parseUnavail($('fmo-unavail').value),
        check_zones: $('fmo-zones').value.split(',').map((s) => s.trim()).filter(Boolean),
        dhu_alert_threshold: Number($('fmo-dhu-limit').value) || 3.0,
        escalate_to: $('fmo-escalate-to').value.trim() || 'Line Supervisor',
        how_to_check_notes: $('fmo-how-check').value.trim(),
        capabilities: caps
      };
      try {
        const out = await api('/api/v1/factory/operators', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(payload)
        });
        operators = out.operators || operators;
        renderOperators();
        $('fm-op-dialog').close();
        setStatus(`✓ Saved ${payload.name} (${caps.length} operation capability row(s)).`);
      } catch (err) { setStatus(err.message, true); }
    });

    $('fm-mc-form')?.addEventListener('submit', async (e) => {
      e.preventDefault();
      const payload = {
        id: $('fmm-id').value.trim(),
        name: $('fmm-name').value.trim() || $('fmm-id').value.trim(),
        machine_type: $('fmm-type').value.trim() || 'SNLS',
        line_id: $('fmm-line').value.trim() || 'LINE_01',
        station_id: $('fmm-station').value.trim() || $('fmm-id').value.trim(),
        status: $('fmm-status').value,
        efficiency_pct: Number($('fmm-eff').value) || 100,
        breakdown_minutes: editingMachine && editingMachine.id === $('fmm-id').value.trim() ? Number(editingMachine.breakdown_minutes || 0) : 0,
        minor_repair_minutes: editingMachine && editingMachine.id === $('fmm-id').value.trim() ? Number(editingMachine.minor_repair_minutes || 0) : 0,
        maintenance_minutes: editingMachine && editingMachine.id === $('fmm-id').value.trim() ? Number(editingMachine.maintenance_minutes || 0) : 0,
        rated_capacity_uph: Number($('fmm-uph')?.value) || 100,
        is_shared_resource: $('fmm-shared').checked,
        shared_heads: Number($('fmm-heads').value) || 1,
        shared_lines_served: Number($('fmm-lines').value) || 1,
        unavailable_windows: parseUnavail($('fmm-unavail').value),
        mechanics_required: Number($('fmm-mechs')?.value) || 1,
        needs_helper_for_repair: $('fmm-helper')?.checked,
        requires_spare_parts: $('fmm-spares')?.checked,
        repair_notes: $('fmm-repair-notes')?.value.trim()
      };
      try {
        const out = await api('/api/v1/factory/machines', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(payload)
        });
        machines = out.machines || machines;
        renderMachines();
        $('fm-mc-dialog').close();
        setStatus(`✓ Saved machine ${payload.id} (${payload.efficiency_pct}% eff.).`);
      } catch (err) { setStatus(err.message, true); }
    });

    $('fm-sp-form')?.addEventListener('submit', async (e) => {
      e.preventDefault();
      const payload = {
        part_code: $('fms-code').value.trim(),
        part_name: $('fms-name').value.trim(),
        compatible_machine_types: $('fms-types').value.split(',').map((s) => s.trim()).filter(Boolean),
        on_hand_qty: Number($('fms-qty').value) || 0,
        reorder_point: Number($('fms-reorder').value) || 5,
        unit_cost: Number($('fms-cost').value) || 0,
        notes: $('fms-notes').value.trim()
      };
      try {
        const out = await api('/api/v1/factory/spare-parts', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(payload)
        });
        spareParts = out.spare_parts || spareParts;
        renderSpares();
        $('fm-sp-dialog').close();
        setStatus(`✓ Saved spare part ${payload.part_name}.`);
      } catch (err) { setStatus(err.message, true); }
    });

    void loadAll();
  }

  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', init);
  else init();
})();
