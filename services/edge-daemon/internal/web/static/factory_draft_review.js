(() => {
 'use strict';
 const find = id => document.getElementById(id);
 const el = (tag, cls, txt) => { const e = document.createElement(tag); if (cls) e.className = cls; if (txt !== undefined) e.textContent = txt; return e; };
 const get = async (url, init = {}) => {
  const res = await fetch(url, { credentials: 'same-origin', headers: { Accept: 'application/json', ...(init.method ? { 'Content-Type': 'application/json' } : {}) }, ...init });
  if (!res.ok) { const raw = await res.text(); let d = raw.trim() || `HTTP ${res.status}`; try { const j = JSON.parse(raw); d = j.error || d; } catch {} throw Error(d); }
  return res.json();
 };
 const root = find('draft-items'); if (!root) return;
 const msg = (t, bad = false) => { const f = find('draft-feedback'); if (f) { f.textContent = t; f.classList.toggle('bad', bad); } };
 let allGroups = [], refMap = new Map(), filterType = 'ALL', filterStatus = 'ALL', filterQuery = '', page = 0;
 const PAGE_SIZE = 30;

 function stateOf(g) {
  const ref = refMap.get(g.entity_type + '\0' + g.entity_key);
  if (g.decision === 'NEEDS_CLARIFICATION' || (ref && ref.action === 'WITHDRAW')) {
   return { code: 'WITHDRAWN', label: 'WITHDRAWN', bg: '#fee2e2', color: '#991b1b', ref };
  }
  if (ref && ref.action === 'PUBLISH') {
   return { code: 'APPROVED_LIVE', label: `APPROVED · LIVE`, bg: '#dcfce7', color: '#166534', ref };
  }
  if (g.decision === 'VERIFY_DRAFT') {
   return { code: 'DRAFT', label: 'DRAFT · VERIFIED', bg: '#e0f2fe', color: '#075985', ref };
  }
  return { code: 'DRAFT', label: 'DRAFT', bg: '#e2e8f0', color: '#334155', ref };
 }

 function ensureFilters() {
  if (find('draft-filter-bar')) return;
  const bar = el('div', 'candidate-toolbar'); bar.id = 'draft-filter-bar'; bar.style.margin = '10px 0';
  const search = document.createElement('input'); search.type = 'search'; search.placeholder = 'Search ID or attribute…'; search.style.flex = '1';
  search.addEventListener('input', () => { filterQuery = search.value.trim().toLowerCase(); page = 0; render(); });
  const tSel = document.createElement('select');
  for (const [v, l] of [['ALL', 'All Types'], ['MACHINE', 'Machines'], ['SKILL', 'Skills'], ['RATE', 'OB Rates'], ['MATERIAL', 'Materials']]) {
   const o = el('option', '', l); o.value = v; tSel.append(o);
  }
  tSel.addEventListener('change', () => { filterType = tSel.value; page = 0; render(); });
  const sSel = document.createElement('select');
  for (const [v, l] of [['ALL', 'All Statuses'], ['APPROVED_LIVE', 'Approved · Live'], ['DRAFT', 'Draft'], ['WITHDRAWN', 'Withdrawn']]) {
   const o = el('option', '', l); o.value = v; sSel.append(o);
  }
  sSel.addEventListener('change', () => { filterStatus = sSel.value; page = 0; render(); });
  bar.append(search, tSel, sSel);
  root.parentElement.insertBefore(bar, root);
 }

 const buildCard = g => {
  const st = stateOf(g);
  const card = el('article', 'draft-card');
  const top = el('div', 'draft-top');
  top.append(el('strong', '', `${g.entity_type} · ${g.entity_key}`));
  const pill = el('span', 'draft-state', st.label);
  pill.style.cssText = `background:${st.bg};color:${st.color};font-weight:700;padding:2px 8px;border-radius:999px;font-size:11px;`;
  top.append(pill);
  card.append(top);

  const chosen = g.sources.find(s => s.candidate_id === (g.selected_candidate_id || g.sources[0]?.candidate_id)) || g.sources[0];
  if (chosen) {
   const summary = Object.entries(chosen.attributes || {}).map(([k, v]) => `${k.replaceAll('_', ' ')}: ${v}`).join(' · ');
   const sLink = el('a', 'draft-link', `${chosen.filename || 'Source'} · row ${chosen.source_ordinal || '?'} ↗`); sLink.href = `/documents?document=${encodeURIComponent(chosen.document_id)}&segment=${encodeURIComponent(chosen.source_ordinal || 0)}`; card.append(el('p', 'draft-help', summary), sLink);
  }

  const note = document.createElement('input'); note.type = 'text'; note.placeholder = 'Optional note…'; note.value = g.decision_note || '';
  note.style.cssText = 'width:100%;padding:6px 8px;border:1px solid #cbd5e1;border-radius:6px;margin:6px 0;';
  card.append(note);

  const actions = el('div', 'draft-actions');
  const run = async (mode) => {
   if (!chosen) return;
   const auditNote = note.value.trim().length >= 12 ? note.value.trim() : `${mode === 'APPROVE' ? 'Approved' : 'Withdrawn'} (${g.entity_key})`;
   [...actions.querySelectorAll('button')].forEach(b => b.disabled = true);
   try {
    if (mode === 'APPROVE') {
     const dr = await get('/api/v1/factory-onboarding/draft-masters/review', {
      method: 'POST',
      body: JSON.stringify({ entity_type: g.entity_type, entity_key: g.entity_key, candidate_id: chosen.candidate_id, decision: 'VERIFY_DRAFT', note: auditNote, expected_revision: g.revision })
     });
     if (g.entity_type !== 'MATERIAL') {
      const basis = (chosen.attributes && chosen.attributes.rate_basis) || (g.entity_type === 'RATE' ? 'PIECE' : '');
      await get('/api/v1/factory-onboarding/reference-masters/revise', {
       method: 'POST',
       body: JSON.stringify({ entity_type: g.entity_type, entity_key: g.entity_key, candidate_id: chosen.candidate_id, draft_revision: dr.revision, expected_revision: st.ref?.revision || 0, action: 'PUBLISH', rate_basis: basis, note: auditNote, acknowledged: true })
      });
     }
     msg(`✓ ${g.entity_key} → APPROVED · LIVE`);
    } else {
     await get('/api/v1/factory-onboarding/draft-masters/review', {
      method: 'POST',
      body: JSON.stringify({ entity_type: g.entity_type, entity_key: g.entity_key, candidate_id: chosen.candidate_id, decision: 'NEEDS_CLARIFICATION', note: auditNote, expected_revision: g.revision })
     });
     msg(`✓ ${g.entity_key} → WITHDRAWN`);
    }
    await load();
    window.dispatchEvent(new Event('agiparel:factory-drafts-updated'));
   } catch (e) {
    msg(e.message, true);
    [...actions.querySelectorAll('button')].forEach(b => b.disabled = false);
   }
  };

  const appBtn = el('button', 'btn primary', 'Approve'); appBtn.type = 'button'; appBtn.disabled = st.code === 'APPROVED_LIVE';
  appBtn.onclick = () => run('APPROVE');
  const wdrBtn = el('button', 'btn secondary', 'Withdraw'); wdrBtn.type = 'button'; wdrBtn.disabled = st.code === 'WITHDRAWN';
  wdrBtn.onclick = () => run('WITHDRAW');
  actions.append(appBtn, wdrBtn);
  card.append(actions);
  return card;
 };

 function render() {
  ensureFilters();
  const filtered = allGroups.filter(g => {
   const st = stateOf(g);
   if (filterType !== 'ALL' && g.entity_type !== filterType) return false;
   if (filterStatus !== 'ALL' && st.code !== filterStatus) return false;
   if (filterQuery && !`${g.entity_type} ${g.entity_key}`.toLowerCase().includes(filterQuery)) return false;
   return true;
  });
  const pages = Math.max(1, Math.ceil(filtered.length / PAGE_SIZE));
  if (page >= pages) page = pages - 1;
  root.replaceChildren();
  if (!filtered.length) {
   const note = filterType === 'MATERIAL'
    ? 'Raw materials are managed in the Stores Inventory register (0 items in this list).'
    : 'No master records match the current filter.';
   const emptyBox = el('p', 'empty', note);
   emptyBox.style.cssText = 'grid-column:1 / -1;padding:18px;background:#f8fafc;border:1px dashed #cbd5e1;border-radius:8px;color:#475569;';
   root.append(emptyBox);
   return;
  }
  for (const g of filtered.slice(page * PAGE_SIZE, (page + 1) * PAGE_SIZE)) root.append(buildCard(g));
  if (pages > 1) {
   const pager = el('div', 'draft-actions'); pager.style.gridColumn = '1 / -1';
   const prev = el('button', 'btn secondary', '← Prev'); prev.type = 'button'; prev.disabled = page === 0; prev.onclick = () => { page--; render(); };
   const next = el('button', 'btn secondary', 'Next →'); next.type = 'button'; next.disabled = page >= pages - 1; next.onclick = () => { page++; render(); };
   pager.append(prev, el('span', 'draft-help', `${page + 1} / ${pages} (${filtered.length})`), next);
   root.append(pager);
  }
 }

 async function load() {
  try {
   const [dRes, rRes] = await Promise.all([get('/api/v1/factory-onboarding/draft-masters'), get('/api/v1/factory-onboarding/reference-masters')]);
   allGroups = dRes.items || [];
   refMap = new Map();
   for (const m of (rRes.items || [])) {
    const k = m.entity_type + '\0' + m.entity_key;
    if (!refMap.has(k)) refMap.set(k, m);
   }
   let live = 0, draft = 0, withdrawn = 0;
   for (const g of allGroups) {
    const c = stateOf(g).code;
    if (c === 'APPROVED_LIVE') live++; else if (c === 'WITHDRAWN') withdrawn++; else draft++;
   }
   find('draft-count').textContent = `${live} Approved & Live · ${draft} Draft · ${withdrawn} Withdrawn`;
   render();
  } catch (e) { msg(e.message, true); }
 }
 find('refresh-factory-drafts')?.addEventListener('click', load);
  document.addEventListener('agiparel-factory-evidence-updated', load);
 void load();
})();
