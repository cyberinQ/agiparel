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

  // #3 Cross-Bulletin Resource Filtering (hides/flags resources held by other bulletins in active window)
  window.__agiparelBlockedResources = { OPERATOR: new Set(), MACHINE: new Set(), READER: new Set(), details: new Map() };

  async function refreshCrossBulletinHolds(doc) {
    const d = doc || {};
    const vf = String(d.valid_from || $('v69-clash-start')?.value || '').slice(0, 16);
    const vt = String(d.valid_to || $('v69-clash-end')?.value || '').slice(0, 16);
    const curID = String(d.id || $('v69-clash-bul')?.value || '').trim().toUpperCase();
    const stateObj = { OPERATOR: new Set(), MACHINE: new Set(), READER: new Set(), details: new Map() };
    if (!vf || !vt) {
      window.__agiparelBlockedResources = stateObj;
      return;
    }
    try {
      const qs = new URLSearchParams({ from: vf, to: vt });
      const res = await fetch('/api/v1/operation-bulletin/resource-schedule?' + qs.toString(), {
        credentials: 'same-origin',
        cache: 'no-store',
      });
      if (!res.ok) return;
      const data = await res.json();
      for (const r of (data.schedule || [])) {
        if (curID && String(r.bulletin_id || '').trim().toUpperCase() === curID) continue;
        if (r.block_level === 'NONE') continue;
        const rType = String(r.resource_type || '').toUpperCase();
        const rId = String(r.resource_id || '').trim().toUpperCase();
        if (stateObj[rType] && rId) {
          stateObj[rType].add(rId);
          stateObj.details.set(`${rType}:${rId}`, r);
        }
      }
    } catch {}
    window.__agiparelBlockedResources = stateObj;
    applyCrossBulletinFilters();
  }

  function applyCrossBulletinFilters() {
    const blk = window.__agiparelBlockedResources;
    if (!blk) return;

    // Filter Operator Allocation modal rows (#ob-oa-tbody)
    const oaBody = $('ob-oa-tbody');
    if (oaBody && blk.OPERATOR.size > 0) {
      oaBody.querySelectorAll('tr').forEach((tr) => {
        const cb = tr.querySelector('input[type="checkbox"]');
        const txt = (tr.textContent || '').toUpperCase();
        let matched = null;
        for (const id of blk.OPERATOR) {
          if (txt.includes(id)) { matched = id; break; }
        }
        if (matched) {
          if (cb && cb.checked) {
            tr.style.background = '#fef2f2';
            tr.title = `CLASH: ${matched} is held by another bulletin in this period`;
          } else {
            tr.style.display = 'none';
          }
        }
      });
    }

    // Filter Workstation / Machine Allocation modal rows (#ob-wa-tbody)
    const waBody = $('ob-wa-tbody');
    if (waBody && blk.MACHINE.size > 0) {
      waBody.querySelectorAll('tr').forEach((tr) => {
        const cb = tr.querySelector('input[type="checkbox"], input[type="radio"]');
        const txt = (tr.textContent || '').toUpperCase();
        let matched = null;
        for (const id of blk.MACHINE) {
          if (txt.includes(id)) { matched = id; break; }
        }
        if (matched) {
          if (cb && cb.checked) {
            tr.style.background = '#fef2f2';
            tr.title = `CLASH: ${matched} is held by another bulletin in this period`;
          } else {
            tr.style.display = 'none';
          }
        }
      });
    }

    // Filter Reader dropdown options in main OB table (#ob-ops-tbody)
    const opsBody = $('ob-ops-tbody');
    if (opsBody && blk.READER.size > 0) {
      opsBody.querySelectorAll('select').forEach((sel) => {
        for (const opt of sel.options) {
          const val = String(opt.value || '').trim().toUpperCase();
          if (val && blk.READER.has(val) && !opt.selected) {
            opt.hidden = true;
            opt.disabled = true;
          }
        }
      });
    }
  }

  // Re-apply filters whenever allocation modals or operations table re-render
  ['ob-oa-tbody', 'ob-wa-tbody', 'ob-ops-tbody'].forEach((id) => {
    const el = $(id);
    if (el) {
      new MutationObserver(() => applyCrossBulletinFilters()).observe(el, { childList: true });
    }
  });

  window.addEventListener('agiparel:ob-synced', (ev) => {
    void refreshCrossBulletinHolds(ev.detail || {});
  });

  // #5 Visual Day-by-Hour Line Calendar (06:00 to 22:00 hourly grid + Apply Next Free Slot)
  const calBtn = $('v69-cal-btn');
  if (calBtn) {
    calBtn.addEventListener('click', async () => {
      const out = $('v69-cal-out');
      out.innerHTML = '<span style="color:#64748b;">Loading day-by-hour line calendar…</span>';
      try {
        const res = await fetch('/api/v1/operation-bulletin/resource-schedule', { credentials: 'same-origin', cache: 'no-store' });
        if (!res.ok) {
          out.innerHTML = badge(await res.text(), 'err');
          return;
        }
        const data = await res.json();
        const rows = (data.schedule || []).filter((r) => r.block_level !== 'NONE');
        if (!rows.length) {
          out.innerHTML = '<span style="font-size:12px;color:#64748b;">No held or firm bulletin windows scheduled yet.</span>';
          return;
        }

        // Deduplicate by bulletin window to plot clean day-by-hour bars
        const byWin = new Map();
        let latestEnd = '';
        for (const r of rows) {
          const key = `${r.bulletin_id}|${r.valid_from}|${r.valid_to}`;
          if (!byWin.has(key)) {
            byWin.set(key, { ...r, resources: [] });
          }
          byWin.get(key).resources.push(`${r.resource_type}:${r.resource_id}`);
          if (r.valid_to > latestEnd) latestEnd = r.valid_to;
        }

        const hours = Array.from({ length: 16 }, (_, i) => i + 6); // 06:00 .. 21:00
        const dayMap = new Map();
        for (const w of byWin.values()) {
          const startDate = String(w.valid_from).slice(0, 10);
          const endDate = String(w.valid_to).slice(0, 10);
          const cur = new Date(startDate + 'T00:00:00Z');
          const end = new Date(endDate + 'T00:00:00Z');
          for (let step = 0; step < 31 && cur <= end; step++) {
            const dk = cur.toISOString().slice(0, 10);
            if (!dayMap.has(dk)) dayMap.set(dk, []);
            dayMap.get(dk).push(w);
            cur.setUTCDate(cur.getUTCDate() + 1);
          }
        }

        const sortedDays = [...dayMap.keys()].sort().slice(0, 14);
        const thHours = hours.map((h) => `<th style="padding:3px 2px;text-align:center;font-size:10px;border-left:1px solid #e2e8f0;">${String(h).padStart(2, '0')}</th>`).join('');
        const bodyRows = sortedDays.map((day) => {
          const wins = dayMap.get(day);
          const cells = hours.map((h) => {
            const slotStart = `${day}T${String(h).padStart(2, '0')}:00`;
            const slotEnd = `${day}T${String(h + 1).padStart(2, '0')}:00`;
            const hit = wins.find((w) => w.valid_from < slotEnd && w.valid_to > slotStart);
            if (!hit) return '<td style="border-left:1px solid #f1f5f9;height:20px;"></td>';
            const bg = hit.block_level === 'FIRM_BLOCK' ? '#ef4444' : '#f59e0b';
            const tip = `${hit.style_code} (${hit.po_number}) · ${hit.block_level} · ${hit.valid_from} to ${hit.valid_to} · ${hit.resources.slice(0, 4).join(', ')}`;
            return `<td style="background:${bg};border-left:1px solid #fff;height:20px;" title="${tip}"></td>`;
          }).join('');
          const [yy, mm, dd] = day.split('-');
          return `<tr><td style="padding:3px 6px;font-size:11px;font-weight:600;white-space:nowrap;border-bottom:1px solid #e2e8f0;">${dd}-${mm}-${yy}</td>${cells}</tr>`;
        }).join('');

        out.innerHTML = `
          <div style="display:flex;gap:10px;align-items:center;flex-wrap:wrap;margin-bottom:6px;font-size:12px;">
            <span><span style="display:inline-block;width:10px;height:10px;background:#ef4444;border-radius:2px;margin-right:4px;"></span>Firm Block</span>
            <span><span style="display:inline-block;width:10px;height:10px;background:#f59e0b;border-radius:2px;margin-right:4px;"></span>Provisional Hold</span>
            <span>Next Free Slot: <strong>${latestEnd}</strong></span>
            <button type="button" id="v69-apply-next-slot" class="ob-btn secondary" style="padding:2px 8px;font-size:11px;">Use Next Free Slot</button>
          </div>
          <div style="overflow-x:auto;border:1px solid #e2e8f0;border-radius:8px;">
            <table style="width:100%;border-collapse:collapse;table-layout:fixed;">
              <thead><tr style="background:#f8fafc;"><th style="width:84px;padding:4px 6px;font-size:11px;text-align:left;">Date</th>${thHours}</tr></thead>
              <tbody>${bodyRows}</tbody>
            </table>
          </div>`;

        const applySlot = $('v69-apply-next-slot');
        if (applySlot && latestEnd) {
          applySlot.addEventListener('click', () => {
            if ($('v69-start-dt')) $('v69-start-dt').value = latestEnd;
            if ($('v69-clash-start')) $('v69-clash-start').value = latestEnd;
            const mainVF = $('inp-valid-from');
            if (mainVF) {
              mainVF.value = latestEnd;
              mainVF.dispatchEvent(new Event('change', { bubbles: true }));
            }
          });
        }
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

  // #4 Approval Inbox (PM): review pending bulletins/changes with mandatory rejection comment
  async function loadApprovalInbox() {
    const out = $('v69-inbox-out');
    const cnt = $('v69-inbox-count');
    if (!out) return;
    out.innerHTML = '<span style="color:#64748b;">Loading pending approvals…</span>';
    try {
      const res = await fetch('/api/v1/operation-bulletin', { credentials: 'same-origin', cache: 'no-store' });
      if (!res.ok) {
        out.innerHTML = badge(await res.text(), 'err');
        return;
      }
      const data = await res.json();
      const all = data.bulletins || data.versions || [];
      const pending = all.filter((b) => {
        const st = String(b.status || '').toUpperCase();
        return st === 'SUBMITTED' || st === 'MANAGER_REVIEWED' || st === 'CHANGE_FOR_APPROVAL' || st === 'RETURNED';
      });
      if (cnt) cnt.textContent = `${pending.length} pending item(s)`;
      if (!pending.length) {
        out.innerHTML = '<span style="font-size:12px;color:#64748b;">No bulletins waiting for Production Manager approval.</span>';
        return;
      }
      out.innerHTML = pending.map((b) => `
        <div style="border:1px solid #e2e8f0;border-radius:8px;padding:8px 10px;margin-bottom:8px;background:#fff;font-size:12px;">
          <div style="display:flex;justify-content:space-between;align-items:center;gap:8px;flex-wrap:wrap;margin-bottom:6px;">
            <div><strong>${b.style_code || 'Style'}</strong> · PO ${b.po_number || '—'} · v${b.version_no || 1} ${badge(b.status, b.status === 'RETURNED' ? 'err' : 'warn')}</div>
            <div style="color:#475569;">${String(b.valid_from || '').slice(0, 16) || 'No start'} &rarr; ${String(b.valid_to || '').slice(0, 16) || 'No end'}</div>
          </div>
          <div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap;">
            <input type="text" data-inbox-comment="${b.id}" placeholder="PM comment (required on reject)…" style="flex:1;min-width:200px;padding:4px 8px;border:1px solid #cbd5e1;border-radius:6px;font-size:12px;">
            <button type="button" class="ob-btn primary" data-inbox-act="approve" data-inbox-id="${b.id}" data-inbox-style="${b.style_code || ''}" data-inbox-po="${b.po_number || ''}">Approve</button>
            <button type="button" class="ob-btn secondary" data-inbox-act="reject" data-inbox-id="${b.id}" data-inbox-style="${b.style_code || ''}" data-inbox-po="${b.po_number || ''}">Reject / Return</button>
          </div>
        </div>`).join('');

      out.querySelectorAll('[data-inbox-act]').forEach((btn) => {
        btn.addEventListener('click', async () => {
          const act = btn.getAttribute('data-inbox-act');
          const id = btn.getAttribute('data-inbox-id');
          const styleCode = btn.getAttribute('data-inbox-style');
          const poNum = btn.getAttribute('data-inbox-po');
          const commentEl = out.querySelector(`[data-inbox-comment="${id}"]`);
          const comment = (commentEl ? commentEl.value : '').trim();
          if (act === 'reject' && !comment) {
            alert('A rejection comment is required when returning a bulletin to the IE.');
            if (commentEl) commentEl.focus();
            return;
          }
          try {
            const fullRes = await fetch('/api/v1/operation-bulletin?id=' + encodeURIComponent(id), { credentials: 'same-origin' });
            const fullDoc = fullRes.ok ? await fullRes.json() : {};
            const doc = fullDoc.bulletin || fullDoc;
            const saveRes = await fetch('/api/v1/operation-bulletin', {
              method: 'POST',
              credentials: 'same-origin',
              headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify({
                id,
                style_code: doc.style_code || styleCode,
                po_number: doc.po_number || poNum,
                buyer: doc.buyer || '',
                shift_minutes: doc.shift_minutes || 480,
                target_efficiency_pct: doc.target_efficiency_pct || 100,
                planned_target_per_day: doc.planned_target_per_day || 0,
                valid_from: doc.valid_from || '',
                valid_to: doc.valid_to || '',
                order_qty: doc.order_qty || 0,
                operations: doc.operations || [],
                action: act,
                review_comment: comment,
              }),
            });
            if (!saveRes.ok) {
              alert(await saveRes.text());
              return;
            }
            await loadApprovalInbox();
          } catch (err) {
            alert('Network error: ' + err.message);
          }
        });
      });
    } catch (err) {
      out.innerHTML = badge('Network error: ' + err.message, 'err');
    }
  }

  const inboxRefreshBtn = $('v69-inbox-refresh');
  if (inboxRefreshBtn) inboxRefreshBtn.addEventListener('click', loadApprovalInbox);
  const inboxTabBtn = drawer.querySelector('[data-v69-tab="inbox"]');
  if (inboxTabBtn) inboxTabBtn.addEventListener('click', loadApprovalInbox);

  // Batch 6A: IE Configurable Settings (persisted in localStorage)
  const IE_SETTINGS_KEY = 'agiparel:ob:ie-settings:v1';
  function loadIESettings() {
    const def = { secondOpPct: 90, thirdOpPct: 80, greenMinPct: 100, amberMinPct: 90, defaultEffPct: 80 };
    try {
      const raw = JSON.parse(window.localStorage.getItem(IE_SETTINGS_KEY) || '{}');
      return {
        secondOpPct: Number(raw.secondOpPct) > 0 ? Number(raw.secondOpPct) : def.secondOpPct,
        thirdOpPct: Number(raw.thirdOpPct) > 0 ? Number(raw.thirdOpPct) : def.thirdOpPct,
        greenMinPct: Number(raw.greenMinPct) > 0 ? Number(raw.greenMinPct) : def.greenMinPct,
        amberMinPct: Number(raw.amberMinPct) > 0 ? Number(raw.amberMinPct) : def.amberMinPct,
        defaultEffPct: Number(raw.defaultEffPct) > 0 ? Number(raw.defaultEffPct) : def.defaultEffPct,
      };
    } catch {
      return def;
    }
  }
  window.__agiparelIESettings = loadIESettings();
  if ($('v69-set-op2')) $('v69-set-op2').value = window.__agiparelIESettings.secondOpPct;
  if ($('v69-set-op3')) $('v69-set-op3').value = window.__agiparelIESettings.thirdOpPct;
  if ($('v69-set-green')) $('v69-set-green').value = window.__agiparelIESettings.greenMinPct;
  if ($('v69-set-amber')) $('v69-set-amber').value = window.__agiparelIESettings.amberMinPct;
  if ($('v69-set-defeff')) $('v69-set-defeff').value = window.__agiparelIESettings.defaultEffPct;

  const setSaveBtn = $('v69-set-save');
  if (setSaveBtn) {
    setSaveBtn.addEventListener('click', () => {
      const next = {
        secondOpPct: Number($('v69-set-op2')?.value) || 90,
        thirdOpPct: Number($('v69-set-op3')?.value) || 80,
        greenMinPct: Number($('v69-set-green')?.value) || 100,
        amberMinPct: Number($('v69-set-amber')?.value) || 90,
        defaultEffPct: Number($('v69-set-defeff')?.value) || 80,
      };
      window.__agiparelIESettings = next;
      try { window.localStorage.setItem(IE_SETTINGS_KEY, JSON.stringify(next)); } catch {}
      if (typeof window.__agiparelOBRender === 'function') window.__agiparelOBRender();
      if ($('v69-set-status')) $('v69-set-status').textContent = 'Saved & recalculated OB table.';
    });
  }

  // Batch 6B: Submit Gap-Reason Gate (PRD p. 5)
  const mgrBtn = $('btn-mgr-review');
  if (mgrBtn) {
    mgrBtn.addEventListener('click', (ev) => {
      const doc = window.__agiparelOBDoc;
      if (!doc || !Array.isArray(doc.operations) || !doc.operations.length) return;
      const cfg = window.__agiparelIESettings || { greenMinPct: 100 };
      const gaps = [];
      for (const op of doc.operations) {
        const reasons = [];
        if (typeof op.balance_pct === 'number' && op.balance_pct < cfg.greenMinPct) {
          reasons.push(`balance ${op.balance_pct.toFixed(1)}% < ${cfg.greenMinPct}%`);
        }
        if (!op.machine_id && !op.workstation_id) reasons.push('no machine');
        if (op.operator_id && !op.reader_id) reasons.push('operator missing reader');
        if (reasons.length && !op.gap_reason) {
          gaps.push({ op, summary: `${op.operation_id || op.description}: ${reasons.join(', ')}` });
        }
      }
      if (!gaps.length) return;
      const preview = gaps.slice(0, 6).map((g) => '• ' + g.summary).join('\n');
      const more = gaps.length > 6 ? `\n…and ${gaps.length - 6} more` : '';
      const reason = window.prompt(
        `Submit Warning (${gaps.length} operation gap(s) detected):\n${preview}${more}\n\nEnter a Gap Reason to record on these rows for the Production Manager (Cancel to fix first):`
      );
      if (reason === null || !reason.trim()) {
        ev.preventDefault();
        ev.stopImmediatePropagation();
        return;
      }
      for (const g of gaps) {
        g.op.gap_reason = reason.trim();
      }
      if (typeof window.__agiparelOBRender === 'function') window.__agiparelOBRender();
    }, true);
  }

  // Batch 8: Export active Operation Bulletin as Excel (.xlsx)
  const xlsxBtn = $('btn-export-xlsx');
  if (xlsxBtn) {
    xlsxBtn.addEventListener('click', () => {
      const doc = window.__agiparelOBDoc || {};
      const id = String(doc.id || $('v69-clash-bul')?.value || '').trim();
      if (!id) {
        alert('Save the Operation Bulletin first before exporting to Excel (.xlsx).');
        return;
      }
      window.location.href = '/api/v1/operation-bulletin/export-xlsx?id=' + encodeURIComponent(id);
    });
  }

  // Batch 9: Multi-Line Sub-Plan Splitter & PostgreSQL v69-meta persistence
  let v69LinePlans = [];

  function renderLinePlans() {
    const listEl = $('v69-line-plans-list');
    const totEl = $('v69-line-plans-totals');
    if (!listEl || !totEl) return;
    if (!v69LinePlans.length) {
      listEl.innerHTML = '<span style="font-size:11px;color:#64748b;">Single-line mode. Click "+ Add Line" to split cut quantity across multiple lines.</span>';
      totEl.textContent = '';
      return;
    }
    listEl.innerHTML = v69LinePlans.map((lp, idx) => `
      <div style="display:grid;grid-template-columns:110px 110px 110px 160px auto;gap:6px;align-items:center;font-size:12px;">
        <input type="text" data-lp-field="line_id" data-lp-idx="${idx}" value="${lp.line_id || ''}" placeholder="LINE-01" style="padding:3px 6px;">
        <input type="number" data-lp-field="planned_cut_qty" data-lp-idx="${idx}" value="${lp.planned_cut_qty || 0}" placeholder="Cut Qty" style="padding:3px 6px;">
        <input type="number" data-lp-field="target_per_day" data-lp-idx="${idx}" value="${lp.target_per_day || 1200}" placeholder="Target/Day" style="padding:3px 6px;">
        <input type="datetime-local" data-lp-field="start_dt" data-lp-idx="${idx}" value="${lp.start_dt || ''}" style="padding:3px 6px;">
        <button type="button" class="ob-btn secondary" data-lp-del="${idx}" style="padding:2px 6px;font-size:11px;">Remove</button>
      </div>`).join('');

    listEl.querySelectorAll('[data-lp-field]').forEach((inp) => {
      inp.addEventListener('change', () => {
        const i = Number(inp.getAttribute('data-lp-idx'));
        const f = inp.getAttribute('data-lp-field');
        if (!v69LinePlans[i]) return;
        v69LinePlans[i][f] = (f === 'planned_cut_qty' || f === 'target_per_day') ? (Number(inp.value) || 0) : inp.value.trim();
        renderLinePlans();
      });
    });
    listEl.querySelectorAll('[data-lp-del]').forEach((btn) => {
      btn.addEventListener('click', () => {
        v69LinePlans.splice(Number(btn.getAttribute('data-lp-del')), 1);
        renderLinePlans();
      });
    });

    const totalCut = v69LinePlans.reduce((a, x) => a + (Number(x.planned_cut_qty) || 0), 0);
    const totalDay = v69LinePlans.reduce((a, x) => a + (Number(x.target_per_day) || 0), 0);
    totEl.innerHTML = `<strong>Roll-up Totals:</strong> ${v69LinePlans.length} line(s) · Total Split Cut Qty: <strong>${totalCut.toLocaleString()} pcs</strong> · Combined Target/Day: <strong>${totalDay.toLocaleString()} pcs/day</strong>`;
  }

  const addLpBtn = $('v69-add-line-plan');
  if (addLpBtn) {
    addLpBtn.addEventListener('click', () => {
      const nextNum = v69LinePlans.length + 1;
      const defaultCut = Math.ceil((Number($('v69-order-qty')?.value) || 0) * (1 + (Number($('v69-cut-allow')?.value) || 0) / 100));
      v69LinePlans.push({
        line_id: `LINE-0${nextNum}`,
        planned_cut_qty: v69LinePlans.length === 0 ? defaultCut : 0,
        target_per_day: Number($('v69-target-day')?.value) || 1200,
        start_dt: $('v69-start-dt')?.value || '',
      });
      renderLinePlans();
    });
  }

  const saveMetaBtn = $('v69-save-meta');
  if (saveMetaBtn) {
    saveMetaBtn.addEventListener('click', async () => {
      const doc = window.__agiparelOBDoc || {};
      const id = String(doc.id || $('v69-clash-bul')?.value || '').trim();
      if (!id) {
        alert('Save the Operation Bulletin first before saving Calendar & Line Plans.');
        return;
      }
      const calPlan = {
        line_id: $('v69-line-id')?.value || 'LINE-01',
        order_qty: Number($('v69-order-qty')?.value) || 0,
        cutting_allowance_pct: Number($('v69-cut-allow')?.value) || 0,
        target_per_day: Number($('v69-target-day')?.value) || 0,
        startup_hours: Number($('v69-startup-hrs')?.value) || 0,
        shift_start: $('v69-shift-start')?.value || '09:00',
        shift_end: $('v69-shift-end')?.value || '17:30',
        start_dt: $('v69-start-dt')?.value || '',
      };
      try {
        const res = await fetch('/api/v1/operation-bulletin/v69-meta', {
          method: 'POST',
          credentials: 'same-origin',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ bulletin_id: id, calendar_plan: calPlan, line_plans: v69LinePlans }),
        });
        if (!res.ok) {
          alert(await res.text());
          return;
        }
        if ($('v69-plan-out')) {
          $('v69-plan-out').innerHTML = badge('Calendar & Multi-Line Plans saved to PostgreSQL.', 'ok');
        }
      } catch (err) {
        alert('Network error: ' + err.message);
      }
    });
  }

  window.addEventListener('agiparel:ob-synced', async (ev) => {
    const d = ev.detail || {};
    const id = String(d.id || '').trim();
    const banner = $('v69-pm-comment-banner');
    if (banner) { banner.hidden = true; banner.textContent = ''; }
    if (!id) return;
    try {
      const res = await fetch('/api/v1/operation-bulletin/v69-meta?bulletin_id=' + encodeURIComponent(id), {
        credentials: 'same-origin',
        cache: 'no-store',
      });
      if (!res.ok) return;
      const meta = await res.json();
      if (meta.review_comment && banner) {
        banner.hidden = false;
        banner.innerHTML = `<strong>Production Manager Comment:</strong> ${meta.review_comment}`;
      }
      const cp = meta.calendar_plan || {};
      if (cp.line_id && $('v69-line-id')) $('v69-line-id').value = cp.line_id;
      if (cp.cutting_allowance_pct != null && $('v69-cut-allow')) $('v69-cut-allow').value = cp.cutting_allowance_pct;
      if (cp.startup_hours != null && $('v69-startup-hrs')) $('v69-startup-hrs').value = cp.startup_hours;
      if (cp.shift_start && $('v69-shift-start')) $('v69-shift-start').value = cp.shift_start;
      if (cp.shift_end && $('v69-shift-end')) $('v69-shift-end').value = cp.shift_end;
      if (Array.isArray(meta.line_plans)) {
        v69LinePlans = meta.line_plans;
        renderLinePlans();
      }
    } catch {}
  });
})();
