// Author: Sunil Jain, CyberinQ LLC — Unified RFID Tag Lifecycle Controller (Commission, Map, Remap, Split, Combine, Return/Retire).
(() => {
  'use strict';
  const $ = id => document.getElementById(id);
  if (!$('rfid-pool-body')) return;

  const EPC_RE = /^[0-9A-F]{8,64}$/;
  const STORE_KEY = 'agiparel:rfid-lifecycle:v1';
  let tags = {};
  let events = [];

  function normEPC(raw) {
    return String(raw || '').trim().toUpperCase().replace(/[^0-9A-F]/g, '');
  }

  function persistLocal() {
    if (typeof localStorage === 'undefined') return;
    try { localStorage.setItem(STORE_KEY, JSON.stringify({ tags, events: events.slice(0, 500) })); } catch {}
  }
  function persist() {
    persistLocal();
    pushToServer();
  }
  function syncFromServer() {
    if (typeof fetch !== 'function') return;
    fetch('/api/v1/workbench/rfid-tags', { credentials: 'same-origin', cache: 'no-store' })
      .then(r => r.ok ? r.json() : null)
      .then(data => {
        if (data && data.persisted && data.tags && Object.keys(data.tags).length > 0) {
          tags = { ...tags, ...data.tags };
          persistLocal();
          render();
        }
      })
      .catch(() => {});
  }

  function pushToServer() {
    if (typeof fetch !== 'function') return;
    fetch('/api/v1/workbench/rfid-tags', {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ tags })
    }).catch(() => {});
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

    const q = ($('rfid-search')?.value || '').trim().toLowerCase();
    const stFilter = $('rfid-filter-status')?.value || 'ALL';
    const tbody = $('rfid-pool-body');
    tbody.replaceChildren();

    const filtered = all.filter(t => {
      if (stFilter !== 'ALL' && t.status !== stFilter) return false;
      if (q && !`${t.epc} ${t.target_id} ${t.po_number} ${t.zone}`.toLowerCase().includes(q)) return false;
      return true;
    });

    for (const t of filtered) {
      const tr = document.createElement('tr');
      const cols = [
        t.epc,
        t.tag_type,
        t.status,
        t.target_id ? `${t.target_type}: ${t.target_id}` : '—',
        t.po_number || '—',
        t.qty != null ? String(t.qty) : '—',
        t.zone || '—',
        (t.parents && t.parents.length) ? t.parents.join(' + ') : '—',
        String(t.cycles || 0)
      ];
      cols.forEach((v, idx) => {
        const td = document.createElement('td');
        if (idx === 0) td.className = 'mono';
        if (idx === 2) {
          const sp = document.createElement('span');
          sp.className = `badge st-${t.status}`;
          sp.textContent = v;
          td.appendChild(sp);
        } else {
          td.textContent = v;
        }
        tr.appendChild(td);
      });
      tbody.appendChild(tr);
    }

    const abody = $('rfid-audit-body');
    abody.replaceChildren();
    for (const ev of events.slice(0, 50)) {
      const tr = document.createElement('tr');
      [ev.ts.slice(0, 19).replace('T', ' '), ev.action, ev.epcs, ev.details].forEach((v, idx) => {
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
    $('comm-epc').value = '';
    if (!EPC_RE.test(epc)) return setStatus('Invalid EPC: expected 8–64 hex characters.', true);
    if (tags[epc]) return setStatus(`Tag ${epc} is already in the pool (status: ${tags[epc].status}).`, true);
    tags[epc] = { epc, tag_type: tagType, status: 'UNUSED', target_type: '', target_id: '', po_number: '', qty: null, zone: 'TAG_STORE', parents: [], cycles: 0 };
    logEvent('COMMISSION', epc, `Added ${tagType} to UNUSED pool`);
    persist(); render();
    setStatus(`Commissioned ${epc} (${tagType}) into UNUSED pool.`, false);
  }

  function mapTag() {
    const epc = normEPC($('map-epc').value);
    const tType = $('map-target-type').value;
    const tId = $('map-target-id').value.trim();
    const po = $('map-po').value.trim();
    const qty = Number($('map-qty').value);
    const zone = $('map-zone').value.trim() || 'FLOOR';
    if (!EPC_RE.test(epc)) return setStatus('Invalid EPC format.', true);
    const t = tags[epc];
    if (!t) return setStatus(`Tag ${epc} is not commissioned. Commission it first.`, true);
    if (t.status !== 'UNUSED') return setStatus(`Cannot map ${epc}: current status is ${t.status} (must be UNUSED).`, true);
    if (!tId || !Number.isFinite(qty) || qty <= 0) return setStatus('Target ID and positive Qty are required.', true);

    t.status = 'MAPPED';
    t.target_type = tType;
    t.target_id = tId;
    t.po_number = po;
    t.qty = qty;
    t.zone = zone;
    t.parents = [];
    t.cycles = (t.cycles || 0) + 1;
    $('map-epc').value = '';
    logEvent('MAP', epc, `Bound to ${tType} ${tId} (PO ${po || '—'}, qty ${qty}, zone ${zone})`);
    persist(); render();
    setStatus(`Mapped ${epc} → ${tType} ${tId} (qty ${qty}).`, false);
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

    newTag.status = 'MAPPED';
    newTag.target_type = oldTag.target_type;
    newTag.target_id = oldTag.target_id;
    newTag.po_number = oldTag.po_number;
    newTag.qty = oldTag.qty;
    newTag.zone = oldTag.zone;
    newTag.parents = [oldEpc];
    newTag.cycles = (newTag.cycles || 0) + 1;

    oldTag.status = disp;
    oldTag.zone = 'QUARANTINE';
    $('remap-old').value = ''; $('remap-new').value = '';
    logEvent('REMAP', [oldEpc, newEpc], `${oldTag.target_type} ${oldTag.target_id} transferred; old tag marked ${disp} (${reason})`);
    persist(); render();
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

    childA.status = 'MAPPED'; childA.target_type = parent.target_type; childA.target_id = `${parent.target_id}-A`;
    childA.po_number = parent.po_number; childA.qty = qtyA; childA.zone = parent.zone; childA.parents = [parentEpc]; childA.cycles = (childA.cycles || 0) + 1;

    childB.status = 'MAPPED'; childB.target_type = parent.target_type; childB.target_id = `${parent.target_id}-B`;
    childB.po_number = parent.po_number; childB.qty = qtyB; childB.zone = parent.zone; childB.parents = [parentEpc]; childB.cycles = (childB.cycles || 0) + 1;

    parent.status = 'UNUSED'; parent.target_id = ''; parent.qty = null; parent.zone = 'TAG_STORE';
    logEvent('SPLIT', [parentEpc, epcA, epcB], `Split ${childA.target_id} (${qtyA}) + ${childB.target_id} (${qtyB}); parent returned to UNUSED (${reason})`);
    persist(); render();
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
    dest.status = 'MAPPED';
    dest.target_type = srcA.target_type;
    dest.target_id = destTarget;
    dest.po_number = srcA.po_number;
    dest.qty = totalQty;
    dest.zone = srcA.zone;
    dest.parents = [epcA, epcB];
    dest.cycles = (dest.cycles || 0) + 1;

    srcA.status = 'UNUSED'; srcA.target_id = ''; srcA.qty = null; srcA.zone = 'TAG_STORE';
    srcB.status = 'UNUSED'; srcB.target_id = ''; srcB.qty = null; srcB.zone = 'TAG_STORE';

    logEvent('COMBINE', [epcA, epcB, destEpc], `Merged into ${destTarget} (qty ${totalQty}); source tags returned to UNUSED (${reason})`);
    persist(); render();
    setStatus(`Combined ${epcA} + ${epcB} → ${destEpc} (${destTarget}, qty ${totalQty}). Source tags recycled to UNUSED.`, false);
  }

  function returnOrRetire() {
    const epc = normEPC($('ret-epc').value);
    const action = $('ret-action').value;
    const reason = $('ret-reason').value.trim() || (action === 'UNUSED' ? 'Returned to pool' : 'Retired permanently');
    $('ret-epc').value = '';
    const t = tags[epc];
    if (!t) return setStatus(`Tag ${epc} not found in registry.`, true);
    const prevTarget = t.target_id || 'none';
    t.status = action;
    t.target_id = '';
    t.qty = null;
    t.zone = action === 'UNUSED' ? 'TAG_STORE' : 'SCRAP';
    logEvent(action === 'UNUSED' ? 'RETURN_UNUSED' : 'RETIRE', epc, `Previous target: ${prevTarget} (${reason})`);
    persist(); render();
    setStatus(`Tag ${epc} updated to ${action}.`, false);
  }

  if (typeof document.querySelectorAll === 'function') {
    document.querySelectorAll('.tab-btn').forEach(btn => {
      btn.addEventListener('click', () => {
        document.querySelectorAll('.tab-btn').forEach(b => b.classList.remove('active'));
        document.querySelectorAll('.tab-pane').forEach(p => { p.hidden = true; });
        btn.classList.add('active');
        $(btn.dataset.tab).hidden = false;
      });
    });
  }

  $('comm-btn').addEventListener('click', commission);
  $('comm-epc').addEventListener('keydown', e => { if (e.key === 'Enter') { e.preventDefault(); commission(); } });
  $('map-btn').addEventListener('click', mapTag);
  $('remap-btn').addEventListener('click', remapTag);
  $('split-btn').addEventListener('click', splitTag);
  $('comb-btn').addEventListener('click', combineTags);
  $('ret-btn').addEventListener('click', returnOrRetire);
  $('ret-epc').addEventListener('keydown', e => { if (e.key === 'Enter') { e.preventDefault(); returnOrRetire(); } });
  $('rfid-search')?.addEventListener('input', render);
  $('rfid-filter-status')?.addEventListener('change', render);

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

  hydrate();
  render();
  syncFromServer();
})();
