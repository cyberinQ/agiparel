// Author: Sunil Jain, 2026-11-11 — Read-only signed-evidence dashboard and explicit development target editor.
'use strict';
(() => {
  const $ = id => document.getElementById(id);
  let selected = '', sourceLines = [], requestKey = '';
  const numeric = n => Number(n || 0).toLocaleString('en-US');
  const format = n => Number(n || 0).toLocaleString('en-US');
  const status = (message, error = false) => { $('sop2-feedback').textContent = message; $('sop2-feedback').classList.toggle('error', error); };
  const td = value => { const c = document.createElement('td'); c.textContent = String(value); return c; };
  const api = async (path, body) => {
    const options = body === undefined
      ? { credentials: 'same-origin', headers: { Accept: 'application/json' } }
      : { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json', Accept: 'application/json' }, body: JSON.stringify(body) };
    const response = await fetch(path, options), txt = await response.text();
    let data;
    try { data = JSON.parse(txt); } catch { throw new Error(`${response.status} ${txt.slice(0, 180)}`); }
    if (!response.ok) throw new Error(data.error || `${response.status} request failed`);
    return data;
  };
  const newKey = () => { if (!requestKey) requestKey = crypto.randomUUID().replaceAll('-', ''); return requestKey; };

  function totalOrderedPO() {
    return sourceLines.reduce((sum, s) => sum + Number(s.ordered_qty || 0), 0);
  }

  function updatePOPctBadges() {
    const tot = totalOrderedPO();
    for (const [inpId, pctId] of [['sop2-pomin', 'sop2-pomin-pct'], ['sop2-pomax', 'sop2-pomax-pct']]) {
      const raw = $(inpId).value;
      const val = Number(raw);
      $(pctId).textContent = (raw === '' || !Number.isFinite(val) || tot <= 0)
        ? '—%'
        : `${((val / tot) * 100).toFixed(2)}%`;
    }
  }

  function pieceInputWithPctBadge(cls, orderedQty) {
    const wrap = document.createElement('span');
    wrap.style.display = 'inline-flex';
    wrap.style.alignItems = 'center';
    wrap.style.gap = '6px';

    const inp = document.createElement('input');
    inp.type = 'number';
    inp.className = cls;
    inp.min = '0';
    inp.step = '1';
    inp.placeholder = 'pcs';

    const pct = document.createElement('small');
    pct.style.color = '#64748b';
    pct.style.fontSize = '11px';
    pct.textContent = '—%';

    inp.addEventListener('input', () => {
      const val = Number(inp.value);
      if (inp.value === '' || !Number.isFinite(val) || orderedQty <= 0) {
        pct.textContent = '—%';
      } else {
        pct.textContent = `${((val / orderedQty) * 100).toFixed(2)}%`;
      }
    });

    wrap.append(inp, pct);
    return wrap;
  }

  async function orders() {
    try {
      const result = await api('/api/v1/cutting/lay-drafts');
      const options = $('sop2-order');
      for (const o of result.orders || []) {
        const el = document.createElement('option');
        el.value = o.intake_id;
        el.textContent = `${o.po_number} · ${o.style_code} · ${numeric(o.ordered_qty)} units`;
        options.appendChild(el);
      }
      status(`Loaded ${(result.orders || []).length} recent staged orders. Choose one for source-backed control.`);
    } catch (err) {
      status(`Unable to load buyer order register: ${err.message}`, true);
    }
  }

  function displayBoard(d) {
    $('m-version').textContent = d.target_version ? `v${d.target_version}` : 'Not frozen';
    const lines = d.lines || [];
    let planned = 0, signed = 0, balance = 0;
    const table = $('sop2-ledger');
    table.replaceChildren();
    for (const line of lines) {
      planned += Number(line.draft_planned);
      signed += Number(line.signed_released_equivalent);
      if (line.frozen_target !== undefined) balance += Number(line.balance_after_signed_release);
      const row = document.createElement('tr');
      [
        line.color_code,
        line.size_code,
        format(line.buyer_ordered),
        line.frozen_target === undefined ? '—' : format(line.frozen_target),
        format(line.draft_planned),
        format(line.operator_reported),
        format(line.signed_released_equivalent),
        line.frozen_target === undefined ? '—' : format(line.balance_after_signed_release)
      ].forEach(v => row.appendChild(td(v)));
      table.appendChild(row);
    }
    if (!lines.length) {
      const row = document.createElement('tr');
      const cell = td('No buyer SKU records');
      cell.colSpan = 8;
      row.appendChild(cell);
      table.appendChild(row);
    }
    $('m-planned').textContent = format(planned);
    $('m-released').textContent = format(signed);
    $('m-balance').textContent = d.target_version ? format(balance) : 'Not frozen';
    const alerts = $('sop2-alerts');
    alerts.replaceChildren();
    const notes = (d.alerts || []);
    if (!d.target_version) notes.push('CUT TARGET NOT FROZEN: exact per-size production balance cannot be certified.');
    if (!notes.length) notes.push('No quantity exceptions in the current source-backed register. Other evidence gates remain pending.');
    notes.forEach(message => {
      const li = document.createElement('li');
      li.textContent = message;
      alerts.appendChild(li);
    });
    $('sop2-freeze').disabled = !!d.target_version;
    status(`PO ${d.po_number} · ${d.style} · ${lines.length} size/colour combinations. Signed releases are not final QC acceptance.`);
  }

  function updateTargetsFromSource() {
    const root = $('sop2-target-input');
    root.replaceChildren();
    $('sop2-pomin').value = '';
    $('sop2-pomax').value = '';
    updatePOPctBadges();

    for (const s of sourceLines) {
      const ordered = Number(s.ordered_qty);
      const tr = document.createElement('tr');
      tr.dataset.color = s.color_code;
      tr.dataset.size = s.size_code;
      tr.dataset.ordered = String(ordered);

      tr.appendChild(td(s.color_code));
      tr.appendChild(td(s.size_code));
      tr.appendChild(td(format(ordered)));

      const minCell = td('');
      const maxCell = td('');
      const targetCell = td('');
      minCell.appendChild(pieceInputWithPctBadge('extra-min-pcs', ordered));
      maxCell.appendChild(pieceInputWithPctBadge('extra-max-pcs', ordered));

      const targetInp = document.createElement('input');
      targetInp.type = 'number';
      targetInp.className = 'exact-target';
      targetInp.min = String(ordered);
      targetInp.step = '1';
      targetInp.placeholder = 'exact pcs';
      targetCell.appendChild(targetInp);

      tr.append(minCell, maxCell, targetCell);
      root.appendChild(tr);
    }
  }

  function prefillSolver() {
    const sample = {
      skus: sourceLines.map(s => ({ key: `${s.color_code}|${s.size_code}`, ordered: Number(s.ordered_qty), min_extra_bp: 0, max_extra_bp: 0 })),
      po_min_extra_bp: 0,
      po_max_extra_bp: 0,
      max_cuts: 24,
      max_states: 40000,
      markers: []
    };
    $('sop2-solver-json').value = JSON.stringify(sample, null, 2);
    $('sop2-solver-result').textContent = 'Enter approved marker IDs, length, width, table length, max plies, expected minutes and color|size ratios. Unverified marker geometry must not be represented as approved.';
  }

  async function load() {
    const id = $('sop2-order').value;
    if (!id) { status('Select a purchase order.', true); return; }
    selected = id;
    requestKey = '';
    try {
      const [board, source] = await Promise.all([
        api(`/api/v1/cutting/sop2/control-tower?intake_id=${encodeURIComponent(id)}`),
        api(`/api/v1/cutting/lay-drafts?intake_id=${encodeURIComponent(id)}`)
      ]);
      if (selected !== id) return;
      const groups = new Map();
      for (const line of source.skus || []) {
        const key = `${line.color_code}\u0000${line.size_code}`;
        const current = groups.get(key);
        if (current) current.ordered_qty = Number(current.ordered_qty) + Number(line.ordered_qty);
        else groups.set(key, { color_code: line.color_code, size_code: line.size_code, ordered_qty: Number(line.ordered_qty) });
      }
      sourceLines = [...groups.values()];
      displayBoard(board);
      updateTargetsFromSource();
      prefillSolver();
    } catch (err) {
      status(`Could not load source-linked cutting control tower: ${err.message}`, true);
    }
  }

  async function freeze() {
    if (!selected) { status('Select a buyer order.', true); return; }
    const lines = [];
    for (const row of $('sop2-target-input').querySelectorAll('tr')) {
      const minRaw = row.querySelector('.extra-min-pcs').value;
      const maxRaw = row.querySelector('.extra-max-pcs').value;
      const tgtRaw = row.querySelector('.exact-target').value;
      if (minRaw === '' || maxRaw === '' || tgtRaw === '') {
        status(`Enter min extra (pcs), max extra (pcs), and frozen target for ${row.dataset.color} / ${row.dataset.size}.`, true);
        return;
      }
      lines.push({
        color_code: row.dataset.color,
        size_code: row.dataset.size,
        min_extra_pcs: Number(minRaw),
        max_extra_pcs: Number(maxRaw),
        target: Number(tgtRaw)
      });
    }
    const poMinRaw = $('sop2-pomin').value;
    const poMaxRaw = $('sop2-pomax').value;
    if (poMinRaw === '' || poMaxRaw === '') {
      status('Enter PO-wide minimum and maximum extra (pcs) before freezing.', true);
      return;
    }
    const body = {
      intake_id: selected,
      request_key: newKey(),
      po_min_extra_pcs: Number(poMinRaw),
      po_max_extra_pcs: Number(poMaxRaw),
      group_by_shade: !!($('sop2-group-shade') && $('sop2-group-shade').checked),
      lines,
      actor_note: $('sop2-actor').value.trim(),
      reason: $('sop2-reason').value.trim()
    };
    try {
      const d = await api('/api/v1/cutting/sop2/targets', body);
      status(`Recorded immutable development target v${d.target.version}. This does not authorize physical cutting.`);
      requestKey = '';
      await load();
    } catch (err) {
      status(`Cannot freeze target: ${err.message}`, true);
    }
  }

  async function solve() {
    try {
      const request = JSON.parse($('sop2-solver-json').value);
      const result = await api('/api/v1/cutting/sop2/solve', request);
      $('sop2-solver-result').textContent = JSON.stringify(result, null, 2);
    } catch (err) {
      $('sop2-solver-result').textContent = `Optimization blocked: ${err.message}`;
    }
  }

  $('sop2-load').addEventListener('click', load);
  $('sop2-freeze').addEventListener('click', freeze);
  $('sop2-solve').addEventListener('click', solve);
  $('mk-add')?.addEventListener('click', () => {
    try {
      const req = JSON.parse($('sop2-solver-json').value || '{"markers":[]}');
      req.markers = req.markers || [];
      const ratios = {};
      for (const pair of ($('mk-ratios').value || '').split(',').map(s => s.trim()).filter(Boolean)) {
        const [k, v] = pair.split(':');
        if (k && Number(v) > 0) ratios[k.trim()] = Number(v);
      }
      req.markers.push({
        id: ($('mk-id').value || 'MARK-NEW').trim(),
        fabric_sku: 'APPROVED-FAB',
        shade: 'SHADE-A',
        length_mm: Number($('mk-len').value) || 7500,
        width_mm: Number($('mk-wid').value) || 1500,
        table_length_mm: 9000,
        max_plies: Number($('mk-plies').value) || 55,
        minutes_per_cut: 45,
        ratios,
        approved: true
      });
      $('sop2-solver-json').value = JSON.stringify(req, null, 2);
      status('Added marker candidate to solver request.');
    } catch (err) {
      status('Could not update solver JSON: ' + err.message, true);
    }
  });
  $('sop2-order').addEventListener('change', () => { selected = ''; sourceLines = []; requestKey = ''; });
  $('sop2-target-input').addEventListener('input', () => { requestKey = ''; });
  ['sop2-pomin', 'sop2-pomax'].forEach(id => $(id).addEventListener('input', () => { requestKey = ''; updatePOPctBadges(); }));
  ['sop2-reason', 'sop2-actor'].forEach(id => $(id).addEventListener('input', () => { requestKey = ''; }));
  if ((location.hostname === '127.0.0.1' || location.hostname === 'localhost') &&
      document.querySelector('.navlinks')) {
    const training = document.createElement('a');
    training.href = '/cutting/demo';
    training.textContent = '▶ Cutter guided demo';
    document.querySelector('.navlinks').prepend(training);
  }
  orders();
})();