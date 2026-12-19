(function () {
  'use strict';

  const MOUNT_ID = 'po-hitl-workbench-v72';

  const CORE_HEADER_FIELDS = [
    { key: 'buyer_org', label: 'Buyer / Customer Org', type: 'text' },
    { key: 'ex_factory_date', label: 'Ex-Factory Date', type: 'date' },
    { key: 'delivery_date', label: 'Delivery / MABD Date', type: 'date' },
    { key: 'cancel_date', label: 'Cancel Date', type: 'date' },
    { key: 'incoterms', label: 'Incoterms', type: 'text' },
    { key: 'currency', label: 'Currency', type: 'text' },
    { key: 'hts_code', label: 'HTS Code', type: 'text' },
    { key: 'unit_cost', label: 'Unit Cost', type: 'number' },
    { key: 'msrp', label: 'Retail / MSRP', type: 'number' },
    { key: 'shortage_tol_pct', label: 'Shortage Tol %', type: 'number' },
    { key: 'overage_tol_pct', label: 'Overage Tol %', type: 'number' },
    { key: 'late_penalty_pct_per_day', label: 'Late Penalty %/Day', type: 'number' },
    { key: 'fabric_content', label: 'Fabric Content / Spec', type: 'text' }
  ];

  const state = {
    drafts: [],
    approvedIntakes: [],
    activeDraftId: '',
    editMode: 'NEW',
    sourceDocId: '',
    registryFields: [],
    aliases: [],
    payload: emptyPayload()
  };

  function emptyPayload() {
    return {
      intake_id: '',
      po_number: '',
      style_code: '',
      ordered_qty: 0,
      header: {
        buyer_org: '',
        currency: 'USD',
        ext_attributes: {},
        source_labels: {}
      },
      parties: [],
      skus: [
        {
          line_no: 1,
          color_code: '',
          size_code: '',
          dim_code: '',
          prepack_code: '',
          upc: '',
          prepack_upc: '',
          pcs_per_carton: 0,
          cases_qty: 0,
          ordered_qty: 0,
          unit_price: 0
        }
      ],
      bom: [],
      requirements: [],
      new_fields: [],
      approved_by: '',
      staging_draft_id: ''
    };
  }

  function esc(v) {
    return String(v == null ? '' : v)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;');
  }

  function $(id) {
    return document.getElementById(id);
  }

  function setBanner(msg, kind) {
    const el = $('hitl-status-banner');
    if (!el) return;
    el.textContent = msg;
    el.style.display = msg ? 'block' : 'none';
    el.style.background = kind === 'err' ? '#fef2f2' : kind === 'warn' ? '#fffbeb' : '#ecfdf5';
    el.style.color = kind === 'err' ? '#991b1b' : kind === 'warn' ? '#92400e' : '#065f46';
    el.style.borderColor = kind === 'err' ? '#fecaca' : kind === 'warn' ? '#fde68a' : '#a7f3d0';
  }

  async function apiJSON(url, opts) {
    const res = await fetch(url, Object.assign({ credentials: 'same-origin', cache: 'no-store' }, opts || {}));
    const text = await res.text();
    let data = {};
    try { data = text ? JSON.parse(text) : {}; } catch (_) { data = { error: text }; }
    if (!res.ok) {
      const err = new Error(data.error || `HTTP ${res.status}`);
      err.data = data;
      throw err;
    }
    return data;
  }

  async function loadAll() {
    try {
      const [stRes, appRes, regRes, alRes] = await Promise.all([
        apiJSON('/api/v1/po-staging?status=IN_REVIEW'),
        apiJSON('/api/v1/po-staging/approved'),
        apiJSON('/api/v1/po-field-registry'),
        apiJSON('/api/v1/term-aliases')
      ]);
      state.drafts = Array.isArray(stRes.drafts) ? stRes.drafts : [];
      state.approvedIntakes = Array.isArray(appRes.intakes) ? appRes.intakes : [];
      state.registryFields = Array.isArray(regRes.fields) ? regRes.fields : [];
      state.aliases = Array.isArray(alRes.aliases) ? alRes.aliases : [];
      const qp = new URLSearchParams(window.location.search);
      if (qp.get('source_document_id') && !state.sourceDocId) {
        state.sourceDocId = qp.get('source_document_id');
        setBanner(`Loaded from Module 09 document: ${qp.get('source_filename') || state.sourceDocId}. Select an existing PO to Amend/Replace, or fill and Save/Approve as NEW.`, 'ok');
      }
      render();
    } catch (err) {
      setBanner(`Failed to load HITL workbench data: ${err.message}`, 'err');
    }
  }

  async function selectDraft(id) {
    if (!id) {
      state.activeDraftId = '';
      state.payload = emptyPayload();
      render();
      return;
    }
    try {
      const data = await apiJSON(`/api/v1/po-staging?id=${encodeURIComponent(id)}`);
      if (data.draft && data.draft.payload) {
        state.activeDraftId = data.draft.id;
        state.payload = Object.assign(emptyPayload(), data.draft.payload);
        state.payload.header = Object.assign(emptyPayload().header, state.payload.header || {});
        state.payload.header.ext_attributes = state.payload.header.ext_attributes || {};
        state.payload.header.source_labels = state.payload.header.source_labels || {};
        state.payload.staging_draft_id = data.draft.id;
        render();
        setBanner(`Loaded staged PO ${state.payload.po_number || id} (IN_REVIEW).`, 'ok');
      }
    } catch (err) {
      setBanner(`Could not load draft: ${err.message}`, 'err');
    }
  }

  async function loadApprovedForAmend(intakeId) {
    if (!intakeId) return;
    try {
      const data = await apiJSON(`/api/v1/po-staging/approved?intake_id=${encodeURIComponent(intakeId)}`);
      if (data.payload) {
        state.activeDraftId = '';
        state.editMode = 'PARTIAL_AMENDMENT';
        state.payload = Object.assign(emptyPayload(), data.payload);
        state.payload.header = Object.assign(emptyPayload().header, state.payload.header || {});
        state.payload.header.ext_attributes = state.payload.header.ext_attributes || {};
        state.payload.header.source_labels = state.payload.header.source_labels || {};
        render();
        setBanner(`Loaded live PO ${state.payload.po_number} (${intakeId}) for Partial Amendment / Full Replacement. Edit only what changed, then Approve & Publish.`, 'ok');
      }
    } catch (err) {
      setBanner(`Could not load live PO: ${err.message}`, 'err');
    }
  }

  function syncFormToState() {
    const p = state.payload;
    p.intake_id = ($('hitl-intake-id')?.value || '').trim();
    p.po_number = ($('hitl-po-number')?.value || '').trim();
    p.style_code = ($('hitl-style-code')?.value || '').trim();
    p.ordered_qty = parseInt($('hitl-ordered-qty')?.value || '0', 10) || 0;
    p.approved_by = ($('hitl-approved-by')?.value || '').trim();

    for (const f of CORE_HEADER_FIELDS) {
      const el = $(`hitl-hdr-${f.key}`);
      if (!el) continue;
      p.header[f.key] = f.type === 'number' ? (parseFloat(el.value) || 0) : el.value.trim();
    }

    for (const rf of state.registryFields) {
      const el = $(`hitl-ext-${rf.field_key}`);
      if (el) p.header.ext_attributes[rf.field_key] = el.value.trim();
    }

    const skuRows = Array.from(document.querySelectorAll('#hitl-sku-tbody tr'));
    p.skus = skuRows.map((tr, idx) => ({
      line_no: idx + 1,
      color_code: tr.querySelector('.sku-color')?.value.trim() || '',
      size_code: tr.querySelector('.sku-size')?.value.trim() || '',
      dim_code: tr.querySelector('.sku-dim')?.value.trim() || '',
      prepack_code: tr.querySelector('.sku-pp')?.value.trim() || '',
      upc: tr.querySelector('.sku-upc')?.value.trim() || '',
      prepack_upc: tr.querySelector('.sku-pp-upc')?.value.trim() || '',
      pcs_per_carton: parseInt(tr.querySelector('.sku-ppc')?.value || '0', 10) || 0,
      cases_qty: parseFloat(tr.querySelector('.sku-cases')?.value || '0') || 0,
      ordered_qty: parseInt(tr.querySelector('.sku-qty')?.value || '0', 10) || 0,
      unit_price: parseFloat(tr.querySelector('.sku-price')?.value || '0') || 0
    })).filter((s) => s.color_code || s.size_code || s.ordered_qty > 0);
  }

  async function saveDraft() {
    syncFormToState();
    try {
      const res = await apiJSON('/api/v1/po-staging', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          id: state.activeDraftId,
          updated_by: state.payload.approved_by || 'hitl_reviewer',
          payload: state.payload
        })
      });
      state.activeDraftId = res.id;
      state.payload.staging_draft_id = res.id;
      const mr = res.math_report || {};
      if (mr.valid) {
        setBanner(`Saved staging draft (${res.id}). Math check PASSED (SKU sum: ${mr.sku_qty_sum}).`, 'ok');
      } else {
        setBanner(`Saved staging draft (${res.id}) with math errors: ${(mr.errors || []).join('; ')}`, 'warn');
      }
      await loadAll();
    } catch (err) {
      setBanner(`Save draft failed: ${err.message}`, 'err');
    }
  }

  async function approveAndPublish() {
    syncFormToState();
    if (!state.payload.intake_id) {
      setBanner('Intake ID is required to publish to canonical factory tables.', 'err');
      return;
    }
    if (!state.payload.approved_by) {
      setBanner('Enter your name/ID in "Approved By" before publishing.', 'err');
      return;
    }
    try {
      const res = await apiJSON('/api/v1/po-staging/approve', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(state.payload)
      });
      setBanner(`APPROVED & PUBLISHED: Intake ${res.intake_id} is now live across all factory modules (digest: ${String(res.approval_digest || '').slice(0, 12)}).`, 'ok');
      state.activeDraftId = '';
      state.payload = emptyPayload();
      await loadAll();
    } catch (err) {
      const errs = err.data && err.data.math_report && err.data.math_report.errors
        ? ` — ${err.data.math_report.errors.join('; ')}`
        : '';
      setBanner(`Approve & Publish blocked: ${err.message}${errs}`, 'err');
    }
  }

  async function addCustomField() {
    const key = ($('hitl-new-field-key')?.value || '').trim().toLowerCase().replace(/[^a-z0-9_]/g, '_');
    const name = ($('hitl-new-field-name')?.value || '').trim();
    if (!key || !name) {
      setBanner('Provide both Field Key and Display Name.', 'warn');
      return;
    }
    try {
      await apiJSON('/api/v1/po-field-registry', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          field_key: key,
          display_name: name,
          domain: 'HEADER',
          data_type: 'TEXT',
          created_by: ($('hitl-approved-by')?.value || 'user').trim() || 'user'
        })
      });
      setBanner(`Registered global field "${name}" (${key}) for this and all future POs.`, 'ok');
      await loadAll();
    } catch (err) {
      setBanner(`Field registration failed: ${err.message}`, 'err');
    }
  }

  async function addTermAlias() {
    syncFormToState();
    const canon = ($('hitl-alias-canon')?.value || '').trim();
    const col = ($('hitl-alias-col')?.value || '').trim();
    if (!canon || !col) {
      setBanner('Provide both Canonical Field and Colloquial PO Label.', 'warn');
      return;
    }
    const scopeOrg = state.payload.header.buyer_org || '*';
    try {
      await apiJSON('/api/v1/term-aliases', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          scope_org: scopeOrg,
          canonical_field: canon,
          colloquial_label: col,
          verified_by: state.payload.approved_by || 'user'
        })
      });
      state.payload.header.source_labels[canon] = col;
      setBanner(`Mapped "${col}" -> ${canon} (scope: ${scopeOrg}) for all future POs.`, 'ok');
      await loadAll();
    } catch (err) {
      setBanner(`Alias save failed: ${err.message}`, 'err');
    }
  }

  function render() {
    const host = $(MOUNT_ID);
    if (!host) return;
    const p = state.payload;
    const skuSum = (p.skus || []).reduce((acc, s) => acc + (parseInt(s.ordered_qty, 10) || 0), 0);

    host.innerHTML = `
      <div style="margin:24px auto;max-width:1280px;background:#fff;border:1px solid #cbd5e1;border-radius:10px;padding:18px 20px;box-shadow:0 2px 8px rgba(15,23,42,.06);font-family:system-ui,-apple-system,sans-serif;">
        <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:10px;border-bottom:1px solid #e2e8f0;padding-bottom:12px;margin-bottom:14px;">
          <div>
            <h2 style="margin:0;font-size:17px;color:#0f172a;">PO Canonical Superset &amp; HITL Approval Workbench (v72)</h2>
            <p style="margin:2px 0 0;font-size:12px;color:#475569;">Review, override, append custom fields/aliases, verify math, and atomically publish to all factory modules.</p>
          </div>
          <div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap;">
            <select id="hitl-draft-select" style="padding:6px 10px;font-size:13px;border:1px solid #94a3b8;border-radius:6px;min-width:240px;">
              <option value="">-- New / Blank Staging PO --</option>
              ${state.drafts.map((d) => `<option value="${esc(d.id)}" ${d.id === state.activeDraftId ? 'selected' : ''}>${esc(d.po_number || '(no PO)')} · ${esc(d.style_code || '(no style)')} · ${esc(d.buyer_org || 'Generic')}</option>`).join('')}
            </select>
            <select id="hitl-amend-select" style="padding:6px 10px;font-size:13px;border:1px solid #0284c7;border-radius:6px;min-width:240px;">
              <option value="">-- Load Live PO to Amend / Replace --</option>
              ${state.approvedIntakes.map((x) => `<option value="${esc(x.intake_id)}">${esc(x.po_number)} · ${esc(x.style_code)} (${esc(x.ordered_qty)} pcs · ${esc(x.status)})</option>`).join('')}
            </select>
            <select id="hitl-mode-select" style="padding:6px 8px;font-size:12px;font-weight:700;border:1px solid #059669;border-radius:6px;background:#ecfdf5;color:#065f46;">
              <option value="NEW" ${state.editMode === 'NEW' ? 'selected' : ''}>Mode: New PO</option>
              <option value="PARTIAL_AMENDMENT" ${state.editMode === 'PARTIAL_AMENDMENT' ? 'selected' : ''}>Mode: Partial Amendment</option>
              <option value="FULL_REPLACEMENT" ${state.editMode === 'FULL_REPLACEMENT' ? 'selected' : ''}>Mode: Full PO Replacement</option>
            </select>
            <button type="button" id="hitl-btn-refresh" style="padding:6px 12px;font-size:12px;border:1px solid #94a3b8;border-radius:6px;background:#f8fafc;cursor:pointer;">Refresh Queue</button>
          </div>
        </div>

        <div id="hitl-status-banner" style="display:none;padding:8px 12px;border-radius:6px;border:1px solid transparent;font-size:13px;margin-bottom:12px;"></div>

        <div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(190px,1fr));gap:10px;margin-bottom:14px;">
          <label style="font-size:12px;font-weight:700;color:#1e293b;">Intake ID (Anchor) *<input id="hitl-intake-id" value="${esc(p.intake_id)}" placeholder="e.g. intake_..." style="width:100%;padding:6px;margin-top:3px;border:1px solid #cbd5e1;border-radius:5px;" /></label>
          <label style="font-size:12px;font-weight:700;color:#1e293b;">PO Number *<input id="hitl-po-number" value="${esc(p.po_number)}" placeholder="e.g. 02-BC-3853" style="width:100%;padding:6px;margin-top:3px;border:1px solid #cbd5e1;border-radius:5px;" /></label>
          <label style="font-size:12px;font-weight:700;color:#1e293b;">Style Code *<input id="hitl-style-code" value="${esc(p.style_code)}" placeholder="e.g. SWBS9064" style="width:100%;padding:6px;margin-top:3px;border:1px solid #cbd5e1;border-radius:5px;" /></label>
          <label style="font-size:12px;font-weight:700;color:#1e293b;">PO Total Qty *<input id="hitl-ordered-qty" type="number" value="${esc(p.ordered_qty)}" style="width:100%;padding:6px;margin-top:3px;border:1px solid #cbd5e1;border-radius:5px;" /></label>
          <label style="font-size:12px;font-weight:700;color:#1e293b;">Approved By *<input id="hitl-approved-by" value="${esc(p.approved_by)}" placeholder="Reviewer Name / ID" style="width:100%;padding:6px;margin-top:3px;border:1px solid #cbd5e1;border-radius:5px;" /></label>
        </div>

        <h3 style="margin:12px 0 6px;font-size:14px;color:#0f172a;">Canonical Commercial &amp; Logistics Header</h3>
        <div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(185px,1fr));gap:10px;margin-bottom:14px;">
          ${CORE_HEADER_FIELDS.map((f) => `
            <label style="font-size:11px;font-weight:700;color:#334155;">${esc(f.label)}
              <input id="hitl-hdr-${f.key}" type="${f.type}" step="any" value="${esc(p.header[f.key] ?? '')}" style="width:100%;padding:5px 6px;margin-top:2px;border:1px solid #cbd5e1;border-radius:5px;font-size:12px;" />
            </label>
          `).join('')}
          ${state.registryFields.map((rf) => `
            <label style="font-size:11px;font-weight:700;color:#0369a1;">${esc(rf.display_name)} <span style="font-weight:400;">(${esc(rf.field_key)})</span>
              <input id="hitl-ext-${esc(rf.field_key)}" type="text" value="${esc((p.header.ext_attributes || {})[rf.field_key] || '')}" style="width:100%;padding:5px 6px;margin-top:2px;border:1px solid #7dd3fc;border-radius:5px;font-size:12px;" />
            </label>
          `).join('')}
        </div>

        <div style="display:grid;grid-template-columns:1fr 1fr;gap:14px;margin-bottom:14px;background:#f8fafc;border:1px solid #e2e8f0;border-radius:8px;padding:10px 12px;">
          <div>
            <div style="font-size:12px;font-weight:700;color:#0f172a;margin-bottom:6px;">+ Register New Global PO Field (Persists for All Future POs)</div>
            <div style="display:flex;gap:6px;">
              <input id="hitl-new-field-key" placeholder="field_key (e.g. rfid_placement)" style="flex:1;padding:5px;font-size:12px;border:1px solid #cbd5e1;border-radius:4px;" />
              <input id="hitl-new-field-name" placeholder="Display Name" style="flex:1;padding:5px;font-size:12px;border:1px solid #cbd5e1;border-radius:4px;" />
              <button type="button" id="hitl-btn-add-field" style="padding:5px 10px;font-size:12px;background:#0284c7;color:#fff;border:none;border-radius:4px;cursor:pointer;">Add Field</button>
            </div>
          </div>
          <div>
            <div style="font-size:12px;font-weight:700;color:#0f172a;margin-bottom:6px;">+ Map Colloquial PO Term to Canonical Field (${state.aliases.length} learned)</div>
            <div style="display:flex;gap:6px;">
              <input id="hitl-alias-col" placeholder="Buyer PO Label (e.g. MABD / SO#)" style="flex:1;padding:5px;font-size:12px;border:1px solid #cbd5e1;border-radius:4px;" />
              <input id="hitl-alias-canon" placeholder="canonical_field (e.g. delivery_date)" style="flex:1;padding:5px;font-size:12px;border:1px solid #cbd5e1;border-radius:4px;" />
              <button type="button" id="hitl-btn-add-alias" style="padding:5px 10px;font-size:12px;background:#0f766e;color:#fff;border:none;border-radius:4px;cursor:pointer;">Map Alias</button>
            </div>
          </div>
        </div>

        <div style="display:flex;justify-content:space-between;align-items:center;margin:10px 0 6px;">
          <h3 style="margin:0;font-size:14px;color:#0f172a;">N-Dimensional SKU &amp; Packing Matrix (SKU Sum: ${skuSum} vs PO Qty: ${p.ordered_qty})</h3>
          <button type="button" id="hitl-btn-add-sku" style="padding:4px 10px;font-size:12px;border:1px solid #94a3b8;border-radius:5px;background:#f8fafc;cursor:pointer;">+ Add SKU Row</button>
        </div>
        <div style="overflow-x:auto;margin-bottom:14px;">
          <table style="width:100%;border-collapse:collapse;font-size:12px;">
            <thead>
              <tr style="background:#f1f5f9;text-align:left;">
                <th style="padding:6px;border:1px solid #cbd5e1;">Color</th>
                <th style="padding:6px;border:1px solid #cbd5e1;">Size</th>
                <th style="padding:6px;border:1px solid #cbd5e1;">Dim/Inseam</th>
                <th style="padding:6px;border:1px solid #cbd5e1;">Prepack</th>
                <th style="padding:6px;border:1px solid #cbd5e1;">Single UPC</th>
                <th style="padding:6px;border:1px solid #cbd5e1;">Prepack UPC</th>
                <th style="padding:6px;border:1px solid #cbd5e1;">Pcs/Ctn</th>
                <th style="padding:6px;border:1px solid #cbd5e1;">Cases</th>
                <th style="padding:6px;border:1px solid #cbd5e1;">Qty *</th>
                <th style="padding:6px;border:1px solid #cbd5e1;">Unit $</th>
              </tr>
            </thead>
            <tbody id="hitl-sku-tbody">
              ${(p.skus || []).map((s) => `
                <tr>
                  <td style="padding:3px;border:1px solid #e2e8f0;"><input class="sku-color" value="${esc(s.color_code)}" style="width:90px;padding:3px;" /></td>
                  <td style="padding:3px;border:1px solid #e2e8f0;"><input class="sku-size" value="${esc(s.size_code)}" style="width:55px;padding:3px;" /></td>
                  <td style="padding:3px;border:1px solid #e2e8f0;"><input class="sku-dim" value="${esc(s.dim_code)}" style="width:55px;padding:3px;" /></td>
                  <td style="padding:3px;border:1px solid #e2e8f0;"><input class="sku-pp" value="${esc(s.prepack_code)}" style="width:55px;padding:3px;" /></td>
                  <td style="padding:3px;border:1px solid #e2e8f0;"><input class="sku-upc" value="${esc(s.upc)}" style="width:110px;padding:3px;" /></td>
                  <td style="padding:3px;border:1px solid #e2e8f0;"><input class="sku-pp-upc" value="${esc(s.prepack_upc)}" style="width:110px;padding:3px;" /></td>
                  <td style="padding:3px;border:1px solid #e2e8f0;"><input class="sku-ppc" type="number" value="${esc(s.pcs_per_carton)}" style="width:60px;padding:3px;" /></td>
                  <td style="padding:3px;border:1px solid #e2e8f0;"><input class="sku-cases" type="number" step="0.5" value="${esc(s.cases_qty)}" style="width:65px;padding:3px;" /></td>
                  <td style="padding:3px;border:1px solid #e2e8f0;"><input class="sku-qty" type="number" value="${esc(s.ordered_qty)}" style="width:75px;padding:3px;font-weight:700;" /></td>
                  <td style="padding:3px;border:1px solid #e2e8f0;"><input class="sku-price" type="number" step="0.01" value="${esc(s.unit_price)}" style="width:65px;padding:3px;" /></td>
                </tr>
              `).join('')}
            </tbody>
          </table>
        </div>

        <div style="display:flex;justify-content:flex-end;gap:10px;border-top:1px solid #e2e8f0;padding-top:12px;">
          <button type="button" id="hitl-btn-save" style="padding:8px 16px;font-size:13px;font-weight:700;background:#334155;color:#fff;border:none;border-radius:6px;cursor:pointer;">Save Staging Draft (IN_REVIEW)</button>
          <button type="button" id="hitl-btn-approve" style="padding:8px 18px;font-size:13px;font-weight:700;background:#059669;color:#fff;border:none;border-radius:6px;cursor:pointer;">Approve &amp; Publish to Factory</button>
        </div>
      </div>
    `;

    $('hitl-draft-select')?.addEventListener('change', (e) => selectDraft(e.target.value));
    $('hitl-amend-select')?.addEventListener('change', (e) => loadApprovedForAmend(e.target.value));
    $('hitl-mode-select')?.addEventListener('change', (e) => { state.editMode = e.target.value; });
    $('hitl-btn-refresh')?.addEventListener('click', loadAll);
    $('hitl-btn-save')?.addEventListener('click', saveDraft);
    $('hitl-btn-approve')?.addEventListener('click', approveAndPublish);
    $('hitl-btn-add-field')?.addEventListener('click', addCustomField);
    $('hitl-btn-add-alias')?.addEventListener('click', addTermAlias);
    $('hitl-btn-add-sku')?.addEventListener('click', () => {
      syncFormToState();
      state.payload.skus.push({
        line_no: state.payload.skus.length + 1,
        color_code: '', size_code: '', dim_code: '', prepack_code: '',
        upc: '', prepack_upc: '', pcs_per_carton: 0, cases_qty: 0, ordered_qty: 0, unit_price: 0
      });
      render();
    });
  }

  document.addEventListener('DOMContentLoaded', () => {
    if ($(MOUNT_ID)) loadAll();
  });
})();
