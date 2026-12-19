(function () {
  'use strict';

  const state = {
    approvedIntakes: [],
    registryFields: [],
    aliases: [],
    editMode: 'NEW',
    activeIntakeId: '',
    customValues: {}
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
      const err = new Error(data.error || `HTTP ${res.status}`);
      err.data = data;
      throw err;
    }
    return data;
  }

  function showToast(msg, kind) {
    const el = $('m02-hitl-msg');
    if (!el) return;
    el.textContent = msg;
    el.style.display = msg ? 'block' : 'none';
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
        showToast(`Loaded PO from Module 09 (${qp.get('source_filename') || docId}). Review, edit, and Approve & Publish when ready.`, 'ok');
        clearInterval(timer);
      } else if (inBOM) {
        bomSel.value = docId;
        bomSel.dispatchEvent(new Event('change', { bubbles: true }));
        showToast(`Loaded Tech Pack from Module 09 (${qp.get('source_filename') || docId}). Review, edit, and Approve & Publish when ready.`, 'ok');
        clearInterval(timer);
      } else if (tries > 25) {
        clearInterval(timer);
      }
    }, 250);
  }

  function injectAmendBar() {
    const choose = $('choose');
    if (!choose || $('m02-amend-bar')) return;
    const bar = document.createElement('div');
    bar.id = 'm02-amend-bar';
    bar.style.cssText = 'display:flex;flex-wrap:wrap;align-items:center;gap:10px;margin:10px 0 0;padding:8px 12px;background:#f8fafc;border:1px solid #cbd5e1;border-radius:8px;font-size:12px;';
    bar.innerHTML = `
      <strong style="color:#0f172a;">Lifecycle:</strong>
      <select id="m02-mode-sel" style="padding:4px 8px;border:1px solid #059669;border-radius:5px;background:#ecfdf5;color:#065f46;font-weight:700;">
        <option value="NEW">New PO / Tech Pack (v1)</option>
        <option value="PARTIAL_AMENDMENT">Partial Amendment (Patch Live Order)</option>
        <option value="FULL_REPLACEMENT">Full Replacement (Supersede Live Order)</option>
      </select>
      <select id="m02-live-order-sel" style="padding:4px 8px;border:1px solid #94a3b8;border-radius:5px;min-width:230px;">
        <option value="">Load Live Order to Amend / Replace…</option>
      </select>
      <span id="m02-hitl-msg" style="display:none;padding:4px 10px;border-radius:5px;border:1px solid transparent;font-weight:600;"></span>
    `;
    choose.appendChild(bar);

    $('m02-mode-sel')?.addEventListener('change', (e) => { state.editMode = e.target.value; });
    $('m02-live-order-sel')?.addEventListener('change', async (e) => {
      const id = e.target.value;
      if (!id) { state.activeIntakeId = ''; return; }
      try {
        const data = await apiJSON(`/api/v1/po-staging/approved?intake_id=${encodeURIComponent(id)}`);
        if (!data.payload) return;
        state.activeIntakeId = id;
        state.editMode = 'PARTIAL_AMENDMENT';
        if ($('m02-mode-sel')) $('m02-mode-sel').value = 'PARTIAL_AMENDMENT';
        if ($('review')) $('review').hidden = false;
        if ($('po-number')) $('po-number').value = data.payload.po_number || '';
        if ($('style-code')) $('style-code').value = data.payload.style_code || '';
        state.customValues = (data.payload.header && data.payload.header.ext_attributes) || {};
        renderCustomFields();
        showToast(`Loaded live order ${data.payload.po_number} (${data.payload.style_code}) for amendment. Edit only what changed, then Approve & Publish.`, 'ok');
      } catch (err) {
        showToast(`Could not load live order: ${err.message}`, 'err');
      }
    });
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
      <div style="display:flex;justify-content:flex-end;gap:10px;align-items:center;">
        <button type="button" id="m02-btn-approve-publish" style="padding:9px 18px;font-size:13px;font-weight:700;background:#059669;color:#fff;border:none;border-radius:7px;cursor:pointer;">✓ Approve &amp; Publish to Factory (Live)</button>
      </div>
    `;
    noteEl.parentElement.parentElement.insertBefore(wrap, noteEl.parentElement);

    $('m02-nf-btn')?.addEventListener('click', async () => {
      const key = ($('m02-nf-key')?.value || '').trim().toLowerCase().replace(/[^a-z0-9_]/g, '_');
      const name = ($('m02-nf-name')?.value || '').trim();
      if (!key || !name) return showToast('Enter both field_key and Display Name.', 'warn');
      try {
        await apiJSON('/api/v1/po-field-registry', {
          method: 'POST', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ field_key: key, display_name: name, domain: 'HEADER', data_type: 'TEXT' })
        });
        $('m02-nf-key').value = ''; $('m02-nf-name').value = '';
        showToast(`Global field "${name}" registered for this and all future orders.`, 'ok');
        await refreshRegistries();
      } catch (err) { showToast(err.message, 'err'); }
    });

    $('m02-al-btn')?.addEventListener('click', async () => {
      const col = ($('m02-al-col')?.value || '').trim();
      const can = ($('m02-al-can')?.value || '').trim();
      if (!col || !can) return showToast('Enter both Buyer Label and Canonical Field.', 'warn');
      try {
        await apiJSON('/api/v1/term-aliases', {
          method: 'POST', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ scope_org: '*', canonical_field: can, colloquial_label: col })
        });
        $('m02-al-col').value = ''; $('m02-al-can').value = '';
        showToast(`Learned alias "${col}" -> ${can} for all future uploads.`, 'ok');
        await refreshRegistries();
      } catch (err) { showToast(err.message, 'err'); }
    });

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

  function collectSKUsFromWorksheet() {
    const rows = Array.from(document.querySelectorAll('#sku-rows tr, table tbody tr'));
    const skus = [];
    for (const tr of rows) {
      const inputs = tr.querySelectorAll('input');
      if (inputs.length < 3) continue;
      const qtyInp = tr.querySelector('input[type="number"]');
      if (!qtyInp) continue;
      const qty = parseInt(qtyInp.value || '0', 10) || 0;
      if (qty <= 0) continue;
      const textInps = Array.from(tr.querySelectorAll('input:not([type="number"])'));
      const color = (textInps[0]?.value || '').trim();
      const size = (textInps[1]?.value || '').trim();
      const upc = (textInps[2]?.value || '').trim();
      if (!color && !size) continue;
      skus.push({ line_no: skus.length + 1, color_code: color || 'DEFAULT', size_code: size || 'OS', upc, ordered_qty: qty });
    }
    return skus;
  }

  async function publishVerifiedOrder() {
    const poNum = ($('po-number')?.value || '').trim();
    const styleCode = ($('style-code')?.value || '').trim();
    if (!poNum || !styleCode) {
      return showToast('PO Number and Style Code are required before approving.', 'err');
    }
    const skus = collectSKUsFromWorksheet();
    if (!skus.length) {
      return showToast('Add or verify at least one Color/Size/Qty row before approving.', 'err');
    }
    const totalQty = skus.reduce((a, s) => a + s.ordered_qty, 0);
    const ext = {};
    document.querySelectorAll('#m02-custom-fields-wrap input[data-ext-key]').forEach((el) => {
      ext[el.getAttribute('data-ext-key')] = el.value.trim();
    });
    const payload = {
      intake_id: state.activeIntakeId,
      po_number: poNum,
      style_code: styleCode,
      ordered_qty: totalQty,
      header: { buyer_org: '', currency: 'USD', ext_attributes: ext },
      skus
    };
    try {
      const res = await apiJSON('/api/v1/po-staging/approve', {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload)
      });
      state.activeIntakeId = res.intake_id || state.activeIntakeId;
      showToast(`✓ APPROVED & PUBLISHED: ${poNum} (${styleCode}, ${totalQty} pcs) is now live across OB, Costing, Cutting & Stores.`, 'ok');
      await refreshRegistries();
    } catch (err) {
      const detail = err.data?.math_report?.errors ? ` — ${err.data.math_report.errors.join('; ')}` : '';
      showToast(`Approval blocked: ${err.message}${detail}`, 'err');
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
      const sel = $('m02-live-order-sel');
      if (sel) {
        sel.innerHTML = `<option value="">Load Live Order to Amend / Replace…</option>` +
          state.approvedIntakes.map((x) => `<option value="${esc(x.intake_id)}">${esc(x.po_number)} · ${esc(x.style_code)} (${esc(x.ordered_qty)} pcs · ${esc(x.status)})</option>`).join('');
      }
      if ($('m02-alias-count')) $('m02-alias-count').textContent = String(state.aliases.length);
      renderCustomFields();
    } catch (_) {}
  }

  document.addEventListener('DOMContentLoaded', () => {
    if (!$('buyer-title')) return;
    injectAmendBar();
    injectCornerCaseDrawerAndApprove();
    refreshRegistries();
    autoSelectFromModule09();
  });
})();
