// Author: Sunil Jain, CyberinQ LLC — Chapter 04 -> Chapter 05 (?intake) handoff and Fabric SKU prefill.
(() => {
  'use strict';

  function resolveTargetIntake() {
    if (typeof URLSearchParams !== 'undefined') {
      const q = new URLSearchParams(window.location.search).get('intake');
      if (q) return q;
    }
    if (typeof window !== 'undefined' && window.localStorage) {
      try {
        const last = JSON.parse(window.localStorage.getItem('agiparel:buyer-review:last-selection:v1') || 'null');
        if (last && last.intake_id) return last.intake_id;
      } catch {}
    }
    return '';
  }

  // A. /cutting (cutting_view.html)
  const cutOrder = document.getElementById('cut-order');
  const cutForm = document.getElementById('cut-form');
  if (cutOrder && cutForm) {
    const fabInput = cutForm.querySelector('input[name="fabric_sku"]');
    let fabList = document.getElementById('ag-cut-fabric-skus');
    if (!fabList && fabInput) {
      fabList = document.createElement('datalist');
      fabList.id = 'ag-cut-fabric-skus';
      cutForm.appendChild(fabList);
      fabInput.setAttribute('list', 'ag-cut-fabric-skus');
    }

    async function syncCutOrderMeta(intakeId) {
      const sop2Link = document.querySelector('a[href^="/cutting/sop2"]');
      if (sop2Link) sop2Link.href = intakeId ? '/cutting/sop2?intake=' + encodeURIComponent(intakeId) : '/cutting/sop2';
      const storesLink = document.querySelector('a[href^="/stores"]');
      if (storesLink) storesLink.href = intakeId ? '/stores?intake=' + encodeURIComponent(intakeId) : '/stores';
      if (!intakeId) return;
      try {
        const res = await fetch('/api/v1/cutting/lay-drafts?intake_id=' + encodeURIComponent(intakeId), {
          credentials: 'same-origin',
          cache: 'no-store'
        });
        if (!res.ok) return;
        const data = await res.json();
        const fabrics = Array.isArray(data.fabric_skus) ? data.fabric_skus : [];
        if (fabList) {
          fabList.replaceChildren();
          for (const sku of fabrics) {
            const opt = document.createElement('option');
            opt.value = sku;
            fabList.appendChild(opt);
          }
        }
        if (fabInput && !fabInput.value.trim() && fabrics.length) {
          fabInput.value = fabrics[0];
        }
      } catch {}
    }

    cutOrder.addEventListener('change', () => void syncCutOrderMeta(cutOrder.value));

    const targetId = resolveTargetIntake();
    if (targetId) {
      const poll = setInterval(() => {
        const hasOpt = Array.from(cutOrder.options || []).some(o => o.value === targetId);
        if (hasOpt) {
          clearInterval(poll);
          if (cutOrder.value !== targetId) {
            cutOrder.value = targetId;
            cutOrder.dispatchEvent(new Event('change', { bubbles: true }));
          }
          void syncCutOrderMeta(targetId);
        }
      }, 250);
      setTimeout(() => clearInterval(poll), 8000);
    }
  }

  // B. /cutting/sop2 (cutting_sop2.html)
  const sop2Order = document.getElementById('sop2-order');
  const sop2Load = document.getElementById('sop2-load');
  if (sop2Order && sop2Load) {
    const targetId = resolveTargetIntake();
    if (targetId) {
      const poll = setInterval(() => {
        const hasOpt = Array.from(sop2Order.options || []).some(o => o.value === targetId);
        if (hasOpt) {
          clearInterval(poll);
          if (sop2Order.value !== targetId) {
            sop2Order.value = targetId;
            sop2Order.dispatchEvent(new Event('change', { bubbles: true }));
          }
          sop2Load.click();
        }
      }, 250);
      setTimeout(() => clearInterval(poll), 8000);
    }
  }
})();
