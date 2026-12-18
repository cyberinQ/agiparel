// Author: Sunil Jain, CyberinQ LLC — Full S1–S5 Costing & Planning Preview controller
(() => {
  'use strict';
  const $ = id => document.getElementById(id);
  const today = new Date();
  const iso = d => d.toISOString().slice(0, 10);
  const addDays = (d, n) => { const x = new Date(d); x.setDate(x.getDate() + n); return x; };

  $('order-date').value = iso(today);
  $('ship-date').value = iso(addDays(today, 65));
  $('tent-date').value = iso(addDays(today, 10));
  $('valid-date').value = iso(addDays(today, 14));

  let state = { sheetId: null, versionId: null, verdict: 'PENDING', stale: true, lastPreview: null, lastPrice: null, scenarios: [], factoryContext: null, loadedOrderDetails: null, loadedSKUMeta: new Map() };
  async function loadFactoryContext() {
    try {
      const res = await fetch('/api/v1/costing/factory-context', { credentials: 'same-origin', cache: 'no-store' });
      if (!res.ok) return;
      state.factoryContext = await res.json();
    } catch {}
  }
  void loadFactoryContext();

  function setStage(stage) {
    if (typeof applyStageView === 'function') { applyStageView(stage); return; }
    document.querySelectorAll('#stage-pills .stage-pill').forEach(p => p.classList.toggle('active', p.dataset.stage === stage));
  }

  function updateCostingContextAndDock(isSaved) {
    const style = ($('style-id')?.value || '').trim();
    const po = ($('po-ref')?.value || '').trim();
    const buyer = ($('buyer-id')?.value || '').trim();
    const obId = ($('ob-id')?.value || '').trim();
    const qty = ($('out-qty')?.textContent || '').trim();
    const ctxOrder = $('ctx-order-summary');
    const ctxOb = $('ctx-ob-summary');
    if (ctxOrder) {
      const parts = [style && `Style ${style}`, po && `PO ${po}`, buyer && `Buyer ${buyer}`, qty && qty !== '—' && `${qty} pcs`].filter(Boolean);
      ctxOrder.textContent = parts.length ? parts.join(' · ') : 'Select or load a Buyer Order (Mod 02) to begin';
    }
    if (ctxOb) {
      const samSum = Array.from($('ob-body')?.querySelectorAll('tr') || []).reduce((a, tr) => a + (Number(tr.querySelectorAll('input')[3]?.value) || 0), 0);
      ctxOb.textContent = obId ? `${obId} (${samSum.toFixed(2)} SAM)` : (samSum > 0 ? `Draft OB (${samSum.toFixed(2)} SAM)` : 'Not yet synced');
    }
    const dot = $('costing-wip-dot');
    const txt = $('costing-wip-text');
    if (dot) dot.className = 'costing-wip-dot' + (state.stale && !isSaved ? ' dirty' : '');
    if (txt) {
      txt.textContent = (state.stale && !isSaved)
        ? 'Unsaved changes — click Save WIP'
        : (state.sheetId ? `Saved Quote (${style || state.sheetId.slice(0, 8)})` : 'All changes saved');
    }
  }

  $('btn-float-save-wip')?.addEventListener('click', () => { $('btn-save-draft')?.click(); });
  $('btn-float-preview')?.addEventListener('click', () => { $('btn-run-preview')?.click(); });

  function markStale() {
    state.stale = true;
    $('preview-card').classList.add('preview-stale');
    $('stale-banner').textContent = 'Stale – recompute preview before Submit';
    $('btn-submit').disabled = true;
    updateCostingContextAndDock(false);
  }

  document.addEventListener('input', e => {
    if (e.target.closest('#tab-matrix, #tab-bom, #tab-ob, #tab-other') || ['unit-id','buyer-id','style-id','po-ref','order-date','ship-date','tent-date','valid-date','ob-id','margin-pct','quote-currency','fx-rate'].includes(e.target.id)) {
      markStale();
    }
  });

  document.querySelectorAll('.tab-btn').forEach(btn => {
    btn.addEventListener('click', () => {
      document.querySelectorAll('.tab-btn').forEach(b => b.classList.remove('active'));
      document.querySelectorAll('.tab-pane').forEach(p => p.hidden = true);
      btn.classList.add('active');
      $(btn.dataset.tab).hidden = false;
      if (btn.dataset.tab === 'tab-s3') setStage('S3');
    });
  });

  document.addEventListener('click', e => {
    if (e.target.classList.contains('rm-row')) {
      const tbody = e.target.closest('tbody');
      if (tbody && tbody.children.length > 1) { e.target.closest('tr').remove(); markStale(); }
    }
  });

  $('add-matrix-row').addEventListener('click', () => {
    const tr = document.createElement('tr');
    tr.innerHTML = '<td><input value="NAVY" /></td><td><input value="36/30" /></td><td><input placeholder="UPC" /></td><td><input type="number" value="1000" /></td><td><button type="button" class="danger rm-row">×</button></td>';
    $('matrix-body').appendChild(tr); markStale();
  });

  $('add-bom-row').addEventListener('click', () => {
    const tr = document.createElement('tr');
    tr.innerHTML = '<td><input placeholder="ITEM-SKU" /></td><td><select><option value="FABRIC">FABRIC</option><option value="TRIM" selected>TRIM</option></select></td><td><input value="SUP-03" /></td><td><input type="number" step="0.01" value="1.00" /></td><td><input value="PCS" /></td><td><input type="number" step="0.1" value="2" /></td><td><input type="number" step="0.01" value="0.15" /></td><td><input type="number" value="0" /></td><td><input type="number" value="14" /></td><td><button type="button" class="danger rm-row">×</button></td>';
    $('bom-body').appendChild(tr); markStale();
  });

  $('add-ob-row').addEventListener('click', () => {
    const tr = document.createElement('tr');
    const seq = ($('ob-body').children.length + 1) * 10;
    tr.innerHTML = `<td><input value="OP-${seq}" /></td><td><input type="number" value="${seq}" /></td><td><input value="SINGLE_NEEDLE_LOCKSTITCH" /></td><td><select><option value="A">A</option><option value="B" selected>B</option><option value="C">C</option></select></td><td><input type="number" step="0.01" value="0.50" /></td><td><input type="checkbox" /></td><td><button type="button" class="danger rm-row">×</button></td>`;
    $('ob-body').appendChild(tr); markStale();
  });

  $('add-cost-row').addEventListener('click', () => {
    const tr = document.createElement('tr');
    tr.innerHTML = '<td><input value="PACKING_MATERIAL" /></td><td><select><option value="RATE">RATE</option><option value="MANUAL" selected>MANUAL</option></select></td><td><input value="" /></td><td><input type="number" step="0.01" value="0.20" /></td><td><input placeholder="Required note (min 5 chars)" /></td><td><button type="button" class="danger rm-row">×</button></td>';
    $('cost-body').appendChild(tr); markStale();
  });

  function readMatrix() {
    return Array.from($('matrix-body').querySelectorAll('tr')).map(tr => {
      const inputs = tr.querySelectorAll('input');
      return { colour: inputs[0].value.trim(), size: inputs[1].value.trim(), upc: inputs[2].value.trim(), qty: Number(inputs[3].value) || 0 };
    });
  }

  function readBOM() {
    const now = new Date().toISOString();
    return Array.from($('bom-body').querySelectorAll('tr')).map(tr => {
      const inputs = tr.querySelectorAll('input');
      const cat = tr.querySelector('select').value;
      return {
        item_id: inputs[0].value.trim(),
        category: cat,
        supplier_id: inputs[1].value.trim(),
        raw_consumption: inputs[2].value.trim(),
        uom: inputs[3].value.trim(),
        purchase_unit_multiple: 1,
        wastage_pct: Number(inputs[4].value) || 0,
        unit_price: Number(inputs[5].value) || 0,
        price_currency: $('quote-currency').value,
        avail_unreserved_stock: Number(inputs[6].value) || 0,
        stock_snapshot_at: now,
        lead_time_days: Number(inputs[7].value) || 0
      };
    });
  }

  function readOB() {
    return Array.from($('ob-body').querySelectorAll('tr')).map(tr => {
      const inputs = tr.querySelectorAll('input');
      const grade = tr.querySelector('select').value;
      return {
        operation_id: inputs[0].value.trim(),
        sequence: Number(inputs[1].value) || 10,
        machine_type_id: inputs[2].value.trim(),
        skill_grade: grade,
        sam: Number(inputs[3].value) || 0,
        is_critical: inputs[4].checked
      };
    });
  }

  function readCostLines() {
    return Array.from($('cost-body').querySelectorAll('tr')).map(tr => {
      const inputs = tr.querySelectorAll('input');
      const basis = tr.querySelector('select').value;
      return {
        cost_type: inputs[0].value.trim(),
        basis,
        rate_ref: inputs[1].value.trim(),
        amount_per_pc: Number(inputs[2].value) || 0,
        note: inputs[3].value.trim()
      };
    });
  }

  $('btn-save-draft').addEventListener('click', async () => {
    setStage('S2');
    $('status-msg').textContent = 'Validating V1–V6 rules & saving draft...';
    const payload = {
      unit_id: $('unit-id').value.trim(),
      buyer_id: $('buyer-id').value.trim(),
      style_id: $('style-id').value.trim(),
      po_ref: $('po-ref').value.trim(),
      currency: $('quote-currency').value,
      order_date: $('order-date').value,
      requested_ship_date: $('ship-date').value,
      tentative_confirmation_date: $('tent-date').value,
      quote_valid_until: $('valid-date').value,
      lines: readMatrix(),
      bom_lines: readBOM(),
      ob_id: $('ob-id').value.trim(),
      ob_version: 1,
      ob_state: 'RELEASED',
      ob_operations: readOB(),
      cost_lines: readCostLines(),
      margin_pct: Number($('margin-pct').value),
      fx_rate_ref: $('quote-currency').value + '-BASE',
      fx_rate: Number($('fx-rate').value) || 1.0
    };
    const res = await fetch('/api/v1/costing/sheets', {
      method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(payload)
    });
    if (!res.ok) { $('status-msg').textContent = 'Blocked: ' + await res.text(); return; }
    const data = await res.json();
    state.sheetId = data.sheet_id;
    state.versionId = data.version_id;
    state.lastPrice = data.price_summary;
    $('out-qty').textContent = data.matrix.total_qty.toLocaleString();
    $('out-cpm').textContent = '$' + Number(data.cpm_used).toFixed(4) + '/min (' + data.cpm_period + ')';
    $('out-mat').textContent = '$' + Number(data.price_summary.material_per_pc).toFixed(4);
    $('out-cm').textContent = '$' + Number(data.price_summary.cm_per_pc).toFixed(4);
    const quotedFob = Number((data.price_summary.fob_per_pc ?? data.price_summary.fob_pc));
    $('out-fob').textContent = '$' + quotedFob.toFixed(4);
    if (typeof renderPriceSummary === 'function') renderPriceSummary(data.price_summary);
    markStale();
    const targetFobNum = Number(String(state.loadedOrderDetails?.unit_cost || '').replace(/[^0-9.]/g, ''));
    const fobNote = targetFobNum > 0
      ? ` Buyer target FOB $${targetFobNum.toFixed(2)} vs quoted $${quotedFob.toFixed(2)} (${quotedFob - targetFobNum >= 0 ? '+' : ''}${(quotedFob - targetFobNum).toFixed(2)}).`
      : '';
    $('status-msg').textContent = 'Draft v' + data.version_no + ' saved.' + fobNote + ' Run Planning Preview next.';
  });

  $('btn-run-preview').addEventListener('click', async () => {
    if (!state.versionId) { $('status-msg').textContent = 'Save draft first.'; return; }
    const res = await fetch('/api/v1/costing/preview', {
      method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify((() => {
        const ops = readOB();
        const totalSAM = ops.reduce((acc, o) => acc + (Number(o.sam) || 0), 0) || 1.45;
        const availMin = (state.factoryContext && state.factoryContext.daily_available_minutes > 0)
          ? state.factoryContext.daily_available_minutes
          : 4800;
        const peakPcs = Math.max(100, Math.floor((availMin * 0.75) / totalSAM));
        return {
          version_id: state.versionId,
          peak_target_pcs_per_day: peakPcs,
          minutes_per_operator_per_day: 480,
          daily_ramp_pcs: [Math.max(50, Math.floor(peakPcs * 0.4)), Math.max(80, Math.floor(peakPcs * 0.75)), peakPcs],
          ob_operations: ops,
          owned_machines_by_type: (state.factoryContext && Object.keys(state.factoryContext.owned_machines_by_type || {}).length)
            ? state.factoryContext.owned_machines_by_type
            : { SINGLE_NEEDLE_LOCKSTITCH: 5, OVERLOCK_4_THREAD: 3 },
          pool_operators_by_grade: (state.factoryContext && Object.keys(state.factoryContext.pool_operators_by_grade || {}).length)
            ? state.factoryContext.pool_operators_by_grade
            : { A: 6, B: 2 },
          daily_available_minutes: availMin,
          daily_committed_minutes: 0
        };
      })())
    });
    if (!res.ok) { $('status-msg').textContent = 'Preview error: ' + await res.text(); return; }
    const data = await res.json();
    const p = data.preview;
    state.stale = false;
    state.verdict = p.verdict;
    state.lastPreview = p;
    $('preview-card').classList.remove('preview-stale');
    $('stale-banner').textContent = 'Fresh snapshot #' + p.input_snapshot_hash.slice(0, 10);
    const badge = $('verdict-badge');
    badge.className = 'verdict-chip verdict-' + p.verdict;
    badge.textContent = p.verdict;
    $('out-cut').textContent = p.latest_plan_cut_date.slice(0, 10);
    $('out-exf').textContent = p.earliest_feasible_ex_factory.slice(0, 10);
    $('out-slack').textContent = p.slack_days + ' days';
    const ul = $('reasons-list');
    ul.innerHTML = '';
    (p.reasons || ['All material, machine, skill and capacity checks GREEN']).forEach(r => {
      const li = document.createElement('li'); li.textContent = r; ul.appendChild(li);
    });
    $('s3-detail-host').textContent = `Latest Plan Cut: ${p.latest_plan_cut_date.slice(0, 10)} · Earliest Feasible Ex-Factory: ${p.earliest_feasible_ex_factory.slice(0, 10)} · Slack: ${p.slack_days} days · Verdict: ${p.verdict}`;
    $('replan-panel').hidden = (p.verdict === 'GREEN');
    $('btn-submit').disabled = (p.verdict !== 'GREEN');
    $('status-msg').textContent = p.verdict === 'GREEN'
      ? 'Preview GREEN — ready to submit.'
      : 'Verdict ' + p.verdict + ': D5 prohibits override. Complete joint re-plan below before Submit.';
  });

  function renderScenarios() {
    const grid = $('scenario-compare-grid');
    if (!grid) return;
    grid.replaceChildren();
    state.scenarios.forEach((sc, idx) => {
      const card = document.createElement('div');
      card.className = 'panel-card';
      card.style.marginBottom = '0';
      const stg = document.createElement('strong'); stg.textContent = sc.name || `Scenario ${idx + 1}`;
      const p1 = document.createElement('p'); p1.style.margin = '4px 0'; p1.textContent = `Ship: ${sc.ship || '—'} · Unit: ${sc.unit || '—'}`;
      const p2 = document.createElement('p'); p2.style.margin = '4px 0'; p2.textContent = `FOB: ${sc.fob || '—'} · Slack: ${sc.slack ?? '—'}d`;
      const sp = document.createElement('span'); sp.className = 'verdict-chip verdict-' + String(sc.verdict || 'PENDING').replace(/[^A-Z]/g, ''); sp.textContent = sc.verdict || 'PENDING';
      card.append(stg, p1, p2, sp);
      grid.appendChild(card);
    });
  }

  async function loadPersistedScenarios(sheetId) {
    if (!sheetId) return;
    try {
      const res = await fetch('/api/v1/costing/scenarios?sheet_id=' + encodeURIComponent(sheetId), { credentials: 'same-origin', cache: 'no-store' });
      if (!res.ok) return;
      const data = await res.json();
      const rows = data.scenarios || [];
      if (rows.length) {
        state.scenarios = rows.map(r => {
          const p = r.parameters || {};
          return { name: r.name, ship: p.ship || '', unit: p.unit || '', fob: p.fob || '', verdict: p.verdict || 'PENDING', slack: p.slack ?? '' };
        });
        renderScenarios();
      }
    } catch {}
  }

  $('btn-save-scenario').addEventListener('click', async () => {
    if (!state.lastPreview || !state.lastPrice) { $('status-msg').textContent = 'Save draft and run preview before snapshotting a scenario.'; return; }
    if (state.scenarios.length >= 3) state.scenarios.shift();
    const slot = Math.min(3, state.scenarios.length + 1);
    const sc = {
      name: `Scenario ${slot} (${$('ship-date').value || 'Draft'})`,
      ship: $('ship-date').value,
      unit: $('unit-id').value,
      fob: $('out-fob').textContent,
      verdict: state.verdict,
      slack: state.lastPreview.slack_days
    };
    state.scenarios.push(sc);
    renderScenarios();
    if (state.sheetId) {
      try {
        const res = await fetch('/api/v1/costing/scenarios', {
          method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({
            sheet_id: state.sheetId,
            version_no: 1,
            scenario_slot: slot,
            name: sc.name,
            parameters: sc,
            is_quoted: false,
            actor_id: ($('active-role')?.value || 'merchandiser').toLowerCase()
          })
        });
        if (res.ok) $('status-msg').textContent = `Scenario ${slot} persisted to PostgreSQL for side-by-side comparison.`;
      } catch {}
    }
  });

  $('btn-record-replan').addEventListener('click', async () => {
    const participants = $('replan-participants').value.split(',').map(s => s.trim()).filter(Boolean);
    const reason = $('replan-reason').value.trim();
    const res = await fetch('/api/v1/costing/replan', {
      method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ sheet_id: state.sheetId, trigger_kind: state.verdict, participants, changes: { agreed_replan: true }, reason })
    });
    if (!res.ok) { $('status-msg').textContent = 'Re-plan blocked: ' + await res.text(); return; }
    $('btn-submit').disabled = false;
    $('status-msg').textContent = 'Joint re-plan recorded. Submit enabled.';
  });

  $('btn-submit').addEventListener('click', async () => {
    const res = await fetch('/api/v1/costing/submit', {
      method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ version_id: state.versionId, actor_id: $('active-role').value.toLowerCase() })
    });
    if (!res.ok) { $('status-msg').textContent = 'Submit blocked: ' + await res.text(); return; }
    setStage('S4');
    $('btn-submit').disabled = true;
    $('btn-approve').disabled = false;
    $('s4-reject-panel').hidden = false;
    $('status-msg').textContent = 'Submitted & frozen (V9). Ready for S4 Approval.';
  });

  $('btn-approve').addEventListener('click', async () => {
    const note = $('s4-decision-note').value.trim() || 'Approved with capacity hold';
    const res = await fetch('/api/v1/costing/decide', {
      method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ version_id: state.versionId, approver_id: $('active-role').value.toLowerCase(), decision: 'APPROVED', reason: note, device: window.innerWidth < 768 ? 'PHONE' : 'DESKTOP' })
    });
    if (!res.ok) { $('status-msg').textContent = 'Approval failed: ' + await res.text(); return; }
    setStage('S5');
    $('btn-approve').disabled = true;
    $('s4-reject-panel').hidden = true;
    $('btn-confirm').disabled = false;
    $('status-msg').textContent = 'Quote Approved (QUOTED) & Capacity Held until tentative confirmation date (D2).';
  });

  $('btn-reject').addEventListener('click', async () => {
    const note = $('s4-decision-note').value.trim();
    if (note.length < 20) { $('status-msg').textContent = 'Rejection requires a written reason (minimum 20 characters).'; return; }
    const res = await fetch('/api/v1/costing/decide', {
      method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ version_id: state.versionId, approver_id: $('active-role').value.toLowerCase(), decision: 'REJECTED', reason: note, device: window.innerWidth < 768 ? 'PHONE' : 'DESKTOP' })
    });
    if (!res.ok) { $('status-msg').textContent = 'Rejection failed: ' + await res.text(); return; }
    setStage('S2');
    $('btn-approve').disabled = true;
    $('s4-reject-panel').hidden = true;
    $('status-msg').textContent = 'Quote Rejected and returned to Draft for revision.';
  });

  $('btn-confirm').addEventListener('click', async () => {
    const res = await fetch('/api/v1/costing/confirm', {
      method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ version_id: state.versionId, actor_id: $('active-role').value.toLowerCase() })
    });
    if (!res.ok) { $('status-msg').textContent = 'Confirm blocked: ' + await res.text(); return; }
    const data = await res.json();
    $('btn-confirm').disabled = true;
    $('status-msg').textContent = 'Order CONFIRMED! Immutable PlanningBaseline ' + data.baseline_id + ' handed off to Planning & Sourcing (FR-13).';
  });

  function escAttr(v) {
    return String(v ?? '').replace(/&/g, '&amp;').replace(/"/g, '&quot;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
  }

  function refreshCostingDrawings() {
    const host = $('costing-drawings-host');
    if (!host || !window.AgiparelDrawingsPanel) return;
    const styleCode = ($('style-id')?.value || '').trim().toUpperCase();
    const poNum = ($('po-ref')?.value || '').trim();
    void window.AgiparelDrawingsPanel.loadInto(host, { style: styleCode, po: poNum, limit: 10 }, {
      title: 'Tech Pack Drawings & Sketches (In-Situ Reference)',
      defaultOpen: false
    });
  }

  function refreshOBBulletinLink() {
    const link = $('link-open-ob-bulletin');
    const topOB = $('nav-costing-ob');
    const styleCode = ($('style-id')?.value || '').trim().toUpperCase();
    const poNum = ($('po-ref')?.value || '').trim();
    const qs = new URLSearchParams();
    if (styleCode) qs.set('style', styleCode);
    if (poNum) qs.set('po', poNum);
    const obHref = '/operation-bulletin' + (qs.toString() ? '?' + qs.toString() : '');
    if (link) link.href = obHref;
    if (topOB) topOB.href = obHref;
    refreshCostingDrawings();
  }

  async function syncOBBulletinIntoCosting(styleCode, poNum, showMsg) {
    refreshOBBulletinLink();
    if (!styleCode) {
      if (showMsg) $('status-msg').textContent = 'Enter a Style ID first to sync its Operation Bulletin.';
      return false;
    }
    try {
      const qs = new URLSearchParams({ style: styleCode });
      if (poNum) qs.set('po', poNum);
      const obRes = await fetch('/api/v1/operation-bulletin?' + qs.toString(), { credentials: 'same-origin', cache: 'no-store' });
      if (obRes.ok) {
        const obJson = await obRes.json();
        const b = obJson && obJson.bulletin;
        if (b && Array.isArray(b.operations) && b.operations.length && $('ob-body')) {
          const obBody = $('ob-body');
          const billableOps = b.operations.filter(op => Number(op.sam) > 0);
          if (billableOps.length) {
            obBody.replaceChildren();
            billableOps.forEach((op, idx) => {
              const seq = (idx + 1) * 10;
              const grade = ['A', 'B', 'C'].includes(String(op.skill_grade || '').toUpperCase()) ? String(op.skill_grade).toUpperCase() : 'B';
              const sam = Number(op.sam).toFixed(2);
              const isCrit = grade === 'A' || !!op.is_bottleneck;
              const mClass = op.canonical_machine_class || op.machine_type || 'SINGLE_NEEDLE_LOCKSTITCH';
              const tr = document.createElement('tr');
              tr.innerHTML = `<td><input value="${escAttr(op.operation_id || ('OP-' + seq))}" title="${escAttr((op.section ? op.section + ' · ' : '') + (op.description || ''))}" /></td><td><input type="number" value="${seq}" /></td><td><input value="${escAttr(mClass)}" /></td><td><select><option value="A"${grade==='A'?' selected':''}>A</option><option value="B"${grade==='B'?' selected':''}>B</option><option value="C"${grade==='C'?' selected':''}>C</option></select></td><td><input type="number" step="0.01" value="${sam}" /></td><td><input type="checkbox"${isCrit?' checked':''} /></td><td><button type="button" class="danger rm-row">×</button></td>`;
              obBody.appendChild(tr);
            });
            if ($('ob-id')) $('ob-id').value = `OB-${b.style_code}-V${b.version_no || 1}`;
            const banner = $('ob-bulletin-banner');
            if (banner) {
              const omitted = b.operations.length - billableOps.length;
              const sum = b.summary || {};
              banner.innerHTML = `Loaded <strong>${escAttr(b.style_code)} v${b.version_no || 1} (${escAttr(b.status)})</strong> · Total SAM <strong>${Number(sum.total_sam || 0).toFixed(2)}</strong> (Mc ${Number(sum.machine_sam || 0).toFixed(2)} · Man ${Number(sum.manual_sam || 0).toFixed(2)}) · Peak Target ${Number(sum.peak_target || 0).toLocaleString()}/day · ${Number(sum.total_manpower || 0)} MP` + (omitted > 0 ? ` · ${omitted} zero-SAM QC checker row(s) omitted from CM calculation.` : '.');
            }
            if (showMsg) $('status-msg').textContent = `Synced ${billableOps.length} operation(s) from Operation Bulletin v${b.version_no || 1} (${b.status}).`;
            return true;
          }
        }
      }
    } catch {}
    if (showMsg) $('status-msg').textContent = 'No saved server Operation Bulletin found for this Style # yet — click "Open / Approve Full OB Bulletin" to create one.';
    return false;
  }

  if ($('btn-sync-ob-bulletin')) {
    $('btn-sync-ob-bulletin').addEventListener('click', () => {
      syncOBBulletinIntoCosting(($('style-id')?.value || '').trim().toUpperCase(), ($('po-ref')?.value || '').trim(), true);
    });
  }
  if ($('style-id')) $('style-id').addEventListener('change', refreshOBBulletinLink);
  if ($('po-ref')) $('po-ref').addEventListener('change', refreshOBBulletinLink);

  async function loadIntakeIntoCosting(intakeId) {
    if (!intakeId) return;
    $('status-msg').textContent = 'Loading saved Module 02 order…';
    try {
      const [res, preRes] = await Promise.all([
        fetch('/api/v1/order-intake?id=' + encodeURIComponent(intakeId), { credentials: 'same-origin', cache: 'no-store' }),
        fetch('/api/v1/material-scenario/prefill?intake=' + encodeURIComponent(intakeId), { credentials: 'same-origin', cache: 'no-store' })
      ]);
      let o;
      if (String(intakeId).startsWith('ob:')) {
        const obId = String(intakeId).slice(3);
        const obRes = await fetch(`/api/v1/operation-bulletin?id=${encodeURIComponent(obId)}`, { credentials: 'same-origin', cache: 'no-store' });
        if (!obRes.ok) { $('status-msg').textContent = 'Could not load Operation Bulletin: HTTP ' + obRes.status; return; }
        const obPayload = await obRes.json();
        const b = obPayload.bulletin || obPayload;
        const qty = Number(b.order_qty || b.planned_target_per_day || 0);
        const unitCode = (b.factory_id || document.querySelector('#cpm-unit, [id*="unit"]')?.value || 'UNIT-01').trim();
        const unitEl = $('unit-id') || document.querySelector('input[placeholder="e.g. UNIT-01"]');
        if (unitEl && !unitEl.value.trim()) unitEl.value = unitCode;
        const fabDesc = String(b.fabric || '').trim();
        const seededBom = fabDesc ? [{
          material_sku: fabDesc.slice(0, 40).toUpperCase().replace(/[^A-Z0-9]+/g, '-').replace(/^-|-$/g, '') || 'MAIN-FABRIC',
          category: 'FABRIC',
          uom: 'M',
          supplier_name: '',
          description: fabDesc,
          per_garment: '1.35',
          allowance_value: '2',
          allowance_mode: 'PCT'
        }] : [];
        o = {
          id: `ob:${b.id}`,
          po_number: b.po_number || '',
          style_code: b.style_code || '',
          buyer_id: b.buyer || '',
          customer_name: b.buyer || '',
          order_details: {
            customer: b.buyer || '',
            delivery_date: b.delivery_date || ''
          },
          skus: qty > 0 ? [{ color: 'STANDARD', size: b.size_range || 'ALL', quantity: qty }] : [],
          bom: seededBom
        };
      } else {
        if (!res.ok) { $('status-msg').textContent = 'Could not load order: HTTP ' + res.status; return; }
        o = await res.json();
      }
      const preJson = preRes.ok ? await preRes.json() : {};
      const ch03Rates = preJson.rates_by_sku || {};
      const stockBySKU = {};
      for (const lot of (preJson.stock_lots || [])) {
        const st = String(lot.inspection_status || '').toUpperCase();
        if (st !== 'ACCEPTED_PASS' && st !== 'PASS') continue;
        const k = String(lot.material_sku || '').toUpperCase().trim();
        stockBySKU[k] = (stockBySKU[k] || 0) + (Number(lot.available_qty) || 0);
      }
      const od = o.order_details || null;
      state.loadedOrderDetails = od;
      state.loadedSKUMeta = new Map();
      if (o.style_code) {
        $('style-id').value = o.style_code;
        $('ob-id').value = 'OB-' + o.style_code + '-V1';
      }
      if (o.po_number) $('po-ref').value = o.po_number;
      if ($('buyer-id')) {
        const buyerLabel = (od && (od.customer || od.buyer)) || o.buyer_id || o.customer_name || '';
        if (buyerLabel) $('buyer-id').value = String(buyerLabel).trim().slice(0, 64);
        else if (!$('buyer-id').value.trim()) $('buyer-id').value = 'BUYER-01';
      }
      if (od) {
        const rawShip = od.ex_factory_date || od.delivery_date || od.mabd || '';
        const parsedShip = Date.parse(rawShip);
        if (Number.isFinite(parsedShip)) {
          const dShip = new Date(parsedShip);
          const minFuture = addDays(today, 1);
          const maxWindow = addDays(today, 540);
          if (dShip > minFuture && dShip <= maxWindow) {
            $('ship-date').value = iso(dShip);
          }
        }
        if (od.pcs_per_carton && $('carton-pcs')) {
          $('carton-pcs').value = String(od.pcs_per_carton);
        }
      }

      const loadedServerOB = await syncOBBulletinIntoCosting(o.style_code, o.po_number, false);
      if (!loadedServerOB && o.style_code && window.localStorage) {
        try {
          const cachedOB = JSON.parse(window.localStorage.getItem(`agiparel:buyer-review:preob:v1:${String(o.style_code).toUpperCase()}`) || 'null');
          if (Array.isArray(cachedOB) && cachedOB.length && $('ob-body')) {
            const obBody = $('ob-body');
            const billable = cachedOB.filter(op => Number(op.default_sam) > 0);
            if (billable.length) {
              obBody.replaceChildren();
              billable.forEach((op, idx) => {
                const seq = (idx + 1) * 10;
                const grade = ['A', 'B', 'C'].includes(String(op.skill_grade || '').toUpperCase()) ? String(op.skill_grade).toUpperCase() : 'B';
                const sam = Number(op.default_sam).toFixed(2);
                const isCrit = grade === 'A';
                const tr = document.createElement('tr');
                tr.innerHTML = `<td><input value="${escAttr(op.operation_code || ('OP-' + seq))}" title="${escAttr(op.operation_name || '')}" /></td><td><input type="number" value="${seq}" /></td><td><input value="${escAttr(op.machine_class || 'SINGLE_NEEDLE_LOCKSTITCH')}" /></td><td><select><option value="A"${grade==='A'?' selected':''}>A</option><option value="B"${grade==='B'?' selected':''}>B</option><option value="C"${grade==='C'?' selected':''}>C</option></select></td><td><input type="number" step="0.01" value="${sam}" /></td><td><input type="checkbox"${isCrit?' checked':''} /></td><td><button type="button" class="danger rm-row">×</button></td>`;
                obBody.appendChild(tr);
              });
            }
          }
        } catch {}
      }

      const skus = o.skus || [];
      if (skus.length) {
        const mb = $('matrix-body');
        mb.replaceChildren();
        const byColor = new Map();
        let grandTotal = 0;
        for (const s of skus) {
          const col = String(s.color ?? s.color_code ?? '').trim();
          const sz = String(s.size ?? s.size_code ?? '').trim();
          const qty = Number(s.quantity ?? s.ordered_qty ?? 0) || 0;
          const upc = (s.upc && String(s.upc).trim()) || `${o.style_code || 'STYLE'}-${col}-${sz}`;
          state.loadedSKUMeta.set(`${col.toUpperCase()}:${sz.toUpperCase()}`, {
            pack_ratio: s.pack_ratio || '',
            blister_ratio: Number(s.blister_ratio) || 0,
            unit_cost: s.unit_cost || ''
          });
          byColor.set(col || 'UNSPECIFIED', (byColor.get(col || 'UNSPECIFIED') || 0) + qty);
          grandTotal += qty;
          const tr = document.createElement('tr');
          tr.innerHTML = `<td><input value="${escAttr(col)}" /></td><td><input value="${escAttr(sz)}" /></td><td><input value="${escAttr(upc)}" /></td><td><input type="number" value="${qty}" /></td><td><button type="button" class="danger rm-row">×</button></td>`;
          mb.appendChild(tr);
        }
        let sumEl = $('matrix-color-summary');
        if (!sumEl && mb.closest('table')) {
          sumEl = document.createElement('div');
          sumEl.id = 'matrix-color-summary';
          sumEl.style.cssText = 'margin:8px 0 10px;padding:8px 12px;background:#f1f5f9;border:1px solid #cbd5e1;border-radius:6px;font-size:13px;font-weight:600;color:#0f172a;';
          mb.closest('table').parentNode.insertBefore(sumEl, mb.closest('table'));
        }
        if (sumEl) {
          const parts = Array.from(byColor.entries()).map(([c, q]) => `${c}: ${q.toLocaleString()} pcs`);
          sumEl.textContent = `Computed Order Total: ${grandTotal.toLocaleString()} pcs (${skus.length} SKUs) — ${parts.join(' · ')}`;
          if ($('sku-drawer-summary')) $('sku-drawer-summary').textContent = `Show / edit individual size & UPC rows (${skus.length} rows)`;
        }
      }

      const rawMats = o.materials || [];
      const colorQtyLookup = new Map();
      let skuGrandTotal = 0;
      for (const s of skus) {
        const ck = String(s.color ?? s.color_code ?? '').trim().toUpperCase();
        const q = Number(s.quantity ?? s.ordered_qty ?? 0) || 0;
        if (ck) colorQtyLookup.set(ck, (colorQtyLookup.get(ck) || 0) + q);
        skuGrandTotal += q;
      }
      const hasColorScopedBOM = rawMats.some(m => String(m.color_code || '').trim() !== '');
      let mats = rawMats;
      if (hasColorScopedBOM && skuGrandTotal > 0) {
        const grouped = new Map();
        for (const m of rawMats) {
          const cat = String(m.category || 'FABRIC').toUpperCase() === 'TRIM' ? 'TRIM' : 'FABRIC';
          const uom = String(m.uom || (cat === 'FABRIC' ? 'M' : 'PCS')).trim().toUpperCase();
          const key = `${String(m.material_sku || '').trim().toUpperCase()}\u0000${cat}\u0000${uom}`;
          const colKey = String(m.color_code || '').trim().toUpperCase();
          const weightQty = (colKey && colorQtyLookup.get(colKey)) || skuGrandTotal;
          const rateNum = Number(m.qty_per_garment ?? m.per_garment ?? 0) || 0;
          const allowVal = Number(m.allowance_value);
          const allowMode = String(m.allowance_mode || 'PCT').toUpperCase();
          let effWastage = Number.isFinite(allowVal) && allowVal >= 0 ? allowVal : (cat === 'FABRIC' ? 2 : 0);
          if (allowMode === 'FIXED' && rateNum > 0 && effWastage > 0) {
            effWastage = (effWastage / rateNum) * 100;
          }
          const prev = grouped.get(key) || {
            material_sku: m.material_sku,
            category: cat,
            uom: m.uom || uom,
            supplier_name: (m.supplier_name || '').trim(),
            description: (m.description || '').trim(),
            weightedRateSum: 0,
            weightedWastageSum: 0,
            totalWeight: 0,
            colors: []
          };
          prev.weightedRateSum += rateNum * weightQty;
          prev.weightedWastageSum += effWastage * weightQty;
          prev.totalWeight += weightQty;
          if (colKey) prev.colors.push(colKey);
          if (!prev.supplier_name && m.supplier_name) prev.supplier_name = String(m.supplier_name).trim();
          if (!prev.description && m.description) prev.description = String(m.description).trim();
          grouped.set(key, prev);
        }
        mats = Array.from(grouped.values()).map(g => ({
          material_sku: g.material_sku,
          category: g.category,
          uom: g.uom,
          supplier_name: g.supplier_name,
          description: g.colors.length ? `${g.description ? g.description + ' · ' : ''}Colors: ${g.colors.join(', ')}` : g.description,
          per_garment: (g.weightedRateSum / skuGrandTotal).toFixed(4),
          allowance_value: g.totalWeight > 0 ? (g.weightedWastageSum / g.totalWeight).toFixed(2) : '0',
          allowance_mode: 'PCT'
        }));
      }
      if (mats.length) {
        const bb = $('bom-body');
        bb.replaceChildren();
        for (const m of mats) {
          const cat = String(m.category || 'FABRIC').toUpperCase() === 'TRIM' ? 'TRIM' : 'FABRIC';
          const rate = m.qty_per_garment || m.per_garment || '1.00';
          const rateNum = Number(rate) || 0;
          const uom = m.uom || (cat === 'FABRIC' ? 'M' : 'PCS');
          const supp = (m.supplier_name || '').trim();
          const desc = (m.description || '').trim();
          const allowVal = Number(m.allowance_value);
          const allowMode = String(m.allowance_mode || 'PCT').toUpperCase();
          let wastagePct = Number.isFinite(allowVal) && allowVal >= 0 ? allowVal : (cat === 'FABRIC' ? 2 : 0);
          if (allowMode === 'FIXED' && rateNum > 0 && wastagePct > 0) {
            wastagePct = Number(((wastagePct / rateNum) * 100).toFixed(2));
          }
          const ch03 = ch03Rates[String(m.material_sku || '').toUpperCase()];
          const uomUpper = String(uom || '').toUpperCase();
          const ch03MatchesUOM = ch03 && Number(ch03.unit_price) > 0 && (!ch03.uom || String(ch03.uom).toUpperCase() === uomUpper);
          const defPrice = ch03MatchesUOM
            ? ch03.unit_price
            : (cat === 'FABRIC' ? (uomUpper === 'CM' ? '0.0310' : '3.1000') : (uomUpper === 'M' ? '0.0100' : '0.2500'));
          const unresStock = Number((stockBySKU[String(m.material_sku || '').toUpperCase()] || 0).toFixed(3));
          const tr = document.createElement('tr');
          tr.innerHTML = `<td><input value="${escAttr(m.material_sku)}" title="${escAttr(desc)}" /></td><td><select><option value="FABRIC"${cat==='FABRIC'?' selected':''}>FABRIC</option><option value="TRIM"${cat==='TRIM'?' selected':''}>TRIM</option></select></td><td><input value="${escAttr(supp)}" placeholder="Supplier" /></td><td><input type="number" step="0.01" value="${escAttr(rate)}" /></td><td><input value="${escAttr(uom)}" /></td><td><input type="number" step="0.1" value="${escAttr(wastagePct)}" title="${escAttr(allowMode==='FIXED' ? 'Converted from +' + allowVal + ' fixed buffer' : 'Wastage %')}" /></td><td><input type="number" step="0.01" value="${defPrice}" /></td><td><input type="number" step="0.001" value="${unresStock}" /></td><td><input type="number" value="21" /></td><td><button type="button" class="danger rm-row">×</button></td>`;
          bb.appendChild(tr);
        }
      }

      state.sheetId = null;
      state.versionId = null;
      markStale();
      $('status-msg').textContent = `Loaded Ch 02 order ${o.po_number} (${o.style_code}): ${skus.length} SKU line(s), ${mats.length} BOM line(s). Verify unit prices & OB, then Save Draft.`;
    } catch (err) {
      $('status-msg').textContent = 'Failed to load Module 02 order: ' + err.message;
    }
  }

  async function loadChapter02Intakes() {
    const sel = $('intake-picker');
    if (!sel) return;
    try {
      const res = await fetch('/api/v1/order-intake', { credentials: 'same-origin', cache: 'no-store' });
      if (!res.ok) return;
      const data = await res.json();
      const items = (data.items || []).slice();
      try {
        const obRes = await fetch('/api/v1/operation-bulletin?list=1', { credentials: 'same-origin', cache: 'no-store' });
        if (obRes.ok) {
          const obData = await obRes.json();
          const bulletins = obData.bulletins || obData.items || (obData.bulletin ? [obData.bulletin] : (Array.isArray(obData) ? obData : []));
          const existingKeys = new Set(items.map(x => `${String(x.po_number || '').toUpperCase()}|${String(x.style_code || '').toUpperCase()}`));
          for (const b of bulletins) {
            const key = `${String(b.po_number || '').toUpperCase()}|${String(b.style_code || '').toUpperCase()}`;
            if (!b.id || existingKeys.has(key)) continue;
            existingKeys.add(key);
            items.push({
              id: `ob:${b.id}`,
              po_number: b.po_number || 'NO-PO',
              style_code: b.style_code || 'STYLE',
              ordered_qty: Number(b.order_qty || b.planned_target_per_day || 0),
              _from_ob: true,
              _ob_status: b.status || 'DRAFT'
            });
          }
        }
      } catch {}
      sel.replaceChildren();
      const ph = document.createElement('option');
      ph.value = '';
      ph.textContent = items.length ? 'Select a saved Module 02 order…' : 'No saved Module 02 orders yet';
      sel.appendChild(ph);
      for (const o of items) {
        const opt = document.createElement('option');
        opt.value = o.id;
        opt.textContent = o._from_ob ? `${o.po_number} · ${o.style_code} · ${Number(o.ordered_qty || 0).toLocaleString()} pcs [OB ${o._ob_status}]` : `${o.po_number} · ${o.style_code} · ${Number(o.ordered_qty || 0).toLocaleString()} pcs (${o.id})`;
        sel.appendChild(opt);
      }
      const qIntake = new URLSearchParams(window.location.search).get('intake');
      let autoId = qIntake && items.some(x => x.id === qIntake) ? qIntake : '';
      if (!autoId && window.localStorage) {
        try {
          const last = JSON.parse(window.localStorage.getItem('agiparel:buyer-review:last-selection:v1') || 'null');
          if (last?.intake_id && items.some(x => x.id === last.intake_id)) autoId = last.intake_id;
          else if (last?.po_number) {
            const match = items.find(x => x.po_number === last.po_number);
            if (match) autoId = match.id;
          }
        } catch {}
      }
      if (autoId) {
        sel.value = autoId;
        await loadIntakeIntoCosting(autoId);
      } else {
        const qStyle = (new URLSearchParams(window.location.search).get('style') || '').trim().toUpperCase();
        if (qStyle) {
          await loadWorkDraftByStyle(qStyle);
        }
      }
    } catch {}
  }

  async function loadWorkDraftByStyle(styleCode) {
    if (!styleCode) return;
    $('style-id').value = styleCode;
    if (!$('po-ref').value.trim()) $('po-ref').value = 'INQ-' + styleCode;
    if (!$('ob-id').value.trim()) $('ob-id').value = 'OB-' + styleCode + '-V1';
    if (!$('unit-id').value.trim()) $('unit-id').value = 'UNIT-01';
    if (!$('buyer-id').value.trim()) $('buyer-id').value = 'PROSPECT';
    try {
      const res = await fetch('/api/v1/buyer-review/work-draft?style=' + encodeURIComponent(styleCode), { credentials: 'same-origin', cache: 'no-store' });
      if (res.ok) {
        const data = await res.json();
        const p = data?.draft?.payload;
        if (p) {
          if (p.po_number) $('po-ref').value = p.po_number;
          if (Array.isArray(p.skus) && p.skus.length && $('matrix-body')) {
            const mb = $('matrix-body'); mb.replaceChildren();
            for (const s of p.skus) {
              const tr = document.createElement('tr');
              tr.innerHTML = `<td><input value="${escAttr(s.color || 'COLOR-1')}" /></td><td><input value="${escAttr(s.size || 'M')}" /></td><td><input value="${escAttr(s.upc || '')}" /></td><td><input type="number" value="${Number(s.quantity) || 1}" /></td><td><button type="button" class="danger rm-row">×</button></td>`;
              mb.appendChild(tr);
            }
          }
          if (Array.isArray(p.materials) && p.materials.length && $('bom-body')) {
            const seenMat = new Set();
            const bb = $('bom-body'); bb.replaceChildren();
            for (const m of p.materials) {
              const sku = String(m.material_sku || '').trim();
              if (!sku) continue;
              const k = `${String(m.category || 'FABRIC').toUpperCase()}|${sku.toUpperCase()}`;
              if (seenMat.has(k)) continue;
              seenMat.add(k);
              const cat = String(m.category || 'FABRIC').toUpperCase() === 'TRIM' ? 'TRIM' : 'FABRIC';
              const tr = document.createElement('tr');
              tr.innerHTML = `<td><input value="${escAttr(sku)}" /></td><td><select><option value="FABRIC"${cat==='FABRIC'?' selected':''}>FABRIC</option><option value="TRIM"${cat==='TRIM'?' selected':''}>TRIM</option></select></td><td><input value="${escAttr(m.supplier_name || 'TBD')}" /></td><td><input type="number" step="0.01" value="${escAttr(m.per_garment || '1.00')}" /></td><td><input value="${escAttr(m.uom || (cat==='FABRIC'?'m':'pcs'))}" /></td><td><input type="number" step="0.1" value="${escAttr(m.allowance_value || (cat==='FABRIC'?'2':'0'))}" /></td><td><input type="number" step="0.001" value="${escAttr(m.unit_cost || '')}" placeholder="0.00" /></td><td><input type="number" value="0" /></td><td><input type="number" value="${cat==='FABRIC'?21:14}" /></td><td><button type="button" class="danger rm-row">×</button></td>`;
              bb.appendChild(tr);
            }
          }
          if (Array.isArray(p.draft_ob) && p.draft_ob.length && $('ob-body')) {
            const ob = $('ob-body'); ob.replaceChildren();
            p.draft_ob.forEach((op, idx) => {
              const seq = (idx + 1) * 10;
              const tr = document.createElement('tr');
              tr.innerHTML = `<td><input value="${escAttr(op.operation_code || ('OP-' + seq))}" /></td><td><input type="number" value="${seq}" /></td><td><input value="${escAttr(op.machine_class || op.machine_type || 'SINGLE_NEEDLE_LOCKSTITCH')}" /></td><td><select><option value="A">A</option><option value="B" selected>B</option><option value="C">C</option></select></td><td><input type="number" step="0.01" value="${Number(op.default_sam || 0.60).toFixed(2)}" /></td><td><input type="checkbox" /></td><td><button type="button" class="danger rm-row">×</button></td>`;
              ob.appendChild(tr);
            });
          }
          $('status-msg').textContent = `Loaded persisted Tech Pack guesstimate for ${styleCode} (saved by ${data.draft.updated_by || 'team'}). Enter unit rates & Save Draft to quote FOB/pc.`;
        }
      }
    } catch {}
    setStage('S2');
    refreshOBBulletinLink();
    void loadNegotiations();
  }

  $('btn-load-intake')?.addEventListener('click', () => void loadIntakeIntoCosting($('intake-picker')?.value));
  void loadChapter02Intakes();

  // S1 Register + FR-9 Cut/Tag + FR-10 Carton + FR-14 Sampling TNA
  async function loadRegister() {
    const tb = $('reg-body');
    if (!tb) return;
    try {
      const res = await fetch('/api/v1/costing/sheets', { credentials: 'same-origin', cache: 'no-store' });
      if (!res.ok) return;
      const data = await res.json();
      tb.replaceChildren();
      const rows = data.sheets || [];
      if (!rows.length) {
        const tr = document.createElement('tr');
        const td = document.createElement('td');
        td.colSpan = 8; td.textContent = 'No saved costing sheets yet.';
        tr.appendChild(td); tb.appendChild(tr); return;
      }
      for (const r of rows) {
        const tr = document.createElement('tr');
        tr.style.cursor = 'pointer';
        tr.title = 'Click to open this costing sheet in S2';
        [r.buyer_id, r.style_id, r.po_ref, r.requested_ship_date, '$' + Number(r.fob_pc || 0).toFixed(2), Number(r.margin_pct || 0).toFixed(1) + '%', r.verdict, r.state].forEach(v => {
          const td = document.createElement('td'); td.textContent = String(v ?? ''); tr.appendChild(td);
        });
        tr.addEventListener('click', () => void openSavedSheet(r.id));
        tb.appendChild(tr);
      }
    } catch {}
  }

  $('btn-refresh-reg')?.addEventListener('click', () => void loadRegister());

  $('btn-run-tna')?.addEventListener('click', async () => {
    if (!state.versionId) { $('tna-status').textContent = 'Save draft and run Planning Preview first.'; return; }
    const res = await fetch('/api/v1/costing/sampling-tna', {
      method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ version_id: state.versionId })
    });
    if (!res.ok) { $('tna-status').textContent = 'TNA error: ' + await res.text(); return; }
    const data = await res.json();
    $('tna-status').textContent = `Plan Cut Date: ${String(data.plan_cut_date || '').slice(0, 10)} · Pre-order/Past flags: ${data.has_past_or_pre_order_flags ? 'YES (review dates)' : 'None'}`;
    const tb = $('tna-body'); tb.replaceChildren();
    for (const m of (data.milestones || [])) {
      const tr = document.createElement('tr');
      const statusText = m.flag_reason || m.status || 'ON_TRACK';
      [m.name, String(m.due_date || '').slice(0, 10), String(m.days_before_cut ?? 0) + ' d', statusText].forEach(v => {
        const td = document.createElement('td'); td.textContent = String(v); tr.appendChild(td);
      });
      tb.appendChild(tr);
    }
  });

  $('btn-run-cuttag')?.addEventListener('click', async () => {
    if (!state.versionId) { $('cuttag-summary').textContent = 'Save costing draft first.'; return; }
    const res = await fetch('/api/v1/costing/cut-tag-preview', {
      method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ version_id: state.versionId })
    });
    if (!res.ok) { $('cuttag-summary').textContent = 'Cut/Tag error: ' + await res.text(); return; }
    const data = await res.json();
    $('cuttag-summary').textContent = `Order: ${data.total_order_qty} pcs → Cut: ${data.total_cut_qty} pcs · Est. Cuts: ${data.estimated_cuts} · Bundles: ${data.estimated_bundles} · RFID Tags: ${data.total_rfid_tags} (${data.garment_rfid_tags} garment + ${data.bundle_rfid_tags} bundle)`;
    const wl = $('cuttag-warnings'); wl.replaceChildren();
    for (const w of (data.warnings || [])) { const li = document.createElement('li'); li.textContent = w; wl.appendChild(li); }
    const tb = $('cuttag-body'); tb.replaceChildren();
    for (const b of (data.breakdown || [])) {
      const tr = document.createElement('tr');
      [b.colour, b.size, b.order_qty, b.cut_qty, b.estimated_cuts, b.estimated_bundles, b.total_rfid_tags].forEach(v => {
        const td = document.createElement('td'); td.textContent = String(v); tr.appendChild(td);
      });
      tb.appendChild(tr);
    }
  });

  $('btn-run-carton')?.addEventListener('click', async () => {
    if (!state.versionId) { $('carton-summary').textContent = 'Save costing draft first.'; return; }
    const defaultCap = Math.max(1, Number($('carton-pcs')?.value) || 24);
    const activeRows = readMatrix().filter(x => x.qty > 0);
    const sizeRank = { XXXS: 1, XXS: 2, XS: 3, S: 4, M: 5, L: 6, XL: 7, XXL: 8, '2XL': 8, XXXL: 9, '3XL': 9, '4XL': 10, '5XL': 11, '6XL': 12, OS: 99 };
    const sizeTuple = s => {
      const u = String(s || '').trim().toUpperCase();
      if (sizeRank[u]) return [0, sizeRank[u], 0, u];
      const p = u.split(/[\/X\-\s]+/).filter(Boolean);
      const n0 = p[0] ? Number(p[0].replace(/[WLRT]+$/, '')) : NaN;
      if (Number.isFinite(n0)) {
        const n1 = p[1] ? Number(p[1].replace(/[WLRT]+$/, '')) : 0;
        return [1, n0, Number.isFinite(n1) ? n1 : 0, u];
      }
      return [2, 0, 0, u];
    };
    const cmpSize = (a, b) => {
      const ta = sizeTuple(a), tb = sizeTuple(b);
      for (let i = 0; i < 3; i++) if (ta[i] !== tb[i]) return ta[i] - tb[i];
      return ta[3].localeCompare(tb[3]);
    };
    const gcd = (a, b) => { a = Math.abs(a); b = Math.abs(b); while (b) { const t = b; b = a % b; a = t; } return a; };
    const packMode = String(state.loadedOrderDetails?.packing_mode || '').toUpperCase();
    const groups = new Map();
    if (packMode === 'SOLID') activeRows.sort((a, b) => a.colour === b.colour ? cmpSize(a.size, b.size) : 0);
    for (const x of activeRows) {
      const meta = state.loadedSKUMeta.get(`${x.colour.toUpperCase()}:${x.size.toUpperCase()}`) || {};
      const m = /^(\d{1,4})/.exec(String(meta.pack_ratio || ''));
      const cap = m ? Number(m[1]) : defaultCap;
      const gKey = packMode === 'SOLID' ? `${x.colour}|SOLID|${x.size}|${cap}` : `${x.colour}|${cap}`;
      if (!groups.has(gKey)) groups.set(gKey, { colour: x.colour, cap, rows: [] });
      groups.get(gKey).rows.push(x);
    }
    const plans = [];
    let boxCursor = 1;
    for (const g of groups.values()) {
      const total = g.rows.reduce((s, r) => s + r.qty, 0);
      const gVal = g.rows.reduce((acc, r) => gcd(acc, r.qty), 0);
      const baseSum = gVal > 0 ? Math.round(total / gVal) : 0;
      const exactAssorted = packMode !== 'SOLID' && g.rows.length > 1 && baseSum > 0 && g.cap % baseSum === 0 && total % g.cap === 0;
      if (exactAssorted) {
        const mult = g.cap / baseSum;
        const boxes = total / g.cap;
        const startB = boxCursor, endB = boxCursor + boxes - 1;
        boxCursor = endB + 1;
        plans.push({
          box_range_label: `${g.colour} Boxes ${startB}-${endB}`,
          box_count: boxes,
          length_cm: 60, width_cm: 40, height_cm: 30,
          gross_weight_kg: 12, carton_cost: 1.85,
          assortment: g.rows.map(r => ({ colour: r.colour, size: r.size, pcs_per_box: (r.qty / gVal) * mult }))
        });
      } else {
        for (const r of g.rows) {
          const full = Math.floor(r.qty / g.cap);
          const rem = r.qty % g.cap;
          if (full > 0) {
            const startB = boxCursor, endB = boxCursor + full - 1;
            boxCursor = endB + 1;
            plans.push({
              box_range_label: `${r.colour} ${r.size} Boxes ${startB}-${endB}`,
              box_count: full,
              length_cm: 60, width_cm: 40, height_cm: 30,
              gross_weight_kg: 12, carton_cost: 1.85,
              assortment: [{ colour: r.colour, size: r.size, pcs_per_box: g.cap }]
            });
          }
          if (rem > 0) {
            const bNo = boxCursor++;
            plans.push({
              box_range_label: `${r.colour} ${r.size} Residual Box ${bNo}`,
              box_count: 1,
              length_cm: 60, width_cm: 40, height_cm: 30,
              gross_weight_kg: Number(((rem / g.cap) * 12).toFixed(2)), carton_cost: 1.85,
              assortment: [{ colour: r.colour, size: r.size, pcs_per_box: rem }]
            });
          }
        }
      }
    }
    const declared = Number(String(state.loadedOrderDetails?.total_cases || '').replace(/[^0-9]/g, '')) || plans.reduce((a, p) => a + p.box_count, 0);
    const res = await fetch('/api/v1/costing/carton-preview', {
      method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ version_id: state.versionId, declared_cartons: declared, plans })
    });
    if (!res.ok) { $('carton-summary').textContent = 'Carton error: ' + await res.text(); return; }
    const data = await res.json();
    $('carton-summary').textContent = `Cartons: ${data.computed_cartons} · Packed: ${data.packed_qty}/${data.total_order_qty} pcs · Total CBM: ${Number(data.total_cbm || 0).toFixed(2)} · Gross Weight: ${Number(data.total_gross_weight_kg || 0).toFixed(1)} kg · Complete: ${data.is_complete ? 'YES' : 'NO'}`;
    const gl = $('carton-gaps'); gl.replaceChildren();
    for (const g of (data.gaps || [])) { const li = document.createElement('li'); li.textContent = g; gl.appendChild(li); }
  });

  void loadRegister();

  async function loadCostRates() {
    try {
      const res = await fetch('/api/v1/costing/rates', { credentials: 'same-origin', cache: 'no-store' });
      if (!res.ok) return;
      const data = await res.json();
      const active = (data.rates || []).find(r => r.active) || (data.rates || [])[0];
      if (active) {
        if ($('cpm-active-badge')) $('cpm-active-badge').textContent = `${active.unit_id} · $${Number(active.cpm).toFixed(4)}/min (${active.period_label})`;
        if ($('unit-id') && !$('unit-id').value.trim()) $('unit-id').value = active.unit_id;
        if ($('cpm-unit')) $('cpm-unit').value = active.unit_id;
        if ($('cpm-period')) $('cpm-period').value = active.period_label;
        if ($('cpm-expense')) $('cpm-expense').value = active.total_factory_expense;
        if ($('cpm-minutes')) $('cpm-minutes').value = active.total_paid_work_minutes;
      } else {
        if ($('cpm-active-badge')) $('cpm-active-badge').textContent = 'Not configured yet (required before Save Draft)';
        if ($('cpm-master-panel')) $('cpm-master-panel').open = true;
      }
    } catch {}
  }

  $('btn-save-cpm')?.addEventListener('click', async () => {
    const payload = {
      unit_id: ($('cpm-unit')?.value || '').trim(),
      period_label: ($('cpm-period')?.value || '').trim(),
      base_currency: ($('cpm-curr')?.value || 'USD').trim(),
      total_factory_expense: Number($('cpm-expense')?.value),
      total_paid_work_minutes: Number($('cpm-minutes')?.value),
      min_margin_floor_pct: Number($('cpm-floor')?.value) || 8.0
    };
    const res = await fetch('/api/v1/costing/rates', {
      method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload)
    });
    if (!res.ok) { $('cpm-status').textContent = 'Error: ' + await res.text(); return; }
    const data = await res.json();
    if ($('unit-id')) $('unit-id').value = data.unit_id;
    $('cpm-status').textContent = `Saved active CPM: $${Number(data.cpm).toFixed(4)}/min for ${data.unit_id} (${data.period_label}).`;
    await loadCostRates();
  });

  void loadCostRates();

  // PRD v0.5 Section 9: 5-screen S1-S5 stepper controller & decluttered SKU drawer
  function applyStageView(stage) {
    const st = ['S1', 'S2', 'S3', 'S4', 'S5'].includes(stage) ? stage : 'S2';
    document.body.dataset.stage = st;

    // Highlight active stepper pill
    document.querySelectorAll('.stage-pill, [data-stage]').forEach(el => {
      if (el === document.body) return;
      const target = el.dataset.stage || (el.textContent.match(/^(S[1-5])/) || [])[1];
      if (!target) return;
      el.classList.toggle('active', target === st);
      el.style.background = target === st ? '#0f172a' : '';
      el.style.color = target === st ? '#ffffff' : '';
    });

    // Show only tabs belonging to the current stage
    const stageTabs = Array.from(document.querySelectorAll('.tab-btn[data-stage-tab]'));
    let firstVisibleTab = null;
    for (const btn of stageTabs) {
      const show = btn.dataset.stageTab === st;
      btn.hidden = !show;
      if (show && !firstVisibleTab) firstVisibleTab = btn;
    }
    if (firstVisibleTab) {
      const activeBtn = stageTabs.find(b => !b.hidden && b.classList.contains('active'));
      (activeBtn || firstVisibleTab).click();
    }

    // Scope primary action buttons per stage (one primary focus per screen)
    const showBtn = (id, vis) => { const el = $(id); if (el) el.hidden = !vis; };
    showBtn('btn-save-draft', st === 'S2');
    showBtn('btn-run-preview', st === 'S2' || st === 'S3');
    showBtn('btn-submit', st === 'S2');
    showBtn('btn-approve', st === 'S4');
    showBtn('btn-confirm', st === 'S5');

    // Collapse header form outside S2
    const cpm = $('cpm-master-panel');
    if (cpm) cpm.hidden = (st !== 'S2');

    if (st === 'S1') void loadRegister();
  }

  // Make top S1-S5 stepper pills clickable
  document.querySelectorAll('header button, header span, .stepper button, .stepper span, .stage-pill').forEach(el => {
    const m = (el.textContent || '').trim().match(/^(S[1-5])/);
    if (!m) return;
    el.dataset.stage = m[1];
    el.classList.add('stage-pill');
    el.addEventListener('click', () => applyStageView(m[1]));
  });

  $('btn-new-costing')?.addEventListener('click', () => {
    applyStageView('S2');
    $('intake-picker')?.focus();
  });

  // Wrap the 30-row SKU table inside a collapsible <details> so S2 stays compact
  const mbTable = $('matrix-body')?.closest('table');
  if (mbTable && !mbTable.closest('.sku-drawer')) {
    const det = document.createElement('details');
    det.className = 'sku-drawer';
    det.open = false;
    const sum = document.createElement('summary');
    sum.id = 'sku-drawer-summary';
    sum.textContent = 'Show / edit individual size & UPC rows';
    mbTable.parentNode.insertBefore(det, mbTable);
    det.appendChild(sum);
    det.appendChild(mbTable);
  }

  // Default to S2 · Cost & Preview on load
  applyStageView('S2');

  function renderPriceSummary(ps) {
    if (!ps) return;
    const fmt = v => '$' + Number(v || 0).toFixed(4);
    const fmt2 = v => '$' + Number(v || 0).toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 });
    if ($('ps-qty')) $('ps-qty').textContent = Number(ps.total_qty || 0).toLocaleString() + ' pcs';
    if ($('ps-mat')) $('ps-mat').textContent = fmt(ps.material_per_pc);
    if ($('ps-cm')) $('ps-cm').textContent = fmt(ps.cm_per_pc);
    if ($('ps-other')) $('ps-other').textContent = fmt(ps.other_per_pc);
    if ($('ps-oh')) $('ps-oh').textContent = fmt(ps.overhead_per_pc);
    if ($('ps-margin')) $('ps-margin').textContent = Number(ps.margin_pct || 0).toFixed(2) + '%';
    if ($('ps-fob')) $('ps-fob').textContent = fmt((ps.fob_per_pc ?? ps.fob_pc));
    if ($('ps-val')) $('ps-val').textContent = fmt2(ps.order_value);
    if ($('ps-base-val')) $('ps-base-val').textContent = fmt2(ps.base_order_value);
  }

  async function openSavedSheet(sheetId) {
    if (!sheetId) return;
    const res = await fetch('/api/v1/costing/sheets?id=' + encodeURIComponent(sheetId), { credentials: 'same-origin', cache: 'no-store' });
    if (!res.ok) { $('status-msg').textContent = 'Could not open sheet: ' + await res.text(); return; }
    const d = await res.json();
    state.sheetId = d.sheet_id;
    state.versionId = d.version_id;
    state.lastPrice = d.price_summary;
    $('unit-id').value = d.unit_id || '';
    $('buyer-id').value = d.buyer_id || '';
    $('style-id').value = d.style_id || '';
    $('po-ref').value = d.po_ref || '';
    $('order-date').value = String(d.order_date || '').slice(0, 10);
    $('ship-date').value = String(d.requested_ship_date || '').slice(0, 10);
    $('tent-date').value = String(d.tentative_confirmation_date || '').slice(0, 10);
    $('valid-date').value = String(d.quote_valid_until || '').slice(0, 10);
    $('ob-id').value = d.ob_id || '';
    $('quote-currency').value = d.currency || 'USD';
    $('margin-pct').value = Number(d.price_summary?.margin_pct || 14).toFixed(1);
    $('fx-rate').value = Number(d.price_summary?.fx_rate || 1).toFixed(4);

    if ((d.lines || []).length) {
      const mb = $('matrix-body'); mb.replaceChildren();
      for (const l of d.lines) {
        const tr = document.createElement('tr');
        tr.innerHTML = `<td><input value="${escAttr(l.colour)}" /></td><td><input value="${escAttr(l.size)}" /></td><td><input value="${escAttr(l.upc)}" /></td><td><input type="number" value="${Number(l.qty)||0}" /></td><td><button type="button" class="danger rm-row">×</button></td>`;
        mb.appendChild(tr);
      }
    }
    if ((d.bom_lines || []).length) {
      const bb = $('bom-body'); bb.replaceChildren();
      for (const b of d.bom_lines) {
        const cat = String(b.category || 'FABRIC').toUpperCase() === 'TRIM' ? 'TRIM' : 'FABRIC';
        const tr = document.createElement('tr');
        tr.innerHTML = `<td><input value="${escAttr(b.item_id)}" /></td><td><select><option value="FABRIC"${cat==='FABRIC'?' selected':''}>FABRIC</option><option value="TRIM"${cat==='TRIM'?' selected':''}>TRIM</option></select></td><td><input value="${escAttr(b.supplier_id)}" /></td><td><input type="number" step="0.01" value="${escAttr(b.consumption)}" /></td><td><input value="${escAttr(b.uom)}" /></td><td><input type="number" step="0.1" value="${escAttr(b.wastage_pct)}" /></td><td><input type="number" step="0.01" value="${escAttr(b.unit_price)}" /></td><td><input type="number" value="${escAttr(b.avail_unreserved_stock)}" /></td><td><input type="number" value="${escAttr(b.lead_time_days)}" /></td><td><button type="button" class="danger rm-row">×</button></td>`;
        bb.appendChild(tr);
      }
    }
    if ((d.cost_lines || []).length) {
      const cb = $('cost-body'); cb.replaceChildren();
      for (const cl of d.cost_lines) {
        const basis = String(cl.basis || 'RATE').toUpperCase() === 'MANUAL' ? 'MANUAL' : 'RATE';
        const tr = document.createElement('tr');
        tr.innerHTML = `<td><input value="${escAttr(cl.cost_type)}" /></td><td><select><option value="RATE"${basis==='RATE'?' selected':''}>RATE</option><option value="MANUAL"${basis==='MANUAL'?' selected':''}>MANUAL</option></select></td><td><input value="${escAttr(cl.rate_ref || '')}" /></td><td><input type="number" step="0.01" value="${escAttr(cl.amount_per_pc)}" /></td><td><input value="${escAttr(cl.note || '')}" /></td><td><button type="button" class="danger rm-row">×</button></td>`;
        cb.appendChild(tr);
      }
    }
    $('out-qty').textContent = Number(d.price_summary?.total_qty || 0).toLocaleString();
    $('out-cpm').textContent = '$' + Number(d.cpm_used || 0).toFixed(4) + '/min';
    $('out-mat').textContent = '$' + Number(d.price_summary?.material_per_pc || 0).toFixed(4);
    $('out-cm').textContent = '$' + Number(d.price_summary?.cm_per_pc || 0).toFixed(4);
    $('out-fob').textContent = '$' + Number((d.price_summary?.fob_per_pc ?? d.price_summary?.fob_pc) || 0).toFixed(4);
    renderPriceSummary(d.price_summary);
    $('status-msg').textContent = `Opened saved sheet ${d.po_ref} (v${d.version_no} · ${d.state}).`;
    applyStageView('S2');
    refreshOBBulletinLink();
    void loadPersistedScenarios(d.sheet_id);
    void loadNegotiations();
  }

  // Block A (v64): Iterative Quote Negotiation Loop & Quote-to-PO Diff / Promotion
  async function populatePODiffPicker() {
    const sel = $('po-diff-picker');
    if (!sel) return;
    try {
      const res = await fetch('/api/v1/order-intake', { credentials: 'same-origin', cache: 'no-store' });
      if (!res.ok) return;
      const data = await res.json();
      const items = data.items || data.intakes || [];
      sel.replaceChildren();
      const def = document.createElement('option');
      def.value = ''; def.textContent = items.length ? 'Choose formal PO from Module 02…' : 'No saved POs yet in Module 02';
      sel.appendChild(def);
      for (const it of items) {
        const op = document.createElement('option');
        op.value = it.id;
        op.textContent = `${it.po_number} · Style ${it.style_code} · ${Number(it.ordered_qty || 0).toLocaleString()} pcs`;
        sel.appendChild(op);
      }
    } catch {}
  }

  async function loadNegotiations() {
    const tb = $('neg-body');
    if (!tb) return;
    const qs = new URLSearchParams();
    if (state.sheetId) qs.set('sheet_id', state.sheetId);
    else if ($('style-id')?.value.trim()) qs.set('style_code', $('style-id').value.trim().toUpperCase());
    try {
      const res = await fetch('/api/v1/costing/negotiations' + (qs.toString() ? '?' + qs.toString() : ''), { credentials: 'same-origin', cache: 'no-store' });
      if (!res.ok) return;
      const data = await res.json();
      const rows = data.rounds || [];
      tb.replaceChildren();
      if (!rows.length) {
        tb.innerHTML = '<tr><td colspan="8" style="color:#64748b;">No negotiation rounds recorded yet. Log your initial Factory Quote above.</td></tr>';
        return;
      }
      for (const r of rows) {
        const tr = document.createElement('tr');
        const badgeColor = r.party === 'CONVERGED_DEAL' ? '#15803d' : r.party === 'PO_RECEIVED' ? '#1d4ed8' : r.party === 'BUYER_COUNTER' ? '#b45309' : '#0f172a';
        const cols = [
          'R' + r.round_no,
          r.party.replace(/_/g, ' '),
          '$' + Number(r.quoted_fob || 0).toFixed(2),
          Number(r.target_qty || 0).toLocaleString(),
          (r.requested_ship_date || '—').slice(0, 10),
          [r.incoterms, r.payment_terms].filter(Boolean).join(' · ') || '—',
          Number(r.margin_pct || 0).toFixed(1) + '%',
          `${r.status}${r.linked_po_number ? ' · PO ' + r.linked_po_number : ''}${r.notes ? ' — ' + r.notes : ''}`
        ];
        cols.forEach((txt, idx) => {
          const td = document.createElement('td');
          td.textContent = txt;
          if (idx === 1) { td.style.fontWeight = '700'; td.style.color = badgeColor; }
          tr.appendChild(td);
        });
        tb.appendChild(tr);
      }
    } catch {}
  }

  $('btn-refresh-negotiations')?.addEventListener('click', () => { void loadNegotiations(); void populatePODiffPicker(); });

  $('btn-log-negotiation')?.addEventListener('click', async () => {
    const style = ($('style-id')?.value || '').trim().toUpperCase();
    const rfq = ($('po-ref')?.value || '').trim().toUpperCase();
    if (!style && !rfq) { $('neg-status').textContent = 'Enter a Style ID or PO/RFQ ref first.'; return; }
    const matrixQty = readMatrix().reduce((a, r) => a + (Number(r.qty) || 0), 0);
    const outFobNum = Number(String($('out-fob')?.textContent || '').replace(/[^0-9.]/g, '')) || 0;
    const payload = {
      sheet_id: state.sheetId || '',
      rfq_code: rfq || ('RFQ-' + style),
      style_code: style,
      buyer_name: ($('buyer-id')?.value || '').trim(),
      party: $('neg-party')?.value || 'FACTORY_QUOTE',
      quoted_fob: Number($('neg-fob')?.value) || outFobNum,
      currency: $('quote-currency')?.value || 'USD',
      target_qty: Number($('neg-qty')?.value) || matrixQty,
      requested_ship_date: $('ship-date')?.value || '',
      incoterms: ($('neg-incoterms')?.value || 'FOB').trim(),
      payment_terms: ($('neg-payment')?.value || '').trim(),
      margin_pct: Number($('margin-pct')?.value) || 0,
      notes: ($('neg-notes')?.value || '').trim()
    };
    const res = await fetch('/api/v1/costing/negotiations', {
      method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload)
    });
    if (!res.ok) { $('neg-status').textContent = 'Error: ' + await res.text(); return; }
    const out = await res.json();
    $('neg-status').textContent = `Logged Round R${out.round_no} (${out.party.replace(/_/g, ' ')} · ${out.status}).`;
    if ($('neg-notes')) $('neg-notes').value = '';
    void loadNegotiations();
  });

  $('btn-link-po-diff')?.addEventListener('click', async () => {
    const intakeId = $('po-diff-picker')?.value || '';
    if (!intakeId) { $('po-diff-result').textContent = 'Choose a formal PO from Module 02 first.'; return; }
    const matrixQty = readMatrix().reduce((a, r) => a + (Number(r.qty) || 0), 0);
    const outFobNum = Number(String($('out-fob')?.textContent || '').replace(/[^0-9.]/g, '')) || 0;
    const res = await fetch('/api/v1/costing/link-po-diff', {
      method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        sheet_id: state.sheetId || '',
        rfq_code: ($('po-ref')?.value || '').trim(),
        style_code: ($('style-id')?.value || '').trim().toUpperCase(),
        intake_id: intakeId,
        quoted_fob: outFobNum,
        quoted_qty: matrixQty,
        quoted_margin_pct: Number($('margin-pct')?.value) || 0,
        quoted_ship_date: $('ship-date')?.value || '',
        po_unit_fob: Number($('po-diff-fob')?.value) || 0,
        po_ship_date: $('po-diff-ship')?.value || '',
        promote_to_ob: Boolean($('po-diff-promote')?.checked)
      })
    });
    if (!res.ok) { $('po-diff-result').textContent = 'PO Diff failed: ' + await res.text(); return; }
    const data = await res.json();
    const d = data.diff || {};
    const alerts = (d.commercial_alerts || []).map(a => `<li>${escAttr(a)}</li>`).join('');
    $('po-diff-result').innerHTML =
      `<div style="padding:10px;background:#fff;border:1px solid #cbd5e1;border-radius:8px;">` +
      `<strong>Quote vs. PO ${escAttr(d.po_number)} (${escAttr(d.po_style_code)})</strong> · ` +
      `Qty: <strong>${Number(d.quoted_qty || 0).toLocaleString()} → ${Number(d.po_qty || 0).toLocaleString()} pcs (${d.qty_delta >= 0 ? '+' : ''}${d.qty_delta} / ${d.qty_delta_pct}%)</strong> · ` +
      `FOB: <strong>$${Number(d.quoted_fob || 0).toFixed(2)} → $${Number(d.po_fob || 0).toFixed(2)}</strong> · ` +
      `Margin Δ: <strong>${Number(d.margin_delta_pct || 0).toFixed(2)}%</strong> · ` +
      `Ship Δ: <strong>${d.ship_delta_days || 0}d</strong>` +
      `<ul style="margin:6px 0 8px 18px;padding:0;color:#92400e;">${alerts}</ul>` +
      `<a href="${escAttr(data.ob_url || '/operation-bulletin')}" target="_blank" style="display:inline-block;padding:6px 12px;background:#0f766e;color:#fff;border-radius:6px;text-decoration:none;font-weight:700;">Open Promoted Official OB Bulletin ↗</a>` +
      (data.promoted_ob_id ? ` <span style="color:#15803d;font-weight:700;margin-left:8px;">✓ Official OB cloned & Module 03 Soft-Locks synced!</span>` : '') +
      `</div>`;
    void loadNegotiations();
  });

  void populatePODiffPicker();
  void loadNegotiations();
  refreshOBBulletinLink();
})();

