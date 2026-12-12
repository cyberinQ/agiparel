// Author: Sunil Jain, CyberinQ LLC — End-to-End Reusable Physical RFID Lifecycle, Reconfiguration & Movement Controller.
(() => {
  'use strict';
  const $ = id => document.getElementById(id);
  if (!$('rfid-pool-body')) return;

  const EPC_RE = /^[0-9A-F]{8,64}$/;
  const STORE_KEY = 'agiparel:rfid-lifecycle:v1';
  let tags = {};
  let events = [];
  let bulletins = [];

  function normEPC(raw) {
    return String(raw || '').trim().toUpperCase().replace(/[^0-9A-F]/g, '');
  }

  function defaultUOM(targetType) {
    const t = String(targetType || '').toUpperCase();
    if (t === 'ROLL') return 'M';
    if (t === 'CARTON') return 'BOX';
    return 'PCS';
  }

  function persistLocal() {
    if (typeof localStorage === 'undefined') return;
    try { localStorage.setItem(STORE_KEY, JSON.stringify({ tags, events: events.slice(0, 500) })); } catch {}
  }

  function pushWorkbenchFallback() {
    if (typeof fetch !== 'function') return;
    fetch('/api/v1/workbench/rfid-tags', {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ tags })
    }).catch(() => {});
  }

  function sendLedgerAction(payload) {
    if (typeof fetch !== 'function') return;
    fetch('/api/v1/rfid/ledger', {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload)
    })
      .then(async r => {
        if (!r) return;
        if (!r.ok) {
          const msg = await r.text().catch(() => '');
          if (msg) setStatus(`Server sync note (${r.status}): ${msg}`, true);
          syncFromServer();
          return;
        }
        const out = await r.json().catch(() => null);
        if (out && out.warning) setStatus(`Saved with note: ${out.warning}`, false);
        syncFromServer();
      })
      .catch(() => { pushWorkbenchFallback(); });
  }

  function syncFromServer() {
    if (typeof fetch !== 'function') return;
    fetch('/api/v1/rfid/ledger', { credentials: 'same-origin', cache: 'no-store' })
      .then(r => (r && r.ok ? r.json() : null))
      .then(data => {
        if (data && Array.isArray(data.tags)) {
          const serverMap = {};
          for (const t of data.tags) {
            serverMap[t.epc] = t;
          }
          if (Object.keys(serverMap).length > 0 || Object.keys(tags).length === 0) {
            tags = serverMap;
          } else {
            tags = { ...tags, ...serverMap };
          }
          if (Array.isArray(data.events) && data.events.length > 0) {
            events = data.events.map(ev => ({
              ts: ev.recorded_at || new Date().toISOString(),
              action: ev.event_type,
              epcs: (ev.related_epcs && ev.related_epcs.length) ? ev.related_epcs.join(', ') : ev.epc,
              details: [
                ev.reason,
                ev.operation_id ? `Op ${ev.operation_id}` : '',
                ev.reader_id ? `Reader ${ev.reader_id}` : '',
                ev.zone ? `Zone ${ev.zone}` : '',
                ev.actor_id ? `by ${ev.actor_id}` : ''
              ].filter(Boolean).join(' · ')
            }));
          }
          if (Array.isArray(data.bulletins)) {
            bulletins = data.bulletins;
            populateBulletinDropdowns();
          }
          persistLocal();
          render();
          return;
        }
        // Fallback to legacy workbench endpoint if migration 0022 is absent
        return fetch('/api/v1/workbench/rfid-tags', { credentials: 'same-origin', cache: 'no-store' })
          .then(r => (r && r.ok ? r.json() : null))
          .then(wb => {
            if (wb && wb.persisted && wb.tags && Object.keys(wb.tags).length > 0) {
              tags = { ...tags, ...wb.tags };
              persistLocal();
              render();
            }
          });
      })
      .catch(() => {});
  }

  function hydrate() {
    if (typeof localStorage === 'undefined') return;
    try {
      const saved = JSON.parse(localStorage.getItem(STORE_KEY) || 'null');
      if (saved && typeof saved === 'object') {
        if (saved.tags && typeof saved.tags === 'object') tags = saved.tags;
        if (Array.isArray(saved.events)) events = saved.events;
      }
    } catch {}
  }

  function setStatus(msg, isErr = false) {
    const el = $('rfid-status');
    if (!el) return;
    el.textContent = msg;
    el.style.color = isErr ? '#b91c1c' : '#1e5869';
  }

  function logEvent(action, epcs, details) {
    events.unshift({
      ts: new Date().toISOString(),
      action,
      epcs: Array.isArray(epcs) ? epcs.join(', ') : String(epcs),
      details
    });
  }

  function activateTab(tabId) {
    if (typeof document.querySelectorAll !== 'function') return;
    document.querySelectorAll('.tab-btn').forEach(b => {
      b.classList.toggle('active', b.dataset && b.dataset.tab === tabId);
    });
    document.querySelectorAll('.tab-pane').forEach(p => { p.hidden = true; });
    const pane = $(tabId);
    if (pane) pane.hidden = false;
  }

  function populateBulletinDropdowns() {
    for (const id of ['map-bulletin', 'edit-bulletin', 'scan-bulletin']) {
      const sel = $(id);
      if (!sel) continue;
      const prev = sel.value;
      sel.replaceChildren();
      const blank = document.createElement('option');
      blank.value = '';
      blank.textContent = id === 'scan-bulletin' ? '— Select Bulletin —' : '— Optional Bulletin —';
      sel.appendChild(blank);
      for (const b of bulletins) {
        const o = document.createElement('option');
        o.value = b.id;
        o.textContent = `${b.style_code}${b.po_number ? ' · PO ' + b.po_number : ''} (v${b.version_no} · ${b.status})`;
        if (b.id === prev) o.selected = true;
        sel.appendChild(o);
      }
    }
    populateScanOperations();
  }

  function populateScanOperations() {
    const bulSel = $('scan-bulletin');
    const opSel = $('scan-op');
    if (!bulSel || !opSel) return;
    const b = bulletins.find(x => x.id === bulSel.value);
    opSel.replaceChildren();
    const blank = document.createElement('option');
    blank.value = '';
    blank.textContent = b ? '— Select Bulletin Operation / Reader —' : '— Select Bulletin first (or type Reader ID) —';
    opSel.appendChild(blank);
    if (!b || !Array.isArray(b.operations)) return;
    for (const op of b.operations) {
      const o = document.createElement('option');
      o.value = op.operation_id;
      o.textContent = `${op.operation_id} · ${op.description}${op.reader_id ? ' [' + op.reader_id + ']' : ''} (${op.section})`;
      opSel.appendChild(o);
    }
  }

  function openEditForTag(t) {
    if (!t) return;
    if ($('edit-epc')) $('edit-epc').value = t.epc || '';
    if ($('edit-tag-type')) $('edit-tag-type').value = t.tag_type || 'UHF_BUNDLE';
    if ($('edit-reusable')) $('edit-reusable').checked = t.reusable !== false;
    if ($('edit-human')) $('edit-human').value = t.human_code || '';
    if ($('edit-target-type')) $('edit-target-type').value = t.target_type || 'BUNDLE';
    if ($('edit-target-id')) $('edit-target-id').value = t.target_id || '';
    if ($('edit-po')) $('edit-po').value = t.po_number || '';
    if ($('edit-style')) $('edit-style').value = t.style_code || '';
    if ($('edit-color')) $('edit-color').value = t.color_code || '';
    if ($('edit-size')) $('edit-size').value = t.size_code || '';
    if ($('edit-qty')) $('edit-qty').value = t.qty != null ? String(t.qty) : '';
    if ($('edit-uom')) $('edit-uom').value = t.uom || defaultUOM(t.target_type);
    if ($('edit-zone')) $('edit-zone').value = t.zone || 'FLOOR';
    if ($('edit-bulletin')) $('edit-bulletin').value = t.bulletin_id || '';
    if ($('edit-mode')) $('edit-mode').value = t.tracking_mode || 'BUNDLE_ALONE';
    if ($('edit-reason')) $('edit-reason').value = '';
    activateTab('pane-edit');
    setStatus(`Loaded ${t.epc} into Edit / Reassign. Save changes in-place or click Reassign Tag for the next reuse cycle.`, false);
  }

  function openScanForTag(t) {
    if (!t) return;
    if ($('scan-epc')) $('scan-epc').value = t.epc || '';
    if ($('scan-bulletin') && t.bulletin_id) {
      $('scan-bulletin').value = t.bulletin_id;
      populateScanOperations();
    }
    if ($('scan-reader')) $('scan-reader').value = t.current_reader_id || '';
    if ($('scan-station')) $('scan-station').value = t.current_station_id || '';
    if ($('scan-zone')) $('scan-zone').value = t.zone || '';
    if ($('scan-mode')) $('scan-mode').value = t.tracking_mode || 'BUNDLE_ALONE';
    if ($('scan-qty')) $('scan-qty').value = '';
    activateTab('pane-scan');
    setStatus(`Ready to record physical scan & count for ${t.epc} (${t.target_type} ${t.target_id}).`, false);
  }

  function render() {
    const all = Object.values(tags);
    const unused = all.filter(t => t.status === 'UNUSED').length;
    const mapped = all.filter(t => t.status === 'MAPPED').length;
    const retired = all.filter(t => t.status === 'FAULTY' || t.status === 'RETIRED').length;

    $('kpi-total').textContent = String(all.length);
    $('kpi-unused').textContent = String(unused);
    $('kpi-mapped').textContent = String(mapped);
    $('kpi-retired').textContent = String(retired);
    $('kpi-events').textContent = String(events.length);
    $('rfid-export').disabled = events.length === 0;

    // Material summary strip (Rolls, Trims, Bundles, Sub-Assemblies, Garments, Cartons, Total Cycles)
    const matStrip = $('rfid-material-strip');
    if (matStrip) {
      matStrip.replaceChildren();
      const byType = {};
      const qtyByType = {};
      let totalCycles = 0;
      for (const t of all) {
        totalCycles += Number(t.cycles || 0);
        if (t.status === 'MAPPED' && t.target_type) {
          byType[t.target_type] = (byType[t.target_type] || 0) + 1;
          qtyByType[t.target_type] = (qtyByType[t.target_type] || 0) + (Number(t.qty) || 0);
        }
      }
      const order = ['ROLL', 'TRIM', 'BUNDLE', 'SUB_ASSEMBLY', 'GARMENT', 'CARTON', 'TROLLEY', 'ASSET'];
      for (const k of order) {
        const cnt = byType[k] || 0;
        const q = qtyByType[k] || 0;
        if (cnt > 0 || ['ROLL', 'TRIM', 'BUNDLE', 'GARMENT', 'CARTON'].includes(k)) {
          const sp = document.createElement('span');
          sp.className = 'mat-chip';
          sp.textContent = `${k}: ${cnt}${q > 0 ? ` (${Math.round(q * 100) / 100})` : ''}`;
          matStrip.appendChild(sp);
        }
      }
      const cyc = document.createElement('span');
      cyc.className = 'mat-chip';
      cyc.textContent = `Total Reuse Cycles: ${totalCycles}`;
      matStrip.appendChild(cyc);
    }

    const q = ($('rfid-search')?.value || '').trim().toLowerCase();
    const stFilter = $('rfid-filter-status')?.value || 'ALL';
    const tgtFilter = $('rfid-filter-target')?.value || 'ALL';
    const tbody = $('rfid-pool-body');
    tbody.replaceChildren();

    const filtered = all.filter(t => {
      if (stFilter !== 'ALL' && t.status !== stFilter) return false;
      if (tgtFilter !== 'ALL' && t.target_type !== tgtFilter) return false;
      if (q) {
        const hay = `${t.epc} ${t.human_code || ''} ${t.target_type || ''} ${t.target_id || ''} ${t.po_number || ''} ${t.style_code || ''} ${t.zone || ''} ${t.current_reader_id || ''} ${t.current_operation_id || ''}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });

    for (const t of filtered) {
      const tr = document.createElement('tr');
      const locParts = [t.zone || '—', t.current_reader_id || '', t.current_operation_id || ''].filter(Boolean);
      const targetStr = t.target_id
        ? `${t.target_type}: ${t.target_id}${t.color_code || t.size_code ? ' (' + [t.color_code, t.size_code].filter(Boolean).join('/') + ')' : ''}`
        : '—';
      const poStyle = [t.po_number, t.style_code].filter(Boolean).join(' · ') || '—';
      const qtyStr = t.qty != null ? `${t.qty} ${t.uom || defaultUOM(t.target_type)}` : '—';
      const cols = [
        t.human_code ? `${t.epc} (${t.human_code})` : t.epc,
        t.tag_type || 'UHF_BUNDLE',
        t.status,
        targetStr,
        poStyle,
        qtyStr,
        locParts.join(' · '),
        (t.parents && t.parents.length) ? t.parents.join(' + ') : '—',
        String(t.cycles || 0)
      ];
      cols.forEach((v, idx) => {
        const td = document.createElement('td');
        if (idx === 0) td.className = 'mono';
        if (idx === 1) {
          td.textContent = v;
          if (t.reusable !== false) {
            const rp = document.createElement('span');
            rp.className = 'reuse-pill';
            rp.textContent = 'REUSABLE';
            td.appendChild(rp);
          }
        } else if (idx === 2) {
          const sp = document.createElement('span');
          sp.className = `badge st-${t.status}`;
          sp.textContent = v;
          td.appendChild(sp);
        } else {
          td.textContent = v;
        }
        tr.appendChild(td);
      });

      const actTd = document.createElement('td');
      const actWrap = document.createElement('div');
      actWrap.className = 'row-acts';

      const bEdit = document.createElement('button');
      bEdit.type = 'button'; bEdit.className = 'mini'; bEdit.textContent = 'Edit / Reassign';
      bEdit.addEventListener('click', () => openEditForTag(t));
      actWrap.appendChild(bEdit);

      if (t.status === 'MAPPED') {
        const bScan = document.createElement('button');
        bScan.type = 'button'; bScan.className = 'mini'; bScan.textContent = 'Scan Move';
        bScan.addEventListener('click', () => openScanForTag(t));
        actWrap.appendChild(bScan);

        const bRel = document.createElement('button');
        bRel.type = 'button'; bRel.className = 'mini'; bRel.textContent = 'Recycle';
        bRel.addEventListener('click', () => applyReturnOrRecover(t.epc, 'UNUSED', 'Quick recycled to UNUSED pool'));
        actWrap.appendChild(bRel);
      } else if (t.status === 'FAULTY') {
        const bRec = document.createElement('button');
        bRec.type = 'button'; bRec.className = 'mini'; bRec.textContent = 'Recover';
        bRec.addEventListener('click', () => applyReturnOrRecover(t.epc, 'RECOVER', 'Passed bench check; recovered to UNUSED'));
        actWrap.appendChild(bRec);
      }
      actTd.appendChild(actWrap);
      tr.appendChild(actTd);

      tbody.appendChild(tr);
    }

    const abody = $('rfid-audit-body');
    abody.replaceChildren();
    for (const ev of events.slice(0, 80)) {
      const tr = document.createElement('tr');
      [String(ev.ts || '').slice(0, 19).replace('T', ' '), ev.action, ev.epcs, ev.details].forEach((v, idx) => {
        const td = document.createElement('td');
        if (idx === 2) td.className = 'mono';
        td.textContent = v;
        tr.appendChild(td);
      });
      abody.appendChild(tr);
    }
  }

  function commission() {
    const epc = normEPC($('comm-epc').value);
    const tagType = $('comm-type').value;
    const reusable = $('comm-reusable') ? !!$('comm-reusable').checked : !['UHF_GARMENT', 'UHF_CARTON'].includes(tagType);
    const human = ($('comm-human')?.value || '').trim();
    $('comm-epc').value = '';
    if (!EPC_RE.test(epc)) return setStatus('Invalid EPC: expected 8–64 hex characters.', true);
    if (tags[epc]) return setStatus(`Tag ${epc} is already in the pool (status: ${tags[epc].status}).`, true);
    tags[epc] = {
      epc, tag_type: tagType, reusable, human_code: human, status: 'UNUSED',
      target_type: '', target_id: '', po_number: '', style_code: '', color_code: '', size_code: '',
      qty: null, uom: 'PCS', zone: 'TAG_STORE', bulletin_id: '', current_operation_id: '',
      current_reader_id: '', current_station_id: '', tracking_mode: 'BUNDLE_ALONE', parents: [], cycles: 0
    };
    logEvent('COMMISSION', epc, `Added ${tagType} (reusable=${reusable}) to UNUSED pool`);
    persistLocal(); render();
    sendLedgerAction({ action: 'commission', epc, tag_type: tagType, reusable, human_code: human });
    setStatus(`Commissioned ${epc} (${tagType}) into UNUSED pool.`, false);
  }

  function commissionBatch() {
    const raw = ($('comm-bulk')?.value || '').trim();
    if (!raw) return setStatus('Paste at least one EPC to bulk commission.', true);
    const parts = raw.split(/[\s,;]+/).map(normEPC).filter(Boolean);
    const valid = [];
    for (const epc of parts) {
      if (!EPC_RE.test(epc)) return setStatus(`Invalid EPC in batch: ${epc}`, true);
      if (!tags[epc] && !valid.includes(epc)) valid.push(epc);
    }
    if (!valid.length) return setStatus('All listed EPCs are already commissioned.', true);
    const tagType = $('comm-type').value;
    const reusable = $('comm-reusable') ? !!$('comm-reusable').checked : true;
    const human = ($('comm-human')?.value || '').trim();
    valid.forEach((epc, idx) => {
      tags[epc] = {
        epc, tag_type: tagType, reusable, human_code: human ? `${human}-${String(idx + 1).padStart(3, '0')}` : '',
        status: 'UNUSED', target_type: '', target_id: '', po_number: '', style_code: '', color_code: '', size_code: '',
        qty: null, uom: 'PCS', zone: 'TAG_STORE', bulletin_id: '', current_operation_id: '',
        current_reader_id: '', current_station_id: '', tracking_mode: 'BUNDLE_ALONE', parents: [], cycles: 0
      };
    });
    if ($('comm-bulk')) $('comm-bulk').value = '';
    logEvent('COMMISSION', valid.slice(0, 5), `Bulk commissioned ${valid.length} ${tagType} tags`);
    persistLocal(); render();
    sendLedgerAction({ action: 'commission', epcs: valid, tag_type: tagType, reusable, human_code: human });
    setStatus(`Bulk commissioned ${valid.length} tag(s) into UNUSED pool.`, false);
  }

  function mapTag() {
    const epc = normEPC($('map-epc').value);
    const tType = $('map-target-type').value;
    const tId = $('map-target-id').value.trim();
    const po = $('map-po').value.trim();
    const style = ($('map-style')?.value || '').trim().toUpperCase();
    const color = ($('map-color')?.value || '').trim().toUpperCase();
    const size = ($('map-size')?.value || '').trim().toUpperCase();
    const qty = Number($('map-qty').value);
    const uom = ($('map-uom')?.value || defaultUOM(tType)).trim().toUpperCase();
    const zone = $('map-zone').value.trim() || 'FLOOR';
    const bulId = ($('map-bulletin')?.value || '').trim();
    const mode = ($('map-mode')?.value || 'BUNDLE_ALONE').trim();
    if (!EPC_RE.test(epc)) return setStatus('Invalid EPC format.', true);
    const t = tags[epc];
    if (!t) return setStatus(`Tag ${epc} is not commissioned. Commission it first.`, true);
    if (t.status !== 'UNUSED') return setStatus(`Cannot map ${epc}: current status is ${t.status} (must be UNUSED, or use Edit / Reassign).`, true);
    if (!tId || !Number.isFinite(qty) || qty <= 0) return setStatus('Target ID and positive Qty are required.', true);

    t.status = 'MAPPED';
    t.target_type = tType;
    t.target_id = tId;
    t.po_number = po;
    t.style_code = style;
    t.color_code = color;
    t.size_code = size;
    t.qty = qty;
    t.uom = uom;
    t.zone = zone;
    t.bulletin_id = bulId;
    t.tracking_mode = mode;
    t.parents = [];
    t.cycles = (t.cycles || 0) + 1;
    $('map-epc').value = '';
    logEvent('MAP', epc, `Bound to ${tType} ${tId} (PO ${po || '—'}, qty ${qty} ${uom}, zone ${zone})`);
    persistLocal(); render();
    sendLedgerAction({
      action: 'map', epc, target_type: tType, target_id: tId, po_number: po, style_code: style,
      color_code: color, size_code: size, qty, uom, zone, bulletin_id: bulId, tracking_mode: mode
    });
    setStatus(`Mapped ${epc} → ${tType} ${tId} (${qty} ${uom}).`, false);
  }

  function editOrReassignTag(isReassign) {
    const epc = normEPC($('edit-epc')?.value);
    const t = tags[epc];
    if (!t) return setStatus(`Tag ${epc || '(empty)'} not found in registry.`, true);
    const tagType = $('edit-tag-type')?.value || t.tag_type;
    const reusable = $('edit-reusable') ? !!$('edit-reusable').checked : t.reusable !== false;
    const human = ($('edit-human')?.value || '').trim();
    const tType = $('edit-target-type')?.value || t.target_type || 'BUNDLE';
    const tId = ($('edit-target-id')?.value || '').trim();
    const po = ($('edit-po')?.value || '').trim();
    const style = ($('edit-style')?.value || '').trim().toUpperCase();
    const color = ($('edit-color')?.value || '').trim().toUpperCase();
    const size = ($('edit-size')?.value || '').trim().toUpperCase();
    const qtyVal = $('edit-qty')?.value;
    const qty = qtyVal !== '' && qtyVal != null ? Number(qtyVal) : t.qty;
    const uom = ($('edit-uom')?.value || defaultUOM(tType)).trim().toUpperCase();
    const zone = ($('edit-zone')?.value || t.zone || 'FLOOR').trim();
    const bulId = ($('edit-bulletin')?.value || '').trim();
    const mode = ($('edit-mode')?.value || t.tracking_mode || 'BUNDLE_ALONE').trim();
    const reason = ($('edit-reason')?.value || '').trim();

    if (isReassign) {
      if (t.status === 'RETIRED') return setStatus('Cannot reassign a permanently RETIRED tag.', true);
      if (!reusable && t.status === 'MAPPED') return setStatus('Tag is marked non-reusable. Enable Reusable first or use a new tag.', true);
      if (!tId || !Number.isFinite(qty) || qty <= 0) return setStatus('New Target ID and positive Qty are required to reassign.', true);
      const prev = `${t.target_type || 'NONE'} ${t.target_id || '—'}`;
      t.status = 'MAPPED';
      t.tag_type = tagType; t.reusable = reusable; t.human_code = human;
      t.target_type = tType; t.target_id = tId; t.po_number = po; t.style_code = style;
      t.color_code = color; t.size_code = size; t.qty = qty; t.uom = uom; t.zone = zone;
      t.bulletin_id = bulId; t.tracking_mode = mode;
      t.current_operation_id = ''; t.current_reader_id = ''; t.current_station_id = '';
      t.cycles = (t.cycles || 0) + 1;
      logEvent('REASSIGN', epc, `Reassigned from ${prev} → ${tType} ${tId} (${qty} ${uom}, cycle #${t.cycles})${reason ? ' · ' + reason : ''}`);
      persistLocal(); render();
      sendLedgerAction({
        action: 'reassign', epc, tag_type: tagType, reusable, human_code: human,
        target_type: tType, target_id: tId, po_number: po, style_code: style,
        color_code: color, size_code: size, qty, uom, zone, bulletin_id: bulId, tracking_mode: mode, reason
      });
      setStatus(`Reassigned ${epc} → ${tType} ${tId} (cycle #${t.cycles}).`, false);
      return;
    }

    t.tag_type = tagType; t.reusable = reusable; t.human_code = human;
    if (tType) t.target_type = tType;
    if (tId) t.target_id = tId;
    t.po_number = po; t.style_code = style; t.color_code = color; t.size_code = size;
    if (Number.isFinite(qty) && qty >= 0) t.qty = qty;
    t.uom = uom; t.zone = zone; t.bulletin_id = bulId; t.tracking_mode = mode;
    logEvent('EDIT_CONFIG', epc, `Reconfigured ${t.target_type} ${t.target_id} (${t.qty ?? '—'} ${t.uom}, zone ${t.zone})${reason ? ' · ' + reason : ''}`);
    persistLocal(); render();
    sendLedgerAction({
      action: 'edit', epc, tag_type: tagType, reusable, human_code: human,
      target_type: tType, target_id: tId, po_number: po, style_code: style,
      color_code: color, size_code: size, qty: Number.isFinite(qty) ? qty : undefined, uom, zone,
      bulletin_id: bulId, tracking_mode: mode, reason
    });
    setStatus(`Saved reconfiguration for ${epc}.`, false);
  }

  function recordScanMove() {
    const epc = normEPC($('scan-epc')?.value);
    const t = tags[epc];
    if (!t) return setStatus(`Tag ${epc || '(empty)'} not found.`, true);
    if (t.status !== 'MAPPED') return setStatus(`Tag ${epc} must be MAPPED to record physical movement.`, true);
    const bulId = ($('scan-bulletin')?.value || t.bulletin_id || '').trim();
    const opId = ($('scan-op')?.value || '').trim();
    const readerId = ($('scan-reader')?.value || '').trim();
    const stationId = ($('scan-station')?.value || '').trim();
    const zone = ($('scan-zone')?.value || t.zone || 'FLOOR').trim();
    const mode = ($('scan-mode')?.value || t.tracking_mode || 'BUNDLE_ALONE').trim();
    const rawQty = ($('scan-qty')?.value || '').trim();
    const qty = rawQty ? Number(rawQty) : null;
    const reason = ($('scan-reason')?.value || '').trim();

    if (bulId) t.bulletin_id = bulId;
    if (opId) t.current_operation_id = opId;
    if (readerId) t.current_reader_id = readerId;
    if (stationId) t.current_station_id = stationId;
    if (zone) t.zone = zone;
    t.tracking_mode = mode;
    if (qty != null && Number.isFinite(qty) && qty > 0) t.qty = qty;
    logEvent('SCAN_MOVE', epc, `${t.target_type} ${t.target_id} scanned at ${readerId || 'HANDHELD'} · Op ${opId || '—'} · Zone ${t.zone} (${t.qty ?? '—'} ${t.uom || 'PCS'})`);
    persistLocal(); render();
    sendLedgerAction({
      action: 'scan_move', epc, bulletin_id: bulId, operation_id: opId, reader_id: readerId,
      station_id: stationId, zone: t.zone, tracking_mode: mode, qty: (qty != null && qty > 0) ? qty : undefined, reason
    });
    setStatus(`Recorded physical scan for ${epc} at ${readerId || opId || t.zone}.`, false);
  }

  function remapTag() {
    const oldEpc = normEPC($('remap-old').value);
    const newEpc = normEPC($('remap-new').value);
    const disp = $('remap-disp').value;
    const reason = $('remap-reason').value.trim() || 'Tag replaced';
    const oldTag = tags[oldEpc];
    const newTag = tags[newEpc];
    if (!oldTag || oldTag.status !== 'MAPPED') return setStatus(`Old tag ${oldEpc} must be currently MAPPED.`, true);
    if (!newTag || newTag.status !== 'UNUSED') return setStatus(`Replacement tag ${newEpc} must be UNUSED in pool.`, true);

    Object.assign(newTag, {
      status: 'MAPPED', target_type: oldTag.target_type, target_id: oldTag.target_id,
      po_number: oldTag.po_number, style_code: oldTag.style_code || '', color_code: oldTag.color_code || '',
      size_code: oldTag.size_code || '', qty: oldTag.qty, uom: oldTag.uom || defaultUOM(oldTag.target_type),
      zone: oldTag.zone, bulletin_id: oldTag.bulletin_id || '', current_operation_id: oldTag.current_operation_id || '',
      current_reader_id: oldTag.current_reader_id || '', current_station_id: oldTag.current_station_id || '',
      tracking_mode: oldTag.tracking_mode || 'BUNDLE_ALONE', parents: [oldEpc], cycles: (newTag.cycles || 0) + 1
    });

    oldTag.status = disp;
    oldTag.zone = 'QUARANTINE';
    $('remap-old').value = ''; $('remap-new').value = '';
    logEvent('REMAP', [oldEpc, newEpc], `${oldTag.target_type} ${oldTag.target_id} transferred; old tag marked ${disp} (${reason})`);
    persistLocal(); render();
    sendLedgerAction({ action: 'remap', old_epc: oldEpc, new_epc: newEpc, disposition: disp, reason });
    setStatus(`Remapped ${oldTag.target_id}: ${oldEpc} (${disp}) → ${newEpc} (MAPPED).`, false);
  }

  function splitTag() {
    const parentEpc = normEPC($('split-parent').value);
    const epcA = normEPC($('split-child-a').value);
    const epcB = normEPC($('split-child-b').value);
    const qtyA = Number($('split-qty-a').value);
    const qtyB = Number($('split-qty-b').value);
    const reason = $('split-reason').value.trim() || 'Bundle/roll split';
    const parent = tags[parentEpc];
    const childA = tags[epcA];
    const childB = tags[epcB];

    if (!parent || parent.status !== 'MAPPED') return setStatus(`Parent tag ${parentEpc} must be MAPPED.`, true);
    if (!childA || childA.status !== 'UNUSED' || !childB || childB.status !== 'UNUSED' || epcA === epcB) {
      return setStatus('Both child tags must be distinct UNUSED tags in the pool.', true);
    }
    if (!Number.isFinite(qtyA) || qtyA <= 0 || !Number.isFinite(qtyB) || qtyB <= 0) {
      return setStatus('Enter positive quantities for both Child A and Child B.', true);
    }
    if (Math.abs((qtyA + qtyB) - Number(parent.qty)) > 0.001) {
      return setStatus(`Conservation error: Child A (${qtyA}) + Child B (${qtyB}) must equal Parent Qty (${parent.qty}).`, true);
    }

    for (const [child, suf, q] of [[childA, '-A', qtyA], [childB, '-B', qtyB]]) {
      Object.assign(child, {
        status: 'MAPPED', target_type: parent.target_type, target_id: `${parent.target_id}${suf}`,
        po_number: parent.po_number, style_code: parent.style_code || '', color_code: parent.color_code || '',
        size_code: parent.size_code || '', qty: q, uom: parent.uom || defaultUOM(parent.target_type),
        zone: parent.zone, bulletin_id: parent.bulletin_id || '', current_operation_id: parent.current_operation_id || '',
        current_reader_id: parent.current_reader_id || '', tracking_mode: parent.tracking_mode || 'BUNDLE_ALONE',
        parents: [parentEpc], cycles: (child.cycles || 0) + 1
      });
    }

    parent.status = 'UNUSED'; parent.target_id = ''; parent.qty = null; parent.zone = 'TAG_STORE';
    parent.current_operation_id = ''; parent.current_reader_id = ''; parent.current_station_id = '';
    logEvent('SPLIT', [parentEpc, epcA, epcB], `Split ${childA.target_id} (${qtyA}) + ${childB.target_id} (${qtyB}); parent returned to UNUSED (${reason})`);
    persistLocal(); render();
    sendLedgerAction({ action: 'split', epc: parentEpc, child_a_epc: epcA, child_a_qty: qtyA, child_b_epc: epcB, child_b_qty: qtyB, reason });
    setStatus(`Split ${parentEpc} → ${epcA} (${qtyA}) + ${epcB} (${qtyB}). Parent tag returned to UNUSED pool.`, false);
  }

  function combineTags() {
    const epcA = normEPC($('comb-src-a').value);
    const epcB = normEPC($('comb-src-b').value);
    const destEpc = normEPC($('comb-dest').value);
    const destTarget = $('comb-target-id').value.trim();
    const reason = $('comb-reason').value.trim() || 'Merged compatible items';
    const srcA = tags[epcA];
    const srcB = tags[epcB];
    const dest = tags[destEpc];

    if (!srcA || srcA.status !== 'MAPPED' || !srcB || srcB.status !== 'MAPPED' || epcA === epcB) {
      return setStatus('Both source tags must be distinct MAPPED tags.', true);
    }
    if (srcA.po_number !== srcB.po_number) {
      return setStatus(`Cross-PO merge blocked: ${epcA} (${srcA.po_number}) ≠ ${epcB} (${srcB.po_number}).`, true);
    }
    if (!dest || dest.status !== 'UNUSED') return setStatus(`Destination tag ${destEpc} must be UNUSED.`, true);
    if (!destTarget) return setStatus('Enter a Combined Target ID.', true);

    const totalQty = Number(srcA.qty || 0) + Number(srcB.qty || 0);
    Object.assign(dest, {
      status: 'MAPPED', target_type: srcA.target_type, target_id: destTarget,
      po_number: srcA.po_number, style_code: srcA.style_code || '', color_code: srcA.color_code || '',
      size_code: srcA.size_code || '', qty: totalQty, uom: srcA.uom || defaultUOM(srcA.target_type),
      zone: srcA.zone, bulletin_id: srcA.bulletin_id || '', tracking_mode: srcA.tracking_mode || 'BUNDLE_ALONE',
      parents: [epcA, epcB], cycles: (dest.cycles || 0) + 1
    });

    for (const s of [srcA, srcB]) {
      s.status = 'UNUSED'; s.target_id = ''; s.qty = null; s.zone = 'TAG_STORE';
      s.current_operation_id = ''; s.current_reader_id = ''; s.current_station_id = '';
    }

    logEvent('COMBINE', [epcA, epcB, destEpc], `Merged into ${destTarget} (qty ${totalQty}); source tags returned to UNUSED (${reason})`);
    persistLocal(); render();
    sendLedgerAction({ action: 'combine', source_a_epc: epcA, source_b_epc: epcB, dest_epc: destEpc, target_id: destTarget, reason });
    setStatus(`Combined ${epcA} + ${epcB} → ${destEpc} (${destTarget}, qty ${totalQty}). Source tags recycled to UNUSED.`, false);
  }

  function applyReturnOrRecover(epc, action, reason) {
    const t = tags[epc];
    if (!t) return setStatus(`Tag ${epc} not found in registry.`, true);
    if (action === 'RECOVER' && t.status !== 'FAULTY') {
      return setStatus(`Recover only applies to FAULTY tags (current: ${t.status}).`, true);
    }
    const prevTarget = t.target_id || 'none';
    const nextStatus = action === 'RETIRED' ? 'RETIRED' : 'UNUSED';
    t.status = nextStatus;
    t.target_id = '';
    t.qty = null;
    t.zone = nextStatus === 'UNUSED' ? 'TAG_STORE' : 'SCRAP';
    t.bulletin_id = '';
    t.current_operation_id = '';
    t.current_reader_id = '';
    t.current_station_id = '';
    const evAct = action === 'RECOVER' ? 'RECOVER' : (nextStatus === 'UNUSED' ? 'RETURN_UNUSED' : 'RETIRE');
    const apiAct = action === 'RECOVER' ? 'recover' : (nextStatus === 'UNUSED' ? 'return_unused' : 'retire');
    logEvent(evAct, epc, `Previous target: ${prevTarget} (${reason})`);
    persistLocal(); render();
    sendLedgerAction({ action: apiAct, epc, reason });
    setStatus(`Tag ${epc} updated to ${nextStatus}.`, false);
  }

  function returnOrRetire() {
    const epc = normEPC($('ret-epc').value);
    const action = $('ret-action').value;
    const reason = $('ret-reason').value.trim() || (action === 'UNUSED' ? 'Returned to pool' : action === 'RECOVER' ? 'Recovered from faulty' : 'Retired permanently');
    $('ret-epc').value = '';
    applyReturnOrRecover(epc, action, reason);
  }

  if (typeof document.querySelectorAll === 'function') {
    document.querySelectorAll('.tab-btn').forEach(btn => {
      btn.addEventListener('click', () => activateTab(btn.dataset.tab));
    });
  }

  $('comm-btn').addEventListener('click', commission);
  $('comm-epc').addEventListener('keydown', e => { if (e.key === 'Enter') { e.preventDefault(); commission(); } });
  $('comm-bulk-btn')?.addEventListener('click', commissionBatch);
  $('map-btn').addEventListener('click', mapTag);
  $('map-target-type')?.addEventListener('change', () => {
    const tt = $('map-target-type').value;
    if ($('map-uom')) $('map-uom').value = defaultUOM(tt);
    if ($('map-mode')) {
      if (tt === 'ROLL') $('map-mode').value = 'ROLL_STORAGE';
      else if (tt === 'TRIM') $('map-mode').value = 'TRIM_ISSUE';
      else if (tt === 'GARMENT') $('map-mode').value = 'SINGLE_PC';
      else $('map-mode').value = 'BUNDLE_ALONE';
    }
  });
  $('edit-btn')?.addEventListener('click', () => editOrReassignTag(false));
  $('reassign-btn')?.addEventListener('click', () => editOrReassignTag(true));
  $('scan-bulletin')?.addEventListener('change', populateScanOperations);
  $('scan-op')?.addEventListener('change', () => {
    const b = bulletins.find(x => x.id === $('scan-bulletin')?.value);
    const op = b?.operations?.find(o => o.operation_id === $('scan-op')?.value);
    if (!op) return;
    if ($('scan-reader') && op.reader_id) $('scan-reader').value = op.reader_id;
    if ($('scan-station') && op.workstation_id) $('scan-station').value = op.workstation_id;
    if ($('scan-zone') && op.section) $('scan-zone').value = op.section.toUpperCase().replace(/\s+/g, '_');
    if ($('scan-mode')) {
      if (op.track_validate) $('scan-mode').value = 'VALIDATE';
      else if (op.track_single_pc) $('scan-mode').value = 'SINGLE_PC';
      else if (op.track_bundle_with_bundle) $('scan-mode').value = 'BUNDLE_WITH_BUNDLE';
      else if (op.track_bundle_alone) $('scan-mode').value = 'BUNDLE_ALONE';
    }
  });
  $('scan-btn')?.addEventListener('click', recordScanMove);
  $('scan-epc')?.addEventListener('keydown', e => { if (e.key === 'Enter') { e.preventDefault(); recordScanMove(); } });
  $('remap-btn').addEventListener('click', remapTag);
  $('split-btn').addEventListener('click', splitTag);
  $('comb-btn').addEventListener('click', combineTags);
  $('ret-btn').addEventListener('click', returnOrRetire);
  $('ret-epc').addEventListener('keydown', e => { if (e.key === 'Enter') { e.preventDefault(); returnOrRetire(); } });
  $('rfid-search')?.addEventListener('input', render);
  $('rfid-filter-status')?.addEventListener('change', render);
  $('rfid-filter-target')?.addEventListener('change', render);
  $('rfid-refresh')?.addEventListener('click', () => { setStatus('Refreshing RFID ledger…'); syncFromServer(); });

  $('rfid-export').addEventListener('click', () => {
    const out = ['timestamp,action,epcs,details'];
    for (const ev of events) {
      out.push(`${ev.ts},${ev.action},"${ev.epcs}","${String(ev.details).replaceAll('"', '""')}"`);
    }
    if (typeof Blob !== 'undefined' && typeof URL !== 'undefined' && URL.createObjectURL) {
      const a = document.createElement('a');
      a.href = URL.createObjectURL(new Blob([out.join('\n') + '\n'], { type: 'text/csv' }));
      a.download = `rfid_lifecycle_audit_${new Date().toISOString().slice(0, 10)}.csv`;
      a.click();
    }
    setStatus(`Exported ${events.length} RFID audit event(s).`, false);
  });

  // Apply URL query pre-filters (e.g., from Operation Bulletin "Open RFID Pool / Scan Tags ↗")
  if (typeof window !== 'undefined' && window.location && window.location.search && typeof URLSearchParams === 'function') {
    const qp = new URLSearchParams(window.location.search);
    const po = qp.get('po') || '';
    const style = (qp.get('style') || '').toUpperCase();
    const bulId = qp.get('bulletin_id') || '';
    if (po && $('map-po')) $('map-po').value = po;
    if (style && $('map-style')) $('map-style').value = style;
    if ((po || style) && $('rfid-search')) $('rfid-search').value = po || style;
    if (bulId) {
      setTimeout(() => {
        if ($('map-bulletin')) $('map-bulletin').value = bulId;
        if ($('scan-bulletin')) { $('scan-bulletin').value = bulId; populateScanOperations(); }
      }, 450);
    }
  }

  hydrate();
  render();
  syncFromServer();
})();
