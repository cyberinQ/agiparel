// Author: Sunil Jain, CyberinQ LLC — Chapter 03 -> Chapter 04 (?intake) handoff and PO fabric-SKU prefill.
(() => {
  'use strict';
  const pickOrder = document.getElementById('pick-order');
  const passportForm = document.getElementById('passport-form');
  if (!pickOrder || !passportForm) return;

  const skuInput = passportForm.querySelector('input[name="material_sku"]');
  const rsPoInput = document.getElementById('rs-po');

  let skuList = document.getElementById('ag-store-fabric-skus');
  if (!skuList && skuInput) {
    skuList = document.createElement('datalist');
    skuList.id = 'ag-store-fabric-skus';
    passportForm.appendChild(skuList);
    skuInput.setAttribute('list', 'ag-store-fabric-skus');
  }

  let poBanner = document.getElementById('store-po-fabric-banner');
  if (!poBanner) {
    poBanner = document.createElement('div');
    poBanner.id = 'store-po-fabric-banner';
    poBanner.style.cssText = 'display:none;margin:0 0 12px;padding:10px 12px;border:1px solid #cbd5e1;border-radius:8px;background:#f8fafc;font-size:12px;color:#1e293b;line-height:1.5;';
    passportForm.parentNode.insertBefore(poBanner, passportForm);
  }

  let loadedId = '';
  async function syncSelectedOrder(intakeId) {
    if (!intakeId || intakeId === loadedId) return;
    loadedId = intakeId;
    try {
      const res = await fetch('/api/v1/order-intake?id=' + encodeURIComponent(intakeId), {
        credentials: 'same-origin',
        cache: 'no-store'
      });
      if (!res.ok) return;
      const order = await res.json();
      const fabrics = (order.materials || []).filter(m => String(m.category || '').toUpperCase() === 'FABRIC');

      if (skuList) {
        skuList.replaceChildren();
        for (const f of fabrics) {
          const opt = document.createElement('option');
          opt.value = f.material_sku;
          opt.label = `${f.material_sku} · Need ${f.required} ${f.uom}`;
          skuList.appendChild(opt);
        }
      }
      if (skuInput && !skuInput.value.trim() && fabrics.length) {
        skuInput.value = fabrics[0].material_sku;
      }
      if (rsPoInput && (!rsPoInput.value.trim() || rsPoInput.value.trim() === order.po_number)) {
        rsPoInput.value = order.po_number || '';
      }

      if (fabrics.length) {
        const parts = fabrics.map(f => `${f.material_sku} (${f.required} ${f.uom})`).join(' · ');
        poBanner.textContent = `Active Order ${order.po_number} (${order.style_code} · ${Number(order.ordered_qty || 0).toLocaleString()} pcs) — Fabric BOM: ${parts}`;
        poBanner.style.display = 'block';
      }
    } catch {}
  }

  pickOrder.addEventListener('change', () => void syncSelectedOrder(pickOrder.value));

  const requested = typeof URLSearchParams !== 'undefined'
    ? new URLSearchParams(window.location.search).get('intake')
    : '';
  if (requested) {
    const poll = setInterval(() => {
      const hasOpt = Array.from(pickOrder.options || []).some(o => o.value === requested);
      if (hasOpt) {
        clearInterval(poll);
        if (pickOrder.value !== requested) {
          pickOrder.value = requested;
          pickOrder.dispatchEvent(new Event('change', { bubbles: true }));
        }
        void syncSelectedOrder(requested);
      }
    }, 250);
    setTimeout(() => clearInterval(poll), 8000);
  }
})();
