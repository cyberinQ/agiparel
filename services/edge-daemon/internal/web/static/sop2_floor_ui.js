// Author: Sunil Jain, CyberinQ LLC — Unified Cut-SOP-2 Floor Controller
(() => {
  const postJSON = async (url, payload) => {
    const res = await fetch(url, {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload)
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) throw new Error(data.error || data.message || `HTTP ${res.status}`);
    return data;
  };

  const getJSON = async (url) => {
    const res = await fetch(url, { credentials: 'same-origin', cache: 'no-store' });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
    return data;
  };

  const setMsg = (id, text, isErr = false) => {
    const el = document.getElementById(id);
    if (!el) return;
    el.textContent = text;
    el.style.color = isErr ? '#b91c1c' : '#0f766e';
  };

  // --- A. STORES: ASTM D5430 4-Point Scoring, Relaxation Timer & Override (SOP-2 §3) ---
  const initStoresSOP2 = () => {
    const panel = document.getElementById('sop2-store-4pt-panel');
    if (!panel) return;

    const calcBtn = document.getElementById('sop2-4pt-calc');
    const overrideBtn = document.getElementById('sop2-4pt-override');
    const outEl = document.getElementById('sop2-4pt-result');

    const compute4Pt = () => {
      const lenM = parseFloat(document.getElementById('sop2-4pt-len')?.value || '0');
      const widMM = parseFloat(document.getElementById('sop2-4pt-wid')?.value || '0');
      const p1 = parseInt(document.getElementById('sop2-4pt-p1')?.value || '0', 10);
      const p2 = parseInt(document.getElementById('sop2-4pt-p2')?.value || '0', 10);
      const p3 = parseInt(document.getElementById('sop2-4pt-p3')?.value || '0', 10);
      const p4 = parseInt(document.getElementById('sop2-4pt-p4')?.value || '0', 10);
      const totalPts = p1 * 1 + p2 * 2 + p3 * 3 + p4 * 4;
      const lenYd = lenM * 1.0936133;
      const widIn = widMM / 25.4;
      if (lenYd <= 0 || widIn <= 0) {
        if (outEl) outEl.textContent = 'Enter measured length (m) and usable width (mm).';
        return null;
      }
      const ptsPer100 = (totalPts * 3600) / (lenYd * widIn);
      const pass = ptsPer100 <= 40.0;
      if (outEl) {
        outEl.textContent = `${ptsPer100.toFixed(2)} pts / 100 sq yd (${totalPts} raw pts) → ${pass ? 'PASS (≤ 40)' : 'REJECTED (> 40 pts)'}`;
        outEl.style.color = pass ? '#047857' : '#b91c1c';
      }
      return { totalPts, ptsPer100, pass };
    };

    ['sop2-4pt-len', 'sop2-4pt-wid', 'sop2-4pt-p1', 'sop2-4pt-p2', 'sop2-4pt-p3', 'sop2-4pt-p4'].forEach((id) => {
      document.getElementById(id)?.addEventListener('input', compute4Pt);
    });

    calcBtn?.addEventListener('click', async () => {
      const stats = compute4Pt();
      if (!stats) return;
      const rollId = document.getElementById('sop2-4pt-roll')?.value.trim();
      const shade = document.getElementById('sop2-4pt-shade')?.value.trim();
      const relaxHrs = parseFloat(document.getElementById('sop2-4pt-relax')?.value || '0');
      const lenMM = Math.round(parseFloat(document.getElementById('sop2-4pt-len')?.value || '0') * 1000);
      const widMM = Math.round(parseFloat(document.getElementById('sop2-4pt-wid')?.value || '0'));
      if (!rollId) {
        setMsg('sop2-4pt-msg', 'Roll ID required.', true);
        return;
      }
      try {
        await postJSON('/api/v1/cutting/sop2/inspections', {
          roll_id: rollId,
          shade_group: shade || 'DEFAULT',
          actual_length_mm: lenMM,
          usable_width_mm: widMM,
          total_points: stats.totalPts,
          points_per_100_sq_yd: Number(stats.ptsPer100.toFixed(2)),
          relaxation_hours: relaxHrs,
          status: stats.pass ? 'PASS' : 'REJECTED'
        });
        setMsg('sop2-4pt-msg', `Saved ${rollId}: ${stats.ptsPer100.toFixed(2)} pts/100 sq yd (${stats.pass ? 'PASS' : 'REJECTED'}), relax ${relaxHrs}h.`);
      } catch (err) {
        setMsg('sop2-4pt-msg', err.message, true);
      }
    });

    overrideBtn?.addEventListener('click', async () => {
      const rollId = document.getElementById('sop2-4pt-roll')?.value.trim();
      const reason = document.getElementById('sop2-4pt-override-reason')?.value.trim();
      if (!rollId || !reason) {
        setMsg('sop2-4pt-msg', 'Roll ID and store in-charge override reason required.', true);
        return;
      }
      try {
        await postJSON('/api/v1/cutting/sop2/roll-overrides', {
          roll_id: rollId,
          decision: 'ACCEPT_REJECTED_ROLL',
          reason
        });
        setMsg('sop2-4pt-msg', `Override recorded for ${rollId}; flagged on supplier report.`);
      } catch (err) {
        setMsg('sop2-4pt-msg', err.message, true);
      }
    });
  };

  // --- B. CUTTING CONTROL TOWER: Structured Pool Solver, Daily Plan & Change Control (SOP-2 §4, §5, §6, §9.3) ---
  const initControlTowerSOP2 = () => {
    const orderSel = document.getElementById('sop2-order');
    if (!orderSel) return;

    // 1. Live Extras Band % Indicators (SOP-2 §4.1)
    const bindPct = (inputId, outId, getBase) => {
      const inp = document.getElementById(inputId);
      const out = document.getElementById(outId);
      if (!inp || !out) return;
      inp.addEventListener('input', () => {
        const val = parseFloat(inp.value || '0');
        const base = getBase();
        out.textContent = base > 0 ? `${((val / base) * 100).toFixed(2)}%` : '—%';
      });
    };
    const totalOrdered = () => {
      let sum = 0;
      document.querySelectorAll('#sop2-target-input tr').forEach((tr) => {
        sum += parseFloat(String(tr.children[2]?.textContent || '0').replace(/,/g, '')) || 0;
      });
      return sum;
    };
    bindPct('sop2-pomin', 'sop2-pomin-pct', totalOrdered);
    bindPct('sop2-pomax', 'sop2-pomax-pct', totalOrdered);

    // 2. Structured Roll Pool Allocation & Daily Cut Schedule (replaces raw JSON requirement)
    document.getElementById('sop2-auto-allocate')?.addEventListener('click', async () => {
      const poId = orderSel.value;
      if (!poId) return setMsg('sop2-tower-action-msg', 'Select a PO first.', true);
      const minReserveMM = Math.round((parseFloat(document.getElementById('sop2-min-reserve')?.value || '1.0')) * 1000);
      const groupShade = !!document.getElementById('sop2-group-shade')?.checked;
      try {
        const res = await postJSON('/api/v1/cutting/sop2/allocate-rolls', {
          intake_id: poId,
          min_reserve_mm: minReserveMM,
          group_by_shade: groupShade,
          opened_rolls_first: true
        });
        const pre = document.getElementById('sop2-solver-result');
        if (pre) pre.textContent = JSON.stringify(res, null, 2);
        setMsg('sop2-tower-action-msg', 'Roll pool allocated (opened rolls prioritized, min reserve enforced).');
      } catch (err) {
        setMsg('sop2-tower-action-msg', err.message, true);
      }
    });

    document.getElementById('sop2-run-daily-plan')?.addEventListener('click', async () => {
      const poId = orderSel.value;
      if (!poId) return setMsg('sop2-tower-action-msg', 'Select a PO first.', true);
      const capPcs = parseInt(document.getElementById('sop2-daily-cap')?.value || '0', 10);
      const leadDays = parseInt(document.getElementById('sop2-lead-days')?.value || '0', 10);
      const lineId = document.getElementById('sop2-sewing-line')?.value.trim() || 'LINE-01';
      const minStock = parseInt(document.getElementById('sop2-min-line-stock')?.value || '0', 10);
      try {
        await postJSON('/api/v1/cutting/sop2/style-settings', {
          intake_id: poId,
          lead_days: leadDays,
          group_by_shade: !!document.getElementById('sop2-group-shade')?.checked
        });
        await postJSON('/api/v1/cutting/sop2/line-stock', {
          line_id: lineId,
          minimum_cut_stock_pcs: minStock
        });
        const sched = await postJSON('/api/v1/cutting/sop2/schedule', {
          intake_id: poId,
          daily_capacity_pcs: capPcs,
          line_id: lineId
        });
        const pre = document.getElementById('sop2-solver-result');
        if (pre) pre.textContent = JSON.stringify(sched, null, 2);
        setMsg('sop2-tower-action-msg', `Daily cut plan computed for ${lineId} (lead ${leadDays}d, cap ${capPcs} pcs).`);
      } catch (err) {
        setMsg('sop2-tower-action-msg', err.message, true);
      }
    });

    document.getElementById('sop2-raise-change')?.addEventListener('click', async () => {
      const poId = orderSel.value;
      const reason = document.getElementById('sop2-change-reason')?.value.trim();
      if (!poId || !reason) return setMsg('sop2-tower-action-msg', 'Select a PO and enter change reason.', true);
      try {
        const res = await postJSON('/api/v1/cutting/sop2/change-requests', {
          intake_id: poId,
          scope: 'CUT_PLAN',
          reason
        });
        setMsg('sop2-tower-action-msg', `Change request logged (${res.status || 'PENDING_APPROVAL'}). Current frozen plan stays active.`);
      } catch (err) {
        setMsg('sop2-tower-action-msg', err.message, true);
      }
    });
  };

  // --- C. CUTTING EXECUTION: Min/Max Bundle Split, NFC Marriage, Complete Issue & 5-Way Reconcile (SOP-2 §7, §8, §9) ---
  const initCuttingExecutionSOP2 = () => {
    const execPanel = document.getElementById('sop2-bundle-nfc-panel');
    if (!execPanel) return;

    const selectedLayId = () => {
      const txt = document.getElementById('cut-title')?.dataset?.layId || document.getElementById('cut-order')?.value || '';
      return txt.trim();
    };

    // 1. NFC Card Link & Marriage Confirmation (SOP-2 §7.5, §7.6)
    document.getElementById('sop2-nfc-link-btn')?.addEventListener('click', async () => {
      const subBundle = document.getElementById('sop2-nfc-subbundle')?.value.trim();
      const cardUid = document.getElementById('sop2-nfc-uid')?.value.trim();
      const action = document.getElementById('sop2-nfc-action')?.value || 'LINK';
      if (!subBundle || !cardUid) return setMsg('sop2-exec-msg', 'Sub-bundle ID and NFC Card UID required.', true);
      try {
        await postJSON('/api/v1/cutting/sop2/nfc-pool', {
          sub_bundle_id: subBundle,
          card_uid: cardUid,
          event_type: action
        });
        setMsg('sop2-exec-msg', `NFC ${action}: ${cardUid} ↔ ${subBundle}`);
      } catch (err) {
        setMsg('sop2-exec-msg', err.message, true);
      }
    });

    document.getElementById('sop2-marriage-confirm-btn')?.addEventListener('click', async () => {
      const bundleId = document.getElementById('sop2-issue-bundle')?.value.trim();
      const pairsRaw = document.getElementById('sop2-marriage-pairs')?.value.trim();
      if (!bundleId || !pairsRaw) return setMsg('sop2-exec-msg', 'Bundle Family ID and marriage pairs required.', true);
      const marriages = pairsRaw.split(',').map((p) => {
        const [a, b] = p.split(':').map((s) => s.trim());
        return { left_part: a, right_part: b };
      }).filter((m) => m.left_part && m.right_part);
      try {
        await postJSON('/api/v1/cutting/sop2/marriages/confirm', {
          bundle_id: bundleId,
          marriages
        });
        setMsg('sop2-exec-msg', `Marriages confirmed for family ${bundleId} (${marriages.length} pairs).`);
      } catch (err) {
        setMsg('sop2-exec-msg', err.message, true);
      }
    });

    // 2. Complete-Bundle Issue Gate to Sewing (SOP-2 §8)
    document.getElementById('sop2-issue-bundle-btn')?.addEventListener('click', async () => {
      const bundleId = document.getElementById('sop2-issue-bundle')?.value.trim();
      const lineId = document.getElementById('sop2-issue-line')?.value.trim();
      const scans = (document.getElementById('sop2-issue-scans')?.value || '')
        .split(/[\s,]+/).map((s) => s.trim()).filter(Boolean);
      if (!bundleId || !lineId || scans.length === 0) {
        return setMsg('sop2-exec-msg', 'Bundle ID, Sewing Line, and scanned sub-bundle NFC UIDs required.', true);
      }
      try {
        const res = await postJSON('/api/v1/cutting/sop2/bundle-issues', {
          bundle_id: bundleId,
          sewing_line: lineId,
          scanned_cards: scans
        });
        setMsg('sop2-exec-msg', `Bundle ${bundleId} issued to ${lineId}. Line cut stock updated (${res.pieces_issued || 0} pcs).`);
      } catch (err) {
        setMsg('sop2-exec-msg', `BLOCKED: ${err.message}`, true);
      }
    });

    // 3. Recut Approval & 5-Way Roll Reconciliation (SOP-2 §9.1, §9.2)
    document.getElementById('sop2-reconcile-5way-btn')?.addEventListener('click', async () => {
      const rollId = document.getElementById('sop2-rec-roll')?.value.trim();
      const issuedM = parseFloat(document.getElementById('sop2-rec-issued')?.value || '0');
      const pliesM = parseFloat(document.getElementById('sop2-rec-plies')?.value || '0');
      const recutM = parseFloat(document.getElementById('sop2-rec-recuts')?.value || '0');
      const shortLayM = parseFloat(document.getElementById('sop2-rec-shortlay')?.value || '0');
      const returnM = parseFloat(document.getElementById('sop2-rec-return')?.value || '0');
      const defectM = parseFloat(document.getElementById('sop2-rec-defect')?.value || '0');
      if (!rollId || issuedM <= 0) return setMsg('sop2-rec-msg', 'Roll ID and Issued Metres required.', true);
      const accounted = pliesM + recutM + shortLayM + returnM + defectM;
      const diff = Number((issuedM - accounted).toFixed(3));
      try {
        await postJSON('/api/v1/cutting/sop2/reconciliations', {
          lay_id: selectedLayId(),
          roll_id: rollId,
          issued_mm: Math.round(issuedM * 1000),
          plies_mm: Math.round(pliesM * 1000),
          recuts_mm: Math.round(recutM * 1000),
          short_lays_mm: Math.round(shortLayM * 1000),
          returned_to_store_mm: Math.round(returnM * 1000),
          defect_cutouts_mm: Math.round(defectM * 1000)
        });
        setMsg(
          'sop2-rec-msg',
          diff === 0
            ? `Roll ${rollId} balanced to 0.000 m (${accounted.toFixed(3)} m = ${issuedM.toFixed(3)} m).`
            : `DISCREPANCY FLAGGED on ${rollId}: Issued ${issuedM.toFixed(3)} m vs Accounted ${accounted.toFixed(3)} m (Δ ${diff} m).`,
          diff !== 0
        );
      } catch (err) {
        setMsg('sop2-rec-msg', err.message, true);
      }
    });
  };

  document.addEventListener('DOMContentLoaded', () => {
    initStoresSOP2();
    initControlTowerSOP2();
    initCuttingExecutionSOP2();
  });
})();

