(function () {
  'use strict';

  const state = {
    approvedIntakes: [],
    registryFields: [],
    aliases: [],
    customValues: {},
    submittedDraft: null,
    lastContextKey: ''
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
    el.textContent = msg || '';
    el.style.display = msg ? 'inline-block' : 'none';
    el.style.background = kind === 'err' ? '#fef2f2' : kind === 'warn' ? '#fffbeb' : '#ecfdf5';
    el.style.color = kind === 'err' ? '#991b1b' : kind === 'warn' ? '#92400e' : '#065f46';
    el.style.borderColor = kind === 'err' ? '#fecaca' : kind === 'warn' ? '#fde68a' : '#a7f3d0';
  }

  function isTechPackOnlyMode() {
    const modePO = $('mode-po');
    const poVal = ($('po-number')?.value || '').trim().toUpperCase();
    if (modePO && !modePO.checked) return true;
    return poVal.startsWith('INQ-');
  }

  function packageLabel() {
    return isTechPackOnlyMode() ? 'Tech Pack' : 'Tech Pack & PO';
  }

  function currentContextKey() {
    const mode = isTechPackOnlyMode() ? 'TP' : 'PO';
    const po = ($('po-number')?.value || '').trim().toUpperCase();
    const st = ($('style-code')?.value || '').trim().toUpperCase();
    return `${mode}|${po}|${st}`;
  }

  function suppressRedundantLegacyCards() {
    const ackLabel = $('acknowledged')?.closest('label');
    if (ackLabel) ackLabel.style.display = 'none';
    const legacyStageRow = $('stage')?.parentElement;
    if (legacyStageRow) legacyStageRow.style.display = 'none';
    const legacyMsg = $('stage-message');
    if (legacyMsg) legacyMsg.style.display = 'none';
    const legacyResult = $('result');
    if (legacyResult) legacyResult.style.display = 'none';
  }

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
    const subBtn = $('m02-btn-submit-review');
    const appBtn = $('m02-btn-approve-publish');
    const pkg = packageLabel();
    const poNum = ($('po-number')?.value || '').trim();
    const styleCode = ($('style-code')?.value || '').trim();
    const tag = isTechPackOnlyMode() ? (styleCode || poNum) : (poNum || styleCode);

    if (subBtn) {
      subBtn.textContent = `1. Submit ${pkg} for Approval`;
    }
    if (!appBtn) return;
    const ready = !!(state.submittedDraft && state.submittedDraft.id);
    appBtn.disabled = !ready;
    appBtn.style.background = ready ? '#059669' : '#94a3b8';
    appBtn.style.cursor = ready ? 'pointer' : 'not-allowed';
    appBtn.textContent = tag
      ? `2. Approve & Publish ${pkg} (${tag})`
      : `2. Approve & Publish ${pkg}`;
  }

  async function checkSubmittedSnapshot() {
    const poNum = ($('po-number')?.value || '').trim();
    const styleCode = ($('style-code')?.value || '').trim();
    if (!poNum || !styleCode) return;
    const reqKey = currentContextKey();
    try {
      const res = await apiJSON(`/api/v1/po-staging?status=SUBMITTED&po_number=${encodeURIComponent(poNum)}&style_code=${encodeURIComponent(styleCode)}`);
      if (currentContextKey() !== reqKey) return;
      const list = Array.isArray(res.drafts) ? res.drafts : [];
      if (list.length > 0) {
        state.submittedDraft = list[0];
        const when = list[0].updated_at ? new Date(list[0].updated_at).toLocaleString() : '';
        showInlineStatus(`Submitted by ${list[0].updated_by || 'user'} (${when}) — Ready for Step 2 Approval.`, 'ok');
      } else {
        state.submittedDraft = null;
        const existing = findExistingLiveIntake(poNum, styleCode);
        if (existing) {
          showInlineStatus(`✓ Approved & Live (${existing.po_number} · ${Number(existing.ordered_qty || 0).toLocaleString()} pcs · ${existing.status}) — Edit & re-submit to publish an amendment.`, 'ok');
        }
      }
      syncGateButtons();
    } catch (_) {}
  }

  function pollDocumentContext() {
    suppressRedundantLegacyCards();
    const key = currentContextKey();
    if (key !== state.lastContextKey) {
      state.lastContextKey = key;
      state.submittedDraft = null;
      showInlineStatus('', 'ok');
      syncGateButtons();
      if (($('po-number')?.value || '').trim() && ($('style-code')?.value || '').trim()) {
        checkSubmittedSnapshot();
      }
    }
  }

  function injectUnifiedFooter() {
    const noteEl = $('review-note');
    if (!noteEl || $('m02-unified-footer')) return;

    suppressRedundantLegacyCards();

    const drawerWrap = document.createElement('div');
    drawerWrap.id = 'm02-corner-drawer';
    drawerWrap.style.cssText = 'margin:12px 0;';
    drawerWrap.innerHTML = `
      <div id="m02-custom-fields-wrap" style="display:grid;grid-template-columns:repeat(auto-fit,minmax(200px,1fr));gap:10px;margin-bottom:10px;"></div>
      <details style="background:#f8fafc;border:1px solid #cbd5e1;border-radius:8px;padding:8px 12px;">
        <summary style="cursor:pointer;font-size:12px;font-weight:700;color:#334155;">⚙ Corner Cases: Add Global PO/Tech-Pack Field or Map Buyer Term Alias (<span id="m02-alias-count">0</span> learned)</summary>
        <div style="display:grid;grid-template-columns:1fr 1fr;gap:12px;margin-top:10px;">
          <div>
            <div style="font-size:11px;font-weight:700;color:#0f172a;margin-bottom:4px;">Register New Global Field (All Future POs &amp; Tech Packs)</div>
            <div style="display:flex;gap:6px;">
              <input id="m02-nf-key" placeholder="field_key (e.g. rfid_placement)" style="flex:1;padding:5px;font-size:12px;border:1px solid #cbd5e1;border-radius:4px;" />
              <input id="m02-nf-name" placeholder="Display Name" style="flex:1;padding:5px;font-size:12px;border:1px solid #cbd5e1;border-radius:4px;" />
              <button type="button" id="m02-nf-btn" style="padding:5px 10px;font-size:12px;background:#0284c7;color:#fff;border:none;border-radius:4px;cursor:pointer;">+ Field</button>
            </div>
          </div>
          <div>
            <div style="font-size:11px;font-weight:700;color:#0f172a;margin-bottom:4px;">Map Colloquial Buyer Term → Canonical Field</div>
            <div style="display:flex;gap:6px;">
              <input id="m02-al-col" placeholder="Buyer Label (e.g. MABD / SO#)" style="flex:1;padding:5px;font-size:12px;border:1px solid #cbd5e1;border-radius:4px;" />
              <input id="m02-al-can" placeholder="canonical_field (e.g. delivery_date)" style="flex:1;padding:5px;font-size:12px;border:1px solid #cbd5e1;border-radius:4px;" />
              <button type="button" id="m02-al-btn" style="padding:5px 10px;font-size:12px;background:#0f766e;color:#fff;border:none;border-radius:4px;cursor:pointer;">+ Alias</button>
            </div>
          </div>
        </div>
      </details>
    `;
    noteEl.parentElement.parentElement.insertBefore(drawerWrap, noteEl.parentElement);

    const footer = document.createElement('div');
    footer.id = 'm02-unified-footer';
    footer.style.cssText = 'display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:10px;margin-top:14px;padding:12px 14px;background:#f8fafc;border:1px solid #cbd5e1;border-radius:10px;';
    footer.innerHTML = `
      <div style="display:flex;align-items:center;gap:10px;flex-wrap:wrap;">
        <button type="button" id="m02-btn-save-wip" style="padding:8px 14px;font-size:13px;font-weight:700;background:#fff;color:#0f172a;border:1px solid #94a3b8;border-radius:7px;cursor:pointer;">💾 Save WIP</button>
        <span id="m02-approve-status" style="display:none;padding:6px 12px;border-radius:6px;border:1px solid transparent;font-size:12px;font-weight:600;max-width:520px;"></span>
      </div>
      <div style="display:flex;align-items:center;gap:10px;flex-wrap:wrap;">
        <button type="button" id="m02-btn-submit-review" style="padding:9px 16px;font-size:13px;font-weight:700;background:#0284c7;color:#fff;border:none;border-radius:7px;cursor:pointer;">1. Submit for Approval</button>
        <button type="button" id="m02-btn-approve-publish" disabled style="padding:9px 18px;font-size:13px;font-weight:700;background:#94a3b8;color:#fff;border:none;border-radius:7px;cursor:not-allowed;">2. Approve &amp; Publish</button>
      </div>
    `;
    noteEl.parentElement.insertAdjacentElement('afterend', footer);

    $('po-number')?.addEventListener('input', pollDocumentContext);
    $('style-code')?.addEventListener('input', pollDocumentContext);
    $('mode-po')?.addEventListener('change', pollDocumentContext);
    $('po-source')?.addEventListener('change', pollDocumentContext);
    $('bom-source')?.addEventListener('change', pollDocumentContext);

    $('m02-btn-save-wip')?.addEventListener('click', saveDurableWIP);
    $('m02-btn-submit-review')?.addEventListener('click', submitForApproval);
    $('m02-btn-approve-publish')?.addEventListener('click', publishVerifiedOrder);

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

  function collectSKUsFromWorksheet() {
    const tbody = $('sku-rows');
    if (!tbody) return [];
    const byKey = new Map();
    for (const tr of Array.from(tbody.querySelectorAll('tr'))) {
      const r = {};
      for (const node of tr.querySelectorAll('[data-field]')) {
        r[node.dataset.field] = typeof node.value === 'string' ? node.value.trim() : node.value;
      }
      const color = String(r.color_code ?? r.color ?? tr.querySelector('td:nth-child(1) input')?.value ?? '').trim() || 'DEFAULT';
      const size = String(r.size_code ?? r.size ?? tr.querySelector('td:nth-child(2) input')?.value ?? '').trim() || 'OS';
      const qtyRaw = r.quantity ?? r.ordered_qty ?? r.pieces ?? tr.querySelector('td:nth-child(3) input')?.value ?? '0';
      const qty = parseInt(String(qtyRaw).replace(/,/g, ''), 10) || 0;
      if (qty <= 0) continue;
      const upc = String(r.upc ?? r.gtin ?? tr.querySelector('td:nth-child(4) input')?.value ?? '').trim();
      const dim = String(r.dim_code ?? r.inseam ?? '').trim();
      const pp = String(r.prepack_code ?? tr.dataset.packRatio ?? '').trim();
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
      const sku = String(r.material_sku || tr.querySelector('td:nth-child(1) input')?.value || '').trim();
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

  function buildVerifiedPayload() {
    const styleCode = ($('style-code')?.value || '').trim();
    const poNum = ($('po-number')?.value || '').trim() || (isTechPackOnlyMode() && styleCode ? `INQ-${styleCode}` : '');
    if (!poNum || !styleCode) {
      showInlineStatus('Enter both PO/Inquiry Number and Style Code first.', 'err');
      return null;
    }
    const skus = collectSKUsFromWorksheet();
    if (!skus.length && !isTechPackOnlyMode()) {
      showInlineStatus('Add or verify at least one Color/Size/Qty row in Step 3 first.', 'err');
      return null;
    }
    const totalQty = skus.reduce((a, s) => a + s.ordered_qty, 0);
    const existing = findExistingLiveIntake(poNum, styleCode);
    const ext = { review_note: ($('review-note')?.value || '').trim() };
    document.querySelectorAll('#m02-custom-fields-wrap input[data-ext-key]').forEach((el) => {
      ext[el.getAttribute('data-ext-key')] = el.value.trim();
    });
    const bom = collectBOMFromWorksheet();
    return {
      intake_id: existing ? existing.intake_id : '',
      staging_draft_id: state.submittedDraft ? state.submittedDraft.id : '',
      po_number: poNum,
      style_code: styleCode,
      ordered_qty: totalQty || 1,
      header: { buyer_org: '', currency: 'USD', ext_attributes: ext },
      skus: skus.length ? skus : [{ line_no: 1, color_code: 'SAMPLE', size_code: 'OS', ordered_qty: 1 }],
      bom
    };
  }

  async function saveDurableWIP() {
    const payload = buildVerifiedPayload();
    if (!payload) return;
    try {
      await apiJSON('/api/v1/po-staging', {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ status: 'IN_REVIEW', payload })
      });
      const floatSave = $('floating-wip-bar')?.querySelector('button');
      if (floatSave) floatSave.click();
      showInlineStatus(`✓ WIP saved (${payload.po_number} · ${payload.bom.length} BOM). Safe to close and resume anytime.`, 'ok');
    } catch (err) {
      showInlineStatus(`Could not save WIP: ${err.message}`, 'err');
    }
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
      showInlineStatus(`✓ Step 1 Submitted (${packageLabel()} ${payload.po_number} · ${payload.ordered_qty.toLocaleString()} pcs · ${payload.skus.length} SKUs · ${payload.bom.length} BOM). Click Step 2 to Approve.`, 'ok');
    } catch (err) {
      showInlineStatus(err.message, 'err');
    }
  }

  async function publishVerifiedOrder() {
    if (!state.submittedDraft || !state.submittedDraft.id) {
      return showInlineStatus('Click Step 1 (Submit for Approval) first before approving.', 'warn');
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
      showInlineStatus(`✓ Published ${packageLabel()} ${payload.po_number} (${payload.style_code} · ${payload.ordered_qty.toLocaleString()} pcs · ${payload.skus.length} SKUs · ${payload.bom.length} BOM) to Factory.`, 'ok');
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
      syncGateButtons();
      checkSubmittedSnapshot();
    } catch (_) {}
  }

  document.addEventListener('DOMContentLoaded', () => {
    if (!$('buyer-title')) return;
    injectUnifiedFooter();
    refreshRegistries();
    autoSelectFromModule09();
    setInterval(pollDocumentContext, 400);
  });
})();