// Live Costing Auto-Calculator & Required-Input Guidance Panel
(function initLiveCostingPreview() {
  if (window.__agiparelLiveCostingInit) return;
  window.__agiparelLiveCostingInit = true;

  function num(v) { const n = Number(v); return Number.isFinite(n) ? n : 0; }
  function findPreviewCard() {
    const headings = Array.from(document.querySelectorAll('h2, h3, h4, strong, div'));
    const h = headings.find(el => el.children.length <= 2 && /Planning Preview Panel/i.test(el.textContent || ''));
    return h ? h.closest('section, aside, .card, .panel, div[style*="border"]') || h.parentElement : null;
  }

  function ensureLivePanel() {
    let box = document.getElementById('live-costing-guide');
    if (box) return box;
    const card = findPreviewCard();
    if (!card) return null;
    box = document.createElement('div');
    box.id = 'live-costing-guide';
    box.style.cssText = 'margin-top:12px;padding:12px;border-radius:10px;border:1px solid #cbd5e1;background:#f8fafc;font-size:12px;color:#0f172a;';
    card.appendChild(box);
    return box;
  }

  function computeLive() {
    const box = ensureLivePanel();
    if (!box) return;

    // 1. Order Qty from matrix rows
    let qty = 0;
    document.querySelectorAll('#matrix-body tr').forEach(tr => {
      const inputs = tr.querySelectorAll('input');
      if (inputs.length >= 4) qty += num(inputs[3].value);
    });

    // 2. Total SAM from OB table rows
    let sam = 0;
    document.querySelectorAll('#ob-body tr').forEach(tr => {
      const inputs = tr.querySelectorAll('input[type="number"]');
      if (inputs.length >= 2) sam += num(inputs[1].value);
      else if (inputs.length === 1) sam += num(inputs[0].value);
    });
    if (sam <= 0) {
      const m = (document.body.textContent || '').match(/\(([0-9]+(?:\.[0-9]+)?)\s*SAM\)/i);
      if (m) sam = num(m[1]);
    }

    // 3. CPM from Cost Master inputs
    const expEl = document.querySelector('input[placeholder*="120000"]');
    const minEl = document.querySelector('input[placeholder*="2400000"]');
    const exp = expEl ? num(expEl.value) : 0;
    const mins = minEl ? num(minEl.value) : 0;
    const cpm = (exp > 0 && mins > 0) ? (exp / mins) : 0;

    // 4. Material / pc from BOM rows
    let matPerPc = 0;
    let bomRows = 0;
    document.querySelectorAll('#bom-body tr').forEach(tr => {
      const nums = tr.querySelectorAll('input[type="number"]');
      if (nums.length >= 3) {
        bomRows += 1;
        const rate = num(nums[0].value);
        const waste = num(nums[1].value);
        const price = num(nums[2].value);
        matPerPc += rate * (1 + waste / 100) * price;
      }
    });

    // 5. Margin % & Unit ID
    const marginEl = document.getElementById('target-margin') || document.querySelector('input[value="14.0"]');
    const marginPct = marginEl ? num(marginEl.value) : 14;
    const unitEl = document.getElementById('unit-id') || document.querySelector('input[placeholder="e.g. UNIT-01"]');
    const unitVal = unitEl ? unitEl.value.trim() : '';

    const cmPerPc = sam * cpm;
    const baseCost = matPerPc + cmPerPc;
    const marginPerPc = marginPct < 95 ? (baseCost * (marginPct / (100 - marginPct))) : 0;
    const fobPerPc = baseCost + marginPerPc;

    // Missing inputs checklist
    const missing = [];
    if (!unitVal) missing.push('Unit ID (e.g. UNIT-01)');
    if (cpm <= 0) missing.push('Paid-Minutes CPM (enter Factory Expense & Paid Work Minutes)');
    if (qty <= 0) missing.push('Order Qty (add size/qty in Tab 1)');
    if (bomRows === 0 || matPerPc <= 0) missing.push('BOM Material consumption & unit price (Tab 2)');

    // Update the existing Planning Preview table cells if present
    const card = findPreviewCard();
    if (card) {
      card.querySelectorAll('tr').forEach(tr => {
        const label = (tr.children[0]?.textContent || '').trim();
        const valCell = tr.children[1];
        if (!valCell) return;
        if (/Computed Order Qty/i.test(label) && qty > 0) valCell.textContent = qty.toLocaleString() + ' pcs';
        if (/Paid-Minutes CPM/i.test(label) && cpm > 0) valCell.textContent = '$' + cpm.toFixed(4) + '/min';
        if (/Material \/ pc/i.test(label) && matPerPc > 0) valCell.textContent = '$' + matPerPc.toFixed(2);
        if (/CM \/ pc/i.test(label) && cmPerPc > 0) valCell.textContent = '$' + cmPerPc.toFixed(2);
        if (/FOB \/ pc/i.test(label) && fobPerPc > 0) valCell.textContent = '$' + fobPerPc.toFixed(2);
      });
    }

    // Visual cost breakdown bar
    const total = fobPerPc > 0 ? fobPerPc : 1;
    const pMat = Math.round((matPerPc / total) * 100);
    const pCm = Math.round((cmPerPc / total) * 100);
    const pMar = Math.max(0, 100 - pMat - pCm);

    box.innerHTML = `
      <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:8px;">
        <strong style="font-size:13px;color:#0f172a;">Live Costing Breakdown (Client Preview)</strong>
        <span style="font-weight:700;font-size:14px;color:${fobPerPc > 0 ? '#0f766e' : '#64748b'};">${fobPerPc > 0 ? '$' + fobPerPc.toFixed(2) + ' / pc' : 'Awaiting inputs'}</span>
      </div>
      ${fobPerPc > 0 ? `
      <div style="display:flex;height:10px;border-radius:999px;overflow:hidden;background:#e2e8f0;margin-bottom:8px;">
        <div style="width:${pMat}%;background:#2563eb;" title="Material ${pMat}%"></div>
        <div style="width:${pCm}%;background:#0d9488;" title="CM ${pCm}%"></div>
        <div style="width:${pMar}%;background:#f59e0b;" title="Margin ${pMar}%"></div>
      </div>
      <div style="display:grid;grid-template-columns:repeat(3,1fr);gap:6px;margin-bottom:10px;text-align:center;">
        <div style="background:#eff6ff;padding:6px;border-radius:6px;"><div style="color:#1d4ed8;font-weight:700;">$${matPerPc.toFixed(2)}</div><div style="font-size:10px;color:#475569;">Material (${pMat}%)</div></div>
        <div style="background:#f0fdfa;padding:6px;border-radius:6px;"><div style="color:#0f766e;font-weight:700;">$${cmPerPc.toFixed(2)}</div><div style="font-size:10px;color:#475569;">CM · ${sam.toFixed(2)} SAM</div></div>
        <div style="background:#fffbeb;padding:6px;border-radius:6px;"><div style="color:#b45309;font-weight:700;">$${marginPerPc.toFixed(2)}</div><div style="font-size:10px;color:#475569;">Margin (${marginPct}%)</div></div>
      </div>
      ${qty > 0 ? `<div style="font-size:11px;color:#334155;margin-bottom:8px;"><strong>Order Value:</strong> $${(fobPerPc * qty).toLocaleString(undefined,{maximumFractionDigits:0})} (${qty.toLocaleString()} pcs)</div>` : ''}
      ` : ''}
      ${missing.length ? `
      <div style="padding:8px;border-radius:8px;background:#fff7ed;border:1px solid #fed7aa;color:#9a3412;">
        <div style="font-weight:700;margin-bottom:4px;">Required User Inputs (${missing.length}):</div>
        <ul style="margin:0 0 6px 16px;padding:0;">${missing.map(m => `<li>${m}</li>`).join('')}</ul>
        ${cpm <= 0 ? `<button type="button" id="btn-seed-cpm" style="padding:4px 8px;font-size:11px;border-radius:6px;border:1px solid #fdba74;background:#fff;color:#9a3412;cursor:pointer;font-weight:600;">Fill Baseline CPM ($120k / 2.4M min)</button>` : ''}
      </div>` : `<div style="padding:6px 8px;border-radius:6px;background:#f0fdf4;border:1px solid #bbf7d0;color:#166534;font-weight:600;">All required inputs present — click Save Draft &amp; Calculate FOB to persist.</div>`}
    `;

    const seedBtn = document.getElementById('btn-seed-cpm');
    if (seedBtn) {
      seedBtn.onclick = () => {
        if (expEl) expEl.value = '120000';
        if (minEl) minEl.value = '2400000';
        if (unitEl && !unitEl.value.trim()) unitEl.value = 'UNIT-01';
        computeLive();
      };
    }
  }

  document.addEventListener('input', computeLive, true);
  document.addEventListener('change', computeLive, true);
  setInterval(computeLive, 1200);
  setTimeout(computeLive, 400);
})();
