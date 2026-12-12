// Author: Sunil Jain, CyberinQ LLC — CEO Group Control Tower with Stage Rollups, Filters & Inline Shortfall Logging
(() => {
  'use strict';
  const $ = id => document.getElementById(id);
  let boardRows = [];
  let activeRow = null;

  function renderStageRollups(rows) {
    const stages = ['RAW_MATERIAL_ARRIVAL', 'CUTTING', 'SEWING', 'FINISHING', 'PACKING', 'SHIPMENT'];
    const labels = {
      RAW_MATERIAL_ARRIVAL: '1. Raw Material',
      CUTTING: '2. Cutting',
      SEWING: '3. Sewing',
      FINISHING: '4. Finishing',
      PACKING: '5. Packing',
      SHIPMENT: '6. Shipment'
    };
    const host = $('stage-rollup-host');
    host.replaceChildren();
    stages.forEach(st => {
      const subset = rows.filter(r => String(r.stage || '').toUpperCase().includes(st) || labels[st].toUpperCase().includes(String(r.stage || '').toUpperCase()));
      const planned = subset.reduce((s, r) => s + Number(r.planned_qty || 0), 0);
      const actual = subset.reduce((s, r) => s + Number(r.actual_qty || 0), 0);
      const variance = actual - planned;
      const div = document.createElement('div');
      div.className = 'stage-kpi';
      div.innerHTML = `<small>${labels[st]}</small><strong>${actual.toLocaleString()} / ${planned.toLocaleString()}</strong><span class="${variance < 0 ? 'neg' : 'pos'}">${variance >= 0 ? '+' : ''}${variance.toLocaleString()}</span>`;
      host.appendChild(div);
    });
  }

  function renderTable() {
    const fFilter = $('filter-factory').value;
    const sFilter = $('filter-stage').value;
    const onlyShort = $('filter-shortfalls').checked;
    const tbody = $('board-body');
    tbody.replaceChildren();

    const filtered = boardRows.filter(row => {
      if (fFilter && row.factory_name !== fFilter) return false;
      if (sFilter && row.stage !== sFilter) return false;
      if (onlyShort && Number(row.variance_qty) >= 0) return false;
      return true;
    });

    if (!filtered.length) {
      const tr = document.createElement('tr');
      const td = document.createElement('td');
      td.colSpan = 8;
      td.style.color = '#64748b';
      td.style.textAlign = 'center';
      td.style.padding = '14px';
      td.textContent = 'No multi-plant 6-stage sync rows recorded yet. Live Operation Bulletins, Module 03 Store Locks, and 3-Layer DPP rows are active above and below.';
      tr.appendChild(td);
      tbody.appendChild(tr);
      return;
    }

    filtered.forEach(row => {
      const tr = document.createElement('tr');
      const cls = row.variance_qty < 0 ? 'neg' : 'pos';
      const reason = row.shortfall_reason_code
        ? row.shortfall_reason_code + (row.shortfall_note ? ' — ' + row.shortfall_note : '')
        : '—';
      [row.factory_name, row.po_id + ' · ' + row.style_id, row.plan_date, row.stage,
       row.planned_qty.toLocaleString(), row.actual_qty.toLocaleString(),
       (row.variance_qty >= 0 ? '+' : '') + row.variance_qty.toLocaleString(), reason
      ].forEach((val, idx) => {
        const td = document.createElement('td');
        if (idx === 6) td.className = cls;
        td.textContent = String(val);
        if (idx === 7 && row.variance_qty < 0) {
          const btn = document.createElement('button');
          btn.type = 'button';
          btn.className = 'mini';
          btn.style.marginLeft = '8px';
          btn.textContent = row.shortfall_reason_code ? 'Edit' : '+ Log Reason';
          btn.addEventListener('click', () => {
            activeRow = row;
            $('reason-target').textContent = `${row.factory_name} · PO ${row.po_id} · Stage ${row.stage} (Variance: ${row.variance_qty})`;
            $('reason-code').value = row.shortfall_reason_code || 'MATERIAL_LATE';
            $('reason-note').value = row.shortfall_note || '';
            $('reason-editor').hidden = false;
          });
          td.appendChild(btn);
        }
        tr.appendChild(td);
      });
      tbody.appendChild(tr);
    });
  }

  async function refresh() {
    const res = await fetch('/api/v1/ceo/six-stage-board', { credentials: 'same-origin', cache: 'no-store' });
    if (!res.ok) return;
    const data = await res.json();

    const fHost = $('freshness-host');
    fHost.replaceChildren();
    (data.factory_freshness || []).forEach(f => {
      const div = document.createElement('div');
      div.className = 'fresh-pill' + (f.is_stale_over_15m ? ' fresh-stale' : '');
      const strong = document.createElement('strong');
      strong.textContent = f.factory_name;
      const small = document.createElement('small');
      small.style.display = 'block';
      small.textContent = 'Last sync: ' + new Date(f.last_sync_at).toLocaleString() + ' · ' + f.sync_status;
      div.append(strong, small);
      fHost.appendChild(div);
    });

    boardRows = data.six_stage_board || [];
    const factories = [...new Set(boardRows.map(r => r.factory_name).filter(Boolean))];
    const stages = [...new Set(boardRows.map(r => r.stage).filter(Boolean))];
    const prevF = $('filter-factory').value, prevS = $('filter-stage').value;
    const fillSelect = (el, label, vals) => {
      el.replaceChildren();
      const first = document.createElement('option'); first.value = ''; first.textContent = label; el.appendChild(first);
      for (const v of vals) { const o = document.createElement('option'); o.value = v; o.textContent = v; el.appendChild(o); }
    };
    fillSelect($('filter-factory'), 'All Factories', factories);
    fillSelect($('filter-stage'), 'All 6 Stages', stages);
    if (factories.includes(prevF)) $('filter-factory').value = prevF;
    if (stages.includes(prevS)) $('filter-stage').value = prevS;


    const totPlanned = boardRows.reduce((acc, r) => acc + Number(r.planned_qty || 0), 0);
    const totActual = boardRows.reduce((acc, r) => acc + Number(r.actual_qty || 0), 0);
    const netVar = totActual - totPlanned;
    const shortRows = boardRows.filter(r => Number(r.variance_qty || 0) < 0).length;
    if ($('kpi-attainment')) $('kpi-attainment').textContent = totPlanned > 0 ? `${((totActual / totPlanned) * 100).toFixed(1)}% (${totActual.toLocaleString()} / ${totPlanned.toLocaleString()})` : 'No active plan rows';
    if ($('kpi-net-var')) $('kpi-net-var').textContent = `${netVar >= 0 ? '+' : ''}${netVar.toLocaleString()} pcs`;
    if ($('kpi-short-rows')) $('kpi-short-rows').textContent = `${shortRows} row(s) below plan`;
    fetch('/api/v1/workbench/entitlement-summary', { credentials: 'same-origin', cache: 'no-store' })
      .then(r => r.ok ? r.json() : null)
      .then(ent => { if (ent && $('kpi-bundle-tier')) $('kpi-bundle-tier').textContent = `${ent.bundle} (${ent.enabled_count} modules)`; })
      .catch(() => {});

    renderStageRollups(boardRows);
    renderTable();
  }

  function esc(v) {
    return String(v ?? '').replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
  }

  function setCeoMsg(msg, isErr) {
    const el = $('ceo-action-msg');
    if (!el) return;
    el.textContent = msg || '';
    el.style.color = isErr ? '#b91c1c' : '#15803d';
  }

  async function refreshExecutiveTower() {
    try {
      const [ctRes, finRes, obRes, excRes, rfidRes] = await Promise.all([
        fetch('/api/v1/stores/control-tower', { credentials: 'same-origin', cache: 'no-store' }),
        fetch('/api/v1/integrations/finance/ledger', { credentials: 'same-origin', cache: 'no-store' }),
        fetch('/api/v1/operation-bulletin', { credentials: 'same-origin', cache: 'no-store' }),
        fetch('/api/v1/stores/exceptions', { credentials: 'same-origin', cache: 'no-store' }),
        fetch('/api/v1/rfid/ledger', { credentials: 'same-origin', cache: 'no-store' })
      ]);

      const ct = ctRes.ok ? await ctRes.json() : null;
      const fin = finRes.ok ? await finRes.json() : null;
      const ob = obRes.ok ? await obRes.json() : null;
      const exc = excRes.ok ? await excRes.json() : null;
      const rfid = rfidRes.ok ? await rfidRes.json() : null;

      if (fin && fin.valuation_summary) {
        const vs = fin.valuation_summary;
        if ($('kpi-fin-book')) $('kpi-fin-book').textContent = `$${Number(vs.factory_inventory_book_usd || 0).toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;
        if ($('kpi-fin-buyer')) $('kpi-fin-buyer').textContent = `$${Number(vs.buyer_supplied_off_bal_customs_usd || 0).toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;
        if ($('kpi-fin-pos')) $('kpi-fin-pos').textContent = `$${Number(vs.open_supplier_po_commitments_usd || 0).toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;
        if ($('kpi-fin-var')) $('kpi-fin-var').textContent = `RTV $${Number(vs.vendor_rtv_debit_claims_usd || 0).toFixed(0)} · Reject -$${Number(vs.production_reject_loss_usd || 0).toFixed(0)} · Over-Run +$${Number(vs.approved_overrun_revenue_usd || 0).toFixed(0)}`;
      } else if ($('kpi-fin-book')) {
        $('kpi-fin-book').textContent = finRes.status === 403 ? 'CEO/Approver Only' : 'Unavailable';
      }

      if (ct && ct.summary) {
        const cs = ct.summary;
        const hardN = (ct.ob_commitments || []).filter(c => c.lock_tier === 'HARD_LOCK').length;
        const softN = (ct.ob_commitments || []).filter(c => c.lock_tier !== 'HARD_LOCK').length;
        const contN = (ct.ob_commitments || []).reduce((a, c) => a + Number(c.contended_count || 0), 0);
        if ($('kpi-store-ready')) $('kpi-store-ready').textContent = `${cs.total_skus || 0} SKUs · ${hardN} Hard / ${softN} Soft OBs · ${(cs.shortage_skus || 0) + (cs.late_eta_skus || 0)} Short · ${contN} Contended`;
      }

      if (rfid && rfid.summary) {
        const rs = rfid.summary;
        if ($('kpi-rfid-pool')) $('kpi-rfid-pool').textContent = `${rs.mapped_tags || 0} mapped / ${rs.total_tags || 0} total · ${rs.faulty_tags || 0} faulty · ${rs.total_cycles || 0} cycles`;
      }

      // Render Operation Bulletins + 1-Click CEO Approval
      const obBody = $('ceo-ob-body');
      if (obBody && ob) {
        const list = ob.bulletins || [];
        const canApp = !!ob.can_approve;
        const comByBul = new Map((ct?.ob_commitments || []).map(c => [c.bulletin_id, c]));
        obBody.replaceChildren();
        if (!list.length) {
          obBody.innerHTML = '<tr><td colspan="5" style="color:#64748b;text-align:center;">No Operation Bulletins saved yet. Create one in Module 02 or OB Bulletin.</td></tr>';
        } else {
          for (const b of list) {
            const com = comByBul.get(b.id);
            const tierHtml = com
              ? (com.lock_tier === 'HARD_LOCK' ? '<strong class="pos">🔒 HARD LOCK</strong>' : '<strong style="color:#b45309;">🟡 SOFT LOCK</strong>')
                + ` · Pre-Cut: ${com.pre_cut_ready ? 'READY' : 'HOLD'}`
                + (com.contended_count > 0 ? ` · <span class="neg">⚠ ${com.contended_count} CONTENDED</span>` : '')
              : '<span style="color:#64748b;">Pending lock sync</span>';
            const tr = document.createElement('tr');
            tr.innerHTML = `
              <td><strong>${esc(b.style_code)}</strong>${b.po_number ? ` · PO ${esc(b.po_number)}` : ''}<div style="font-size:11px;color:#64748b;">${esc(b.buyer || '—')}</div></td>
              <td>v${b.version_no} · <strong>${esc(b.status)}</strong></td>
              <td>${Number(b.total_sam || 0).toFixed(2)} SAM · ${b.total_manpower || 0} MP · ${b.peak_target || 0}/day</td>
              <td>${tierHtml}</td>
              <td style="white-space:nowrap;">
                <a href="/operation-bulletin?id=${encodeURIComponent(b.id)}" class="mini" style="text-decoration:none;color:#0f172a;margin-right:6px;">Open ↗</a>
                ${canApp && b.status !== 'APPROVED' ? `<button type="button" class="mini ceo-approve-ob-btn" data-id="${esc(b.id)}" style="background:#15803d;color:#fff;border-color:#15803d;">Approve → Hard Lock</button>` : ''}
              </td>
            `;
            obBody.appendChild(tr);
          }
          obBody.querySelectorAll('.ceo-approve-ob-btn').forEach(btn => {
            btn.addEventListener('click', async () => {
              const id = btn.dataset.id;
              btn.disabled = true;
              try {
                const gRes = await fetch('/api/v1/operation-bulletin?id=' + encodeURIComponent(id), { credentials: 'same-origin', cache: 'no-store' });
                if (!gRes.ok) throw new Error('Could not load bulletin');
                const gd = await gRes.json();
                const doc = gd.bulletin;
                const pRes = await fetch('/api/v1/operation-bulletin', {
                  method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
                  body: JSON.stringify({
                    id: doc.id, action: 'approve', style_code: doc.style_code, po_number: doc.po_number,
                    buyer: doc.buyer, ref_no: doc.ref_no, size_range: doc.size_range, description: doc.description,
                    fabric: doc.fabric, shift_minutes: doc.shift_minutes, target_efficiency_pct: doc.target_efficiency_pct,
                    planned_target_per_day: doc.planned_target_per_day, operations: doc.operations,
                    approval_note: 'Approved from CEO Command Tower (promoted SOFT_LOCK -> HARD_LOCK)'
                  })
                });
                if (!pRes.ok) throw new Error(await pRes.text());
                setCeoMsg(`Approved ${doc.style_code} v${doc.version_no} — all Module 03 locks promoted to HARD LOCK.`);
                await refreshExecutiveTower();
              } catch (e) {
                setCeoMsg(`Approval failed: ${e.message}`, true);
                btn.disabled = false;
              }
            });
          });
        }
      }

      // Render Store Exceptions & Extra-Piece Over-Run Queue
      const excBody = $('ceo-exc-body');
      if (excBody && exc) {
        const list = exc.exceptions || [];
        const canApp = !!exc.can_approve;
        excBody.replaceChildren();
        if (!list.length) {
          excBody.innerHTML = '<tr><td colspan="6" style="color:#64748b;text-align:center;">No store exceptions, in-flight changes, or extra-piece over-runs logged.</td></tr>';
        } else {
          for (const e of list.slice(0, 15)) {
            const tr = document.createElement('tr');
            const canAppOR = canApp && e.event_type === 'EXCESS_OVERRUN_REQUEST' && e.status === 'REQUESTED_FROM_BUYER';
            tr.innerHTML = `
              <td><strong>${esc(e.event_type)}</strong></td>
              <td>${esc(e.style_code || '—')}${e.po_number ? ' · ' + esc(e.po_number) : ''} / ${esc(e.sku_code || '—')}${e.lot_code ? ' (' + esc(e.lot_code) + ')' : ''}</td>
              <td>${e.qty_delta ? Number(e.qty_delta).toFixed(1) : ''}${e.extra_pcs ? ` +${e.extra_pcs} pcs` : ''}</td>
              <td style="font-weight:700;">$${Number(e.cost_impact_usd || 0).toFixed(2)}</td>
              <td><strong>${esc(e.status)}</strong> — ${esc(e.root_cause || '')}</td>
              <td>${canAppOR ? `<button type="button" class="mini ceo-approve-or-btn" data-id="${esc(e.id)}" style="background:#15803d;color:#fff;border-color:#15803d;">Approve Over-Run</button>` : '—'}</td>
            `;
            excBody.appendChild(tr);
          }
          excBody.querySelectorAll('.ceo-approve-or-btn').forEach(btn => {
            btn.addEventListener('click', async () => {
              const ref = window.prompt('Buyer consent / waiver reference:', 'CEO-BUYER-APPROVED') || 'CEO-BUYER-APPROVED';
              try {
                const res = await fetch('/api/v1/stores/exceptions', {
                  method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
                  body: JSON.stringify({ action: 'excess_overrun_approve', exception_id: btn.dataset.id, buyer_consent_ref: ref })
                });
                if (!res.ok) throw new Error(await res.text());
                setCeoMsg('Approved extra-piece over-run and extended OB material locks.');
                await refreshExecutiveTower();
              } catch (err) { setCeoMsg(err.message, true); }
            });
          });
        }
      }
    } catch {}
  }

  async function refreshPlanTweaksAndFloor(forceScan) {
    try {
      const [recRes, attRes, mcRes] = await Promise.all([
        fetch(forceScan ? '/api/v1/recommendations/generate' : '/api/v1/recommendations', {
          method: forceScan ? 'POST' : 'GET', credentials: 'same-origin', cache: 'no-store'
        }),
        fetch('/api/v1/floor/attendance', { credentials: 'same-origin', cache: 'no-store' }),
        fetch('/api/v1/floor/machines/status', { credentials: 'same-origin', cache: 'no-store' })
      ]);
      const att = attRes.ok ? await attRes.json() : null;
      const mc = mcRes.ok ? await mcRes.json() : null;
      if ($('kpi-floor-health')) {
        const ac = att?.counts || {};
        const mcc = mc?.counts || {};
        $('kpi-floor-health').textContent = `Staff ${ac.present || 0}P/${ac.absent || 0}A (${ac.total || 0} tot) · MCs ${mcc.active || 0} OK / ${mcc.breakdown || 0} Down`;
      }
      const tbody = $('ceo-tweaks-body');
      if (!tbody || !recRes.ok) return;
      const data = await recRes.json();
      const recs = data.recommendations || [];
      if (!recs.length) {
        tbody.innerHTML = '<tr><td colspan="5" style="color:#64748b;">No active disruptions or optimization tweaks pending — plant running on plan.</td></tr>';
        return;
      }
      const esc = s => String(s ?? '').replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
      tbody.innerHTML = recs.map(r => {
        const pCol = r.profit_delta_usd >= 0 ? '#15803d' : '#b91c1c';
        const hCol = r.worker_happiness_delta >= 0 ? '#15803d' : '#b45309';
        const actHtml = r.status === 'PROPOSED'
          ? `<button type="button" class="mini ceo-tweak-btn" data-id="${esc(r.id)}" data-act="APPROVE_DEPLOY" style="background:#0f766e;color:#fff;border-color:#0f766e;">✓ Approve &amp; Deploy</button>
             <button type="button" class="mini ceo-tweak-btn" data-id="${esc(r.id)}" data-act="DISMISS">Dismiss</button>`
          : `<span style="font-size:11px;font-weight:700;color:${r.status === 'APPROVED_DEPLOYED' ? '#15803d' : '#64748b'};">${esc(r.status)}${r.decided_by ? ' · ' + esc(r.decided_by) : ''}</span>`;
        return `<tr>
          <td><strong>${esc(r.trigger_type)}</strong><br><small style="color:#64748b;">${esc(r.line_id || 'PLANT')} · ${esc(r.po_number || r.style_code || '')}</small></td>
          <td><strong>${esc(r.title)}</strong><div style="font-size:12px;color:#475569;margin-top:2px;">${esc(r.summary)}</div><div style="font-size:11px;color:#64748b;margin-top:2px;"><em>${esc(r.rationale)}</em></div></td>
          <td style="white-space:nowrap;font-size:12px;">
            <strong style="color:${pCol};">${r.profit_delta_usd >= 0 ? '+' : ''}$${Number(r.profit_delta_usd || 0).toFixed(0)}</strong> ·
            Eff <strong>${r.efficiency_delta_pct >= 0 ? '+' : ''}${Number(r.efficiency_delta_pct || 0).toFixed(1)}%</strong> ·
            Ship <strong>${r.delivery_days_delta >= 0 ? '+' : ''}${Number(r.delivery_days_delta || 0).toFixed(1)}d</strong>
          </td>
          <td style="font-weight:700;color:${hCol};">${r.worker_happiness_delta >= 0 ? '+' : ''}${r.worker_happiness_delta}</td>
          <td style="white-space:nowrap;">${actHtml}</td>
        </tr>`;
      }).join('');
      tbody.querySelectorAll('.ceo-tweak-btn').forEach(btn => {
        btn.addEventListener('click', async () => {
          try {
            const res = await fetch('/api/v1/recommendations/decide', {
              method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify({ id: btn.dataset.id, action: btn.dataset.act, decision_note: 'Approved by CEO / Factory Head on Command Tower' })
            });
            if (!res.ok) throw new Error(await res.text());
            const out = await res.json();
            setCeoMsg(out.deployed_result?.message || `Plan tweak ${out.status}.`);
            await refreshPlanTweaksAndFloor(false);
            await refreshExecutiveTower();
          } catch (err) { setCeoMsg(err.message, true); }
        });
      });
    } catch {}
  }

  $('ceo-scan-tweaks')?.addEventListener('click', () => { void refreshPlanTweaksAndFloor(true); });
  $('ceo-refresh-all')?.addEventListener('click', () => { refresh(); refreshExecutiveTower(); refreshPlanTweaksAndFloor(false); });

  $('reason-cancel').addEventListener('click', () => { $('reason-editor').hidden = true; activeRow = null; });
  $('reason-save').addEventListener('click', async () => {
    if (!activeRow) return;
    try {
      const res = await fetch('/api/v1/ceo/shortfall-reason', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        credentials: 'same-origin',
        body: JSON.stringify({
          factory_id: activeRow.factory_id,
          factory_name: activeRow.factory_name,
          po_id: activeRow.po_id,
          buyer_id: activeRow.buyer_id,
          style_id: activeRow.style_id,
          plan_date: activeRow.plan_date,
          stage: activeRow.stage,
          planned_qty: activeRow.planned_qty,
          actual_qty: activeRow.actual_qty,
          shortfall_reason_code: $('reason-code').value,
          shortfall_note: $('reason-note').value.trim()
        })
      });
      if (!res.ok) {
        const msg = await res.text().catch(() => `HTTP ${res.status}`);
        $('reason-target').textContent = `Save failed: ${msg.trim().slice(0, 200)}`;
        return;
      }
      $('reason-editor').hidden = true;
      activeRow = null;
      await refresh();
    } catch (err) {
      $('reason-target').textContent = `Network error: ${err.message}`;
    }
  });

  ['filter-factory', 'filter-stage', 'filter-shortfalls'].forEach(id => $(id).addEventListener('change', renderTable));

  $('tna-calc-btn')?.addEventListener('click', async () => {
    const sumEl = $('tna-summary');
    const bodyEl = $('tna-body');
    const exf = $('tna-exf')?.value || '';
    if (!exf) { if (sumEl) sumEl.textContent = 'Select an Ex-Factory Date first.'; return; }
    try {
      const res = await fetch('/api/v1/planning/tna', {
        method: 'POST', credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          po_number: ($('tna-po')?.value || '').trim(),
          style_code: ($('tna-style')?.value || '').trim(),
          ex_factory_date: exf,
          ordered_qty: Number($('tna-qty')?.value) || 0,
          daily_line_target: Number($('tna-daily')?.value) || 500,
          line_count: Number($('tna-lines')?.value) || 1
        })
      });
      if (!res.ok) { if (sumEl) sumEl.textContent = 'TNA error: ' + await res.text(); return; }
      const d = await res.json();
      if (sumEl) sumEl.textContent = `Ex-Factory ${d.ex_factory_date} · Est. Sewing: ${d.estimated_sewing_days} days (5-day ramp) · Overall: ${d.overall_status}`;
      if (bodyEl) {
        bodyEl.innerHTML = (d.milestones || []).map(m => {
          const cls = m.status === 'LATE' ? 'neg' : (m.status === 'AT_RISK' ? '' : 'pos');
          return `<tr><td><strong>${esc(m.name)}</strong></td><td>${esc(m.owner_role)}</td><td>${esc(m.target_date)}</td><td>${m.days_to_go}d</td><td class="${cls}">${esc(m.status)}</td></tr>`;
        }).join('');
      }
    } catch (e) { if (sumEl) sumEl.textContent = 'Network error: ' + e.message; }
  });

  refresh();
  refreshExecutiveTower();
  refreshPlanTweaksAndFloor(false);
  setInterval(() => { refresh(); refreshExecutiveTower(); refreshPlanTweaksAndFloor(false); }, 60000);
})();
