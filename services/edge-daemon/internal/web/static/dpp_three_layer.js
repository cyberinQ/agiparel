// Author: Sunil Jain, CyberinQ LLC — 3-Layer Daily Production Plan (IE-Default -> Factory Head Adjusted -> Actual).
(() => {
  'use strict';
  const $ = id => document.getElementById(id);
  const panel = $('dpp-three-layer-panel');
  if (!panel) return;

  const STORE_KEY = 'agiparel:dpp-three-layer:v1';
  const REASON_LABELS = {
    NONE: 'No adjustment (matches IE-Default)',
    OPERATOR_ABSENCE: 'Operator Absence (planned/unplanned)',
    MACHINE_BREAKDOWN: 'Machine Breakdown / Sub-optimal Performance',
    FABRIC_QUALITY: 'Fabric Quality / Shade Variation Issue',
    TRIM_SHORTAGE: 'Trim Shortage',
    COMPLEXITY_ADJUSTMENT: 'Style Complexity Harder Than Estimated',
    LINE_BALANCE: 'Line Balance Issue',
    PRIORITY_SHIFT: 'Urgent Priority Shift (Another Order)',
    QUALITY_REJECTION: 'Quality Rejection Wave',
    OTHER: 'Other (See Note)'
  };

  let entries = [];

  function persist() {
    if (typeof localStorage === 'undefined') return;
    try { localStorage.setItem(STORE_KEY, JSON.stringify(entries)); } catch {}
  }

  function hydrate() {
    if (typeof localStorage === 'undefined') return;
    try {
      const saved = JSON.parse(localStorage.getItem(STORE_KEY) || 'null');
      if (Array.isArray(saved)) entries = saved;
    } catch {}
  }


  function syncFromServer() {
    if (typeof fetch !== 'function') return;
    fetch('/api/v1/workbench/dpp', { credentials: 'same-origin', cache: 'no-store' })
      .then(r => r.ok ? r.json() : null)
      .then(data => {
        if (data && data.persisted && Array.isArray(data.entries) && data.entries.length > 0) {
          entries = data.entries;
          persist();
          render();
        }
      })
      .catch(() => {});
  }

  function pushToServer(record) {
    if (typeof fetch !== 'function') return;
    fetch('/api/v1/workbench/dpp', {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(record)
    }).catch(() => {});
  }

  function setStatus(msg, isErr = false) {
    const el = $('dpp-status');
    el.textContent = msg;
    el.style.color = isErr ? '#b91c1c' : '#1e5869';
  }

  function fmtDelta(n) {
    return (n >= 0 ? '+' : '') + Number(n).toLocaleString();
  }

  function render() {
    let sumIE = 0, sumAdj = 0, sumAct = 0, midDayCount = 0;
    const tbody = $('dpp-body');
    tbody.replaceChildren();

    for (const e of entries) {
      const ie = Number(e.ie_default) || 0;
      const adj = Number(e.fh_adjusted) || 0;
      const act = Number(e.actual_qty) || 0;
      const realismGap = adj - ie;
      const execGap = act - adj;
      const totalMiss = act - ie;

      sumIE += ie; sumAdj += adj; sumAct += act;
      if (e.mid_day_override) midDayCount++;

      const tr = document.createElement('tr');
      const reasonText = e.reason_code && e.reason_code !== 'NONE'
        ? `${REASON_LABELS[e.reason_code] || e.reason_code}${e.note ? ' — ' + e.note : ''}${e.mid_day_override ? ' [MID-DAY OVERRIDE]' : ''}`
        : '—';

      const cols = [
        e.plan_date,
        `${e.line_id} · ${e.stage}`,
        e.po_id,
        ie.toLocaleString(),
        adj.toLocaleString(),
        act.toLocaleString(),
        fmtDelta(realismGap),
        fmtDelta(execGap),
        fmtDelta(totalMiss),
        reasonText
      ];
      cols.forEach((val, idx) => {
        const td = document.createElement('td');
        if (idx === 6) td.className = realismGap < 0 ? 'neg' : 'pos';
        if (idx === 7) td.className = execGap < 0 ? 'neg' : 'pos';
        if (idx === 8) td.className = totalMiss < 0 ? 'neg' : 'pos';
        td.textContent = String(val);
        tr.appendChild(td);
      });
      tbody.appendChild(tr);
    }

    $('dpp-summary').textContent =
      `Lines Logged: ${entries.length} · IE-Default: ${sumIE.toLocaleString()} · FH Adjusted: ${sumAdj.toLocaleString()} (Realism: ${fmtDelta(sumAdj - sumIE)}) · Actual: ${sumAct.toLocaleString()} (Execution: ${fmtDelta(sumAct - sumAdj)}, Total: ${fmtDelta(sumAct - sumIE)}) · Mid-day Overrides: ${midDayCount}`;
    $('dpp-export').disabled = entries.length === 0;
  }

  function saveEntry() {
    const planDate = $('dpp-date').value.trim() || new Date().toISOString().slice(0, 10);
    const lineId = $('dpp-line').value.trim();
    const poId = $('dpp-po').value.trim();
    const stage = $('dpp-stage').value;
    const ieDefault = Number($('dpp-ie').value);
    const fhAdjusted = Number($('dpp-adj').value);
    const actualQty = Number($('dpp-actual').value || 0);
    const reasonCode = $('dpp-reason').value;
    const note = $('dpp-note').value.trim();
    const midDay = Boolean($('dpp-midday').checked);

    if (!lineId || !poId) {
      setStatus('Line ID and PO Number are required.', true);
      return;
    }
    if (!Number.isFinite(ieDefault) || ieDefault <= 0 || !Number.isFinite(fhAdjusted) || fhAdjusted < 0 || !Number.isFinite(actualQty) || actualQty < 0) {
      setStatus('Enter valid non-negative quantities (IE-Default must be > 0).', true);
      return;
    }
    if (fhAdjusted !== ieDefault && (!reasonCode || reasonCode === 'NONE')) {
      setStatus('Reason code is mandatory whenever Factory Head Adjusted DPP differs from IE-Default.', true);
      return;
    }
    if (reasonCode === 'OTHER' && note.length < 5) {
      setStatus('Provide a brief note (at least 5 characters) when selecting Other.', true);
      return;
    }

    const key = `${planDate}|${lineId}|${poId}|${stage}`;
    const record = {
      key,
      plan_date: planDate,
      line_id: lineId,
      po_id: poId,
      stage,
      ie_default: ieDefault,
      fh_adjusted: fhAdjusted,
      actual_qty: actualQty,
      reason_code: fhAdjusted === ieDefault ? 'NONE' : reasonCode,
      note,
      mid_day_override: midDay,
      recorded_at: new Date().toISOString()
    };

    const idx = entries.findIndex(x => x.key === key);
    if (idx >= 0) entries[idx] = record;
    else entries.unshift(record);

    persist();
    pushToServer(record);
    render();
    setStatus(`Saved 3-Layer DPP for ${lineId} / ${poId} (${stage}). Realism Gap: ${fmtDelta(fhAdjusted - ieDefault)}, Execution Gap: ${fmtDelta(actualQty - fhAdjusted)}.`, false);
  }

  $('dpp-save').addEventListener('click', saveEntry);

  $('dpp-export').addEventListener('click', () => {
    const out = ['plan_date,line_id,po_id,stage,ie_default,fh_adjusted,actual_qty,realism_gap,execution_gap,total_miss,reason_code,mid_day_override,note'];
    for (const e of entries) {
      const safeNote = String(e.note || '').replaceAll('"', '""');
      out.push(`${e.plan_date},${e.line_id},${e.po_id},${e.stage},${e.ie_default},${e.fh_adjusted},${e.actual_qty},${e.fh_adjusted - e.ie_default},${e.actual_qty - e.fh_adjusted},${e.actual_qty - e.ie_default},${e.reason_code},${e.mid_day_override},"${safeNote}"`);
    }
    if (typeof Blob !== 'undefined' && typeof URL !== 'undefined' && URL.createObjectURL) {
      const a = document.createElement('a');
      a.href = URL.createObjectURL(new Blob([out.join('\n') + '\n'], { type: 'text/csv' }));
      a.download = `dpp_three_layer_${new Date().toISOString().slice(0, 10)}.csv`;
      a.click();
    }
    setStatus(`Exported ${entries.length} 3-Layer DPP record(s) to CSV.`, false);
  });

  if ($('dpp-date') && !$('dpp-date').value) {
    $('dpp-date').value = new Date().toISOString().slice(0, 10);
  }
  hydrate();
  render();
  syncFromServer();
})();
