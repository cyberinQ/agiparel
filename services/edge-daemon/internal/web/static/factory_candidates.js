// Factory evidence triage, Gate 06.5-B2. No direct writes to operational tables.
(() => {
 'use strict';
 const el = id => document.getElementById(id);
 const create = (tag, cls, value) => {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (value !== undefined) e.textContent = value;
  return e;
 };

 const http = async (url, options = {}) => {
  const res = await fetch(url, {
   credentials: 'same-origin',
   headers: { Accept: 'application/json', ...(options.method ? { 'Content-Type': 'application/json' } : {}) },
   ...options
  });
  let payload = null;
  try { payload = await res.json(); } catch {}
  if (!res.ok) {
   if (res.status === 409 && payload && payload.already_submitted) {
    return { already_submitted: true, message: payload.message };
   }
   const err = (payload && (payload.error || payload.message)) || `HTTP ${res.status}`;
   throw new Error(err);
  }
  return payload || {};
 };

 const notice = (message, bad = false) => {
  const box = el('candidate-feedback');
  if (!box) return;
  box.textContent = message;
  box.classList.toggle('bad', bad);
 };

 const isFactoryMasterDoc = name => {
  const u = String(name || '').toUpperCase();
  return [
   '01_MACHINE', '02_WORKFORCE', '03_OPERATION', '04_RAW_MATERIAL',
   'MACHINE_ROSTER', 'SKILLS_MATRIX', 'OPERATION_BULLETIN_RATES', 'RAW_MATERIAL_CATALOG'
  ].some(k => u.includes(k));
 };

 const fmtLocator = c => {
  const x = c.source_locator || c.locator || {};
  if (x.sheet) return `Sheet ${x.sheet}, row ${x.row || '?'}`;
  if (x.row) return `Row ${x.row}`;
  if (x.page) return `Page ${x.page}`;
  if (x.paragraph) return `Paragraph ${x.paragraph}`;
  if (x.line) return `Line ${x.line}`;
  return `Segment ${c.source_ordinal || '?'}`;
 };

 const sourceLink = c => {
  const a = create('a', 'candidate-source-link', `${c.filename || 'Original file'} · ${fmtLocator(c)} ↗`);
  a.href = `/documents?document=${encodeURIComponent(c.document_id)}&segment=${encodeURIComponent(c.source_ordinal || 0)}`;
  a.title = `Review document ${c.document_id}, segment ${c.source_ordinal || 'unknown'}`;
  return a;
 };

 const empty = (target, msg) => {
  if (target) target.replaceChildren(create('p', 'empty', msg));
 };

 const renderCandidate = c => {
  const article = create('article', 'candidate-card');
  const label = create('div', 'candidate-type', c.entity_label || c.entity_type);
  const status = create('span', 'candidate-state', String(c.status || '').replaceAll('_', ' '));
  const top = create('div', 'candidate-card-top');
  top.append(label, status);
  article.append(top);
  article.append(
   create('strong', 'candidate-value', c.value),
   create('p', 'candidate-meaning', c.explanation),
   sourceLink(c)
  );
  const props = create('dl', 'candidate-props');
  for (const [name, val] of Object.entries(c.attributes || {})) {
   props.append(create('dt', '', name.replaceAll('_', ' ')), create('dd', '', String(val)));
  }
  article.append(props);
  if (c.status === 'PENDING') {
   const actions = create('div', 'candidate-actions');
   const accept = create('button', 'btn primary', 'Keep as provisional');
   accept.type = 'button';
   const reject = create('button', 'btn secondary', 'Not relevant');
   reject.type = 'button';
   accept.addEventListener('click', () => review(c, 'ACCEPT_PROVISIONAL', accept, reject));
   reject.addEventListener('click', () => review(c, 'REJECT', accept, reject));
   actions.append(accept, reject);
   article.append(actions);
  }
  return article;
 };

 async function loadDocuments() {
  const select = el('candidate-source');
  if (!select) return;
  try {
   const data = await http('/api/v1/documents');
   const allDocs = (data.items || []).filter(d => d.current_version !== false);
   const factoryDocs = allDocs.filter(d => isFactoryMasterDoc(d.filename));
   const docs = factoryDocs.length ? factoryDocs : allDocs;
   select.replaceChildren();
   if (!docs.length) {
    const opt = create('option', '', 'Upload factory CSVs in Module 10 first…');
    opt.value = '';
    select.append(opt);
    return;
   }
   for (const d of docs) {
    const o = create('option', '', `${d.filename} · ${d.status}`);
    o.value = d.id;
    if (!['EXTRACTED', 'PARTIAL'].includes(d.status)) o.disabled = true;
    select.append(o);
   }
  } catch (e) {
   select.replaceChildren();
   const opt = create('option', '', 'Could not load factory files');
   opt.value = '';
   select.append(opt);
   notice(`Could not load documents: ${e.message}`, true);
  }
 }

 async function refresh() {
  try {
   const [candidates, register] = await Promise.all([
    http('/api/v1/factory-onboarding/candidates'),
    http('/api/v1/factory-onboarding/proposed-register')
   ]);
   const waiting = (candidates.items || []).filter(c => c.status === 'PENDING');
   const reviewed = (candidates.items || []).filter(c => c.status !== 'PENDING');
   if (el('candidate-count')) {
    el('candidate-count').textContent = `${waiting.length} to check · ${reviewed.length} reviewed`;
   }
   const host = el('candidate-items');
   if (host) {
    host.replaceChildren();
    if (!waiting.length) {
     empty(host, 'No pending suggestions. Choose a factory document above to scan, or upload a file in the Document Inbox.');
    } else {
     for (const c of waiting) host.append(renderCandidate(c));
    }
   }

   const rh = el('register-items');
   const items = register.items || [];
   if (el('register-count')) {
    el('register-count').textContent = `${items.length} proposed`;
   }
   if (rh) {
    rh.replaceChildren();
    if (!items.length) {
     empty(rh, 'No proposed machine, skill, stock or rate rows yet.');
    } else {
     for (const p of items) {
      const card = create('article', 'register-card');
      card.append(create('span', 'candidate-type', p.type), create('strong', 'candidate-value', p.entity_key));
      for (const [key, val] of Object.entries(p.attributes || {})) {
       card.append(create('p', 'register-attribute', `${key.replaceAll('_', ' ')}: ${val}`));
      }
      card.append(sourceLink(p));
      rh.append(card);
     }
    }
   }
  } catch (e) {
   notice(`Cannot read factory suggestions: ${e.message}.`, true);
  }
 }

 async function scan() {
  const select = el('candidate-source');
  const id = select ? select.value : '';
  if (!id) {
   notice('Upload a factory document first, then return to scan it.', true);
   return;
  }
  const button = el('scan-factory-doc');
  if (button) button.disabled = true;
  notice('Checking uploaded factory file…');
  try {
   const result = await http('/api/v1/factory-onboarding/candidates/scan', {
    method: 'POST',
    body: JSON.stringify({ document_id: id })
   });
   if (result.already_submitted) {
    notice(result.message || 'This file is already uploaded, scanned, and published to operational masters.', false);
    await refresh();
    return;
   }
   notice(
    result.matched
     ? `Found ${result.matched} possible records (${result.new_candidates} new). Review each suggestion before keeping it.`
     : 'No clearly labelled machine, skill, inventory or rate rows found. Nothing was guessed. You can still enter information manually in Factory Setup.'
   );
   await refresh();
  } catch (e) {
   notice(`Could not examine this document: ${e.message}`, true);
  } finally {
   if (button) button.disabled = false;
  }
 }

 async function review(candidate, decision, accept, reject) {
  accept.disabled = true;
  reject.disabled = true;
  try {
   await http('/api/v1/factory-onboarding/candidates/review', {
    method: 'POST',
    body: JSON.stringify({ candidate_id: candidate.id, decision, note: '' })
   });
   notice(
    decision === 'REJECT'
     ? 'Suggestion set aside.'
     : 'Saved as provisional evidence. Verify it before using it for business decisions.'
   );
   await refresh();
   document.dispatchEvent(new Event('agiparel-factory-evidence-updated'));
  } catch (e) {
   notice(`Could not record your decision: ${e.message}`, true);
   accept.disabled = false;
   reject.disabled = false;
  }
 }

 const scanBtn = el('scan-factory-doc');
 if (scanBtn) scanBtn.addEventListener('click', scan);
 const refreshBtn = el('refresh-factory-candidates');
 if (refreshBtn) {
  refreshBtn.addEventListener('click', () => {
   void loadDocuments();
   void refresh();
  });
 }
 const inlineTrigger = el('open-inline-review');
 if (inlineTrigger) {
  inlineTrigger.addEventListener('click', () => {
   void loadDocuments();
   void refresh();
  });
 }

 void Promise.all([loadDocuments(), refresh()]);

 // Author: Sunil Jain, CyberinQ LLC — Batch scan & accept controls for 4-CSV master onboarding
 function mountBatchControls() {
  const scanBtnEl = el('scan-factory-doc');
  if (!scanBtnEl || el('scan-all-factory-docs')) return;

  const scanAll = create('button', 'btn secondary', 'Scan All Master CSVs');
  scanAll.id = 'scan-all-factory-docs';
  scanAll.type = 'button';
  scanAll.addEventListener('click', async () => {
   const select = el('candidate-source');
   if (!select) return;
   const opts = Array.from(select.options).filter(o => o.value && !o.disabled);
   if (!opts.length) { notice('No extractable master files available.', true); return; }
   scanAll.disabled = true;
   let scanned = 0, totalNew = 0;
   try {
    for (const o of opts) {
     notice(`Scanning ${o.textContent} (${scanned + 1}/${opts.length})…`);
     const res = await http('/api/v1/factory-onboarding/candidates/scan', {
      method: 'POST',
      body: JSON.stringify({ document_id: o.value })
     });
     scanned++;
     totalNew += Number(res.new_candidates || 0);
    }
    notice(`Scanned ${scanned} master file(s); ${totalNew} new candidate row(s) ready below.`);
    await refresh();
   } catch (e) {
    notice(`Batch scan stopped: ${e.message}`, true);
   } finally {
    scanAll.disabled = false;
   }
  });

  const acceptAll = create('button', 'btn primary', 'Accept All Pending');
  acceptAll.id = 'accept-all-factory-candidates';
  acceptAll.type = 'button';
  acceptAll.addEventListener('click', async () => {
   acceptAll.disabled = true;
   try {
    const data = await http('/api/v1/factory-onboarding/candidates');
    const pending = (data.items || []).filter(c => c.status === 'PENDING');
    if (!pending.length) { notice('No pending suggestions to accept.'); return; }
    let done = 0;
    for (const c of pending) {
     await http('/api/v1/factory-onboarding/candidates/review', {
      method: 'POST',
      body: JSON.stringify({ candidate_id: c.id, decision: 'ACCEPT_PROVISIONAL', note: 'Batch provisional accept' })
     });
     done++;
     if (done % 10 === 0) notice(`Accepted ${done}/${pending.length}…`);
    }
    notice(`Accepted ${done} provisional record(s). Proceed to Drafts & Publish below.`);
    await refresh();
    document.dispatchEvent(new Event('agiparel-factory-evidence-updated'));
   } catch (e) {
    notice(`Batch accept failed: ${e.message}`, true);
   } finally {
    acceptAll.disabled = false;
   }
  });

  scanBtnEl.parentElement?.append(scanAll, acceptAll);
 }
 mountBatchControls();
})();