(() => {
 'use strict';
 const el = id => document.getElementById(id);
 const create = (tag, cls, value) => { const e = document.createElement(tag); if (cls) e.className = cls; if (value !== undefined) e.textContent = value; return e; };
 const REVIEW_ENDPOINT = '/api/v1/factory-onboarding/candidates/review';
 const DEFAULT_DECISION = 'ACCEPT_PROVISIONAL';
 const http = async (url, options = {}) => {
  const res = await fetch(url, { credentials: 'same-origin', headers: { Accept: 'application/json', ...(options.method ? { 'Content-Type': 'application/json' } : {}) }, ...options });
  const raw = await res.text(); let payload = null; try { payload = JSON.parse(raw); } catch {}
  if (!res.ok) {
   if (res.status === 409 && payload && payload.already_submitted) return { already_submitted: true, message: payload.message };
   throw new Error((payload && (payload.error || payload.message)) || raw.trim() || `HTTP ${res.status}`);
  }
  return payload || {};
 };
 const notice = (msg, bad = false) => { const b = el('candidate-feedback'); if (b) { b.textContent = msg; b.classList.toggle('bad', bad); } };
 const srcLink = d => {
  const a = create('a', 'candidate-source-link', `${d.filename} ↗`);
  a.href = `/documents?document=${encodeURIComponent(d.id)}`;
  return a;
 };
 const isMaster = n => ['01_MACHINE', '02_WORKFORCE', '03_OPERATION', '04_RAW_MATERIAL', 'MACHINE_ROSTER', 'SKILLS_MATRIX', 'OPERATION_BULLETIN_RATES', 'RAW_MATERIAL_CATALOG'].some(k => String(n || '').toUpperCase().includes(k));

 async function loadMasterFiles() {
  const host = el('master-files-table'); if (!host) return;
  try {
   const [docsRes, candRes] = await Promise.all([
    http('/api/v1/documents'),
    http('/api/v1/factory-onboarding/candidates')
   ]);
   const all = (docsRes.items || []).filter(d => d.current_version !== false);
   const masters = all.filter(d => isMaster(d.filename));
   const files = masters.length ? masters : all;
   const cands = candRes.items || [];

   host.replaceChildren();
   if (!files.length) {
    host.append(create('p', 'empty', 'No master CSV files uploaded yet. Click "+ Upload CSV / PDF" above.'));
    return;
   }

   const table = create('table', '');
   table.style.cssText = 'width:100%;border-collapse:collapse;font-size:13px;background:#fff;border:1px solid #e2e8f0;border-radius:8px;overflow:hidden;';
   const thead = create('thead', '');
   const hRow = create('tr', '');
   hRow.style.cssText = 'background:#f8fafc;text-align:left;border-bottom:1px solid #e2e8f0;';
   for (const [label, align] of [['Master File', 'left'], ['Parsed Rows', 'left'], ['Status', 'left'], ['Action', 'right']]) {
    const th = create('th', '', label);
    th.style.cssText = `padding:10px 12px;text-align:${align};`;
    hRow.append(th);
   }
   thead.append(hRow);
   table.append(thead);

   const tbody = create('tbody', '');
   for (const f of files) {
    const fileCands = cands.filter(c => c.document_id === f.id);
    const stagedCount = fileCands.filter(c => c.status !== 'PENDING').length;
    const isMaterialFile = String(f.filename || '').toUpperCase().includes('MATERIAL');
    const tr = create('tr', '');
    tr.style.borderBottom = '1px solid #f1f5f9';

    const tdName = create('td', ''); tdName.style.padding = '10px 12px';
    tdName.append(srcLink(f));

    const rowLabel = fileCands.length
     ? `${stagedCount} / ${fileCands.length} staged`
     : (isMaterialFile && f.segment_count > 1 ? `${f.segment_count - 1} items (Stores)` : 'Ready to parse');
    const tdRows = create('td', '', rowLabel);
    tdRows.style.padding = '10px 12px';

    const tdStatus = create('td', ''); tdStatus.style.padding = '10px 12px';
    const isReady = stagedCount > 0 || (isMaterialFile && f.status === 'EXTRACTED');
    const pill = create('span', '', isReady ? (isMaterialFile ? 'RECONCILED · STORES' : 'RECONCILED') : f.status);
    pill.style.cssText = isReady
     ? 'background:#dcfce7;color:#166534;font-weight:700;padding:2px 8px;border-radius:999px;font-size:11px;'
     : 'background:#e0f2fe;color:#075985;font-weight:700;padding:2px 8px;border-radius:999px;font-size:11px;';
    tdStatus.append(pill);

    const tdAct = create('td', ''); tdAct.style.cssText = 'padding:10px 12px;text-align:right;';
    const btn = create('button', 'btn secondary', 'Parse & Reconcile'); btn.type = 'button';
    btn.style.padding = '5px 10px'; btn.style.fontSize = '12px';
    btn.onclick = async () => {
     btn.disabled = true;
     notice(`Parsing ${f.filename}…`);
     try {
      const scanRes = await http('/api/v1/factory-onboarding/candidates/scan', { method: 'POST', body: JSON.stringify({ document_id: f.id }) });
      const freshCands = await http('/api/v1/factory-onboarding/candidates');
      for (const c of (freshCands.items || []).filter(x => x.document_id === f.id && x.status === 'PENDING')) {
       await http(REVIEW_ENDPOINT, { method: 'POST', body: JSON.stringify({ candidate_id: c.id, decision: DEFAULT_DECISION, note: '' }) });
      }
      await http('/api/v1/factory-onboarding/reconcile-all', { method: 'POST' });
      notice(scanRes.already_submitted
       ? `✓ ${f.filename} is already reconciled and live.`
       : `✓ Parsed ${f.filename} (${scanRes.matched || 0} rows) and synchronized with master records.`);
      await loadMasterFiles();
      document.dispatchEvent(new Event('agiparel-factory-evidence-updated'));
     } catch (e) {
      notice(`Could not parse ${f.filename}: ${e.message}`, true);
     } finally { btn.disabled = false; }
    };
    tdAct.append(btn);

    tr.append(tdName, tdRows, tdStatus, tdAct);
    tbody.append(tr);
   }
   table.append(tbody);
   host.append(table);
  } catch (e) { notice(e.message, true); }
 }

 el('open-inline-review')?.addEventListener('click', () => { void loadMasterFiles(); });
 document.addEventListener('agiparel-factory-evidence-updated', () => { void loadMasterFiles(); });
 void loadMasterFiles();
})();
