(() => {
 'use strict';
 const el = id => document.getElementById(id);
 let model = null, selected = null, rosterCounts = { machines: 0, workers: 0 };
 const skippedQuestions = new Set();
 const dismissedGaps = new Set();
 let activeQuestion = null;
 const topics = ['Factory', 'Calendar', 'Machines', 'People & skills', 'Costs & rates', 'Materials & stores', 'Quality'];
 const stateText = { CONFIRMED: 'Confirmed · Live', PROVISIONAL: 'Draft' };

 function node(tag, className, text) {
  const x = document.createElement(tag);
  if (className) x.className = className;
  if (text !== undefined) x.textContent = text;
  return x;
 }
 function clear(parent) { if (parent) parent.replaceChildren(); }
 function button(text, handler, cls = 'btn secondary') {
  const b = node('button', cls, text);
  b.type = 'button';
  b.addEventListener('click', handler);
  return b;
 }
 function desc(text) { return node('p', '', text); }

 // 3-Step Wizard Tab Switcher
 if (document.querySelectorAll) {
  const tabs = document.querySelectorAll('.wizard-step');
  const panels = document.querySelectorAll('.step-panel');
  tabs.forEach(tab => {
   tab.addEventListener('click', () => {
    tabs.forEach(t => { t.classList.remove('active'); t.setAttribute('aria-selected', 'false'); });
    panels.forEach(p => { p.hidden = true; });
    tab.classList.add('active');
    tab.setAttribute('aria-selected', 'true');
    const target = el(tab.dataset.step);
    if (target) target.hidden = false;
   });
  });
 }

 async function apiJSON(path, options) {
  const res = await fetch(path, Object.assign({ credentials: 'same-origin', headers: { Accept: 'application/json' } }, options || {}));
  if (!res.ok) { const error = await res.text(); throw new Error(error.slice(0, 200) || `HTTP ${res.status}`); }
  return res.json();
 }

 async function loadPublishedRosterCounts() {
  try {
   const dm = await apiJSON('/api/v1/factory-onboarding/draft-masters');
   const approved = (dm.groups || []).filter(g => g.status === 'APPROVED');
   const uniqueWorkers = new Set(
    approved.filter(g => g.entity_type === 'SKILL').map(g => String(g.entity_key || '').split(':')[0])
   );
   rosterCounts = {
    machines: approved.filter(g => g.entity_type === 'MACHINE').length,
    skills: approved.filter(g => g.entity_type === 'SKILL').length,
    workers: uniqueWorkers.size,
    rates: approved.filter(g => g.entity_type === 'RATE').length
   };
  } catch {
   rosterCounts = { machines: 0, skills: 0, workers: 0, rates: 0 };
  }
 }

 async function importSetupDocument(docId, statusNode) {
  if (!docId) return;
  if (statusNode) statusNode.textContent = 'Importing factory baseline parameters & publishing operational masters…';
  const res = await apiJSON('/api/v1/factory-onboarding/import-document', {
   method: 'POST',
   headers: { 'Content-Type': 'application/json' },
   body: JSON.stringify({ document_id: docId, mode: 'ALL' })
  });
  if (statusNode) statusNode.textContent = `✓ Imported ${res.applied_count} baseline facts into 01 Factory Setup & published to operational masters.`;
  await refresh();
 }

 async function refresh() {
  try {
   const [onboarding] = await Promise.all([
    apiJSON('/api/v1/factory-onboarding'),
    loadPublishedRosterCounts()
   ]);
   model = onboarding;
   const isRosterOrCatalog = n => /^(01_machine|02_workforce|03_operation|04_raw_material)|machine_roster|skills_matrix|operation_bulletin_rates|raw_material_catalog/i.test(n || '');
   const setupDocs = (model.documents || []).filter(d => !isRosterOrCatalog(d.filename) && /factory|setup|onboarding|baseline|\.csv$|\.json$/i.test(d.filename || ''));
   const countFactsForDoc = doc => {
    if (!doc) return (model.facts || []).length;
    const segs = Number(doc.segment_count) || 0;
    return segs > 1 ? segs - 1 : (model.facts || []).length;
   };
   let bar = el('import-setup-doc-bar');
   if (!bar && el('factory-details')) {
    bar = node('div', 'panel-card');
    bar.id = 'import-setup-doc-bar';
    bar.style.cssText = 'background:#f0fdf4;border:1px solid #86efac;border-radius:10px;padding:12px 14px;margin-bottom:14px;display:flex;flex-wrap:wrap;gap:10px;align-items:center;justify-content:space-between;';
    el('factory-details').before(bar);
   }
   if (bar) {
    clear(bar);
    if (!setupDocs.length) {
     bar.hidden = true;
    } else {
     bar.hidden = false;
     const initialCount = countFactsForDoc(setupDocs[0]);
     const left = node('div');
     const titleFile = node('span', '', `${setupDocs[0].filename} (${setupDocs.length} file${setupDocs.length > 1 ? 's' : ''})`);
     left.append(node('strong', '', 'Chapter 10 Uploaded Baseline Available: '), titleFile);
     const st = node('div', 'muted', initialCount > 0
      ? `Populates ${initialCount} baseline fields from the selected file across Chapters 01–10. Click Edit on any field below for authorized manager override.`
      : 'Populates baseline fields from the selected file across Chapters 01–10. Click Edit on any field below for authorized manager override.');
     st.style.fontSize = '12px';
     left.append(st);
     const right = node('div');
     right.style.cssText = 'display:flex;gap:8px;align-items:center;';
     const sel = document.createElement('select');
     sel.style.cssText = 'min-height:34px;padding:4px 8px;border-radius:6px;border:1px solid #cbd5e1;';
     for (const d of setupDocs) {
      const opt = document.createElement('option');
      opt.value = d.id;
      const n = countFactsForDoc(d);
      opt.textContent = n > 0 ? `${d.filename} (${n} fields)` : d.filename;
      sel.append(opt);
     }
     const btn = button(initialCount > 0 ? `Populate ${initialCount} Baseline Facts →` : 'Populate Baseline Facts →', async () => {
      btn.disabled = true;
      try { await importSetupDocument(sel.value, st); }
      catch (err) { st.textContent = `Import error: ${err.message}`; }
      finally { btn.disabled = false; }
     }, 'btn primary');
     sel.addEventListener('change', () => {
      const chosen = setupDocs.find(x => x.id === sel.value);
      const n = countFactsForDoc(chosen);
      if (chosen) titleFile.textContent = `${chosen.filename} (${setupDocs.length} file${setupDocs.length > 1 ? 's' : ''})`;
      btn.textContent = n > 0 ? `Populate ${n} Baseline Facts →` : 'Populate Baseline Facts →';
      st.textContent = n > 0
       ? `Populates ${n} baseline fields from the selected file across Chapters 01–10. Click Edit on any field below for authorized manager override.`
       : 'Populates baseline fields from the selected file across Chapters 01–10. Click Edit on any field below for authorized manager override.';
     });
     right.append(sel, btn);
     bar.append(left, right);
    }
   }
   render();
  } catch (err) {
   el('next-question').textContent = 'Unable to load factory setup. Check database connection.';
   el('readiness').textContent = `Cannot load factory readiness: ${err.message}`;
  }
 }

 function render() {
  const known = model.known_fields || 0, total = model.total_fields || 1;
  el('progress-value').textContent = `${model.confirmed_fields || 0} / ${total}`;
  el('progress-bar').style.width = `${100 * (model.confirmed_fields || 0) / total}%`;
  el('progress-description').textContent = `${known} entered · ${model.confirmed_fields || 0} live`;
  el('fact-count').textContent = `${model.confirmed_fields || 0} of ${total} confirmed`;
  renderQuestion();
  renderReconciliationBanner();
  renderReadiness();
  renderTopics();
  renderDocuments();
 }

 function renderQuestion() {
  const questions = model.next_questions || [];
  activeQuestion = questions.find(q => !skippedQuestions.has(q.field_key)) || null;
  const answer = el('answer-next'), skip = el('skip-next');
  if (activeQuestion) {
   el('next-question').textContent = activeQuestion.question;
   answer.textContent = model.facts[activeQuestion.field_key] ? 'Confirm answer' : 'Add answer';
   answer.disabled = false;
   skip.textContent = 'Skip for now';
   skip.disabled = false;
  } else if (questions.length) {
   el('next-question').textContent = 'You skipped the remaining questions for now.';
   answer.disabled = true;
   skip.textContent = 'Review skipped questions';
   skip.disabled = false;
  } else {
   el('next-question').textContent = 'All baseline details are on file. Click any saved item below only if you need to correct it.';
   answer.disabled = true;
   skip.textContent = 'All basics complete';
   skip.disabled = true;
  }
 }

 async function quickUpdateFact(fieldKey, newValue, note) {
  const old = model.facts[fieldKey] || {};
  await apiJSON('/api/v1/factory-onboarding/facts', {
   method: 'POST',
   headers: { 'Content-Type': 'application/json' },
   body: JSON.stringify({
    field_key: fieldKey,
    value: String(newValue),
    state: 'CONFIRMED',
    source_document_id: old.source_document_id || '',
    note: note || 'Aligned with uploaded factory CSV roster',
    expected_revision: old.revision || 0
   })
  });
  await refresh();
 }

 function renderReconciliationBanner() {
  const step1 = el('step-1');
  if (!step1) return;
  let host = el('roster-reconcile-banner');
  if (!host) {
   host = node('div', '');
   host.id = 'roster-reconcile-banner';
   const detailsSection = el('factory-details');
   step1.insertBefore(host, detailsSection);
  }
  clear(host);

  const gaps = [];
  const declaredMachines = Number(model.facts['machines.sewing_count']?.value || 0);
  if (rosterCounts.machines > 0 && declaredMachines !== rosterCounts.machines && !dismissedGaps.has('machines.sewing_count')) {
   gaps.push({
    key: 'machines.sewing_count',
    label: declaredMachines
     ? `Machine roster CSV has ${rosterCounts.machines} machines, while Step 1 says ${declaredMachines}.`
     : `Machine roster CSV has ${rosterCounts.machines} machines ready to apply.`,
    csvVal: rosterCounts.machines,
    manualVal: declaredMachines
   });
  }
  const declaredWorkers = Number(model.facts['workforce.headcount']?.value || 0);
  if (rosterCounts.workers > 0 && declaredWorkers !== rosterCounts.workers && !dismissedGaps.has('workforce.headcount')) {
   gaps.push({
    key: 'workforce.headcount',
    label: declaredWorkers
     ? `Workforce CSV has ${rosterCounts.workers} operators, while Step 1 says ${declaredWorkers}.`
     : `Workforce CSV has ${rosterCounts.workers} operators ready to apply.`,
    csvVal: rosterCounts.workers,
    manualVal: declaredWorkers
   });
  }

  for (const g of gaps) {
   const banner = node('div', 'compact-banner');
   banner.style.background = '#fffbeb';
   banner.style.borderColor = '#f59e0b';
   const copy = node('div');
   copy.append(
    node('span', 'section-kicker', 'ROSTER CHECK'),
    node('p', '', g.label)
   );
   copy.lastChild.style.margin = '4px 0 0';
   copy.lastChild.style.fontWeight = '600';

   const actions = node('div', 'next-question-actions');
   actions.append(
    button(`Use CSV (${g.csvVal})`, async () => {
     await quickUpdateFact(g.key, g.csvVal);
    }, 'btn primary'),
    button(g.manualVal ? `Keep ${g.manualVal}` : 'Dismiss', () => {
     dismissedGaps.add(g.key);
     renderReconciliationBanner();
    })
   );
   banner.append(copy, actions);
   host.append(banner);
  }
 }

 function renderReadiness() {
  const parent = el('readiness'); clear(parent);
  const fVal = k => (model.facts && model.facts[k] && model.facts[k].value) ? String(model.facts[k].value).trim() : '';
  const numVal = k => { const v = parseFloat(fVal(k).replace(/[^0-9.]/g, '')); return Number.isFinite(v) ? v : 0; };
  const shiftPattern = fVal('workforce.shifts');
  const shiftHrs = numVal('calendar.shift_hours');
  const workdays = numVal('calendar.workdays_week');
  const headcount = numVal('workforce.headcount');
  const sewingCount = numVal('machines.sewing_count');
  const liveMachines = rosterCounts.machines || sewingCount;
  const liveOperators = rosterCounts.workers || headcount;
  const liveSkills = rosterCounts.skills || 0;
  const liveRates = rosterCounts.rates || 0;
  const dailyMins = (liveOperators && shiftHrs) ? Math.round(liveOperators * shiftHrs * 60) : 0;
  const currency = fVal('costs.currency') || 'USD';
  const laborRate = fVal('costs.labor_rate');
  const overheadRate = fVal('costs.overhead_rate');
  const matCats = fVal('materials.categories');
  const stockStatus = fVal('materials.stock_status');
  const matDoc = (model.documents || []).find(d => /04_raw_material|raw_material_catalog/i.test(d.filename || ''));
  const matSkus = matDoc && matDoc.segment_count > 1 ? matDoc.segment_count - 1 : 0;

  const concreteMetrics = {
   capacity_baseline: [
    `${liveMachines} live machines (${sewingCount || liveMachines} baseline sewing) · ${liveOperators} operators (${liveSkills} skill assignments)`,
    `${shiftPattern || 'Configured shifts'} · ${shiftHrs || 8} hrs/shift · ${workdays || 6} days/week`,
    dailyMins ? `${dailyMins.toLocaleString()} available operator-minutes / shift` : null
   ].filter(Boolean),
   costing_baseline: [
    laborRate ? `Direct labor: ${laborRate} ${currency}/hr` : null,
    overheadRate ? `Factory overhead: ${overheadRate} ${currency}/hr` : null,
    liveRates ? `${liveRates} approved Operation Bulletin (OB) standard rate rows` : null
   ].filter(Boolean),
   material_baseline: [
    matSkus ? `${matSkus} cataloged raw material SKUs in Stores` : null,
    matCats ? `Categories: ${matCats}` : null,
    stockStatus ? `Opening inventory status: ${stockStatus}` : null
   ].filter(Boolean)
  };

  const areas = new Set(['capacity_baseline', 'costing_baseline', 'material_baseline']);
  for (const r of model.readiness.filter(item => areas.has(item.key))) {
   const ok = r.status === 'FOUNDATION_PRESENT';
   const c = node('article', `readiness-card ${ok ? 'ok' : 'review'}`);
   c.append(node('span', 'status', ok ? 'LIVE' : 'NEEDS INPUT'), node('strong', '', r.label.replace(/^Draft\s+/i, 'Live ')));
   if (r.missing.length) {
    const list = node('ul');
    for (const missing of r.missing) list.append(node('li', '', missing));
    c.append(list);
   } else {
    const metrics = concreteMetrics[r.key] || [];
    const ul = node('ul');
    ul.style.cssText = 'margin:8px 0 0;padding-left:18px;color:#1e293b;font-size:13px;line-height:1.55;';
    for (const line of metrics) ul.append(node('li', '', line));
    c.append(ul);
   }
   parent.append(c);
  }
 }

 function renderFactRow(spec, f) {
  const row = node('div', 'fact-row');
  const left = node('div');
  left.append(
   node('div', 'label', spec.label),
   node('span', 'value', f ? f.value + (spec.unit ? ` ${spec.unit}` : '') : 'Not set')
  );
  if (f) {
   left.append(node('span', `state ${f.state === 'PROVISIONAL' ? 'provisional' : ''}`, stateText[f.state] || f.state));
   const source = model.documents.find(d => d.id === f.source_document_id);
   left.append(node('small', 'fact-source', `Rev ${f.revision} · ${source ? source.filename : (f.source_document_id ? 'Source attached' : 'On file')}`));
  }
  row.append(left, button(f ? 'Correct' : 'Add', () => openEdit(spec)));
  return row;
 }

 function renderTopics() {
  const host = el('topics'); clear(host);
  const missingSpecs = [];
  const confirmedSpecs = [];

  for (const name of topics) {
   for (const spec of model.fields.filter(f => f.group === name)) {
    const f = model.facts[spec.key];
    if (f && f.state === 'CONFIRMED') confirmedSpecs.push({ spec, f });
    else missingSpecs.push({ spec, f });
   }
  }

  // 1. Primary focus: Only show remaining details still needing input or confirmation
  if (missingSpecs.length > 0) {
   const pendingPanel = node('details', 'topic');
   pendingPanel.open = true;
   const header = node('summary', 'topic-header');
   header.append(
    node('strong', '', 'Remaining details needed'),
    node('span', '', `${missingSpecs.length} remaining`)
   );
   pendingPanel.append(header);
   for (const { spec, f } of missingSpecs) {
    pendingPanel.append(renderFactRow(spec, f));
   }
   host.append(pendingPanel);
  }

  // 2. Compact reference: Collapse already-confirmed items so user never has to re-enter them
  if (confirmedSpecs.length > 0) {
   const savedPanel = node('details', 'topic');
   savedPanel.open = missingSpecs.length === 0;
   const header = node('summary', 'topic-header');
   header.append(
    node('strong', '', 'Already on file (click to review or correct)'),
    node('span', '', `${confirmedSpecs.length} live`)
   );
   savedPanel.append(header);
   for (const { spec, f } of confirmedSpecs) {
    savedPanel.append(renderFactRow(spec, f));
   }
   host.append(savedPanel);
  }
 }

 function renderDocuments() {
  const host = el('documents'); clear(host);
  if (!model.documents.length) { host.append(node('p', 'empty', 'No documents uploaded yet.')); return; }
  for (const d of model.documents) {
   const item = node('article', 'doc-row');
   const body = node('div', 'doc-body');
   body.append(node('strong', '', d.filename), node('small', '', `${d.status} · ${d.reason}`));
   const link = node('a', '', 'Open →'); link.href = '/documents#review-submit';
   item.append(body, node('span', 'doc-pill', d.suggested_area), link);
   host.append(item);
  }
 }

 function openEdit(spec) {
  selected = spec;
  const old = model.facts[spec.key] || {};
  el('dialog-title').textContent = spec.label;
  el('dialog-help').textContent = spec.help + (spec.unit ? ` (${spec.unit})` : '');
  const host = el('value-host'); clear(host);

  let input;
  if (spec.kind === 'CHOICE') {
   input = node('select');
   for (const [value, label] of [['UNKNOWN', 'Not yet counted'], ['ESTIMATED', 'Estimated'], ['COUNTED', 'Physically counted'], ['INSPECTED', 'Counted & inspected']]) {
    const opt = node('option', '', label); opt.value = value; input.append(opt);
   }
   input.value = old.value || 'UNKNOWN';
  } else if (spec.kind === 'TEXT' && (spec.key.endsWith('skills') || spec.key.endsWith('capabilities') || spec.key.endsWith('categories') || spec.key.endsWith('maintenance') || spec.key.endsWith('product_types') || spec.key.endsWith('inspection_policy'))) {
   input = node('textarea'); input.rows = 2; input.value = old.value || '';
  } else {
   input = node('input');
   input.type = spec.kind === 'INTEGER' ? 'number' : 'text';
   input.value = old.value || '';
   input.autocomplete = 'off';
   if (spec.kind === 'INTEGER') { input.min = '0'; input.step = '1'; }
   if (spec.kind === 'DECIMAL') { input.inputMode = 'decimal'; }
  }
  input.id = 'fact-value'; input.name = 'fact-value'; input.required = true; input.maxLength = 2000;
  host.append(input);

  el('fact-state').value = old.state || 'CONFIRMED';

  const sources = el('fact-source'); sources.replaceChildren();
  const none = node('option', '', 'Manual entry'); none.value = ''; sources.append(none);
  for (const d of model.documents) {
   const opt = node('option', '', d.filename); opt.value = d.id; sources.append(opt);
  }
  if (old.source_document_id && !model.documents.some(d => d.id === old.source_document_id)) {
   const retained = node('option', '', `Attached file · ${old.source_document_id}`);
   retained.value = old.source_document_id; sources.append(retained);
  }
  sources.value = old.source_document_id || '';
  el('fact-note').value = old.note || '';
  el('dialog-error').hidden = true;
  el('edit-dialog').showModal();
  input.focus();
 }

 function closeDialog() { el('edit-dialog').close(); }

 async function save(event) {
  event.preventDefault();
  if (!selected) return;
  const old = model.facts[selected.key] || {};
  const body = {
   field_key: selected.key,
   value: el('fact-value').value,
   state: el('fact-state').value,
   source_document_id: el('fact-source').value,
   note: el('fact-note').value,
   expected_revision: old.revision || 0
  };
  const submit = el('save-fact'); submit.disabled = true;
  try {
   await apiJSON('/api/v1/factory-onboarding/facts', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body)
   });
   closeDialog();
   await refresh();
  } catch (err) {
   el('dialog-error').textContent = `Could not save: ${err.message}`;
   el('dialog-error').hidden = false;
  } finally {
   submit.disabled = false;
  }
 }

 // Wire Step 2 One-Click Sync & Publish All button
 const reconcileAllBtn = el('reconcile-all-btn');
 if (reconcileAllBtn) {
  reconcileAllBtn.addEventListener('click', async () => {
   reconcileAllBtn.disabled = true;
   const statusEl = el('reconcile-all-status');
   if (statusEl) statusEl.textContent = 'Scanning uploaded factory files and publishing to operational masters…';
   try {
    const out = await apiJSON('/api/v1/factory-onboarding/reconcile-all', { method: 'POST' });
    const pub = out.operational_published || {};
    if (statusEl) {
     statusEl.textContent = `Synced ${out.documents_scanned} files · ${pub.machines_published || 0} machines, ${pub.workers_published || 0} workers, and cost rates live for Chapters 02–10.`;
    }
    await refresh();
    void updateBadge();
   } catch (err) {
    if (statusEl) statusEl.textContent = `Sync error: ${err.message}`;
   } finally {
    reconcileAllBtn.disabled = false;
   }
  });
 }

 const approvals = el('approval-dialog');
 if (new URLSearchParams(window.location.search).get('advanced-review') === '1') {
  document.addEventListener('DOMContentLoaded', () => { if (!approvals.open) approvals.showModal(); }, { once: true });
 }
 el('approval-close').addEventListener('click', () => approvals.close());
 const inlineTrigger = el('open-inline-review');
 if (inlineTrigger) {
  inlineTrigger.addEventListener('click', e => {
   e.preventDefault(); e.stopPropagation();
   if (!approvals.open) approvals.showModal();
  });
 }

 const sourceFilter = el('fact-source-filter');
 if (sourceFilter) {
  sourceFilter.addEventListener('input', () => {
   const q = sourceFilter.value.trim().toLowerCase();
   for (const opt of el('fact-source').options) {
    if (!opt.value) continue;
    opt.hidden = Boolean(q) && !opt.textContent.toLowerCase().includes(q) && !opt.value.toLowerCase().includes(q);
   }
  });
 }

 const badge = el('approval-count');
 async function updateBadge() {
  try {
   const response = await apiJSON('/api/v1/factory-onboarding/approvals/pending');
   const count = response.pending_records;
   badge.textContent = String(count);
   badge.hidden = count === 0;
   badge.setAttribute('aria-label', `${count} records awaiting review`);
  } catch { badge.hidden = true; }
 }
 document.addEventListener('visibilitychange', () => { if (!document.hidden) void updateBadge(); });
 void updateBadge();

 el('answer-next').addEventListener('click', () => {
  if (!activeQuestion || !model) return;
  const spec = model.fields.find(f => f.key === activeQuestion.field_key);
  if (spec) openEdit(spec);
 });
 el('skip-next').addEventListener('click', () => {
  if (activeQuestion) skippedQuestions.add(activeQuestion.field_key);
  else skippedQuestions.clear();
  if (model) renderQuestion();
 });
 el('close-dialog').addEventListener('click', closeDialog);
 el('cancel-dialog').addEventListener('click', closeDialog);
 el('fact-form').addEventListener('submit', save);
 document.addEventListener('agiparel-factory-evidence-updated', refresh);
 refresh();
})();

 if (el('activate-go-live')) {
  el('activate-go-live').addEventListener('click', async () => {
   const btn = el('activate-go-live');
   const sum = el('go-live-summary');
   btn.disabled = true;
   if (sum) sum.textContent = 'Synchronizing confirmed factory basics and approved rosters to live Costing, Planning, and Sewing…';
   try {
    const res = await apiJSON('/api/v1/factory-onboarding/reconcile-all', {
     method: 'POST',
     headers: { 'Content-Type': 'application/json' },
     body: JSON.stringify({})
    });
    await refresh();
    const mCount = res.published_machines ?? rosterCounts.machines ?? 0;
    const wCount = res.published_workers ?? rosterCounts.workers ?? 0;
    if (sum) {
     sum.style.color = '#166534';
     sum.textContent = `✓ Live baseline active: ${model.confirmed_fields || 0} confirmed parameters, ${mCount} machines, and ${wCount} operators synchronized to Costing, Planning, and Sewing.`;
    }
   } catch (err) {
    if (sum) { sum.style.color = '#b91c1c'; sum.textContent = `Activation error: ${err.message}`; }
   } finally {
    btn.disabled = false;
   }
  });
 }
