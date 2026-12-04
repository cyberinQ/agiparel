// Author: Sunil Jain, CyberinQ LLC — Supplier Roll-Sheet Ingestion, USB-HID Tag Mapping & Short/Excess Reconciliation.
(() => {
  'use strict';
  const $ = id => document.getElementById(id);
  const panel = $('supplier-roll-sheet-panel');
  if (!panel) return;

  const EPC_RE = /^[0-9A-F]{8,64}$/;
  const STORE_KEY = 'agiparel:stores-roll-sheet:v1';
  let poNumber = '';
  let rows = [];
  let excessRolls = [];

  function persistLocal() {
    if (typeof localStorage === 'undefined') return;
    try { localStorage.setItem(STORE_KEY, JSON.stringify({ poNumber, rows, excessRolls })); } catch {}
  }
  function persist() {
    persistLocal();
    pushToServer();
  }
  function syncFromServer() {
    if (typeof fetch !== 'function') return;
    fetch('/api/v1/workbench/roll-sheet', { credentials: 'same-origin', cache: 'no-store' })
      .then(r => r.ok ? r.json() : null)
      .then(data => {
        if (data && data.persisted && Array.isArray(data.rows) && data.rows.length > 0) {
          rows = data.rows;
          if (!poNumber && rows[0].po_number) {
            poNumber = rows[0].po_number;
            if ($('rs-po')) $('rs-po').value = poNumber;
          }
          persistLocal();
          render();
        }
      })
      .catch(() => {});
  }

  function pushToServer() {
    if (typeof fetch !== 'function') return;
    fetch('/api/v1/workbench/roll-sheet', {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ po_number: poNumber, rows })
    }).catch(() => {});
  }

  function hydrate() {
    if (typeof localStorage === 'undefined') return;
    try {
      const saved = JSON.parse(localStorage.getItem(STORE_KEY) || 'null');
      if (saved && typeof saved === 'object') {
        poNumber = saved.poNumber || '';
        rows = Array.isArray(saved.rows) ? saved.rows : [];
        excessRolls = Array.isArray(saved.excessRolls) ? saved.excessRolls : [];
        if ($('rs-po')) $('rs-po').value = poNumber;
      }
    } catch {}
  }

  function setStatus(msg, isErr = false) {
    const el = $('rs-status');
    el.textContent = msg;
    el.style.color = isErr ? '#b91c1c' : '#1e5869';
  }

  function parseCSV(text) {
    const lines = String(text || '').split(/\r?\n/).map(l => l.trim()).filter(Boolean);
    if (lines.length < 2) return [];
    const header = lines[0].split(',').map(h => h.trim().toLowerCase().replace(/[^a-z0-9]+/g, '_'));
    const idx = (...names) => {
      for (const n of names) {
        const i = header.indexOf(n);
        if (i >= 0) return i;
      }
      return -1;
    };
    const iSer = idx('serial_no', 'roll_serial', 'roll_id', 'serial');
    const iSup = idx('supplier_code', 'supplier');
    const iDesc = idx('fabric_desc', 'fabric_description', 'description', 'fabric');
    const iCol = idx('color', 'colour');
    const iWid = idx('width_cm', 'width');
    const iLen = idx('length_m', 'length', 'declared_length_m');
    const iShd = idx('shade', 'shade_band');
    if (iSer < 0 || iLen < 0) return [];

    const out = [];
    for (let r = 1; r < lines.length; r++) {
      const cols = lines[r].split(',').map(c => c.trim());
      const serial = cols[iSer] || '';
      const len = Number(cols[iLen]) || 0;
      if (!serial || len <= 0) continue;
      out.push({
        serial_no: serial,
        supplier_code: iSup >= 0 ? (cols[iSup] || '') : '',
        fabric_desc: iDesc >= 0 ? (cols[iDesc] || '') : '',
        color: iCol >= 0 ? (cols[iCol] || '') : '',
        width_cm: iWid >= 0 ? (Number(cols[iWid]) || 0) : 0,
        length_m: len,
        shade: iShd >= 0 ? (cols[iShd] || '') : '',
        actual_length_m: null,
        actual_width_cm: null,
        tag_epc: '',
        status: 'SHORT'
      });
    }
    return out;
  }

  function classifyRow(r) {
    if (!r.tag_epc) return 'SHORT';
    const lenDiffPct = r.actual_length_m != null && r.length_m > 0
      ? Math.abs(r.actual_length_m - r.length_m) / r.length_m
      : 0;
    const widthShort = r.actual_width_cm != null && r.width_cm > 0 && r.actual_width_cm < r.width_cm - 1;
    if (lenDiffPct > 0.02 || widthShort) return 'CLAIM';
    return 'MAPPED';
  }

  function render() {
    let mapped = 0, shortCnt = 0, claimCnt = 0;
    rows.forEach(r => {
      r.status = classifyRow(r);
      if (r.status === 'MAPPED') mapped++;
      else if (r.status === 'CLAIM') claimCnt++;
      else shortCnt++;
    });
    const excessCnt = excessRolls.length;
    $('rs-summary').textContent = `Expected: ${rows.length} · Mapped: ${mapped} · Short (Missing): ${shortCnt} · Excess (Unlisted): ${excessCnt} · Claims (>2% / narrow): ${claimCnt}`;
    $('rs-export').disabled = rows.length === 0 && excessCnt === 0;

    const tbody = $('rs-body');
    tbody.replaceChildren();
    for (const r of rows) {
      const tr = document.createElement('tr');
      const vals = [
        r.serial_no,
        r.fabric_desc || r.supplier_code || '—',
        `${r.color || '—'} / ${r.shade || '—'}`,
        `${r.length_m} m × ${r.width_cm || '—'} cm`,
        r.actual_length_m != null ? `${r.actual_length_m} m × ${r.actual_width_cm ?? r.width_cm} cm` : '—',
        r.tag_epc || 'UNMAPPED',
        r.status
      ];
      vals.forEach(v => {
        const td = document.createElement('td');
        td.textContent = String(v);
        tr.appendChild(td);
      });
      tbody.appendChild(tr);
    }
    for (const ex of excessRolls) {
      const tr = document.createElement('tr');
      [ex.serial_no, 'UNLISTED IN SHEET', '—', '—', `${ex.actual_length_m || '—'} m`, ex.tag_epc, 'EXCESS'].forEach(v => {
        const td = document.createElement('td');
        td.textContent = String(v);
        tr.appendChild(td);
      });
      tbody.appendChild(tr);
    }
  }

  function mapRoll() {
    const serial = $('rs-check-serial').value.trim();
    const epc = $('rs-check-epc').value.trim().toUpperCase().replace(/[^0-9A-F]/g, '');
    const actLenRaw = $('rs-check-len').value.trim();
    const actWidRaw = $('rs-check-wid').value.trim();
    if (!serial) { setStatus('Enter or scan the roll serial number.', true); return; }
    if (!EPC_RE.test(epc)) { setStatus(`Invalid Tag EPC "${epc}": expected 8–64 hex characters.`, true); return; }

    const dupRow = rows.find(r => r.tag_epc === epc && r.serial_no !== serial);
    const dupEx = excessRolls.find(x => x.tag_epc === epc && x.serial_no !== serial);
    if (dupRow || dupEx) {
      setStatus(`Duplicate tag blocked: ${epc} is already mapped to ${(dupRow || dupEx).serial_no}.`, true);
      return;
    }

    const match = rows.find(r => r.serial_no.toLowerCase() === serial.toLowerCase());
    const actLen = actLenRaw !== '' ? Number(actLenRaw) : null;
    const actWid = actWidRaw !== '' ? Number(actWidRaw) : null;

    if (!match) {
      const existing = excessRolls.find(x => x.serial_no.toLowerCase() === serial.toLowerCase());
      if (existing) { existing.tag_epc = epc; existing.actual_length_m = actLen; }
      else excessRolls.push({ serial_no: serial, tag_epc: epc, actual_length_m: actLen });
      setStatus(`EXCESS ROLL flagged: ${serial} was not on the supplier roll sheet (mapped tag ${epc}).`, true);
    } else {
      match.tag_epc = epc;
      match.actual_length_m = actLen != null ? actLen : match.length_m;
      match.actual_width_cm = actWid != null ? actWid : match.width_cm;
      const st = classifyRow(match);
      setStatus(
        st === 'CLAIM'
          ? `CLAIM FLAGGED for ${match.serial_no}: variance exceeds 2% length or width tolerance (tag ${epc}).`
          : `Mapped ${match.serial_no} ↔ ${epc} (${st}).`,
        st === 'CLAIM'
      );
    }

    $('rs-check-serial').value = '';
    $('rs-check-epc').value = '';
    $('rs-check-len').value = '';
    $('rs-check-wid').value = '';
    persist();
    render();
    $('rs-check-serial').focus();
  }

  $('rs-file').addEventListener('change', async e => {
    const file = e.target.files?.[0];
    if (!file) return;
    poNumber = $('rs-po').value.trim();
    const text = typeof file.text === 'function' ? await file.text() : String(file.content || '');
    const parsed = parseCSV(text);
    if (!parsed.length) {
      setStatus('Could not parse roll sheet. Ensure CSV has serial_no and length_m columns.', true);
      return;
    }
    rows = parsed;
    excessRolls = [];
    persist();
    render();
    setStatus(`Loaded ${rows.length} supplier roll(s) for PO ${poNumber || '(unassigned)'}. Scan physical rolls to reconcile Short/Excess.`, false);
  });

  $('rs-map-btn').addEventListener('click', mapRoll);
  $('rs-check-epc').addEventListener('keydown', e => {
    if (e.key === 'Enter') { e.preventDefault(); mapRoll(); }
  });

  $('rs-template').addEventListener('click', () => {
    const sample = 'serial_no,supplier_code,fabric_desc,content,gsm,construction,color,width_cm,length_m,shade\nRL-001,SUP-01,Stretch Twill,100% Poly,189,2/2 Twill,BLACK,150,100.0,SHADE-A\nRL-002,SUP-01,Stretch Twill,100% Poly,189,2/2 Twill,BLACK,150,98.5,SHADE-A\n';
    if (typeof Blob !== 'undefined' && typeof URL !== 'undefined' && URL.createObjectURL) {
      const a = document.createElement('a');
      a.href = URL.createObjectURL(new Blob([sample], { type: 'text/csv' }));
      a.download = 'supplier_roll_sheet_template.csv';
      a.click();
    }
    setStatus('Downloaded blank supplier roll sheet template.', false);
  });

  $('rs-export').addEventListener('click', () => {
    const out = ['po_number,serial_no,declared_length_m,actual_length_m,declared_width_cm,actual_width_cm,tag_epc,status'];
    for (const r of rows) {
      out.push(`${poNumber},${r.serial_no},${r.length_m},${r.actual_length_m ?? ''},${r.width_cm},${r.actual_width_cm ?? ''},${r.tag_epc},${r.status}`);
    }
    for (const ex of excessRolls) {
      out.push(`${poNumber},${ex.serial_no},,${ex.actual_length_m ?? ''},,,${ex.tag_epc},EXCESS`);
    }
    if (typeof Blob !== 'undefined' && typeof URL !== 'undefined' && URL.createObjectURL) {
      const a = document.createElement('a');
      a.href = URL.createObjectURL(new Blob([out.join('\n') + '\n'], { type: 'text/csv' }));
      a.download = `roll_reconciliation_${poNumber || 'store'}.csv`;
      a.click();
    }
    setStatus('Exported Short/Excess/Claim reconciliation CSV.', false);
  });

  hydrate();
  render();
  syncFromServer();
})();
