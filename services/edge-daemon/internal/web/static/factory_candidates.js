(() => {
 'use strict';
 const el = id => document.getElementById(id);
 const create = (tag, cls, value) => { const e = document.createElement(tag); if (cls) e.className = cls; if (value !== undefined) e.textContent = value; return e; };
 const http = async (url, options = {}) => {
  const res = await fetch(url, { credentials: 'same-origin', headers: { Accept: 'application/json', ...(options.method ? { 'Content-Type': 'application/json' } : {}) }, ...options });
  let payload = null; try { payload = await res.json(); } catch {}
  if (!res.ok) {
   if (res.status === 409 && payload && payload.already_submitted) return { already_submitted: true, message: payload.message };
   throw new Error((payload && (payload.error || payload.message)) || `HTTP ${res.status}`);
  }
  return payload || {};
 };
 const notice = (msg, bad = false) => { const b = el('candidate-feedback'); if (b) { b.textContent = msg; b.classList.toggle('bad', bad); } };
 const srcLink = c => { const a = create('a', 'candidate-source-link', `${c.filename || 'Source'} · row ${c.source_ordinal || '?'} ↗`); a.href = `/documents?document=${encodeURIComponent(c.document_id)}&segment=${encodeURIComponent(c.source_ordinal || 0)}`; return a; };
 const isMaster = n => ['01_MACHINE', '02_WORKFORCE', '03_OPERATION', '04_RAW_MATERIAL', 'MACHINE_ROSTER', 'SKILLS_MATRIX', 'OPERATION_BULLETIN_RATES', 'RAW_MATERIAL_CATALOG'].some(k => String(n || '').toUpperCase().includes(k));

 async function loadDocuments() {
  const select = el('candidate-source'); if (!select) return;
  try {
   const data = await http('/api/v1/documents');
   const all = (data.items || []).filter(d => d.current_version !== false);
   const docs = all.filter(d => isMaster(d.filename));
   const list = docs.length ? docs : all;
   select.replaceChildren();
   for (const d of list) {
    const o = create('option', '', `${d.filename} (${d.status})`); o.value = d.id; select.append(o);
   }
  } catch (e) { notice(e.message, true); }
 }

 async function refresh() {
  try {
   const [candidates, register] = await Promise.all([http('/api/v1/factory-onboarding/candidates'), http('/api/v1/factory-onboarding/proposed-register')]);
   const waiting = (candidates.items || []).filter(c => c.status === 'PENDING');
   const reviewed = (candidates.items || []).filter(c => c.status !== 'PENDING');
   if (el('candidate-count')) el('candidate-count').textContent = `${waiting.length} pending · ${reviewed.length} staged`;
   const host = el('candidate-items');
   if (host) {
    host.replaceChildren();
    if (!waiting.length) host.append(create('p', 'empty', 'All rows extracted and staged.'));
    for (const c of waiting.slice(0, 25)) {
     const card = create('article', 'candidate-card');
     card.append(create('strong', '', `${c.entity_type} · ${c.value}`), srcLink(c));
     const row = create('div', 'candidate-actions');
     const ok = create('button', 'btn primary', 'Stage'); ok.type = 'button';
     const no = create('button', 'btn secondary', 'Ignore'); no.type = 'button';
     ok.onclick = async () => { await http('/api/v1/factory-onboarding/candidates/review', { method: 'POST', body: JSON.stringify({ candidate_id: c.id, decision: 'ACCEPT_PROVISIONAL', note: '' }) }); await refresh(); document.dispatchEvent(new Event('agiparel-factory-evidence-updated')); };
     no.onclick = async () => { await http('/api/v1/factory-onboarding/candidates/review', { method: 'POST', body: JSON.stringify({ candidate_id: c.id, decision: 'REJECT', note: '' }) }); await refresh(); };
     row.append(ok, no); card.append(row); host.append(card);
    }
   }
   const rh = el('register-items'); const items = register.items || [];
   if (el('register-count')) el('register-count').textContent = `${items.length} staged`;
   if (rh) {
    rh.replaceChildren();
    if (!items.length) rh.append(create('p', 'empty', 'None staged.'));
    for (const p of items.slice(0, 25)) {
     const card = create('article', 'register-card');
     card.append(create('strong', '', `${p.type} · ${p.entity_key}`), srcLink(p));
     rh.append(card);
    }
    if (items.length > 25) rh.append(create('p', 'empty', `+ ${items.length - 25} more staged records`));
   }
  } catch (e) { notice(e.message, true); }
 }

 async function scan() {
  const id = el('candidate-source')?.value; if (!id) return;
  const btn = el('scan-factory-doc'); if (btn) btn.disabled = true;
  try {
   const res = await http('/api/v1/factory-onboarding/candidates/scan', { method: 'POST', body: JSON.stringify({ document_id: id }) });
   notice(res.already_submitted ? 'Already scanned and published.' : `Extracted ${res.matched || 0} rows (${res.new_candidates || 0} new).`);
   await refresh();
  } catch (e) { notice(e.message, true); } finally { if (btn) btn.disabled = false; }
 }

 el('scan-factory-doc')?.addEventListener('click', scan);
 el('refresh-factory-candidates')?.addEventListener('click', () => { void loadDocuments(); void refresh(); });
 el('open-inline-review')?.addEventListener('click', () => { void loadDocuments(); void refresh(); });
 void Promise.all([loadDocuments(), refresh()]);
})();
