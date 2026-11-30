// Gate 06.5-B3: versioned onboarding drafts and human-led conflict resolution.
(() => {
 'use strict';
 const find = id => document.getElementById(id);
 const element = (tag, cls, contents) => { const e = document.createElement(tag); if (cls) e.className = cls; if (contents !== undefined) e.textContent = contents; return e; };
 const get = async (url, init = {}) => {
  const response = await fetch(url, { credentials: 'same-origin', headers: { Accept: 'application/json', ...(init.method ? { 'Content-Type': 'application/json' } : {}) }, ...init });
  if (!response.ok) { let detail = `HTTP ${response.status}`; try { const j = await response.json(); detail = j.error || detail; } catch {} throw Error(detail); }
  return response.json();
 };
 const root = find('draft-items'); if (!root) return;
 const message = (text, bad = false) => { const f = find('draft-feedback'); if (f) { f.textContent = text; f.classList.toggle('bad', bad); } };
 const location = source => { const loc = source.source_locator || {}; if (loc.sheet) return `${loc.sheet}, row ${loc.row || '?'}`; if (loc.page) return `page ${loc.page}`; if (loc.row) return `row ${loc.row}`; return `segment ${source.source_ordinal}`; };
 const link = source => { const a = element('a', 'draft-link', `${source.filename} · ${location(source)} ↗`); a.href = `/documents?document=${encodeURIComponent(source.document_id)}&segment=${encodeURIComponent(source.source_ordinal)}`; return a; };
 let truncated = false, allGroups = [], filterType = 'ALL', filterQuery = '', conflictsOnly = false, page = 0;
 const PAGE_SIZE = 40;

 function statusBadgeMeta(decision) {
  switch (decision) {
   case 'VERIFY_DRAFT':
    return { label: 'APPROVED · READY TO PUBLISH', bg: '#dcfce7', color: '#166534' };
   case 'NEEDS_CLARIFICATION':
    return { label: 'WITHDRAWN / HOLD · CLARIFICATION NEEDED', bg: '#fef3c7', color: '#92400e' };
   default:
    return { label: 'DRAFT · PENDING REVIEW', bg: '#e2e8f0', color: '#334155' };
  }
 }

 function ensureFilterBar() {
  if (find('draft-filter-bar')) return;
  const bar = element('div', 'candidate-toolbar'); bar.id = 'draft-filter-bar'; bar.style.margin = '12px 0';
  const search = document.createElement('input'); search.type = 'search'; search.placeholder = 'Filter by machine, skill, material or rate key…'; search.style.flex = '1';
  search.addEventListener('input', () => { filterQuery = search.value.trim().toLowerCase(); page = 0; renderGroups(); });
  const sel = document.createElement('select');
  for (const [v, lbl] of [['ALL', 'All types'], ['MACHINE', 'Machines'], ['SKILL', 'Skills'], ['MATERIAL', 'Materials'], ['RATE', 'Rates']]) {
   const o = element('option', '', lbl); o.value = v; sel.append(o);
  }
  sel.addEventListener('change', () => { filterType = sel.value; page = 0; renderGroups(); });
  const confLabel = element('label', ''); confLabel.style.cssText = 'display:inline-flex;align-items:center;gap:6px;margin:0;cursor:pointer;';
  const confChk = document.createElement('input'); confChk.type = 'checkbox';
  confChk.addEventListener('change', () => { conflictsOnly = confChk.checked; page = 0; renderGroups(); });
  confLabel.append(confChk, document.createTextNode('Show conflicts only'));
  bar.append(search, sel, confLabel);
  root.parentElement.insertBefore(bar, root);
 }

 const build = group => {
  const card = element('article', `draft-card ${group.evidence_state === 'CONFLICT' ? 'draft-conflict' : ''}`);
  const top = element('div', 'draft-top');
  top.append(element('strong', '', `${group.entity_type} · ${group.entity_key}`));
  const badgeInfo = statusBadgeMeta(group.decision);
  const pill = element('span', 'draft-state', badgeInfo.label);
  pill.style.cssText = `background:${badgeInfo.bg};color:${badgeInfo.color};font-weight:700;padding:3px 8px;border-radius:999px;font-size:11px;`;
  top.append(pill);
  card.append(top);

  const description = group.evidence_state === 'CONFLICT'
   ? `${group.distinct_versions} conflicting versions found. Select the authoritative source row below and enter a reason (12+ chars) before approving.`
   : 'Select which uploaded source row represents the active baseline for this record:';
  card.append(element('p', 'draft-help', description));

  const choice = element('div', 'draft-choices'); const options = [];
  for (const source of group.sources) {
   const label = element('label', 'draft-choice'); label.style.cursor = 'pointer';
   const input = document.createElement('input'); input.type = 'radio'; input.name = `review-${group.entity_type}-${group.entity_key}`; input.value = source.candidate_id;
   input.checked = source.candidate_id === (group.selected_candidate_id || group.sources[0].candidate_id); options.push(input);
   const body = element('span', 'draft-choice-body'); const attrs = source.attributes || {};
   body.append(element('strong', 'draft-values', Object.entries(attrs).map(([k, v]) => `${k.replaceAll('_', ' ')}: ${v}`).join(' · ')));
   body.append(link(source));
   label.append(input, body); choice.append(label);
  }
  card.append(choice);

  const state = element('p', 'draft-decision', `Revision ${group.revision} · Source state: ${group.evidence_state.replaceAll('_', ' ')}`);
  card.append(state);
  if (group.decision_note) card.append(element('p', 'draft-help', `Review note: ${group.decision_note}`));

  const note = document.createElement('textarea'); note.className = 'draft-note';
  note.placeholder = group.evidence_state === 'CONFLICT'
   ? 'Required for conflicts: explain which source is authoritative (12+ characters)'
   : 'Optional manager note (or reason if holding/withdrawing)';
  note.maxLength = 1000; note.rows = 2; note.value = group.decision_note || '';
  card.append(note);

  const actions = element('div', 'draft-actions');
  const submit = async (decision) => {
   if (group.evidence_state === 'CONFLICT' && note.value.trim().length < 12) {
    message(`Explain the discrepancy in ${group.entity_key} (at least 12 characters) before saving.`, true);
    note.focus();
    return;
   }
   const candidate = options.find(x => x.checked)?.value;
   if (!candidate) { message('Select a source row first.', true); return; }
   [...actions.querySelectorAll('button')].forEach(b => b.disabled = true);
   try {
    const response = await get('/api/v1/factory-onboarding/draft-masters/review', {
     method: 'POST',
     body: JSON.stringify({
      entity_type: group.entity_type,
      entity_key: group.entity_key,
      candidate_id: candidate,
      decision,
      note: note.value.trim() || (decision === 'VERIFY_DRAFT' ? 'Approved by manager in inline reconciler' : 'Held for clarification'),
      expected_revision: group.revision
     })
    });
    const label = decision === 'VERIFY_DRAFT' ? 'Approved (Draft Verified)' : 'Withdrawn / Held for Clarification';
    message(`✓ ${group.entity_type} ${group.entity_key}: ${label} (revision ${response.revision}).`);
    await load();
    window.dispatchEvent(new Event('agiparel:factory-drafts-updated'));
   } catch (e) {
    message(`Could not save decision: ${e.message}`, true);
    [...actions.querySelectorAll('button')].forEach(b => b.disabled = false);
   }
  };
  const verify = element('button', 'btn primary', 'Approve Draft'); verify.type = 'button'; verify.addEventListener('click', () => submit('VERIFY_DRAFT'));
  const flag = element('button', 'btn secondary', 'Hold / Withdraw Draft'); flag.type = 'button'; flag.addEventListener('click', () => submit('NEEDS_CLARIFICATION'));
  actions.append(verify, flag); card.append(actions);
  return card;
 };

 function renderGroups() {
  ensureFilterBar();
  const filtered = allGroups.filter(g => {
   if (filterType !== 'ALL' && g.entity_type !== filterType) return false;
   if (conflictsOnly && g.evidence_state !== 'CONFLICT') return false;
   if (filterQuery && !`${g.entity_type} ${g.entity_key}`.toLowerCase().includes(filterQuery)) return false;
   return true;
  });
  const totalPages = Math.max(1, Math.ceil(filtered.length / PAGE_SIZE));
  if (page >= totalPages) page = totalPages - 1;
  const slice = filtered.slice(page * PAGE_SIZE, (page + 1) * PAGE_SIZE);
  root.replaceChildren();
  if (!filtered.length) {
   root.append(element('p', 'empty', allGroups.length ? 'No draft records match your current filter.' : 'No factory records staged yet. Upload master CSVs in Chapter 10 and click Sync & Publish All.'));
   return;
  }
  for (const g of slice) root.append(build(g));
  if (totalPages > 1) {
   const pager = element('div', 'draft-actions'); pager.style.gridColumn = '1 / -1';
   const prev = element('button', 'btn secondary', '← Previous page'); prev.type = 'button'; prev.disabled = page === 0; prev.addEventListener('click', () => { page--; renderGroups(); });
   const next = element('button', 'btn secondary', 'Next page →'); next.type = 'button'; next.disabled = page >= totalPages - 1; next.addEventListener('click', () => { page++; renderGroups(); });
   const info = element('span', 'draft-help', `Page ${page + 1} of ${totalPages} (${filtered.length} matching records)`);
   pager.append(prev, info, next); root.append(pager);
  }
 }

 async function load() {
  try {
   const result = await get('/api/v1/factory-onboarding/draft-masters');
   truncated = !!result.truncated; allGroups = result.items || [];
   const conflicts = allGroups.filter(g => g.evidence_state === 'CONFLICT').length;
   const approved = allGroups.filter(g => g.decision === 'VERIFY_DRAFT').length;
   const held = allGroups.filter(g => g.decision === 'NEEDS_CLARIFICATION').length;
   const draft = allGroups.length - approved - held;
   find('draft-count').textContent = `${allGroups.length} total records · ${approved} Approved · ${draft} Draft · ${held} Held/Withdrawn · ${conflicts} Conflicts`;
   renderGroups();
   if (truncated) message('Showing the first 2,500 source rows. Use search and type filters above to review.', true);
  } catch (e) { message(`Cannot load draft review: ${e.message}.`, true); }
 }
 find('refresh-factory-drafts').addEventListener('click', load);
 document.addEventListener('agiparel-factory-evidence-updated', load);
 void load();
})();
