// Author: Sunil Jain, CyberinQ LLC — USB-HID (CF-RU5202 / keyboard-wedge) cursor-driven sequential bundle tag mapper.
(() => {
  'use strict';
  const $ = id => document.getElementById(id);
  const host = $('hid-tag-mapper');
  if (!host) return;

  const EPC_RE = /^[0-9A-F]{8,64}$/;
  const STORE_PREFIX = 'agiparel:cut-hid-map:v1:';
  let draft = null;
  let bundles = [];
  let sliceStart = 1;
  let sliceEnd = 0;
  let cursor = 0;
  let mappings = {};
  let faultyTags = [];
  let historyStack = [];

  function storageKey() { return draft ? STORE_PREFIX + draft.draft_id : ''; }
  function persist() {
    if (!draft || typeof localStorage === 'undefined') return;
    try { localStorage.setItem(storageKey(), JSON.stringify({ mappings, faultyTags, sliceStart, sliceEnd })); } catch {}
  }
  function hydrate() {
    mappings = {}; faultyTags = []; historyStack = [];
    if (!draft || typeof localStorage === 'undefined') return;
    try {
      const saved = JSON.parse(localStorage.getItem(storageKey()) || 'null');
      if (saved && typeof saved === 'object') {
        if (saved.mappings && typeof saved.mappings === 'object') mappings = saved.mappings;
        if (Array.isArray(saved.faultyTags)) faultyTags = saved.faultyTags;
      }
    } catch {}
  }


  function syncFromServer() {
    if (!draft || !draft.draft_id || typeof fetch !== 'function') return;
    fetch(`/api/v1/workbench/hid-mappings?draft_id=${encodeURIComponent(draft.draft_id)}`, { credentials: 'same-origin', cache: 'no-store' })
      .then(r => r.ok ? r.json() : null)
      .then(data => {
        if (data && data.persisted && data.mappings && typeof data.mappings === 'object') {
          mappings = { ...mappings, ...data.mappings };
          cursor = findNextPending(0);
          persist();
          render();
        }
      })
      .catch(() => {});
  }

  function pushMappingToServer(payload) {
    if (!draft || !draft.draft_id || typeof fetch !== 'function') return;
    fetch('/api/v1/workbench/hid-mappings', {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ draft_id: draft.draft_id, ...payload })
    }).catch(() => {});
  }

  function activeSlice() {
    const startIdx = Math.max(0, (sliceStart || 1) - 1);
    const endIdx = Math.min(bundles.length, sliceEnd || bundles.length);
    return bundles.slice(startIdx, endIdx).map((b, i) => ({ ...b, seq: startIdx + i + 1 }));
  }

  function findNextPending(fromIdx = 0) {
    const list = activeSlice();
    for (let i = Math.max(0, fromIdx); i < list.length; i++) {
      if (!mappings[list[i].label_code]) return i;
    }
    for (let i = 0; i < Math.min(fromIdx, list.length); i++) {
      if (!mappings[list[i].label_code]) return i;
    }
    return list.length;
  }

  function setStatus(msg, isErr = false) {
    const el = $('hid-status');
    el.textContent = msg;
    el.style.color = isErr ? '#b91c1c' : '#1e5869';
  }

  function render() {
    const list = activeSlice();
    const mappedCount = list.filter(b => Boolean(mappings[b.label_code])).length;
    $('hid-progress').textContent = `Mapped ${mappedCount} / ${list.length} bundle(s) in assigned slice (${sliceStart}–${sliceEnd}) · ${faultyTags.length} faulty tag(s) logged`;

    const current = list[cursor];
    if (current) {
      $('hid-active-bundle').textContent = `#${current.seq} · ${current.label_code} · ${current.color_code}/${current.size_code} · ${current.part_code} · Plies ${current.ply_start}–${current.ply_end} (${current.piece_count} pcs)`;
    } else {
      $('hid-active-bundle').textContent = list.length ? 'All bundles in this slice are mapped ✓' : 'No bundles in slice.';
    }

    $('hid-undo').disabled = historyStack.length === 0;
    $('hid-export').disabled = mappedCount === 0;

    const tbody = $('hid-queue-body');
    tbody.replaceChildren();
    list.forEach((b, idx) => {
      const tr = document.createElement('tr');
      if (idx === cursor) tr.style.background = '#e7f3fa';
      const epc = mappings[b.label_code] || '';
      const cells = [
        String(b.seq),
        b.label_code,
        `${b.color_code} / ${b.size_code}`,
        b.part_code,
        `${b.ply_start}–${b.ply_end} (${b.piece_count})`,
        epc || 'PENDING'
      ];
      cells.forEach(val => {
        const td = document.createElement('td');
        td.textContent = val;
        tr.appendChild(td);
      });
      tr.addEventListener('click', () => { cursor = idx; render(); $('hid-scan-input').focus(); });
      tbody.appendChild(tr);
    });
  }

  function handleScan(raw) {
    const list = activeSlice();
    const current = list[cursor];
    if (!current) { setStatus('All bundles in this slice are already mapped.', false); return; }
    const epc = String(raw || '').trim().toUpperCase().replace(/[^0-9A-F]/g, '');
    if (!EPC_RE.test(epc)) {
      setStatus(`Invalid EPC/UID "${raw}": expected 8–64 hex characters.`, true);
      return;
    }
    if (faultyTags.includes(epc)) {
      setStatus(`Tag ${epc} is marked FAULTY in this session. Grab a fresh tag from the pool.`, true);
      return;
    }
    const existingLabel = Object.keys(mappings).find(k => mappings[k] === epc);
    if (existingLabel) {
      setStatus(`Duplicate scan blocked: tag ${epc} is already mapped to ${existingLabel}.`, true);
      return;
    }
    mappings[current.label_code] = epc;
    historyStack.push({ label_code: current.label_code, epc, prevCursor: cursor });
    persist();
    pushMappingToServer({ label_code: current.label_code, epc_hex: epc });
    cursor = findNextPending(cursor + 1);
    setStatus(`Mapped ${epc} → #${current.seq} (${current.label_code}). Ready for next tag.`, false);
    render();
  }

  $('hid-scan-input').addEventListener('keydown', e => {
    if (e.key !== 'Enter') return;
    e.preventDefault();
    const val = $('hid-scan-input').value;
    $('hid-scan-input').value = '';
    handleScan(val);
    $('hid-scan-input').focus();
  });

  $('hid-undo').addEventListener('click', () => {
    const last = historyStack.pop();
    if (!last) return;
    delete mappings[last.label_code];
    cursor = last.prevCursor;
    persist();
    pushMappingToServer({ label_code: last.label_code, remove: true });
    setStatus(`Undid mapping for ${last.label_code} (tag ${last.epc} returned to pool).`, false);
    render();
    $('hid-scan-input').focus();
  });

  $('hid-mark-faulty').addEventListener('click', () => {
    const raw = $('hid-scan-input').value.trim().toUpperCase().replace(/[^0-9A-F]/g, '');
    $('hid-scan-input').value = '';
    if (!EPC_RE.test(raw)) {
      setStatus('Scan or type the faulty tag hex before clicking Mark Faulty.', true);
      return;
    }
    if (!faultyTags.includes(raw)) faultyTags.push(raw);
    persist();
    setStatus(`Logged faulty tag ${raw}. Scan a replacement tag for the current bundle.`, false);
    render();
    $('hid-scan-input').focus();
  });

  $('hid-apply-slice').addEventListener('click', () => {
    const s = Math.max(1, Number($('hid-slice-start').value) || 1);
    const e = Math.min(bundles.length, Math.max(s, Number($('hid-slice-end').value) || bundles.length));
    sliceStart = s; sliceEnd = e;
    $('hid-slice-start').value = String(s);
    $('hid-slice-end').value = String(e);
    cursor = findNextPending(0);
    persist();
    setStatus(`Active helper slice set to bundles ${s}–${e}.`, false);
    render();
    $('hid-scan-input').focus();
  });

  $('hid-export').addEventListener('click', () => {
    const list = activeSlice().filter(b => Boolean(mappings[b.label_code]));
    const lines = ['seq,label_code,epc_hex,color_code,size_code,part_code,plies,pieces'];
    for (const b of list) {
      lines.push(`${b.seq},${b.label_code},${mappings[b.label_code]},${b.color_code},${b.size_code},${b.part_code},${b.ply_start}-${b.ply_end},${b.piece_count}`);
    }
    const csv = lines.join('\n') + '\n';
    if (typeof Blob !== 'undefined' && typeof URL !== 'undefined' && URL.createObjectURL) {
      const a = document.createElement('a');
      a.href = URL.createObjectURL(new Blob([csv], { type: 'text/csv' }));
      a.download = `cut_${draft?.cut_no || 'draft'}_tag_mappings.csv`;
      a.click();
    }
    setStatus(`Exported ${list.length} tag mapping(s) to CSV.`, false);
  });

  document.addEventListener('cut-draft-selected', ({ detail }) => {
    draft = detail?.draft || null;
    bundles = Array.isArray(draft?.bundles) ? draft.bundles : [];
    host.hidden = bundles.length === 0;
    if (host.hidden) return;
    hydrate();
    sliceStart = 1;
    sliceEnd = bundles.length;
    $('hid-slice-start').value = '1';
    $('hid-slice-end').value = String(bundles.length);
    cursor = findNextPending(0);
    syncFromServer();
    setStatus(`Loaded ${bundles.length} bundle(s) for Cut ${draft.cut_no}. Plug in CF-RU5202 (USB-HID) and tap tags sequentially.`, false);
    render();
  });

  document.addEventListener('cut-draft-cleared', () => {
    draft = null; bundles = []; mappings = {}; historyStack = [];
    host.hidden = true;
  });
})();