// Sprint 4: Wire remaining SOP-2 Plan, Freeze & Commit endpoints
(function () {
  if (document.getElementById('sop2-plan-commit-panel')) return;
  const main = document.querySelector('main');
  if (!main) return;
  const sec = document.createElement('section');
  sec.id = 'sop2-plan-commit-panel';
  sec.className = 'section';
  sec.innerHTML = `
    <div class="section-header">
      <div><span class="step">02B</span><h2>SOP-2 Plan Freeze, Roll Commit &amp; Sewing-Change Gate</h2>
      <p>Solve in pieces (§4.1), freeze cut plans with bundle/garment numbering (§4.3), commit roll pools (§6), persist daily schedules (§5.2), or flag sewing-plan changes (§9.3).</p></div>
      <span class="chip">Persistent Controls</span>
    </div>
    <div class="form-row" style="flex-wrap:wrap;gap:8px;align-items:end;">
      <label>Colour <input id="s4-colour" value="NAVY" style="width:90px;"></label>
      <label>Min Bundle <input id="s4-bmin" type="number" min="1" value="10" style="width:70px;"></label>
      <label>Max Bundle <input id="s4-bmax" type="number" min="1" value="25" style="width:70px;"></label>
      <label>Actor Note <input id="s4-actor" placeholder="Cutting in-charge" style="width:150px;"></label>
      <button type="button" id="s4-solve-pcs">1. Solve Extras (Pcs)</button>
      <button type="button" id="s4-freeze-cutplan" style="background:#0f766e;">2. Freeze Cut Plan</button>
      <button type="button" id="s4-commit-rolls" style="background:#1d4ed8;">3. Commit Roll Pool</button>
      <button type="button" id="s4-save-schedule" style="background:#4338ca;">4. Freeze Daily Schedule</button>
      <button type="button" id="s4-sewing-changed" style="background:#b91c1c;">Flag Sewing Plan Changed</button>
    </div>
    <pre id="s4-out" style="margin-top:8px;max-height:220px;overflow:auto;">Ready. Select a PO above and run any persistent SOP-2 action.</pre>`;
  const footer = main.querySelector('footer');
  if (footer) main.insertBefore(sec, footer);
  else main.appendChild(sec);

  const $ = (id) => document.getElementById(id);
  const intakeId = () => ($('sop2-order')?.value || '').trim();
  const actorNote = () => ($('s4-actor')?.value || $('sop2-actor')?.value || 'cutting-in-charge').trim();
  const show = (label, data, ok) => {
    const el = $('s4-out');
    if (el) el.textContent = `[${ok ? 'OK' : 'ERR'}] ${label}\n` + (typeof data === 'string' ? data : JSON.stringify(data, null, 2));
  };
  async function postJSON(url, body, label) {
    try {
      const r = await fetch(url, { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
      const txt = await r.text();
      let parsed = txt;
      try { parsed = JSON.parse(txt); } catch (_) {}
      show(label, parsed, r.ok);
    } catch (e) { show(label, e.message, false); }
  }

  $('s4-solve-pcs')?.addEventListener('click', () => {
    let req = {};
    try { req = JSON.parse($('sop2-solver-json')?.value || '{}'); } catch (_) {}
    postJSON('/api/v1/cutting/sop2/solve-pcs', req, 'POST /solve-pcs');
  });

  $('s4-freeze-cutplan')?.addEventListener('click', () => {
    const id = intakeId();
    if (!id) return show('Freeze Cut Plan', 'Select a PO first.', false);
    postJSON('/api/v1/cutting/sop2/cut-plans', {
      intake_id: id,
      colour_code: ($('s4-colour')?.value || 'NAVY').trim(),
      bundle_min: Number($('s4-bmin')?.value) || 10,
      bundle_max: Number($('s4-bmax')?.value) || 25,
      actor_note: actorNote(),
      freeze: true
    }, 'POST /cut-plans');
  });

  $('s4-commit-rolls')?.addEventListener('click', () => {
    const id = intakeId();
    if (!id) return show('Commit Roll Pool', 'Select a PO first.', false);
    postJSON('/api/v1/cutting/sop2/allocate-rolls/commit', {
      intake_id: id,
      colour_code: ($('s4-colour')?.value || 'NAVY').trim(),
      min_reserve_m: Number($('sop2-min-reserve')?.value) || 1.0,
      group_by_shade: Boolean($('sop2-group-shade')?.checked),
      actor_note: actorNote()
    }, 'POST /allocate-rolls/commit');
  });

  $('s4-save-schedule')?.addEventListener('click', () => {
    const id = intakeId();
    if (!id) return show('Freeze Daily Schedule', 'Select a PO first.', false);
    postJSON('/api/v1/cutting/sop2/schedules', {
      intake_id: id,
      sewing_line_id: ($('sop2-sewing-line')?.value || 'LINE-01').trim(),
      daily_capacity_pcs: Number($('sop2-daily-cap')?.value) || 1800,
      min_cut_stock_pcs: Number($('sop2-min-line-stock')?.value) || 400,
      actor_note: actorNote(),
      freeze: true
    }, 'POST /schedules');
  });

  $('s4-sewing-changed')?.addEventListener('click', () => {
    const id = intakeId();
    if (!id) return show('Sewing Plan Changed', 'Select a PO first.', false);
    const reason = ($('sop2-change-reason')?.value || 'Frozen sewing plan updated').trim();
    postJSON('/api/v1/cutting/sop2/sewing-plan-changed', {
      intake_id: id,
      sewing_line_id: ($('sop2-sewing-line')?.value || 'LINE-01').trim(),
      reason,
      actor_note: actorNote()
    }, 'POST /sewing-plan-changed');
  });
})();

// Sprint 5: Floor NFC Handovers, Sewing Join, Recuts, Bundle Dispute & A4 Slip/Sticker Print
(function () {
  if (document.getElementById('sop2-floor-print-panel')) return;
  const main = document.querySelector('main');
  if (!main) return;
  const sec = document.createElement('section');
  sec.id = 'sop2-floor-print-panel';
  sec.className = 'section';
  sec.innerHTML = `
    <div class="section-header">
      <div><span class="step">02C</span><h2>Floor NFC Handover, Sewing Join, Recuts &amp; Bundle Slips</h2>
      <p>Record NFC/UHF return handovers (§7.6), verify sewing-line sub-bundle joins (§7.5), log same-roll recuts (§9.1), raise bundle disputes (§8), and print A4 sub-bundle slips &amp; garment stickers (§7.2–7.4).</p></div>
      <span class="chip">Floor Execution</span>
    </div>
    <div class="form-row" style="flex-wrap:wrap;gap:8px;align-items:end;">
      <label>Issued NFC <input id="s5-iss-nfc" type="number" min="0" value="20" style="width:65px;"></label>
      <label>Ret NFC <input id="s5-ret-nfc" type="number" min="0" value="20" style="width:65px;"></label>
      <label>Issued UHF <input id="s5-iss-uhf" type="number" min="0" value="20" style="width:65px;"></label>
      <label>Ret UHF <input id="s5-ret-uhf" type="number" min="0" value="20" style="width:65px;"></label>
      <button type="button" id="s5-handover">Log Card Handover</button>
    </div>
    <div class="form-row" style="flex-wrap:wrap;gap:8px;align-items:end;margin-top:8px;">
      <label>First NFC UID <input id="s5-nfc1" placeholder="NFC-001" style="width:110px;"></label>
      <label>Second NFC UID <input id="s5-nfc2" placeholder="NFC-002" style="width:110px;"></label>
      <button type="button" id="s5-join" style="background:#0f766e;">Verify Sewing Join</button>
      <label>Sub-Bundle <input id="s5-sb" placeholder="B-001-LF" style="width:105px;"></label>
      <label>Garment # <input id="s5-gno" type="number" min="1" value="1" style="width:70px;"></label>
      <label>Part <input id="s5-part" value="LEFT_FRONT" style="width:100px;"></label>
      <button type="button" id="s5-recut" style="background:#b45309;">Log Same-Roll Recut</button>
    </div>
    <div class="form-row" style="flex-wrap:wrap;gap:8px;align-items:end;margin-top:8px;">
      <label>Family ID <input id="s5-fam" placeholder="FAM-001" style="width:105px;"></label>
      <label>Bundle # <input id="s5-bno" type="number" min="1" value="1" style="width:65px;"></label>
      <label>Pieces <input id="s5-pcs" type="number" min="1" value="25" style="width:65px;"></label>
      <label>Dispute Reason <input id="s5-dispute-reason" placeholder="Missing left pocket sub-bundle" style="width:200px;"></label>
      <button type="button" id="s5-dispute" style="background:#b91c1c;">Dispute Bundle (Reverse Stock)</button>
      <button type="button" id="s5-print-slips" style="background:#1e293b;">Print Sub-Bundle Slips &amp; Stickers (A4)</button>
    </div>
    <pre id="s5-out" style="margin-top:8px;max-height:200px;overflow:auto;">Ready for floor NFC handover, join, recut, dispute, or A4 slip printing.</pre>`;
  const footer = main.querySelector('footer');
  if (footer) main.insertBefore(sec, footer);
  else main.appendChild(sec);

  const $ = (id) => document.getElementById(id);
  const intakeId = () => ($('sop2-order')?.value || '').trim();
  const lineId = () => ($('sop2-sewing-line')?.value || 'LINE-01').trim();
  const actorNote = () => ($('s4-actor')?.value || $('sop2-actor')?.value || 'cutting-team').trim();
  const show = (label, data, ok) => {
    const el = $('s5-out');
    if (el) el.textContent = `[${ok ? 'OK' : 'ERR'}] ${label}\n` + (typeof data === 'string' ? data : JSON.stringify(data, null, 2));
  };
  async function postJSON(url, body, label) {
    try {
      const r = await fetch(url, { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
      const txt = await r.text();
      let parsed = txt;
      try { parsed = JSON.parse(txt); } catch (_) {}
      show(label, parsed, r.ok);
    } catch (e) { show(label, e.message, false); }
  }

  $('s5-handover')?.addEventListener('click', () => {
    postJSON('/api/v1/cutting/sop2/nfc-handovers', {
      line_id: lineId(),
      issued_cards: Number($('s5-iss-nfc')?.value) || 0,
      returned_cards: Number($('s5-ret-nfc')?.value) || 0,
      issued_uhf: Number($('s5-iss-uhf')?.value) || 0,
      returned_uhf: Number($('s5-ret-uhf')?.value) || 0,
      line_handover_by: 'line-lead',
      cutting_receiver_by: actorNote()
    }, 'POST /nfc-handovers');
  });

  $('s5-join')?.addEventListener('click', () => {
    postJSON('/api/v1/cutting/sop2/sewing-join', {
      draft_id: intakeId(),
      first_nfc_uid: ($('s5-nfc1')?.value || '').trim(),
      second_nfc_uid: ($('s5-nfc2')?.value || '').trim(),
      actor_note: actorNote()
    }, 'POST /sewing-join');
  });

  $('s5-recut')?.addEventListener('click', () => {
    const id = intakeId();
    if (!id) return show('Log Recut', 'Select a PO first.', false);
    postJSON('/api/v1/cutting/sop2/recuts', {
      intake_id: id,
      sub_bundle_code: ($('s5-sb')?.value || 'B-001-LF').trim(),
      garment_no: Number($('s5-gno')?.value) || 1,
      part_code: ($('s5-part')?.value || 'LEFT_FRONT').trim(),
      recut: { roll_id: 'ROLL-1', source_roll_id: 'ROLL-1', meters_used: 0.5, reserve_meters_avail: 1.0, approved_by: actorNote() },
      actor_note: actorNote()
    }, 'POST /recuts');
  });

  $('s5-dispute')?.addEventListener('click', () => {
    const id = intakeId();
    const reason = ($('s5-dispute-reason')?.value || '').trim();
    if (!id) return show('Bundle Dispute', 'Select a PO first.', false);
    if (!reason) return show('Bundle Dispute', 'Enter a dispute reason (mandatory per SOP-2 §8).', false);
    postJSON('/api/v1/cutting/sop2/bundle-issues', {
      action: 'DISPUTE',
      intake_id: id,
      family_id: ($('s5-fam')?.value || 'FAM-001').trim(),
      colour_code: ($('s4-colour')?.value || 'NAVY').trim(),
      bundle_no: Number($('s5-bno')?.value) || 1,
      sewing_line_id: lineId(),
      pieces_issued: Number($('s5-pcs')?.value) || 25,
      reason,
      actor_note: actorNote()
    }, 'POST /bundle-issues (DISPUTE)');
  });

  $('s5-print-slips')?.addEventListener('click', () => {
    const po = intakeId() || 'PO-UNSELECTED';
    const col = ($('s4-colour')?.value || 'NAVY').trim();
    const bno = Number($('s5-bno')?.value) || 1;
    const pcs = Number($('s5-pcs')?.value) || 25;
    const part = ($('s5-part')?.value || 'LEFT_FRONT').trim();
    const sb = ($('s5-sb')?.value || `B-${po}-${col}-${String(bno).padStart(3, '0')}-${part}`).trim();
    const startNo = (bno - 1) * pcs + 1;
    const endNo = startNo + pcs - 1;
    const stickers = Array.from({ length: Math.min(pcs, 60) }, (_, i) => `<span style="display:inline-block;border:1px dashed #64748b;padding:4px 8px;margin:3px;font:700 12px monospace;">#${startNo + i} (${part})</span>`).join('');
    const w = window.open('', '_blank', 'width=900,height=700');
    if (!w) return show('Print Slips', 'Popup blocked — allow popups for this site.', false);
    w.document.write(`<!doctype html><html><head><title>Sub-Bundle Slip ${sb}</title><style>@page{size:A4;margin:12mm;}body{font-family:system-ui,sans-serif;color:#0f172a;}table{width:100%;border-collapse:collapse;margin-bottom:16px;}td,th{border:1px solid #94a3b8;padding:6px 10px;text-align:left;font-size:13px;}</style></head><body><h2>Sub-Bundle Paper Slip (Cut-SOP-2 §7.4)</h2><table><tr><th>PO / Intake</th><td>${po}</td><th>Colour</th><td>${col}</td></tr><tr><th>Sub-Bundle No.</th><td><strong>${sb}</strong></td><th>Bundle #</th><td>${bno}</td></tr><tr><th>Part Name</th><td>${part}</td><th>Quantity</th><td>${pcs} pcs</td></tr><tr><th>Piece Numbers</th><td><strong>${startNo} – ${endNo}</strong></td><th>Sewing Line</th><td>${lineId()}</td></tr></table><h3>Garment Number Stickers (§7.2)</h3><div>${stickers}</div><script>window.print();</script></body></html>`);
    w.document.close();
  });
})();
