// Author: Sunil Jain, CyberinQ LLC
// Shared in-situ Tech Pack Drawings & Construction Sketches viewer + zoom lightbox
// Used across Module 02 (Buyer Order), Costing & Buyer Quote, Operation Bulletin, and Planning screens.
(() => {
  'use strict';

  const cache = new Map();

  function injectStyles() {
    if (typeof document === 'undefined' || document.getElementById('ag-tp-drawings-css')) return;
    const style = document.createElement('style');
    style.id = 'ag-tp-drawings-css';
    style.textContent = `
      .tp-draw-card {
        background: #ffffff;
        border: 1px solid #cbd5e1;
        border-radius: 10px;
        padding: 10px 14px;
        box-shadow: 0 1px 2px rgba(15, 23, 42, 0.04);
      }
      .tp-draw-card > summary {
        cursor: pointer;
        list-style: none;
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        justify-content: space-between;
        gap: 8px;
        font-size: 13px;
        font-weight: 700;
        color: #0f172a;
        user-select: none;
      }
      .tp-draw-card > summary::-webkit-details-marker { display: none; }
      .tp-draw-summary-left { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
      .tp-draw-caret {
        display: inline-block;
        width: 16px;
        text-align: center;
        color: #475569;
        transition: transform 0.15s ease;
      }
      .tp-draw-card[open] .tp-draw-caret { transform: rotate(90deg); }
      .tp-draw-badge {
        display: inline-block;
        padding: 2px 8px;
        border-radius: 999px;
        font-size: 11px;
        font-weight: 700;
        background: #dbeafe;
        color: #1e40af;
      }
      .tp-draw-file {
        font-size: 11px;
        font-weight: 600;
        color: #475569;
      }
      .tp-draw-hint {
        font-size: 11px;
        font-weight: 500;
        color: #64748b;
      }
      .tp-draw-strip {
        display: grid;
        grid-template-columns: repeat(auto-fill, minmax(175px, 1fr));
        gap: 10px;
        margin-top: 10px;
        max-height: 360px;
        overflow-y: auto;
        padding-right: 4px;
      }
      .tp-draw-item {
        margin: 0;
        border: 1px solid #e2e8f0;
        border-radius: 8px;
        background: #f8fafc;
        overflow: hidden;
        cursor: pointer;
        display: flex;
        flex-direction: column;
        transition: border-color 0.15s ease, transform 0.15s ease, box-shadow 0.15s ease;
      }
      .tp-draw-item:hover {
        border-color: #2563eb;
        transform: translateY(-1px);
        box-shadow: 0 4px 10px rgba(37, 99, 235, 0.12);
      }
      .tp-draw-thumb {
        width: 100%;
        height: 145px;
        object-fit: contain;
        background: #ffffff;
        border-bottom: 1px solid #e2e8f0;
        display: block;
      }
      .tp-draw-cap {
        padding: 6px 8px;
        display: flex;
        flex-direction: column;
        gap: 2px;
      }
      .tp-draw-cap strong {
        font-size: 11px;
        color: #0f172a;
        line-height: 1.3;
        display: -webkit-box;
        -webkit-line-clamp: 2;
        -webkit-box-orient: vertical;
        overflow: hidden;
      }
      .tp-draw-cap span {
        font-size: 10px;
        color: #64748b;
      }
      .tp-draw-empty {
        margin: 8px 0 2px;
        font-size: 12px;
        color: #64748b;
      }
      .tp-lightbox-backdrop {
        position: fixed;
        inset: 0;
        z-index: 9999;
        background: rgba(15, 23, 42, 0.84);
        display: flex;
        align-items: center;
        justify-content: center;
        padding: 18px;
      }
      .tp-lightbox-inner {
        background: #ffffff;
        border-radius: 12px;
        width: min(1160px, 96vw);
        max-height: 92vh;
        display: flex;
        flex-direction: column;
        overflow: hidden;
        box-shadow: 0 24px 60px rgba(0, 0, 0, 0.45);
      }
      .tp-lightbox-head {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        justify-content: space-between;
        gap: 10px;
        padding: 10px 16px;
        border-bottom: 1px solid #e2e8f0;
        background: #f8fafc;
      }
      .tp-lightbox-title {
        font-size: 13px;
        font-weight: 700;
        color: #0f172a;
      }
      .tp-lightbox-sub {
        font-size: 11px;
        color: #64748b;
        margin-left: 8px;
        font-weight: 500;
      }
      .tp-lightbox-actions {
        display: flex;
        flex-wrap: wrap;
        gap: 6px;
        align-items: center;
      }
      .tp-lightbox-btn {
        padding: 5px 10px;
        min-height: 30px;
        font-size: 12px;
        font-weight: 600;
        border-radius: 6px;
        border: 1px solid #cbd5e1;
        background: #ffffff;
        color: #0f172a;
        cursor: pointer;
        text-decoration: none;
        display: inline-flex;
        align-items: center;
      }
      .tp-lightbox-btn:hover { background: #f1f5f9; border-color: #64748b; }
      .tp-lightbox-btn.active { background: #1e293b; color: #ffffff; border-color: #1e293b; }
      .tp-lightbox-stage {
        flex: 1;
        overflow: auto;
        background: #f1f5f9;
        display: flex;
        align-items: center;
        justify-content: center;
        padding: 16px;
        min-height: 360px;
      }
      .tp-lightbox-stage.zoomed {
        align-items: flex-start;
        justify-content: flex-start;
      }
      .tp-lightbox-img {
        max-width: 100%;
        max-height: 76vh;
        object-fit: contain;
        background: #ffffff;
        border: 1px solid #cbd5e1;
        border-radius: 6px;
        box-shadow: 0 2px 10px rgba(15, 23, 42, 0.08);
        cursor: zoom-in;
      }
      .tp-lightbox-stage.zoomed .tp-lightbox-img {
        max-width: none;
        max-height: none;
        width: 165%;
        cursor: zoom-out;
      }
    `;
    document.head.appendChild(style);
  }

  function openLightbox(drawings, startIndex) {
    if (!Array.isArray(drawings) || !drawings.length) return;
    injectStyles();
    let idx = Math.max(0, Math.min(startIndex || 0, drawings.length - 1));
    let zoomed = false;

    const existing = document.querySelector('.tp-lightbox-backdrop');
    if (existing) existing.remove();

    const backdrop = document.createElement('div');
    backdrop.className = 'tp-lightbox-backdrop';
    backdrop.setAttribute('role', 'dialog');
    backdrop.setAttribute('aria-modal', 'true');

    const inner = document.createElement('div');
    inner.className = 'tp-lightbox-inner';
    backdrop.appendChild(inner);

    const head = document.createElement('div');
    head.className = 'tp-lightbox-head';
    inner.appendChild(head);

    const titleWrap = document.createElement('div');
    const titleEl = document.createElement('span');
    titleEl.className = 'tp-lightbox-title';
    const subEl = document.createElement('span');
    subEl.className = 'tp-lightbox-sub';
    titleWrap.appendChild(titleEl);
    titleWrap.appendChild(subEl);
    head.appendChild(titleWrap);

    const actions = document.createElement('div');
    actions.className = 'tp-lightbox-actions';
    head.appendChild(actions);

    const prevBtn = document.createElement('button');
    prevBtn.type = 'button';
    prevBtn.className = 'tp-lightbox-btn';
    prevBtn.textContent = '← Prev';

    const nextBtn = document.createElement('button');
    nextBtn.type = 'button';
    nextBtn.className = 'tp-lightbox-btn';
    nextBtn.textContent = 'Next →';

    const zoomBtn = document.createElement('button');
    zoomBtn.type = 'button';
    zoomBtn.className = 'tp-lightbox-btn';
    zoomBtn.textContent = 'Zoom In (+)';

    const pdfLink = document.createElement('a');
    pdfLink.className = 'tp-lightbox-btn';
    pdfLink.target = '_blank';
    pdfLink.rel = 'noopener';
    pdfLink.textContent = 'Open PDF Page ↗';

    const closeBtn = document.createElement('button');
    closeBtn.type = 'button';
    closeBtn.className = 'tp-lightbox-btn';
    closeBtn.textContent = 'Close ×';

    actions.append(prevBtn, nextBtn, zoomBtn, pdfLink, closeBtn);

    const stage = document.createElement('div');
    stage.className = 'tp-lightbox-stage';
    inner.appendChild(stage);

    const img = document.createElement('img');
    img.className = 'tp-lightbox-img';
    stage.appendChild(img);

    function renderSlide() {
      const d = drawings[idx];
      if (!d) return;
      titleEl.textContent = `${d.title || 'Tech Pack Drawing'} (${idx + 1} of ${drawings.length})`;
      subEl.textContent = `${d.source || ''} · Page ${d.page || 1} · ${d.width || '?'}×${d.height || '?'}px`;
      img.src = d.data_url;
      img.alt = d.title || 'Tech Pack Drawing';
      prevBtn.disabled = drawings.length <= 1;
      nextBtn.disabled = drawings.length <= 1;
      if (d.document_id && d.page) {
        pdfLink.href = `/documents?document=${encodeURIComponent(d.document_id)}&segment=${encodeURIComponent(d.page)}`;
        pdfLink.style.display = '';
      } else {
        pdfLink.style.display = 'none';
      }
      stage.classList.toggle('zoomed', zoomed);
      zoomBtn.classList.toggle('active', zoomed);
      zoomBtn.textContent = zoomed ? 'Fit Screen (-)' : 'Zoom In (+)';
    }

    function close() {
      document.removeEventListener('keydown', onKey);
      backdrop.remove();
    }
    function onKey(e) {
      if (e.key === 'Escape') close();
      else if (e.key === 'ArrowLeft' && drawings.length > 1) { idx = (idx - 1 + drawings.length) % drawings.length; zoomed = false; renderSlide(); }
      else if (e.key === 'ArrowRight' && drawings.length > 1) { idx = (idx + 1) % drawings.length; zoomed = false; renderSlide(); }
    }

    prevBtn.addEventListener('click', () => { idx = (idx - 1 + drawings.length) % drawings.length; zoomed = false; renderSlide(); });
    nextBtn.addEventListener('click', () => { idx = (idx + 1) % drawings.length; zoomed = false; renderSlide(); });
    zoomBtn.addEventListener('click', () => { zoomed = !zoomed; renderSlide(); });
    img.addEventListener('click', () => { zoomed = !zoomed; renderSlide(); });
    closeBtn.addEventListener('click', close);
    backdrop.addEventListener('click', e => { if (e.target === backdrop) close(); });
    document.addEventListener('keydown', onKey);

    renderSlide();
    document.body.appendChild(backdrop);
  }

  function renderPanel(host, data, opts = {}) {
    if (!host) return;
    injectStyles();
    const drawings = Array.isArray(data?.drawings) ? data.drawings : [];
    const styleCode = String(data?.style_code || opts.styleCode || '').trim();
    const filename = String(data?.filename || '').trim();
    const defaultOpen = opts.defaultOpen !== undefined ? Boolean(opts.defaultOpen) : drawings.length > 0;
    const prevDetails = host.querySelector('details.tp-draw-card');
    const wasUserToggled = prevDetails?.dataset.userToggled === '1';
    const prevOpen = prevDetails ? prevDetails.open : defaultOpen;

    host.replaceChildren();
    if (!drawings.length && !styleCode && !opts.showWhenEmpty) return;

    const details = document.createElement('details');
    details.className = 'tp-draw-card';
    details.open = wasUserToggled ? prevOpen : (drawings.length > 0 ? defaultOpen : false);
    details.addEventListener('toggle', () => { details.dataset.userToggled = '1'; });

    const summary = document.createElement('summary');
    const left = document.createElement('span');
    left.className = 'tp-draw-summary-left';

    const caret = document.createElement('span');
    caret.className = 'tp-draw-caret';
    caret.textContent = '▸';
    left.appendChild(caret);

    const heading = document.createElement('span');
    heading.textContent = opts.title || 'Tech Pack Drawings & Sketches';
    left.appendChild(heading);

    const badge = document.createElement('span');
    badge.className = 'tp-draw-badge';
    badge.textContent = drawings.length ? `${drawings.length} diagram${drawings.length === 1 ? '' : 's'}` : 'None linked';
    left.appendChild(badge);

    if (filename) {
      const fSpan = document.createElement('span');
      fSpan.className = 'tp-draw-file';
      fSpan.textContent = filename;
      left.appendChild(fSpan);
    }

    const hint = document.createElement('span');
    hint.className = 'tp-draw-hint';
    hint.textContent = drawings.length
      ? 'Click any drawing to zoom & inspect stitching / trim callouts'
      : 'Upload a Tech Pack PDF in Module 02 to view sketches here';

    summary.append(left, hint);
    details.appendChild(summary);

    if (!drawings.length) {
      const p = document.createElement('p');
      p.className = 'tp-draw-empty';
      p.textContent = styleCode
        ? `No Tech Pack drawings found yet for Style ${styleCode}. Upload a Tech Pack PDF in Module 02 with "${styleCode}" in the file or text to display garment sketches here.`
        : 'Select or enter a Style # to automatically load its Tech Pack drawings and construction sketches.';
      details.appendChild(p);
    } else {
      const strip = document.createElement('div');
      strip.className = 'tp-draw-strip';
      drawings.forEach((d, i) => {
        const fig = document.createElement('figure');
        fig.className = 'tp-draw-item';
        const img = document.createElement('img');
        img.className = 'tp-draw-thumb';
        img.src = d.data_url;
        img.alt = d.title || 'Tech Pack Sketch';
        img.loading = 'lazy';
        const cap = document.createElement('figcaption');
        cap.className = 'tp-draw-cap';
        const st = document.createElement('strong');
        st.textContent = d.title || `Page ${d.page || i + 1}`;
        const meta = document.createElement('span');
        meta.textContent = `Page ${d.page || '?'} · ${d.width || '?'}×${d.height || '?'}px · Zoom`;
        cap.append(st, meta);
        fig.append(img, cap);
        fig.addEventListener('click', () => openLightbox(drawings, i));
        strip.appendChild(fig);
      });
      details.appendChild(strip);
    }
    host.appendChild(details);
  }

  async function loadInto(hostOrId, query = {}, opts = {}) {
    const host = typeof hostOrId === 'string' ? document.getElementById(hostOrId) : hostOrId;
    if (!host) return null;
    const style = String(query.style || query.style_code || '').trim().toUpperCase();
    const po = String(query.po || query.po_number || '').trim().toUpperCase();
    const docId = String(query.document_id || '').trim();
    const limit = Number(query.limit) || 10;

    if (!style && !po && !docId) {
      renderPanel(host, { drawings: [], style_code: '' }, opts);
      return null;
    }

    const key = `${docId}|${style}|${po}|${limit}`;
    if (host.dataset.tpDrawKey === key && cache.has(key)) {
      const cached = cache.get(key);
      renderPanel(host, cached, { ...opts, styleCode: style });
      return cached;
    }
    host.dataset.tpDrawKey = key;

    if (cache.has(key)) {
      const cached = cache.get(key);
      renderPanel(host, cached, { ...opts, styleCode: style });
      return cached;
    }

    const parts = [];
    if (docId) parts.push(`document_id=${encodeURIComponent(docId)}`);
    if (style) parts.push(`style=${encodeURIComponent(style)}`);
    if (po) parts.push(`po=${encodeURIComponent(po)}`);
    if (limit) parts.push(`limit=${encodeURIComponent(limit)}`);

    try {
      const res = await fetch(`/api/v1/documents/drawings?${parts.join('&')}`, {
        credentials: 'same-origin',
        cache: 'no-store'
      });
      if (!res.ok) return null;
      const data = await res.json();
      cache.set(key, data);
      if (host.dataset.tpDrawKey === key) {
        renderPanel(host, data, { ...opts, styleCode: style });
      }
      return data;
    } catch {
      return null;
    }
  }

  window.AgiparelDrawingsPanel = {
    loadInto,
    renderPanel,
    openLightbox,
    clearCache: () => cache.clear()
  };
})();
