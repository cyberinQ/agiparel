(function () {
  'use strict';

  const state = {
    approvedIntakes: [],
    registryFields: [],
    aliases: [],
    customValues: {},
    submittedDraft: null
  };

  function $(id) { return document.getElementById(id); }
  function esc(v) {
    return String(v == null ? '' : v)
      .replace(/&/g, '&amp;').replace(/</g, '&lt;')
      .replace(/>/g, '&gt;').replace(/"/g, '&quot;');
  }

  async function apiJSON(url, opts) {
    const res = await fetch(url, Object.assign({ credentials: 'same-origin', cache: 'no-store' }, opts || {}));
    const txt = await res.text();
    let data = {};
    try { data = txt ? JSON.parse(txt) : {}; } catch (_) { data = { error: txt }; }
    if (!res.ok) {
      const err = new Error(data.error || 'Could not complete request.');
      err.data = data;
      throw err;
    }
    return data;
  }

  function showInlineStatus(msg, kind) {
    const el = $('m02-approve-status');
    if (!el) return;
    el.textContent = msg;
    el.style.display = msg ? 'inline-block' : 'none';
    el.style.background = kind === 'err' ? '#fef2f2' : kind === 'warn' ? '#fffbeb' : '#ecfdf5';
    el.style.color = kind === 'err' ? '#991b1b' : kind === 'warn' ? '#92400e' : '#065f46';
    el.style.borderColor = kind === 'err' ? '#fecaca' : kind === 'warn' ? '#fde68a' : '#a7f3d0';
  }

  // Auto-select a document passed from Module 09 (?source_document_id=...)
  function autoSelectFromModule09() {
    const qp = new URLSearchParams(window.location.search);
    const docId = (qp.get('source_document_id') || '').trim();
    if (!docId) return;
    let tries = 0;
    const timer = setInterval(() => {
      tries++;
      const poSel = $('po-source');
      const bomSel = $('bom-source');
      const inPO = poSel && Array.from(poSel.options).some((o) => o.value === docId);
      const inBOM = bomSel && Array.from(bomSel.options).some((o) => o.value === docId);
      if (inPO) {
        const modePO = $('mode-po');
        if (modePO && !modePO.checked) { modePO.checked = true; modePO.dispatchEvent(new Event('change', { bubbles: true })); }
        poSel.value = docId;
        poSel.dispatchEvent(new Event('change', { bubbles: true }));
        clearInterval(timer);
      } else if (inBOM) {
        bomSel.value = docId;
        bomSel.dispatchEvent(new Event('change', { bubbles: true }));
        clearInterval(timer);
      } else if (tries > 25) {
        clearInterval(timer);
      }
    }, 250);
  }

  function findExistingLiveIntake(poNum, styleCode) {
    const p = (poNum || '').trim().toUpperCase();
    const s = (styleCode || '').trim().toUpperCase();
    if (!p || !s) return null;
    return state.approvedIntakes.find(
      (x) => String(x.po_number || '').trim().toUpperCase() === p &&
             String(x.style_code || '').trim().toUpperCase() === s
    ) || null;
  }

  function syncGateButtons() {
    const btn = $('m02-btn-approve-publish');
    if (!btn) return;
    const poNum = ($('po-number')?.value || '').trim();
    const ready = !!(state.submittedDraft && state.submittedDraft.id);
    btn.disabled = !ready;
    btn.style.background = ready ? '#059669' : '#94a3b8';
    btn.style.cursor = ready ? 'pointer' : 'not-allowed';
    btn.textContent = poNum
      ? `2. Approve & Publish PO ${poNum} (Live)`
      : '2. Approve & Publish to Factory';
  }
  function updatePublishButtonLabel() { syncGateButtons(); }

  async function checkSubmittedSnapshot() {
    const poNum = ($('po-number')?.value || '').trim();
    const styleCode = ($('style-code')?.value || '').trim();
    if (!poNum || !styleCode) return;
    try {
      const res = await apiJSON(`/api/v1/po-staging?status=SUBMITTED&po_number=${encodeURIComponent(poNum)}&style_code=${encodeURIComponent(styleCode)}`);
      const list = Array.isArray(res.drafts) ? res.drafts : [];
      if (list.length > 0) {
        state.submittedDraft = list[0];
        const when = list[0].updated_at ? new Date(list[0].updated_at).toLocaleString() : '';
        showInlineStatus(`Submitted by ${list[0].updated_by || 'user'} (${when}) — Ready for Step 2 Approval.`, 'ok');
      } else {
        state.submittedDraft = null;
      }
      syncGateButtons();
    } catch (_) {}
  }

  function injectCornerCaseDrawerAndApprove() {
    const noteEl = $('review-note');
    if (!noteEl || $('m02-corner-drawer')) return;

    const wrap = document.createElement('div');
    wrap.id = 'm02-corner-drawer';
    wrap.style.cssText = 'margin:12px 0;';
    wrap.innerHTML = `
      <div id="m02-custom-fields-wrap" style="display:grid;grid-template-columns:repeat(auto-fit,minmax(200px,1fr));gap:10px;margin-bottom:10px;"></div>
      <details style="background:#f8fafc;border:1px solid #cbd5e1;border-radius:8px;padding:8px 12px;margin-bottom:10px;">
        <summary style="cursor:pointer;font-size:12px;font-weight:700;color:#334155;">⚙ Corner Cases: Add Global PO/Tech-Pack Field or Map Buyer Term Alias (<span id="m02-alias-count">0</span> learned)</summary>
        <div style="display:grid;grid-template-columns:1fr 1fr;gap:12px;margin-top:10px;">
          <div>
            <div style="font-size:11px;font-weight:700;color:#0f172a;margin-bottom:4px;">Register New Global Field (Available on All Future POs &amp; Tech Packs)</div>
            <div style="display:flex;gap:6px;">
              <input id="m02-nf-key" placeholder="field_key (e.g. rfid_placement)" style="flex:1;padding:5px;font-size:12px;border:1px solid #cbd5e1;border-radius:4px;" />
              <input id="m02-nf-name" placeholder="Display Name" style="flex:1;padding:5px;font-size:12px;border:1px solid #cbd5e1;border-radius:4px;" />
              <button type="button" id="m02-nf-btn" style="padding:5px 10px;font-size:12px;background:#0284c7;color:#fff;border:none;border-radius:4px;cursor:pointer;">+ Field</button>
            </div>
          </div>
          <div>
            <div style="font-size:11px;font-weight:700;color:#0f172a;margin-bottom:4px;">Map Colloquial Buyer Term -> Canonical Field</div>
            <div style="display:flex;gap:6px;">
              <input id="m02-al-col" placeholder="Buyer Label (e.g. MABD / SO#)" style="flex:1;padding:5px;font-size:12px;border:1px solid #cbd5e1;border-radius:4px;" />
              <input id="m02-al-can" placeholder="canonical_field (e.g. delivery_date)" style="flex:1;padding:5px;font-size:12px;border:1px solid #cbd5e1;border-radius:4px;" />
              <button type="button" id="m02-al-btn" style="padding:5px 10px;font-size:12px;background:#0f766e;color:#fff;border:none;border-radius:4px;cursor:pointer;">+ Alias</button>
            </div>
          </div>
        </div>
      </details>
      <div style="display:flex;justify-content:flex-end;gap:10px;align-items:center;flex-wrap:wrap;">
        <span id="m02-approve-status" style="display:none;padding:6px 12px;border-radius:6px;border:1px solid transparent;font-size:12px;font-weight:600;max-width:560px;"></span>
        <button type="button" id="m02-btn-submit-review" style="padding:9px 16px;font-size:13px;font-weight:700;background:#0284c7;color:#fff;border:none;border-radius:7px;cursor:pointer;">1. Submit for Approval</button>
        <button type="button" id="m02-btn-approve-publish" disabled style="padding:9px 18px;font-size:13px;font-weight:700;background:#94a3b8;color:#fff;border:none;border-radius:7px;cursor:not-allowed;">2. Approve &amp; Publish to Factory</button>
      </div>
    `;
    noteEl.parentElement.parentElement.insertBefore(wrap, noteEl.parentElement);

    $('po-number')?.addEventListener('input', updatePublishButtonLabel);
    $('style-code')?.addEventListener('input', updatePublishButtonLabel);

    $('m02-nf-btn')?.addEventListener('click', async () => {
      const key = ($('m02-nf-key')?.value || '').trim().toLowerCase().replace(/[^a-z0-9_]/g, '_');
      const name = ($('m02-nf-name')?.value || '').trim();
      if (!key || !name) return showInlineStatus('Enter both field key and display name.', 'warn');
      try {
        await apiJSON('/api/v1/po-field-registry', {
          method: 'POST', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ field_key: key, display_name: name, domain: 'HEADER', data_type: 'TEXT' })
        });
        $('m02-nf-key').value = ''; $('m02-nf-name').value = '';
        showInlineStatus(`Added global field "${name}" for this and all future orders.`, 'ok');
        await refreshRegistries();
      } catch (err) { showInlineStatus(err.message, 'err'); }
    });

    $('m02-al-btn')?.addEventListener('click', async () => {
      const col = ($('m02-al-col')?.value || '').trim();
      const can = ($('m02-al-can')?.value || '').trim();
      if (!col || !can) return showInlineStatus('Enter both buyer label and canonical field.', 'warn');
      try {
        await apiJSON('/api/v1/term-aliases', {
          method: 'POST', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ scope_org: '*', canonical_field: can, colloquial_label: col })
        });
        $('m02-al-col').value = ''; $('m02-al-can').value = '';
        showInlineStatus(`Saved alias "${col}" -> ${can} for all future uploads.`, 'ok');
        await refreshRegistries();
      } catch (err) { showInlineStatus(err.message, 'err'); }
    });

    $('m02-btn-submit-review')?.addEventListener('click', submitForApproval);
    $('m02-btn-approve-publish')?.addEventListener('click', publishVerifiedOrder);
  }

  function renderCustomFields() {
    const wrap = $('m02-custom-fields-wrap');
    if (!wrap) return;
    if (!state.registryFields.length) { wrap.innerHTML = ''; return; }
    wrap.innerHTML = state.registryFields.map((rf) => `
      <label style="font-size:11px;font-weight:700;color:#0369a1;">${esc(rf.display_name)}
        <input data-ext-key="${esc(rf.field_key)}" value="${esc(state.customValues[rf.field_key] || '')}" style="width:100%;padding:5px 6px;margin-top:2px;border:1px solid #7dd3fc;border-radius:5px;font-size:12px;" />
      </label>
    `).join('');
  }

  function readTableRows(id) {
    const tbody = $(id);
    if (!tbody) return [];
    return Array.from(tbody.querySelectorAll('tr')).map((tr) => {
      const d = {};
      for (const node of tr.querySelectorAll('[data-field]')) {
        let val = node.value;
        if (typeof val === 'string') val = val.trim();
        if (node.dataset.field === 'quantity' || node.dataset.field === 'source_ordinal') {
          val = val === '' ? null : Number(val);
        }
        d[node.dataset.field] = val;
      }
      if (tr.dataset.packRatio) d.pack_ratio = tr.dataset.packRatio;
      if (tr.dataset.unitCost) d.unit_cost = tr.dataset.unitCost;
      if (tr.dataset.colorCode && !d.color_code) d.color_code = tr.dataset.colorCode;
      if (tr.dataset.docUnitCost && !d.doc_unit_cost) d.doc_unit_cost = tr.dataset.docUnitCost;
      return d;
    });
  }

  function collectSKUsFromWorksheet() {
    const rawRows = readTableRows('sku-rows');
    const byKey = new Map();
    for (const r of rawRows) {
      const qty = Number(r.quantity ?? r.ordered_qty ?? 0) || 0;
      if (qty <= 0) continue;
      const color = String(r.color_code || '').trim() || 'DEFAULT';
      const size = String(r.size_code || '').trim() || 'OS';
      const dim = String(r.dim_code || r.inseam || '').trim();
      const pp = String(r.prepack_code || r.pack_ratio || '').trim();
      const upc = String(r.upc || '').trim();
      const key = `${color.toUpperCase()}|${size.toUpperCase()}|${dim.toUpperCase()}|${pp.toUpperCase()}`;
      if (byKey.has(key)) {
        const prev = byKey.get(key);
        prev.ordered_qty += qty;
        if (!prev.upc && upc) prev.upc = upc;
      } else {
        byKey.set(key, {
          line_no: byKey.size + 1,
          color_code: color,
          size_code: size,
          dim_code: dim,
          prepack_code: pp,
          upc,
          ordered_qty: qty
        });
      }
    }
    return Array.from(byKey.values());
  }

  function collectBOMFromWorksheet() {
    const tbody = $('bom-rows');
    if (!tbody) return [];
    const out = [];
    for (const tr of Array.from(tbody.querySelectorAll('tr'))) {
      const r = {};
      for (const node of tr.querySelectorAll('[data-field]')) {
        r[node.dataset.field] = typeof node.value === 'string' ? node.value.trim() : node.value;
      }
      const sku = String(r.material_sku || '').trim();
      if (!sku) continue;
      const rateFallback = tr.querySelector('td:nth-child(5) input')?.value;
      const qty = parseFloat(r.qty_per_garment ?? r.consumption_rate ?? r.rate ?? r.qty ?? r.quantity ?? rateFallback ?? '0') || 0;
      if (qty <= 0) continue;
      const allowFallback = tr.querySelector('td:nth-child(7) input')?.value;
      const ucostFallback = tr.querySelector('td:nth-child(8) input')?.value;
      const cat = String(r.category || 'TRIM').trim().toUpperCase();
      out.push({
        line_no: out.length + 1,
        material_sku: sku,
        category: (cat === 'FABRIC' || cat === 'TRIM') ? cat : 'TRIM',
        qty_per_garment: qty,
        uom: String(r.uom || 'PC').trim() || 'PC',
        description: String(r.description || '').trim(),
        supplier_name: String(r.supplier_name || '').trim(),
        allowance_value: parseFloat(r.allowance_value ?? r.allowance_pct ?? allowFallback ?? '0') || 0,
        allowance_mode: 'PCT',
        color_code: String(r.color_code || tr.dataset.colorCode || '').trim(),
        unit_cost: parseFloat(r.unit_cost ?? r.doc_unit_cost ?? tr.dataset.docUnitCost ?? ucostFallback ?? '0') || 0,
        currency: 'USD'
      });
    }
    return out;
  }

  function collectHeaderFromModel(poNum, styleCode, totalQty, ext) {
    const opt = (typeof poOptions !== 'undefined' && Array.isArray(poOptions))
      ? (poOptions[selectedOption] || poOptions[0] || null)
      : null;
    const d = (opt && opt.details) || {};
    const num = (v) => {
      if (typeof v === 'number') return Number.isFinite(v) ? v : 0;
      const n = parseFloat(String(v || '').replace(/[^0-9.-]/g, ''));
      return Number.isFinite(n) ? n : 0;
    };
    return {
      buyer_org: String(d.customer || d.buyer || '').trim(),
      ex_factory_date: String(d.ex_factory_date || '').trim(),
      delivery_date: String(d.delivery_date || d.required_delivery_date || d.in_whse_date || '').trim(),
      cancel_date: String(d.cancel_date || '').trim(),
      incoterms: String(d.incoterms || '').trim(),
      currency: 'USD',
      hts_code: String(d.hts_code || '').trim(),
      season: String(d.season || '').trim(),
      item_description: String(d.item_desc || '').trim(),
      fabric_content: String(d.fabric_content || d.fabric_spec || '').trim(),
      unit_cost: num(d.unit_cost),
      msrp: num(d.retail_price),
      total_order_value: num(d.total_order_value) || (num(d.unit_cost) * totalQty),
      total_cases: num(d.total_cases),
      ext_attributes: ext
    };
  }

  function buildVerifiedPayload() {
    const poNum = ($('po-number')?.value || '').trim();
    const styleCode = ($('style-code')?.value || '').trim();
    if (!poNum || !styleCode) {
      showInlineStatus('Enter both PO Number and Style Code first.', 'err');
      return null;
    }
    const skus = collectSKUsFromWorksheet();
    if (!skus.length) {
      showInlineStatus('Add or verify at least one Color/Size/Qty row in Step 3 first.', 'err');
      return null;
    }
    const totalQty = skus.reduce((a, s) => a + s.ordered_qty, 0);
    const existing = findExistingLiveIntake(poNum, styleCode);
    const ext = {};
    document.querySelectorAll('#m02-custom-fields-wrap input[data-ext-key]').forEach((el) => {
      ext[el.getAttribute('data-ext-key')] = el.value.trim();
    });
    const bom = collectBOMFromWorksheet();
    const header = collectHeaderFromModel(poNum, styleCode, totalQty, ext);
    return {
      intake_id: existing ? existing.intake_id : '',
      staging_draft_id: state.submittedDraft ? state.submittedDraft.id : '',
      po_number: poNum,
      style_code: styleCode,
      ordered_qty: totalQty,
      header,
      skus,
      bom
    };
  }

  async function submitForApproval() {
    const payload = buildVerifiedPayload();
    if (!payload) return;
    try {
      const res = await apiJSON('/api/v1/po-staging', {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ status: 'SUBMITTED', payload })
      });
      state.submittedDraft = { id: res.id, updated_by: res.updated_by || 'you', updated_at: new Date().toISOString() };
      syncGateButtons();
      showInlineStatus(`✓ Step 1 Submitted (${payload.ordered_qty.toLocaleString()} pcs · ${payload.skus.length} SKUs · ${payload.bom.length} BOM) by ${res.updated_by || 'you'}. Click Step 2 to Approve & Publish.`, 'ok');
    } catch (err) {
      showInlineStatus(err.message, 'err');
    }
  }

  async function publishVerifiedOrder() {
    if (!state.submittedDraft || !state.submittedDraft.id) {
      return showInlineStatus('Click "1. Submit for Approval" first before approving.', 'warn');
    }
    const payload = buildVerifiedPayload();
    if (!payload) return;
    payload.staging_draft_id = state.submittedDraft.id;
    try {
      await apiJSON('/api/v1/po-staging/approve', {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload)
      });
      state.submittedDraft = null;
      syncGateButtons();
      showInlineStatus(`✓ Published ${payload.po_number} (${payload.style_code} · ${payload.ordered_qty.toLocaleString()} pcs · ${payload.skus.length} SKUs · ${payload.bom.length} BOM) to OB, Costing, Cutting & Stores.`, 'ok');
      await refreshRegistries();
    } catch (err) {
      const detail = err.data?.math_report?.errors ? ` (${err.data.math_report.errors.join('; ')})` : '';
      showInlineStatus(`${err.message}${detail}`, 'err');
    }
  }

  async function _unusedOldPublish() {
    const poNum = ($('po-number')?.value || '').trim();
    const styleCode = ($('style-code')?.value || '').trim();
    if (!poNum || !styleCode) {
      return showInlineStatus('Enter both PO Number and Style Code before publishing.', 'err');
    }
    const skus = collectSKUsFromWorksheet();
    if (!skus.length) {
      return showInlineStatus('Add or verify at least one Color/Size/Qty row in Step 3 before publishing.', 'err');
    }
    const totalQty = skus.reduce((a, s) => a + s.ordered_qty, 0);
    const existing = findExistingLiveIntake(poNum, styleCode);
    const ext = {};
    document.querySelectorAll('#m02-custom-fields-wrap input[data-ext-key]').forEach((el) => {
      ext[el.getAttribute('data-ext-key')] = el.value.trim();
    });
    const bom = collectBOMFromWorksheet();
    const header = collectHeaderFromModel(poNum, styleCode, totalQty, ext);
    const payload = {
      intake_id: existing ? existing.intake_id : '',
      po_number: poNum,
      style_code: styleCode,
      ordered_qty: totalQty,
      header,
      skus,
      bom
    };
    try {
      await apiJSON('/api/v1/po-staging/approve', {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload)
      });
      showInlineStatus(`✓ Published ${poNum} (${styleCode} · ${totalQty.toLocaleString()} pcs · ${skus.length} SKUs · ${bom.length} BOM) to OB, Costing, Cutting & Stores.`, 'ok');
      await refreshRegistries();
    } catch (err) {
      const detail = err.data?.math_report?.errors ? ` (${err.data.math_report.errors.join('; ')})` : '';
      showInlineStatus(`${err.message}${detail}`, 'err');
    }
  }

  async function refreshRegistries() {
    try {
      const [appRes, regRes, alRes] = await Promise.all([
        apiJSON('/api/v1/po-staging/approved'),
        apiJSON('/api/v1/po-field-registry'),
        apiJSON('/api/v1/term-aliases')
      ]);
      state.approvedIntakes = Array.isArray(appRes.intakes) ? appRes.intakes : [];
      state.registryFields = Array.isArray(regRes.fields) ? regRes.fields : [];
      state.aliases = Array.isArray(alRes.aliases) ? alRes.aliases : [];
      if ($('m02-alias-count')) $('m02-alias-count').textContent = String(state.aliases.length);
      renderCustomFields();
      updatePublishButtonLabel();
    } catch (_) {}
  }

  document.addEventListener('DOMContentLoaded', () => {
    if (!$('buyer-title')) return;
    injectCornerCaseDrawerAndApprove();
    refreshRegistries();
    autoSelectFromModule09();
    setTimeout(() => { syncGateButtons(); checkSubmittedSnapshot(); }, 800);
  });
})();
