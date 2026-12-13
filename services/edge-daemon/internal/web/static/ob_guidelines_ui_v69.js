// Author: Sunil Jain, CyberinQ LLC
// Minimalistic UI controller for OB Guidelines v69:
// - Working Calendar & Planned End-Time (/api/v1/operation-bulletin/plan-calc)
// - Line Calendar & Resource Clash Check (/api/v1/operation-bulletin/calendar-check)
// - Approved vs Proposed Change Diff (/api/v1/operation-bulletin/change-diff)
(() => {
  'use strict';

  const $ = (id) => document.getElementById(id);
  const drawer = $('ob-v69-plan-drawer');
  if (!drawer) return;

  const tabs = drawer.querySelectorAll('[data-v69-tab]');
  const panes = drawer.querySelectorAll('[data-v69-pane]');

  function switchTab(name) {
    tabs.forEach((b) => {
      const active = b.getAttribute('data-v69-tab') === name;
      b.classList.toggle('primary', active);
      b.classList.toggle('secondary', !active);
    });
    panes.forEach((p) => {
      p.hidden = p.getAttribute('data-v69-pane') !== name;
    });
  }

  tabs.forEach((b) => b.addEventListener('click', () => switchTab(b.getAttribute('data-v69-tab'))));

  function csvList(val) {
    return String(val || '')
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean);
  }

  function badge(text, tone) {
    const bg = tone === 'ok' ? '#dcfce7' : tone === 'warn' ? '#fef3c7' : '#fee2e2';
    const fg = tone === 'ok' ? '#166534' : tone === 'warn' ? '#92400e' : '#991b1b';
    return `<span style="display:inline-block;padding:2px 8px;border-radius:999px;font-size:12px;font-weight:600;background:${bg};color:${fg};">${text}</span>`;
  }

  // --- Tab 1: Working Calendar & Planned End-Time ---
  const calcBtn = $('v69-calc-btn');
  if (calcBtn) {
    calcBtn.addEventListener('click', async () => {
      const out = $('v69-plan-out');
      out.innerHTML = '<span style="color:#64748b;">Calculating…</span>';
      const payload = {
        line_plans: [{
          line_id: ($('v69-line-id').value || 'LINE-01').trim(),
          order_qty: Number($('v69-order-qty').value || 0),
          cut_allowance_pct: Number($('v69-cut-allow').value || 0),
          target_per_day: Number($('v69-target-day').value || 0),
          startup_hours: Number($('v69-startup-hrs').value || 0),
          line_available_from: ($('v69-start-dt').value || '').trim(),
          delivery_date: ($('v69-delivery-dt').value || '').trim(),
          shifts: [{ start: $('v69-shift-start').value || '09:00', end: $('v69-shift-end').value || '17:30' }],
          breaks: [{ start: $('v69-break-start').value || '13:00', end: $('v69-break-end').value || '13:30' }],
          weekly_off_days: csvList($('v69-weekly-off').value || 'Sunday'),
          holidays: csvList($('v69-holidays').value || ''),
        }],
      };
      try {
        const res = await fetch('/api/v1/operation-bulletin/plan-calc', {
          method: 'POST',
          credentials: 'same-origin',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(payload),
        });
        if (!res.ok) {
          out.innerHTML = badge(await res.text(), 'err');
          return;
        }
        const data = await res.json();
        const lp = (data.line_plans && data.line_plans[0]) || {};
        const delivBadge = lp.meets_delivery_date === undefined
          ? ''
          : lp.meets_delivery_date
            ? badge('ON TIME', 'ok')
            : badge('PAST DELIVERY DATE', 'err');
        out.innerHTML = `
          <div style="display:flex;flex-wrap:wrap;gap:12px;align-items:center;padding:8px 10px;background:#f8fafc;border:1px solid #e2e8f0;border-radius:8px;font-size:13px;">
            <span><strong>Cut Qty:</strong> ${lp.planned_cut_qty}</span>
            <span><strong>Work Hrs/Day:</strong> ${lp.working_hours_per_day}</span>
            <span><strong>Target/Hr:</strong> ${lp.target_per_hour}</span>
            <span><strong>Total Planned:</strong> ${lp.total_planned_hours} hrs</span>
            <span><strong>Planned End:</strong> ${lp.planned_end}</span>
            ${delivBadge}
          </div>`;
        // Sync start/end into Clash Check tab for 1-click continuity
        if ($('v69-clash-start')) $('v69-clash-start').value = lp.planned_start || '';
        if ($('v69-clash-end')) $('v69-clash-end').value = lp.planned_end || '';
        if ($('v69-clash-line')) $('v69-clash-line').value = lp.line_id || '';
      } catch (err) {
        out.innerHTML = badge('Network error: ' + err.message, 'err');
      }
    });
  }

  // --- Tab 2: Line Calendar & Resource Clash Check ---
  const clashBtn = $('v69-clash-btn');
  if (clashBtn) {
    clashBtn.addEventListener('click', async () => {
      const out = $('v69-clash-out');
      out.innerHTML = '<span style="color:#64748b;">Checking availability…</span>';
      const candidate = {
        bulletin_id: ($('v69-clash-bul').value || 'DRAFT-CURRENT').trim(),
        line_id: ($('v69-clash-line').value || 'LINE-01').trim(),
        start: ($('v69-clash-start').value || '').trim(),
        end: ($('v69-clash-end').value || '').trim(),
        operator_ids: csvList($('v69-clash-ops').value),
        machine_ids: csvList($('v69-clash-mcs').value),
        reader_ids: csvList($('v69-clash-rdrs').value),
      };
      let existing = [];
      try {
        const listRes = await fetch('/api/v1/operation-bulletin', { credentials: 'same-origin', cache: 'no-store' });
        if (listRes.ok) {
          const listData = await listRes.json();
          const bulletins = listData.bulletins || listData.versions || [];
          existing = bulletins
            .filter((b) => b.valid_from && b.valid_to)
            .map((b) => ({
              bulletin_id: b.id || '',
              style_code: b.style_code || '',
              status: b.status || 'DRAFT',
              line_id: b.line_id || candidate.line_id,
              start: String(b.valid_from).slice(0, 16),
              end: String(b.valid_to).slice(0, 16),
            }));
        }
      } catch {}

      try {
        const res = await fetch('/api/v1/operation-bulletin/calendar-check', {
          method: 'POST',
          credentials: 'same-origin',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ candidate, existing }),
        });
        if (!res.ok) {
          out.innerHTML = badge(await res.text(), 'err');
          return;
        }
        const data = await res.json();
        if (!data.has_clashes) {
          out.innerHTML = `<div style="display:flex;gap:10px;align-items:center;">${badge('CLEAR — NO CLASHES', 'ok')} <span style="font-size:13px;">Next free slot: <strong>${data.next_free_slot}</strong></span></div>`;
          return;
        }
        const rows = (data.clashes || [])
          .map((c) => `<li><strong>${c.resource_type} ${c.resource_id}</strong> clashes with ${c.clash_style_code || c.clash_bulletin_id} (${c.clash_block_level}: ${c.clash_window_start} → ${c.clash_window_end})</li>`)
          .join('');
        out.innerHTML = `
          <div style="padding:8px 10px;background:#fef2f2;border:1px solid #fecaca;border-radius:8px;font-size:13px;">
            <div style="display:flex;gap:10px;align-items:center;margin-bottom:6px;">
              ${badge(data.clash_count + ' CLASH(ES) FOUND', 'err')}
              <span>Next free slot: <strong>${data.next_free_slot}</strong></span>
            </div>
            <ul style="margin:0 0 0 18px;padding:0;">${rows}</ul>
          </div>`;
      } catch (err) {
        out.innerHTML = badge('Network error: ' + err.message, 'err');
      }
    });
  }

  // Auto-hydrate v69 drawer from active OB state
  window.addEventListener('agiparel:ob-synced', (ev) => {
    const d = ev.detail || {};
    if ($('v69-order-qty') && Number(d.order_qty) > 0) $('v69-order-qty').value = d.order_qty;
    if ($('v69-target-day') && Number(d.planned_target_per_day) > 0) $('v69-target-day').value = d.planned_target_per_day;
    if ($('v69-start-dt') && d.valid_from) $('v69-start-dt').value = String(d.valid_from).slice(0, 16);
    if ($('v69-clash-bul') && d.id) $('v69-clash-bul').value = d.id;
    if ($('v69-clash-start') && d.valid_from) $('v69-clash-start').value = String(d.valid_from).slice(0, 16);
    if ($('v69-clash-end') && d.valid_to) $('v69-clash-end').value = String(d.valid_to).slice(0, 16);
    const ops = Array.isArray(d.operations) ? d.operations : [];
    const uniq = (arr) => [...new Set(arr.map((x) => String(x || '').trim()).filter(Boolean))].join(', ');
    if ($('v69-clash-ops')) $('v69-clash-ops').value = uniq(ops.map((o) => o.operator_id));
    if ($('v69-clash-mcs')) $('v69-clash-mcs').value = uniq(ops.map((o) => o.machine_id || o.workstation_id));
    if ($('v69-clash-rdrs')) $('v69-clash-rdrs').value = uniq(ops.map((o) => o.reader_id));
  });

  // Visual Line Calendar table
  const calBtn = $('v69-cal-btn');
  if (calBtn) {
    calBtn.addEventListener('click', async () => {
      const out = $('v69-cal-out');
      out.innerHTML = '<span style="color:#64748b;">Loading line calendar…</span>';
      try {
        const res = await fetch('/api/v1/operation-bulletin/resource-schedule', { credentials: 'same-origin', cache: 'no-store' });
        if (!res.ok) {
          out.innerHTML = badge(await res.text(), 'err');
          return;
        }
        const data = await res.json();
        const rows = data.schedule || [];
        if (!rows.length) {
          out.innerHTML = '<span style="font-size:12px;color:#64748b;">No scheduled resource windows found yet.</span>';
          return;
        }
        const trs = rows.slice(0, 40).map((r) => `
          <tr>
            <td style="padding:4px 6px;border-bottom:1px solid #e2e8f0;">${r.style_code} (${r.po_number})</td>
            <td style="padding:4px 6px;border-bottom:1px solid #e2e8f0;">${badge(r.block_level, r.block_level === 'FIRM_BLOCK' ? 'err' : 'warn')}</td>
            <td style="padding:4px 6px;border-bottom:1px solid #e2e8f0;">${r.valid_from} &rarr; ${r.valid_to}</td>
            <td style="padding:4px 6px;border-bottom:1px solid #e2e8f0;">${r.resource_type}: <strong>${r.resource_id}</strong></td>
          </tr>`).join('');
        out.innerHTML = `
          <div style="overflow-x:auto;border:1px solid #e2e8f0;border-radius:8px;">
            <table style="width:100%;border-collapse:collapse;font-size:12px;text-align:left;">
              <thead><tr style="background:#f8fafc;">
                <th style="padding:5px 6px;">Style / PO</th>
                <th style="padding:5px 6px;">Block</th>
                <th style="padding:5px 6px;">Window</th>
                <th style="padding:5px 6px;">Resource</th>
              </tr></thead>
              <tbody>${trs}</tbody>
            </table>
          </div>`;
      } catch (err) {
        out.innerHTML = badge('Network error: ' + err.message, 'err');
      }
    });
  }

  // --- Tab 3: Approved vs Proposed Change Diff ---
  const diffBtn = $('v69-diff-btn');
  if (diffBtn) {
    diffBtn.addEventListener('click', async () => {
      const out = $('v69-diff-out');
      out.innerHTML = '<span style="color:#64748b;">Comparing…</span>';
      const payload = {
        approved: {
          start: ($('v69-diff-old-start').value || '').trim(),
          end: ($('v69-diff-old-end').value || '').trim(),
          operator_ids: csvList($('v69-diff-old-ops').value),
          machine_ids: csvList($('v69-diff-old-mcs').value),
          reader_ids: csvList($('v69-diff-old-rdrs').value),
        },
        proposed: {
          start: ($('v69-diff-new-start').value || '').trim(),
          end: ($('v69-diff-new-end').value || '').trim(),
          operator_ids: csvList($('v69-diff-new-ops').value),
          machine_ids: csvList($('v69-diff-new-mcs').value),
          reader_ids: csvList($('v69-diff-new-rdrs').value),
        },
      };
      try {
        const res = await fetch('/api/v1/operation-bulletin/change-diff', {
          method: 'POST',
          credentials: 'same-origin',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(payload),
        });
        if (!res.ok) {
          out.innerHTML = badge(await res.text(), 'err');
          return;
        }
        const d = await res.json();
        const fmt = (arr) => (arr && arr.length ? arr.join(', ') : 'None');
        out.innerHTML = `
          <div style="padding:8px 10px;background:#f8fafc;border:1px solid #e2e8f0;border-radius:8px;font-size:13px;display:grid;gap:4px;">
            <div><strong>Window:</strong> ${d.date_changed ? badge('CHANGED', 'warn') + ' ' + d.old_window + ' → ' + d.new_window : badge('UNCHANGED', 'ok')}</div>
            <div><strong>Operators:</strong> + ${fmt(d.added_operators)} &nbsp;|&nbsp; − ${fmt(d.removed_operators)}</div>
            <div><strong>Machines:</strong> + ${fmt(d.added_machines)} &nbsp;|&nbsp; − ${fmt(d.removed_machines)}</div>
            <div><strong>Readers:</strong> + ${fmt(d.added_readers)} &nbsp;|&nbsp; − ${fmt(d.removed_readers)}</div>
          </div>`;
      } catch (err) {
        out.innerHTML = badge('Network error: ' + err.message, 'err');
      }
    });
  }
})();
