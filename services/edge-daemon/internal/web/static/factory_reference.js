// Gate 06.5-B4: reference catalog UI with explicit Approved / Draft / Withdrawn status & manager sign-off.
(() => {
 'use strict';
 const root = document.getElementById('reference-ready'); if (!root) return;
 const $ = id => document.getElementById(id);
 const el = (tag, cl, txt) => { const x = document.createElement(tag); if (cl) x.className = cl; if (txt !== undefined) x.textContent = txt; return x; };
 let history = false; let busy = false;
 const url = '/api/v1/factory-onboarding/reference-masters';
 const feedback = (text, bad = false) => { const e = $('reference-feedback'); if (e) { e.textContent = text; e.classList.toggle('bad', bad); } };
 const fetchJSON = async (path, opts = {}) => {
  const r = await fetch(path, { credentials: 'same-origin', headers: { Accept: 'application/json', ...(opts.method ? { 'Content-Type': 'application/json' } : {}) }, ...opts });
  let data; try { data = await r.json(); } catch { data = { error: `HTTP ${r.status}` }; }
  if (!r.ok) throw Error(data.error || `HTTP ${r.status}`);
  return data;
 };
 const pretty = o => Object.entries(o || {}).map(([k, v]) => `${k.replaceAll('_', ' ')}: ${v}`).join(' · ');
 const sourceLink = doc => { const link = el('a', '', `${doc.filename || 'Source document'} · segment ${doc.source_ordinal} ↗`); link.href = `/documents?document=${encodeURIComponent(doc.document_id)}&segment=${encodeURIComponent(doc.source_ordinal)}`; return link; };

 const acknowledge = (actionLabel) => {
  const label = el('label', '');
  label.style.cssText = 'display:flex;align-items:flex-start;gap:8px;margin:8px 0;cursor:pointer;font-size:12px;line-height:1.4;background:#f8fafc;padding:8px;border-radius:6px;border:1px solid #cbd5e1;';
  const box = document.createElement('input'); box.type = 'checkbox'; box.style.marginTop = '2px';
  label.append(box, document.createTextNode(`Manager Sign-Off (Required): Check this box to confirm you verified this record and authorize ${actionLabel} in the live factory baseline.`));
  return { label, box };
 };

 const noteField = placeholder => {
  const field = document.createElement('textarea'); field.rows = 2; field.maxLength = 1000; field.placeholder = placeholder;
  return field;
 };

 const save = async (payload) => {
  if (busy) return; busy = true;
  try {
   const result = await fetchJSON(url + '/revise', { method: 'POST', body: JSON.stringify(payload) });
   const verb = result.action === 'PUBLISH' ? 'APPROVED & PUBLISHED LIVE' : 'WITHDRAWN FROM BASELINE';
   feedback(`✓ ${result.entity_type} ${result.entity_key}: ${verb} (catalog revision ${result.revision}).`);
   await load();
   document.dispatchEvent(new Event('agiparel-factory-evidence-updated'));
  } catch (e) {
   feedback(`Action blocked: ${e.message}`, true);
  } finally { busy = false; }
 };

 const refCard = (g, latest) => {
  const card = el('article', 'reference-card');
  const isPublished = latest?.action === 'PUBLISH' && latest.candidate_id === g.selected_candidate_id && latest.draft_revision === g.revision;
  const badge = el('span', 'reference-badge', isPublished ? `${g.entity_type} · APPROVED & LIVE (REV ${latest.revision})` : `${g.entity_type} · DRAFT READY TO PUBLISH`);
  badge.style.cssText = isPublished
   ? 'background:#dcfce7;color:#166534;font-weight:700;padding:3px 8px;border-radius:999px;font-size:11px;'
   : 'background:#e0f2fe;color:#075985;font-weight:700;padding:3px 8px;border-radius:999px;font-size:11px;';
  card.append(badge, el('h4', '', g.entity_key));

  const chosen = g.sources.find(x => x.candidate_id === g.selected_candidate_id); if (!chosen) return card;
  card.append(el('p', 'reference-attrs', pretty(chosen.attributes)), sourceLink(chosen));
  if (isPublished) {
   card.append(el('p', 'draft-help', `Status: Approved & Active in Factory Baseline (Catalog Rev ${latest.revision}).`));
   return card;
  }

  const note = noteField('Verification note (12+ chars, e.g. "Verified against physical floor register")'); card.append(note);
  let basis;
  if (g.entity_type === 'RATE') {
   const label = el('label', '', 'Rate unit basis: '); basis = document.createElement('select');
   for (const [v, labelText] of [['PIECE', 'Per Piece'], ['HOUR', 'Per Hour'], ['METER', 'Per Meter'], ['YARD', 'Per Yard'], ['KG', 'Per Kilogram'], ['DAY', 'Per Day'], ['UNIT', 'Per Unit']]) {
    const o = el('option', '', labelText); o.value = v; basis.append(o);
   }
   basis.value = (chosen.attributes && chosen.attributes.rate_basis) || 'PIECE';
   label.append(basis); card.append(label);
  }
  const ack = acknowledge('publishing this record'); card.append(ack.label);
  const btn = el('button', 'btn primary', 'Approve & Publish Live'); btn.type = 'button';
  btn.onclick = async () => {
   if (!ack.box.checked) { feedback('Check the Manager Sign-Off box first to authorize publishing.', true); ack.box.focus(); return; }
   if (note.value.trim().length < 12) { feedback('Enter a verification note (at least 12 characters) before publishing.', true); note.focus(); return; }
   btn.disabled = true;
   await save({ entity_type: g.entity_type, entity_key: g.entity_key, candidate_id: chosen.candidate_id, draft_revision: g.revision, expected_revision: latest?.revision || 0, action: 'PUBLISH', rate_basis: basis?.value || '', note: note.value.trim(), acknowledged: true });
   btn.disabled = false;
  };
  card.append(btn);
  return card;
 };

 const currentCard = m => {
  const isLive = m.action === 'PUBLISH';
  const card = el('article', `reference-card ${isLive ? 'reference-published' : 'reference-withdrawn'}`);
  const badge = el('span', 'reference-badge', isLive ? `${m.entity_type} · APPROVED · LIVE (REV ${m.revision})` : `${m.entity_type} · WITHDRAWN (REV ${m.revision})`);
  badge.style.cssText = isLive
   ? 'background:#dcfce7;color:#166534;font-weight:700;padding:3px 8px;border-radius:999px;font-size:11px;'
   : 'background:#fee2e2;color:#991b1b;font-weight:700;padding:3px 8px;border-radius:999px;font-size:11px;';
  card.append(badge, el('h4', '', m.entity_key));
  card.append(el('p', 'reference-attrs', pretty(m.attributes)), sourceLink(m));
  if (m.rate_basis) card.append(el('p', '', `Rate basis: ${m.rate_basis}`));
  card.append(el('p', '', `Audit note: ${m.reviewer_note}`));

  if (isLive && !history) {
   const note = noteField('Reason for withdrawing this record from live baseline (12+ characters)'); card.append(note);
   const ack = acknowledge('withdrawing this record'); card.append(ack.label);
   const btn = el('button', 'btn secondary', 'Withdraw Record'); btn.type = 'button';
   btn.onclick = async () => {
    if (!ack.box.checked) { feedback('Check the Manager Sign-Off box first to authorize withdrawal.', true); ack.box.focus(); return; }
    if (note.value.trim().length < 12) { feedback('Enter a withdrawal reason (at least 12 characters) before withdrawing.', true); note.focus(); return; }
    btn.disabled = true;
    await save({ entity_type: m.entity_type, entity_key: m.entity_key, candidate_id: m.candidate_id, draft_revision: m.draft_revision, expected_revision: m.revision, action: 'WITHDRAW', rate_basis: m.rate_basis || '', note: note.value.trim(), acknowledged: true });
    btn.disabled = false;
   };
   card.append(btn);
  }
  return card;
 };

 async function load() {
  try {
   const [d, r] = await Promise.all([fetchJSON('/api/v1/factory-onboarding/draft-masters'), fetchJSON(url + (history ? '?history=1' : ''))]);
   root.replaceChildren(); $('reference-current').replaceChildren();
   const current = new Map();
   for (const m of r.items) { const key = m.entity_type + '\0' + m.entity_key; if (!current.has(key)) current.set(key, m); }
   let readyToPublish = 0, alreadyPublished = 0, excluded = 0;
   for (const group of d.items) {
    if (group.entity_type === 'MATERIAL') { excluded++; continue; }
    if (group.decision !== 'VERIFY_DRAFT') continue;
    const latest = current.get(group.entity_type + '\0' + group.entity_key);
    const isPub = latest?.action === 'PUBLISH' && latest.candidate_id === group.selected_candidate_id && latest.draft_revision === group.revision;
    if (isPub) {
     alreadyPublished++;
    } else {
     readyToPublish++;
     root.append(refCard(group, latest));
    }
   }
   if (!readyToPublish) {
    root.append(el('p', 'register-note', alreadyPublished > 0
     ? `All ${alreadyPublished} approved draft records are already published live in the right-hand panel.`
     : 'No un-published approved drafts waiting. Approve drafts in Step 2 above to queue them here.'));
   }
   const shownPublished = r.items.slice(0, 60);
   for (const row of shownPublished) $('reference-current').append(currentCard(row));
   if (r.items.length > 60) {
    $('reference-current').append(el('p', 'register-note', `Showing 60 of ${r.items.length} published/withdrawn records.`));
   }
   if (!r.items.length) $('reference-current').append(el('p', 'register-note', 'No published factory references yet.'));
   const liveCount = [...current.values()].filter(x => x.action === 'PUBLISH').length;
   const withdrawnCount = [...current.values()].filter(x => x.action === 'WITHDRAW').length;
   $('reference-summary').textContent = `Status Summary: ${liveCount} Approved & Live · ${readyToPublish} Draft Ready to Publish · ${withdrawnCount} Withdrawn · ${excluded} Inventory items in Stores queue`;
   feedback('');
  } catch (e) {
   feedback(`Reference catalog unavailable: ${e.message}`, true);
  }
 }
 $('reference-refresh').addEventListener('click', load);
 $('reference-history-toggle').addEventListener('click', () => { history = !history; $('reference-history-toggle').textContent = history ? 'Show current status' : 'Show revision history'; load(); });
 window.addEventListener('agiparel:factory-drafts-updated', load);
 load();
})();
