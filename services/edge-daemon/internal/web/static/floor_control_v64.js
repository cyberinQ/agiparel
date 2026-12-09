// Author: Sunil Jain, CyberinQ LLC
// Blocks B, C & D Frontend Controller (v64):
// Morning Roll-Call Attendance, Dynamic 5-Level Situational Target Engine
// (Line/Day, Line/Hr, Hourly Shift Curve, Machine/Op Target, Worker Target),
// Live Machine Health & Breakdown Cascade, and Real-Time Plan-Tweak Recommendations.
(() => {
  'use strict';
  const $ = id => document.getElementById(id);
  const esc = s => String(s ?? '').replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
  const todayISO = () => new Date().toISOString().slice(0, 10);

  if (!$('fc-v64-root')) return;

  function setStatus(msg, isErr) {
    const el = $('fc-status-msg');
    if (!el) return;
    el.textContent = msg;
    el.style.color = isErr ? '#b91c1c' : '#0f766e';
  }

  // Tab switching
  document.querySelectorAll('.fc-tab-btn').forEach(btn => {
    btn.addEventListener('click', () => {
      document.querySelectorAll('.fc-tab-btn').forEach(b => b.classList.remove('active'));
      document.querySelectorAll('.fc-tab-pane').forEach(p => { p.hidden = true; });
      btn.classList.add('active');
      const pane = $(btn.dataset.fcTab);
      if (pane) pane.hidden = false;
    });
  });

  if ($('fc-shift-date') && !$('fc-shift-date').value) $('fc-shift-date').value = todayISO();

  // ---------------- TAB 1: MORNING ROLL-CALL ATTENDANCE ----------------
  async function loadAttendance() {
    const dt = $('fc-shift-date')?.value || todayISO();
    try {
      const res = await fetch('/api/v1/floor/attendance?shift_date=' + encodeURIComponent(dt), { credentials: 'same-origin', cache: 'no-store' });
      if (!res.ok) return;
      const data = await res.json();
      const c = data.counts || {};
      if ($('fc-att-summary')) {
        $('fc-att-summary').textContent = `Operators: ${c.total || 0} · Present: ${c.present || 0} · Late: ${c.late || 0} · Absent: ${c.absent || 0} · On Leave: ${c.on_leave || 0} · Unmarked: ${c.unmarked || 0}`;
      }
      const tb = $('fc-att-body');
      if (!tb) return;
      const rows = data.workers || [];
      if (!rows.length) {
        tb.innerHTML = '<tr><td colspan="6" style="color:#64748b;">No operators listed yet. Add operators above or upload your operator list in Module 01.</td></tr>';
        return;
      }
      tb.innerHTML = rows.map(w => {
        const st = w.status || 'UNMARKED';
        const eff = Number(w.historical_eff_pct || 100);
        const effCol = eff >= 85 ? '#15803d' : eff >= 70 ? '#b45309' : '#b91c1c';
        const pillBg = st === 'PRESENT' ? '#dcfce7;color:#166534' : st === 'LATE' ? '#fef3c7;color:#92400e' : st === 'ABSENT' ? '#fee2e2;color:#991b1b' : '#f1f5f9;color:#475569';
        return `<tr>
          <td><strong>${esc(w.employee_code)}</strong> · ${esc(w.name)}</td>
          <td>${esc(w.primary_skill)}${w.secondary_skill ? ' / ' + esc(w.secondary_skill) : ''}</td>
          <td style="font-weight:800;color:${effCol};" title="New operators start at 100% and adjust as stitched pieces are logged">${eff.toFixed(0)}%</td>
          <td>${esc(w.assigned_line_id || 'LINE-01')}</td>
          <td><span style="padding:3px 8px;border-radius:999px;font-size:11px;font-weight:700;background:${pillBg};">${esc(st)}</span></td>
          <td style="white-space:nowrap;">
            <button type="button" class="secondary fc-att-set" data-wid="${esc(w.worker_id)}" data-st="PRESENT" style="padding:4px 7px;font-size:11px;">Present</button>
            <button type="button" class="secondary fc-att-set" data-wid="${esc(w.worker_id)}" data-st="LATE" style="padding:4px 7px;font-size:11px;">Late</button>
            <button type="button" class="secondary fc-att-set" data-wid="${esc(w.worker_id)}" data-st="ABSENT" style="padding:4px 7px;font-size:11px;color:#b91c1c;">Absent</button>
            <button type="button" class="secondary fc-log-eff" data-wid="${esc(w.worker_id)}" data-code="${esc(w.employee_code)}" data-name="${esc(w.name)}" data-mc="${esc(w.primary_skill)}" style="padding:4px 7px;font-size:11px;color:#0f766e;" title="Log stitched pieces to update this operator's historical efficiency">Log Output</button>
          </td>
        </tr>`;
      }).join('');
      tb.querySelectorAll('.fc-log-eff').forEach(btn => {
        btn.addEventListener('click', async () => {
          const pcs = Number(window.prompt(`Pieces stitched by ${btn.dataset.name} today:`, '420'));
          if (!Number.isFinite(pcs) || pcs < 0) return;
          const sam = Number(window.prompt(`Operation SAM (minutes/pc):`, '0.85'));
          if (!Number.isFinite(sam) || sam <= 0) return;
          const mins = Number(window.prompt(`Minutes worked:`, '480')) || 480;
          const r = await fetch('/api/v1/operators/efficiency', {
            method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({
              worker_id: btn.dataset.wid,
              employee_code: btn.dataset.code,
              operator_name: btn.dataset.name,
              machine_type: btn.dataset.mc,
              shift_date: dt,
              sam_minutes: sam,
              pieces_completed: Math.round(pcs),
              minutes_worked: mins,
              source: 'SUPERVISOR_ENTRY'
            })
          });
          if (r.ok) {
            const out = await r.json();
            setStatus(`${btn.dataset.name}: today ${out.shift_eff_pct}% → updated historical efficiency ${out.accumulated_eff_pct}%.`);
            void loadAttendance();
          }
        });
      });
      tb.querySelectorAll('.fc-att-set').forEach(btn => {
        btn.addEventListener('click', async () => {
          const r = await fetch('/api/v1/floor/attendance', {
            method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({
              action: 'record',
              shift_date: dt,
              entries: [{ worker_id: btn.dataset.wid, status: btn.dataset.st, assigned_line_id: $('fc-line-id')?.value || 'LINE-01' }]
            })
          });
          if (r.ok) {
            setStatus(`Updated attendance for ${btn.dataset.wid} → ${btn.dataset.st}.`);
            void loadAttendance();
            void loadRecommendations();
          }
        });
      });
    } catch {}
  }

  $('fc-btn-mark-all-present')?.addEventListener('click', async () => {
    const dt = $('fc-shift-date')?.value || todayISO();
    const res = await fetch('/api/v1/floor/attendance', {
      method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ action: 'mark_all_present', shift_date: dt, line_id: $('fc-line-id')?.value || 'LINE-01' })
    });
    if (res.ok) {
      const out = await res.json();
      setStatus(`Marked ${out.updated || 0} worker(s) PRESENT for ${dt}. Now flip any absentees/late arrivals.`);
      void loadAttendance();
    }
  });

  $('fc-btn-add-worker')?.addEventListener('click', async () => {
    const name = ($('fc-new-w-name')?.value || '').trim();
    if (!name) { setStatus('Enter operator name first.', true); return; }
    const res = await fetch('/api/v1/floor/attendance', {
      method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        action: 'add_worker',
        shift_date: $('fc-shift-date')?.value || todayISO(),
        worker: {
          name,
          employee_code: ($('fc-new-w-code')?.value || '').trim(),
          primary_skill: $('fc-new-w-skill')?.value || 'SNLS',
          secondary_skill: ($('fc-new-w-skill2')?.value || '').trim(),
          skill_grade: 'B',
          line_id: $('fc-line-id')?.value || 'LINE-01',
          mark_present: true
        }
      })
    });
    if (res.ok) {
      if ($('fc-new-w-name')) $('fc-new-w-name').value = '';
      if ($('fc-new-w-code')) $('fc-new-w-code').value = '';
      setStatus(`Added worker ${name} and marked PRESENT.`);
      void loadAttendance();
    } else {
      setStatus('Failed to add worker: ' + await res.text(), true);
    }
  });

  // ---------------- TAB 2: 5-LEVEL SITUATIONAL DAILY TARGET ENGINE ----------------
  function renderPlan(plan) {
    if (!plan) return;
    if ($('fc-kpi-ie')) $('fc-kpi-ie').textContent = `${Number(plan.ie_line_target_day || 0).toLocaleString()} pcs/day`;
    if ($('fc-kpi-sit')) $('fc-kpi-sit').textContent = `${Number(plan.situational_line_target_day || 0).toLocaleString()} pcs/day (${Number(plan.attainment_vs_ie_pct || 0).toFixed(1)}%)`;
    if ($('fc-kpi-hr')) $('fc-kpi-hr').textContent = `${Number(plan.situational_line_target_hour || 0).toFixed(1)} pcs/hr`;
    if ($('fc-kpi-bn')) $('fc-kpi-bn').textContent = `${plan.bottleneck_op_code || '—'} (${Number(plan.bottleneck_sam || 0).toFixed(2)}m)`;

    const hHost = $('fc-hourly-strip');
    if (hHost) {
      hHost.innerHTML = (plan.hourly_targets || []).map(h =>
        `<div style="padding:8px 10px;border:1px solid #cbd5e1;border-radius:8px;background:#f8fafc;min-width:92px;">
          <div style="font-size:11px;font-weight:700;color:#475569;">${esc(h.label)}</div>
          <div style="font-size:17px;font-weight:800;color:#0f172a;">${h.target_pcs} <span style="font-size:11px;font-weight:600;color:#64748b;">pcs</span></div>
          <div style="font-size:10px;color:#64748b;">Cum: ${h.cumulative_pcs}</div>
        </div>`
      ).join('');
    }

    const tb = $('fc-station-body');
    if (tb) {
      const sts = plan.station_worker_targets || [];
      tb.innerHTML = sts.map(s => {
        const flags = [];
        if (s.is_bottleneck) flags.push('<span style="background:#fee2e2;color:#991b1b;padding:2px 6px;border-radius:999px;font-size:10px;font-weight:700;">BOTTLENECK</span>');
        if (s.is_clubbed) flags.push('<span style="background:#fef3c7;color:#92400e;padding:2px 6px;border-radius:999px;font-size:10px;font-weight:700;">CLUBBED</span>');
        if (s.machine_status === 'BREAKDOWN') flags.push('<span style="background:#dc2626;color:#fff;padding:2px 6px;border-radius:999px;font-size:10px;font-weight:700;">MC DOWN</span>');
        return `<tr${s.is_bottleneck ? ' style="background:#fff7ed;"' : ''}>
          <td><small style="color:#64748b;">${esc(s.section)}</small><br><strong>${esc(s.operation_code)}</strong> · ${esc(s.operation_desc)}</td>
          <td>${esc(s.machine_type)}<br><small style="color:#64748b;">${esc(s.machine_id)} (${esc(s.machine_status)})</small></td>
          <td><strong>${esc(s.operator_name)}</strong><br><small style="color:#64748b;">${esc(s.attendance_status)} · ${s.proficiency_pct}% eff.</small></td>
          <td><strong>${s.machine_target_hr}/hr</strong> · ${s.machine_target_day}/day</td>
          <td><strong>${s.worker_target_hr}/hr</strong> · ${s.worker_target_day}/day</td>
          <td><strong>${Number(s.load_pct || 0).toFixed(0)}%</strong> ${flags.join(' ')}${s.alert_note ? `<div style="font-size:11px;color:#b45309;margin-top:2px;">⚠ ${esc(s.alert_note)}</div>` : ''}${s.suggested_fix ? `<div style="font-size:11px;color:#0f766e;margin-top:2px;"><strong>Suggested fix:</strong> ${esc(s.suggested_fix)}</div>` : ''}</td>
        </tr>`;
      }).join('');
    }
  }

  async function loadDailyPlans() {
    const dt = $('fc-shift-date')?.value || todayISO();
    try {
      const res = await fetch('/api/v1/floor/daily-plan?shift_date=' + encodeURIComponent(dt), { credentials: 'same-origin', cache: 'no-store' });
      if (!res.ok) return;
      const data = await res.json();
      const sel = $('fc-ob-select');
      if (sel) {
        const prev = sel.value;
        sel.replaceChildren();
        const obs = data.bulletins || [];
        if (!obs.length) {
          sel.innerHTML = '<option value="">No saved Operation Bulletins yet</option>';
        } else {
          obs.forEach(b => {
            const opt = document.createElement('option');
            opt.value = b.id;
            opt.textContent = `${b.style_code} · PO ${b.po_number || 'Draft'} (v${b.version_no} · ${b.status})`;
            sel.appendChild(opt);
          });
          if (prev && obs.some(x => x.id === prev)) sel.value = prev;
        }
      }
      if ((data.plans || []).length) renderPlan(data.plans[0]);
    } catch {}
  }

  async function runDailyPlan(deploy) {
    const obId = $('fc-ob-select')?.value || '';
    if (!obId) { setStatus('Select an Operation Bulletin first.', true); return; }
    const res = await fetch('/api/v1/floor/daily-plan', {
      method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        shift_date: $('fc-shift-date')?.value || todayISO(),
        line_id: $('fc-line-id')?.value || 'LINE-01',
        ob_id: obId,
        shift_minutes: Number($('fc-shift-min')?.value) || 480,
        target_efficiency_pct: Number($('fc-eff-pct')?.value) || 70,
        manager_target_day: Number($('fc-mgr-target-day')?.value) || 0,
        deploy: Boolean(deploy)
      })
    });
    if (!res.ok) { setStatus('Daily plan failed: ' + await res.text(), true); return; }
    const out = await res.json();
    renderPlan(out.plan);
    setStatus(deploy
      ? `✓ Deployed 5-level targets to Floor (${out.deployed_floor_rows} stations) & 3-Layer DPP! Line target: ${out.plan.situational_line_target_day}/day (${out.plan.situational_line_target_hour}/hr).`
      : `Computed morning situational preview: ${out.plan.situational_line_target_day}/day vs IE ${out.plan.ie_line_target_day}/day (${out.plan.attainment_vs_ie_pct}%).`);
    if (out.tweaks_generated > 0) void loadRecommendations();
  }

  $('fc-btn-compute-plan')?.addEventListener('click', () => void runDailyPlan(false));
  $('fc-btn-deploy-plan')?.addEventListener('click', () => void runDailyPlan(true));

  // ---------------- TAB 3: LIVE MACHINE BREAKDOWN CASCADE ----------------
  async function loadMachines() {
    try {
      const res = await fetch('/api/v1/floor/machines/status', { credentials: 'same-origin', cache: 'no-store' });
      if (!res.ok) return;
      const data = await res.json();
      const c = data.counts || {};
      if ($('fc-mc-summary')) {
        $('fc-mc-summary').textContent = `Machines: ${c.total || 0} · Active: ${c.active || 0} · Idle: ${c.idle || 0} · Breakdown: ${c.breakdown || 0} · Maintenance: ${c.maintenance || 0}`;
      }
      const tb = $('fc-mc-body');
      if (!tb) return;
      const list = data.machines || [];
      if (!list.length) {
        tb.innerHTML = '<tr><td colspan="5" style="color:#64748b;">No machines in roster yet. Add a machine below or import Machine Roster in Module 01.</td></tr>';
        return;
      }
      tb.innerHTML = list.map(m => {
        const bg = m.status === 'BREAKDOWN' ? '#fee2e2;color:#991b1b' : m.status === 'MAINTENANCE' ? '#fef3c7;color:#92400e' : '#dcfce7;color:#166534';
        return `<tr>
          <td><strong>${esc(m.id)}</strong> · ${esc(m.name)}</td>
          <td>${esc(m.canonical_class)}</td>
          <td>${esc(m.line_id)} / ${esc(m.station_id)}</td>
          <td><span style="padding:3px 8px;border-radius:999px;font-size:11px;font-weight:700;background:${bg};">${esc(m.status)}</span></td>
          <td style="white-space:nowrap;">
            ${m.status !== 'BREAKDOWN'
              ? `<button type="button" class="danger fc-mc-act" data-mid="${esc(m.id)}" data-st="BREAKDOWN" style="padding:4px 8px;font-size:11px;">Report Breakdown</button>`
              : `<button type="button" class="green fc-mc-act" data-mid="${esc(m.id)}" data-st="ACTIVE" style="padding:4px 8px;font-size:11px;">Mark Repaired (ACTIVE)</button>`}
            ${m.status === 'ACTIVE'
              ? ` <button type="button" class="secondary fc-mc-act" data-mid="${esc(m.id)}" data-st="MAINTENANCE" style="padding:4px 8px;font-size:11px;">Maint.</button>`
              : ''}
          </td>
        </tr>`;
      }).join('');
      tb.querySelectorAll('.fc-mc-act').forEach(btn => {
        btn.addEventListener('click', async () => {
          const newSt = btn.dataset.st;
          let notes = '';
          let fault = newSt === 'ACTIVE' ? 'REPAIRED' : 'MOTOR_SERVO';
          let estMin = newSt === 'BREAKDOWN' ? 90 : 0;
          if (newSt === 'BREAKDOWN') {
            notes = window.prompt(`Breakdown notes for ${btn.dataset.mid} (e.g. needle bar jammed / servo fault):`, 'Needle bar / feed dog fault') || 'Reported breakdown';
          }
          const r = await fetch('/api/v1/floor/machines/status', {
            method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ machine_id: btn.dataset.mid, new_status: newSt, fault_category: fault, est_repair_minutes: estMin, notes })
          });
          if (r.ok) {
            const out = await r.json();
            setStatus(`Machine ${btn.dataset.mid} → ${newSt}. Affected POs: ${(out.affected_pos || []).join(', ') || 'None'}. ${out.generated_tweaks ? out.generated_tweaks + ' recovery Plan Tweak(s) generated!' : ''}`);
            void loadMachines();
            void loadRecommendations();
          }
        });
      });
    } catch {}
  }

  $('fc-btn-add-mc')?.addEventListener('click', async () => {
    const res = await fetch('/api/v1/floor/machines/status', {
      method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        action: 'add_machine',
        machine_id: ($('fc-new-mc-id')?.value || '').trim(),
        name: ($('fc-new-mc-name')?.value || '').trim(),
        canonical_class: $('fc-new-mc-cls')?.value || 'SINGLE_NEEDLE_LOCKSTITCH',
        line_id: $('fc-line-id')?.value || 'LINE-01',
        station_id: 'ST-NEW',
        rated_capacity_uph: 100
      })
    });
    if (res.ok) {
      if ($('fc-new-mc-id')) $('fc-new-mc-id').value = '';
      if ($('fc-new-mc-name')) $('fc-new-mc-name').value = '';
      setStatus('Machine added to live roster.');
      void loadMachines();
    }
  });

  // ---------------- TAB 4: REAL-TIME OPTIMIZATION & PLAN TWEAKS ----------------
  async function loadRecommendations(forceScan) {
    try {
      const url = forceScan ? '/api/v1/recommendations/generate' : '/api/v1/recommendations';
      const res = await fetch(url, { method: forceScan ? 'POST' : 'GET', credentials: 'same-origin', cache: 'no-store' });
      if (!res.ok) return;
      const data = await res.json();
      const recs = data.recommendations || [];
      const host = $('fc-tweaks-body');
      if (!host) return;
      if (!recs.length) {
        host.innerHTML = '<tr><td colspan="5" style="color:#64748b;">No active disruptions or optimization tweaks pending. Plant running clean!</td></tr>';
        return;
      }
      host.innerHTML = recs.map(r => {
        const profCls = r.profit_delta_usd >= 0 ? '#15803d' : '#b91c1c';
        const hapCls = r.worker_happiness_delta >= 0 ? '#15803d' : '#b45309';
        const actions = r.status === 'PROPOSED'
          ? `<button type="button" class="green fc-tweak-dec" data-id="${esc(r.id)}" data-act="APPROVE_DEPLOY" style="padding:5px 9px;font-size:11px;">✓ Approve &amp; Deploy</button>
             <button type="button" class="secondary fc-tweak-dec" data-id="${esc(r.id)}" data-act="DISMISS" style="padding:5px 8px;font-size:11px;">Dismiss</button>`
          : `<span style="font-size:11px;font-weight:700;color:${r.status === 'APPROVED_DEPLOYED' ? '#15803d' : '#64748b'};">${esc(r.status)}${r.decided_by ? ' by ' + esc(r.decided_by) : ''}</span>`;
        return `<tr>
          <td><span class="chip">${esc(r.trigger_type)}</span><br><small style="color:#64748b;">${esc(r.line_id || 'PLANT')} · ${esc(r.po_number || r.style_code || '')}</small></td>
          <td><strong>${esc(r.title)}</strong><div style="font-size:12px;color:#475569;margin-top:2px;">${esc(r.summary)}</div><div style="font-size:11px;color:#64748b;margin-top:2px;"><em>${esc(r.rationale)}</em></div></td>
          <td style="white-space:nowrap;font-size:12px;">
            <strong style="color:${profCls};">Profit: ${r.profit_delta_usd >= 0 ? '+' : ''}$${Number(r.profit_delta_usd || 0).toFixed(0)}</strong><br>
            Eff: <strong>${r.efficiency_delta_pct >= 0 ? '+' : ''}${Number(r.efficiency_delta_pct || 0).toFixed(1)}%</strong><br>
            Ship: <strong>${r.delivery_days_delta >= 0 ? '+' : ''}${Number(r.delivery_days_delta || 0).toFixed(1)}d</strong>
          </td>
          <td style="font-weight:700;color:${hapCls};">${r.worker_happiness_delta >= 0 ? '+' : ''}${r.worker_happiness_delta}</td>
          <td style="white-space:nowrap;">${actions}</td>
        </tr>`;
      }).join('');
      host.querySelectorAll('.fc-tweak-dec').forEach(btn => {
        btn.addEventListener('click', async () => {
          const r = await fetch('/api/v1/recommendations/decide', {
            method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ id: btn.dataset.id, action: btn.dataset.act, decision_note: 'Approved from Floor Command Center' })
          });
          if (r.ok) {
            const out = await r.json();
            const msg = out.deployed_result?.message || `Plan tweak ${out.status}.`;
            setStatus('✓ ' + msg);
            void loadRecommendations(false);
            void loadMachines();
            void loadDailyPlans();
          } else {
            setStatus('Decision failed: ' + await r.text(), true);
          }
        });
      });
    } catch {}
  }

  $('fc-btn-scan-tweaks')?.addEventListener('click', () => void loadRecommendations(true));
  $('fc-shift-date')?.addEventListener('change', () => { void loadAttendance(); void loadDailyPlans(); });

  void loadAttendance();
  void loadDailyPlans();
  void loadMachines();
  void loadRecommendations(false);
})();
