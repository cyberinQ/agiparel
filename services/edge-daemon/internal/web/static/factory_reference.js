(() => {
 'use strict';
 const root = document.getElementById('reference-ready'); if (!root) return;
 const $ = id => document.getElementById(id);
 const el = (tag, cl, txt) => { const x = document.createElement(tag); if (cl) x.className = cl; if (txt !== undefined) x.textContent = txt; return x; };
 let history = false, busy = false;
 const url = '/api/v1/factory-onboarding/reference-masters';
 const feedback = (t, bad = false) => { const e = $('reference-feedback'); if (e) { e.textContent = t; e.classList.toggle('bad', bad); } };
 const fetchJSON = async (path, opts = {}) => {
  const r = await fetch(path, { credentials: 'same-origin', headers: { Accept: 'application/json', ...(opts.method ? { 'Content-Type': 'application/json' } : {}) }, ...opts });
  const raw = await r.text(); let d; try { d = JSON.parse(raw); } catch { d = { error: raw.trim() || `HTTP ${r.status}` }; }
  if (!r.ok) throw Error(d.error || `HTTP ${r.status}`);
  return d;
 };
 const srcLink = d => { const a = el('a', '', `${d.filename || 'Source'} · row ${d.source_ordinal || '?'} ↗`); a.href = `/documents?document=${encodeURIComponent(d.document_id)}&segment=${encodeURIComponent(d.source_ordinal || 0)}`; return a; };
 const pretty = o => Object.entries(o || {}).map(([k, v]) => `${k.replaceAll('_', ' ')}: ${v}`).join(' · ');

 const save = async (payload) => {
  if (busy) return; busy = true;
  try {
   const res = await fetchJSON(url + '/revise', { method: 'POST', body: JSON.stringify(payload) });
   feedback(`✓ ${res.entity_key} → ${res.action === 'PUBLISH' ? 'APPROVED · LIVE' : 'WITHDRAWN'}`);
   await load();
   window.dispatchEvent(new Event('agiparel:factory-references-updated'));
   document.dispatchEvent(new Event('agiparel-factory-evidence-updated'));
  } catch (e) { feedback(e.message, true); } finally { busy = false; }
 };

 const readyCard = (g, latest) => {
  const card = el('article', 'reference-card');
  const pill = el('span', 'reference-badge', `${g.entity_type} · DRAFT`);
  pill.style.cssText = 'background:#e0f2fe;color:#075985;font-weight:700;padding:2px 8px;border-radius:999px;font-size:11px;';
  card.append(pill, el('h4', '', g.entity_key));
  const chosen = g.sources.find(x => x.candidate_id === g.selected_candidate_id) || g.sources[0];
  if (!chosen) return card;
  card.append(el('p', 'reference-attrs', pretty(chosen.attributes)), srcLink(chosen));
  const btn = el('button', 'btn primary', 'Approve & Publish'); btn.type = 'button';
  btn.onclick = () => save({
   entity_type: g.entity_type, entity_key: g.entity_key, candidate_id: chosen.candidate_id,
   draft_revision: g.revision, expected_revision: latest?.revision || 0, action: 'PUBLISH',
   rate_basis: (chosen.attributes && chosen.attributes.rate_basis) || (g.entity_type === 'RATE' ? 'PIECE' : ''),
   note: `Published live (${g.entity_key})`, acknowledged: true
  });
  card.append(btn);
  return card;
 };

 const liveCard = m => {
  const isLive = m.action === 'PUBLISH';
  const card = el('article', `reference-card ${isLive ? 'reference-published' : 'reference-withdrawn'}`);
  const pill = el('span', 'reference-badge', `${m.entity_type} · ${isLive ? 'APPROVED · LIVE' : 'WITHDRAWN'}`);
  pill.style.cssText = isLive
   ? 'background:#dcfce7;color:#166534;font-weight:700;padding:2px 8px;border-radius:999px;font-size:11px;'
   : 'background:#fee2e2;color:#991b1b;font-weight:700;padding:2px 8px;border-radius:999px;font-size:11px;';
  card.append(pill, el('h4', '', m.entity_key), el('p', 'reference-attrs', pretty(m.attributes)), srcLink(m));
  if (isLive && !history) {
   const btn = el('button', 'btn secondary', 'Withdraw'); btn.type = 'button';
   btn.onclick = () => save({
    entity_type: m.entity_type, entity_key: m.entity_key, candidate_id: m.candidate_id,
    draft_revision: m.draft_revision, expected_revision: m.revision, action: 'WITHDRAW',
    rate_basis: m.rate_basis || '', note: `Withdrawn (${m.entity_key})`, acknowledged: true
   });
   card.append(btn);
  }
  return card;
 };

 async function load() {
  try {
   const [d, r] = await Promise.all([fetchJSON('/api/v1/factory-onboarding/draft-masters'), fetchJSON(url + (history ? '?history=1' : ''))]);
   root.replaceChildren(); $('reference-current').replaceChildren();
   const current = new Map();
   for (const m of r.items) { const k = m.entity_type + '\0' + m.entity_key; if (!current.has(k)) current.set(k, m); }
   let ready = 0;
   for (const g of d.items) {
    if (g.entity_type === 'MATERIAL' || g.decision !== 'VERIFY_DRAFT') continue;
    const latest = current.get(g.entity_type + '\0' + g.entity_key);
    if (latest?.action === 'PUBLISH' && latest.candidate_id === g.selected_candidate_id && latest.draft_revision === g.revision) continue;
    ready++;
    if (ready <= 30) root.append(readyCard(g, latest));
   }
   if (!ready) root.append(el('p', 'register-note', 'None waiting.'));
   for (const row of r.items.slice(0, 30)) $('reference-current').append(liveCard(row));
   const liveCount = [...current.values()].filter(x => x.action === 'PUBLISH').length;
   const wdrCount = [...current.values()].filter(x => x.action === 'WITHDRAW').length;
   $('reference-summary').textContent = `${liveCount} Approved & Live · ${ready} Draft · ${wdrCount} Withdrawn`;
  } catch (e) { feedback(e.message, true); }
 }
 $('reference-refresh')?.addEventListener('click', load);
 $('reference-history-toggle')?.addEventListener('click', () => { history = !history; $('reference-history-toggle').textContent = history ? 'Current' : 'History'; load(); });
 window.addEventListener('agiparel:factory-drafts-updated', load);
 load();
})();
