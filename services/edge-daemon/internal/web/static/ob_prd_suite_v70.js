// Author: Sunil Jain, CyberinQ LLC
// Complete Phase 1 Operation Bulletin PRD Suite (v70)
(() => {
  'use strict';

  const $ = (id) => document.getElementById(id);
  let i18nDict = {};
  let sessionState = { user_id: 'IE-01', roles: ['IE'], factory_id: 'FAC-01', allowed_factory_ids: ['FAC-01'] };
  let liveTimer = null;

  function t(key, fallback) {
    return (i18nDict && i18nDict[key]) || fallback || key;
  }

  function esc(val) {
    return String(val == null ? '' : val)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;');
  }

  function fmtDDMMYYYY24(isoStr) {
    if (!isoStr) return '';
    const d = new Date(isoStr);
    if (Number.isNaN(d.getTime())) return String(isoStr);
    const dd = String(d.getUTCDate()).padStart(2, '0');
    const mm = String(d.getUTCMonth() + 1).padStart(2, '0');
    const yyyy = d.getUTCFullYear();
    const hh = String(d.getUTCHours()).padStart(2, '0');
    const min = String(d.getUTCMinutes()).padStart(2, '0');
    return `${dd}-${mm}-${yyyy} ${hh}:${min}`;
  }

  function pill(text, tone) {
    const map = {
      ok: 'background:#dcfce7;color:#166534;border:1px solid #86efac;',
      warn: 'background:#fef3c7;color:#92400e;border:1px solid #fcd34d;',
      err: 'background:#fee2e2;color:#991b1b;border:1px solid #fca5a5;',
      info: 'background:#e0f2fe;color:#075985;border:1px solid #7dd3fc;',
    };
    return `<span style="display:inline-block;padding:2px 7px;border-radius:999px;font-size:11px;font-weight:600;${map[tone] || map.info}">${esc(text)}</span>`;
  }

  async function apiJSON(url, opts) {
    const res = await fetch(url, {
      credentials: 'same-origin',
      cache: 'no-store',
      headers: { 'Content-Type': 'application/json', ...(opts && opts.headers ? opts.headers : {}) },
      ...opts,
    });
    const txt = await res.text();
    let data = {};
    try { data = txt ? JSON.parse(txt) : {}; } catch { data = { raw: txt }; }
    if (!res.ok) {
      throw new Error(data.error || txt || `HTTP ${res.status}`);
    }
    return data;
  }

  async function loadI18nAndSession() {
    try {
      i18nDict = await apiJSON('/static/i18n/en.json');
    } catch {}
    try {
      const s = await apiJSON('/api/v1/ob/session');
      if (s && s.user_id) sessionState = s;
    } catch {}
  }

  function mountV70Workspace() {
    if ($('ob-v70-suite')) return;
    const anchor = $('ob-v69-plan-drawer') || document.querySelector('main.ob-workspace');
    if (!anchor) return;

    const wrap = document.createElement('details');
    wrap.id = 'ob-v70-suite';
    wrap.open = false;
    wrap.className = 'no-print';
    wrap.style.cssText = 'margin:12px 0;border:1px solid #cbd5e1;border-radius:10px;background:#ffffff;padding:10px 14px;box-shadow:0 1px 2px rgba(15,23,42,0.04);';

    wrap.innerHTML = `
      <summary style="cursor:pointer;font-weight:700;font-size:13px;color:#0f172a;display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:8px;">
        <span id="v70-suite-title">${esc(t('ob.suite.title', 'Operation Bulletin PRD Suite (v70)'))}</span>
        <span id="v70-session-chip" style="font-size:11px;font-weight:500;color:#475569;"></span>
      </summary>
      <div style="margin-top:10px;">
        <div id="v70-tabs" style="display:flex;gap:6px;flex-wrap:wrap;border-bottom:1px solid #e2e8f0;padding-bottom:8px;margin-bottom:10px;">
          <button type="button" class="ob-btn primary" data-v70-tab="list">${esc(t('ob.tab.list', 'Bulletin List'))}</button>
          <button type="button" class="ob-btn secondary" data-v70-tab="masters">${esc(t('ob.tab.masters', 'Master Data (13)'))}</button>
          <button type="button" class="ob-btn secondary" data-v70-tab="inbox">${esc(t('ob.tab.inbox', 'PM Inbox & Diff'))}</button>
          <button type="button" class="ob-btn secondary" data-v70-tab="calendar">${esc(t('ob.tab.calendar', '24h Line Calendar'))}</button>
          <button type="button" class="ob-btn secondary" data-v70-tab="live">${esc(t('ob.tab.live', 'Live Line & Overruns'))}</button>
          <button type="button" class="ob-btn secondary" data-v70-tab="shopfloor">${esc(t('ob.tab.shopfloor', 'NFC Joins & Checker/DHU'))}</button>
          <button type="button" class="ob-btn secondary" data-v70-tab="admin">${esc(t('ob.tab.admin', 'Users & Audit Trail'))}</button>
        </div>

        <!-- TAB 2: Screen 2 - Bulletin List with Status, Line & Date Filters -->
        <div data-v70-pane="list">
          <div style="display:flex;gap:8px;flex-wrap:wrap;align-items:center;margin-bottom:8px;font-size:12px;">
            <select id="v70-list-status">
              <option value="">All Statuses</option>
              <option value="DRAFT">DRAFT</option>
              <option value="SUBMITTED">SUBMITTED</option>
              <option value="RETURNED">RETURNED</option>
              <option value="APPROVED">APPROVED</option>
              <option value="IN_PRODUCTION">IN_PRODUCTION</option>
              <option value="CHANGE_FOR_APPROVAL">CHANGE_FOR_APPROVAL</option>
              <option value="COMPLETED">COMPLETED</option>
              <option value="CANCELLED">CANCELLED</option>
              <option value="WITHDRAWN">WITHDRAWN</option>
            </select>
            <input id="v70-list-line" type="text" placeholder="Filter Line (e.g. LINE-01)" style="padding:4px 8px;">
            <input id="v70-list-date" type="date" style="padding:4px 8px;">
            <button type="button" id="v70-list-refresh" class="ob-btn primary">Filter Bulletins</button>
          </div>
          <div id="v70-list-out" style="overflow-x:auto;font-size:12px;"></div>
        </div>

        <!-- TAB 3: Screen 1 - All 13 Master Data Tables + Soft-Deactivate + Search + Excel Import -->
        <div data-v70-pane="masters" hidden>
          <div style="display:flex;gap:8px;flex-wrap:wrap;align-items:center;margin-bottom:8px;font-size:12px;">
            <select id="v70-master-kind">
              <option value="factories">1. Factories</option>
              <option value="lines">2. Lines (with Workstations)</option>
              <option value="product-types">3. Product Types</option>
              <option value="sections">4. Sections</option>
              <option value="operations">5. Operation Library (SAM &amp; Joins)</option>
              <option value="machine-types">6. Machine Types</option>
              <option value="machines">7. Machines / Workstations</option>
              <option value="operators">8. Operators &amp; Checkers</option>
              <option value="operator-efficiency">9. Operator Efficiency %</option>
              <option value="readers">10. NFC / UHF Readers</option>
              <option value="holidays">11. Holiday Calendar</option>
              <option value="tags">12. NFC &amp; UHF Tags</option>
              <option value="fault-types">13. Fault Types (Per Op)</option>
              <option value="allowed-joins">14. Cutting Allowed Part Joins</option>
            </select>
            <input id="v70-master-search" type="text" placeholder="Search master records..." style="padding:4px 8px;min-width:190px;">
            <label style="display:flex;align-items:center;gap:4px;"><input id="v70-master-inactive" type="checkbox"> Show Inactive</label>
            <button type="button" id="v70-master-load" class="ob-btn primary">Load Master</button>
            <label class="ob-btn secondary" style="cursor:pointer;">
              ${esc(t('ob.action.import_xlsx', 'Import Excel (.xlsx)'))}
              <input id="v70-master-xlsx-file" type="file" accept=".xlsx" hidden>
            </label>
          </div>
          <div style="display:flex;gap:6px;flex-wrap:wrap;margin-bottom:8px;align-items:center;font-size:12px;">
            <input id="v70-master-json" type="text" placeholder='New/Edit JSON e.g. {"code":"L-02","name":"Line 2","workstation_count":32}' style="flex:1;min-width:280px;padding:4px 8px;">
            <button type="button" id="v70-master-save" class="ob-btn primary">Add / Update Record</button>
          </div>
          <div id="v70-master-out" style="overflow-x:auto;font-size:12px;"></div>
        </div>

        <!-- TAB 4: Screens 5 & 6 - PM Approval Inbox, Auto Side-by-Side Diff & Absent Operator Ranking -->
        <div data-v70-pane="inbox" hidden>
          <div style="display:flex;gap:8px;flex-wrap:wrap;align-items:center;margin-bottom:8px;font-size:12px;">
            <button type="button" id="v70-inbox-load" class="ob-btn primary">Load PM Approval Inbox &amp; Notifications</button>
            <input id="v70-absent-op-id" type="text" placeholder="Absent Operator ID (e.g. EMP-01)" style="padding:4px 8px;">
            <button type="button" id="v70-absent-suggest-btn" class="ob-btn secondary">Rank Replacement Operators</button>
          </div>
          <div id="v70-inbox-out" style="font-size:12px;"></div>
          <div id="v70-diff-out" style="margin-top:8px;font-size:12px;"></div>
        </div>

        <!-- TAB 5: Screen 7 - Per-Line 24-Hour Line Calendar -->
        <div data-v70-pane="calendar" hidden>
          <div style="display:flex;gap:8px;flex-wrap:wrap;align-items:center;margin-bottom:8px;font-size:12px;">
            <input id="v70-cal-line" type="text" value="LINE-01" placeholder="Line ID" style="padding:4px 8px;width:120px;">
            <button type="button" id="v70-cal24-load" class="ob-btn primary">Load 24-Hour Line Calendar</button>
            <span id="v70-cal24-slot" style="font-weight:600;color:#0f172a;"></span>
          </div>
          <div id="v70-cal24-out" style="overflow-x:auto;font-size:12px;"></div>
        </div>

        <!-- TAB 6: Screen 8 - 1-Minute Auto-Refresh Live Line Production & Overrun Fixes -->
        <div data-v70-pane="live" hidden>
          <div style="display:flex;gap:8px;flex-wrap:wrap;align-items:center;margin-bottom:8px;font-size:12px;">
            <input id="v70-live-line" type="text" value="LINE-01" placeholder="Line ID" style="padding:4px 8px;width:120px;">
            <button type="button" id="v70-live-refresh" class="ob-btn primary">Refresh Live Line Production</button>
            <label style="display:flex;align-items:center;gap:4px;"><input id="v70-live-auto" type="checkbox" checked> Auto-refresh (60s TV/Tablet Mode)</label>
          </div>
          <div id="v70-live-out" style="font-size:12px;"></div>
          <div id="v70-overrun-box" style="margin-top:8px;padding:8px;border:1px solid #e2e8f0;border-radius:8px;background:#f8fafc;font-size:12px;">
            <strong>Overrun Resolution (PM Approval Required):</strong>
            <div style="display:flex;gap:6px;flex-wrap:wrap;margin-top:6px;">
              <select id="v70-overrun-opt">
                <option value="SHIFT_AND_CASCADE">Option 1: Shift End Date &amp; Cascade Next Styles</option>
                <option value="CHANGE_WORKING_HOURS">Option 2: Add Overtime / Change Working Hours</option>
                <option value="ADD_BOTTLENECK_OPERATORS">Option 3: Add Operators to Bottleneck</option>
              </select>
              <input id="v70-overrun-end" type="datetime-local">
              <input id="v70-overrun-comment" type="text" placeholder="Justification / PM approval note" style="flex:1;min-width:180px;">
              <button type="button" id="v70-overrun-propose" class="ob-btn secondary">Propose Fix (IE)</button>
              <button type="button" id="v70-overrun-approve" class="ob-btn primary">Approve Fix (PM)</button>
            </div>
          </div>
        </div>

        <!-- TAB 7: Screen 9 & Mobile - Checker Manual-Tap Inspection, Alterations & DHU -->
        <div data-v70-pane="shopfloor" hidden>
          <div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(140px,1fr));gap:6px;font-size:12px;margin-bottom:8px;">
            <label>Operation ID<input id="v70-chk-op" type="text" placeholder="OP-10" style="width:100%;"></label>
            <label>Sewing Operator<input id="v70-chk-optr" type="text" placeholder="EMP-01" style="width:100%;"></label>
            <label>Tag ID (NFC/UHF)<input id="v70-chk-tag" type="text" placeholder="TAG-001" style="width:100%;"></label>
            <label>Pieces Checked<input id="v70-chk-pcs" type="number" value="20" style="width:100%;"></label>
            <label>Defects Found<input id="v70-chk-def" type="number" value="0" style="width:100%;"></label>
            <label>Fault Type<select id="v70-chk-fault" style="width:100%;"></select></label>
          </div>
          <div style="display:flex;gap:8px;flex-wrap:wrap;align-items:center;margin-bottom:8px;font-size:12px;">
            <button type="button" id="v70-chk-pass-tap" class="ob-btn primary">Manual Pass / Inspection Tap</button>
            <button type="button" id="v70-alt-refresh" class="ob-btn secondary">Refresh Open Alterations &amp; DHU</button>
          </div>
          <div id="v70-shopfloor-out" style="font-size:12px;"></div>
        </div>

        <!-- TAB 8: System Admin User/Role/Factory Manager & Field-Level Audit Trail -->
        <div data-v70-pane="admin" hidden>
          <div style="display:flex;gap:6px;flex-wrap:wrap;align-items:center;margin-bottom:8px;font-size:12px;">
            <input id="v70-usr-id" type="text" placeholder="User ID (e.g. PM-02)" style="width:120px;padding:4px 6px;">
            <input id="v70-usr-name" type="text" placeholder="Full Name" style="width:150px;padding:4px 6px;">
            <input id="v70-usr-roles" type="text" value="PRODUCTION_MANAGER" placeholder="Roles CSV (IE,PRODUCTION_MANAGER,VIEWER,SYSTEM_ADMIN,CUTTING)" style="min-width:260px;padding:4px 6px;">
            <input id="v70-usr-facs" type="text" value="FAC-01" placeholder="Factories CSV" style="width:120px;padding:4px 6px;">
            <button type="button" id="v70-usr-save" class="ob-btn primary">Save User &amp; Roles</button>
            <button type="button" id="v70-audit-load" class="ob-btn secondary">Load Audit Trail</button>
          </div>
          <div id="v70-admin-out" style="overflow-x:auto;font-size:12px;"></div>
        </div>
      </div>
    `;

    anchor.parentNode.insertBefore(wrap, anchor);

    const chip = $('v70-session-chip');
    if (chip) {
      chip.textContent = `User: ${sessionState.user_id} | Roles: ${(sessionState.roles || []).join(', ')} | Factory: ${sessionState.factory_id}`;
    }

    // Tab navigation
    wrap.querySelectorAll('[data-v70-tab]').forEach((btn) => {
      btn.addEventListener('click', () => {
        const target = btn.getAttribute('data-v70-tab');
        wrap.querySelectorAll('[data-v70-tab]').forEach((b) => {
          b.className = b === btn ? 'ob-btn primary' : 'ob-btn secondary';
        });
        wrap.querySelectorAll('[data-v70-pane]').forEach((p) => {
          p.hidden = p.getAttribute('data-v70-pane') !== target;
        });
        if (target === 'list') void loadBulletinList();
        if (target === 'masters') void loadMasterKind();
        if (target === 'inbox') void loadPMInbox();
        if (target === 'calendar') void loadLineCalendar24();
        if (target === 'live') void loadLiveProduction();
        if (target === 'shopfloor') void loadAlterationsAndDHU();
        if (target === 'admin') void loadUsersAndAudit();
      });
    });

    bindHeaderAndLifecycle();
    bindListAndMasters();
    bindInboxAndCalendar();
    bindLiveShopfloorAndAdmin();
  }

  function normalizeISODate(raw) {
    const s = String(raw || '').trim();
    if (!s) return '';
    if (/^\d{4}-\d{2}-\d{2}/.test(s)) return s.slice(0, 10);
    const mdy = s.match(/^(\d{1,2})\/(\d{1,2})\/(\d{4})$/);
    if (mdy) {
      return `${mdy[3]}-${mdy[1].padStart(2, '0')}-${mdy[2].padStart(2, '0')}`;
    }
    const d = new Date(s);
    if (!Number.isNaN(d.getTime())) {
      const pad = (n) => String(n).padStart(2, '0');
      return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
    }
    return '';
  }

  function buildDaySegmentsForShiftCount(shiftMin, shiftCount) {
    const count = Math.max(1, Math.min(3, parseInt(shiftCount, 10) || 1));
    const sMin = Math.max(60, Math.min(1440, Number(shiftMin) || 480));
    if (count === 1) {
      return sMin >= 300
        ? [[540, 780], [810, Math.min(1440, 810 + (sMin - 240))]]
        : [[540, Math.min(1440, 540 + sMin)]];
    }
    if (count === 2) {
      const start = 360 + 2 * sMin <= 1440 ? 360 : 0;
      const e1 = Math.min(1440, start + sMin);
      const e2 = Math.min(1440, start + 2 * sMin);
      const segs = [];
      if (e1 > start) segs.push([start, e1]);
      if (e2 > e1) segs.push([e1, e2]);
      return segs;
    }
    const segs = [];
    for (let i = 0; i < 3; i++) {
      const s = i * sMin;
      const e = Math.min(1440, (i + 1) * sMin);
      if (s >= 1440) break;
      if (e > s) segs.push([s, e]);
    }
    return segs;
  }

  function computePlannedEndLocal(startLocalIso, totalPlannedHours, shiftMin, weeklyOffList, holidaysList, baseShiftsPerDay, shiftOverrides) {
    const m = String(startLocalIso || '').trim().match(/^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})/);
    if (!m || !(totalPlannedHours > 0)) return '';
    const yr = parseInt(m[1], 10);
    const mo = parseInt(m[2], 10) - 1;
    const dy = parseInt(m[3], 10);
    const hh = parseInt(m[4], 10);
    const mm = parseInt(m[5], 10);

    const sMin = Math.max(60, Math.min(1440, Number(shiftMin) || 480));
    const baseCount = Math.max(1, Math.min(3, parseInt(baseShiftsPerDay, 10) || 1));
    const overrides = Array.isArray(shiftOverrides) ? shiftOverrides : [];

    const offSet = new Set((weeklyOffList || ['Sunday']).map((s) => String(s || '').trim().toLowerCase()).filter(Boolean));
    const holSet = new Set((holidaysList || []).map((s) => normalizeISODate(s)).filter(Boolean));
    const weekdays = ['sunday', 'monday', 'tuesday', 'wednesday', 'thursday', 'friday', 'saturday'];
    const pad = (n) => String(n).padStart(2, '0');

    let remMins = Math.round(totalPlannedHours * 60);
    const curDay = new Date(yr, mo, dy, 0, 0, 0, 0);
    const startMinOfDay = hh * 60 + mm;

    for (let step = 0; step < 730 && remMins > 0; step++) {
      const dKey = `${curDay.getFullYear()}-${pad(curDay.getMonth() + 1)}-${pad(curDay.getDate())}`;
      const wdName = weekdays[curDay.getDay()];
      if (!offSet.has(wdName) && !holSet.has(dKey)) {
        let dayCount = baseCount;
        for (const ov of overrides) {
          const f = normalizeISODate(ov && ov.from_date);
          const t = normalizeISODate(ov && ov.to_date);
          const sc = parseInt(ov && ov.shifts_per_day, 10) || 0;
          if (f && t && dKey >= f && dKey <= t && sc >= 1 && sc <= 3) {
            dayCount = sc;
          }
        }
        const segments = buildDaySegmentsForShiftCount(sMin, dayCount);
        for (const [segStart, segEnd] of segments) {
          let a = segStart;
          const b = segEnd;
          if (step === 0) {
            if (b <= startMinOfDay) continue;
            if (a < startMinOfDay) a = startMinOfDay;
          }
          const avail = b - a;
          if (avail <= 0) continue;
          if (remMins <= avail) {
            const endMin = a + remMins;
            return `${dKey}T${pad(Math.floor(endMin / 60))}:${pad(endMin % 60)}`;
          }
          remMins -= avail;
        }
      }
      curDay.setDate(curDay.getDate() + 1);
    }
    return '';
  }

  function parseWorkingCalendarObj(raw) {
    if (!raw) return {};
    if (typeof raw === 'string') {
      try {
        const p = JSON.parse(raw);
        return (p && typeof p === 'object') ? p : {};
      } catch {
        return {};
      }
    }
    return (typeof raw === 'object') ? raw : {};
  }

  function getShiftOverrides() {
    if (!Array.isArray(window.__agiparelShiftOverrides)) {
      window.__agiparelShiftOverrides = [];
    }
    return window.__agiparelShiftOverrides;
  }

  window.__agiparelGetWorkingCalendar = () => {
    const doc = window.__agiparelOBDoc || {};
    const existing = parseWorkingCalendarObj(doc.working_calendar);
    const weeklyOff = String($('v69-weekly-off')?.value || '').split(',').map((s) => s.trim()).filter(Boolean);
    const holidays = String($('v69-holidays')?.value || '').split(',').map((s) => normalizeISODate(s)).filter(Boolean);
    return {
      ...existing,
      shifts_per_day: Math.max(1, Math.min(3, parseInt($('v70-shifts-per-day')?.value, 10) || 1)),
      shift_overrides: getShiftOverrides().map((ov) => ({
        from_date: normalizeISODate(ov.from_date),
        to_date: normalizeISODate(ov.to_date),
        shifts_per_day: Math.max(1, Math.min(3, parseInt(ov.shifts_per_day, 10) || 2)),
      })).filter((ov) => ov.from_date && ov.to_date),
      ...(weeklyOff.length ? { weekly_off_days: weeklyOff } : {}),
      ...(holidays.length ? { holidays } : {}),
    };
  };

  function renderShiftOverrides() {
    const host = $('v70-shift-overrides-list');
    if (!host) return;
    const list = getShiftOverrides();
    if (!list.length) {
      host.hidden = true;
      host.replaceChildren();
      return;
    }
    host.hidden = false;
    host.replaceChildren();
    list.forEach((ov, idx) => {
      const row = document.createElement('div');
      row.className = 'ob-shift-override-row';

      const lblTitle = document.createElement('span');
      lblTitle.innerHTML = `<strong>Multi-Shift #${idx + 1}:</strong>`;
      row.appendChild(lblTitle);

      const lblFrom = document.createElement('label');
      lblFrom.textContent = 'From ';
      const inpFrom = document.createElement('input');
      inpFrom.type = 'date';
      inpFrom.value = normalizeISODate(ov.from_date);
      inpFrom.addEventListener('change', () => {
        ov.from_date = normalizeISODate(inpFrom.value);
        recalcUnifiedHeader();
      });
      lblFrom.appendChild(inpFrom);
      row.appendChild(lblFrom);

      const lblTo = document.createElement('label');
      lblTo.textContent = 'To ';
      const inpTo = document.createElement('input');
      inpTo.type = 'date';
      inpTo.value = normalizeISODate(ov.to_date);
      inpTo.addEventListener('change', () => {
        ov.to_date = normalizeISODate(inpTo.value);
        recalcUnifiedHeader();
      });
      lblTo.appendChild(inpTo);
      row.appendChild(lblTo);

      const lblCnt = document.createElement('label');
      lblCnt.textContent = 'Shifts ';
      const sel = document.createElement('select');
      [
        { v: '2', t: '2 Shifts (Double)' },
        { v: '3', t: '3 Shifts (Triple)' },
        { v: '1', t: '1 Shift (Single)' },
      ].forEach((optDef) => {
        const opt = document.createElement('option');
        opt.value = optDef.v;
        opt.textContent = optDef.t;
        if (String(ov.shifts_per_day || 2) === optDef.v) opt.selected = true;
        sel.appendChild(opt);
      });
      sel.addEventListener('change', () => {
        ov.shifts_per_day = parseInt(sel.value, 10) || 2;
        recalcUnifiedHeader();
      });
      lblCnt.appendChild(sel);
      row.appendChild(lblCnt);

      const rmBtn = document.createElement('button');
      rmBtn.type = 'button';
      rmBtn.className = 'ob-btn secondary ob-btn-sm';
      rmBtn.textContent = '× Remove';
      rmBtn.addEventListener('click', () => {
        list.splice(idx, 1);
        renderShiftOverrides();
        recalcUnifiedHeader();
      });
      row.appendChild(rmBtn);

      host.appendChild(row);
    });
  }

  function updateDeliveryRedFlag(plannedEnd) {
    const flagEl = $('ob-delivery-flag');
    const vtEl = $('inp-valid-to');
    const doc = window.__agiparelOBDoc || {};
    const endFull = String(plannedEnd || vtEl?.value || doc.valid_to || '').trim();
    const endISO = normalizeISODate(endFull);
    const delivISO = normalizeISODate($('v70-hdr-delivery')?.value || doc.delivery_date || '');

    if (!flagEl) return;
    if (!endISO || !delivISO) {
      flagEl.hidden = true;
      flagEl.className = 'ob-delivery-flag';
      flagEl.textContent = '';
      if (vtEl) vtEl.classList.remove('ob-input-late');
      return;
    }

    const endDay = new Date(endISO + 'T00:00:00');
    const delivDay = new Date(delivISO + 'T00:00:00');
    const diffDays = Math.round((endDay.getTime() - delivDay.getTime()) / 86400000);
    const endDisp = endFull.replace('T', ' ').slice(0, 16);

    flagEl.hidden = false;
    if (diffDays > 0) {
      flagEl.className = 'ob-delivery-flag is-late';
      flagEl.innerHTML = `<span>🚩 <strong>RED FLAG — LATE DELIVERY:</strong> Planned End (<strong>${esc(endDisp)}</strong>) passes Delivery Date (<strong>${esc(delivISO)}</strong>) by <strong>${diffDays} day(s)</strong>. Move Line Available From earlier, schedule 2×/3× Shifts/Day for selected weeks, or adjust Shift (min).</span>`;
      if (vtEl) vtEl.classList.add('ob-input-late');
    } else {
      flagEl.className = 'ob-delivery-flag is-ok';
      const buf = diffDays < 0 ? `${Math.abs(diffDays)} day(s) buffer` : 'exact delivery day';
      flagEl.innerHTML = `<span>✓ <strong>On Schedule:</strong> Planned End (<strong>${esc(endDisp)}</strong>) meets Delivery Date (<strong>${esc(delivISO)}</strong>) — ${buf}.</span>`;
      if (vtEl) vtEl.classList.remove('ob-input-late');
    }
  }

  function recalcUnifiedHeader() {
    const doc = window.__agiparelOBDoc || {};
    const oq = Math.max(0, Number($('inp-order-qty')?.value) || Number(doc.order_qty) || 0);
    const rawAllow = $('v70-hdr-cut-allow')?.value;
    const allow = Math.max(0, rawAllow !== '' && rawAllow != null ? (Number(rawAllow) || 0) : (Number(doc.cutting_allowance_pct) || 0));
    const cutQty = oq > 0 ? Math.ceil(oq * (1 + allow / 100) - 1e-9) : 0;
    const shiftMin = Math.max(60, Number($('inp-shift-min')?.value) || Number(doc.shift_minutes) || 480);
    const workHrs = shiftMin / 60.0;
    const rawTgt = Number($('inp-planned-target')?.value) || Number(doc.planned_target_per_day) || 0;
    const tgtDay = rawTgt > 0 ? rawTgt : 0;
    const tgtHr = tgtDay > 0 ? (tgtDay / workHrs).toFixed(1) : '—';
    const rawStartup = $('v70-hdr-startup')?.value;
    const startup = Math.max(0, rawStartup !== '' && rawStartup != null ? (Number(rawStartup) || 0) : (Number(doc.startup_hours) || 0));
    const totalHrs = (cutQty > 0 && tgtDay > 0) ? Math.ceil((cutQty / tgtDay) * workHrs + startup - 1e-9) : 0;

    if ($('v70-hdr-cut-qty')) $('v70-hdr-cut-qty').value = cutQty > 0 ? String(cutQty) : '';
    if ($('v70-hdr-tgt-hr')) $('v70-hdr-tgt-hr').value = tgtHr;
    if ($('v70-hdr-total-hrs')) $('v70-hdr-total-hrs').value = totalHrs > 0 ? String(totalHrs) : '—';

    doc.cutting_allowance_pct = allow;
    doc.startup_hours = startup;

    const baseShiftsPerDay = Math.max(1, Math.min(3, parseInt($('v70-shifts-per-day')?.value, 10) || 1));
    const shiftOverrides = getShiftOverrides();
    const shiftsValEl = $('ob-shifts-needed-val');
    if (shiftsValEl) {
      if (totalHrs > 0) {
        const shiftsExact = totalHrs / workHrs;
        const shiftsCeil = Math.ceil(shiftsExact - 1e-9);
        const shiftMinDisp = Math.round(shiftMin);
        const modeNotes = [];
        if (baseShiftsPerDay > 1) modeNotes.push(`default ${baseShiftsPerDay}× shifts/day`);
        if (shiftOverrides.length > 0) modeNotes.push(`${shiftOverrides.length} multi-shift override period(s)`);
        const extra = modeNotes.length ? ` · Schedule: ${modeNotes.join(', ')}` : '';
        shiftsValEl.textContent = `${shiftsExact.toFixed(1)} shifts (${shiftsCeil} full shifts) of ${shiftMinDisp} min each · ${totalHrs} total hrs${extra}`;
      } else {
        shiftsValEl.textContent = 'Enter Order Qty & Target / Day to calculate shifts needed';
      }
    }

    const vfEl = $('inp-valid-from');
    const vtEl = $('inp-valid-to');
    let plannedEnd = '';
    if (totalHrs > 0 && vfEl && vfEl.value && vtEl) {
      const weeklyOffs = String($('v69-weekly-off')?.value || 'Sunday').split(',').map((s) => s.trim()).filter(Boolean);
      const holidays = String($('v69-holidays')?.value || '').split(',').map((s) => s.trim()).filter(Boolean);
      plannedEnd = computePlannedEndLocal(vfEl.value, totalHrs, shiftMin, weeklyOffs, holidays, baseShiftsPerDay, shiftOverrides);
      if (plannedEnd) {
        vtEl.value = plannedEnd;
        doc.valid_to = plannedEnd;
        if (typeof window.__agiparelUpdateValidity === 'function') {
          window.__agiparelUpdateValidity();
        }
      }
    }
    doc.working_calendar = window.__agiparelGetWorkingCalendar();
    updateDeliveryRedFlag(plannedEnd);
  }

  function syncBulletinHeaderTitle(d) {
    const doc = (d && typeof d === 'object') ? d : (window.__agiparelOBDoc || {});
    const sp = new URLSearchParams(window.location.search);
    const bulCode = String(
      doc.bulletin_code ||
      $('v70-bul-code')?.value ||
      (doc.id ? 'BUL-' + String(doc.id).slice(0, 8).toUpperCase() : 'New Draft')
    ).trim();
    const poNum = String(
      doc.po_number ||
      $('inp-po')?.value ||
      sp.get('po') ||
      sp.get('return_po') ||
      '—'
    ).trim() || '—';
    const buyer = String(doc.buyer || $('inp-buyer')?.value || sp.get('buyer') || '').trim();
    const style = String(doc.style_code || $('inp-style')?.value || sp.get('style') || '').trim();
    const desc = String(doc.description || $('inp-desc')?.value || sp.get('desc') || '').trim();
    const fullName = [buyer, style, desc].filter(Boolean).join(' · ');

    if ($('ob-title-bul-id')) $('ob-title-bul-id').textContent = bulCode;
    if ($('ob-title-po')) $('ob-title-po').textContent = poNum;
    const fullEl = $('ob-title-po-full');
    if (fullEl) {
      fullEl.textContent = fullName;
      fullEl.hidden = !fullName;
    }
  }

  function applyDocToUnifiedHeader(d) {
    if (!d || typeof d !== 'object') return;
    if ($('v70-bul-code')) $('v70-bul-code').value = d.bulletin_code || (d.id ? 'BUL-' + String(d.id).slice(0, 8).toUpperCase() : '');
    if ($('v70-hdr-cut-allow')) {
      $('v70-hdr-cut-allow').value = d.cutting_allowance_pct != null ? String(d.cutting_allowance_pct) : '0';
    }
    if ($('v70-hdr-startup')) {
      $('v70-hdr-startup').value = d.startup_hours != null ? String(d.startup_hours) : '0';
    }
    const delivEl = $('v70-hdr-delivery');
    if (delivEl) {
      const sp = new URLSearchParams(window.location.search);
      const delivISO = normalizeISODate(d.delivery_date || sp.get('ship_date') || '');
      delivEl.value = delivISO;
      if (delivISO && !d.delivery_date) d.delivery_date = delivISO;
      if ($('pr-delivery')) $('pr-delivery').textContent = delivISO;
    }
    const wc = parseWorkingCalendarObj(d.working_calendar);
    if ($('v70-shifts-per-day')) {
      const spd = Math.max(1, Math.min(3, parseInt(wc.shifts_per_day, 10) || 1));
      $('v70-shifts-per-day').value = String(spd);
    }
    window.__agiparelShiftOverrides = Array.isArray(wc.shift_overrides)
      ? wc.shift_overrides.map((ov) => ({
          from_date: normalizeISODate(ov.from_date),
          to_date: normalizeISODate(ov.to_date),
          shifts_per_day: Math.max(1, Math.min(3, parseInt(ov.shifts_per_day, 10) || 2)),
        })).filter((ov) => ov.from_date && ov.to_date)
      : [];
    renderShiftOverrides();
    if (Array.isArray(wc.weekly_off_days) && wc.weekly_off_days.length && $('v69-weekly-off')) {
      $('v69-weekly-off').value = wc.weekly_off_days.join(', ');
    }
    if (Array.isArray(wc.holidays) && wc.holidays.length && $('v69-holidays') && !$('v69-holidays').value) {
      $('v69-holidays').value = wc.holidays.join(',');
    }
    syncBulletinHeaderTitle(d);
    if (d.factory_id && $('v70-factory-sel')) $('v70-factory-sel').value = d.factory_id;
    if (d.line_id && $('v70-line-sel')) $('v70-line-sel').value = d.line_id;
    const pSel = $('v70-ptype-sel');
    if (pSel) {
      let pt = String(d.product_type_id || d.product_type || '').trim().toUpperCase();
      const desc = String(d.description || '').toUpperCase();
      const opts = Array.from(pSel.options);
      if (!pt) {
        if (desc.includes('DENIM') || desc.includes('JEAN')) {
          const m = opts.find((o) => o.value.toUpperCase().includes('DENIM'));
          pt = m ? m.value : 'DENIM_5POCKET';
        } else if (desc.includes('TWILL') || desc.includes('CHINO') || desc.includes('PANT') || desc.includes('TROUSER') || desc.includes('SLIM FF')) {
          const m = opts.find((o) => o.value.toUpperCase() === 'TROUSER_TAILORED') || opts.find((o) => /TROUSER|CHINO|PANT/i.test(o.value));
          pt = m ? m.value : 'TROUSER_TAILORED';
        } else if (desc.includes('JACKET') || desc.includes('COAT')) {
          const m = opts.find((o) => o.value.toUpperCase().includes('JACKET'));
          pt = m ? m.value : 'OUTERWEAR_JACKET';
        } else if (desc.includes('SHIRT') || desc.includes('POLO')) {
          const m = opts.find((o) => o.value.toUpperCase().includes('SHIRT'));
          pt = m ? m.value : 'WOVEN_SHIRT';
        } else if (desc.includes('DRESS') || desc.includes('SKIRT')) {
          const m = opts.find((o) => o.value.toUpperCase().includes('DRESS'));
          pt = m ? m.value : 'DRESS_SKIRT';
        }
      }
      if (pt) {
        if (!opts.some((o) => o.value.toUpperCase() === pt.toUpperCase())) {
          const opt = document.createElement('option');
          opt.value = pt;
          opt.textContent = pt === 'TROUSER_TWILL' ? 'TROUSER_TWILL — Stretch Twill Pant / Trouser' : pt;
          pSel.appendChild(opt);
        }
        pSel.value = pt;
      }
    }
    recalcUnifiedHeader();
    enforceCapableMachinesAndUniqueReaders();
  }

  function bindHeaderAndLifecycle() {
    ['inp-order-qty', 'v70-hdr-cut-allow', 'inp-planned-target', 'inp-shift-min', 'v70-hdr-startup', 'inp-valid-from', 'v69-holidays', 'v69-weekly-off', 'v70-shifts-per-day'].forEach((id) => {
      const el = $(id);
      if (el) {
        el.addEventListener('input', recalcUnifiedHeader);
        el.addEventListener('change', recalcUnifiedHeader);
      }
    });
    const addOvBtn = $('v70-btn-add-shift-override');
    if (addOvBtn && !addOvBtn.dataset.ovWired) {
      addOvBtn.dataset.ovWired = '1';
      addOvBtn.addEventListener('click', () => {
        const list = getShiftOverrides();
        const vf = normalizeISODate($('inp-valid-from')?.value || '') || new Date().toISOString().slice(0, 10);
        const startDt = new Date(vf + 'T00:00:00');
        const endDt = new Date(startDt.getTime() + 6 * 86400000);
        const pad = (n) => String(n).padStart(2, '0');
        const toIso = `${endDt.getFullYear()}-${pad(endDt.getMonth() + 1)}-${pad(endDt.getDate())}`;
        list.push({ from_date: vf, to_date: toIso, shifts_per_day: 2 });
        renderShiftOverrides();
        recalcUnifiedHeader();
      });
    }
    const delivInp = $('v70-hdr-delivery');
    if (delivInp && !delivInp.dataset.delivWired) {
      delivInp.dataset.delivWired = '1';
      const onDelivChange = () => {
        const iso = normalizeISODate(delivInp.value);
        if (window.__agiparelOBDoc) window.__agiparelOBDoc.delivery_date = iso;
        if ($('pr-delivery')) $('pr-delivery').textContent = iso;
        recalcUnifiedHeader();
      };
      delivInp.addEventListener('input', onDelivChange);
      delivInp.addEventListener('change', onDelivChange);
    }
    ['inp-po', 'inp-buyer', 'inp-style', 'inp-desc'].forEach((id) => {
      const el = $(id);
      if (el && !el.dataset.titleWired) {
        el.dataset.titleWired = '1';
        ['input', 'change'].forEach((ev) => {
          el.addEventListener(ev, () => syncBulletinHeaderTitle(window.__agiparelOBDoc || {}));
        });
      }
    });
    const utilMenu = $('ob-utility-menu');
    if (utilMenu && !utilMenu.dataset.outsideWired) {
      utilMenu.dataset.outsideWired = '1';
      document.addEventListener('click', (ev) => {
        if (utilMenu.open && !utilMenu.contains(ev.target)) {
          utilMenu.open = false;
        }
      });
    }
    recalcUnifiedHeader();
    syncBulletinHeaderTitle(window.__agiparelOBDoc || {});

    const pullHolBtn = $('v70-btn-pull-holidays');
    if (pullHolBtn) {
      pullHolBtn.addEventListener('click', async () => {
        try {
          const res = await apiJSON('/api/v1/ob/masters/holidays');
          const dates = (res.items || []).filter((h) => h.active !== false).map((h) => h.holiday_date).filter(Boolean);
          if ($('v69-holidays')) $('v69-holidays').value = dates.join(',');
          recalcUnifiedHeader();
          if ($('v70-hdr-status')) $('v70-hdr-status').innerHTML = pill(`Pulled ${dates.length} factory holiday(s)`, 'ok');
        } catch (err) {
          if ($('v70-hdr-status')) $('v70-hdr-status').innerHTML = pill(err.message, 'err');
        }
      });
    }

    const nextSlotBtn = $('v70-btn-next-slot');
    if (nextSlotBtn) {
      nextSlotBtn.addEventListener('click', async () => {
        const lid = ($('v70-line-sel')?.value || $('v70-cal-line')?.value || '').trim();
        try {
          const cal = await apiJSON('/api/v1/ob/line-calendar?line_id=' + encodeURIComponent(lid));
          const slot = cal.first_free_by_line && cal.first_free_by_line[lid];
          if (slot && slot.iso && $('inp-valid-from')) {
            $('inp-valid-from').value = slot.iso;
            $('inp-valid-from').dispatchEvent(new Event('change', { bubbles: true }));
            if ($('v70-hdr-status')) $('v70-hdr-status').innerHTML = pill(`Start set to ${slot.display}`, 'ok');
          }
        } catch (err) {
          if ($('v70-hdr-status')) $('v70-hdr-status').innerHTML = pill(err.message, 'err');
        }
      });
    }

    document.querySelectorAll('[data-v70-lifecycle]').forEach((btn) => {
      btn.addEventListener('click', async () => {
        const action = btn.getAttribute('data-v70-lifecycle');
        const doc = window.__agiparelOBDoc || {};
        if (!doc.id) {
          alert('Save the bulletin first before running lifecycle transitions.');
          return;
        }
        let comment = '';
        if (action === 'cancel' || action === 'withdraw' || action === 'propose_change') {
          comment = window.prompt(`Enter note for ${action.toUpperCase()}:`) || '';
          if ((action === 'cancel' || action === 'propose_change') && !comment.trim()) return;
        }
        try {
          await apiJSON('/api/v1/operation-bulletin', {
            method: 'POST',
            body: JSON.stringify({
              ...doc,
              factory_id: $('v70-factory-sel')?.value || sessionState.factory_id || 'FAC-01',
              line_id: $('v70-line-sel')?.value || '',
              product_type: $('v70-ptype-sel')?.value || '',
              order_qty: Number($('inp-order-qty')?.value) || doc.order_qty || 0,
              planned_target_per_day: Number($('inp-planned-target')?.value) || doc.planned_target_per_day || 0,
              action,
              review_comment: comment,
            }),
          });
          if ($('v70-hdr-status')) $('v70-hdr-status').innerHTML = pill(`Action ${action.toUpperCase()} completed`, 'ok');
          window.location.reload();
        } catch (err) {
          if ($('v70-hdr-status')) $('v70-hdr-status').innerHTML = pill(err.message, 'err');
        }
      });
    });
  }

  async function hydrateDropdownMasters() {
    const isActionVal = (v) => v === '__ADD_LINE__' || v === '__REMOVE_LINE__' || v === '__ADD_PTYPE__' || v === '__REMOVE_PTYPE__';
    const currentFactory = () => ($('v70-factory-sel')?.value || sessionState.factory_id || 'FAC-01').trim();

    const loadSel = async (kind, selId, codeKey, nameKey, emptyLabel) => {
      const el = $(selId);
      if (!el) return;
      try {
        const res = await apiJSON('/api/v1/ob/masters/' + kind + '?factory_id=' + encodeURIComponent(currentFactory()));
        const items = (res.items || []).filter((x) => x.active !== false);
        if (!items.length) {
          el.innerHTML = `<option value="">${esc(emptyLabel)}</option>`;
          return;
        }
        el.innerHTML = items.map((it) => {
          const c = it[codeKey] || it.code || it.id || '';
          const n = it[nameKey] || it.name || c;
          return `<option value="${esc(c)}">${esc(c)} — ${esc(n)}</option>`;
        }).join('');
      } catch {
        el.innerHTML = `<option value="">${esc(emptyLabel)}</option>`;
      }
    };

    const rebuildLineDropdown = async (preferredVal) => {
      const el = $('v70-line-sel');
      if (!el) return;
      const curSelected = preferredVal !== undefined ? preferredVal : (isActionVal(el.value) ? (el.dataset.prevVal || '') : el.value);
      let items = [];
      try {
        const res = await apiJSON('/api/v1/ob/masters/lines?factory_id=' + encodeURIComponent(currentFactory()));
        items = (res.items || []).filter((x) => x.active !== false);
      } catch {}
      el.innerHTML = '';
      if (!items.length) {
        const emptyOpt = document.createElement('option');
        emptyOpt.value = '';
        emptyOpt.textContent = '— Select or add a Line —';
        el.appendChild(emptyOpt);
      } else {
        items.forEach((it) => {
          const c = (it.line_id || it.code || it.id || '').trim();
          const n = (it.name || c).trim();
          const o = document.createElement('option');
          o.value = c;
          o.dataset.source = 'manual';
          o.textContent = `${c} — ${n}`;
          el.appendChild(o);
        });
      }
      const actGrp = document.createElement('optgroup');
      actGrp.label = 'Actions';
      const addOpt = document.createElement('option');
      addOpt.value = '__ADD_LINE__';
      addOpt.textContent = '+ Add Sewing Line…';
      actGrp.appendChild(addOpt);
      if (items.length > 0) {
        const remOpt = document.createElement('option');
        remOpt.value = '__REMOVE_LINE__';
        remOpt.textContent = '− Remove selected Line…';
        actGrp.appendChild(remOpt);
      }
      el.appendChild(actGrp);

      const validVals = new Set(Array.from(el.options).filter((o) => o.value && !isActionVal(o.value)).map((o) => o.value));
      if (curSelected && validVals.has(curSelected)) {
        el.value = curSelected;
      } else if (items.length > 0) {
        el.value = (items[0].line_id || items[0].code || items[0].id || '').trim();
      } else {
        el.value = '';
      }
      el.dataset.prevVal = el.value;
    };

    const rebuildProductTypeDropdown = async (preferredVal) => {
      const el = $('v70-ptype-sel');
      if (!el) return;
      const curSelected = preferredVal !== undefined ? preferredVal : (isActionVal(el.value) ? (el.dataset.prevVal || '') : el.value);
      const sp = new URLSearchParams(window.location.search);
      const poQ = ($('inp-po')?.value || sp.get('po') || sp.get('return_po') || '').trim();
      let poItems = [];
      let manualItems = [];
      try {
        const [poRes, mRes] = await Promise.all([
          apiJSON('/api/v1/ob/po-styles' + (poQ ? '?po=' + encodeURIComponent(poQ) : '')).catch(() => ({ items: [] })),
          apiJSON('/api/v1/ob/masters/product-types?factory_id=' + encodeURIComponent(currentFactory())).catch(() => ({ items: [] })),
        ]);
        poItems = poRes.items || [];
        manualItems = (mRes.items || []).filter((x) => x.active !== false);
      } catch {}

      el.innerHTML = '';
      const seenVals = new Set();
      let poCount = 0;
      let manualCount = 0;

      // 1. Auto-extracted PO / Tech-Pack styles first (protected from removal)
      poItems.forEach((it) => {
        const val = (it.product_type || it.style_code || '').trim();
        if (!val || seenVals.has(val)) return;
        seenVals.add(val);
        poCount++;
        const o = document.createElement('option');
        o.value = val;
        o.dataset.source = 'po';
        const qtyTxt = it.ordered_qty > 0 ? ` · ${Number(it.ordered_qty).toLocaleString()} pcs` : '';
        o.textContent = `${val} — ${it.style_code} (PO ${it.po_number}${qtyTxt}) [PO]`;
        el.appendChild(o);
      });

      // 2. Manually added Product Types second (removable if not PO-extracted)
      manualItems.forEach((it) => {
        const val = (it.product_type_id || it.code || it.id || '').trim();
        if (!val || seenVals.has(val)) return;
        seenVals.add(val);
        manualCount++;
        const n = (it.name || val).trim();
        const o = document.createElement('option');
        o.value = val;
        o.dataset.source = 'manual';
        o.textContent = `${val} — ${n} (Manual)`;
        el.appendChild(o);
      });

      if (poCount === 0 && manualCount === 0) {
        const emptyOpt = document.createElement('option');
        emptyOpt.value = '';
        emptyOpt.textContent = '— Select or add a Product Type —';
        el.appendChild(emptyOpt);
      }

      const actGrp = document.createElement('optgroup');
      actGrp.label = 'Actions';
      const addOpt = document.createElement('option');
      addOpt.value = '__ADD_PTYPE__';
      addOpt.textContent = '+ Add Product Type…';
      actGrp.appendChild(addOpt);
      if (manualCount > 0) {
        const remOpt = document.createElement('option');
        remOpt.value = '__REMOVE_PTYPE__';
        remOpt.textContent = '− Remove a manual Product Type…';
        actGrp.appendChild(remOpt);
      }
      el.appendChild(actGrp);

      if (curSelected && seenVals.has(curSelected)) {
        el.value = curSelected;
      } else if (el.options.length > 0 && !isActionVal(el.options[0].value)) {
        el.value = el.options[0].value;
      } else {
        el.value = '';
      }
      el.dataset.prevVal = el.value;
    };

    await Promise.all([
      loadSel('factories', 'v70-factory-sel', 'factory_id', 'name', '— No factories configured —'),
      rebuildLineDropdown(undefined),
      rebuildProductTypeDropdown(undefined),
      loadSel('fault-types', 'v70-chk-fault', 'fault_type_id', 'description', '— No fault types configured —'),
    ]);

    const syncStep1Gate = () => {
      const lVal = ($('v70-line-sel')?.value || '').trim();
      const pVal = ($('v70-ptype-sel')?.value || '').trim();
      const hasLine = !!lVal && !isActionVal(lVal);
      const hasPtype = !!pVal && !isActionVal(pVal);
      const ready = hasLine && hasPtype;
      const notice = $('ob-step1-gate-notice');
      const recipeBand = $('ob-planning-recipe-band');
      const step2Band = $('ob-step-2');
      if (notice) notice.hidden = ready;
      [recipeBand, step2Band].forEach((band) => {
        if (!band) return;
        band.style.opacity = ready ? '1' : '0.45';
        band.style.pointerEvents = ready ? 'auto' : 'none';
      });
    };

    const lineSel = $('v70-line-sel');
    if (lineSel && !lineSel.dataset.ddWired) {
      lineSel.dataset.ddWired = '1';
      lineSel.addEventListener('change', async () => {
        const val = lineSel.value;
        const prev = lineSel.dataset.prevVal || '';
        if (val === '__ADD_LINE__') {
          const lineId = (window.prompt('Enter Line ID (e.g. LINE-14):') || '').trim().toUpperCase();
          if (!lineId) {
            lineSel.value = prev;
            syncStep1Gate();
            return;
          }
          const name = (window.prompt('Enter Line Name (e.g. Trouser Assembly Line 14):', lineId) || lineId).trim();
          const ws = parseInt(window.prompt('Number of Workstations on this line:', '35') || '35', 10) || 35;
          try {
            await apiJSON('/api/v1/ob/masters/lines', {
              method: 'POST',
              body: JSON.stringify({
                factory_id: currentFactory(),
                line_id: lineId,
                name,
                workstation_count: ws,
                default_working_hours: 8.0,
                active: true,
              }),
            });
            await rebuildLineDropdown(lineId);
          } catch (err) {
            window.alert('Could not add line: ' + (err.message || err));
            lineSel.value = prev;
          }
          syncStep1Gate();
          return;
        }
        if (val === '__REMOVE_LINE__') {
          const manualLines = Array.from(lineSel.options).filter((o) => o.dataset.source === 'manual').map((o) => o.value);
          if (!manualLines.length) {
            lineSel.value = prev;
            syncStep1Gate();
            return;
          }
          const target = manualLines.includes(prev) ? prev : manualLines[0];
          if (!window.confirm(`Remove manually added sewing line "${target}" from this dropdown?`)) {
            lineSel.value = prev;
            syncStep1Gate();
            return;
          }
          try {
            await apiJSON('/api/v1/ob/masters/lines?factory_id=' + encodeURIComponent(currentFactory()), {
              method: 'PATCH',
              body: JSON.stringify({ factory_id: currentFactory(), line_id: target, active: false }),
            });
            await rebuildLineDropdown('');
          } catch (err) {
            window.alert('Could not remove line: ' + (err.message || err));
            lineSel.value = prev;
          }
          syncStep1Gate();
          return;
        }
        lineSel.dataset.prevVal = val;
        syncStep1Gate();
      });
    }

    const ptSel = $('v70-ptype-sel');
    if (ptSel && !ptSel.dataset.ddWired) {
      ptSel.dataset.ddWired = '1';
      ptSel.addEventListener('change', async () => {
        const val = ptSel.value;
        const prev = ptSel.dataset.prevVal || '';
        if (val === '__ADD_PTYPE__') {
          const ptId = (window.prompt('Enter Product Type ID (e.g. TROUSER, SHIRT, JACKET):') || '').trim().toUpperCase().replace(/\s+/g, '_');
          if (!ptId) {
            ptSel.value = prev;
            syncStep1Gate();
            return;
          }
          const name = (window.prompt('Enter Product Type Name (e.g. Tailored Trouser):', ptId) || ptId).trim();
          try {
            await apiJSON('/api/v1/ob/masters/product-types', {
              method: 'POST',
              body: JSON.stringify({
                factory_id: currentFactory(),
                product_type_id: ptId,
                name,
                active: true,
              }),
            });
            await rebuildProductTypeDropdown(ptId);
          } catch (err) {
            window.alert('Could not add product type: ' + (err.message || err));
            ptSel.value = prev;
          }
          syncStep1Gate();
          return;
        }
        if (val === '__REMOVE_PTYPE__') {
          const manualOpts = Array.from(ptSel.options).filter((o) => o.dataset.source === 'manual');
          if (!manualOpts.length) {
            window.alert('Only manually added product types can be removed. PO-extracted styles cannot be removed.');
            ptSel.value = prev;
            syncStep1Gate();
            return;
          }
          const prevOpt = Array.from(ptSel.options).find((o) => o.value === prev);
          let target = '';
          if (prevOpt && prevOpt.dataset.source === 'manual') {
            if (window.confirm(`Remove manually added Product Type "${prev}"?`)) {
              target = prev;
            }
          } else if (manualOpts.length === 1) {
            const onlyVal = manualOpts[0].value;
            if (window.confirm(`PO-extracted styles cannot be removed. Remove the manually added Product Type "${onlyVal}"?`)) {
              target = onlyVal;
            }
          } else {
            const manualIds = manualOpts.map((o) => o.value);
            const chosen = (window.prompt(`Enter manually added Product Type ID to remove (${manualIds.join(', ')}):`, manualIds[0]) || '').trim().toUpperCase();
            if (chosen && manualIds.includes(chosen)) {
              target = chosen;
            } else if (chosen) {
              window.alert(`"${chosen}" is not a manually added Product Type (PO-extracted styles cannot be removed).`);
            }
          }
          if (!target) {
            ptSel.value = prev;
            syncStep1Gate();
            return;
          }
          try {
            await apiJSON('/api/v1/ob/masters/product-types?factory_id=' + encodeURIComponent(currentFactory()), {
              method: 'PATCH',
              body: JSON.stringify({ factory_id: currentFactory(), product_type_id: target, active: false }),
            });
            await rebuildProductTypeDropdown('');
          } catch (err) {
            window.alert('Could not remove product type: ' + (err.message || err));
            ptSel.value = prev;
          }
          syncStep1Gate();
          return;
        }
        ptSel.dataset.prevVal = val;
        syncStep1Gate();
      });
    }

    syncStep1Gate();
  }

  async function loadBulletinList() {
    const out = $('v70-list-out');
    if (!out) return;
    out.textContent = 'Loading bulletins...';
    try {
      const qs = new URLSearchParams();
      const st = ($('v70-list-status')?.value || '').trim();
      const ln = ($('v70-list-line')?.value || '').trim();
      const dt = ($('v70-list-date')?.value || '').trim();
      if (st) qs.set('status', st);
      if (ln) qs.set('line_id', ln);
      if (dt) qs.set('date', dt);
      const data = await apiJSON('/api/v1/operation-bulletin?' + qs.toString());
      const rows = data.bulletins || data.versions || [];
      if (!rows.length) {
        out.innerHTML = '<span style="color:#64748b;">No bulletins match the current filter.</span>';
        return;
      }
      out.innerHTML = `
        <table style="width:100%;border-collapse:collapse;">
          <thead>
            <tr style="background:#f8fafc;text-align:left;border-bottom:1px solid #cbd5e1;">
              <th style="padding:5px;">Code</th><th>Style</th><th>PO</th><th>Line</th><th>Ver</th><th>Status</th><th>Period (DD-MM-YYYY HH:MM)</th><th>Actions</th>
            </tr>
          </thead>
          <tbody>
            ${rows.map((b) => `
              <tr style="border-bottom:1px solid #e2e8f0;">
                <td style="padding:5px;font-weight:600;">${esc(b.bulletin_code || String(b.id || '').slice(0, 8))}</td>
                <td>${esc(b.style_code)}</td>
                <td>${esc(b.po_number || '—')}</td>
                <td>${esc(b.line_id || 'LINE-01')}</td>
                <td>v${esc(b.version_no || 1)}</td>
                <td>${pill(b.status, b.status === 'APPROVED' || b.status === 'IN_PRODUCTION' ? 'ok' : (b.status === 'RETURNED' ? 'err' : 'warn'))}</td>
                <td>${esc(fmtDDMMYYYY24(b.valid_from))} &rarr; ${esc(fmtDDMMYYYY24(b.valid_to))}</td>
                <td>
                  <a href="/operation-bulletin?id=${encodeURIComponent(b.id)}" class="ob-btn secondary" style="padding:2px 6px;font-size:11px;">Open</a>
                  <a href="/api/v1/operation-bulletin/export-xlsx?id=${encodeURIComponent(b.id)}" class="ob-btn secondary" style="padding:2px 6px;font-size:11px;">.xlsx</a>
                </td>
              </tr>`).join('')}
          </tbody>
        </table>`;
    } catch (err) {
      out.innerHTML = pill(err.message, 'err');
    }
  }

  async function loadMasterKind() {
    const out = $('v70-master-out');
    if (!out) return;
    const kind = $('v70-master-kind')?.value || 'lines';
    const q = ($('v70-master-search')?.value || '').trim();
    const inc = $('v70-master-inactive')?.checked ? 'true' : 'false';
    out.textContent = 'Loading master records...';
    try {
      const qs = new URLSearchParams({ search: q, include_inactive: inc });
      const data = await apiJSON(`/api/v1/ob/masters/${encodeURIComponent(kind)}?${qs.toString()}`);
      const items = data.items || [];
      if (!items.length) {
        out.innerHTML = '<span style="color:#64748b;">No records found for this master table.</span>';
        return;
      }
      out.innerHTML = items.map((it) => {
        const recId = it.id || it.factory_id || it.line_id || it.product_type_id || it.section_id || it.op_code || it.machine_type_id || it.machine_id || it.employee_code || it.reader_id || it.holiday_date || it.epc_hex || it.fault_type_id || '';
        const isActive = it.active !== false;
        return `
          <div style="display:flex;justify-content:space-between;align-items:center;gap:8px;padding:5px 8px;border-bottom:1px solid #e2e8f0;">
            <code style="font-size:11px;white-space:pre-wrap;">${esc(JSON.stringify(it))}</code>
            <button type="button" class="ob-btn secondary" data-m-toggle="${esc(recId)}" data-m-next="${isActive ? 'false' : 'true'}" style="padding:2px 8px;font-size:11px;white-space:nowrap;">
              ${isActive ? esc(t('ob.action.deactivate', 'Deactivate')) : esc(t('ob.action.reactivate', 'Reactivate'))}
            </button>
          </div>`;
      }).join('');

      out.querySelectorAll('[data-m-toggle]').forEach((btn) => {
        btn.addEventListener('click', async () => {
          const id = btn.getAttribute('data-m-toggle');
          const nextActive = btn.getAttribute('data-m-next') === 'true';
          try {
            await apiJSON(`/api/v1/ob/masters/${encodeURIComponent(kind)}`, {
              method: 'PATCH',
              body: JSON.stringify({ id, active: nextActive }),
            });
            await loadMasterKind();
          } catch (err) {
            alert(err.message);
          }
        });
      });
    } catch (err) {
      out.innerHTML = pill(err.message, 'err');
    }
  }

  function bindListAndMasters() {
    if ($('v70-list-refresh')) $('v70-list-refresh').addEventListener('click', loadBulletinList);
    if ($('v70-master-load')) $('v70-master-load').addEventListener('click', loadMasterKind);

    const saveMasterBtn = $('v70-master-save');
    if (saveMasterBtn) {
      saveMasterBtn.addEventListener('click', async () => {
        const kind = $('v70-master-kind')?.value || 'lines';
        const raw = ($('v70-master-json')?.value || '').trim();
        if (!raw) return;
        try {
          const payload = JSON.parse(raw);
          await apiJSON(`/api/v1/ob/masters/${encodeURIComponent(kind)}`, {
            method: 'POST',
            body: JSON.stringify(payload),
          });
          $('v70-master-json').value = '';
          await loadMasterKind();
          await hydrateDropdownMasters();
    if (window.__agiparelOBDoc) applyDocToUnifiedHeader(window.__agiparelOBDoc);
    void loadBulletinList();
        } catch (err) {
          alert(err.message);
        }
      });
    }

    const xlsxFile = $('v70-master-xlsx-file');
    if (xlsxFile) {
      xlsxFile.addEventListener('change', async () => {
        const f = xlsxFile.files && xlsxFile.files[0];
        if (!f) return;
        const kind = $('v70-master-kind')?.value || 'lines';
        try {
          const buf = await f.arrayBuffer();
          const res = await fetch(`/api/v1/ob/masters/import-xlsx?kind=${encodeURIComponent(kind)}`, {
            method: 'POST',
            credentials: 'same-origin',
            headers: { 'Content-Type': 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' },
            body: buf,
          });
          const txt = await res.text();
          if (!res.ok) throw new Error(txt);
          alert(`Excel import complete: ${txt}`);
          await loadMasterKind();
        } catch (err) {
          alert(err.message);
        } finally {
          xlsxFile.value = '';
        }
      });
    }
  }

  async function loadPMInbox() {
    const out = $('v70-inbox-out');
    if (!out) return;
    out.textContent = 'Loading PM approval inbox...';
    try {
      const [inbox, notifs] = await Promise.all([
        apiJSON('/api/v1/ob/approval-inbox'),
        apiJSON('/api/v1/ob/notifications'),
      ]);
      const items = inbox.items || [];
      const unread = notifs.unread_count || 0;
      out.innerHTML = `
        <div style="margin-bottom:6px;">${pill(`Unread Notifications: ${unread}`, unread > 0 ? 'warn' : 'ok')} · Pending Approvals: <strong>${items.length}</strong></div>
        ${items.map((it) => `
          <div style="border:1px solid #cbd5e1;border-radius:8px;padding:8px;margin-bottom:6px;background:#fff;">
            <div style="display:flex;justify-content:space-between;flex-wrap:wrap;gap:6px;">
              <div><strong>${esc(it.bulletin_code || it.style_code)}</strong> · PO ${esc(it.po_number)} · Line ${esc(it.line_id)} · v${esc(it.version_no)} ${pill(it.status, 'warn')}</div>
              <div>${esc(it.valid_from_display)} &rarr; ${esc(it.valid_to_display)}</div>
            </div>
            <div style="margin-top:4px;color:#475569;">Prepared by: <strong>${esc(it.prepared_by || '—')}</strong> ${it.can_caller_approve === false ? pill(it.sod_block_reason || t('ob.msg.sod_blocked'), 'err') : ''}</div>
            <div style="display:flex;gap:6px;margin-top:6px;flex-wrap:wrap;">
              <button type="button" class="ob-btn secondary" data-v70-diff-id="${esc(it.id)}" style="padding:2px 8px;font-size:11px;">Side-by-Side Diff</button>
              <input type="text" data-v70-pm-note="${esc(it.id)}" placeholder="PM comment (required on reject)" style="flex:1;min-width:180px;padding:3px 6px;">
              <button type="button" class="ob-btn primary" data-v70-pm-act="approve" data-v70-pm-id="${esc(it.id)}" ${it.can_caller_approve === false ? 'disabled' : ''} style="padding:2px 8px;font-size:11px;">Approve</button>
              <button type="button" class="ob-btn secondary" data-v70-pm-act="reject" data-v70-pm-id="${esc(it.id)}" style="padding:2px 8px;font-size:11px;">Reject</button>
            </div>
          </div>`).join('') || '<span style="color:#64748b;">Inbox clear.</span>'}`;

      out.querySelectorAll('[data-v70-diff-id]').forEach((btn) => {
        btn.addEventListener('click', async () => {
          const id = btn.getAttribute('data-v70-diff-id');
          const diffEl = $('v70-diff-out');
          if (!diffEl) return;
          try {
            const diff = await apiJSON('/api/v1/ob/change-comparison?bulletin_id=' + encodeURIComponent(id));
            diffEl.innerHTML = `<div style="padding:8px;border:1px solid #cbd5e1;border-radius:8px;background:#f8fafc;"><strong>Side-by-Side Comparison:</strong><pre style="white-space:pre-wrap;font-size:11px;margin:4px 0 0;">${esc(JSON.stringify(diff, null, 2))}</pre></div>`;
          } catch (err) {
            diffEl.innerHTML = pill(err.message, 'err');
          }
        });
      });

      out.querySelectorAll('[data-v70-pm-act]').forEach((btn) => {
        btn.addEventListener('click', async () => {
          const act = btn.getAttribute('data-v70-pm-act');
          const id = btn.getAttribute('data-v70-pm-id');
          const comment = (out.querySelector(`[data-v70-pm-note="${id}"]`)?.value || '').trim();
          if (act === 'reject' && !comment) {
            alert('A rejection comment is mandatory when returning a bulletin.');
            return;
          }
          try {
            const full = await apiJSON('/api/v1/operation-bulletin?id=' + encodeURIComponent(id));
            const doc = full.bulletin || full;
            await apiJSON('/api/v1/operation-bulletin', {
              method: 'POST',
              body: JSON.stringify({ ...doc, id, action: act, review_comment: comment }),
            });
            await loadPMInbox();
          } catch (err) {
            alert(err.message);
          }
        });
      });
    } catch (err) {
      out.innerHTML = pill(err.message, 'err');
    }
  }

  async function loadLineCalendar24() {
    const out = $('v70-cal24-out');
    if (!out) return;
    const lid = ($('v70-cal-line')?.value || 'LINE-01').trim();
    out.textContent = 'Loading 24-hour line calendar...';
    try {
      const cal = await apiJSON('/api/v1/ob/line-calendar?line_id=' + encodeURIComponent(lid));
      const slot = cal.first_free_by_line && cal.first_free_by_line[lid];
      if ($('v70-cal24-slot')) {
        $('v70-cal24-slot').textContent = slot ? `Next Free Slot on ${lid}: ${slot.display}` : '';
      }
      const blocks = cal.blocks || [];
      if (!blocks.length) {
        out.innerHTML = '<span style="color:#64748b;">No provisional holds or firm blocks on this line.</span>';
        return;
      }
      out.innerHTML = blocks.map((b) => `
        <div style="padding:5px 8px;border-bottom:1px solid #e2e8f0;display:flex;justify-content:space-between;flex-wrap:wrap;gap:6px;">
          <span><strong>${esc(b.style_code)}</strong> (PO ${esc(b.po_number)}) · ${pill(b.block_level, b.block_level === 'FIRM_BLOCK' ? 'err' : 'warn')}</span>
          <span>${esc(fmtDDMMYYYY24(b.start))} &rarr; ${esc(fmtDDMMYYYY24(b.end))}</span>
        </div>`).join('');
    } catch (err) {
      out.innerHTML = pill(err.message, 'err');
    }
  }

  function bindInboxAndCalendar() {
    if ($('v70-inbox-load')) $('v70-inbox-load').addEventListener('click', loadPMInbox);
    if ($('v70-cal24-load')) $('v70-cal24-load').addEventListener('click', loadLineCalendar24);

    const absBtn = $('v70-absent-suggest-btn');
    if (absBtn) {
      absBtn.addEventListener('click', async () => {
        const doc = window.__agiparelOBDoc || {};
        const opId = ($('v70-absent-op-id')?.value || '').trim();
        if (!doc.id || !opId) {
          alert('Load a saved bulletin and enter the absent Operator ID.');
          return;
        }
        try {
          const res = await apiJSON(`/api/v1/ob/absent-operator-suggestions?bulletin_id=${encodeURIComponent(doc.id)}&absent_operator_id=${encodeURIComponent(opId)}`);
          const diffEl = $('v70-diff-out');
          if (diffEl) {
            diffEl.innerHTML = `<div style="padding:8px;border:1px solid #cbd5e1;border-radius:8px;background:#f8fafc;"><strong>Ranked Replacement Operators:</strong><pre style="white-space:pre-wrap;font-size:11px;margin:4px 0 0;">${esc(JSON.stringify(res, null, 2))}</pre></div>`;
          }
        } catch (err) {
          alert(err.message);
        }
      });
    }
  }

  async function loadLiveProduction() {
    const out = $('v70-live-out');
    if (!out) return;
    const lid = ($('v70-live-line')?.value || 'LINE-01').trim();
    try {
      const live = await apiJSON('/api/v1/ob/live-production?line_id=' + encodeURIComponent(lid));
      if (!live.bulletin_id) {
        out.innerHTML = `<span style="color:#64748b;">No active IN_PRODUCTION or APPROVED bulletin on ${esc(lid)}.</span>`;
        return;
      }
      const ops = live.operations || [];
      out.innerHTML = `
        <div style="display:flex;gap:10px;flex-wrap:wrap;margin-bottom:8px;">
          ${pill(`Line: ${live.line_id}`, 'info')}
          ${pill(`Progress: ${live.cumulative_output || 0} / ${live.planned_cut_qty || 0} pcs (${(live.progress_pct || 0).toFixed(1)}%)`, 'ok')}
          ${pill(`Forecast End: ${live.forecast_end_display || '—'}`, live.overrun_detected ? 'err' : 'ok')}
          ${pill(`Line DHU: ${(live.line_dhu_pct || 0).toFixed(2)}%`, (live.line_dhu_pct || 0) > 3 ? 'err' : 'ok')}
          ${pill(`Open Alterations: ${live.open_alterations_count || 0}`, (live.open_alterations_count || 0) > 0 ? 'warn' : 'ok')}
        </div>
        <table style="width:100%;border-collapse:collapse;">
          <thead>
            <tr style="background:#f8fafc;text-align:left;border-bottom:1px solid #cbd5e1;">
              <th style="padding:4px;">Op</th><th>Description</th><th>Operator</th><th>Actual / Hr</th><th>Target / Hr</th><th>Status</th>
            </tr>
          </thead>
          <tbody>
            ${ops.map((o) => `
              <tr style="border-bottom:1px solid #e2e8f0;${o.below_target ? 'background:#fef2f2;' : ''}">
                <td style="padding:4px;font-weight:600;">${esc(o.operation_id)}</td>
                <td>${esc(o.description)}</td>
                <td>${esc(o.operator_id || '—')}</td>
                <td>${esc(o.actual_per_hour || 0)}</td>
                <td>${esc(o.target_per_hour || 0)}</td>
                <td>${o.below_target ? pill('BELOW TARGET', 'err') : pill('ON TARGET', 'ok')}</td>
              </tr>`).join('')}
          </tbody>
        </table>`;
    } catch (err) {
      out.innerHTML = pill(err.message, 'err');
    }
  }

  async function loadAlterationsAndDHU() {
    const out = $('v70-shopfloor-out');
    if (!out) return;
    try {
      const [alts, dhu] = await Promise.all([
        apiJSON('/api/v1/ob/alterations'),
        apiJSON('/api/v1/ob/dhu'),
      ]);
      const list = alts.alterations || [];
      out.innerHTML = `
        <div style="margin-bottom:6px;"><strong>Open &amp; Active Alterations (${list.length}):</strong></div>
        ${list.map((a) => `
          <div style="display:flex;justify-content:space-between;align-items:center;gap:6px;padding:5px 8px;border-bottom:1px solid #e2e8f0;">
            <span><strong>${esc(a.operation_id)}</strong> · Operator ${esc(a.operator_id)} · Tag ${esc(a.tag_id)} · ${esc(a.fault_description)} ${pill(a.status, a.status === 'CLOSED' ? 'ok' : 'warn')}</span>
            <div style="display:flex;gap:4px;">
              <button type="button" class="ob-btn secondary" data-alt-act="hand_back" data-alt-id="${esc(a.id)}" style="padding:2px 6px;font-size:11px;">Hand Back (Op)</button>
              <button type="button" class="ob-btn primary" data-alt-act="close" data-alt-id="${esc(a.id)}" style="padding:2px 6px;font-size:11px;">Manual Pass Close (Checker)</button>
            </div>
          </div>`).join('') || '<span style="color:#64748b;">No open alterations.</span>'}
        <div style="margin-top:8px;"><strong>DHU Summary (Hourly / Daily / Bulletin):</strong><pre style="white-space:pre-wrap;font-size:11px;background:#f8fafc;padding:6px;border-radius:6px;">${esc(JSON.stringify(dhu, null, 2))}</pre></div>`;

      out.querySelectorAll('[data-alt-act]').forEach((btn) => {
        btn.addEventListener('click', async () => {
          const action = btn.getAttribute('data-alt-act');
          const id = btn.getAttribute('data-alt-id');
          try {
            await apiJSON('/api/v1/ob/alterations', {
              method: 'POST',
              body: JSON.stringify({ id, action, manual_pass_tap: true, checker_id: sessionState.user_id }),
            });
            await loadAlterationsAndDHU();
          } catch (err) {
            alert(err.message);
          }
        });
      });
    } catch (err) {
      out.innerHTML = pill(err.message, 'err');
    }
  }

  async function loadUsersAndAudit() {
    const out = $('v70-admin-out');
    if (!out) return;
    try {
      const [users, audit] = await Promise.all([
        apiJSON('/api/v1/ob/users'),
        apiJSON('/api/v1/ob/audit'),
      ]);
      out.innerHTML = `
        <div style="margin-bottom:8px;"><strong>Configured Users (${users.count || 0}):</strong>
          <pre style="white-space:pre-wrap;font-size:11px;background:#f8fafc;padding:6px;border-radius:6px;">${esc(JSON.stringify(users.users || [], null, 2))}</pre>
        </div>
        <div><strong>Field-Level Audit Trail (${audit.count || 0}):</strong>
          <pre style="white-space:pre-wrap;font-size:11px;background:#f8fafc;padding:6px;border-radius:6px;">${esc(JSON.stringify((audit.entries || []).slice(0, 25), null, 2))}</pre>
        </div>`;
    } catch (err) {
      out.innerHTML = pill(err.message, 'err');
    }
  }

  function bindLiveShopfloorAndAdmin() {
    if ($('v70-live-refresh')) $('v70-live-refresh').addEventListener('click', loadLiveProduction);
    const autoCb = $('v70-live-auto');
    if (autoCb) {
      const syncTimer = () => {
        if (liveTimer) { clearInterval(liveTimer); liveTimer = null; }
        if (autoCb.checked) {
          liveTimer = setInterval(() => {
            const pane = document.querySelector('[data-v70-pane="live"]');
            if (pane && !pane.hidden) void loadLiveProduction();
          }, 60000);
        }
      };
      autoCb.addEventListener('change', syncTimer);
      syncTimer();
    }

    ['v70-overrun-propose', 'v70-overrun-approve'].forEach((btnId) => {
      const btn = $(btnId);
      if (!btn) return;
      btn.addEventListener('click', async () => {
        const doc = window.__agiparelOBDoc || {};
        if (!doc.id) { alert('Load a saved bulletin first.'); return; }
        const act = btnId === 'v70-overrun-approve' ? 'approve' : 'propose';
        try {
          const res = await apiJSON('/api/v1/ob/overrun', {
            method: 'POST',
            body: JSON.stringify({
              bulletin_id: doc.id,
              action: act,
              option: $('v70-overrun-opt')?.value || 'SHIFT_AND_CASCADE',
              new_planned_end: $('v70-overrun-end')?.value || '',
              comment: $('v70-overrun-comment')?.value || '',
            }),
          });
          alert(`Overrun ${act} recorded: ${JSON.stringify(res)}`);
        } catch (err) {
          alert(err.message);
        }
      });
    });

    const chkBtn = $('v70-chk-pass-tap');
    if (chkBtn) {
      chkBtn.addEventListener('click', async () => {
        const doc = window.__agiparelOBDoc || {};
        try {
          const res = await apiJSON('/api/v1/ob/checker/inspect', {
            method: 'POST',
            body: JSON.stringify({
              bulletin_id: doc.id || '',
              line_id: $('v70-line-sel')?.value || '',
              operation_id: ($('v70-chk-op')?.value || '').trim(),
              operator_id: ($('v70-chk-optr')?.value || '').trim(),
              checker_id: sessionState.user_id,
              tag_id: ($('v70-chk-tag')?.value || '').trim(),
              manual_pass_tap: true,
              pieces_checked: Number($('v70-chk-pcs')?.value) || 0,
              defects_found: Number($('v70-chk-def')?.value) || 0,
              fault_type_id: $('v70-chk-fault')?.value || '',
            }),
          });
          alert(`Inspection recorded (production credit preserved): DHU ${res.dhu_pct}%`);
          await loadAlterationsAndDHU();
        } catch (err) {
          alert(err.message);
        }
      });
    }

    const usrSave = $('v70-usr-save');
    if (usrSave) {
      usrSave.addEventListener('click', async () => {
        const uid = ($('v70-usr-id')?.value || '').trim();
        if (!uid) return;
        try {
          await apiJSON('/api/v1/ob/users', {
            method: 'POST',
            body: JSON.stringify({
              user_id: uid,
              display_name: ($('v70-usr-name')?.value || uid).trim(),
              roles: ($('v70-usr-roles')?.value || 'VIEWER').split(',').map((s) => s.trim()).filter(Boolean),
              allowed_factory_ids: ($('v70-usr-facs')?.value || 'FAC-01').split(',').map((s) => s.trim()).filter(Boolean),
              active: true,
            }),
          });
          await loadUsersAndAudit();
        } catch (err) {
          alert(err.message);
        }
      });
    }
    if ($('v70-audit-load')) $('v70-audit-load').addEventListener('click', loadUsersAndAudit);
  }

  // Enforce capable machine-type filtering & intra-bulletin reader uniqueness in existing OB modals/rows
  function enforceCapableMachinesAndUniqueReaders() {
    const doc = window.__agiparelOBDoc;
    if (!doc || !Array.isArray(doc.operations)) return;

    // 1. Block assigning the same physical reader to two different workstations in one bulletin
    const opsBody = $('ob-ops-tbody');
    if (opsBody) {
      const usedReaders = new Set();
      doc.operations.forEach((op) => {
        const r = String(op.reader_id || '').trim().toUpperCase();
        if (r) usedReaders.add(r);
      });
      opsBody.querySelectorAll('select').forEach((sel) => {
        const curVal = String(sel.value || '').trim().toUpperCase();
        for (const opt of sel.options) {
          const v = String(opt.value || '').trim().toUpperCase();
          if (v && v !== curVal && usedReaders.has(v)) {
            opt.disabled = true;
          }
        }
      });
    }

    // 2. Filter Workstation/Machine modal (#ob-wa-tbody) to capable machine types
    const waBody = $('ob-wa-tbody');
    if (waBody) {
      const activeIdx = typeof window.__agiparelAllocTargetIdx === 'number' ? window.__agiparelAllocTargetIdx : -1;
      const targetOp = activeIdx >= 0 ? doc.operations[activeIdx] : null;
      const reqType = targetOp ? String(targetOp.machine_type || '').trim().toUpperCase() : '';
      if (reqType && reqType !== 'MANUAL' && reqType !== 'HELPER') {
        waBody.querySelectorAll('tr').forEach((tr) => {
          const cb = tr.querySelector('input[type="checkbox"], input[type="radio"]');
          const txt = (tr.textContent || '').toUpperCase();
          if (!txt.includes(reqType) && !(cb && cb.checked)) {
            tr.style.display = 'none';
          }
        });
      }
    }
  }

  window.addEventListener('agiparel:ob-synced', (ev) => {
    applyDocToUnifiedHeader(ev.detail || window.__agiparelOBDoc || {});
  });

  document.addEventListener('DOMContentLoaded', async () => {
    await loadI18nAndSession();
    mountV70Workspace();
    await hydrateDropdownMasters();
    ['ob-ops-tbody', 'ob-wa-tbody'].forEach((id) => {
      const el = $(id);
      if (el) new MutationObserver(() => enforceCapableMachinesAndUniqueReaders()).observe(el, { childList: true });
    });
  });
})();
