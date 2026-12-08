// Author: Sunil Jain, CyberinQ LLC
// Interactive Operation Breakdown (OB) Bulletin UI — mirrors & upgrades customer IE PDF format.
(function () {
  'use strict';

  const STANDARD_SECTIONS = [
    'Back Section',
    'Front Section',
    'Waist Band Section',
    'Assembly',
    'Finishing & Packing'
  ];

  const STANDARD_MACHINES = [
    'SNLS', 'SNCS', 'SNEC', 'DNCS', 'DNLS',
    '3T O/L', '4T O/L', '5T O/L',
    '2T F/L', '3T F/L', '4T F/L', '5T F/L',
    'KANSAI', 'BARTACK', 'BUTTON HOLE', 'BUTTON STITCH',
    'APW', 'BLIND STITCH', 'KEY HOLE', 'SPOT TACK', 'SNAP'
  ];

  const STANDARD_MANUAL = ['HELPER', 'I-TABLE', 'CHECKER'];
  const ALL_MACHINE_OPTIONS = [...STANDARD_MACHINES, 'FUSING', ...STANDARD_MANUAL];

  const $ = (id) => document.getElementById(id);

  function normalizeIEMachineType(raw) {
    const u = String(raw || '').toUpperCase().replace(/_/g, ' ').replace(/\s+/g, ' ').trim();
    const map = {
      '': 'SNLS',
      'SINGLE NEEDLE LOCKSTITCH': 'SNLS',
      'SINGLE NEEDLE': 'SNLS',
      'LOCKSTITCH': 'SNLS',
      'SINGLE NEEDLE CHAINSTITCH': 'SNCS',
      'SINGLE NEEDLE EDGE CUTTER': 'SNEC',
      'DOUBLE NEEDLE CHAINSTITCH': 'DNCS',
      'DOUBLE NEEDLE LOCKSTITCH': 'DNLS',
      '3T OL': '3T O/L',
      'OVERLOCK 3 THREAD': '3T O/L',
      '4T OL': '4T O/L',
      'OVERLOCK 4 THREAD': '4T O/L',
      'OVERLOCK': '4T O/L',
      '5T OL': '5T O/L',
      'OVERLOCK 5 THREAD': '5T O/L',
      'FLATLOCK INTERLOCK': '4T F/L',
      'FLATLOCK': '4T F/L',
      'BAR TACK': 'BARTACK',
      'BUTTONHOLE': 'BUTTON HOLE',
      'BUTTONHOLE INDEXER': 'KEY HOLE',
      'KEYHOLE': 'KEY HOLE',
      'BUTTON SEWER': 'BUTTON STITCH',
      'BLINDSTITCH': 'BLIND STITCH',
      'FUSING PRESS': 'FUSING',
      'GRAVITY STEAM PRESS': 'I-TABLE',
      'STEAM PRESS': 'I-TABLE',
      'PRESS': 'I-TABLE',
      'IRON TABLE': 'I-TABLE',
      'ITABLE': 'I-TABLE',
      'MANUAL': 'HELPER',
      'MANUAL HELPER': 'HELPER',
      'QC': 'CHECKER',
      'QC CHECKER': 'CHECKER'
    };
    return map[u] || u;
  }

  function canonicalClassForIE(ie) {
    const m = normalizeIEMachineType(ie);
    if (['SNLS', 'SNCS', 'SNEC', 'APW'].includes(m)) return 'SINGLE_NEEDLE_LOCKSTITCH';
    if (['DNLS', 'DNCS', 'KANSAI'].includes(m)) return 'DOUBLE_NEEDLE_LOCKSTITCH';
    if (m === '3T O/L') return 'OVERLOCK_3_THREAD';
    if (m === '4T O/L') return 'OVERLOCK_4_THREAD';
    if (m === '5T O/L') return 'OVERLOCK_5_THREAD';
    if (['2T F/L', '3T F/L', '4T F/L', '5T F/L', 'BLIND STITCH'].includes(m)) return 'FLATLOCK_INTERLOCK';
    if (['BARTACK', 'SPOT TACK'].includes(m)) return 'BARTACK';
    if (['BUTTON HOLE', 'KEY HOLE'].includes(m)) return 'BUTTONHOLE_INDEXER';
    if (['BUTTON STITCH', 'SNAP'].includes(m)) return 'BUTTON_SEWER';
    if (m === 'FUSING') return 'FUSING_PRESS';
    if (m === 'I-TABLE') return 'GRAVITY_STEAM_PRESS';
    if (m === 'HELPER') return 'MANUAL_HELPER';
    if (m === 'CHECKER') return 'QC_CHECKER';
    return m.replace(/\s+/g, '_');
  }

  function isManual(mt) {
    return STANDARD_MANUAL.includes(normalizeIEMachineType(mt));
  }

  function round2(v) { return Math.round((Number(v) || 0) * 100) / 100; }
  function round1(v) { return Math.round((Number(v) || 0) * 10) / 10; }

  // Client-side IE engine — exact formula parity with operation_bulletin_v59.go
  function computeBulletin(ops, shiftMin, effPct, plannedTarget, ownedByCanonical) {
    const sMin = Number(shiftMin) > 0 ? Number(shiftMin) : 480;
    const ePct = Number(effPct) > 0 ? Number(effPct) : 100;
    const effShift = sMin * (ePct / 100);
    const pTarget = Number(plannedTarget) > 0 ? Math.round(Number(plannedTarget)) : 0;

    const secCounts = {};
    let totalSAM = 0, machineSAM = 0, manualSAM = 0;
    let machineWS = 0, helperWS = 0, pressWS = 0, checkerWS = 0, totalWS = 0;

    const cleaned = (ops || []).map((raw, idx) => {
      const sec = String(raw.section || 'Assembly').trim() || 'Assembly';
      secCounts[sec] = (secCounts[sec] || 0) + 1;
      const mt = normalizeIEMachineType(raw.machine_type || raw.machine_class || 'SNLS');
      const sam = Math.max(0, round2(Number(raw.sam) || 0));
      const ws = Math.max(0, round2(Number(raw.no_of_ws) > 0 ? Number(raw.no_of_ws) : 1));
      const freq = Math.max(1, Math.round(Number(raw.frequency) || 1));
      const grade = ['A', 'B', 'C'].includes(String(raw.skill_grade || '').toUpperCase())
        ? String(raw.skill_grade).toUpperCase()
        : 'B';
      totalSAM += sam;
      totalWS += ws;
      if (mt === 'HELPER') { manualSAM += sam; helperWS += ws; }
      else if (mt === 'I-TABLE') { manualSAM += sam; pressWS += ws; }
      else if (mt === 'CHECKER') { manualSAM += sam; checkerWS += ws; }
      else { machineSAM += sam; machineWS += ws; }
      return {
        ...raw,
        section: sec,
        sl_no: secCounts[sec],
        operation_id: String(raw.operation_id || `OP-${String(idx + 1).padStart(3, '0')}`).trim(),
        description: String(raw.description || '').trim(),
        frequency: freq,
        machine_type: mt,
        canonical_machine_class: canonicalClassForIE(mt),
        skill_grade: grade,
        sam,
        no_of_ws: ws,
        operator_id: String(raw.operator_id || '').trim(),
        workstation_id: String(raw.workstation_id || '').trim(),
        reader_id: String(raw.reader_id || '').trim(),
        track_bundle_alone: !!raw.track_bundle_alone,
        track_bundle_with_bundle: !!raw.track_bundle_with_bundle,
        track_single_pc: !!raw.track_single_pc,
        track_validate: !!raw.track_validate,
        is_bottleneck: false
      };
    });

    const directWS = machineWS + helperWS + pressWS;
    let rawPitch = 0;
    if (pTarget > 0) rawPitch = effShift / pTarget;
    else if (directWS > 0 && totalSAM > 0) rawPitch = totalSAM / directWS;

    let peakTarget = 0;
    if (pTarget > 0) peakTarget = pTarget;
    else if (rawPitch > 0) peakTarget = Math.round(effShift / rawPitch);

    const peakPcsPerMc = machineWS > 0 && peakTarget > 0 ? Math.round(peakTarget / machineWS) : 0;

    let totalCalcOps = 0;
    let bnIdx = -1;
    let maxCycle = 0;
    const machWS = {};
    const machSAM = {};
    const extraMach = new Set();
    const secOrder = [];
    const secMap = {};

    cleaned.forEach((op, idx) => {
      if (op.sam > 0 && rawPitch > 0) {
        op.no_of_operators = round1(op.sam / rawPitch);
        totalCalcOps += op.sam / rawPitch;
      } else {
        op.no_of_operators = 0;
      }
      if (op.sam > 0) {
        op.target_per_hr = Math.round(60 / op.sam);
        op.target_per_day = Math.round((effShift / op.sam) * op.no_of_ws);
        op.cycle_time_per_ws = op.no_of_ws > 0 ? round2(op.sam / op.no_of_ws) : 0;
        if (op.machine_type !== 'CHECKER' && op.no_of_ws > 0 && (op.sam / op.no_of_ws) > maxCycle) {
          maxCycle = op.sam / op.no_of_ws;
          bnIdx = idx;
        }
      } else {
        op.target_per_hr = 0;
        op.target_per_day = peakTarget;
        op.cycle_time_per_ws = 0;
      }

      machWS[op.machine_type] = (machWS[op.machine_type] || 0) + op.no_of_ws;
      machSAM[op.machine_type] = (machSAM[op.machine_type] || 0) + op.sam;
      if (!isManual(op.machine_type) && !STANDARD_MACHINES.includes(op.machine_type)) {
        extraMach.add(op.machine_type);
      }

      if (!secMap[op.section]) {
        secMap[op.section] = { section: op.section, op_count: 0, total_sam: 0, total_ws: 0, machine_sam: 0, manual_sam: 0 };
        secOrder.push(op.section);
      }
      const sr = secMap[op.section];
      sr.op_count += 1;
      sr.total_sam += op.sam;
      sr.total_ws += op.no_of_ws;
      if (isManual(op.machine_type)) sr.manual_sam += op.sam;
      else sr.machine_sam += op.sam;
    });

    let bnOp = '', bnDesc = '';
    if (bnIdx >= 0) {
      cleaned[bnIdx].is_bottleneck = true;
      bnOp = cleaned[bnIdx].operation_id;
      bnDesc = cleaned[bnIdx].description;
    }

    const balanceEff = directWS > 0 && maxCycle > 0 && totalSAM > 0
      ? round1((totalSAM / (directWS * maxCycle)) * 100)
      : 0;

    const allMach = [...STANDARD_MACHINES, ...Array.from(extraMach).sort()];
    const hasRoster = ownedByCanonical && Object.keys(ownedByCanonical).length > 0;
    const machinerySummary = allMach.map((mt, i) => {
      const canon = canonicalClassForIE(mt);
      const owned = hasRoster ? (ownedByCanonical[mt] ?? ownedByCanonical[canon] ?? 0) : 0;
      const reqWS = round2(machWS[mt] || 0);
      const reqInt = Math.ceil(reqWS - 1e-9);
      const gap = reqInt > 0 && hasRoster ? (owned - reqInt) : 0;
      return { sl_no: i + 1, machine_type: mt, canonical_type: canon, no_of_machines: reqWS, sam: round2(machSAM[mt] || 0), owned_count: owned, gap };
    });

    const manualSummary = STANDARD_MANUAL.map((cat, i) => ({
      sl_no: i + 1, category: cat, no_of_workers: round2(machWS[cat] || 0), sam: round2(machSAM[cat] || 0)
    }));

    const sectionSummary = secOrder.map((k) => {
      const sr = secMap[k];
      return {
        section: sr.section,
        op_count: sr.op_count,
        total_sam: round2(sr.total_sam),
        total_ws: round2(sr.total_ws),
        machine_sam: round2(sr.machine_sam),
        manual_sam: round2(sr.manual_sam)
      };
    });

    return {
      operations: cleaned,
      summary: {
        total_sam: round2(totalSAM),
        machine_sam: round2(machineSAM),
        manual_sam: round2(manualSAM),
        basic_pitch_time: round2(rawPitch),
        peak_target: peakTarget,
        peak_pcs_per_mc: peakPcsPerMc,
        no_of_operators: Math.round(machineWS),
        no_of_helpers: Math.round(helperWS),
        no_of_press_men: Math.round(pressWS),
        no_of_checkers: Math.round(checkerWS),
        total_manpower: Math.round(totalWS),
        machine_ws_total: round2(machineWS),
        manual_ws_total: round2(helperWS + pressWS + checkerWS),
        direct_manpower_ws: round2(directWS),
        total_calc_operators: round2(totalCalcOps),
        total_ws_total: round2(totalWS),
        effective_shift_minutes: round2(effShift),
        line_balance_eff_pct: balanceEff,
        bottleneck_operation_id: bnOp,
        bottleneck_description: bnDesc,
        bottleneck_cycle_time: round2(maxCycle),
        machinery_summary: machinerySummary,
        manual_summary: manualSummary,
        section_summary: sectionSummary
      }
    };
  }

  function exportToCSV(doc, ownedByCanonical) {
    const { operations, summary } = computeBulletin(
      doc.operations, doc.shift_minutes, doc.target_efficiency_pct, doc.planned_target_per_day, ownedByCanonical || null
    );
    const esc = (v) => {
      const s = String(v ?? '');
      return /[",\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
    };
    const lines = [
      ['OPERATION BREAKDOWN', doc.style_code, doc.po_number, `v${doc.version_no || 1}`, doc.status || 'DRAFT'].map(esc).join(','),
      ['Buyer', doc.buyer, 'Ref #', doc.ref_no, 'Size Range', doc.size_range, 'Fabric', doc.fabric].map(esc).join(','),
      ['Total SAM', summary.total_sam.toFixed(2), 'Machine SAM', summary.machine_sam.toFixed(2), 'Manual SAM', summary.manual_sam.toFixed(2), 'Basic Pitch', summary.basic_pitch_time.toFixed(2), 'Peak Target', summary.peak_target, 'Total Manpower', summary.total_manpower].map(esc).join(','),
      '',
      ['Section', 'Sl #', 'Operator ID', 'W/S ID', 'Op ID', 'Operation Description', 'Freq', 'Reader ID', 'Machine Type', 'Skill', 'SAM', 'No. of Ops', 'No. of W/S', 'Target / Hr', 'Target / Day', 'Bundle Alone', 'Bundle + Bundle', 'Single Pc', 'Validate'].map(esc).join(',')
    ];
    for (const op of operations) {
      lines.push([
        op.section, op.sl_no, op.operator_id, op.workstation_id, op.operation_id, op.description,
        op.frequency, op.reader_id, op.machine_type, op.skill_grade,
        op.sam.toFixed(2), op.no_of_operators.toFixed(1), op.no_of_ws.toFixed(2),
        op.target_per_hr, op.target_per_day,
        op.track_bundle_alone ? 'Y' : '', op.track_bundle_with_bundle ? 'Y' : '',
        op.track_single_pc ? 'Y' : '', op.track_validate ? 'Y' : ''
      ].map(esc).join(','));
    }
    lines.push('');
    lines.push(['MACHINERY REQUIREMENT', 'Sl #', 'Machine Type', 'No. of Machines', 'SAM', 'Owned', 'Gap'].map(esc).join(','));
    for (const m of summary.machinery_summary) {
      if (m.no_of_machines > 0 || m.sam > 0) {
        lines.push(['', m.sl_no, m.machine_type, m.no_of_machines.toFixed(2), m.sam.toFixed(2), m.owned_count, m.gap].map(esc).join(','));
      }
    }
    lines.push(['', '', 'TOTAL', summary.machine_ws_total.toFixed(2), summary.machine_sam.toFixed(2), '', ''].map(esc).join(','));
    lines.push('');
    lines.push(['MANUAL WORK', 'Sl #', 'Category', 'No. of Workers', 'SAM'].map(esc).join(','));
    for (const mw of summary.manual_summary) {
      lines.push(['', mw.sl_no, mw.category, mw.no_of_workers.toFixed(2), mw.sam.toFixed(2)].map(esc).join(','));
    }
    lines.push(['', '', 'TOTAL', summary.manual_ws_total.toFixed(2), summary.manual_sam.toFixed(2)].map(esc).join(','));
    return lines.join('\n');
  }

  function sanitizeCanonicalID(raw, fallback) {
    const cleaned = String(raw || '').trim().replace(/[^A-Za-z0-9_-]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 64);
    if (/^[A-Za-z0-9_-]{2,64}$/.test(cleaned)) return cleaned;
    return fallback;
  }

  function buildAssignedOBPayload(doc, opts) {
    const o = opts || {};
    const { operations, summary } = computeBulletin(
      doc.operations, doc.shift_minutes, doc.target_efficiency_pct, doc.planned_target_per_day, o.ownedByCanonical || null
    );
    const today = new Date();
    const isoDay = (d) => d.toISOString().slice(0, 10);
    const addDays = (d, n) => new Date(d.getTime() + n * 86400000);
    const style = String(doc.style_code || 'STYLE').trim().toUpperCase();
    const poID = String(doc.po_number || '').trim() || style;
    const ver = Number(doc.version_no) > 0 ? Number(doc.version_no) : 1;
    const blockFrom = String(o.blockFrom || '').trim() || isoDay(today);
    const blockTo = String(o.blockTo || '').trim() || isoDay(addDays(today, 14));
    const unitID = sanitizeCanonicalID(o.unitID || 'UNIT-01', 'UNIT-01');
    const actor = String(o.actor || doc.approved_by || doc.reviewed_by || doc.prepared_by || 'dev').trim() || 'dev';
    const role = o.canApprove ? 'FACTORY_MANAGER' : 'IE';

    return {
      unit_id: unitID,
      po_id: poID,
      ob_id: `OB-${sanitizeCanonicalID(style, 'STYLE')}-V${ver}`,
      ob_version: ver,
      changed_by: actor,
      changer_role: role,
      change_reason: String(o.reason || `Published from Operation Breakdown Bulletin v${ver} (${doc.status || 'DRAFT'})`).trim(),
      operations: operations.map((op, idx) => {
        const seq = (idx + 1) * 10;
        const pad = String(idx + 1).padStart(2, '0');
        const operatorID = sanitizeCanonicalID(op.operator_id, `OP-OPEN-${pad}`);
        const machineID = sanitizeCanonicalID(op.workstation_id || op.reader_id, `WS-${pad}`);
        const targetQty = op.target_per_day > 0 ? op.target_per_day : (summary.peak_target || 100);
        return {
          operation_id: op.operation_id || `OP-${pad}`,
          operation_seq: seq,
          sam: op.sam,
          target_qty: targetQty,
          operator_id: operatorID,
          operator_name: op.operator_id ? `Op ${op.operator_id}` : `Unassigned (${op.section})`,
          machine_id: machineID,
          machine_no: op.workstation_id || op.reader_id || machineID,
          machine_name: op.machine_type || 'SNLS',
          block_from: blockFrom,
          block_to: blockTo
        };
      })
    };
  }

  // Export pure helpers when loaded under Node tests
  if (typeof module !== 'undefined' && module.exports) {
    module.exports = {
      computeBulletin,
      normalizeIEMachineType,
      canonicalClassForIE,
      exportToCSV,
      sanitizeCanonicalID,
      buildAssignedOBPayload,
      STANDARD_SECTIONS,
      STANDARD_MACHINES,
      STANDARD_MANUAL
    };
    return;
  }

  const state = {
    canApprove: false,
    currentActor: '',
    ownedMachines: {},
    rfidSummary: null,
    bulletinsList: [],
    versions: [],
    sectionFilter: 'ALL',
    activeMachinesOnly: false,
    doc: {
      id: '',
      style_code: '',
      po_number: '',
      version_no: 1,
      status: 'DRAFT',
      buyer: '',
      ref_no: '',
      size_range: '',
      description: '',
      fabric: '',
      shift_minutes: 480,
      target_efficiency_pct: 100,
      planned_target_per_day: 0,
      operations: [],
      prepared_by: '',
      reviewed_by: '',
      reviewed_at: null,
      approved_by: '',
      approved_at: null,
      approval_note: '',
      approval_digest: ''
    }
  };

  function setStatus(msg, cls) {
    const el = $('ob-status-banner');
    if (!el) return;
    el.className = 'ob-status' + (cls ? ' ' + cls : '');
    el.textContent = msg || '';
  }

  function isLocked() {
    return String(state.doc.status || '').toUpperCase() === 'APPROVED';
  }

  function fmtDate(isoStr) {
    if (!isoStr) return '';
    const d = new Date(isoStr);
    if (Number.isNaN(d.getTime())) return String(isoStr);
    return d.toLocaleString(undefined, { year: 'numeric', month: 'short', day: '2-digit', hour: '2-digit', minute: '2-digit' });
  }

  function escHtml(v) {
    return String(v ?? '').replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
  }

  function syncHeaderInputsFromState() {
    const d = state.doc;
    $('inp-buyer').value = d.buyer || '';
    $('inp-style').value = d.style_code || '';
    $('inp-po').value = d.po_number || '';
    $('inp-ref').value = d.ref_no || '';
    $('inp-size-range').value = d.size_range || '';
    $('inp-desc').value = d.description || '';
    $('inp-fabric').value = d.fabric || '';
    $('inp-shift-min').value = d.shift_minutes || 480;
    $('inp-eff-pct').value = d.target_efficiency_pct || 100;
    $('inp-planned-target').value = d.planned_target_per_day || 0;
    $('inp-approval-note').value = d.approval_note || '';

    const locked = isLocked();
    ['inp-buyer', 'inp-style', 'inp-po', 'inp-ref', 'inp-size-range', 'inp-desc', 'inp-fabric', 'inp-shift-min', 'inp-eff-pct', 'inp-planned-target']
      .forEach((id) => { const el = $(id); if (el) el.disabled = locked; });

    $('btn-add-op').disabled = locked;
    $('btn-import-ch02').disabled = locked;
    $('btn-save-draft').hidden = locked;
    $('btn-mgr-review').hidden = locked;
    $('btn-approve').hidden = locked || !state.canApprove;
    $('btn-new-version').hidden = !locked;
    $('ob-approval-bar').hidden = locked;

    const pubBtn = $('btn-publish-floor');
    if (pubBtn) {
      const st = String(d.status || 'DRAFT').toUpperCase();
      const canPub = Boolean(d.id) && (st === 'APPROVED' || st === 'MANAGER_REVIEWED') && (d.operations || []).length > 0;
      pubBtn.disabled = !canPub;
      pubBtn.title = canPub
        ? 'Publish this bulletin’s stations, operators, and targets directly to the sewing floor (ob_assignments_v52)'
        : 'Save and mark Manager Reviewed or Approved before publishing to the floor';
    }
  }

  function renderSectionFilters(sectionSummary) {
    const host = $('ob-section-filters');
    if (!host) return;
    host.replaceChildren();
    const mkPill = (val, label) => {
      const b = document.createElement('button');
      b.type = 'button';
      b.className = 'ob-filter-pill' + (state.sectionFilter === val ? ' active' : '');
      b.textContent = label;
      b.addEventListener('click', () => { state.sectionFilter = val; renderSheet(); });
      host.appendChild(b);
    };
    mkPill('ALL', `All Sections (${state.doc.operations.length})`);
    for (const s of sectionSummary) {
      mkPill(s.section, `${s.section} (${s.op_count})`);
    }
  }

  function renderSheet() {
    const d = state.doc;
    const locked = isLocked();
    const { operations, summary } = computeBulletin(
      d.operations, d.shift_minutes, d.target_efficiency_pct, d.planned_target_per_day, state.ownedMachines
    );
    d.operations = operations;

    // Status & Stamp
    const st = String(d.status || 'DRAFT').toUpperCase();
    const badge = $('ob-status-badge');
    badge.className = `ob-badge ob-badge-${st}`;
    badge.textContent = `${st.replace('_', ' ')} · v${d.version_no || 1}`;

    if (st === 'APPROVED' && d.approved_by) {
      $('ob-stamp-meta').textContent = `Approved by ${d.approved_by}${d.approved_at ? ' · ' + fmtDate(d.approved_at) : ''}`;
    } else if (st === 'MANAGER_REVIEWED' && d.reviewed_by) {
      $('ob-stamp-meta').textContent = `Manager reviewed by ${d.reviewed_by}${d.reviewed_at ? ' · ' + fmtDate(d.reviewed_at) : ''}`;
    } else {
      $('ob-stamp-meta').textContent = d.id ? `Draft saved${d.updated_at ? ' · ' + fmtDate(d.updated_at) : ''}` : 'Unsaved draft';
    }

    // KPIs
    $('kpi-total-sam').textContent = summary.total_sam.toFixed(2);
    $('kpi-machine-sam').textContent = summary.machine_sam.toFixed(2);
    $('kpi-manual-sam').textContent = summary.manual_sam.toFixed(2);
    $('kpi-pitch').textContent = summary.basic_pitch_time.toFixed(2);
    $('kpi-shift-eff').textContent = `${d.shift_minutes || 480} min @ ${d.target_efficiency_pct || 100}%`;
    $('kpi-balance-eff').textContent = summary.line_balance_eff_pct > 0 ? `${summary.line_balance_eff_pct.toFixed(1)}%` : '—';
    $('kpi-bottleneck').textContent = summary.bottleneck_operation_id
      ? `${summary.bottleneck_operation_id} (${summary.bottleneck_cycle_time.toFixed(2)} min/ws)`
      : '—';

    $('kpi-peak-target').textContent = summary.peak_target.toLocaleString();
    $('kpi-peak-mc').textContent = summary.peak_pcs_per_mc.toLocaleString();
    $('kpi-operators').textContent = String(summary.no_of_operators);
    $('kpi-helpers').textContent = String(summary.no_of_helpers);
    $('kpi-press').textContent = String(summary.no_of_press_men);
    $('kpi-checkers').textContent = String(summary.no_of_checkers);
    $('kpi-total-mp').textContent = String(summary.total_manpower);

    renderSectionFilters(summary.section_summary);

    // Group operations by section while preserving global index for editing
    const secBuckets = new Map();
    operations.forEach((op, gIdx) => {
      if (state.sectionFilter !== 'ALL' && op.section !== state.sectionFilter) return;
      if (!secBuckets.has(op.section)) secBuckets.set(op.section, []);
      secBuckets.get(op.section).push({ op, gIdx });
    });

    const tbody = $('ob-ops-tbody');
    tbody.replaceChildren();

    if (!secBuckets.size) {
      const tr = document.createElement('tr');
      tr.innerHTML = `<td colspan="19" style="text-align:center;padding:18px;color:#64748b;">No operations yet. Click <strong>+ Add Operation</strong> or <strong>Import Ch 02 Draft</strong> to start building the Operation Breakdown.</td>`;
      tbody.appendChild(tr);
    } else {
      for (const [secName, items] of secBuckets.entries()) {
        const sr = summary.section_summary.find((x) => x.section === secName);
        const secTr = document.createElement('tr');
        secTr.className = 'ob-sec-row';
        const secTd = document.createElement('td');
        secTd.colSpan = 19;
        secTd.innerHTML = `<div class="ob-sec-flex"><span>${escHtml(secName)}</span><span class="ob-sec-sub">${sr ? `${sr.op_count} ops · SAM ${sr.total_sam.toFixed(2)} · W/S ${sr.total_ws.toFixed(2)}` : ''}</span></div>`;
        secTr.appendChild(secTd);
        tbody.appendChild(secTr);

        for (const { op, gIdx } of items) {
          const tr = document.createElement('tr');
          if (op.machine_type === 'I-TABLE') tr.className = 'ob-row-itable';
          else if (op.machine_type === 'CHECKER') tr.className = 'ob-row-checker';
          else if (op.machine_type === 'HELPER') tr.className = 'ob-row-helper';

          const mkTextTd = (val, field, cls, placeholder) => {
            const td = document.createElement('td');
            if (cls) td.className = cls;
            if (locked) {
              td.textContent = val || '';
            } else {
              const inp = document.createElement('input');
              inp.value = val || '';
              if (placeholder) inp.placeholder = placeholder;
              inp.addEventListener('change', () => {
                state.doc.operations[gIdx][field] = inp.value.trim();
                renderSheet();
              });
              td.appendChild(inp);
            }
            tr.appendChild(td);
          };

          // Sl #
          const slTd = document.createElement('td');
          slTd.className = 'col-sl';
          slTd.textContent = String(op.sl_no);
          tr.appendChild(slTd);

          mkTextTd(op.operator_id, 'operator_id', 'col-rfid', 'ID');
          mkTextTd(op.workstation_id, 'workstation_id', 'col-rfid', 'W/S');
          mkTextTd(op.operation_id, 'operation_id', 'col-opid ob-bold', 'OP');

          // Description + bottleneck badge
          const descTd = document.createElement('td');
          descTd.className = 'col-desc';
          if (locked) {
            descTd.textContent = op.description;
          } else {
            const inp = document.createElement('input');
            inp.value = op.description;
            inp.placeholder = 'Operation description';
            inp.addEventListener('change', () => {
              state.doc.operations[gIdx].description = inp.value.trim();
              renderSheet();
            });
            descTd.appendChild(inp);
          }
          if (op.is_bottleneck) {
            const bn = document.createElement('span');
            bn.className = 'ob-bn-chip';
            bn.textContent = 'BOTTLENECK';
            descTd.appendChild(bn);
          }
          tr.appendChild(descTd);

          // Frequency
          const freqTd = document.createElement('td');
          freqTd.className = 'ob-num';
          if (locked) {
            freqTd.textContent = String(op.frequency);
          } else {
            const inp = document.createElement('input');
            inp.type = 'number'; inp.min = '1'; inp.step = '1'; inp.value = String(op.frequency);
            inp.style.width = '46px';
            inp.addEventListener('change', () => {
              state.doc.operations[gIdx].frequency = Math.max(1, Math.round(Number(inp.value) || 1));
              renderSheet();
            });
            freqTd.appendChild(inp);
          }
          tr.appendChild(freqTd);

          // Reader ID + live RFID WIP badge when tags are scanned at this operation
          const rdrTd = document.createElement('td');
          rdrTd.className = 'col-rfid';
          if (locked) {
            rdrTd.textContent = op.reader_id || '';
          } else {
            const inp = document.createElement('input');
            inp.value = op.reader_id || '';
            inp.placeholder = 'NFC/UHF';
            inp.addEventListener('change', () => {
              state.doc.operations[gIdx].reader_id = inp.value.trim();
              renderSheet();
            });
            rdrTd.appendChild(inp);
          }
          const opWip = state.rfidSummary && state.rfidSummary.operation_wip && state.rfidSummary.operation_wip[op.operation_id];
          if (opWip && (opWip.active_tags > 0 || opWip.scan_events > 0)) {
            const wp = document.createElement('span');
            wp.className = 'ob-wip-pill no-print';
            wp.title = `${opWip.active_tags} active tag(s) (${opWip.active_qty} pcs), ${opWip.scan_events} scan(s)`;
            wp.textContent = `${opWip.active_tags}T · ${opWip.active_qty || opWip.scanned_qty}`;
            rdrTd.appendChild(wp);
          }
          tr.appendChild(rdrTd);

          // Machine Type
          const mcTd = document.createElement('td');
          mcTd.className = 'col-mc';
          if (locked) {
            const sp = document.createElement('span');
            sp.className = 'ob-mc-tag';
            sp.textContent = op.machine_type;
            mcTd.appendChild(sp);
          } else {
            const sel = document.createElement('select');
            const opts = ALL_MACHINE_OPTIONS.includes(op.machine_type)
              ? ALL_MACHINE_OPTIONS
              : [op.machine_type, ...ALL_MACHINE_OPTIONS];
            for (const m of opts) {
              const o = document.createElement('option');
              o.value = m; o.textContent = m;
              if (m === op.machine_type) o.selected = true;
              sel.appendChild(o);
            }
            sel.addEventListener('change', () => {
              state.doc.operations[gIdx].machine_type = sel.value;
              if (sel.value === 'CHECKER') {
                state.doc.operations[gIdx].sam = 0;
                state.doc.operations[gIdx].track_validate = true;
              }
              renderSheet();
            });
            mcTd.appendChild(sel);
          }
          tr.appendChild(mcTd);

          // Skill Grade
          const skTd = document.createElement('td');
          skTd.className = 'col-skill';
          if (locked) {
            skTd.style.textAlign = 'center';
            skTd.textContent = op.skill_grade;
          } else {
            const sel = document.createElement('select');
            for (const g of ['A', 'B', 'C']) {
              const o = document.createElement('option');
              o.value = g; o.textContent = g;
              if (g === op.skill_grade) o.selected = true;
              sel.appendChild(o);
            }
            sel.addEventListener('change', () => {
              state.doc.operations[gIdx].skill_grade = sel.value;
              renderSheet();
            });
            skTd.appendChild(sel);
          }
          tr.appendChild(skTd);

          // SAM
          const samTd = document.createElement('td');
          samTd.className = 'ob-num ob-bold';
          if (locked) {
            samTd.textContent = op.sam.toFixed(2);
          } else {
            const inp = document.createElement('input');
            inp.type = 'number'; inp.min = '0'; inp.step = '0.01'; inp.value = op.sam.toFixed(2);
            inp.addEventListener('change', () => {
              state.doc.operations[gIdx].sam = Math.max(0, Number(inp.value) || 0);
              renderSheet();
            });
            samTd.appendChild(inp);
          }
          tr.appendChild(samTd);

          // Calculated No. of Ops
          const calcOpsTd = document.createElement('td');
          calcOpsTd.className = 'ob-num';
          calcOpsTd.textContent = op.sam > 0 ? op.no_of_operators.toFixed(1) : '—';
          tr.appendChild(calcOpsTd);

          // Allocated No. of W/S
          const wsTd = document.createElement('td');
          wsTd.className = 'ob-num';
          if (locked) {
            wsTd.textContent = op.no_of_ws.toFixed(2);
          } else {
            const inp = document.createElement('input');
            inp.type = 'number'; inp.min = '0.25'; inp.step = '0.25'; inp.value = op.no_of_ws.toFixed(2);
            inp.addEventListener('change', () => {
              state.doc.operations[gIdx].no_of_ws = Math.max(0.25, Number(inp.value) || 1);
              renderSheet();
            });
            wsTd.appendChild(inp);
          }
          tr.appendChild(wsTd);

          // Target / Hr & Target / Day
          const thrTd = document.createElement('td');
          thrTd.className = 'ob-num';
          thrTd.textContent = op.target_per_hr > 0 ? op.target_per_hr.toLocaleString() : '0';
          tr.appendChild(thrTd);

          const tdayTd = document.createElement('td');
          tdayTd.className = 'ob-num';
          tdayTd.textContent = op.target_per_day > 0 ? op.target_per_day.toLocaleString() : '0';
          tr.appendChild(tdayTd);

          // 4 RFID Tracking Flags
          for (const field of ['track_bundle_alone', 'track_bundle_with_bundle', 'track_single_pc', 'track_validate']) {
            const td = document.createElement('td');
            td.className = 'col-rfid col-trk';
            const ySpan = document.createElement('span');
            ySpan.className = 'ob-trk-y';
            ySpan.textContent = op[field] ? 'Y' : '';
            if (locked) {
              td.appendChild(ySpan);
            } else {
              const chk = document.createElement('input');
              chk.type = 'checkbox';
              chk.className = 'ob-trk-chk';
              chk.checked = !!op[field];
              chk.addEventListener('change', () => {
                state.doc.operations[gIdx][field] = chk.checked;
                renderSheet();
              });
              td.appendChild(chk);
              // Keep print-only Y text alongside checkbox
              ySpan.style.display = 'none';
              ySpan.className = 'ob-trk-y ob-print-y';
              td.appendChild(ySpan);
            }
            tr.appendChild(td);
          }

          // Edit Actions (Section change + Up/Down + Delete)
          const actTd = document.createElement('td');
          actTd.className = 'col-act no-print';
          const actWrap = document.createElement('div');
          actWrap.className = 'ob-row-acts';

          const secSel = document.createElement('select');
          secSel.title = 'Move to section';
          secSel.disabled = locked;
          secSel.style.width = '88px';
          const secOpts = STANDARD_SECTIONS.includes(op.section) ? STANDARD_SECTIONS : [op.section, ...STANDARD_SECTIONS];
          for (const sn of secOpts) {
            const o = document.createElement('option');
            o.value = sn; o.textContent = sn.replace(' Section', '');
            if (sn === op.section) o.selected = true;
            secSel.appendChild(o);
          }
          secSel.addEventListener('change', () => {
            state.doc.operations[gIdx].section = secSel.value;
            renderSheet();
          });
          actWrap.appendChild(secSel);

          const upBtn = document.createElement('button');
          upBtn.type = 'button'; upBtn.className = 'ob-mini-btn'; upBtn.textContent = '↑';
          upBtn.title = 'Move up'; upBtn.disabled = locked || gIdx === 0;
          upBtn.addEventListener('click', () => {
            const arr = state.doc.operations;
            [arr[gIdx - 1], arr[gIdx]] = [arr[gIdx], arr[gIdx - 1]];
            renderSheet();
          });
          actWrap.appendChild(upBtn);

          const dnBtn = document.createElement('button');
          dnBtn.type = 'button'; dnBtn.className = 'ob-mini-btn'; dnBtn.textContent = '↓';
          dnBtn.title = 'Move down'; dnBtn.disabled = locked || gIdx === operations.length - 1;
          dnBtn.addEventListener('click', () => {
            const arr = state.doc.operations;
            [arr[gIdx + 1], arr[gIdx]] = [arr[gIdx], arr[gIdx + 1]];
            renderSheet();
          });
          actWrap.appendChild(dnBtn);

          const delBtn = document.createElement('button');
          delBtn.type = 'button'; delBtn.className = 'ob-mini-btn del'; delBtn.textContent = '×';
          delBtn.title = 'Remove operation'; delBtn.disabled = locked;
          delBtn.addEventListener('click', () => {
            state.doc.operations.splice(gIdx, 1);
            renderSheet();
          });
          actWrap.appendChild(delBtn);

          actTd.appendChild(actWrap);
          tr.appendChild(actTd);

          tbody.appendChild(tr);
        }
      }
    }

    // Operations Footer Totals
    const tfoot = $('ob-ops-tfoot');
    tfoot.replaceChildren();
    const ftr = document.createElement('tr');
    ftr.innerHTML = `
      <td class="col-sl"></td>
      <td class="col-rfid"></td>
      <td class="col-rfid"></td>
      <td class="col-opid">TOTAL</td>
      <td class="col-desc">${operations.length} Operations</td>
      <td class="col-freq"></td>
      <td class="col-rfid"></td>
      <td class="col-mc"></td>
      <td class="col-skill"></td>
      <td class="ob-num">${summary.total_sam.toFixed(2)}</td>
      <td class="ob-num">${summary.total_calc_operators.toFixed(2)}</td>
      <td class="ob-num">${summary.total_ws_total.toFixed(2)}</td>
      <td class="ob-num">—</td>
      <td class="ob-num">${summary.peak_target.toLocaleString()}</td>
      <td class="col-rfid" colspan="4"></td>
      <td class="col-act no-print"></td>
    `;
    tfoot.appendChild(ftr);

    // Machinery Summary Table
    const mTbody = $('ob-mach-tbody');
    mTbody.replaceChildren();
    const hasRoster = state.ownedMachines && Object.keys(state.ownedMachines).length > 0;
    const machRows = state.activeMachinesOnly
      ? summary.machinery_summary.filter((r) => r.no_of_machines > 0 || r.sam > 0)
      : summary.machinery_summary;
    for (const r of machRows) {
      const tr = document.createElement('tr');
      let gapHtml = `<span class="ob-gap-na">—</span>`;
      if (r.no_of_machines > 0) {
        if (!hasRoster) {
          gapHtml = `<span class="ob-gap-na">Roster N/A</span>`;
        } else if (r.gap >= 0) {
          gapHtml = `<span class="ob-gap-ok">${r.owned_count} owned (+${r.gap})</span>`;
        } else {
          gapHtml = `<span class="ob-gap-bad">${r.owned_count} owned (${r.gap})</span>`;
        }
      } else if (hasRoster && r.owned_count > 0) {
        gapHtml = `<span class="ob-gap-na">${r.owned_count} owned</span>`;
      }
      tr.innerHTML = `
        <td>${r.sl_no}</td>
        <td><strong>${escHtml(r.machine_type)}</strong></td>
        <td class="ob-num">${r.no_of_machines > 0 ? r.no_of_machines.toFixed(2) : ''}</td>
        <td class="ob-num">${r.sam > 0 ? r.sam.toFixed(2) : ''}</td>
        <td class="ob-num">${gapHtml}</td>
      `;
      mTbody.appendChild(tr);
    }
    const mTfoot = $('ob-mach-tfoot');
    mTfoot.innerHTML = `<tr><td></td><td>TOTAL</td><td class="ob-num">${summary.machine_ws_total.toFixed(2)}</td><td class="ob-num">${summary.machine_sam.toFixed(2)}</td><td class="ob-num">${summary.no_of_operators} Ops</td></tr>`;

    // Manual Work Table
    const mwTbody = $('ob-manual-tbody');
    mwTbody.replaceChildren();
    for (const r of summary.manual_summary) {
      const tr = document.createElement('tr');
      if (r.category === 'I-TABLE') tr.className = 'ob-row-itable';
      else if (r.category === 'CHECKER') tr.className = 'ob-row-checker';
      else if (r.category === 'HELPER') tr.className = 'ob-row-helper';
      tr.innerHTML = `
        <td>${r.sl_no}</td>
        <td><strong>${escHtml(r.category)}</strong></td>
        <td class="ob-num">${r.no_of_workers > 0 ? r.no_of_workers.toFixed(2) : '0.00'}</td>
        <td class="ob-num">${r.sam > 0 ? r.sam.toFixed(2) : '0.00'}</td>
      `;
      mwTbody.appendChild(tr);
    }
    $('ob-manual-tfoot').innerHTML = `<tr><td></td><td>TOTAL</td><td class="ob-num">${summary.manual_ws_total.toFixed(2)}</td><td class="ob-num">${summary.manual_sam.toFixed(2)}</td></tr>`;

    // Section Balance Table
    const sTbody = $('ob-sec-tbody');
    sTbody.replaceChildren();
    for (const sr of summary.section_summary) {
      const tr = document.createElement('tr');
      tr.innerHTML = `
        <td><strong>${escHtml(sr.section)}</strong></td>
        <td class="ob-num">${sr.op_count}</td>
        <td class="ob-num">${sr.machine_sam.toFixed(2)}</td>
        <td class="ob-num">${sr.manual_sam.toFixed(2)}</td>
        <td class="ob-num"><strong>${sr.total_sam.toFixed(2)}</strong></td>
        <td class="ob-num">${sr.total_ws.toFixed(2)}</td>
      `;
      sTbody.appendChild(tr);
    }

    // Sign-off Block
    $('sign-prepared').textContent = d.prepared_by
      ? `${d.prepared_by}${d.created_at ? ' · ' + fmtDate(d.created_at) : ''}`
      : (state.currentActor || 'Draft');
    $('sign-reviewed').textContent = d.reviewed_by
      ? `${d.reviewed_by}${d.reviewed_at ? ' · ' + fmtDate(d.reviewed_at) : ''}`
      : 'Pending manager review';
    $('sign-approved').textContent = d.approved_by
      ? `APPROVED by ${d.approved_by}${d.approved_at ? ' · ' + fmtDate(d.approved_at) : ''}${d.approval_note ? ' — ' + d.approval_note : ''}`
      : 'Pending final CEO / Manager approval';
    $('sign-digest').textContent = d.approval_digest ? `Verification SHA-256: ${d.approval_digest}` : '';
  }

  function populatePickers() {
    const bp = $('ob-bulletin-picker');
    const curID = state.doc.id || '';
    bp.replaceChildren();
    const blank = document.createElement('option');
    blank.value = '';
    blank.textContent = 'Select saved bulletin…';
    bp.appendChild(blank);

    const seenStylePO = new Set();
    for (const b of state.bulletinsList) {
      const k = `${b.style_code}|${b.po_number}`;
      if (seenStylePO.has(k)) continue;
      seenStylePO.add(k);
      const o = document.createElement('option');
      o.value = b.id;
      o.textContent = `${b.style_code}${b.po_number ? ' · PO ' + b.po_number : ''} (v${b.version_no} · ${b.status} · ${Number(b.total_sam || 0).toFixed(2)} SAM)`;
      if (b.id === curID) o.selected = true;
      bp.appendChild(o);
    }

    const vp = $('ob-version-picker');
    vp.replaceChildren();
    if (!state.versions.length) {
      const o = document.createElement('option');
      o.value = '';
      o.textContent = `v${state.doc.version_no || 1} (${state.doc.status || 'DRAFT'})`;
      vp.appendChild(o);
    } else {
      for (const v of state.versions) {
        const o = document.createElement('option');
        o.value = v.id;
        o.textContent = `v${v.version_no} · ${v.status} (${Number(v.total_sam || 0).toFixed(2)} SAM · ${v.total_manpower} MP)`;
        if (v.id === curID) o.selected = true;
        vp.appendChild(o);
      }
    }
  }

  function importFromCh02LocalCache(styleCode) {
    if (!window.localStorage) return false;
    const keyStyle = String(styleCode || $('inp-style').value || '').trim().toUpperCase();
    if (!keyStyle) return false;
    try {
      const raw = window.localStorage.getItem(`agiparel:buyer-review:preob:v1:${keyStyle}`);
      const list = JSON.parse(raw || 'null');
      if (!Array.isArray(list) || !list.length) return false;
      state.doc.style_code = keyStyle;
      state.doc.operations = list.map((o, idx) => ({
        section: o.section || 'Assembly',
        operation_id: o.operation_code || `OP-${String(idx + 1).padStart(3, '0')}`,
        description: o.operation_name || o.operation_code || 'Operation',
        frequency: Number(o.frequency) || 1,
        reader_id: o.reader_id || '',
        machine_type: normalizeIEMachineType(o.machine_type || o.machine_class || 'SNLS'),
        skill_grade: o.skill_grade || 'B',
        sam: Number(o.default_sam) || 0.60,
        no_of_ws: Number(o.no_of_ws) > 0 ? Number(o.no_of_ws) : 1.0,
        track_bundle_alone: o.section !== 'Assembly',
        track_single_pc: o.section === 'Assembly'
      }));
      syncHeaderInputsFromState();
      renderSheet();
      setStatus(`Imported ${list.length} operation(s) from Chapter 02 draft for ${keyStyle}.`, 'ok');
      return true;
    } catch {
      return false;
    }
  }

  async function saveBulletin(action, newVersion) {
    const style = $('inp-style').value.trim().toUpperCase();
    if (!style) {
      setStatus('Please enter a Style # before saving.', 'err');
      $('inp-style').focus();
      return;
    }
    if (!state.doc.operations.length) {
      setStatus('Add at least one operation before saving.', 'err');
      return;
    }
    const payload = {
      id: newVersion ? '' : (state.doc.id || ''),
      action: action || 'save_draft',
      new_version: !!newVersion,
      style_code: style,
      po_number: $('inp-po').value.trim(),
      buyer: $('inp-buyer').value.trim(),
      ref_no: $('inp-ref').value.trim(),
      size_range: $('inp-size-range').value.trim(),
      description: $('inp-desc').value.trim(),
      fabric: $('inp-fabric').value.trim(),
      shift_minutes: Number($('inp-shift-min').value) || 480,
      target_efficiency_pct: Number($('inp-eff-pct').value) || 100,
      planned_target_per_day: Number($('inp-planned-target').value) || 0,
      operations: state.doc.operations,
      approval_note: $('inp-approval-note').value.trim()
    };
    setStatus('Saving operation bulletin…');
    try {
      const res = await fetch('/api/v1/operation-bulletin', {
        method: 'POST',
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload)
      });
      if (!res.ok) {
        const txt = await res.text();
        setStatus(`Action failed (${res.status}): ${txt}`, 'err');
        return;
      }
      const data = await res.json();
      if (data.bulletin) state.doc = data.bulletin;
      if (Array.isArray(data.versions)) state.versions = data.versions;
      if (data.owned_machines) state.ownedMachines = data.owned_machines;
      // Keep localStorage in sync so Costing & Buyer Review stay seamless
      if (state.doc.style_code && window.localStorage) {
        try {
          const compact = (state.doc.operations || []).map((op) => ({
            section: op.section,
            operation_code: op.operation_id,
            operation_name: op.description,
            machine_class: op.canonical_machine_class || canonicalClassForIE(op.machine_type),
            machine_type: op.machine_type,
            frequency: op.frequency,
            skill_grade: op.skill_grade,
            default_sam: String(op.sam),
            no_of_ws: op.no_of_ws,
            source_note: `OB Bulletin v${state.doc.version_no} (${state.doc.status})`
          }));
          window.localStorage.setItem(`agiparel:buyer-review:preob:v1:${state.doc.style_code.toUpperCase()}`, JSON.stringify(compact));
        } catch {}
      }
      await refreshBulletinsList();
      syncHeaderInputsFromState();
      renderSheet();
      populatePickers();
      loadAssignedOBStatus();
      loadRFIDMonitor();
      const label = action === 'approve'
        ? `Bulletin v${state.doc.version_no} APPROVED & locked (SHA-256 verified).`
        : action === 'manager_review'
          ? `Bulletin v${state.doc.version_no} marked Manager Reviewed.`
          : `Bulletin v${state.doc.version_no} saved.`;
      setStatus(label, 'ok');
    } catch (e) {
      setStatus(`Network error: ${e.message}`, 'err');
    }
  }

  async function reopenVersion() {
    if (!state.doc.id) return;
    setStatus('Creating revised draft version…');
    try {
      const res = await fetch('/api/v1/operation-bulletin', {
        method: 'POST',
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ action: 'reopen_version', id: state.doc.id })
      });
      if (!res.ok) { setStatus(`Could not revise: ${await res.text()}`, 'err'); return; }
      const data = await res.json();
      if (data.bulletin) state.doc = data.bulletin;
      if (Array.isArray(data.versions)) state.versions = data.versions;
      await refreshBulletinsList();
      syncHeaderInputsFromState();
      renderSheet();
      populatePickers();
      setStatus(`Created editable Draft v${state.doc.version_no}.`, 'ok');
    } catch (e) {
      setStatus(`Network error: ${e.message}`, 'err');
    }
  }

  async function refreshBulletinsList() {
    try {
      const res = await fetch('/api/v1/operation-bulletin', { credentials: 'same-origin', cache: 'no-store' });
      if (!res.ok) return;
      const data = await res.json();
      state.bulletinsList = data.bulletins || [];
      state.canApprove = !!data.can_approve;
      state.currentActor = data.current_actor || '';
      if (data.owned_machines) state.ownedMachines = data.owned_machines;
      const rolePill = $('ob-role-pill');
      if (rolePill) {
        rolePill.textContent = state.canApprove
          ? `Approver / CEO (${state.currentActor || 'dev'})`
          : `Editor / IE (${state.currentActor || 'dev1'})`;
      }
      const costLink = $('ob-costing-link');
      if (costLink) costLink.hidden = !state.canApprove;
    } catch {}
  }

  async function loadBulletinByQuery(queryStr) {
    setStatus('Loading operation bulletin…');
    try {
      const res = await fetch('/api/v1/operation-bulletin?' + queryStr, { credentials: 'same-origin', cache: 'no-store' });
      if (!res.ok) { setStatus(`Load failed (${res.status})`, 'err'); return false; }
      const data = await res.json();
      state.canApprove = !!data.can_approve;
      state.currentActor = data.current_actor || '';
      if (data.owned_machines) state.ownedMachines = data.owned_machines;
      state.versions = data.versions || [];
      if (data.bulletin) {
        state.doc = data.bulletin;
        syncHeaderInputsFromState();
        renderSheet();
        populatePickers();
        loadAssignedOBStatus();
        loadRFIDMonitor();
        setStatus(`Loaded ${state.doc.style_code} v${state.doc.version_no} (${state.doc.status}).`, 'ok');
        return true;
      }
      return false;
    } catch (e) {
      setStatus(`Load error: ${e.message}`, 'err');
      return false;
    }
  }

  async function loadAssignedOBStatus() {
    const sumEl = $('ob-floor-summary');
    if (!sumEl) return;
    const poID = String(state.doc.po_number || '').trim() || String(state.doc.style_code || '').trim().toUpperCase();
    if (!poID) {
      sumEl.textContent = 'Not yet published to floor. Save and review/approve bulletin, then click Publish to Floor.';
      return;
    }
    try {
      const res = await fetch('/api/v1/planning/assigned-ob?po_id=' + encodeURIComponent(poID), { credentials: 'same-origin', cache: 'no-store' });
      if (!res.ok) return;
      const data = await res.json();
      const rows = data.assigned_ob || [];
      if (!rows.length) {
        sumEl.textContent = `PO ${poID} is not published to the floor yet. Click Publish to Floor (Assigned OB) when ready.`;
        return;
      }
      const planVer = rows[0].plan_version || 1;
      const totalTarget = rows.reduce((a, r) => a + Number(r.target_qty || 0), 0);
      const totalDone = rows.reduce((a, r) => a + Number(r.completed_qty || 0), 0);
      const pct = totalTarget > 0 ? ((totalDone / totalTarget) * 100).toFixed(1) : '0.0';
      sumEl.textContent = `LIVE on Floor · PO ${poID} · Plan v${planVer} · ${rows.length} station(s) assigned · ${totalDone.toLocaleString()} / ${totalTarget.toLocaleString()} pcs (${pct}%) · Window ${rows[0].block_from} → ${rows[0].block_to}`;
    } catch {}
  }

  async function loadRFIDMonitor() {
    const sumEl = $('ob-rfid-summary');
    const linkEl = $('link-ob-rfid-pool');
    const style = String(state.doc.style_code || '').trim().toUpperCase();
    const po = String(state.doc.po_number || '').trim();
    const bulId = String(state.doc.id || '').trim();
    const qs = new URLSearchParams();
    if (po) qs.set('po', po);
    else if (style) qs.set('style', style);
    if (linkEl) {
      const lqs = new URLSearchParams();
      if (style) lqs.set('style', style);
      if (po) lqs.set('po', po);
      if (bulId) lqs.set('bulletin_id', bulId);
      linkEl.href = '/rfid-tags' + (lqs.toString() ? '?' + lqs.toString() : '');
    }
    if (!sumEl) return;
    if (!po && !style) {
      sumEl.textContent = 'Enter a Style # or PO # to monitor live physical RFID tags.';
      return;
    }
    try {
      const res = await fetch('/api/v1/rfid/ledger?' + qs.toString(), { credentials: 'same-origin', cache: 'no-store' });
      if (!res.ok) return;
      const data = await res.json();
      const s = data.summary || {};
      state.rfidSummary = s;
      const byT = s.by_target_type || {};
      const qByT = s.qty_by_target_type || {};
      const parts = ['ROLL', 'TRIM', 'BUNDLE', 'SUB_ASSEMBLY', 'GARMENT', 'CARTON']
        .filter((k) => (byT[k] || 0) > 0)
        .map((k) => `${k}: ${byT[k]} (${qByT[k] || 0})`);
      if (!parts.length) {
        sumEl.textContent = `0 active RFID tags mapped for ${po ? 'PO ' + po : style}. Click Open RFID Pool to tag Rolls, Trims, or Bundles.`;
      } else {
        sumEl.textContent = `${s.mapped_tags || 0} active tag(s) · ${parts.join(' · ')} · ${s.total_cycles || 0} reuse cycle(s)`;
      }
      renderSheet();
    } catch {}
  }

  async function publishToFloor() {
    if (!state.doc.operations.length) {
      setStatus('Add operations before publishing to the floor.', 'err');
      return;
    }
    const payload = buildAssignedOBPayload(state.doc, {
      unitID: $('inp-floor-unit')?.value,
      blockFrom: $('inp-floor-from')?.value,
      blockTo: $('inp-floor-to')?.value,
      actor: state.currentActor,
      canApprove: state.canApprove,
      ownedByCanonical: state.ownedMachines
    });
    setStatus(`Publishing ${payload.operations.length} operation(s) to floor for PO ${payload.po_id}…`);
    try {
      const res = await fetch('/api/v1/planning/assigned-ob', {
        method: 'POST',
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload)
      });
      if (!res.ok) {
        const txt = await res.text();
        setStatus(`Floor publish failed (${res.status}): ${txt}`, 'err');
        return;
      }
      const out = await res.json();
      setStatus(`Published to Floor! PO ${out.po_id} · Assigned OB Plan v${out.plan_version} is now active.`, 'ok');
      await loadAssignedOBStatus();
    } catch (e) {
      setStatus(`Network error publishing to floor: ${e.message}`, 'err');
    }
  }

  function bindEvents() {
    const today = new Date();
    const isoDay = (d) => d.toISOString().slice(0, 10);
    if ($('inp-floor-from') && !$('inp-floor-from').value) $('inp-floor-from').value = isoDay(today);
    if ($('inp-floor-to') && !$('inp-floor-to').value) $('inp-floor-to').value = isoDay(new Date(today.getTime() + 14 * 86400000));
    if ($('btn-publish-floor')) $('btn-publish-floor').addEventListener('click', publishToFloor);
    if ($('btn-refresh-rfid')) $('btn-refresh-rfid').addEventListener('click', loadRFIDMonitor);
    ['inp-buyer', 'inp-style', 'inp-po', 'inp-ref', 'inp-size-range', 'inp-desc', 'inp-fabric'].forEach((id) => {
      const field = {
        'inp-buyer': 'buyer', 'inp-style': 'style_code', 'inp-po': 'po_number',
        'inp-ref': 'ref_no', 'inp-size-range': 'size_range', 'inp-desc': 'description', 'inp-fabric': 'fabric'
      }[id];
      $(id).addEventListener('change', () => { state.doc[field] = $(id).value.trim(); });
    });

    $('inp-shift-min').addEventListener('change', () => {
      state.doc.shift_minutes = Math.max(60, Math.min(1440, Number($('inp-shift-min').value) || 480));
      renderSheet();
    });
    $('inp-eff-pct').addEventListener('change', () => {
      state.doc.target_efficiency_pct = Math.max(10, Math.min(200, Number($('inp-eff-pct').value) || 100));
      renderSheet();
    });
    $('inp-planned-target').addEventListener('change', () => {
      state.doc.planned_target_per_day = Math.max(0, Math.round(Number($('inp-planned-target').value) || 0));
      renderSheet();
    });

    [$('btn-view-full'), $('btn-view-ie')].forEach((btn) => {
      btn.addEventListener('click', () => {
        const mode = btn.getAttribute('data-mode');
        document.body.setAttribute('data-view-mode', mode);
        $('btn-view-full').classList.toggle('active', mode === 'full');
        $('btn-view-ie').classList.toggle('active', mode === 'ie');
      });
    });

    $('chk-active-machines').addEventListener('change', () => {
      state.activeMachinesOnly = $('chk-active-machines').checked;
      renderSheet();
    });

    $('btn-add-op').addEventListener('click', () => {
      const sec = state.sectionFilter !== 'ALL' ? state.sectionFilter : 'Assembly';
      const n = state.doc.operations.length + 1;
      state.doc.operations.push({
        section: sec,
        operation_id: `OP-${String(n).padStart(3, '0')}`,
        description: 'New Operation',
        frequency: 1,
        reader_id: sec === 'Assembly' ? `UHF-${n}` : `NFC-${n}`,
        machine_type: 'SNLS',
        skill_grade: 'B',
        sam: 0.50,
        no_of_ws: 1.0,
        track_bundle_alone: sec !== 'Assembly',
        track_single_pc: sec === 'Assembly'
      });
      renderSheet();
    });

    $('btn-import-ch02').addEventListener('click', () => {
      if (!importFromCh02LocalCache($('inp-style').value)) {
        setStatus('No Chapter 02 Pre-OB draft found in browser cache for this Style #. Save or open from Chapter 02 Step 4 first.', 'err');
      }
    });

    $('btn-save-draft').addEventListener('click', () => saveBulletin('save_draft', false));
    $('btn-mgr-review').addEventListener('click', () => saveBulletin('manager_review', false));
    $('btn-approve').addEventListener('click', () => saveBulletin('approve', false));
    $('btn-new-version').addEventListener('click', reopenVersion);

    $('ob-bulletin-picker').addEventListener('change', async () => {
      const id = $('ob-bulletin-picker').value;
      if (id) await loadBulletinByQuery('id=' + encodeURIComponent(id));
    });
    $('ob-version-picker').addEventListener('change', async () => {
      const id = $('ob-version-picker').value;
      if (id) await loadBulletinByQuery('id=' + encodeURIComponent(id));
    });

    $('btn-export-csv').addEventListener('click', () => {
      const csv = exportToCSV(state.doc, state.ownedMachines);
      const blob = new Blob([csv], { type: 'text/csv;charset=utf-8;' });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      const fname = `OB_${(state.doc.style_code || 'BULLETIN').replace(/[^A-Za-z0-9_-]/g, '_')}_v${state.doc.version_no || 1}.csv`;
      a.download = fname;
      a.click();
      URL.revokeObjectURL(url);
      setStatus(`Exported ${fname}.`, 'ok');
    });

    $('btn-print-pdf').addEventListener('click', () => {
      // Ensure print-only 'Y' markers match checkboxes before printing
      document.querySelectorAll('.ob-print-y').forEach((el) => { el.style.display = 'inline'; });
      window.print();
      setTimeout(() => {
        document.querySelectorAll('.ob-print-y').forEach((el) => { el.style.display = 'none'; });
      }, 250);
    });
  }

  async function init() {
    bindEvents();
    await refreshBulletinsList();

    const params = new URLSearchParams(window.location.search);
    const id = params.get('id') || '';
    const style = (params.get('style') || '').trim().toUpperCase();
    const po = (params.get('po') || '').trim();
    const buyer = (params.get('buyer') || '').trim();
    const ref = (params.get('ref') || '').trim();
    const fabric = (params.get('fabric') || '').trim();
    const desc = (params.get('desc') || '').trim();
    const sizeRange = (params.get('size_range') || '').trim();

    let loaded = false;
    if (id) {
      loaded = await loadBulletinByQuery('id=' + encodeURIComponent(id));
    } else if (style) {
      loaded = await loadBulletinByQuery('style=' + encodeURIComponent(style) + (po ? '&po=' + encodeURIComponent(po) : ''));
      if (!loaded) {
        state.doc.style_code = style;
        state.doc.po_number = po;
        state.doc.buyer = buyer;
        state.doc.ref_no = ref;
        state.doc.fabric = fabric;
        state.doc.description = desc;
        state.doc.size_range = sizeRange;
        const imported = importFromCh02LocalCache(style);
        if (!imported) {
          syncHeaderInputsFromState();
          renderSheet();
          setStatus(`Ready to create Operation Breakdown Bulletin for ${style}.`);
        }
      }
    } else if (state.bulletinsList.length) {
      loaded = await loadBulletinByQuery('id=' + encodeURIComponent(state.bulletinsList[0].id));
    } else {
      syncHeaderInputsFromState();
      renderSheet();
      setStatus('Create a new Operation Breakdown Bulletin or open one from Chapter 02 / Costing.');
    }
    populatePickers();
  }

  init();
})();
