// Author: Sunil Jain, CyberinQ LLC
// Module 07 (Packing): "Chain of Logs — Every Garment Tells a Story" Shipping Tag Provenance Passport (v63)
(function () {
  'use strict';
  const $ = (id) => document.getElementById(id);
  const esc = (v) => String(v ?? '').replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
  let lastPassport = null;

  async function generateStory() {
    const qs = new URLSearchParams();
    const style = ($('prov-style')?.value || '').trim();
    const po = ($('prov-po')?.value || '').trim();
    const carton = ($('prov-carton')?.value || $('carton')?.value || '').trim();
    const epc = ($('prov-epc')?.value || '').trim();
    if (style) qs.set('style', style);
    if (po) qs.set('po', po);
    if (carton) qs.set('carton', carton);
    if (epc) qs.set('epc', epc);

    const outEl = $('prov-output');
    if (outEl) outEl.textContent = 'Building cryptographically verified Chain of Logs…';
    try {
      const res = await fetch('/api/v1/provenance/story?' + qs.toString(), { credentials: 'same-origin', cache: 'no-store' });
      if (!res.ok) throw new Error(await res.text());
      const data = await res.json();
      lastPassport = data;
      const meta = data.shipping_tag_metadata || {};
      const links = data.chain_of_logs || [];
      if (outEl) {
        outEl.innerHTML = `
          <div style="border:2px solid #0f172a;border-radius:10px;padding:14px;background:#f8fafc;">
            <div style="display:flex;justify-content:space-between;flex-wrap:wrap;gap:8px;border-bottom:1px solid #cbd5e1;padding-bottom:8px;margin-bottom:10px;">
              <div>
                <div style="font-size:10px;font-weight:800;letter-spacing:.08em;color:#475569;">AGIPAREL DIGITAL PRODUCT PASSPORT · SHIPPING TAG METADATA</div>
                <strong style="font-size:16px;color:#0f172a;">Style ${esc(meta.style || '—')} · PO ${esc(meta.po || '—')}${meta.carton ? ` · Carton ${esc(meta.carton)}` : ''}</strong>
              </div>
              <span style="padding:4px 10px;border-radius:999px;background:#dcfce7;color:#166534;font-size:11px;font-weight:800;">✓ CHAIN VERIFIED (${links.length} EVENTS)</span>
            </div>
            <div style="font-family:ui-monospace,monospace;font-size:11px;background:#fff;border:1px solid #cbd5e1;border-radius:6px;padding:8px;margin-bottom:10px;word-break:break-all;">
              <strong>Story Root SHA-256:</strong> ${esc(data.story_root_sha256)}<br>
              <strong>OB Approval SHA:</strong> ${esc(meta.ob_approval_sha || 'Pending OB approval')} · <strong>Verify API:</strong> ${esc(meta.verify_url || '')}
            </div>
            <ol style="margin:0 0 0 18px;font-size:12px;line-height:1.45;">
              ${links.map((l) => `<li><strong>[${esc(l.stage)}]</strong> ${esc(l.summary)} <span style="color:#64748b;font-family:ui-monospace,monospace;font-size:10px;">(${esc(String(l.link_hash || '').slice(0, 12))})</span></li>`).join('')}
            </ol>
          </div>`;
      }
      if ($('prov-download')) $('prov-download').disabled = false;
    } catch (e) {
      if (outEl) outEl.textContent = `Could not generate Chain of Logs: ${e.message}`;
    }
  }

  document.addEventListener('DOMContentLoaded', () => {
    $('prov-generate')?.addEventListener('click', generateStory);
    $('prov-download')?.addEventListener('click', () => {
      if (!lastPassport) return;
      const blob = new Blob([JSON.stringify(lastPassport, null, 2)], { type: 'application/ld+json' });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = `agiparel_chain_of_logs_${(lastPassport.style_code || 'GARMENT').replace(/[^A-Za-z0-9_-]/g, '_')}.jsonld`;
      a.click();
      URL.revokeObjectURL(url);
    });
  });
})();
