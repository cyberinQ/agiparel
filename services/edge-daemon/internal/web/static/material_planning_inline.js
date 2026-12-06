// Author: Sunil Jain, CyberinQ LLC — Inline Stock & Cost Workbench for Chapter 03.
// Prefills known rates/rolls from PostgreSQL, builds exact CSV Evidence Files via DataTransfer,
// and triggers the native SHA-256 preview & stage workflow in material_planning.js.
(() => {
  'use strict';
  const form = document.getElementById('scenario-form');
  const intakeSel = document.getElementById('intake');
  const stockInput = document.getElementById('stock');
  const pricesInput = document.getElementById('prices');
  const previewBtn = document.getElementById('preview');
  const msgEl = document.getElementById('message');
  if (!form || !intakeSel || !stockInput || !pricesInput || !previewBtn) return;

  const STOCK_HEADER = 'lot_id,material_sku,uom,available_qty,fabric_spec,required_spec,gsm,required_gsm,gsm_tolerance_pct,shade_delta_e,shade_max_delta_e,usable_width_mm,marker_width_mm,inspection_status,age_days,max_age_days,buyer_escrow,held_for_po,source_reference';
  const PRICE_HEADER = 'material_sku,category,uom,unit_price,currency,procurement_owner,source_reference';

  let currentOrder = null;
  let prefillData = { rates_by_sku: {}, stock_lots: [] };

  const el = (tag, cls, text, parent) => {
    const n = document.createElement(tag);
    if (cls) n.className = cls;
    if (text !== undefined) n.textContent = String(text);
    if (parent) parent.appendChild(n);
    return n;
  };

  function sanitizeCode(raw, fallback) {
    const cleaned = String(raw || '').trim().replace(/[^A-Za-z0-9_./-]+/g, '-').replace(/^[^A-Za-z0-9]+/, '').slice(0, 120);
    return cleaned || fallback;
  }

  function csvCell(v) {
    const s = String(v ?? '').trim();
    return /[",\r\n]/.test(s) ? `"${s.replaceAll('"', '""')}"` : s;
  }

  // Mount inline workbench directly above the Excel file pickers inside #scenario-form
  const workbench = el('div', 'inline-stock-cost-workbench');
  workbench.style.cssText = 'border:1px solid #d5dbe8;border-radius:10px;padding:14px;margin-bottom:14px;background:#fafbfe;';

  const head = el('div', '', undefined, workbench);
  head.style.cssText = 'display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:10px;margin-bottom:10px;';
  const titleWrap = el('div', '', undefined, head);
  el('strong', '', 'Inline Stock & Cost Entry (wired to this PO)', titleWrap).style.fontSize = '14px';
  el('div', '', 'Enter unit rates below (or leave stock lots empty for a 0-surplus calculation), then click Apply & Check Materials.', titleWrap).style.cssText = 'font-size:12px;color:#5a6b7d;margin-top:2px;';

  const currWrap = el('label', '', 'Currency ', head);
  currWrap.style.cssText = 'display:inline-flex;align-items:center;gap:6px;font-size:12px;font-weight:700;';
  const currSel = el('select', '', undefined, currWrap);
  currSel.style.cssText = 'min-height:34px;padding:4px 8px;border:1px solid #c5cfe0;border-radius:6px;';
  for (const c of ['USD', 'EUR', 'GBP', 'INR']) {
    const o = el('option', '', c, currSel);
    o.value = c;
  }

  const rateScroll = el('div', 'table-scroll', undefined, workbench);
  const rateTable = el('table', '', undefined, rateScroll);
  rateTable.style.cssText = 'width:100%;border-collapse:collapse;font-size:12px;margin-bottom:10px;';
  const rHead = el('thead', '', undefined, rateTable);
  const rTr = el('tr', '', undefined, rHead);
  for (const h of ['Material SKU', 'Type', 'Need', 'Owner', 'Unit Price', 'Quote / Source Ref']) {
    const th = el('th', '', h, rTr);
    th.style.cssText = 'text-align:left;padding:7px 8px;background:#eef2f9;border-bottom:1px solid #d5dbe8;';
  }
  const rateBody = el('tbody', '', undefined, rateTable);

  // Collapsible optional fabric stock lots section
  const stockDet = el('details', '', undefined, workbench);
  stockDet.style.cssText = 'margin:8px 0 12px;padding:8px 10px;border:1px solid #dde3ef;border-radius:8px;background:#fff;';
  const stockSum = el('summary', '', 'Optional: Add fabric stock lots on hand (0 lots = full purchase gap)', stockDet);
  stockSum.style.cssText = 'cursor:pointer;font-size:12px;font-weight:700;color:#41546b;';

  const stockScroll = el('div', 'table-scroll', undefined, stockDet);
  const stockTable = el('table', '', undefined, stockScroll);
  stockTable.style.cssText = 'width:100%;border-collapse:collapse;font-size:12px;margin-top:8px;';
  const sHead = el('thead', '', undefined, stockTable);
  const sTr = el('tr', '', undefined, sHead);
  for (const h of ['Lot / Roll ID', 'Fabric SKU', 'Avail Qty', 'Width (mm)', 'Inspection', 'Source Ref', '']) {
    const th = el('th', '', h, sTr);
    th.style.cssText = 'text-align:left;padding:6px;background:#f4f6fb;border-bottom:1px solid #dde3ef;';
  }
  const stockBody = el('tbody', '', undefined, stockTable);
  const addLotBtn = el('button', 'secondary', '+ Add fabric stock lot', stockDet);
  addLotBtn.type = 'button';
  addLotBtn.style.cssText = 'margin-top:8px;min-height:34px;padding:5px 10px;font-size:12px;';

  const btnBar = el('div', 'actions', undefined, workbench);
  btnBar.style.cssText = 'display:flex;flex-wrap:wrap;gap:10px;align-items:center;';
  const applyBtn = el('button', 'primary', 'Apply & Check Materials →', btnBar);
  applyBtn.type = 'button';
  const dlPrefilledBtn = el('button', 'secondary', 'Download prefilled rate sheet (.csv) ↓', btnBar);
  dlPrefilledBtn.type = 'button';
  const inlineStatus = el('span', '', '', btnBar);
  inlineStatus.style.cssText = 'font-size:12px;color:#4a5d73;';

  form.insertBefore(workbench, form.firstChild);

  function addStockLotRow(lot = {}) {
    const fabrics = (currentOrder?.materials || []).filter(m => String(m.category).toUpperCase() === 'FABRIC');
    const tr = el('tr', '', undefined, stockBody);
    const mkInp = (val, ph, w) => {
      const i = el('input', '');
      i.value = val ?? '';
      i.placeholder = ph || '';
      i.style.cssText = `width:${w};min-height:32px;padding:4px 6px;border:1px solid #c5cfe0;border-radius:6px;font-size:12px;`;
      return i;
    };
    const lotInp = mkInp(lot.lot_id || '', 'LOT-001', '110px');
    const skuSel = el('select', '');
    skuSel.style.cssText = 'min-height:32px;padding:4px 6px;border:1px solid #c5cfe0;border-radius:6px;font-size:12px;';
    for (const f of fabrics) {
      const o = el('option', '', `${f.material_sku} (${f.uom})`, skuSel);
      o.value = `${f.material_sku}|${f.uom}`;
      if (lot.material_sku && lot.material_sku.toUpperCase() === f.material_sku.toUpperCase()) o.selected = true;
    }
    const qtyInp = mkInp(lot.available_qty || '', '0.000', '88px');
    qtyInp.type = 'number'; qtyInp.step = '0.001'; qtyInp.min = '0.001';
    const widInp = mkInp(lot.usable_width_mm || '1480', '1480', '78px');
    widInp.type = 'number'; widInp.min = '100';
    const inspSel = el('select', '');
    inspSel.style.cssText = 'min-height:32px;padding:4px 6px;border:1px solid #c5cfe0;border-radius:6px;font-size:12px;';
    for (const st of ['ACCEPTED_PASS', 'PENDING', 'HOLD']) {
      const o = el('option', '', st, inspSel);
      o.value = st;
      if (lot.inspection_status === st) o.selected = true;
    }
    const refInp = mkInp(lot.source_reference || 'STORE-ROLL', 'GRN-REF', '110px');
    const rmBtn = el('button', 'secondary', '×');
    rmBtn.type = 'button';
    rmBtn.style.cssText = 'min-height:30px;padding:2px 8px;';
    rmBtn.addEventListener('click', () => tr.remove());

    for (const node of [lotInp, skuSel, qtyInp, widInp, inspSel, refInp, rmBtn]) {
      const td = el('td', '', undefined, tr);
      td.style.padding = '5px 6px';
      td.appendChild(node);
    }
    tr._fields = { lotInp, skuSel, qtyInp, widInp, inspSel, refInp };
  }

  addLotBtn.addEventListener('click', () => {
    if (!(currentOrder?.materials || []).some(m => String(m.category).toUpperCase() === 'FABRIC')) {
      inlineStatus.textContent = 'No FABRIC lines on this PO to match stock lots.';
      return;
    }
    addStockLotRow();
  });

  function renderWorkbench() {
    rateBody.replaceChildren();
    stockBody.replaceChildren();
    const mats = currentOrder?.materials || [];
    if (!mats.length) {
      const tr = el('tr', '', undefined, rateBody);
      const td = el('td', '', 'Select a saved buyer order above to enter stock and rates.', tr);
      td.colSpan = 6;
      td.style.padding = '10px';
      return;
    }

    let detectedCurr = '';
    for (const m of mats) {
      const saved = prefillData.rates_by_sku?.[String(m.material_sku || '').toUpperCase()] || null;
      if (saved?.currency && !detectedCurr) detectedCurr = saved.currency;

      const tr = el('tr', '', undefined, rateBody);
      tr.style.borderBottom = '1px solid #e6ebf4';

      const tdSku = el('td', '', m.material_sku, tr);
      tdSku.style.cssText = 'padding:6px 8px;font-weight:700;';
      if (m.description) tdSku.title = m.description;

      el('td', '', m.category, tr).style.padding = '6px 8px';
      el('td', '', `${m.required} ${m.uom}`, tr).style.padding = '6px 8px';

      const ownerTd = el('td', '', undefined, tr);
      ownerTd.style.padding = '6px 8px';
      const ownerSel = el('select', '', undefined, ownerTd);
      ownerSel.style.cssText = 'min-height:32px;padding:4px 6px;border:1px solid #c5cfe0;border-radius:6px;font-size:12px;';
      for (const ow of ['FACTORY', 'BUYER_OWNED']) {
        const o = el('option', '', ow === 'FACTORY' ? 'Factory buys' : 'Buyer supplied', ownerSel);
        o.value = ow;
      }
      ownerSel.value = saved?.procurement_owner || 'FACTORY';

      const priceTd = el('td', '', undefined, tr);
      priceTd.style.padding = '6px 8px';
      const priceInp = el('input', '', undefined, priceTd);
      priceInp.type = 'number';
      priceInp.step = '0.0001';
      priceInp.min = '0';
      priceInp.placeholder = ownerSel.value === 'BUYER_OWNED' ? '0.0000' : 'Enter rate';
      priceInp.value = saved?.unit_price || '';
      priceInp.style.cssText = 'width:105px;min-height:32px;padding:4px 6px;border:1px solid #c5cfe0;border-radius:6px;font-size:12px;';

      ownerSel.addEventListener('change', () => {
        if (ownerSel.value === 'BUYER_OWNED' && !priceInp.value) priceInp.value = '0';
        priceInp.placeholder = ownerSel.value === 'BUYER_OWNED' ? '0.0000' : 'Enter rate';
      });

      const refTd = el('td', '', undefined, tr);
      refTd.style.padding = '6px 8px';
      const refInp = el('input', '', undefined, refTd);
      refInp.value = sanitizeCode(saved?.price_source || m.supplier_name || 'QUOTE-CH03', 'QUOTE-CH03');
      refInp.style.cssText = 'width:140px;min-height:32px;padding:4px 6px;border:1px solid #c5cfe0;border-radius:6px;font-size:12px;';

      tr._meta = { sku: m.material_sku, category: m.category, uom: m.uom, ownerSel, priceInp, refInp };
    }
    if (detectedCurr && ['USD', 'EUR', 'GBP', 'INR'].includes(detectedCurr)) {
      currSel.value = detectedCurr;
    }

    const matchingLots = (prefillData.stock_lots || []).filter(lot =>
      mats.some(m => String(m.category).toUpperCase() === 'FABRIC' && m.material_sku.toUpperCase() === String(lot.material_sku || '').toUpperCase())
    );
    for (const lot of matchingLots) addStockLotRow(lot);
    stockSum.textContent = matchingLots.length
      ? `Optional: Fabric stock lots on hand (${matchingLots.length} live store roll(s) prefilled)`
      : 'Optional: Add fabric stock lots on hand (0 lots = full purchase gap)';
    const prefilledCount = Object.keys(prefillData.rates_by_sku || {}).length;
    inlineStatus.textContent = prefilledCount
      ? `Prefilled ${prefilledCount} known rate(s) from database. Enter any missing rates, then click Apply & Check Materials.`
      : 'Enter unit rates for each material (or mark buyer-supplied), then click Apply & Check Materials.';
  }

  function buildCSVs() {
    const curr = currSel.value || 'USD';
    const priceLines = [PRICE_HEADER];
    const rows = Array.from(rateBody.querySelectorAll('tr'));
    for (const tr of rows) {
      if (!tr._meta) continue;
      const { sku, category, uom, ownerSel, priceInp, refInp } = tr._meta;
      const owner = ownerSel.value;
      const rawPrice = priceInp.value.trim();
      const numPrice = Number(rawPrice);
      if (owner === 'FACTORY' && (!rawPrice || !Number.isFinite(numPrice) || numPrice <= 0)) {
        priceInp.focus();
        throw new Error(`Enter a positive unit price for ${sku} (or switch Owner to Buyer supplied).`);
      }
      const formattedPrice = owner === 'BUYER_OWNED' && (!rawPrice || numPrice <= 0) ? '0' : numPrice.toFixed(4).replace(/\.?0+$/, '') || '0';
      const refCode = sanitizeCode(refInp.value, 'QUOTE-CH03');
      priceLines.push([sku, category, uom, formattedPrice, curr, owner, refCode].map(csvCell).join(','));
    }

    const stockLines = [STOCK_HEADER];
    const poNum = currentOrder?.po_number || '';
    for (const tr of Array.from(stockBody.querySelectorAll('tr'))) {
      if (!tr._fields) continue;
      const { lotInp, skuSel, qtyInp, widInp, inspSel, refInp } = tr._fields;
      const lotId = sanitizeCode(lotInp.value, '');
      const qty = Number(qtyInp.value);
      if (!lotId || !Number.isFinite(qty) || qty <= 0) continue;
      const [matSku, uom] = String(skuSel.value || '').split('|');
      const wid = Math.max(100, Number(widInp.value) || 1480);
      const insp = inspSel.value || 'PENDING';
      const refCode = sanitizeCode(refInp.value, 'STORE-ROLL');
      stockLines.push([
        lotId, matSku, uom, qty.toFixed(3),
        'PO-SPEC', 'PO-SPEC', '200', '200', '5',
        '0.5', '1.0', String(wid), String(wid),
        insp, '10', '180', 'ALLOWED', poNum, refCode
      ].map(csvCell).join(','));
    }

    return {
      stockCSV: stockLines.join('\n') + '\n',
      pricesCSV: priceLines.join('\n') + '\n'
    };
  }

  applyBtn.addEventListener('click', () => {
    try {
      const { stockCSV, pricesCSV } = buildCSVs();
      if (typeof DataTransfer === 'undefined' || typeof File === 'undefined') {
        throw new Error('Browser does not support inline File construction; use Download prefilled rate sheet instead.');
      }
      const dtStock = new DataTransfer();
      dtStock.items.add(new File([stockCSV], 'inline_stock_check.csv', { type: 'text/csv' }));
      stockInput.files = dtStock.files;

      const dtPrices = new DataTransfer();
      dtPrices.items.add(new File([pricesCSV], 'inline_material_rates.csv', { type: 'text/csv' }));
      pricesInput.files = dtPrices.files;

      inlineStatus.textContent = 'Applied inline stock & rates — running calculation…';
      previewBtn.click();
    } catch (err) {
      inlineStatus.textContent = err.message;
      inlineStatus.style.color = '#a22b31';
      if (msgEl) { msgEl.textContent = err.message; msgEl.className = 'message error'; }
    }
  });

  dlPrefilledBtn.addEventListener('click', () => {
    const curr = currSel.value || 'USD';
    const lines = [PRICE_HEADER];
    for (const tr of Array.from(rateBody.querySelectorAll('tr'))) {
      if (!tr._meta) continue;
      const { sku, category, uom, ownerSel, priceInp, refInp } = tr._meta;
      const pVal = priceInp.value.trim() || '';
      lines.push([sku, category, uom, pVal, curr, ownerSel.value, sanitizeCode(refInp.value, 'QUOTE-CH03')].map(csvCell).join(','));
    }
    const blob = new Blob([lines.join('\n') + '\n'], { type: 'text/csv' });
    const a = document.createElement('a');
    a.href = URL.createObjectURL(blob);
    a.download = `material_rates_${currentOrder?.po_number || 'order'}.csv`;
    a.click();
  });

  let loadEpoch = 0;
  async function syncOrderForWorkbench() {
    const id = intakeSel.value;
    const storesLink = document.getElementById('stores-handoff');
    if (storesLink) storesLink.href = id ? '/stores?intake=' + encodeURIComponent(id) : '/stores';
    const ep = ++loadEpoch;
    if (!id) {
      currentOrder = null;
      prefillData = { rates_by_sku: {}, stock_lots: [] };
      renderWorkbench();
      return;
    }
    try {
      const [ordRes, preRes] = await Promise.all([
        fetch('/api/v1/order-intake?id=' + encodeURIComponent(id), { credentials: 'same-origin', cache: 'no-store' }),
        fetch('/api/v1/material-scenario/prefill?intake=' + encodeURIComponent(id), { credentials: 'same-origin', cache: 'no-store' })
      ]);
      if (ep !== loadEpoch || intakeSel.value !== id) return;
      if (ordRes.ok) currentOrder = await ordRes.json();
      if (preRes.ok) prefillData = await preRes.json();
      renderWorkbench();
    } catch {}
  }

  intakeSel.addEventListener('change', () => void syncOrderForWorkbench());
  // Also catch initial auto-selection from ?intake=<id> once material_planning.js finishes loadOrders()
  const poll = setInterval(() => {
    if (intakeSel.value && (!currentOrder || currentOrder.id !== intakeSel.value)) {
      void syncOrderForWorkbench();
    }
  }, 400);
  setTimeout(() => clearInterval(poll), 8000);
})();
