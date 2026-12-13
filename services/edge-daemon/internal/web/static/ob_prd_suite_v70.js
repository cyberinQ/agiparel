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
    wrap.open = true;
    wrap.className = 'no-print';
    wrap.style.cssText = 'margin:12px 0;border:1px solid #cbd5e1;border-radius:10px;background:#ffffff;padding:10px 14px;box-shadow:0 1px 2px rgba(15,23,42,0.04);';

    wrap.innerHTML = `
      <summary style="cursor:pointer;font-weight:700;font-size:13px;color:#0f172a;display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:8px;">
        <span id="v70-suite-title">${esc(t('ob.suite.title', 'Operation Bulletin PRD Suite (v70)'))}</span>
        <span id="v70-session-chip" style="font-size:11px;font-weight:500;color:#475569;"></span>
      </summary>
      <div style="margin-top:10px;">
        <div id="v70-tabs" style="display:flex;gap:6px;flex-wrap:wrap;border-bottom:1px solid #e2e8f0;padding-bottom:8px;margin-bottom:10px;">
          <button type="button" class="ob-btn primary" data-v70-tab="header">${esc(t('ob.tab.header', 'Header & Lifecycle'))}</button>
          <button type="button" class="ob-btn secondary" data-v70-tab="list">${esc(t('ob.tab.list', 'Bulletin List'))}</button>
          <button type="button" class="ob-btn secondary" data-v70-tab="masters">${esc(t('ob.tab.masters', 'Master Data (13)'))}</button>
          <button type="button" class="ob-btn secondary" data-v70-tab="inbox">${esc(t('ob.tab.inbox', 'PM Inbox & Diff'))}</button>
          <button type="button" class="ob-btn secondary" data-v70-tab="calendar">${esc(t('ob.tab.calendar', '24h Line Calendar'))}</button>
          <button type="button" class="ob-btn secondary" data-v70-tab="live">${esc(t('ob.tab.live', 'Live Line & Overruns'))}</button>
          <button type="button" class="ob-btn secondary" data-v70-tab="shopfloor">${esc(t('ob.tab.shopfloor', 'NFC Joins & Checker/DHU'))}</button>
          <button type="button" class="ob-btn secondary" data-v70-tab="admin">${esc(t('ob.tab.admin', 'Users & Audit Trail'))}</button>
        </div>

        <!-- TAB 1: Unified PRD Header & 7-State Lifecycle -->
        <div data-v70-pane="header">
          <div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(145px,1fr));gap:8px;font-size:12px;">
            <label>Bulletin ID<input id="v70-bul-code" type="text" readonly placeholder="BUL-YYYY-NNNN" style="width:100%;background:#f8fafc;"></label>
            <label>Factory<select id="v70-factory-sel" style="width:100%;"></select></label>
            <label>Primary Line<select id="v70-line-sel" style="width:100%;"></select></label>
            <label>Product Type<select id="v70-ptype-sel" style="width:100%;"></select></label>
            <label>Order Qty (pcs)<input id="v70-hdr-order-qty" type="number" min="1" value="1000" style="width:100%;"></label>
            <label>Cutting Allow %<input id="v70-hdr-cut-allow" type="number" step="0.1" value="2.0" style="width:100%;"></label>
            <label>Planned Cut Qty<input id="v70-hdr-cut-qty" type="number" readonly style="width:100%;background:#f8fafc;font-weight:600;"></label>
            <label>Target / Day<input id="v70-hdr-tgt-day" type="number" min="1" value="500" style="width:100%;"></label>
            <label>Target / Hr<input id="v70-hdr-tgt-hr" type="text" readonly style="width:100%;background:#f8fafc;font-weight:600;"></label>
            <label>Start-up Hrs<input id="v70-hdr-startup" type="number" step="0.5" value="2" style="width:100%;"></label>
            <label>Working Hrs / Day<input id="v70-hdr-work-hrs" type="text" readonly value="8.0" style="width:100%;background:#f8fafc;"></label>
            <label>Total Planned Hrs<input id="v70-hdr-total-hrs" type="text" readonly style="width:100%;background:#f8fafc;font-weight:600;"></label>
            <label>Delivery Date<input id="v70-hdr-delivery" type="datetime-local" style="width:100%;"></label>
          </div>
          <div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap;margin-top:10px;padding-top:8px;border-top:1px solid #e2e8f0;">
            <button type="button" class="ob-btn secondary" id="v70-btn-pull-holidays">Pull Factory Holidays</button>
            <button type="button" class="ob-btn secondary" id="v70-btn-next-slot">Default Start to Line's Next Free Slot</button>
            <button type="button" class="ob-btn primary" data-v70-lifecycle="submit">${esc(t('ob.action.submit', 'Submit Bulletin'))}</button>
            <button type="button" class="ob-btn secondary" data-v70-lifecycle="propose_change">${esc(t('ob.action.propose_change', 'Propose Change'))}</button>
            <button type="button" class="ob-btn secondary" data-v70-lifecycle="withdraw">${esc(t('ob.action.withdraw', 'Withdraw'))}</button>
            <button type="button" class="ob-btn secondary" data-v70-lifecycle="cancel">${esc(t('ob.action.cancel', 'Cancel Bulletin'))}</button>
            <button type="button" class="ob-btn secondary" data-v70-lifecycle="complete">${esc(t('ob.action.complete', 'Mark Complete'))}</button>
            <span id="v70-hdr-status" style="font-size:12px;"></span>
          </div>
        </div>

        <!-- TAB 2: Screen 2 - Bulletin List with Status, Line & Date Filters -->
        <div data-v70-pane="list" hidden>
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

  function recalcUnifiedHeader() {
    const oq = Math.max(0, Number($('v70-hdr-order-qty')?.value) || 0);
    const allow = Math.max(0, Number($('v70-hdr-cut-allow')?.value) || 0);
    const cutQty = Math.ceil(oq * (1 + allow / 100));
    const tgtDay = Math.max(1, Number($('v70-hdr-tgt-day')?.value) || 500);
    const workHrs = Math.max(0.5, Number($('v70-hdr-work-hrs')?.value) || 8.0);
    const startup = Math.max(0, Number($('v70-hdr-startup')?.value) || 0);
    const tgtHr = (tgtDay / workHrs).toFixed(1);
    const totalHrs = cutQty > 0 ? Math.ceil((cutQty / tgtDay) * workHrs + startup) : 0;

    if ($('v70-hdr-cut-qty')) $('v70-hdr-cut-qty').value = String(cutQty);
    if ($('v70-hdr-tgt-hr')) $('v70-hdr-tgt-hr').value = tgtHr;
    if ($('v70-hdr-total-hrs')) $('v70-hdr-total-hrs').value = String(totalHrs);

    if ($('inp-order-qty')) $('inp-order-qty').value = String(oq);
    if ($('inp-planned-target')) $('inp-planned-target').value = String(tgtDay);
  }

  function bindHeaderAndLifecycle() {
    ['v70-hdr-order-qty', 'v70-hdr-cut-allow', 'v70-hdr-tgt-day', 'v70-hdr-startup'].forEach((id) => {
      const el = $(id);
      if (el) el.addEventListener('input', recalcUnifiedHeader);
    });
    recalcUnifiedHeader();

    const pullHolBtn = $('v70-btn-pull-holidays');
    if (pullHolBtn) {
      pullHolBtn.addEventListener('click', async () => {
        try {
          const res = await apiJSON('/api/v1/ob/masters/holidays');
          const dates = (res.items || []).filter((h) => h.active !== false).map((h) => h.holiday_date).filter(Boolean);
          if ($('v69-holidays')) $('v69-holidays').value = dates.join(',');
          if ($('v70-hdr-status')) $('v70-hdr-status').innerHTML = pill(`Pulled ${dates.length} factory holiday(s)`, 'ok');
        } catch (err) {
          if ($('v70-hdr-status')) $('v70-hdr-status').innerHTML = pill(err.message, 'err');
        }
      });
    }

    const nextSlotBtn = $('v70-btn-next-slot');
    if (nextSlotBtn) {
      nextSlotBtn.addEventListener('click', async () => {
        const lid = ($('v70-line-sel')?.value || $('v70-cal-line')?.value || 'LINE-01').trim();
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
              line_id: $('v70-line-sel')?.value || 'LINE-01',
              product_type: $('v70-ptype-sel')?.value || '',
              order_qty: Number($('v70-hdr-order-qty')?.value) || doc.order_qty || 0,
              planned_target_per_day: Number($('v70-hdr-tgt-day')?.value) || doc.planned_target_per_day || 0,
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
    const loadSel = async (kind, selId, codeKey, nameKey, fallbackVal) => {
      const el = $(selId);
      if (!el) return;
      try {
        const res = await apiJSON('/api/v1/ob/masters/' + kind);
        const items = (res.items || []).filter((x) => x.active !== false);
        if (!items.length && fallbackVal) {
          el.innerHTML = `<option value="${esc(fallbackVal)}">${esc(fallbackVal)}</option>`;
          return;
        }
        el.innerHTML = items.map((it) => {
          const c = it[codeKey] || it.code || it.id || fallbackVal;
          const n = it[nameKey] || it.name || c;
          return `<option value="${esc(c)}">${esc(c)} — ${esc(n)}</option>`;
        }).join('');
      } catch {
        if (fallbackVal) el.innerHTML = `<option value="${esc(fallbackVal)}">${esc(fallbackVal)}</option>`;
      }
    };
    await Promise.all([
      loadSel('factories', 'v70-factory-sel', 'factory_id', 'name', 'FAC-01'),
      loadSel('lines', 'v70-line-sel', 'line_id', 'name', 'LINE-01'),
      loadSel('product-types', 'v70-ptype-sel', 'product_type_id', 'name', 'SHIRT'),
      loadSel('fault-types', 'v70-chk-fault', 'fault_type_id', 'description', 'SKIPPED_STITCH'),
    ]);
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
              line_id: $('v70-line-sel')?.value || 'LINE-01',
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
    const d = ev.detail || {};
    if ($('v70-bul-code')) $('v70-bul-code').value = d.bulletin_code || (d.id ? 'BUL-' + String(d.id).slice(0, 8).toUpperCase() : '');
    if (d.factory_id && $('v70-factory-sel')) $('v70-factory-sel').value = d.factory_id;
    if (d.line_id && $('v70-line-sel')) $('v70-line-sel').value = d.line_id;
    if (d.product_type && $('v70-ptype-sel')) $('v70-ptype-sel').value = d.product_type;
    if (Number(d.order_qty) > 0 && $('v70-hdr-order-qty')) $('v70-hdr-order-qty').value = String(d.order_qty);
    if (Number(d.planned_target_per_day) > 0 && $('v70-hdr-tgt-day')) $('v70-hdr-tgt-day').value = String(d.planned_target_per_day);
    recalcUnifiedHeader();
    enforceCapableMachinesAndUniqueReaders();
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
