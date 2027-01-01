// Author: Sunil Jain, CyberinQ LLC
// Interactive Operation Breakdown (OB) Bulletin UI — mirrors & upgrades customer IE PDF format.
(function () {
  'use strict';

  // Universal garment-agnostic stages (never hardcode trouser/shirt-only parts like Waistband or Collar).
  // Any garment-specific sections come dynamically from the operations in THIS bulletin or user custom sections.
  const STANDARD_SECTIONS = [
    'Prep',
    'Front',
    'Back',
    'Sub-Assembly',
    'Assembly',
    'Pressing & QC',
    'Finishing & Packing'
  ];

  function normalizeSectionName(raw) {
    const t = String(raw || '').trim();
    if (!t) return 'Assembly';
    const low = t.toLowerCase();
    if (low.includes('prep') || low.includes('fus')) return 'Prep & Fusing';
    if (low.includes('back')) return 'Back Section';
    if (low.includes('front')) return 'Front Section';
    if (low.includes('collar') || low.includes('cuff')) return 'Collar & Cuff';
    if (low.includes('sleeve')) return 'Sleeve Section';
    if (low.includes('waist')) return 'Waist Band Section';
    if (low.includes('assem')) return 'Assembly';
    if (low.includes('qual') || low.includes('press')) return 'Quality & Pressing';
    if (low.includes('finish') || low.includes('pack')) return 'Finishing & Packing';
    return t;
  }

  function inferSectionFromOp(raw) {
    const explicit = String(raw.section || '').trim();
    const normExp = normalizeSectionName(explicit);
    if (explicit && normExp !== 'Assembly') return normExp;
    const text = `${raw.operation_id || ''} ${raw.description || ''}`.toLowerCase();
    if (text.includes('fusing') || text.includes('fuse') || text.includes('prep') || text.includes('interlining')) return 'Prep & Fusing';
    if (text.includes('waistband') || text.includes('waist band') || text.includes('belt loop')) return 'Waist Band Section';
    if (text.includes('front panel') || text.includes('front rise') || text.includes('fly') || text.includes('front pocket')) return 'Front Section';
    if (text.includes('back panel') || text.includes('back rise') || text.includes('back pocket') || text.includes('welt pocket')) return 'Back Section';
    if (text.includes('collar') || text.includes('cuff')) return 'Collar & Cuff';
    if (text.includes('sleeve')) return 'Sleeve Section';
    if (text.includes('pocket')) return 'Pocket Section';
    if (text.includes('hem') || text.includes('blindstitch') || text.includes('finish') || text.includes('pack') || text.includes('label') || text.includes('button')) return 'Finishing & Packing';
    if (text.includes('check') || text.includes('qc') || text.includes('press') || text.includes('iron')) return 'Quality & Pressing';
    return normExp || 'Assembly';
  }

  function sectionStageRank(section) {
    const low = String(section || '').trim().toLowerCase();
    if (/prep|fus|cut|interlin/.test(low)) return 10;
    if (low.includes('back')) return 21;
    if (low.includes('front')) return 22;
    if (/collar|cuff|neck|placket/.test(low)) return 23;
    if (low.includes('sleeve')) return 24;
    if (low.includes('pocket')) return 25;
    if (/hood|lining/.test(low)) return 26;
    if (/waist|belt/.test(low)) return 27;
    if (low.includes('sub')) return 28;
    if (/assem|join|body/.test(low)) return 30;
    if (/qual|press|iron|wash/.test(low)) return 40;
    if (/finish|pack|tag|trim/.test(low)) return 50;
    return 29;
  }

  function sanitizeFabricLabel(raw) {
    const s = String(raw || '').trim();
    if (!s) return '';
    const parts = s.split(/\s+/);
    const out = [];
    for (const p of parts) {
      if (out.length && out[out.length - 1].toUpperCase() === p.toUpperCase() && /^(GSM|OZ|G\/M2)$/i.test(p)) {
        continue;
      }
      out.push(p);
    }
    return out.join(' ');
  }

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
      'FLATLOCK 2 THREAD': '2T F/L',
      'FLATLOCK 3 THREAD': '3T F/L',
      'FLATLOCK 4 THREAD': '4T F/L',
      'FLATLOCK 5 THREAD': '5T F/L',
      'FLATLOCK': '4T F/L',
      'KANSAI MULTI NEEDLE': 'KANSAI',
      'BAR TACK': 'BARTACK',
      'BUTTONHOLE': 'BUTTON HOLE',
      'BUTTONHOLE STRAIGHT': 'BUTTON HOLE',
      'BUTTONHOLE INDEXER': 'KEY HOLE',
      'KEYHOLE': 'KEY HOLE',
      'BUTTON SEWER': 'BUTTON STITCH',
      'AUTO POCKET WELT': 'APW',
      'BLINDSTITCH': 'BLIND STITCH',
      'SNAP ATTACHER': 'SNAP',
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

  // Exact 1:1 canonical mapping — eliminates false roster double-counting across machine types.
  function canonicalClassForIE(ie) {
    const m = normalizeIEMachineType(ie);
    const exact = {
      'SNLS': 'SINGLE_NEEDLE_LOCKSTITCH',
      'SNCS': 'SINGLE_NEEDLE_CHAINSTITCH',
      'SNEC': 'SINGLE_NEEDLE_EDGE_CUTTER',
      'APW': 'AUTO_POCKET_WELT',
      'DNLS': 'DOUBLE_NEEDLE_LOCKSTITCH',
      'DNCS': 'DOUBLE_NEEDLE_CHAINSTITCH',
      'KANSAI': 'KANSAI_MULTI_NEEDLE',
      '3T O/L': 'OVERLOCK_3_THREAD',
      '4T O/L': 'OVERLOCK_4_THREAD',
      '5T O/L': 'OVERLOCK_5_THREAD',
      '2T F/L': 'FLATLOCK_2_THREAD',
      '3T F/L': 'FLATLOCK_3_THREAD',
      '4T F/L': 'FLATLOCK_4_THREAD',
      '5T F/L': 'FLATLOCK_5_THREAD',
      'BLIND STITCH': 'BLIND_STITCH',
      'BARTACK': 'BARTACK',
      'SPOT TACK': 'SPOT_TACK',
      'BUTTON HOLE': 'BUTTONHOLE_STRAIGHT',
      'KEY HOLE': 'BUTTONHOLE_INDEXER',
      'BUTTON STITCH': 'BUTTON_SEWER',
      'SNAP': 'SNAP_ATTACHER',
      'FUSING': 'FUSING_PRESS',
      'I-TABLE': 'GRAVITY_STEAM_PRESS',
      'HELPER': 'MANUAL_HELPER',
      'CHECKER': 'QC_CHECKER'
    };
    return exact[m] || m.replace(/\s+/g, '_');
  }

  function lookupOwnedMachineCount(mt, ownedByCanonical) {
    if (!ownedByCanonical || !Object.keys(ownedByCanonical).length) return 0;
    const canon = canonicalClassForIE(mt);
    if (Object.prototype.hasOwnProperty.call(ownedByCanonical, mt)) return Number(ownedByCanonical[mt]) || 0;
    if (Object.prototype.hasOwnProperty.call(ownedByCanonical, canon)) return Number(ownedByCanonical[canon]) || 0;
    if (mt === '4T F/L' && Object.prototype.hasOwnProperty.call(ownedByCanonical, 'FLATLOCK_INTERLOCK')) {
      return Number(ownedByCanonical.FLATLOCK_INTERLOCK) || 0;
    }
    return 0;
  }

  function isManual(mt) {
    return STANDARD_MANUAL.includes(normalizeIEMachineType(mt));
  }

  function round2(v) { return Math.round((Number(v) || 0) * 100) / 100; }
  function round1(v) { return Math.round((Number(v) || 0) * 10) / 10; }

  function computeDeliveryFeasibility(opts) {
    const o = opts || {};
    const orderQty = Math.max(0, Math.round(Number(o.orderQty) || 0));
    const availableDays = Math.max(0, Math.round(Number(o.availableDays) || 0));
    const lineCount = Math.max(1, Math.round(Number(o.lineCount) || 1));
    const achTarget = Math.max(0, Math.round(Number(o.achievableTargetPerLine) || 0));
    const totalSAM = Math.max(0, Number(o.totalSAM) || 0);
    const effPct = Number(o.targetEffPct) > 0 ? Number(o.targetEffPct) : 100;
    const minuteCost = Math.max(0, Number(o.minuteCost) || 0);
    const fobPrice = Math.max(0, Number(o.fobPrice) || 0);
    if (orderQty <= 0 && minuteCost <= 0) return null;

    const ramp = [0.40, 0.55, 0.68, 0.80, 0.90];
    const simDays = (lines) => {
      if (orderQty <= 0 || achTarget <= 0 || lines <= 0) return 0;
      const dailyFull = achTarget * lines;
      let rem = orderQty;
      let days = 0;
      for (const f of ramp) {
        const out = dailyFull * f;
        if (rem <= out) return round1(days + rem / out);
        rem -= out;
        days += 1;
      }
      return round1(days + rem / dailyFull);
    };

    const estDays = simDays(lineCount);
    let recLines = lineCount;
    let status = '';
    if (orderQty > 0 && availableDays > 0 && achTarget > 0) {
      recLines = 1;
      for (let l = 1; l <= 20; l++) {
        recLines = l;
        if (simDays(l) <= availableDays) break;
      }
      if (estDays <= availableDays * 0.90) status = 'ON_TRACK';
      else if (estDays <= availableDays) status = 'TIGHT';
      else status = 'LATE_RISK';
    }
    let cmCost = 0, cmShare = 0;
    if (minuteCost > 0 && totalSAM > 0) {
      cmCost = round2((totalSAM / (effPct / 100)) * minuteCost);
      if (fobPrice > 0) cmShare = round1((cmCost / fobPrice) * 100);
    }
    return {
      order_qty: orderQty,
      available_days: availableDays,
      line_count: lineCount,
      achievable_target_per_line: achTarget,
      combined_daily_target: achTarget * lineCount,
      estimated_sewing_days: estDays,
      recommended_lines: recLines,
      schedule_status: status,
      cm_cost_per_piece: cmCost,
      cm_share_of_fob_pct: cmShare
    };
  }

  // Client-side IE engine — exact formula parity with operation_bulletin_v59.go
  function computeBulletin(ops, shiftMin, effPct, plannedTarget, ownedByCanonical, orderQtyOpt) {
    const sMin = Number(shiftMin) > 0 ? Number(shiftMin) : 480;
    const ePct = Number(effPct) > 0 ? Number(effPct) : 100;
    const effShift = sMin * (ePct / 100);
    const pTarget = Number(plannedTarget) > 0 ? Math.round(Number(plannedTarget)) : 0;
    const orderQty = Math.max(0, Number(orderQtyOpt) || 0);
    const shiftHrs = Math.max(1, sMin / 60);

    // Stably sort into canonical 5-stage garment production flow order
    const firstSeenSec = {};
    const staged = (ops || []).map((raw, idx) => {
      const sec = inferSectionFromOp(raw);
      if (firstSeenSec[sec] === undefined) firstSeenSec[sec] = idx;
      return { raw, sec, idx, rank: sectionStageRank(sec), secFirst: firstSeenSec[sec] };
    });
    staged.sort((a, b) => {
      if (a.rank !== b.rank) return a.rank - b.rank;
      if (a.secFirst !== b.secFirst) return a.secFirst - b.secFirst;
      return a.idx - b.idx;
    });

    const secCounts = {};
    let totalSAM = 0, machineSAM = 0, manualSAM = 0;
    let machineWS = 0, helperWS = 0, pressWS = 0, checkerWS = 0, totalWS = 0;

    const seenSAMOp = new Set();
    const cleaned = staged.map(({ raw, sec }, idx) => {
      secCounts[sec] = (secCounts[sec] || 0) + 1;
      const mt = normalizeIEMachineType(raw.machine_type || raw.machine_class || 'SNLS');
      const sam = Math.max(0, round2(Number(raw.sam) || 0));
      const ws = Math.max(0, round2(Number(raw.no_of_ws) > 0 ? Number(raw.no_of_ws) : 1));
      const freq = Math.max(1, Math.round(Number(raw.frequency) || 1));
      const rawEff = Number(raw.operator_eff_pct);
      const opEffPct = Number.isFinite(rawEff) && rawEff > 0 ? round1(Math.min(200, Math.max(10, rawEff))) : 100.0;
      const rawMcEff = Number(raw.machine_eff_pct);
      const mcEffPct = Number.isFinite(rawMcEff) && rawMcEff > 0 ? round1(Math.min(200, Math.max(10, rawMcEff))) : 100.0;
      const rawOpAlloc = Number(raw.operator_alloc);
      const opAlloc = Number.isFinite(rawOpAlloc) && rawOpAlloc > 0 ? round2(rawOpAlloc) : ws;
      const isShared = !!raw.is_shared_decoupled;
      const grade = ['A', 'B', 'C'].includes(String(raw.skill_grade || '').toUpperCase())
        ? String(raw.skill_grade).toUpperCase()
        : 'B';
      const opIDNorm = String(raw.operation_id || `OP-${String(idx + 1).padStart(3, '0')}`).trim();
      const opSAMKey = opIDNorm.toUpperCase();
      const countOpSAM = !isShared && (!opSAMKey || !seenSAMOp.has(opSAMKey));
      if (countOpSAM && opSAMKey) seenSAMOp.add(opSAMKey);
      if (countOpSAM) totalSAM += sam;
      totalWS += ws;
      if (mt === 'HELPER') { if (countOpSAM) manualSAM += sam; if (!isShared) helperWS += ws; }
      else if (mt === 'I-TABLE') { if (countOpSAM) manualSAM += sam; if (!isShared) pressWS += ws; }
      else if (mt === 'CHECKER') { if (countOpSAM) manualSAM += sam; if (!isShared) checkerWS += ws; }
      else { if (countOpSAM) machineSAM += sam; if (!isShared) machineWS += ws; }
      const thrOv = raw.target_per_hr_override !== undefined && raw.target_per_hr_override !== null && raw.target_per_hr_override !== '' ? Math.max(0, Math.round(Number(raw.target_per_hr_override))) : null;
      const tdayOv = raw.target_per_day_override !== undefined && raw.target_per_day_override !== null && raw.target_per_day_override !== '' ? Math.max(0, Math.round(Number(raw.target_per_day_override))) : null;
      const manDur = raw.manual_duration_hrs !== undefined && raw.manual_duration_hrs !== null && raw.manual_duration_hrs !== '' && Number(raw.manual_duration_hrs) > 0 ? round1(Number(raw.manual_duration_hrs)) : null;
      return {
        ...raw,
        section: sec,
        sl_no: secCounts[sec],
        operation_id: String(raw.operation_id || `OP-${String(idx + 1).padStart(3, '0')}`).trim(),
        description: String(raw.description || '').trim(),
        frequency: freq,
        operator_eff_pct: opEffPct,
        machine_eff_pct: mcEffPct,
        machine_type: mt,
        canonical_machine_class: canonicalClassForIE(mt),
        skill_grade: grade,
        sam,
        operator_alloc: opAlloc,
        no_of_ws: ws,
        is_shared_decoupled: isShared,
        avail_window: String(raw.avail_window || '').trim(),
        manual_duration_hrs: manDur,
        qc_scope_ops: String(raw.qc_scope_ops || '').trim(),
        qc_how_to_check: String(raw.qc_how_to_check || '').trim(),
        qc_escalate_to: String(raw.qc_escalate_to || 'Line Supervisor').trim(),
        qc_dhu_limit: Number(raw.qc_dhu_limit) > 0 ? Number(raw.qc_dhu_limit) : 3.0,
        target_per_hr_override: thrOv,
        target_per_day_override: tdayOv,
        operator_id: String(raw.operator_id || '').trim(),
        workstation_id: String(raw.workstation_id || '').trim(),
        machine_id: String(raw.machine_id || '').trim(),
        reader_id: String(raw.reader_id || '').trim(),
        notes: String(raw.notes || '').trim(),
        track_bundle_alone: !!raw.track_bundle_alone,
        track_bundle_with_bundle: !!raw.track_bundle_with_bundle,
        track_bundle_to_single: !!raw.track_bundle_to_single,
        track_single_pc: !!raw.track_single_pc,
        track_validate: !!raw.track_validate,
        validator_instruction: String(raw.validator_instruction || '').trim() || (raw.track_validate ? `Validator must manually inspect and validate ${String(raw.description || raw.operation_id || 'this operation').trim()} in the operations line.` : ''),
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

    // Group shared clubbed workstations by non-empty workstation_id
    const wsGroups = {};
    let ungroupedWS = 0;
    for (const op of cleaned) {
      if (op.workstation_id) {
        if (!wsGroups[op.workstation_id]) wsGroups[op.workstation_id] = { sam: 0, ws: 0, count: 0, seenOps: new Set() };
        const opKeyW = String(op.operation_id || '').trim().toUpperCase();
        if (!opKeyW || !wsGroups[op.workstation_id].seenOps.has(opKeyW)) {
          wsGroups[op.workstation_id].sam += op.sam;
          if (opKeyW) wsGroups[op.workstation_id].seenOps.add(opKeyW);
        }
        wsGroups[op.workstation_id].ws += op.no_of_ws;
        wsGroups[op.workstation_id].count += 1;
      } else {
        ungroupedWS += op.no_of_ws;
      }
    }
    let uniqueWS = Math.round(ungroupedWS);
    for (const k of Object.keys(wsGroups)) {
      uniqueWS += Math.max(1, Math.round(wsGroups[k].ws));
    }

    let totalCalcOps = 0;
    let bnIdx = -1;
    let maxCycle = 0;
    const machWS = {};
    const machSAM = {};
    const extraMach = new Set();
    const secOrder = [];
    const seenSummarySAMOp = new Set();
    const secMap = {};
    const opCombinedEffCap = {};
    const opSubRowCount = {};
    for (const o of cleaned) {
      const ok = String(o.operation_id || '').trim().toUpperCase();
      if (!ok || o.is_shared_decoupled) continue;
      const oEff = ((o.operator_eff_pct || 100) / 100) * (isManual(o.machine_type) ? 1.0 : ((o.machine_eff_pct || 100) / 100));
      const aCap = o.operator_alloc > 0 ? o.operator_alloc : o.no_of_ws;
      opCombinedEffCap[ok] = (opCombinedEffCap[ok] || 0) + (aCap * oEff);
      opSubRowCount[ok] = (opSubRowCount[ok] || 0) + 1;
    }

    cleaned.forEach((op, idx) => {
      if (op.sam > 0 && rawPitch > 0) {
        op.no_of_operators = round1(op.sam / rawPitch);
        totalCalcOps += op.sam / rawPitch;
      } else {
        op.no_of_operators = 0;
      }
      const opEffFactor = (op.operator_eff_pct || 100) / 100;
      const mcEffFactor = isManual(op.machine_type) ? 1.0 : ((op.machine_eff_pct || 100) / 100);
      const effFactor = opEffFactor * mcEffFactor;
      const allocCap = op.operator_alloc > 0 ? op.operator_alloc : op.no_of_ws;
      if (op.sam > 0) {
        op.calc_target_per_hr = Math.round((60 / op.sam) * effFactor);
        op.calc_target_per_day = Math.round((effShift / op.sam) * allocCap * effFactor);
        op.target_per_hr = op.target_per_hr_override !== null && op.target_per_hr_override !== undefined ? op.target_per_hr_override : op.calc_target_per_hr;
        op.target_per_day = op.target_per_day_override !== null && op.target_per_day_override !== undefined ? op.target_per_day_override : op.calc_target_per_day;
        const opCycleKey = String(op.operation_id || '').trim().toUpperCase();
        let stationCycle = allocCap > 0 ? ((op.sam / allocCap) / effFactor) : 0;
        if (!op.is_shared_decoupled && opCycleKey && opSubRowCount[opCycleKey] > 1 && opCombinedEffCap[opCycleKey] > 0) {
          stationCycle = op.sam / opCombinedEffCap[opCycleKey];
        } else if (!op.is_shared_decoupled && op.workstation_id && wsGroups[op.workstation_id] && wsGroups[op.workstation_id].count > 1 && wsGroups[op.workstation_id].ws > 0) {
          stationCycle = (wsGroups[op.workstation_id].sam / wsGroups[op.workstation_id].ws) / effFactor;
        }
        op.cycle_time_per_ws = round2(stationCycle);
        if (!op.is_shared_decoupled && op.machine_type !== 'CHECKER' && allocCap > 0 && stationCycle > maxCycle) {
          maxCycle = stationCycle;
          bnIdx = idx;
        }
      } else {
        op.calc_target_per_hr = 0;
        op.calc_target_per_day = peakTarget;
        op.target_per_hr = op.target_per_hr_override !== null && op.target_per_hr_override !== undefined ? op.target_per_hr_override : 0;
        op.target_per_day = op.target_per_day_override !== null && op.target_per_day_override !== undefined ? op.target_per_day_override : peakTarget;
        op.cycle_time_per_ws = 0;
      }

      // SAM-driven resource occupation duration (or manual pragmatic duration for shared/decoupled ops)
      if (op.manual_duration_hrs && op.manual_duration_hrs > 0) {
        op.occupied_hours = round1(op.manual_duration_hrs);
        op.occupied_days = round1(op.occupied_hours / shiftHrs);
      } else if (orderQty > 0 && op.sam > 0 && allocCap > 0 && effFactor > 0) {
        const hrs = (orderQty * op.sam) / (60 * allocCap * effFactor);
        op.occupied_hours = round1(hrs);
        op.occupied_days = round1(hrs / shiftHrs);
      } else if (orderQty > 0 && op.target_per_hr > 0) {
        const hrs = orderQty / op.target_per_hr;
        op.occupied_hours = round1(hrs);
        op.occupied_days = round1(hrs / shiftHrs);
      } else {
        op.occupied_hours = 0;
        op.occupied_days = 0;
      }

      const opSumKey = String(op.operation_id || '').trim().toUpperCase();
      const countSummarySAM = !op.is_shared_decoupled && (!opSumKey || !seenSummarySAMOp.has(opSumKey));
      if (countSummarySAM && opSumKey) seenSummarySAMOp.add(opSumKey);

      machWS[op.machine_type] = (machWS[op.machine_type] || 0) + op.no_of_ws;
      if (countSummarySAM) {
        machSAM[op.machine_type] = (machSAM[op.machine_type] || 0) + op.sam;
      }
      if (!isManual(op.machine_type) && !STANDARD_MACHINES.includes(op.machine_type)) {
        extraMach.add(op.machine_type);
      }

      if (!secMap[op.section]) {
        secMap[op.section] = { section: op.section, op_count: 0, total_sam: 0, total_ws: 0, machine_sam: 0, manual_sam: 0 };
        secOrder.push(op.section);
      }
      const sr = secMap[op.section];
      if (countSummarySAM) {
        sr.op_count += 1;
        sr.total_sam += op.sam;
        if (isManual(op.machine_type)) sr.manual_sam += op.sam;
        else sr.machine_sam += op.sam;
      }
      sr.total_ws += op.no_of_ws;
    });

    let bnOp = '', bnDesc = '';
    if (bnIdx >= 0) {
      cleaned[bnIdx].is_bottleneck = true;
      bnOp = cleaned[bnIdx].operation_id;
      bnDesc = cleaned[bnIdx].description;
    }

    const achievableTarget = maxCycle > 0 ? Math.floor(effShift / maxCycle) : peakTarget;
    const achievablePcsPerMc = machineWS > 0 && achievableTarget > 0 ? Math.round(achievableTarget / machineWS) : 0;
    const targetLossPct = peakTarget > 0 && achievableTarget < peakTarget
      ? round1((1 - achievableTarget / peakTarget) * 100)
      : 0;

    let balanceEff = directWS > 0 && maxCycle > 0 && totalSAM > 0
      ? round1((totalSAM / (directWS * maxCycle)) * 100)
      : 0;
    if (balanceEff > 100) balanceEff = 100;

    const allMach = [...STANDARD_MACHINES, ...Array.from(extraMach).sort()];
    const hasRoster = ownedByCanonical && Object.keys(ownedByCanonical).length > 0;
    const shortages = [];
    const machinerySummary = allMach.map((mt, i) => {
      const canon = canonicalClassForIE(mt);
      const owned = hasRoster ? lookupOwnedMachineCount(mt, ownedByCanonical) : 0;
      const reqWS = round2(machWS[mt] || 0);
      const reqInt = Math.ceil(reqWS - 1e-9);
      const gap = reqInt > 0 && hasRoster ? (owned - reqInt) : 0;
      if (gap < 0) shortages.push(`${mt} (${reqInt} needed, ${owned} owned, gap ${gap})`);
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

    const govWarnings = [];
    if (shortages.length) {
      govWarnings.push(`Machine shortage on ${shortages.length} type(s): ${shortages.join('; ')}. Suggested fix: Balance to fit factory machines, swap to a standby machine, or borrow from another line.`);
    }
    if (balanceEff > 0 && balanceEff < 75 && cleaned.length >= 4) {
      govWarnings.push(`Line bottleneck at ${bnOp} (${bnDesc}) — line balance is ${balanceEff.toFixed(1)}% and output caps at ${achievableTarget} pcs/day vs ${peakTarget} target. Suggested fix: Add +1 operator/machine to ${bnOp}, assign a faster operator, or click Auto-Balance Line.`);
    }
    if (bnIdx >= 0 && cleaned[bnIdx].operator_eff_pct < 80) {
      govWarnings.push(`Bottleneck ${bnOp} operator is at ${cleaned[bnIdx].operator_eff_pct.toFixed(0)}% historical efficiency. Suggested fix: Move a faster operator (90%+) to ${bnOp}, add a helper to share prep work, or add +0.5 W/S.`);
    }
    if (ePct >= 95 && cleaned.length > 0) {
      govWarnings.push(`Line efficiency is set to ${Math.round(ePct)}% (theoretical max). Suggested fix: Set Line Efficiency to 65–75% for realistic sewing floor targets.`);
    }
    if (cleaned.length >= 6 && checkerWS <= 0) {
      govWarnings.push('No Quality Checker row in this bulletin. Suggested fix: Add an Endline Quality Check (CHECKER) row before sending to the floor.');
    }
    const opAllocMap = {};
    const mcAllocMap = {};
    for (const op of cleaned) {
      if (op.is_shared_decoupled) continue;
      if (op.operator_id) {
        const k = op.operator_id.toUpperCase();
        opAllocMap[k] = (opAllocMap[k] || 0) + (op.operator_alloc || op.no_of_ws || 0);
      }
      if (op.machine_id) {
        const k = op.machine_id.toUpperCase();
        mcAllocMap[k] = (mcAllocMap[k] || 0) + (op.no_of_ws || 0);
      }
    }
    for (const [k, tot] of Object.entries(opAllocMap)) {
      if (tot > 1.01) {
        govWarnings.push(`Operator ${k} is allocated ${tot.toFixed(2)} capacity across ops in this OB (>1.00). Suggested fix: Lower fractional Op. Alloc. or assign another Operator ID.`);
      }
    }
    for (const [k, tot] of Object.entries(mcAllocMap)) {
      if (tot > 1.01) {
        govWarnings.push(`Machine ${k} is allocated ${tot.toFixed(2)} capacity across ops in this OB (>1.00). Suggested fix: Assign another Machine ID or mark as Shared / Decoupled if multi-head/multi-line.`);
      }
    }

    return {
      operations: cleaned,
      summary: {
        total_sam: round2(totalSAM),
        machine_sam: round2(machineSAM),
        manual_sam: round2(manualSAM),
        basic_pitch_time: round2(rawPitch),
        effective_pitch_time: round2(maxCycle),
        peak_target: peakTarget,
        achievable_target: achievableTarget,
        target_loss_pct: targetLossPct,
        peak_pcs_per_mc: peakPcsPerMc,
        achievable_pcs_per_mc: achievablePcsPerMc,
        no_of_operators: Math.round(machineWS),
        no_of_helpers: Math.round(helperWS),
        no_of_press_men: Math.round(pressWS),
        no_of_checkers: Math.round(checkerWS),
        total_manpower: Math.round(totalWS),
        unique_workstations: uniqueWS,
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
        machine_shortage_count: shortages.length,
        machine_shortages: shortages,
        governance_warnings: govWarnings,
        machinery_summary: machinerySummary,
        manual_summary: manualSummary,
        section_summary: sectionSummary
      }
    };
  }

  function computeOBValidityDuration(validFromStr, validToStr, shiftMinutes) {
    if (!validFromStr || !validToStr) return { minutes: 0, hours: 0, days: 0, remHours: 0, shifts: 0, label: 'Set Valid From & Valid To' };
    const from = new Date(toDateTimeLocalValue(validFromStr));
    const to = new Date(toDateTimeLocalValue(validToStr));
    if (Number.isNaN(from.getTime()) || Number.isNaN(to.getTime()) || to.getTime() <= from.getTime()) {
      return { minutes: 0, hours: 0, days: 0, remHours: 0, shifts: 0, label: 'Invalid window (Valid To must be after Valid From)' };
    }
    const mins = Math.round((to.getTime() - from.getTime()) / 60000);
    const hrs = round1(mins / 60);
    const days = Math.floor(mins / 1440);
    const remHours = round1((mins % 1440) / 60);
    const sMin = Number(shiftMinutes) > 0 ? Number(shiftMinutes) : 480;
    const shifts = round1(mins / sMin);
    const spanPart = days > 0 ? `${days}d ${remHours}h` : `${hrs}h`;
    return { minutes: mins, hours: hrs, days, remHours, shifts, label: `${spanPart} (${hrs.toFixed(1)} hrs · ${shifts.toFixed(1)} shifts @ ${sMin}m)` };
  }

  function hasOverlappingUnavailability(windows, validFromStr, validToStr) {
    if (!Array.isArray(windows) || !windows.length) return false;
    const obFrom = validFromStr ? new Date(validFromStr).getTime() : NaN;
    const obTo = validToStr ? new Date(validToStr).getTime() : NaN;
    for (const w of windows) {
      if (!w) continue;
      const wFrom = w.from_date ? new Date(w.from_date).getTime() : NaN;
      const wTo = w.to_date ? new Date(w.to_date).getTime() : NaN;
      if (!Number.isNaN(wFrom) && !Number.isNaN(obFrom) && !Number.isNaN(obTo)) {
        const end = !Number.isNaN(wTo) ? (wTo + 86399999) : (wFrom + 86399999);
        if (wFrom <= obTo && end >= obFrom) return true;
        continue;
      }
      if (String(w.reason || w.hours_note || w.from_date || '').trim()) return true;
    }
    return false;
  }

  function isOperatorAvailable(opMaster, validFromStr, validToStr, currentRowOpID, allocatedByOp) {
    if (!opMaster) return false;
    const code = String(opMaster.employee_code || opMaster.id || '').trim().toUpperCase();
    if (!code) return false;
    if (currentRowOpID && code === String(currentRowOpID).trim().toUpperCase()) return true;
    if (hasOverlappingUnavailability(opMaster.unavailable_windows, validFromStr, validToStr)) return false;
    const used = Number((allocatedByOp && allocatedByOp[code]) || 0);
    return used < 0.99;
  }

  function isWorkstationAvailable(mcMaster, validFromStr, validToStr, currentRowWsID, allocatedByMc) {
    if (!mcMaster) return false;
    const id = String(mcMaster.id || '').trim().toUpperCase();
    const stId = String(mcMaster.station_id || '').trim().toUpperCase();
    const cur = String(currentRowWsID || '').trim().toUpperCase();
    if (cur && (id === cur || (stId && stId === cur))) return true;
    const st = String(mcMaster.status || 'ACTIVE').toUpperCase();
    if (['BREAKDOWN', 'MAINTENANCE', 'DOWN', 'RETIRED', 'OUT_OF_SERVICE'].includes(st)) return false;
    if (hasOverlappingUnavailability(mcMaster.unavailable_windows, validFromStr, validToStr)) return false;
    if (mcMaster.is_shared_resource) return true;
    const used = Number((allocatedByMc && (allocatedByMc[id] || (stId ? allocatedByMc[stId] : 0))) || 0);
    return used < 0.99;
  }

  function isOperationAvailable(libOp, currentRowOpID, usedOpIDsSet) {
    if (!libOp) return false;
    const code = String(libOp.op_code || '').trim().toUpperCase();
    if (!code) return false;
    if (currentRowOpID && code === String(currentRowOpID).trim().toUpperCase()) return true;
    if (libOp.active === false) return false;
    if (usedOpIDsSet && usedOpIDsSet.has(code)) return false;
    return true;
  }

  function deriveRowRFIDMode(op) {
    if (!op) return 'IDLE';
    if (op.track_bundle_to_single) return 'BUNDLE_TO_SINGLE';
    if (op.track_bundle_with_bundle) return 'BUNDLE_WITH_BUNDLE';
    if (op.track_single_pc) return 'SINGLE_PC';
    if (op.track_bundle_alone) return 'SINGLE_BUNDLE';
    if (op.track_validate) return 'VALIDATE';
    return 'IDLE';
  }

  function autoPopulateWorkstationsFromPO(ops, shiftMin, effPct, orderQty, availDays, plannedTarget) {
    const sMin = Number(shiftMin) > 0 ? Number(shiftMin) : 480;
    const ePct = Number(effPct) > 0 ? Number(effPct) : 100;
    const effShift = sMin * (ePct / 100);
    let dailyTarget = Number(plannedTarget) > 0 ? Math.round(Number(plannedTarget)) : 0;
    if (dailyTarget <= 0 && Number(orderQty) > 0 && Number(availDays) > 0) {
      const effDays = Number(availDays) > 3 ? Math.max(1, Number(availDays) - 1.67) : Math.max(1, Number(availDays));
      dailyTarget = Math.ceil(Number(orderQty) / effDays);
    }
    if (dailyTarget <= 0) return (ops || []).map((o) => ({ ...o }));
    const takt = Math.max(0.05, effShift / dailyTarget);
    return (ops || []).map((raw) => {
      const op = { ...raw };
      if (op.is_shared_decoupled || normalizeIEMachineType(op.machine_type) === 'CHECKER' || Number(op.sam) <= 0) {
        return op;
      }
      const effFactor = ((Number(op.operator_eff_pct) || 100) / 100) * (isManual(op.machine_type) ? 1.0 : ((Number(op.machine_eff_pct) || 100) / 100));
      const reqWS = (Number(op.sam) / Math.max(0.1, effFactor)) / takt;
      const snapped = reqWS <= 0.52 ? 0.5 : Math.max(0.5, Math.ceil(reqWS * 2) / 2);
      op.no_of_ws = round2(snapped);
      op.operator_alloc = op.no_of_ws;
      return op;
    });
  }

  function autoAssignOBRFID(ops, availableReaders) {
    const liveNFC = Array.isArray(availableReaders)
      ? availableReaders.filter((r) => r.status === 'IN_SERVICE' && r.reader_type === 'NFC').map((r) => r.reader_id)
      : [];
    const liveUHF = Array.isArray(availableReaders)
      ? availableReaders.filter((r) => r.status === 'IN_SERVICE' && r.reader_type === 'UHF').map((r) => r.reader_id)
      : [];
    let nfcSeq = 0;
    let uhfSeq = 0;
    let sawAssemblyMerge = false;
    return (ops || []).map((raw) => {
      const op = { ...raw };
      const rank = sectionStageRank(op.section);
      const isChecker = normalizeIEMachineType(op.machine_type) === 'CHECKER';
      op.track_bundle_alone = false;
      op.track_bundle_with_bundle = false;
      op.track_bundle_to_single = false;
      op.track_single_pc = false;
      op.track_validate = isChecker;
      if (rank < 30) {
        op.reader_id = liveNFC.length ? liveNFC[nfcSeq % liveNFC.length] : `NFC-${nfcSeq + 1}`;
        nfcSeq += 1;
        if (!isChecker) op.track_bundle_alone = true;
      } else {
        op.reader_id = liveUHF.length ? liveUHF[uhfSeq % liveUHF.length] : `UHF-${uhfSeq + 1}`;
        uhfSeq += 1;
        if (!isChecker) {
          if (rank === 30 && !sawAssemblyMerge) {
            op.track_bundle_with_bundle = true;
            sawAssemblyMerge = true;
          } else {
            op.track_single_pc = true;
          }
        }
      }
      return op;
    });
  }

  function autoBalanceOperations(ops, opts, ownedByCanonical) {
    const o = opts || {};
    const shiftMin = Number(o.shift_minutes) > 0 ? Number(o.shift_minutes) : 480;
    const effPct = Number(o.target_efficiency_pct) > 0 ? Number(o.target_efficiency_pct) : 100;
    const effShift = shiftMin * (effPct / 100);
    const mode = String(o.mode || 'target').toLowerCase().trim() || 'target';
    const clubbing = o.enable_clubbing !== false;
    const assignRFID = o.auto_assign_rfid !== false;

    const before = computeBulletin(ops, shiftMin, effPct, 0, ownedByCanonical);
    if (!before.operations.length || before.summary.total_sam <= 0) {
      return { mode, operations: before.operations, summary: before.summary, clubbed_workstations: 0 };
    }

    let targetOutput = Number(o.desired_daily_output) > 0 ? Math.round(Number(o.desired_daily_output)) : 0;
    if (mode === 'manpower') {
      const mp = Number(o.desired_manpower) > 0 ? Number(o.desired_manpower) : Math.max(1, before.summary.direct_manpower_ws);
      const takt = before.summary.total_sam / mp;
      if (takt > 0) targetOutput = Math.round(effShift / takt);
    } else if (mode === 'roster') {
      const machSAM = {};
      for (const op of before.operations) {
        if (!isManual(op.machine_type) && op.sam > 0) {
          machSAM[op.machine_type] = (machSAM[op.machine_type] || 0) + op.sam;
        }
      }
      let maxOut = 0;
      for (const [mt, sam] of Object.entries(machSAM)) {
        const owned = lookupOwnedMachineCount(mt, ownedByCanonical);
        if (owned <= 0 || sam <= 0) continue;
        const capOut = Math.floor((owned * effShift) / sam);
        if (maxOut === 0 || capOut < maxOut) maxOut = capOut;
      }
      if (maxOut > 0) targetOutput = maxOut;
    } else {
      const orderQty = Number(o.order_qty) || 0;
      const availDays = Number(o.available_days) || 0;
      const lines = Math.max(1, Number(o.line_count) || 1);
      if (targetOutput <= 0 && orderQty > 0 && availDays > 0) {
        const effDays = Math.max(1, availDays - 1.67);
        targetOutput = Math.ceil(orderQty / (effDays * lines));
      }
      if (targetOutput <= 0) targetOutput = before.summary.peak_target || 500;
    }
    targetOutput = Math.max(10, targetOutput);
    const takt = Math.max(0.05, effShift / targetOutput);

    const balanced = before.operations.map((op) => ({ ...op }));
    const assigned = new Array(balanced.length).fill(false);
    const sectionDirectWS = {};
    let wsSeq = 0;
    let clubbedStations = 0;

    for (let i = 0; i < balanced.length; i++) {
      if (assigned[i]) continue;
      const op = balanced[i];
      if (op.is_shared_decoupled || op.machine_type === 'CHECKER' || op.sam <= 0) continue;

      if (clubbing && op.sam < takt * 0.85) {
        const cluster = [i];
        let clusterSAM = op.sam;
        for (let j = i + 1; j < balanced.length; j++) {
          if (assigned[j]) continue;
          const cand = balanced[j];
          if (cand.section !== op.section || cand.machine_type === 'CHECKER') break;
          if (cand.machine_type === op.machine_type && cand.sam > 0 && cand.sam < takt * 0.85 && (clusterSAM + cand.sam) <= takt * 1.04) {
            cluster.push(j);
            clusterSAM += cand.sam;
          }
        }
        if (cluster.length < 2) {
          const cell = [i];
          let cellSAM = op.sam;
          for (let j = i + 1; j < balanced.length; j++) {
            if (assigned[j]) continue;
            const cand = balanced[j];
            if (cand.section !== op.section || cand.machine_type === 'CHECKER') break;
            if (cand.machine_type === op.machine_type && cand.sam > 0 && cand.sam < takt * 0.85 && (cellSAM + cand.sam) <= takt * 2.04) {
              cell.push(j);
              cellSAM += cand.sam;
            }
          }
          if (cell.length >= 3 && Math.ceil(cellSAM / (takt * 1.04)) < cell.length) {
            cluster.splice(0, cluster.length, ...cell);
            clusterSAM = cellSAM;
          }
        }
        wsSeq += 1;
        const wsID = `WS-${String(wsSeq).padStart(2, '0')}`;
        if (cluster.length >= 2) {
          clubbedStations += 1;
          const clusterWS = Math.max(1.0, Math.ceil(clusterSAM / (takt * 1.04)));
          let sumAlloc = 0;
          cluster.forEach((idx, ci) => {
            assigned[idx] = true;
            balanced[idx].workstation_id = wsID;
            if (ci === cluster.length - 1) {
              balanced[idx].no_of_ws = Math.max(0.05, round2(clusterWS - sumAlloc));
            } else {
              const share = Math.max(0.05, round2((balanced[idx].sam / clusterSAM) * clusterWS));
              balanced[idx].no_of_ws = share;
              sumAlloc += share;
            }
            sectionDirectWS[balanced[idx].section] = (sectionDirectWS[balanced[idx].section] || 0) + balanced[idx].no_of_ws;
          });
          continue;
        }
      }

      assigned[i] = true;
      wsSeq += 1;
      op.workstation_id = `WS-${String(wsSeq).padStart(2, '0')}`;
      const rawWS = op.sam / takt;
      const allocWS = rawWS <= 0.52 ? 0.5 : Math.max(0.5, Math.ceil((op.sam / (takt * 1.05)) * 2) / 2);
      op.no_of_ws = round2(allocWS);
      sectionDirectWS[op.section] = (sectionDirectWS[op.section] || 0) + op.no_of_ws;
    }

    for (const op of balanced) {
      if (op.is_shared_decoupled) continue;
      if (op.machine_type === 'CHECKER') {
        wsSeq += 1;
        op.workstation_id = `QC-${String(wsSeq).padStart(2, '0')}`;
        op.no_of_ws = round2(Math.max(1.0, Math.round((sectionDirectWS[op.section] || 0) / 12)));
        op.track_validate = true;
      }
      op.operator_alloc = op.no_of_ws;
    }

    const withRFID = assignRFID ? autoAssignOBRFID(balanced) : balanced;
    const after = computeBulletin(withRFID, shiftMin, effPct, 0, ownedByCanonical);
    const plan = computeDeliveryFeasibility({
      orderQty: o.order_qty,
      availableDays: o.available_days,
      lineCount: o.line_count,
      achievableTargetPerLine: after.summary.achievable_target,
      totalSAM: after.summary.total_sam,
      targetEffPct: effPct,
      minuteCost: o.minute_cost,
      fobPrice: o.fob_price
    });
    return {
      mode,
      target_takt_minutes: round2(takt),
      target_daily_output: targetOutput,
      before_balance_eff_pct: before.summary.line_balance_eff_pct,
      after_balance_eff_pct: after.summary.line_balance_eff_pct,
      before_achievable_target: before.summary.achievable_target,
      after_achievable_target: after.summary.achievable_target,
      clubbed_workstations: clubbedStations,
      delivery_plan: plan,
      operations: after.operations,
      summary: after.summary
    };
  }

  function computeRemainingOperatorCap(opMaster, allocatedByOp, currentRowOpID) {
    if (!opMaster) return 0;
    const code = String(opMaster.employee_code || opMaster.id || '').trim().toUpperCase();
    if (!code) return 0;
    const used = Number((allocatedByOp && allocatedByOp[code]) || 0);
    const rem = Math.max(0, round2(1.0 - used));
    if (currentRowOpID && code === String(currentRowOpID).trim().toUpperCase()) {
      return Math.max(0.05, rem);
    }
    return rem;
  }

  function computeRemainingMachineCap(mcMaster, allocatedByMc, currentRowWsID) {
    if (!mcMaster) return 0;
    const id = String(mcMaster.id || '').trim().toUpperCase();
    const stId = String(mcMaster.station_id || '').trim().toUpperCase();
    const cur = String(currentRowWsID || '').trim().toUpperCase();
    if (mcMaster.is_shared_resource) return 1.0;
    if (cur && (id === cur || (stId && stId === cur))) return 1.0;
    const used = Number((allocatedByMc && (allocatedByMc[id] || (stId ? allocatedByMc[stId] : 0))) || 0);
    return Math.max(0, round2(1.0 - used));
  }

  function splitOperationByAllocations(baseOp, selectedOps, selectedMcs, dailyTarget, effShiftMin) {
    const opsArr = Array.isArray(selectedOps) ? selectedOps : [];
    const mcsArr = Array.isArray(selectedMcs) ? selectedMcs : [];
    const count = Math.max(1, opsArr.length, mcsArr.length);
    const sam = Math.max(0, Number(baseOp.sam) || 0);
    const shiftMin = Number(effShiftMin) > 0 ? Number(effShiftMin) : 336;
    const target = Math.max(0, Number(dailyTarget) || 0);
    const out = [];
    let remTarget = target;

    for (let i = 0; i < count; i++) {
      const selOp = opsArr[i] || null;
      const selMc = mcsArr[i] || mcsArr[0] || null;
      const sub = { ...baseOp };
      if (i > 0 && opsArr.length > 0) {
        sub.workstation_id = '';
        sub.machine_id = '';
        sub.reader_id = '';
      }
      if (selOp) {
        sub.operator_id = selOp.operator_id;
        sub.operator_eff_pct = Number(selOp.eff_pct) || 100;
        const maxCap = Number(selOp.avail_cap) > 0 ? Number(selOp.avail_cap) : 1.0;
        const fullOutput = sam > 0 ? (shiftMin / sam) * (sub.operator_eff_pct / 100) * maxCap : target;
        if (target > 0 && sam > 0 && fullOutput > 0) {
          const neededFrac = remTarget > 0 ? Math.min(maxCap, round2((remTarget / fullOutput) * maxCap)) : 0;
          sub.operator_alloc = Math.max(0.05, i === count - 1 && count > 1 ? Math.min(maxCap, Math.max(0.05, neededFrac || maxCap)) : maxCap);
          const covered = Math.round((shiftMin / sam) * (sub.operator_eff_pct / 100) * sub.operator_alloc);
          remTarget = Math.max(0, remTarget - covered);
          sub._overage_pcs = i === count - 1 && covered > remTarget ? Math.max(0, Math.round(fullOutput - ((target > 0 ? target : covered)))) : 0;
        } else {
          sub.operator_alloc = maxCap;
        }
      }
      if (selMc) {
        sub.workstation_id = selMc.workstation_id;
        sub.machine_id = selMc.machine_id || selMc.workstation_id;
        sub.machine_type = normalizeIEMachineType(selMc.machine_type || sub.machine_type);
        sub.machine_eff_pct = Number(selMc.machine_eff_pct) || 100;
        sub.is_shared_decoupled = !!selMc.is_shared_resource;
        sub.no_of_ws = selMc.is_shared_resource ? round2(1 / Math.max(1, count)) : Math.min(1.0, sub.operator_alloc || 1.0);
      }
      if (count > 1) {
        sub._sub_index = i + 1;
        sub._sub_total = count;
        if (opsArr.length > 1) {
          sub.is_shared_decoupled = false;
        }
      }
      out.push(sub);
    }
    return out;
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
      ['Total SAM', summary.total_sam.toFixed(2), 'Machine SAM', summary.machine_sam.toFixed(2), 'Manual SAM', summary.manual_sam.toFixed(2), 'Basic Pitch', summary.basic_pitch_time.toFixed(2), 'Achievable Target', summary.achievable_target, 'Peak Target', summary.peak_target, 'Total Manpower', summary.total_manpower].map(esc).join(','),
      '',
      ['Section', 'Sl #', 'Operator ID', 'W/S ID', 'Op ID', 'Operation Description', 'Op. Eff. %', 'Reader ID', 'Machine Type', 'SAM', 'Calc. Ops', 'No. of W/S', 'Target / Hr', 'Target / Day', 'Single Bundle', 'Bundle + Bundle', 'Bundle to Single', 'Single Pc', 'Validate'].map(esc).join(',')
    ];
    for (const op of operations) {
      lines.push([
        op.section, op.sl_no, op.operator_id, op.workstation_id, op.operation_id, op.description,
        `${(op.operator_eff_pct || 100).toFixed(0)}%`, op.reader_id, op.machine_type,
        op.sam.toFixed(2), op.no_of_operators.toFixed(1), op.no_of_ws.toFixed(2),
        op.target_per_hr, op.target_per_day,
        op.track_bundle_alone ? 'Y' : '', op.track_bundle_with_bundle ? 'Y' : '',
        op.track_bundle_to_single ? 'Y' : '',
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
      computeDeliveryFeasibility,
      computeOBValidityDuration,
      hasOverlappingUnavailability,
      isOperatorAvailable,
      isWorkstationAvailable,
      isOperationAvailable,
      deriveRowRFIDMode,
      autoPopulateWorkstationsFromPO,
      autoAssignOBRFID,
      autoBalanceOperations,
      sectionStageRank,
      sanitizeFabricLabel,
      normalizeIEMachineType,
      canonicalClassForIE,
      lookupOwnedMachineCount,
      computeRemainingOperatorCap,
      computeRemainingMachineCap,
      splitOperationByAllocations,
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
    operatorEffMap: {},
    operatorsList: [],
    factoryOperators: [],
    factoryMachines: [],
    masterOperations: [],
    rfidReaders: [],
    module02SAMMap: {},
    rfidSummary: null,
    bulletinsList: [],
    versions: [],
    sectionFilter: 'ALL',
    activeMachinesOnly: false,
    dirty: false,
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
      order_qty: 0,
      valid_from: '',
      valid_to: '',
      allowed_duration_minutes: 0,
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

  let toastTimer = null;
  function showToast(msg, cls) {
    const t = $('ob-toast');
    if (!t || !msg) return;
    t.textContent = msg;
    t.className = 'ob-toast no-print' + (cls ? ' ' + cls : '');
    t.hidden = false;
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => { t.hidden = true; }, 5500);
  }

  function flashTable() {
    const tbl = $('ob-ops-table');
    if (!tbl) return;
    tbl.classList.remove('ob-table-flash');
    void tbl.offsetWidth;
    tbl.classList.add('ob-table-flash');
  }

  function updateSaveDock() {
    const dot = $('ob-wip-sync-dot');
    const txt = $('ob-wip-sync-text');
    const btn = $('btn-save-draft');
    if (dot) dot.className = 'ob-wip-dot' + (state.dirty ? ' dirty' : '');
    if (btn) btn.hidden = isLocked();
    if (txt) {
      if (isLocked()) {
        txt.textContent = `Locked (${state.doc.approved_by || 'Approved'})`;
      } else if (state.dirty) {
        txt.textContent = 'Unsaved changes — click Save WIP';
      } else if (state.doc.id) {
        const st = String(state.doc.status || 'DRAFT').toUpperCase();
        const who = (st === 'MANAGER_REVIEWED' && state.doc.reviewed_by)
          ? state.doc.reviewed_by
          : (state.doc.prepared_by || state.doc.reviewed_by || state.currentActor || 'user');
        const when = state.doc.updated_at ? fmtDate(state.doc.updated_at) : '';
        txt.textContent = `Saved by ${who}${when ? ' · ' + when : ''}`;
      } else {
        txt.textContent = 'Ready — click Save WIP to share';
      }
    }
  }

  function markDirty() {
    if (isLocked()) return;
    state.dirty = true;
    updateSaveDock();
  }

  function setStatus(msg, cls) {
    const el = $('ob-status-banner');
    if (el) {
      el.className = 'ob-status' + (cls ? ' ' + cls : '');
      el.textContent = msg || '';
    }
    if (cls === 'ok' || cls === 'err') showToast(msg, cls);
  }

  function isLocked() {
    return String(state.doc.status || '').toUpperCase() === 'APPROVED';
  }

  function fmtDate(isoStr) {
    if (!isoStr) return '';
    const d = new Date(isoStr);
    if (Number.isNaN(d.getTime())) return String(isoStr);
    const dd = String(d.getDate()).padStart(2, '0');
    const mm = String(d.getMonth() + 1).padStart(2, '0');
    const yyyy = d.getFullYear();
    const hh = String(d.getHours()).padStart(2, '0');
    const min = String(d.getMinutes()).padStart(2, '0');
    return `${dd}-${mm}-${yyyy} ${hh}:${min}`;
  }

  function escHtml(v) {
    return String(v ?? '').replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
  }

  function toDateTimeLocalValue(raw) {
    if (!raw) return '';
    const pad = (n) => String(n).padStart(2, '0');
    if (raw instanceof Date) {
      if (Number.isNaN(raw.getTime())) return '';
      return `${raw.getFullYear()}-${pad(raw.getMonth() + 1)}-${pad(raw.getDate())}T${pad(raw.getHours())}:${pad(raw.getMinutes())}`;
    }
    const s = String(raw).trim();
    const wall = s.match(/^(\d{4}-\d{2}-\d{2})[T ](\d{2}:\d{2})/);
    if (wall) return `${wall[1]}T${wall[2]}`;
    const d = new Date(s);
    if (Number.isNaN(d.getTime())) return s.slice(0, 16);
    return `${d.getUTCFullYear()}-${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())}T${pad(d.getUTCHours())}:${pad(d.getUTCMinutes())}`;
  }

  function ensureDefaultValidityWindow(shipDateOpt) {
    const d = state.doc;
    if (!d.valid_from) {
      const now = new Date();
      const ss = String($('v70-shift-start')?.value || '09:00').trim();
      const m = ss.match(/^(\d{1,2}):(\d{2})$/);
      const sh = m ? Math.max(0, Math.min(23, parseInt(m[1], 10))) : 9;
      const sm = m ? Math.max(0, Math.min(59, parseInt(m[2], 10))) : 0;
      now.setHours(sh, sm, 0, 0);
      d.valid_from = toDateTimeLocalValue(now);
    }
    if (shipDateOpt && !d.delivery_date) {
      const sd = String(shipDateOpt).trim();
      const mdy = sd.match(/^(\d{1,2})\/(\d{1,2})\/(\d{4})$/);
      if (mdy) {
        d.delivery_date = `${mdy[3]}-${mdy[1].padStart(2, '0')}-${mdy[2].padStart(2, '0')}`;
      } else if (/^\d{4}-\d{2}-\d{2}/.test(sd)) {
        d.delivery_date = sd.slice(0, 10);
      } else {
        const parsed = new Date(sd);
        if (!Number.isNaN(parsed.getTime())) {
          const pad = (n) => String(n).padStart(2, '0');
          d.delivery_date = `${parsed.getFullYear()}-${pad(parsed.getMonth() + 1)}-${pad(parsed.getDate())}`;
        }
      }
    }
    if (!d.valid_to && !(Number(d.order_qty) > 0 && Number(d.planned_target_per_day) > 0)) {
      const start = new Date(d.valid_from);
      const end = new Date((Number.isNaN(start.getTime()) ? Date.now() : start.getTime()) + 14 * 86400000);
      end.setHours(17, 30, 0, 0);
      d.valid_to = toDateTimeLocalValue(end);
    }
  }

  function updateValidityDisplay() {
    const d = state.doc;
    const vfEl = $('inp-valid-from');
    const vtEl = $('inp-valid-to');
    const durEl = $('ob-validity-duration');
    const vf = vfEl ? vfEl.value : toDateTimeLocalValue(d.valid_from);
    const vt = vtEl ? vtEl.value : toDateTimeLocalValue(d.valid_to);
    const info = computeOBValidityDuration(vf, vt, d.shift_minutes || 480);
    d.allowed_duration_minutes = info.minutes;
    if (durEl) durEl.textContent = info.label;
    if ($('pr-valid-from')) $('pr-valid-from').textContent = vf ? vf.replace('T', ' ') : '—';
    if ($('pr-valid-to')) $('pr-valid-to').textContent = vt ? vt.replace('T', ' ') : '—';
    if (info.days > 0 && $('inp-avail-days') && !Number($('inp-avail-days').value)) {
      $('inp-avail-days').value = String(info.days);
    }
    return info;
  }

  function syncHeaderPrintMirrors() {
    const pairs = [
      ['inp-buyer', 'pr-buyer'], ['inp-style', 'pr-style'], ['inp-po', 'pr-po'], ['v70-hdr-delivery', 'pr-delivery'],
      ['inp-ref', 'pr-ref'], ['inp-size-range', 'pr-size-range'], ['inp-desc', 'pr-desc'], ['inp-fabric', 'pr-fabric']
    ];
    for (const [inpID, prID] of pairs) {
      const pr = $(prID);
      const inp = $(inpID);
      if (pr && inp) pr.textContent = inp.value.trim();
    }
    updateValidityDisplay();
  }

  function refreshOBDrawings() {
    const host = $('ob-drawings-host');
    if (!host || !window.AgiparelDrawingsPanel) return;
    const style = String($('inp-style')?.value || state.doc.style_code || '').trim().toUpperCase();
    const po = String($('inp-po')?.value || state.doc.po_number || '').trim();
    void window.AgiparelDrawingsPanel.loadInto(host, { style, po, limit: 10 }, {
      title: 'Tech Pack Drawings & Construction Sketches (In-Situ Reference)',
      defaultOpen: false
    });
  }

  function syncHeaderInputsFromState() {
    const d = state.doc;
    d.fabric = sanitizeFabricLabel(d.fabric || '');
    window.__agiparelOBDoc = d;
    window.__agiparelOBRender = renderSheet;
    window.__agiparelUpdateValidity = updateValidityDisplay;
    window.__agiparelMarkDirty = markDirty;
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
    if ($('v70-hdr-cut-allow') && d.cutting_allowance_pct != null) $('v70-hdr-cut-allow').value = d.cutting_allowance_pct;
    if ($('v70-hdr-startup') && d.startup_hours != null) $('v70-hdr-startup').value = d.startup_hours;
    if (Number(d.order_qty) > 0 && $('inp-order-qty')) {
      $('inp-order-qty').value = String(d.order_qty);
    }
    ensureDefaultValidityWindow();
    if ($('inp-valid-from')) $('inp-valid-from').value = toDateTimeLocalValue(d.valid_from);
    if ($('inp-valid-to')) $('inp-valid-to').value = toDateTimeLocalValue(d.valid_to);
    $('inp-approval-note').value = d.approval_note || '';
    syncHeaderPrintMirrors();
    window.dispatchEvent(new CustomEvent('agiparel:ob-synced', { detail: d }));

    const locked = isLocked();
    ['inp-buyer', 'inp-style', 'inp-po', 'inp-ref', 'inp-size-range', 'inp-desc', 'inp-fabric', 'inp-shift-min', 'inp-eff-pct', 'inp-planned-target', 'inp-valid-from', 'inp-valid-to', 'v70-hdr-delivery', 'v70-hdr-startup', 'v70-hdr-cut-allow', 'v70-shifts-per-day', 'v70-btn-add-shift-override', 'v70-shift-start', 'v70-btn-add-break', 'v70-btn-pull-holidays-inline']
      .forEach((id) => { const el = $(id); if (el) el.disabled = locked; });
    ['v70-breaks-list', 'v70-off-cal-months'].forEach((cid) => {
      const box = $(cid);
      if (!box) return;
      box.querySelectorAll('input, button, select').forEach((ctrl) => { ctrl.disabled = locked; });
    });

    $('btn-add-op').disabled = locked;
    if ($('btn-auto-balance')) $('btn-auto-balance').disabled = locked;
    if ($('btn-auto-rfid')) $('btn-auto-rfid').disabled = locked;
    $('btn-import-ch02').disabled = locked;
    $('btn-save-draft').hidden = locked;
    $('btn-mgr-review').hidden = true;
    $('btn-approve').hidden = true;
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
    // Costing fields (CPM / FOB) are visible to all factory staff (CEO-only costing restriction voided)
    document.querySelectorAll('.ob-ceo-only').forEach((el) => { el.hidden = false; });
    const balChip = $('ob-balancer-chip');
    if (balChip) {
      const oq = Number($('inp-order-qty')?.value || 0);
      const ln = Number($('inp-line-count')?.value || 1);
      balChip.textContent = oq > 0 ? `${oq.toLocaleString()} pcs · ${ln} line${ln === 1 ? '' : 's'}` : 'Goal · Qty · Days · Lines';
    }
    refreshOBDrawings();
  }

  function renderSectionFilters(sectionSummary) {
    const host = $('ob-section-filters');
    if (!host) return;
    host.replaceChildren();
    const totalOps = state.doc.operations.length;
    const selectSection = (val, label) => {
      state.sectionFilter = val;
      renderSheet();
      flashTable();
      const secEl = $('ob-ops-section');
      if (secEl && typeof secEl.scrollIntoView === 'function') {
        secEl.scrollIntoView({ behavior: 'smooth', block: 'start' });
      }
      showToast(val === 'ALL' ? `Showing all ${totalOps} operations.` : `Filtered table to ${label}.`, 'ok');
    };
    const mkPill = (val, label) => {
      const b = document.createElement('button');
      b.type = 'button';
      b.className = 'ob-filter-pill' + (state.sectionFilter === val ? ' active' : '');
      b.setAttribute('aria-pressed', state.sectionFilter === val ? 'true' : 'false');
      b.textContent = label;
      b.addEventListener('click', () => selectSection(val, label));
      host.appendChild(b);
    };
    mkPill('ALL', `All Sections (${totalOps})`);
    // Only show sections that actually exist in THIS garment's bulletin (never hardcoded trouser/shirt parts!)
    for (const s of sectionSummary) {
      mkPill(s.section, `${s.section} (${s.op_count})`);
    }
    const banner = $('ob-section-active-banner');
    if (banner) {
      if (state.sectionFilter === 'ALL') {
        banner.hidden = true;
        banner.replaceChildren();
      } else {
        const cur = sectionSummary.find((x) => x.section === state.sectionFilter);
        banner.hidden = false;
        banner.replaceChildren();
        banner.appendChild(document.createTextNode(`Showing: ${state.sectionFilter} (${cur ? cur.op_count : 0} of ${totalOps} ops) `));
        const clr = document.createElement('button');
        clr.type = 'button';
        clr.className = 'ob-mini-btn';
        clr.style.marginLeft = '6px';
        clr.textContent = 'Show All';
        clr.addEventListener('click', () => selectSection('ALL', 'All Sections'));
        banner.appendChild(clr);
      }
    }
  }

  function renderSheet() {
    const d = state.doc;
    const locked = isLocked();
    const orderQtyVal = Number($('inp-order-qty')?.value || 0);
    const { operations, summary } = computeBulletin(
      d.operations, d.shift_minutes, d.target_efficiency_pct, d.planned_target_per_day, state.ownedMachines, orderQtyVal
    );
    const ieCfg = window.__agiparelIESettings || { secondOpPct: 90, thirdOpPct: 80, greenMinPct: 100, amberMinPct: 90, defaultEffPct: 80 };
    const obStatusV69 = String(d.status || 'DRAFT').toUpperCase();
    const allowLibSync = (obStatusV69 === 'DRAFT' || obStatusV69 === 'RETURNED');
    const libByCode = new Map((state.masterOperations || []).map((m) => [String(m.op_code || '').trim().toUpperCase(), m]));
    const opOrderByOperator = new Map();
    const shiftHrsV69 = Math.max(1, (Number(d.shift_minutes) || 480) / 60);
    const targetHrV69 = (Number(d.planned_target_per_day) || 0) / shiftHrsV69;
    const capByOpKey = new Map();
    for (const op of operations) {
      if (allowLibSync && op.operation_id) {
        const lib = libByCode.get(String(op.operation_id).trim().toUpperCase());
        if (lib) {
          const des = Number(lib.desired_sam || lib.base_sam) || 0;
          const best = Number(lib.best_sam_achieved) || 0;
          const avg = Number(lib.average_sam) || 0;
          if (des > 0) op.desired_sam = des;
          if (best > 0) op.best_sam_achieved = best;
          if (avg > 0) op.average_sam = avg;
          const plan = best > 0 ? best : des;
          if (plan > 0) {
            op.planning_sam = plan;
            op.sam = plan;
          }
        }
      }
      const opId = String(op.operator_id || '').trim().toUpperCase();
      let order = 1;
      if (opId) {
        order = (opOrderByOperator.get(opId) || 0) + 1;
        opOrderByOperator.set(opId, order);
      }
      const decay = order === 1 ? 1.0 : (order === 2 ? (ieCfg.secondOpPct / 100) : (ieCfg.thirdOpPct / 100));
      op.operation_order = order;
      op.decay_factor = decay;
      const planSam = Number(op.planning_sam || op.best_sam_achieved || op.desired_sam || op.sam) || 0;
      const eff = (Number(op.operator_eff_pct || op.operator_efficiency_pct) || ieCfg.defaultEffPct || 80) / 100;
      const share = Number(op.operator_alloc) > 0
        ? Math.min(1, Number(op.operator_alloc))
        : ((Number(op.operator_alloc_pct) || 100) / 100);
      const rowCapHr = (opId && planSam > 0) ? (60 / planSam) * eff * decay * share : 0;
      op._row_cap_hr = Math.round(rowCapHr * 100) / 100;
      const opKey = String(op.operation_id || op.description || op.sl_no).trim().toUpperCase();
      capByOpKey.set(opKey, (capByOpKey.get(opKey) || 0) + rowCapHr);
    }
    for (const op of operations) {
      const planSam = Number(op.planning_sam || op.best_sam_achieved || op.desired_sam || op.sam) || 0;
      const opKey = String(op.operation_id || op.description || op.sl_no).trim().toUpperCase();
      const totalCapHr = Math.round((capByOpKey.get(opKey) || 0) * 100) / 100;
      const theoOps = targetHrV69 > 0 && planSam > 0 ? Math.round(((targetHrV69 * planSam) / 60) * 100) / 100 : 0;
      const balPct = targetHrV69 > 0 ? Math.round((totalCapHr / targetHrV69) * 1000) / 10 : 100;
      op.theoretical_ops = theoOps;
      op.assigned_cap_hr = totalCapHr;
      op.target_hr = Math.round(targetHrV69 * 100) / 100;
      op.balance_pct = balPct;
      op.balance_color = balPct >= ieCfg.greenMinPct ? 'GREEN' : (balPct >= ieCfg.amberMinPct ? 'AMBER' : 'RED');
    }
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

    // KPIs (Honest Bottleneck Achievable vs. Theoretical Peak)
    $('kpi-total-sam').textContent = summary.total_sam.toFixed(2);
    $('kpi-machine-sam').textContent = summary.machine_sam.toFixed(2);
    $('kpi-manual-sam').textContent = summary.manual_sam.toFixed(2);
    $('kpi-pitch').textContent = summary.effective_pitch_time > 0 && Math.abs(summary.effective_pitch_time - summary.basic_pitch_time) > 0.01
      ? `${summary.basic_pitch_time.toFixed(2)} / ${summary.effective_pitch_time.toFixed(2)}`
      : summary.basic_pitch_time.toFixed(2);
    $('kpi-shift-eff').textContent = `${getLiveShiftMinutes()} min @ ${getLiveEfficiencyPct()}%`;
    $('kpi-balance-eff').textContent = summary.line_balance_eff_pct > 0 ? `${summary.line_balance_eff_pct.toFixed(1)}%` : '—';
    $('kpi-bottleneck').textContent = summary.bottleneck_operation_id
      ? `${summary.bottleneck_operation_id} (${summary.bottleneck_cycle_time.toFixed(2)} min/ws)`
      : '—';

    $('kpi-peak-target').textContent = summary.achievable_target > 0 && summary.achievable_target !== summary.peak_target
      ? `${summary.achievable_target.toLocaleString()} / day (Peak ${summary.peak_target.toLocaleString()})`
      : summary.achievable_target.toLocaleString();
    $('kpi-peak-mc').textContent = summary.achievable_pcs_per_mc !== summary.peak_pcs_per_mc
      ? `${summary.achievable_pcs_per_mc.toLocaleString()} (Peak ${summary.peak_pcs_per_mc.toLocaleString()})`
      : summary.peak_pcs_per_mc.toLocaleString();
    const distinctOps = new Set((state.doc.operations || [])
      .filter((o) => String(o.operator_id || '').trim() && !isManual(o.machine_type))
      .map((o) => String(o.operator_id || '').trim().toUpperCase())).size;
    const displayOps = distinctOps > 0 ? distinctOps : summary.no_of_operators;
    $('kpi-operators').textContent = String(displayOps);
    $('kpi-helpers').textContent = String(summary.no_of_helpers);
    $('kpi-press').textContent = String(summary.no_of_press_men);
    $('kpi-checkers').textContent = String(summary.no_of_checkers);
    $('kpi-total-mp').textContent = summary.unique_workstations > 0 && summary.unique_workstations !== summary.total_manpower
      ? `${summary.total_manpower} (${summary.unique_workstations} W/S)`
      : String(summary.total_manpower);

    // Live Delivery Feasibility & Commercial Readout
    const feasEl = $('ob-feasibility-summary');
    if (feasEl) {
      const plan = computeDeliveryFeasibility({
        orderQty: $('inp-order-qty')?.value,
        availableDays: $('inp-avail-days')?.value,
        lineCount: $('inp-line-count')?.value || 1,
        achievableTargetPerLine: summary.achievable_target,
        totalSAM: summary.total_sam,
        targetEffPct: d.target_efficiency_pct || 100,
        minuteCost: $('inp-minute-cost')?.value,
        fobPrice: $('inp-fob-price')?.value
      });
      if (!plan) {
        feasEl.className = 'ob-feasibility-summary';
        feasEl.textContent = 'Enter Order Qty & Available Days to check learning-curve ramp schedule, recommended lines, and CM / FOB share.';
      } else {
        const parts = [];
        if (plan.order_qty > 0) {
          parts.push(`${plan.order_qty.toLocaleString()} pcs · ${plan.line_count} line(s) @ ${plan.combined_daily_target.toLocaleString()}/day → ${plan.estimated_sewing_days} sewing days (incl. 5-day ramp)`);
          if (plan.available_days > 0) {
            const tag = plan.schedule_status === 'ON_TRACK' ? 'ON TRACK' : plan.schedule_status === 'TIGHT' ? 'TIGHT' : `LATE RISK (need ${plan.recommended_lines} line(s) for ${plan.available_days}d)`;
            parts.push(tag);
          }
        }
        if (plan.cm_cost_per_piece > 0) {
          parts.push(`CM $${plan.cm_cost_per_piece.toFixed(2)}/pc${plan.cm_share_of_fob_pct > 0 ? ` (${plan.cm_share_of_fob_pct.toFixed(1)}% of FOB)` : ''}`);
        }
        feasEl.className = 'ob-feasibility-summary' + (plan.schedule_status ? ` status-${plan.schedule_status}` : '');
        feasEl.textContent = parts.join(' · ');
      }
    }

    // Bottleneck & Warning Advisories Banner with 1-Click Manager Fixes
    const advEl = $('ob-advisories-bar');
    if (advEl) {
      const warnings = [...(summary.governance_warnings || [])];
      // Module 01 Operator & Machine availability / operation capability advisories
      for (const op of operations) {
        if (op.operator_id) {
          const fmOp = lookupOperatorMaster(op.operator_id);
          if (fmOp) {
            if (Array.isArray(fmOp.unavailable_windows) && fmOp.unavailable_windows.length) {
              const r = fmOp.unavailable_windows.map((u) => [u.from_date, u.to_date, u.reason].filter(Boolean).join(' ')).join('; ');
              warnings.push(`Operator ${fmOp.name} (${op.operator_id}) on ${op.operation_id} has unavailability noted (${r}). Suggested fix: Assign a backup operator or adjust fractional Op. Alloc.`);
            }
            if (Array.isArray(fmOp.capabilities) && fmOp.capabilities.length && op.description) {
              const descLow = op.description.toLowerCase();
              const idLow = (op.operation_id || '').toLowerCase();
              const matched = fmOp.capabilities.some((c) =>
                (c.operation_id && c.operation_id.toLowerCase() === idLow) ||
                (c.operation_name && (descLow.includes(c.operation_name.toLowerCase()) || c.operation_name.toLowerCase().includes(descLow)))
              );
              if (!matched) {
                const known = fmOp.capabilities.map((c) => c.operation_name).slice(0, 3).join(', ');
                warnings.push(`Operator ${fmOp.name} (${op.operator_id}) is trained on [${known}], not "${op.description}". Suggested fix: Pick an operator with this operation capability in Module 01 or lower Op. Eff. % for ramp-up.`);
              }
            }
          }
        }
        if (op.machine_id) {
          const fmMc = lookupMachineMaster(op.machine_id);
          if (fmMc && fmMc.status === 'BREAKDOWN') {
            warnings.push(`Machine ${fmMc.id} (${fmMc.machine_type}) on ${op.operation_id} is currently in BREAKDOWN status. Suggested fix: Switch to an active Machine ID or dispatch Mechanic.`);
          } else if (fmMc && Array.isArray(fmMc.unavailable_windows) && fmMc.unavailable_windows.length) {
            const r = fmMc.unavailable_windows.map((u) => [u.from_date, u.to_date, u.reason].filter(Boolean).join(' ')).join('; ');
            warnings.push(`Machine ${fmMc.id} on ${op.operation_id} has a maintenance/unavailability window (${r}). Suggested fix: Assign a backup machine or adjust schedule.`);
          }
        }
      }
      if (d.prepared_by && d.reviewed_by && d.prepared_by.toLowerCase() === d.reviewed_by.toLowerCase()) {
        warnings.push(`Same person prepared and reviewed (${d.prepared_by}). Suggested fix: Have a second manager or owner sign off before sending to the floor.`);
      }
      const advSum = $('ob-advisories-summary');
      const advList = $('ob-advisories-list');
      if (!warnings.length) {
        advEl.hidden = true;
        advEl.open = false;
        if (advList) advList.replaceChildren();
      } else {
        advEl.hidden = false;
        advEl.className = 'ob-advisories-bar ob-advisories-compact no-print' + (summary.machine_shortage_count > 0 ? ' has-critical' : '');
        if (advSum) {
          const shortTag = summary.machine_shortage_count > 0 ? ` · ${summary.machine_shortage_count} machine type shortage(s)` : '';
          advSum.textContent = `⚠ ${warnings.length} Advisory${warnings.length === 1 ? '' : 's'}${shortTag} — click to review & fix`;
        }
        const targetHost = advList || advEl;
        targetHost.replaceChildren();
        for (const w of warnings) {
          const row = document.createElement('div');
          row.style.cssText = 'display:flex;flex-wrap:wrap;gap:8px;align-items:center;justify-content:space-between;margin:3px 0;';
          const txt = document.createElement('span');
          txt.textContent = '⚠ ' + w;
          row.appendChild(txt);
          if (!locked) {
            const btnWrap = document.createElement('span');
            btnWrap.style.cssText = 'display:inline-flex;gap:6px;flex-wrap:wrap;';
            if (/bottleneck/i.test(w) && summary.bottleneck_operation_id) {
              const b1 = document.createElement('button');
              b1.type = 'button'; b1.className = 'ob-mini-btn';
              b1.textContent = `+1 W/S on ${summary.bottleneck_operation_id}`;
              b1.addEventListener('click', () => {
                const targetOp = state.doc.operations.find((o) => o.operation_id === summary.bottleneck_operation_id);
                if (targetOp) { targetOp.no_of_ws = round2((Number(targetOp.no_of_ws) || 1) + 1); targetOp.operator_alloc = targetOp.no_of_ws; renderSheet(); setStatus(`Added +1 workstation on bottleneck ${summary.bottleneck_operation_id}.`, 'ok'); }
              });
              const b2 = document.createElement('button');
              b2.type = 'button'; b2.className = 'ob-mini-btn';
              b2.textContent = '⚡ Auto-Balance Line';
              b2.addEventListener('click', () => { void runAutoBalance(); });
              btnWrap.append(b1, b2);
            } else if (/Machine shortage/i.test(w)) {
              const b1 = document.createElement('button');
              b1.type = 'button'; b1.className = 'ob-mini-btn';
              b1.textContent = 'Fit Factory Machines';
              b1.addEventListener('click', () => {
                if ($('sel-balance-mode')) $('sel-balance-mode').value = 'roster';
                void runAutoBalance('roster');
              });
              btnWrap.appendChild(b1);
            } else if (/theoretical max/i.test(w)) {
              const b1 = document.createElement('button');
              b1.type = 'button'; b1.className = 'ob-mini-btn';
              b1.textContent = 'Set 70% Line Eff.';
              b1.addEventListener('click', () => {
                state.doc.target_efficiency_pct = 70;
                if ($('inp-eff-pct')) $('inp-eff-pct').value = '70';
                renderSheet();
                flashTable();
                setStatus('Line efficiency set to realistic 70%.', 'ok');
              });
              btnWrap.appendChild(b1);
            } else if (/Quality Checker/i.test(w)) {
              const b1 = document.createElement('button');
              b1.type = 'button'; b1.className = 'ob-mini-btn';
              b1.textContent = '+ Add Endline QC Checker';
              b1.addEventListener('click', () => {
                state.doc.operations.push({
                  section: 'Pressing & QC',
                  operation_id: 'QC-END',
                  description: 'Endline Quality Check',
                  operator_eff_pct: 100,
                  machine_type: 'CHECKER',
                  sam: 0,
                  no_of_ws: 1,
                  track_validate: true
                });
                state.sectionFilter = 'ALL';
                renderSheet();
                flashTable();
                setStatus('Added Endline Quality Check (CHECKER) row.', 'ok');
              });
              btnWrap.appendChild(b1);
            }
            if (btnWrap.children.length) row.appendChild(btnWrap);
          }
          targetHost.appendChild(row);
        }
      }
    }
    syncHeaderPrintMirrors();
    updateSaveDock();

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
      tr.innerHTML = `<td colspan="15" style="text-align:center;padding:18px;color:#64748b;">No operations yet. Click <strong>+ Add Op</strong> or <strong>Import Buyer Order Draft</strong> to build the Operation Bulletin.</td>`;
      tbody.appendChild(tr);
    } else {
      // Pre-compute running allocations as we walk down the OB so idle capacity stays AVAILABLE for later operations
      const vfVal = $('inp-valid-from')?.value || d.valid_from || '';
      const vtVal = $('inp-valid-to')?.value || d.valid_to || '';
      const allocatedByOp = {};
      const allocatedByMc = {};
      const usedOpIDs = new Set();
      for (const o of operations) {
        if (o.operation_id) usedOpIDs.add(String(o.operation_id).trim().toUpperCase());
        if (o.is_shared_decoupled) continue;
        if (o.operator_id) {
          const ok = String(o.operator_id).trim().toUpperCase();
          allocatedByOp[ok] = (allocatedByOp[ok] || 0) + (Number(o.operator_alloc || o.no_of_ws) || 0);
        }
        const mKey = String(o.machine_id || o.workstation_id || '').trim().toUpperCase();
        if (mKey) {
          allocatedByMc[mKey] = (allocatedByMc[mKey] || 0) + (Number(o.no_of_ws) || 0);
        }
      }
      const inServiceReaders = (state.rfidReaders || []).filter((r) => r.status === 'IN_SERVICE');
      const opGroupOutput = {};
      for (const o of state.doc.operations || []) {
        const ok = String(o.operation_id || '').trim().toUpperCase();
        if (!ok || !String(o.operator_id || '').trim()) continue;
        const samO = Number(o.sam) || 0;
        if (samO <= 0) continue;
        const allocO = Number(o.operator_alloc > 0 ? o.operator_alloc : o.no_of_ws) || 1;
        const effO = (Number(o.operator_eff_pct) || 100) / 100;
        const shiftO = Number(state.doc.shift_minutes) || 480;
        if (!opGroupOutput[ok]) opGroupOutput[ok] = { day: 0, hr: 0, rows: 0 };
        opGroupOutput[ok].day += Math.round((shiftO / samO) * allocO * effO);
        opGroupOutput[ok].hr += (60 / samO) * allocO * effO;
        opGroupOutput[ok].rows += 1;
      }
      const globalOpAlloc = {};
      const opRowTotals = {};
      const opRowSeen = {};
      for (const o of state.doc.operations || []) {
        const ok = String(o.operation_id || '').trim().toUpperCase();
        if (ok) opRowTotals[ok] = (opRowTotals[ok] || 0) + 1;
        if (!o.is_shared_decoupled && o.operator_id) {
          const pk = String(o.operator_id).trim().toUpperCase();
          globalOpAlloc[pk] = round2((globalOpAlloc[pk] || 0) + (Number(o.operator_alloc > 0 ? o.operator_alloc : o.no_of_ws) || 0));
        }
      }
      const shiftMinLocal = getLiveShiftMinutes();
      const plannedDayLocal = Number(state.doc.planned_target_per_day) || summary.achievable_target || summary.peak_target || 0;
      const opCoveredDayLocal = {};
      for (const o of state.doc.operations || []) {
        const ok = String(o.operation_id || '').trim().toUpperCase();
        if (ok && String(o.operator_id || '').trim()) {
          const sVal = Math.max(0, Number(o.sam) || 0);
          const aVal = Number(o.operator_alloc > 0 ? o.operator_alloc : o.no_of_ws) || 1;
          const eVal = (Number(o.operator_eff_pct) || 100) / 100;
          const outDay = sVal > 0 ? Math.round((shiftMinLocal / sVal) * aVal * eVal) : plannedDayLocal;
          opCoveredDayLocal[ok] = (opCoveredDayLocal[ok] || 0) + outDay;
        }
      }
      for (const o of state.doc.operations || []) {
        const ok = String(o.operation_id || '').trim().toUpperCase();
        if (ok && opRowTotals[ok] > 1) {
          opRowSeen[ok] = (opRowSeen[ok] || 0) + 1;
          o._sub_index = opRowSeen[ok];
          o._sub_total = opRowTotals[ok];
        } else {
          delete o._sub_index;
          delete o._sub_total;
        }
      }

      for (const [secName, items] of secBuckets.entries()) {
        const sr = summary.section_summary.find((x) => x.section === secName);
        const secTr = document.createElement('tr');
        secTr.className = 'ob-sec-row';
        const secTd = document.createElement('td');
        secTd.colSpan = 16;
        secTd.innerHTML = `<div class="ob-sec-flex"><span>${escHtml(secName)}</span><span style="display:inline-flex;align-items:center;gap:10px;"><span class="ob-sec-sub">${sr ? `${sr.op_count} ops · SAM ${sr.total_sam.toFixed(2)} · W/S ${sr.total_ws.toFixed(2)}` : ''}</span>${locked ? '' : '<button type="button" class="ob-mini-btn no-print ob-sec-add-op-btn" style="padding:2px 8px;font-size:11px;font-weight:700;">+ Add Op</button><button type="button" class="ob-mini-btn no-print ob-sec-add-qc-btn" style="padding:2px 8px;font-size:11px;font-weight:700;background:#e0f2fe;color:#075985;border-color:#7dd3fc;">+ Add QC Gate</button>'}</span></div>`;
        const secAddBtn = secTd.querySelector('.ob-sec-add-op-btn');
        if (secAddBtn) {
          secAddBtn.addEventListener('click', () => {
            const n = state.doc.operations.length + 1;
            const newIdx = state.doc.operations.length;
            state.doc.operations.push({
              section: secName,
              operation_id: `OP-${String(n).padStart(3, '0')}`,
              description: 'New Operation',
              operator_eff_pct: 100,
              machine_eff_pct: 100,
              machine_type: secName === 'Quality & Pressing' ? 'CHECKER' : 'SNLS',
              sam: 0.50,
              desired_sam: 0.50,
              planning_sam: 0.50,
              no_of_ws: 1,
              operator_alloc: 1,
              reader_id: '',
              track_bundle_alone: secName !== 'Assembly' && secName !== 'Quality & Pressing',
              track_validate: secName === 'Quality & Pressing'
            });
            markDirty();
            renderSheet();
            openQuickAddMasterOpModal(newIdx);
          });
        }
        const secQcBtn = secTd.querySelector('.ob-sec-add-qc-btn');
        if (secQcBtn) {
          secQcBtn.addEventListener('click', () => {
            const existingCheckers = (state.doc.operations || []).filter((x) => String(x.machine_type || '').toUpperCase() === 'CHECKER').length;
            state.doc.operations.push({
              section: secName,
              operation_id: `CH-${existingCheckers + 1}`,
              description: `${secName} 100% Inspection`,
              frequency: 1,
              operator_eff_pct: 100,
              machine_eff_pct: 100,
              machine_type: 'CHECKER',
              sam: 0.00,
              desired_sam: 0.00,
              planning_sam: 0.00,
              no_of_ws: 1,
              operator_alloc: 1,
              reader_id: '',
              track_bundle_alone: secName !== 'Assembly',
              track_single_pc: secName === 'Assembly',
              track_validate: true,
              validator_instruction: `Validator must manually inspect and validate ${secName} 100% Inspection in the operations line.`
            });
            markDirty();
            renderSheet();
            setStatus(`Added 0.00 SAM QC Gate (CH-${existingCheckers + 1}) to ${secName}.`, 'ok');
          });
        }
        secTr.appendChild(secTd);
        tbody.appendChild(secTr);

        for (const { op, gIdx } of items) {
          const tr = document.createElement('tr');
          if (op.is_shared_decoupled) tr.className = 'ob-row-shared';
          else if (op.machine_type === 'I-TABLE') tr.className = 'ob-row-itable';
          else if (op.machine_type === 'CHECKER') tr.className = 'ob-row-checker';
          else if (op.machine_type === 'HELPER') tr.className = 'ob-row-helper';

          const addPrintSpan = (td, text) => {
            const sp = document.createElement('span');
            sp.className = 'ob-print-val';
            sp.textContent = text || '';
            td.appendChild(sp);
          };

          // Detect shared clubbed workstations (2+ ops sharing same WorkstationID)
          const wsSharedCount = op.workstation_id
            ? operations.filter((x) => x.workstation_id === op.workstation_id).length
            : 0;

          const mkTextTd = (val, field, cls, placeholder, showClubBadge) => {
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
              addPrintSpan(td, val || '');
            }
            if (showClubBadge && wsSharedCount >= 2) {
              const cb = document.createElement('span');
              cb.className = 'ob-club-badge no-print';
              cb.title = `Shared clubbed workstation (${wsSharedCount} ops combined)`;
              cb.textContent = `×${wsSharedCount}`;
              td.appendChild(cb);
            }
            tr.appendChild(td);
          };

          // 1. S.No
          const slTd = document.createElement('td');
          slTd.className = 'col-sl';
          slTd.textContent = String(op.sl_no);
          tr.appendChild(slTd);

          // 2. Operation ID (section-scoped dropdown: shows only operations belonging to this section)
          const opCodeCell = document.createElement('td');
          opCodeCell.className = 'col-opid ob-bold';
          const curCode = String(op.operation_id || '').trim();
          if (locked) {
            opCodeCell.textContent = curCode || '—';
          } else {
            const codeSel = document.createElement('select');
            codeSel.className = 'ob-select-cell';
            codeSel.title = `Operations in ${op.section} — pick an operation or add a new one`;
            const rowSecNorm = normalizeSectionName(op.section);
            const ptypeHint = `${document.getElementById('v70-ptype-sel')?.value || ''} ${state.doc.description || ''}`.toUpperCase();
            const isPantStyle = /PANT|TROUSER|DENIM|JEAN|CHINO|SHORT/.test(ptypeHint);
            const isShirtStyle = !isPantStyle && /SHIRT|BLOUSE/.test(ptypeHint);
            const isKnitStyle = !isPantStyle && !isShirtStyle && /KNIT|TEE|POLO|HOODIE/.test(ptypeHint);
            const secLibOps = (state.masterOperations || []).filter((lib) => {
              const libCode = String(lib.op_code || '').trim();
              if (!libCode) return false;
              const libU = libCode.toUpperCase();
              if (curCode && libU === curCode.toUpperCase()) return true;
              const libSec = inferSectionFromOp({ section: lib.section_name || lib.section || '', operation_id: libCode, description: lib.op_name || '' });
              if (libSec !== rowSecNorm) return false;
              if (isPantStyle && (libU.startsWith('SH-') || libU.startsWith('KN-') || libU.startsWith('OW-') || libU === 'PR-FUSE-SH')) return false;
              if (isShirtStyle && (libU.startsWith('KN-') || libU.startsWith('OW-') || libU.startsWith('WB-'))) return false;
              if (isKnitStyle && (libU.startsWith('SH-') || libU.startsWith('OW-') || libU.startsWith('WB-'))) return false;
              return true;
            });
            let curIncluded = false;
            for (const lib of secLibOps) {
              const o = document.createElement('option');
              o.value = lib.op_code;
              o.textContent = `${lib.op_code} · ${lib.op_name}`;
              if (curCode && lib.op_code.toUpperCase() === curCode.toUpperCase()) {
                o.selected = true;
                curIncluded = true;
              }
              codeSel.appendChild(o);
            }
            if (!curIncluded && curCode) {
              const o = document.createElement('option');
              o.value = curCode;
              o.textContent = curCode;
              o.selected = true;
              codeSel.appendChild(o);
            }
            const addLibOpt = document.createElement('option');
            addLibOpt.value = '__ADD_OP_LIB__';
            addLibOpt.textContent = '+ Add New Operation (DB)…';
            codeSel.appendChild(addLibOpt);

            codeSel.addEventListener('change', () => {
              if (codeSel.value === '__ADD_OP_LIB__') {
                codeSel.value = op.operation_id || '';
                openQuickAddMasterOpModal(gIdx);
                return;
              }
              const val = codeSel.value.trim();
              const lib = (state.masterOperations || []).find((x) => String(x.op_code || '').toUpperCase() === val.toUpperCase());
              state.doc.operations[gIdx].operation_id = val;
              if (lib) {
                state.doc.operations[gIdx].description = lib.op_name;
                const des = Number(lib.desired_sam || lib.base_sam) || 0;
                const best = Number(lib.best_sam_achieved) || 0;
                const avg = Number(lib.average_sam) || 0;
                const plan = best > 0 ? best : des;
                if (des > 0) state.doc.operations[gIdx].desired_sam = des;
                if (best > 0) state.doc.operations[gIdx].best_sam_achieved = best;
                if (avg > 0) state.doc.operations[gIdx].average_sam = avg;
                if (plan > 0) {
                  state.doc.operations[gIdx].planning_sam = plan;
                  state.doc.operations[gIdx].sam = plan;
                }
                if (!state.doc.operations[gIdx].machine_id && lib.machine_type) {
                  state.doc.operations[gIdx].machine_type = normalizeIEMachineType(lib.machine_type);
                }
                if (lib.rfid_role === 'QC_GATE' || lib.machine_type === 'CHECKER') {
                  state.doc.operations[gIdx].track_validate = true;
                }
              }
              if (state.doc.operations[gIdx].operator_id) {
                state.doc.operations[gIdx].operator_eff_pct = lookupOperatorEff(
                  state.doc.operations[gIdx].operator_id,
                  val,
                  state.doc.operations[gIdx].description
                );
              }
              markDirty();
              renderSheet();
            });
            opCodeCell.appendChild(codeSel);
            addPrintSpan(opCodeCell, curCode);
          }
          tr.appendChild(opCodeCell);

          // 3. Operation Description (auto-populated & wrapped for full visibility + background target/need hint)
          const descTd = document.createElement('td');
          descTd.className = 'col-desc';
          const descDiv = document.createElement('div');
          descDiv.style.cssText = 'white-space:pre-wrap;word-break:break-word;line-height:1.35;font-weight:600;';
          descDiv.textContent = op.description || op.operation_id || 'Operation';
          descTd.appendChild(descDiv);
          const mcMasterLocal = lookupMachineMaster(op.workstation_id) || lookupMachineMaster(op.machine_id);
          const reqTypeLocal = normalizeIEMachineType(op.machine_type || '');
          const isCheckerLocal = reqTypeLocal === 'CHECKER' || Number(op.sam) === 0;
          if (op._sub_total > 1) {
            const st = document.createElement('span');
            st.className = 'ob-subrow-tag';
            st.textContent = `Seat ${op._sub_index}/${op._sub_total}`;
            descTd.appendChild(st);
          }
          if (isCheckerLocal) {
            const qcChip = document.createElement('span');
            qcChip.style.cssText = 'display:inline-block;margin-left:4px;padding:1px 6px;border-radius:999px;font-size:10px;font-weight:700;background:#e0f2fe;color:#075985;';
            qcChip.textContent = 'QC Gate · Manual Tap';
            descTd.appendChild(qcChip);
          } else {
            if (reqTypeLocal) {
              const needChip = document.createElement('span');
              needChip.style.cssText = 'display:inline-block;margin-left:4px;padding:1px 6px;border-radius:999px;font-size:10px;font-weight:600;background:#f1f5f9;color:#334155;';
              needChip.textContent = `Needs: ${reqTypeLocal}`;
              descTd.appendChild(needChip);
            }
            const opKeyC = String(op.operation_id || '').trim().toUpperCase();
            const coveredDay = opCoveredDayLocal[opKeyC] || 0;
            const cov = document.createElement('div');
            cov.style.cssText = 'font-size:11px;font-weight:600;margin-top:3px;';
            if (plannedDayLocal <= 0) {
              cov.style.color = '#64748b';
              cov.textContent = 'Set Target/Day in Step 1 to track daily coverage';
            } else if (coveredDay >= plannedDayLocal) {
              const over = coveredDay - plannedDayLocal;
              cov.style.color = over > Math.round(plannedDayLocal * 0.10) ? '#b45309' : '#15803d';
              cov.textContent = over > 0
                ? `${coveredDay.toLocaleString()} / ${plannedDayLocal.toLocaleString()} pcs/d · +${over.toLocaleString()} over`
                : `${coveredDay.toLocaleString()} / ${plannedDayLocal.toLocaleString()} pcs/d · Met`;
            } else {
              const shortBy = plannedDayLocal - coveredDay;
              cov.style.color = '#b91c1c';
              cov.textContent = `${coveredDay.toLocaleString()} / ${plannedDayLocal.toLocaleString()} pcs/d · Short ${shortBy.toLocaleString()}`;
            }
            if (mcMasterLocal && (!op.workstation_id || String(op.workstation_id).toUpperCase() === String(mcMasterLocal.id || '').toUpperCase() || String(op.workstation_id).toUpperCase() === String(mcMasterLocal.station_id || '').toUpperCase())) {
              const actualMcType = normalizeIEMachineType(mcMasterLocal.machine_type || mcMasterLocal.canonical_class || '');
              if (actualMcType && reqTypeLocal && actualMcType !== reqTypeLocal) {
                const mcLabel = mcMasterLocal.station_id || mcMasterLocal.id || op.machine_id || op.workstation_id;
                const warnSpan = document.createElement('span');
                warnSpan.style.cssText = 'color:#b91c1c;font-weight:700;margin-left:6px;';
                warnSpan.textContent = `· ${mcLabel} is ${actualMcType} (req ${reqTypeLocal})`;
                cov.appendChild(warnSpan);
              }
            }
            descTd.appendChild(cov);
          }
          if (op.track_validate) {
            const vp = document.createElement('button');
            vp.type = 'button';
            vp.className = 'ob-validator-pill no-print';
            vp.textContent = '✓ Manual Validator Check Required';
            vp.title = op.validator_instruction || 'Validator must manually inspect and validate this operation in the line.';
            vp.addEventListener('click', () => openQCWorkbenchModal(op));
            descTd.appendChild(vp);
          }
          tr.appendChild(descTd);

          // 3b. Frequency per garment (Sprint 1: surfaced from SWBS-9064 factory OB)
          const freqTd = document.createElement('td');
          freqTd.className = 'col-num col-ie-only';
          const freqVal = Math.max(1, Math.round(Number(op.frequency) || 1));
          if (locked) {
            freqTd.textContent = String(freqVal);
          } else {
            const fInp = document.createElement('input');
            fInp.type = 'number'; fInp.min = '1'; fInp.max = '50'; fInp.step = '1';
            fInp.value = String(freqVal);
            fInp.style.width = '42px';
            fInp.title = 'Frequency per garment (e.g. 2 darts, 7 loops, 9 bartacks)';
            fInp.addEventListener('change', () => {
              state.doc.operations[gIdx].frequency = Math.max(1, Math.round(Number(fInp.value) || 1));
              markDirty();
              renderSheet();
            });
            freqTd.appendChild(fInp);
            addPrintSpan(freqTd, String(freqVal));
          }
          tr.appendChild(freqTd);

          // 4. SAM (Planning SAM + Desired [IE editable] / Best / Average SAM from library, frozen at submission)
          const samTd = document.createElement('td');
          samTd.className = 'col-num col-ie-only ob-bold';
          const desSam = Number(op.desired_sam || op.sam) || 0;
          const bestSam = Number(op.best_sam_achieved) || 0;
          const avgSam = Number(op.average_sam) || 0;
          const planSam = Number(op.planning_sam) || (bestSam > 0 ? bestSam : desSam);

          const planDiv = document.createElement('div');
          planDiv.style.cssText = 'font-weight:700;font-size:13px;line-height:1.2;';
          planDiv.textContent = planSam.toFixed(2);
          samTd.appendChild(planDiv);

          const subDiv = document.createElement('div');
          subDiv.style.cssText = 'font-size:10px;font-weight:500;color:#64748b;line-height:1.25;white-space:nowrap;';
          subDiv.title = 'Desired SAM (IE-managed) / Best SAM Achieved (system) / Average SAM (system)';
          if (!locked && op.operation_id) {
            const desBtn = document.createElement('button');
            desBtn.type = 'button';
            desBtn.className = 'no-print';
            desBtn.style.cssText = 'border:none;border-bottom:1px dashed #64748b;background:transparent;padding:0;font:inherit;color:#0f172a;cursor:pointer;font-weight:600;';
            desBtn.title = 'IE: Click to edit Desired SAM in Operation Library (Best & Avg SAM are system-calculated)';
            desBtn.textContent = `D:${desSam.toFixed(2)}`;
            desBtn.addEventListener('click', async () => {
              const raw = window.prompt(`IE Desired SAM (min) for ${op.operation_id}:`, desSam.toFixed(2));
              if (raw === null) return;
              const parsed = Number(raw);
              if (!Number.isFinite(parsed) || parsed < 0) {
                window.alert('Enter a valid non-negative SAM value.');
                return;
              }
              const newVal = Math.round(parsed * 100) / 100;
              try {
                const res = await fetch('/api/v1/ob/masters/operations', {
                  method: 'PATCH',
                  credentials: 'same-origin',
                  headers: { 'Content-Type': 'application/json' },
                  body: JSON.stringify({ op_code: op.operation_id, desired_sam: newVal }),
                });
                if (!res.ok) {
                  throw new Error((await res.text()) || `HTTP ${res.status}`);
                }
                const codeU = String(op.operation_id).trim().toUpperCase();
                for (const lib of state.masterOperations || []) {
                  if (String(lib.op_code || '').trim().toUpperCase() === codeU) {
                    lib.desired_sam = newVal;
                    lib.base_sam = newVal;
                    lib.planning_sam = Number(lib.best_sam_achieved) > 0 ? Number(lib.best_sam_achieved) : newVal;
                  }
                }
                for (const row of state.doc.operations || []) {
                  if (String(row.operation_id || '').trim().toUpperCase() === codeU) {
                    row.desired_sam = newVal;
                    const rowBest = Number(row.best_sam_achieved) || 0;
                    const nextPlan = rowBest > 0 ? rowBest : newVal;
                    row.planning_sam = nextPlan;
                    row.sam = nextPlan;
                  }
                }
                markDirty();
                renderSheet();
              } catch (err) {
                window.alert('Failed to update Desired SAM: ' + (err.message || err));
              }
            });
            subDiv.appendChild(desBtn);
            const desPrintSpan = document.createElement('span');
            desPrintSpan.className = 'ob-print-val';
            desPrintSpan.textContent = `D:${desSam.toFixed(2)}`;
            subDiv.appendChild(desPrintSpan);
          } else {
            subDiv.appendChild(document.createTextNode(`D:${desSam.toFixed(2)}`));
          }
          subDiv.appendChild(document.createTextNode(` · B:${bestSam > 0 ? bestSam.toFixed(2) : '—'} · A:${avgSam > 0 ? avgSam.toFixed(2) : '—'}`));
          samTd.appendChild(subDiv);
          tr.appendChild(samTd);

          // 5. Operator ID (click opens Operator Allocation Worksheet showing SKILLED & AVAILABLE-ONLY operators)
          const opIdCell = document.createElement('td');
          opIdCell.className = 'col-rfid';
          if (locked) {
            opIdCell.textContent = op.operator_id || '—';
          } else {
            const pickBtn = document.createElement('button');
            pickBtn.type = 'button';
            pickBtn.className = 'ob-alloc-pick-btn' + (op.operator_id ? '' : ' is-empty');
            const fmOp = op.operator_id ? lookupOperatorMaster(op.operator_id) : null;
            const effShow = Math.round(op.operator_eff_pct || 100);
            pickBtn.textContent = op.operator_id
              ? `${op.operator_id}${fmOp ? ' · ' + fmOp.name.split(' ')[0] : ''} · Eff ${effShow}%`
              : 'Pick Operator(s)…';
            pickBtn.title = 'Open Operator Allocation Worksheet (skilled & available-only operators, multi-select to meet target)';
            pickBtn.addEventListener('click', () => openOperatorAllocModal(gIdx));
            opIdCell.appendChild(pickBtn);
            addPrintSpan(opIdCell, op.operator_id || '');
          }
          tr.appendChild(opIdCell);

          // 6. Operator Allocation (placed next to Operator ID: overtime >100% or idle <100% available for other ops)
          const allocTd = document.createElement('td');
          allocTd.className = 'ob-num col-ie-only';
          const opAllocVal = Number(op.operator_alloc > 0 ? op.operator_alloc : op.no_of_ws) || 1;
          const allocPct = Math.round(opAllocVal * 100);
          const opKeyG = String(op.operator_id || '').trim().toUpperCase();
          const globalUsedPct = opKeyG ? Math.round((globalOpAlloc[opKeyG] || opAllocVal) * 100) : allocPct;
          const idlePct = Math.max(0, 100 - globalUsedPct);
          if (locked) {
            allocTd.textContent = `${allocPct}%`;
          } else {
            const inp = document.createElement('input');
            inp.type = 'number'; inp.min = '5'; inp.max = '200'; inp.step = '5';
            inp.value = String(allocPct);
            inp.style.width = '56px';
            inp.title = 'Operator allocation % (>100% overtime; <100% releases idle capacity to other operations)';
            inp.addEventListener('change', () => {
              const pct = Math.min(200, Math.max(5, Number(inp.value) || 100));
              state.doc.operations[gIdx].operator_alloc = round2(pct / 100);
              markDirty();
              renderSheet();
            });
            allocTd.appendChild(inp);
            addPrintSpan(allocTd, `${allocPct}%`);
          }
          if (allocPct > 100) {
            const ov = document.createElement('span');
            ov.className = 'ob-alloc-sub ob-alloc-over';
            ov.textContent = `+${allocPct - 100}% OT`;
            allocTd.appendChild(ov);
          } else if (idlePct > 0) {
            const idl = document.createElement('span');
            idl.className = 'ob-alloc-sub ob-alloc-idle';
            idl.textContent = `${idlePct}% idle avail.`;
            allocTd.appendChild(idl);
          }
          const localRowPcsDay = Number(op.sam) > 0
            ? Math.round((shiftMinLocal / Number(op.sam)) * opAllocVal * ((Number(op.operator_eff_pct) || 100) / 100))
            : plannedDayLocal;
          if (localRowPcsDay > 0) {
            const tg = document.createElement('span');
            tg.className = 'ob-calc-sub';
            tg.textContent = `${localRowPcsDay.toLocaleString()} pcs/d`;
            allocTd.appendChild(tg);
          }
          tr.appendChild(allocTd);

          // 7. Workstation ID (click opens Machine/Workstation Allocation Worksheet showing AVAILABLE-ONLY machines, 1:1 or Shared)
          const wsIdCell = document.createElement('td');
          wsIdCell.className = 'col-rfid';
          if (locked) {
            wsIdCell.textContent = op.workstation_id || op.machine_id || '—';
          } else {
            const wsBtn = document.createElement('button');
            wsBtn.type = 'button';
            wsBtn.className = 'ob-alloc-pick-btn' + ((op.workstation_id || op.machine_id) ? '' : ' is-empty');
            wsBtn.textContent = op.workstation_id || op.machine_id || 'Pick Machine(s)…';
            wsBtn.title = 'Open Workstation / Machine Allocation Worksheet (available-only machines, 1:1 or Shared)';
            wsBtn.addEventListener('click', () => openWSAllocModal(gIdx));
            wsIdCell.appendChild(wsBtn);
            addPrintSpan(wsIdCell, op.workstation_id || op.machine_id || '');
          }
          if (wsSharedCount >= 2) {
            const cb = document.createElement('span');
            cb.className = 'ob-club-badge no-print';
            cb.title = `Shared workstation (${wsSharedCount} ops combined)`;
            cb.textContent = `×${wsSharedCount}`;
            wsIdCell.appendChild(cb);
          }
          tr.appendChild(wsIdCell);

          // 8. Workstation Description (auto-populated from selected Workstation ID)
          const wsDescTd = document.createElement('td');
          wsDescTd.className = 'col-mc';
          const linkedMc = lookupMachineMaster(op.machine_id) || lookupMachineMaster(op.workstation_id);
          const mtTag = document.createElement('span');
          mtTag.className = 'ob-mc-tag';
          mtTag.textContent = op.machine_type || (linkedMc ? linkedMc.machine_type : 'SNLS');
          wsDescTd.appendChild(mtTag);
          if (linkedMc) {
            const dSub = document.createElement('span');
            dSub.className = 'ob-mc-auto-hint';
            const modeLbl = linkedMc.is_shared_resource ? `Shared (${linkedMc.shared_heads || 1}h)` : '1:1';
            dSub.textContent = `${linkedMc.name || linkedMc.id} · ${modeLbl} · ${Math.round(linkedMc.efficiency_pct || 100)}%`;
            wsDescTd.appendChild(dSub);
          }
          tr.appendChild(wsDescTd);

          // 9. Reader ID (conflict-free IN_SERVICE RFID reader dropdown — excludes readers assigned to other rows)
          const rdrTd = document.createElement('td');
          rdrTd.className = 'col-rfid col-rfid-only';
          const curRdr = String(op.reader_id || '').trim().toUpperCase();
          const curRdrObj = (state.rfidReaders || []).find((r) => r.reader_id === curRdr);
          const isRdrOOS = Boolean(curRdrObj && curRdrObj.status !== 'IN_SERVICE');
          const usedReadersOtherRows = new Set();
          const curOpUpper = String(op.operator_id || '').trim().toUpperCase();
          (state.doc.operations || []).forEach((otherOp, idx) => {
            if (idx === gIdx) return;
            const rk = String(otherOp.reader_id || '').trim().toUpperCase();
            const otherOpUpper = String(otherOp.operator_id || '').trim().toUpperCase();
            if (rk && (!curOpUpper || otherOpUpper !== curOpUpper)) {
              usedReadersOtherRows.add(rk);
            }
          });
          if (locked) {
            rdrTd.textContent = op.reader_id || '';
          } else {
            const rSel = document.createElement('select');
            const hasOpForReader = Boolean(String(op.operator_id || '').trim());
            rSel.className = 'ob-select-cell' + (isRdrOOS ? ' ob-reader-oos' : '');
            rSel.disabled = !hasOpForReader;
            rSel.title = !hasOpForReader
              ? 'Assign an operator first (PRD p. 7: one free reader per assigned operator)'
              : (isRdrOOS
                ? `Reader ${curRdr} is ${curRdrObj.status} — pick a free IN_SERVICE reader`
                : 'Conflict-free IN_SERVICE RFID readers (readers used on other ops are hidden)');
            const blankR = document.createElement('option');
            blankR.value = '';
            blankR.textContent = hasOpForReader ? 'Pick Free Reader…' : 'Assign operator first…';
            rSel.appendChild(blankR);
            let rIncluded = !curRdr;
            for (const rr of inServiceReaders) {
              const rCode = String(rr.reader_id || '').trim().toUpperCase();
              if (rCode !== curRdr && usedReadersOtherRows.has(rCode)) continue;
              const o = document.createElement('option');
              o.value = rr.reader_id;
              o.textContent = `${rr.reader_id} (${rr.reader_type})`;
              if (rCode === curRdr) { o.selected = true; rIncluded = true; }
              rSel.appendChild(o);
            }
            if (!rIncluded && curRdr && (!isRdrOOS || locked)) {
              const o = document.createElement('option');
              o.value = curRdr;
              o.textContent = isRdrOOS ? `${curRdr} [OUT OF SERVICE]` : curRdr;
              o.selected = true;
              rSel.appendChild(o);
            }
            rSel.addEventListener('change', () => {
              state.doc.operations[gIdx].reader_id = rSel.value.trim();
              markDirty();
              void wireReaderModeForRow(state.doc.operations[gIdx]);
              renderSheet();
            });
            rdrTd.appendChild(rSel);
            addPrintSpan(rdrTd, op.reader_id || '');
          }
          const wiredMode = deriveRowRFIDMode(op);
          if (op.reader_id && wiredMode !== 'IDLE') {
            const mcBadge = document.createElement('span');
            mcBadge.className = 'ob-reader-mode-chip no-print';
            mcBadge.textContent = wiredMode.replace(/_/g, ' ');
            rdrTd.appendChild(mcBadge);
          }
          tr.appendChild(rdrTd);

          // 10–14. 4 RFID Checkboxes + Validate Checkbox
          for (const field of ['track_bundle_alone', 'track_bundle_with_bundle', 'track_bundle_to_single', 'track_single_pc', 'track_validate']) {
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
              chk.title = field === 'track_validate'
                ? 'Instructs the Validator to take manual action to validate/check in the operations line'
                : `Wire ${field.replace('track_', '').replace(/_/g, ' ')} mode to assigned RFID reader`;
              chk.addEventListener('change', () => {
                const row = state.doc.operations[gIdx];
                row[field] = chk.checked;
                if (field === 'track_validate') {
                  if (chk.checked && !row.validator_instruction) {
                    row.validator_instruction = `Validator must manually inspect and validate ${row.description || row.operation_id} in the operations line.`;
                  }
                } else {
                  if (chk.checked) {
                    ['track_bundle_alone', 'track_bundle_with_bundle', 'track_bundle_to_single', 'track_single_pc'].forEach((other) => {
                      if (other !== field) row[other] = false;
                    });
                  }
                  void wireReaderModeForRow(row);
                }
                markDirty();
                renderSheet();
              });
              td.appendChild(chk);
              ySpan.style.display = 'none';
              ySpan.className = 'ob-trk-y ob-print-y';
              td.appendChild(ySpan);
            }
            tr.appendChild(td);
          }

          // 15. Delete (simplified to Delete line item only)
          const actTd = document.createElement('td');
          actTd.className = 'col-act no-print';
          const delBtn = document.createElement('button');
          delBtn.type = 'button';
          delBtn.className = 'ob-mini-btn del';
          delBtn.textContent = '×';
          delBtn.title = 'Delete this line item';
          delBtn.disabled = locked;
          delBtn.addEventListener('click', () => {
            state.doc.operations.splice(gIdx, 1);
            markDirty();
            renderSheet();
          });
          actTd.appendChild(delBtn);
          tr.appendChild(actTd);

          tbody.appendChild(tr);
        }
      }
    }

    // Operations Footer Totals (15 columns)
    const tfoot = $('ob-ops-tfoot');
    tfoot.replaceChildren();
    const ftr = document.createElement('tr');
    const totalOpAlloc = operations.reduce((a, o) => a + (Number(o.operator_alloc || o.no_of_ws) || 0), 0);
    ftr.innerHTML = `
      <td class="col-sl"></td>
      <td class="col-opid">TOTAL</td>
      <td class="col-desc">${operations.length} Operations</td>
      <td class="col-num col-ie-only"></td>
      <td class="ob-num col-ie-only">${summary.total_sam.toFixed(2)}</td>
      <td class="col-rfid"></td>
      <td class="ob-num col-ie-only">${totalOpAlloc.toFixed(1)} Ops</td>
      <td class="col-rfid"></td>
      <td class="col-mc"></td>
      <td class="col-rfid col-rfid-only"></td>
      <td class="col-rfid col-trk" colspan="5"></td>
      <td class="col-act no-print"></td>
    `;
    tfoot.appendChild(ftr);
    renderFractionalPoolHints(operations, locked);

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
      setStatus(`Imported ${list.length} operation(s) from Module 02 draft for ${keyStyle}.`, 'ok');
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
    const seenOpIDs = new Map();
    for (const op of state.doc.operations) {
      const id = String(op.operation_id || '').trim().toUpperCase();
      const desc = String(op.description || '').trim().toLowerCase();
      if (!id) continue;
      if (seenOpIDs.has(id) && seenOpIDs.get(id) !== desc) {
        setStatus(`Duplicate Op ID ${id} used for two different operations ("${seenOpIDs.get(id)}" vs "${desc}"). Assign a unique Op ID before saving.`, 'err');
        return;
      }
      seenOpIDs.set(id, desc);
    }
    const payload = {
      id: newVersion ? '' : (state.doc.id || ''),
      action: action || 'save_draft',
      new_version: !!newVersion,
      factory_id: ($('v70-factory-sel')?.value || state.doc.factory_id || '').trim(),
      line_id: ($('v70-line-sel')?.value || state.doc.line_id || '').trim(),
      product_type_id: ($('v70-ptype-sel')?.value || state.doc.product_type_id || '').trim(),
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
      order_qty: Number($('inp-order-qty')?.value) || Number(state.doc.order_qty) || 0,
      cutting_allowance_pct: Number($('v70-hdr-cut-allow')?.value) || 0,
      startup_hours: Number($('v70-hdr-startup')?.value) || 0,
      delivery_date: ($('v70-hdr-delivery')?.value || state.doc.delivery_date || '').trim(),
      working_calendar: (typeof window.__agiparelGetWorkingCalendar === 'function' ? window.__agiparelGetWorkingCalendar() : (state.doc.working_calendar || {})),
      valid_from: $('inp-valid-from')?.value || state.doc.valid_from || '',
      valid_to: $('inp-valid-to')?.value || state.doc.valid_to || '',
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
        if (res.status === 422 && txt.includes('ERR_GAP_REASON_REQUIRED') && !payload._gap_retry) {
          const reason = window.prompt(
            `${txt}\n\nEnter a gap reason to submit this bulletin to the Production Manager:`,
            'Ramp-up / approved capacity gap'
          );
          if (reason && reason.trim()) {
            const cleanReason = reason.trim();
            for (const op of state.doc.operations || []) {
              if (!String(op.gap_reason || '').trim()) op.gap_reason = cleanReason;
            }
            payload.operations = state.doc.operations;
            payload._gap_retry = true;
            const retryRes = await fetch('/api/v1/operation-bulletin', {
              method: 'POST',
              credentials: 'same-origin',
              headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify(payload)
            });
            if (retryRes.ok) {
              const retryData = await retryRes.json();
              if (retryData.bulletin) state.doc = retryData.bulletin;
              renderSheet();
              setStatus('Bulletin submitted with IE gap reason.', 'ok');
              return;
            }
            const retryTxt = await retryRes.text();
            setStatus(`Action failed (${retryRes.status}): ${retryTxt}`, 'err');
            return;
          }
        }
        setStatus(`Action failed (${res.status}): ${txt}`, 'err');
        return;
      }
      const data = await res.json();
      if (data.bulletin) state.doc = data.bulletin;
      if (state.doc.id && window.history && typeof window.history.replaceState === 'function') {
        const u = new URL(window.location.href);
        u.searchParams.set('id', state.doc.id);
        window.history.replaceState(null, '', u.toString());
      }
      state.dirty = false;
      updateSaveDock();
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
      if (state.doc.id && window.history && typeof window.history.replaceState === 'function') {
        const u = new URL(window.location.href);
        u.searchParams.set('id', state.doc.id);
        window.history.replaceState(null, '', u.toString());
      }
      state.dirty = false;
      updateSaveDock();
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
        state.dirty = false;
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
    // Hydrate live OB Resource Lock Status (resources lock ONLY once OB is APPROVED)
    const lkEl = $('ob-lock-summary');
    if (lkEl) {
      const st = String(state.doc.status || 'DRAFT').toUpperCase();
      if (!bulId || st !== 'APPROVED') {
        lkEl.textContent = 'Unlocked (Draft — resources lock only when OB is Approved)';
        return;
      }
      try {
        const ctRes = await fetch('/api/v1/stores/control-tower', { credentials: 'same-origin', cache: 'no-store' });
        if (!ctRes.ok) return;
        const ct = await ctRes.json();
        const com = (ct.ob_commitments || []).find((c) => c.bulletin_id === bulId);
        if (!com) {
          lkEl.textContent = 'Approved · syncing resource locks…';
        } else {
          const tier = com.lock_tier === 'HARD_LOCK' ? '🔒 HARD LOCK' : '🟡 SOFT LOCK';
          lkEl.textContent = `· ${tier} · ${(com.material_locks || []).length} mat · ${(com.machine_locks || []).length} mc · ${(com.skill_locks || []).length} skill pools · Pre-Cut: ${com.pre_cut_ready ? 'READY' : 'HOLD'}${com.contended_count > 0 ? ` · ⚠ ${com.contended_count} CONTENDED` : ''}`;
        }
      } catch {}
    }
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

  async function runAutoBalance(modeOverride) {
    if (!state.doc.operations.length) {
      setStatus('Add or import operations before balancing the line.', 'err');
      return;
    }
    const mode = modeOverride || $('sel-balance-mode')?.value || 'target';
    if ($('sel-balance-mode') && modeOverride) $('sel-balance-mode').value = modeOverride;
    const beforeShortages = computeBulletin(state.doc.operations, state.doc.shift_minutes, state.doc.target_efficiency_pct, 0, state.ownedMachines).summary.machine_shortage_count || 0;
    const payload = {
      operations: state.doc.operations,
      shift_minutes: state.doc.shift_minutes || 480,
      target_efficiency_pct: state.doc.target_efficiency_pct || 100,
      mode,
      desired_daily_output: state.doc.planned_target_per_day || 0,
      order_qty: Number($('inp-order-qty')?.value) || 0,
      available_days: Number($('inp-avail-days')?.value) || 0,
      line_count: Number($('inp-line-count')?.value) || 1,
      minute_cost: Number($('inp-minute-cost')?.value) || 0,
      fob_price: Number($('inp-fob-price')?.value) || 0,
      enable_clubbing: $('chk-enable-clubbing') ? $('chk-enable-clubbing').checked : true,
      auto_assign_rfid: true
    };
    setStatus(mode === 'roster' ? 'Fitting operations to owned factory machines…' : 'Balancing sewing line…');
    let report = null;
    try {
      const res = await fetch('/api/v1/operation-bulletin/balance', {
        method: 'POST',
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload)
      });
      if (res.ok) report = await res.json();
    } catch {}
    if (!report) {
      report = autoBalanceOperations(state.doc.operations, payload, state.ownedMachines);
    }
    state.doc.operations = report.operations || state.doc.operations;
    state.sectionFilter = 'ALL';
    renderSheet();
    flashTable();
    const afterShortages = report.summary?.machine_shortage_count ?? 0;
    const subNote = report.substituted_count > 0
      ? ` · Routed ${report.substituted_count} op(s) to owned machines (${(report.substitutions || []).join(', ')})`
      : '';
    const shortNote = mode === 'roster' ? ` · Machine shortages: ${beforeShortages} → ${afterShortages}` : '';
    setStatus(
      `✓ Line Balanced (${mode === 'roster' ? 'Fitted to Factory Machines' : mode})${subNote}${shortNote} · Balance: ${Number(report.before_balance_eff_pct || 0).toFixed(1)}% → ${Number(report.after_balance_eff_pct || 0).toFixed(1)}% · Target: ${report.before_achievable_target || 0} → ${report.after_achievable_target || 0} pcs/day. Click Save Draft to keep.`,
      'ok'
    );
  }

  function bindEvents() {
    const today = new Date();
    const isoDay = (d) => d.toISOString().slice(0, 10);
    if ($('inp-floor-from') && !$('inp-floor-from').value) $('inp-floor-from').value = isoDay(today);
    if ($('inp-floor-to') && !$('inp-floor-to').value) $('inp-floor-to').value = isoDay(new Date(today.getTime() + 14 * 86400000));
    if ($('btn-publish-floor')) $('btn-publish-floor').addEventListener('click', publishToFloor);
    if ($('btn-refresh-rfid')) $('btn-refresh-rfid').addEventListener('click', loadRFIDMonitor);
    // Mark shared WIP dirty on any edit inside the OB sheet or validity/shift controls
    ['ob-sheet', 'ob-tools-drawer', 'ob-step-2', 'inp-valid-from', 'inp-valid-to', 'v70-hdr-startup', 'v70-hdr-cut-allow', 'v70-hdr-delivery', 'v70-shifts-per-day', 'v70-factory-sel', 'v70-line-sel', 'v70-ptype-sel'].forEach((id) => {
      const el = $(id);
      if (el) el.addEventListener('change', () => markDirty());
    });
    ['inp-buyer', 'inp-style', 'inp-po', 'inp-ref', 'inp-size-range', 'inp-desc', 'inp-fabric'].forEach((id) => {
      const field = {
        'inp-buyer': 'buyer', 'inp-style': 'style_code', 'inp-po': 'po_number',
        'inp-ref': 'ref_no', 'inp-size-range': 'size_range', 'inp-desc': 'description', 'inp-fabric': 'fabric'
      }[id];
      $(id).addEventListener('change', () => {
        const v = field === 'fabric' ? sanitizeFabricLabel($(id).value.trim()) : $(id).value.trim();
        $(id).value = v;
        state.doc[field] = v;
        syncHeaderPrintMirrors();
        if (field === 'style_code' || field === 'po_number') refreshOBDrawings();
      });
    });

    ['inp-valid-from', 'inp-valid-to'].forEach((id) => {
      const el = $(id);
      if (!el) return;
      el.addEventListener('change', () => {
        state.doc[id === 'inp-valid-from' ? 'valid_from' : 'valid_to'] = el.value;
        updateValidityDisplay();
        renderSheet();
      });
    });

    ['inp-order-qty', 'inp-avail-days', 'inp-line-count', 'inp-minute-cost', 'inp-fob-price'].forEach((id) => {
      if ($(id)) $(id).addEventListener('input', () => {
        if (id === 'inp-order-qty' || id === 'inp-avail-days') {
          state.doc.order_qty = Number($('inp-order-qty')?.value) || 0;
        }
        renderSheet();
      });
    });

    if ($('btn-auto-balance')) {
      $('btn-auto-balance').addEventListener('click', () => { void runAutoBalance(); });
    }

    if ($('btn-auto-rfid')) {
      $('btn-auto-rfid').addEventListener('click', () => {
        if (!state.doc.operations.length) return;
        state.doc.operations = autoAssignOBRFID(state.doc.operations, state.rfidReaders);
        renderSheet();
        void syncAllRowReaders();
        setStatus('Assigned live in-service NFC (Prep/Sub-Assembly) & UHF (Assembly/QC/Packing) reader IDs and wired tracking modes.', 'ok');
      });
    }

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
        operator_eff_pct: 100,
        reader_id: sec === 'Assembly' ? `UHF-${n}` : `NFC-${n}`,
        machine_type: 'SNLS',
        sam: 0.50,
        no_of_ws: 1.0,
        track_bundle_alone: sec !== 'Assembly',
        track_single_pc: sec === 'Assembly'
      });
      renderSheet();
      flashTable();
      const rows = $('ob-ops-tbody')?.querySelectorAll('tr');
      if (rows && rows.length) rows[rows.length - 1].scrollIntoView({ behavior: 'smooth', block: 'center' });
      showToast(`Added OP-${String(n).padStart(3, '0')} to ${sec}.`, 'ok');
    });

    $('btn-import-ch02').addEventListener('click', () => {
      if (!importFromCh02LocalCache($('inp-style').value)) {
        setStatus('No Module 02 Pre-OB draft found in browser cache for this Style #. Save or open from Module 02 Step 4 first.', 'err');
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

  function lookupOperatorMaster(operatorID) {
    const key = String(operatorID || '').trim().toUpperCase();
    if (!key) return null;
    return (state.factoryOperators || []).find(
      (o) => String(o.employee_code || '').toUpperCase() === key || String(o.id || '').toUpperCase() === key
    ) || null;
  }

  function lookupMachineMaster(machineID) {
    const key = String(machineID || '').trim().toUpperCase();
    if (!key) return null;
    return (state.factoryMachines || []).find((m) => String(m.id || '').toUpperCase() === key) || null;
  }

  function lookupOperatorEff(operatorID, operationID, description) {
    const key = String(operatorID || '').trim().toUpperCase();
    if (!key) return 100;
    const opK = String(operationID || '').trim().toUpperCase();
    const descLow = String(description || '').trim().toLowerCase();
    // 1. Prefer Module 01 Operation Capability matrix (Dharmendra Singh 17.jpg model)
    const fmOp = lookupOperatorMaster(key);
    if (fmOp && Array.isArray(fmOp.capabilities) && fmOp.capabilities.length) {
      const cap = fmOp.capabilities.find((c) =>
        (opK && String(c.operation_id || '').trim().toUpperCase() === opK) ||
        (descLow && c.operation_name && (descLow.includes(c.operation_name.toLowerCase()) || c.operation_name.toLowerCase().includes(descLow)))
      );
      if (cap && Number(cap.efficiency_pct) > 0) return Number(cap.efficiency_pct);
    }
    // 2. Fall back to historical shift-log operator efficiency summary
    const byOp = state.operatorEffMap && state.operatorEffMap[key];
    if (byOp) {
      if (opK && Number(byOp[opK]) > 0) return Number(byOp[opK]);
      if (Number(byOp.ALL) > 0) return Number(byOp.ALL);
    }
    // 3. Fall back to operator default efficiency in Module 01 (new operators start at 100%)
    if (fmOp && Number(fmOp.default_efficiency_pct) > 0) return Number(fmOp.default_efficiency_pct);
    return 100;
  }

  function updateReadersPill() {
    const pill = $('ob-readers-pill');
    if (!pill) return;
    const all = state.rfidReaders || [];
    const inSvc = all.filter((r) => r.status === 'IN_SERVICE').length;
    const oos = all.length - inSvc;
    pill.textContent = all.length
      ? `RFID Readers: ${inSvc} in service${oos > 0 ? ` · ${oos} out of service` : ''}`
      : 'RFID Readers: none registered';
    pill.className = 'ob-readers-pill' + (oos > 0 ? ' has-oos' : '');
  }

  function reassignOutOfServiceReaders() {
    const readers = state.rfidReaders || [];
    if (!readers.length || isLocked()) return 0;
    const statusMap = {};
    const typeMap = {};
    for (const r of readers) {
      statusMap[r.reader_id] = r.status;
      typeMap[r.reader_id] = r.reader_type;
    }
    const inNFC = readers.filter((r) => r.status === 'IN_SERVICE' && r.reader_type === 'NFC').map((r) => r.reader_id);
    const inUHF = readers.filter((r) => r.status === 'IN_SERVICE' && r.reader_type === 'UHF').map((r) => r.reader_id);
    let swapped = 0;
    let nIdx = 0;
    let uIdx = 0;
    for (const op of (state.doc.operations || [])) {
      const rid = String(op.reader_id || '').trim().toUpperCase();
      if (!rid || statusMap[rid] === 'IN_SERVICE') continue;
      if (!statusMap[rid]) continue;
      const band = typeMap[rid] || (rid.startsWith('UHF') ? 'UHF' : 'NFC');
      const pool = band === 'UHF' ? inUHF : inNFC;
      if (!pool.length) continue;
      op.reader_id = pool[(band === 'UHF' ? uIdx++ : nIdx++) % pool.length];
      swapped++;
    }
    return swapped;
  }

  async function wireReaderModeForRow(op) {
    if (!op || !op.reader_id) return;
    const mode = deriveRowRFIDMode(op);
    try {
      const res = await fetch('/api/v1/rfid/readers', {
        method: 'POST',
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          action: 'wire_mode',
          reader_id: op.reader_id,
          station_id: op.workstation_id || op.machine_id || '',
          operation_id: op.operation_id || '',
          bulletin_id: state.doc.id || '',
          scan_mode: mode
        })
      });
      if (res.ok) {
        const data = await res.json();
        if (Array.isArray(data.readers)) {
          state.rfidReaders = data.readers;
          updateReadersPill();
        }
      }
    } catch {}
  }

  async function syncAllRowReaders() {
    const bindings = (state.doc.operations || [])
      .filter((op) => op.reader_id)
      .map((op) => ({
        reader_id: op.reader_id,
        station_id: op.workstation_id || op.machine_id || '',
        operation_id: op.operation_id || '',
        bulletin_id: state.doc.id || '',
        scan_mode: deriveRowRFIDMode(op)
      }));
    if (!bindings.length) return;
    try {
      const res = await fetch('/api/v1/rfid/readers', {
        method: 'POST',
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ action: 'wire_mode', bindings })
      });
      if (res.ok) {
        const data = await res.json();
        if (Array.isArray(data.readers)) {
          state.rfidReaders = data.readers;
          updateReadersPill();
        }
      }
    } catch {}
  }

  async function loadOperatorEfficiencies() {
    try {
      const [effRes, opRes, mcRes, libRes, rdrRes] = await Promise.all([
        fetch('/api/v1/operators/efficiency', { credentials: 'same-origin', cache: 'no-store' }).catch(() => null),
        fetch('/api/v1/factory/operators', { credentials: 'same-origin', cache: 'no-store' }).catch(() => null),
        fetch('/api/v1/factory/machines', { credentials: 'same-origin', cache: 'no-store' }).catch(() => null),
        fetch('/api/v1/ob-master-library', { credentials: 'same-origin', cache: 'no-store' }).catch(() => null),
        fetch('/api/v1/rfid/readers', { credentials: 'same-origin', cache: 'no-store' }).catch(() => null)
      ]);
      if (effRes && effRes.ok) {
        const data = await effRes.json();
        state.operatorEffMap = data.lookup_map || {};
        state.operatorsList = data.operators || [];
      }
      if (opRes && opRes.ok) {
        const opData = await opRes.json();
        state.factoryOperators = opData.operators || [];
      }
      if (mcRes && mcRes.ok) {
        const mcData = await mcRes.json();
        state.factoryMachines = mcData.machines || [];
      }
      if (libRes && libRes.ok) {
        const libData = await libRes.json();
        state.masterOperations = libData.operations || [];
      }
      if (rdrRes && rdrRes.ok) {
        const rdrData = await rdrRes.json();
        state.rfidReaders = rdrData.readers || [];
        updateReadersPill();
      }

      let dl = document.getElementById('ob-operator-datalist');
      if (!dl) {
        dl = document.createElement('datalist');
        dl.id = 'ob-operator-datalist';
        document.body.appendChild(dl);
      }
      dl.replaceChildren();
      const seenOp = new Set();
      for (const op of state.factoryOperators) {
        const code = op.employee_code || op.id;
        seenOp.add(code.toUpperCase());
        const caps = (op.capabilities || []).map((c) => `${c.operation_name} ${Math.round(c.efficiency_pct || 100)}%`).slice(0, 3).join(', ');
        const opt = document.createElement('option');
        opt.value = code;
        opt.label = `${op.name} [${op.role || 'OPERATOR'}]${caps ? ' · ' + caps : ` · ${Math.round(op.default_efficiency_pct || 100)}% eff`}`;
        dl.appendChild(opt);
      }
      for (const op of state.operatorsList) {
        const code = op.employee_code || op.worker_id;
        if (seenOp.has(String(code).toUpperCase())) continue;
        const opt = document.createElement('option');
        opt.value = code;
        opt.label = `${op.operator_name} (${Number(op.current_eff_pct || 100).toFixed(0)}% eff · ${op.sample_count || 0} shifts)`;
        dl.appendChild(opt);
      }

      let mdl = document.getElementById('ob-machine-datalist');
      if (!mdl) {
        mdl = document.createElement('datalist');
        mdl.id = 'ob-machine-datalist';
        document.body.appendChild(mdl);
      }
      mdl.replaceChildren();
      for (const m of state.factoryMachines) {
        const opt = document.createElement('option');
        opt.value = m.id;
        opt.label = `${m.machine_type || m.canonical_class} · ${Number(m.efficiency_pct || 100).toFixed(0)}% eff${m.is_shared_resource ? ` · SHARED (${m.shared_heads || 1}h/${m.shared_lines_served || 1} lines)` : ''} · ${m.status}`;
        mdl.appendChild(opt);
      }
    } catch {}
  }

  let rowConfigIdx = -1;
  function openRowConfigModal(idx) {
    const dlg = $('ob-row-config-dialog');
    const op = state.doc.operations[idx];
    if (!dlg || !op) return;
    rowConfigIdx = idx;
    $('ob-rc-title').textContent = `Settings · ${op.operation_id} — ${op.description || 'Operation'}`;
    $('ob-rc-shared').checked = !!op.is_shared_decoupled;
    $('ob-rc-avail').value = op.avail_window || '';
    $('ob-rc-dur').value = op.manual_duration_hrs ? String(op.manual_duration_hrs) : '';
    $('ob-rc-qc-scope').value = op.qc_scope_ops || '';
    $('ob-rc-qc-esc').value = op.qc_escalate_to || 'Line Supervisor';
    $('ob-rc-qc-dhu').value = String(op.qc_dhu_limit || 3.0);
    $('ob-rc-qc-how').value = op.qc_how_to_check || '';
    $('ob-rc-notes').value = op.notes || '';
    const qcBox = $('ob-rc-qc-section');
    if (qcBox) qcBox.hidden = !(op.machine_type === 'CHECKER' || op.track_validate);
    dlg.showModal();
  }

  async function loadQCEscalationsList() {
    const host = $('ob-qc-list');
    if (!host) return;
    const style = String(state.doc.style_code || '').trim();
    const po = String(state.doc.po_number || '').trim();
    const qs = new URLSearchParams();
    if (style) qs.set('style_code', style);
    if (po) qs.set('po_number', po);
    try {
      const r = await fetch('/api/v1/qc/escalations?' + qs.toString(), { credentials: 'same-origin', cache: 'no-store' });
      if (!r.ok) { host.textContent = 'No reports loaded.'; return; }
      const data = await r.json();
      const items = data.escalations || [];
      if (!items.length) {
        host.innerHTML = '<div style="font-size:12px;color:#64748b;">No QC validation or escalation reports logged yet for this style.</div>';
        return;
      }
      host.replaceChildren();
      for (const it of items) {
        const row = document.createElement('div');
        row.className = 'ob-qc-item';
        const stColor = it.status === 'RESOLVED' ? '#15803d' : it.status === 'ESCALATED' ? '#b91c1c' : '#b45309';
        row.innerHTML = `
          <div>
            <strong style="color:${stColor};">[${escHtml(it.status)}]</strong>
            ${it.defect_count > 0 ? `<strong>${it.defect_count}/${it.checked_count} defective (${escHtml(it.defect_type || 'Defect')})</strong>` : `<strong>PASS (${it.checked_count} checked)</strong>`}
            ${it.attributed_op_name ? ` · Op: ${escHtml(it.attributed_op_name)}${it.attributed_operator_id ? ' (Op ' + escHtml(it.attributed_operator_id) + ')' : ''}` : ''}
            <div style="font-size:11px;color:#475569;">Checker: ${escHtml(it.checker_name || it.checker_worker_id || 'QC')} · Escalated to: ${escHtml(it.escalate_to || 'Line Supervisor')}${it.notes ? ' · ' + escHtml(it.notes) : ''}</div>
          </div>
          <div style="display:flex;gap:6px;">
            ${it.status !== 'RESOLVED' ? '<button type="button" class="ob-mini-btn qc-attend">Attended</button><button type="button" class="ob-mini-btn qc-resolve" style="background:#ecfdf5;color:#065f46;">Resolve</button>' : ''}
          </div>`;
        const updStatus = async (action) => {
          await fetch('/api/v1/qc/escalations', {
            method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ id: it.id, action })
          });
          await loadQCEscalationsList();
        };
        row.querySelector('.qc-attend')?.addEventListener('click', () => void updStatus('attend'));
        row.querySelector('.qc-resolve')?.addEventListener('click', () => void updStatus('resolve'));
        host.appendChild(row);
      }
    } catch { host.textContent = 'Could not load QC reports.'; }
  }

  function openQCWorkbenchModal(checkpointOp) {
    const dlg = $('ob-qc-dialog');
    if (!dlg) return;
    const cp = checkpointOp || state.doc.operations.find((o) => o.machine_type === 'CHECKER' || o.track_validate) || null;
    $('ob-qc-title').textContent = cp ? `QC Validate & Escalate · ${cp.operation_id} (${cp.description})` : 'In-Line QC Manual Validation & Escalation';
    const checkerObj = (state.factoryOperators || []).find((o) => o.role === 'CHECKER');
    $('ob-qc-checker').value = cp?.operator_id || (checkerObj ? `${checkerObj.name} (${checkerObj.employee_code})` : '');
    $('ob-qc-cp').value = cp?.operation_id || 'QC-END';
    $('ob-qc-escalate-to').value = cp?.qc_escalate_to || checkerObj?.escalate_to || 'Line Supervisor';
    const howText = cp?.qc_how_to_check || checkerObj?.how_to_check_notes || 'Inspect stitches, seam alignment, and measurements; log Pass or attribute any defect to the upstream Operation + Operator ID and escalate.';
    const scopeText = cp?.qc_scope_ops ? ` · Scope: ${cp.qc_scope_ops}` : '';
    $('ob-qc-checklist').textContent = `How To Check: ${howText}${scopeText} (Alert > ${cp?.qc_dhu_limit || 3.0}% DHU)`;

    const sel = $('ob-qc-target-op');
    sel.replaceChildren();
    for (const op of state.doc.operations) {
      if (op.machine_type === 'CHECKER') continue;
      const o = document.createElement('option');
      o.value = JSON.stringify({ op_id: op.operation_id, op_name: op.description, operator_id: op.operator_id || '', machine_id: op.machine_id || '' });
      o.textContent = `[${op.section}] ${op.operation_id} · ${op.description}${op.operator_id ? ' · Op ' + op.operator_id : ''}${op.machine_id ? ' · ' + op.machine_id : ''}`;
      sel.appendChild(o);
    }
    $('ob-qc-defect').value = '';
    $('ob-qc-notes').value = '';
    void loadQCEscalationsList();
    dlg.showModal();
  }

  let allocTargetIdx = -1;
  let allocSelectedOps = new Map();
  let allocSelectedMcs = new Map();

  function getLiveShiftMinutes() {
    const hrsInp = Number($('v70-hdr-hrs')?.value || 0);
    if (hrsInp > 0 && hrsInp <= 24) return Math.round(hrsInp * 60);
    const minInp = Number($('inp-shift-min')?.value || 0);
    if (minInp >= 60 && minInp <= 1440) return Math.round(minInp);
    const docHrs = Number(state.doc.working_hours_per_day || 0);
    if (docHrs > 0 && docHrs <= 24) return Math.round(docHrs * 60);
    return Number(state.doc.shift_minutes) || 480;
  }

  function getLiveEfficiencyPct() {
    const effInp = Number($('inp-eff-pct')?.value || 0);
    if (effInp > 0 && effInp <= 200) return effInp;
    return Number(state.doc.target_efficiency_pct) || 100;
  }

  function getOBRowDailyTarget(op) {
    const sMin = getLiveShiftMinutes();
    const ePct = getLiveEfficiencyPct();
    const computed = computeBulletin(
      state.doc.operations, sMin, ePct, state.doc.planned_target_per_day, state.ownedMachines, Number($('inp-order-qty')?.value || 0)
    );
    const planned = Number(state.doc.planned_target_per_day) || computed.summary.achievable_target || computed.summary.peak_target || 500;
    return { planned, effShift: sMin };
  }

  function renderOperatorAllocRows() {
    const tbody = $('ob-oa-tbody');
    const balEl = $('ob-oa-balance-bar');
    if (!tbody || allocTargetIdx < 0) return;
    const op = state.doc.operations[allocTargetIdx];
    if (!op) return;
    const { planned, effShift } = getOBRowDailyTarget(op);
    const sam = Math.max(0, Number(op.sam) || 0);
    const q = ($('ob-oa-search')?.value || '').trim().toLowerCase();

    const allocatedByOp = {};
    const sameOpAssignedOps = new Set();
    const curOpCodeU = String(op.operation_id || '').trim().toUpperCase();
    state.doc.operations.forEach((o, i) => {
      if (i === allocTargetIdx || o.is_shared_decoupled || !o.operator_id) return;
      const k = String(o.operator_id).trim().toUpperCase();
      allocatedByOp[k] = (allocatedByOp[k] || 0) + (Number(o.operator_alloc || o.no_of_ws) || 0);
      if (curOpCodeU && String(o.operation_id || '').trim().toUpperCase() === curOpCodeU) {
        sameOpAssignedOps.add(k);
      }
    });

    const opCodeL = String(op.operation_id || '').trim().toLowerCase();
    const opDescL = String(op.description || '').trim().toLowerCase();
    const opMcL = String(op.machine_type || '').trim().toLowerCase();
    const isSkilledForOp = (fm) => {
      const code = String(fm.employee_code || fm.id || '').trim();
      if (op.operator_id && code.toUpperCase() === String(op.operator_id).trim().toUpperCase()) return true;
      const caps = Array.isArray(fm.capabilities) ? fm.capabilities : [];
      if (caps.some((c) => {
        const cId = String(c.operation_id || '').trim().toLowerCase();
        const cName = String(c.operation_name || '').trim().toLowerCase();
        const cMc = String(c.machine_type || '').trim().toLowerCase();
        return (opCodeL && cId && cId === opCodeL)
          || (opDescL && cName && (cName === opDescL || cName.includes(opDescL) || opDescL.includes(cName)))
          || (opMcL && cMc && cMc === opMcL);
      })) return true;
      const prim = String(fm.primary_skill || '').trim().toLowerCase();
      const sec = String(fm.secondary_skill || '').trim().toLowerCase();
      if (opMcL && (prim === opMcL || sec === opMcL)) return true;
      if (opDescL && ((prim && opDescL.includes(prim)) || (sec && opDescL.includes(sec)))) return true;
      return false;
    };

    const avail = (state.factoryOperators || []).filter((fm) => {
      const fmKey = String(fm.employee_code || fm.id || '').trim().toUpperCase();
      if (sameOpAssignedOps.has(fmKey)) return false;
      if (!isSkilledForOp(fm)) return false;
      const cap = computeRemainingOperatorCap(fm, allocatedByOp, op.operator_id);
      if (cap <= 0.04) return false;
      if (!q) return true;
      const caps = (fm.capabilities || []).map((c) => c.operation_name).join(' ');
      return `${fm.employee_code} ${fm.name} ${fm.role} ${caps}`.toLowerCase().includes(q);
    });

    tbody.replaceChildren();
    if (!avail.length) {
      tbody.innerHTML = '<tr><td colspan="6" style="padding:14px;color:#64748b;">No available operators match. Click <strong>+ Add New Operator (DB)</strong> to add one.</td></tr>';
    } else {
      for (const fm of avail) {
        const code = String(fm.employee_code || fm.id).trim();
        const cap = computeRemainingOperatorCap(fm, allocatedByOp, op.operator_id);
        const eff = lookupOperatorEff(code, op.operation_id, op.description);
        const canCover = sam > 0 ? Math.round((effShift / sam) * (eff / 100) * cap) : planned;
        const checked = allocSelectedOps.has(code);
        const tr = document.createElement('tr');
        const skillsTxt = (fm.capabilities || []).map((c) => `${c.operation_name} (${Math.round(c.efficiency_pct || 100)}%)`).slice(0, 2).join(', ') || fm.primary_skill || fm.role;
        tr.innerHTML = `
          <td><input type="checkbox" ${checked ? 'checked' : ''} style="width:16px;height:16px;" /></td>
          <td><strong>${escHtml(code)}</strong> · ${escHtml(fm.name)}</td>
          <td style="font-size:12px;">${escHtml(skillsTxt)}</td>
          <td class="ob-num"><strong>${Math.round(eff)}%</strong></td>
          <td class="ob-num">${Math.round(cap * 100)}%</td>
          <td class="ob-num"><strong>${canCover.toLocaleString()}</strong></td>`;
        const chk = tr.querySelector('input[type="checkbox"]');
        chk.addEventListener('change', () => {
          if (chk.checked) allocSelectedOps.set(code, { operator_id: code, eff_pct: eff, avail_cap: cap, can_cover: canCover });
          else allocSelectedOps.delete(code);
          updateOpAllocBalanceBar(planned);
        });
        tbody.appendChild(tr);
      }
    }
    updateOpAllocBalanceBar(planned);
  }

  function updateOpAllocBalanceBar(planned) {
    const balEl = $('ob-oa-balance-bar');
    if (!balEl) return;
    let covered = 0;
    for (const sel of allocSelectedOps.values()) covered += sel.can_cover;
    const balance = planned - covered;
    balEl.className = 'ob-alloc-balance ' + (balance <= 0 ? 'is-met' : 'is-short');
    if (balance > 0) {
      balEl.innerHTML = `<span>Target: <strong>${planned.toLocaleString()} pcs/day</strong> · Covered: <strong>${covered.toLocaleString()} pcs</strong> · Balance needed: <strong>${balance.toLocaleString()} pcs</strong> (pick another operator)</span><span>${allocSelectedOps.size} operator(s) selected</span>`;
    } else {
      const over = Math.abs(balance);
      balEl.innerHTML = `<span>✓ Target Met! Target: <strong>${planned.toLocaleString()} pcs</strong> · Covered: <strong>${covered.toLocaleString()} pcs</strong>${over > 0 ? ` · Overage: <strong>+${over.toLocaleString()} pcs</strong>` : ''}</span><span>Will split into ${Math.max(1, allocSelectedOps.size)} sub-row(s)</span>`;
    }
  }

  function openOperatorAllocModal(gIdx) {
    const op = state.doc.operations[gIdx];
    if (!op) return;
    allocTargetIdx = gIdx;
    allocSelectedOps = new Map();
    const { planned, effShift } = getOBRowDailyTarget(op);
    const sam = Math.max(0, Number(op.sam) || 0);
    const neededOps = sam > 0 ? ((planned * sam) / Math.max(1, effShift)) : 1;
    if (op.operator_id) {
      const eff = lookupOperatorEff(op.operator_id, op.operation_id, op.description);
      const canCover = sam > 0 ? Math.round((effShift / sam) * (eff / 100)) : planned;
      allocSelectedOps.set(op.operator_id, { operator_id: op.operator_id, eff_pct: eff, avail_cap: 1.0, can_cover: canCover });
    }
    $('ob-oa-title').textContent = `Operator Allocation · ${op.operation_id} (${op.description})`;
    $('ob-oa-summary').innerHTML = `Target: <strong>${planned.toLocaleString()} pcs/day</strong> · SAM: <strong>${sam.toFixed(2)} min</strong> · Background Calc: <strong>${neededOps.toFixed(2)} operator(s)</strong> needed. Select 1 or more available operators below:`;
    if ($('ob-oa-search')) $('ob-oa-search').value = '';
    renderOperatorAllocRows();
    $('ob-op-alloc-dialog')?.showModal();
  }

  function renderWSAllocRows() {
    const tbody = $('ob-wa-tbody');
    const balEl = $('ob-wa-balance-bar');
    if (!tbody || allocTargetIdx < 0) return;
    const op = state.doc.operations[allocTargetIdx];
    if (!op) return;
    const q = ($('ob-wa-search')?.value || '').trim().toLowerCase();
    const showAllTypes = Boolean($('ob-wa-show-all')?.checked);
    const reqType = normalizeIEMachineType(op.machine_type || '');

    const allocatedByMc = {};
    state.doc.operations.forEach((o, i) => {
      if (i === allocTargetIdx || o.is_shared_decoupled) return;
      const wsAmt = Number(o.no_of_ws) || 1;
      const k1 = String(o.machine_id || '').trim().toUpperCase();
      const k2 = String(o.workstation_id || '').trim().toUpperCase();
      if (k1) allocatedByMc[k1] = (allocatedByMc[k1] || 0) + wsAmt;
      if (k2 && k2 !== k1) allocatedByMc[k2] = (allocatedByMc[k2] || 0) + wsAmt;
    });

    const avail = (state.factoryMachines || []).filter((fm) => {
      const st = String(fm.status || 'ACTIVE').toUpperCase();
      if (['BREAKDOWN', 'MAINTENANCE', 'DOWN', 'RETIRED', 'OUT_OF_SERVICE'].includes(st)) return false;
      const fmType = normalizeIEMachineType(fm.machine_type || fm.canonical_class || '');
      if (!showAllTypes && reqType && fmType && fmType !== reqType) return false;
      const cap = computeRemainingMachineCap(fm, allocatedByMc, op.workstation_id || op.machine_id);
      if (cap <= 0.04) return false;
      if (!q) return true;
      return `${fm.id} ${fm.station_id} ${fm.name} ${fm.machine_type} ${fm.line_id}`.toLowerCase().includes(q);
    });

    tbody.replaceChildren();
    if (!avail.length) {
      tbody.innerHTML = `<tr><td colspan="6" style="padding:14px;color:#64748b;">No available <strong>${escHtml(reqType || 'matching')}</strong> machines. Check <strong>Show all types</strong> or click <strong>+ Add New W/S (DB)</strong>.</td></tr>`;
    } else {
      for (const fm of avail) {
        const wsId = fm.station_id && fm.station_id !== fm.id ? fm.station_id : fm.id;
        const cap = computeRemainingMachineCap(fm, allocatedByMc, op.workstation_id || op.machine_id);
        const eff = Number(fm.efficiency_pct || 100);
        const checked = allocSelectedMcs.has(fm.id);
        const modeTxt = fm.is_shared_resource ? `Shared (${fm.shared_heads || 1}h / ${fm.shared_lines_served || 1} lines)` : '1:1 Dedicated';
        const tr = document.createElement('tr');
        tr.innerHTML = `
          <td><input type="radio" name="ob-wa-radio" ${checked ? 'checked' : ''} style="width:16px;height:16px;" /></td>
          <td><strong>${escHtml(wsId)}</strong>${wsId !== fm.id ? ` <small>(${escHtml(fm.id)})</small>` : ''}</td>
          <td style="font-size:12px;"><strong>${escHtml(fm.machine_type || fm.canonical_class)}</strong> · ${escHtml(fm.name || fm.id)}</td>
          <td style="font-size:12px;">${escHtml(modeTxt)}</td>
          <td class="ob-num">${Math.round(eff)}%</td>
          <td class="ob-num">${Math.round(cap * 100)}%</td>`;
        const rad = tr.querySelector('input[type="radio"]');
        rad.addEventListener('change', () => {
          allocSelectedMcs.clear();
          if (rad.checked) {
            allocSelectedMcs.set(fm.id, {
              workstation_id: wsId,
              machine_id: fm.id,
              machine_type: fm.machine_type || fm.canonical_class,
              machine_eff_pct: eff,
              is_shared_resource: !!fm.is_shared_resource
            });
          }
          if (balEl) {
            balEl.className = 'ob-alloc-balance is-met';
            balEl.textContent = `Selected for this row: ${wsId} (${fm.machine_type || fm.canonical_class}) · 1:1 assignment (never clones rows)`;
          }
        });
        tbody.appendChild(tr);
      }
    }
    if (balEl) {
      const sel = Array.from(allocSelectedMcs.values())[0];
      balEl.className = 'ob-alloc-balance ' + (sel ? 'is-met' : 'is-short');
      balEl.textContent = sel
        ? `Selected for this row: ${sel.workstation_id} (${sel.machine_type}) · 1:1 assignment`
        : `Pick 1 available ${reqType || ''} machine for this row`;
    }
  }

  function openWSAllocModal(gIdx) {
    const op = state.doc.operations[gIdx];
    if (!op) return;
    allocTargetIdx = gIdx;
    allocSelectedMcs = new Map();
    const { planned, effShift } = getOBRowDailyTarget(op);
    const sam = Math.max(0, Number(op.sam) || 0);
    const needMc = sam > 0 ? ((planned * sam) / Math.max(1, effShift)) : 1;
    const curMc = lookupMachineMaster(op.machine_id) || lookupMachineMaster(op.workstation_id);
    if (curMc) {
      allocSelectedMcs.set(curMc.id, {
        workstation_id: op.workstation_id || curMc.station_id || curMc.id,
        machine_id: curMc.id,
        machine_type: curMc.machine_type || curMc.canonical_class,
        machine_eff_pct: Number(curMc.efficiency_pct || 100),
        is_shared_resource: !!curMc.is_shared_resource
      });
    }
    $('ob-wa-title').textContent = `Workstation / Machine Allocation · ${op.operation_id} (${op.description})`;
    $('ob-wa-summary').innerHTML = `Target: <strong>${planned.toLocaleString()} pcs/day</strong> · SAM: <strong>${sam.toFixed(2)} min</strong> · Background Calc: <strong>${needMc.toFixed(2)} machine(s)</strong> needed. Pick 1:1 or Shared machines below:`;
    if ($('ob-wa-search')) $('ob-wa-search').value = '';
    if ($('ob-wa-show-all')) $('ob-wa-show-all').checked = false;
    renderWSAllocRows();
    $('ob-ws-alloc-dialog')?.showModal();
  }

  let quickTargetRowIdx = -1;
  function openQuickAddOperatorModal(idx) {
    quickTargetRowIdx = idx;
    const op = state.doc.operations[idx] || {};
    $('ob-qop-id').value = '';
    $('ob-qop-name').value = '';
    $('ob-qop-role').value = op.machine_type === 'CHECKER' ? 'CHECKER' : (op.machine_type === 'HELPER' ? 'HELPER' : 'OPERATOR');
    $('ob-qop-eff').value = '100';
    $('ob-qop-skill').value = op.description || '';
    const secWrap = $('ob-qop-sec-skills-wrap');
    if (secWrap) secWrap.replaceChildren();
    $('ob-quick-op-dialog')?.showModal();
  }

  function zonePrefixForSection(sec) {
    const s = normalizeSectionName(sec);
    if (s === 'Waist Band Section') return { prefix: 'B', base: 1101 };
    if (s === 'Assembly') return { prefix: 'C', base: 1001 };
    if (s === 'Quality & Pressing' || s === 'Finishing & Packing') return { prefix: 'E', base: 1001 };
    return { prefix: 'A', base: 1001 };
  }
  function suggestZoneWSId(sec, usedSet) {
    const { prefix, base } = zonePrefixForSection(sec);
    let n = base;
    while (usedSet.has(`${prefix}${n}`)) n += 1;
    const code = `${prefix}${n}`;
    usedSet.add(code);
    return code;
  }
  function openQuickAddWSModal(idx) {
    quickTargetRowIdx = idx;
    const op = state.doc.operations[idx] || {};
    const used = new Set((state.doc.operations || []).map((o) => String(o.workstation_id || '').trim().toUpperCase()).filter(Boolean));
    $('ob-qws-id').value = suggestZoneWSId(op.section, used);
    $('ob-qws-name').value = '';
    $('ob-qws-type').value = op.machine_type || 'SNLS';
    $('ob-qws-line').value = $('inp-floor-unit')?.value || 'LINE_01';
    $('ob-qws-shared').checked = false;
    $('ob-quick-ws-dialog')?.showModal();
  }

  function openQuickAddMasterOpModal(idx) {
    quickTargetRowIdx = idx;
    const op = state.doc.operations[idx] || {};
    $('ob-qmop-code').value = '';
    $('ob-qmop-sec').value = op.section || 'Prep & Fusing';
    $('ob-qmop-name').value = '';
    $('ob-qmop-mc').value = op.machine_type || 'SNLS';
    $('ob-qmop-sam').value = Number(op.sam) > 0 ? Number(op.sam).toFixed(2) : '0.50';
    $('ob-quick-master-op-dialog')?.showModal();
  }

  function renderReadersModalList() {
    const host = $('ob-rdr-list');
    if (!host) return;
    const items = state.rfidReaders || [];
    if (!items.length) {
      host.innerHTML = '<div style="font-size:12px;color:#64748b;">No RFID readers registered.</div>';
      return;
    }
    host.replaceChildren();
    for (const r of items) {
      const row = document.createElement('div');
      row.className = 'ob-qc-item';
      const isIn = r.status === 'IN_SERVICE';
      const badgeColor = isIn ? '#15803d' : (r.status === 'MAINTENANCE' ? '#b45309' : '#b91c1c');
      row.innerHTML = `
        <div>
          <strong>${escHtml(r.reader_id)}</strong> (${escHtml(r.reader_type)}) · <strong style="color:${badgeColor};">${escHtml(r.status.replace(/_/g, ' '))}</strong>
          <div style="font-size:11px;color:#475569;">Mode: <strong>${escHtml((r.scan_mode || 'IDLE').replace(/_/g, ' '))}</strong>${r.operation_id ? ` · Op: ${escHtml(r.operation_id)}` : ''}${r.station_id ? ` · W/S: ${escHtml(r.station_id)}` : ''}</div>
        </div>
        <div style="display:flex;gap:6px;">
          <button type="button" class="ob-mini-btn rdr-toggle" style="${isIn ? 'color:#b91c1c;border-color:#fca5a5;' : 'background:#dcfce7;color:#166534;border-color:#86efac;'}">${isIn ? 'Set Out of Service' : 'Bring In Service'}</button>
        </div>`;
      row.querySelector('.rdr-toggle')?.addEventListener('click', async () => {
        const nextStatus = isIn ? 'OUT_OF_SERVICE' : 'IN_SERVICE';
        try {
          const res = await fetch('/api/v1/rfid/readers', {
            method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ action: 'set_status', reader_id: r.reader_id, reader_type: r.reader_type, status: nextStatus })
          });
          if (res.ok) {
            const data = await res.json();
            state.rfidReaders = data.readers || state.rfidReaders;
            const swapped = reassignOutOfServiceReaders();
            updateReadersPill();
            renderReadersModalList();
            renderSheet();
            if (swapped > 0) {
              setStatus(`Reader ${r.reader_id} → ${nextStatus.replace(/_/g, ' ')}. Dynamically reassigned ${swapped} OB row(s) to live IN_SERVICE reader(s).`, 'ok');
            }
          }
        } catch {}
      });
      host.appendChild(row);
    }
  }

  function openReadersManagerModal() {
    renderReadersModalList();
    $('ob-readers-dialog')?.showModal();
  }

  function renderFractionalPoolHints(operations, locked) {
    const bar = $('ob-pool-hint-bar');
    if (!bar) return;
    const byType = new Map();
    (state.doc.operations || []).forEach((op, idx) => {
      const mt = normalizeIEMachineType(op.machine_type || '');
      if (!mt || mt === 'CHECKER') return;
      const alloc = Number(op.operator_alloc > 0 ? op.operator_alloc : op.no_of_ws) || 1;
      if (alloc > 0.55) return;
      if (!byType.has(mt)) byType.set(mt, []);
      byType.get(mt).push({ op, idx, alloc });
    });
    const pairs = [];
    for (const [mt, list] of byType.entries()) {
      const unpaired = list.filter((x) => !x.op.workstation_id || list.filter((y) => y.op.workstation_id && y.op.workstation_id === x.op.workstation_id).length < 2);
      for (let i = 0; i + 1 < unpaired.length; i += 2) pairs.push({ mt, a: unpaired[i], b: unpaired[i + 1] });
    }
    if (!pairs.length) { bar.hidden = true; bar.replaceChildren(); return; }
    bar.hidden = false; bar.replaceChildren();
    const lbl = document.createElement('strong');
    lbl.textContent = `Fractional W/S Pooling (${pairs.length}):`;
    bar.appendChild(lbl);
    for (const p of pairs) {
      const chip = document.createElement('span');
      chip.style.cssText = 'display:inline-flex;align-items:center;gap:6px;padding:2px 8px;background:#fff;border:1px solid #fcd34d;border-radius:999px;';
      chip.textContent = `${p.mt}: ${p.a.op.operation_id} (${Math.round(p.a.alloc * 100)}%) + ${p.b.op.operation_id} (${Math.round(p.b.alloc * 100)}%)`;
      if (!locked) {
        const btn = document.createElement('button');
        btn.type = 'button'; btn.className = 'ob-mini-btn'; btn.style.cssText = 'padding:1px 6px;font-size:10px;font-weight:700;'; btn.textContent = 'Pair W/S';
        btn.addEventListener('click', () => {
          const used = new Set((state.doc.operations || []).map((o) => String(o.workstation_id || '').trim().toUpperCase()).filter(Boolean));
          const sharedWs = p.a.op.workstation_id || p.b.op.workstation_id || suggestZoneWSId(p.a.op.section, used);
          state.doc.operations[p.a.idx].workstation_id = sharedWs;
          state.doc.operations[p.b.idx].workstation_id = sharedWs;
          markDirty(); renderSheet();
          setStatus(`Paired ${p.a.op.operation_id} + ${p.b.op.operation_id} on ${sharedWs}.`, 'ok');
        });
        chip.appendChild(btn);
      }
      bar.appendChild(chip);
    }
  }
  function snapshotLeanBaseline() {
    state.leanBaseline = {
      capturedAt: new Date().toLocaleTimeString(),
      operations: (state.doc.operations || []).map((o) => ({ ...o })),
      shift_minutes: getLiveShiftMinutes(),
      target_efficiency_pct: getLiveEfficiencyPct(),
      planned_target_per_day: Number(state.doc.planned_target_per_day) || 0
    };
  }
  function renderLeanDeltaModal() {
    if (!state.leanBaseline) snapshotLeanBaseline();
    const base = state.leanBaseline;
    const bs = computeBulletin(base.operations, base.shift_minutes, base.target_efficiency_pct, base.planned_target_per_day, state.ownedMachines).summary;
    const cs = computeBulletin(state.doc.operations, getLiveShiftMinutes(), getLiveEfficiencyPct(), state.doc.planned_target_per_day, state.ownedMachines).summary;
    if ($('ob-lean-meta')) $('ob-lean-meta').textContent = `Baseline (${base.capturedAt}, ${base.operations.length} rows) vs. Current (${(state.doc.operations || []).length} rows).`;
    const rows = [
      ['Total SAM (min)', bs.total_sam.toFixed(2), cs.total_sam.toFixed(2), cs.total_sam - bs.total_sam, true, 2],
      ['Machine SAM (min)', bs.machine_sam.toFixed(2), cs.machine_sam.toFixed(2), cs.machine_sam - bs.machine_sam, true, 2],
      ['Manual SAM (min)', bs.manual_sam.toFixed(2), cs.manual_sam.toFixed(2), cs.manual_sam - bs.manual_sam, true, 2],
      ['Total Manpower', String(bs.total_manpower), String(cs.total_manpower), cs.total_manpower - bs.total_manpower, true, 0],
      ['Peak Target / Day', String(bs.peak_target), String(cs.peak_target), cs.peak_target - bs.peak_target, false, 0],
      ['Peak Pcs / Machine', String(bs.peak_pcs_per_mc), String(cs.peak_pcs_per_mc), cs.peak_pcs_per_mc - bs.peak_pcs_per_mc, false, 0]
    ];
    const tbody = $('ob-lean-tbody');
    if (tbody) {
      tbody.replaceChildren();
      for (const [label, bVal, cVal, diff, lowGood, dec] of rows) {
        const color = (lowGood ? diff < -0.001 : diff > 0.001) ? '#15803d' : ((lowGood ? diff > 0.001 : diff < -0.001) ? '#b91c1c' : '#64748b');
        const tr = document.createElement('tr');
        tr.innerHTML = `<td><strong>${escHtml(label)}</strong></td><td class="ob-num">${escHtml(bVal)}</td><td class="ob-num"><strong>${escHtml(cVal)}</strong></td><td class="ob-num" style="color:${color};font-weight:700;">${diff > 0 ? '+' : ''}${diff.toFixed(dec)}</td>`;
        tbody.appendChild(tr);
      }
    }
    if ($('ob-lean-ops-diff')) {
      const bIds = new Set(base.operations.map((o) => String(o.operation_id || '').trim().toUpperCase()).filter(Boolean));
      const cIds = new Set((state.doc.operations || []).map((o) => String(o.operation_id || '').trim().toUpperCase()).filter(Boolean));
      const rm = Array.from(bIds).filter((id) => !cIds.has(id));
      const ad = Array.from(cIds).filter((id) => !bIds.has(id));
      $('ob-lean-ops-diff').innerHTML = `<div><strong>Removed (${rm.length}):</strong> ${rm.length ? escHtml(rm.join(', ')) : 'None'}</div><div style="margin-top:4px;"><strong>Added (${ad.length}):</strong> ${ad.length ? escHtml(ad.join(', ')) : 'None'}</div>`;
    }
  }
  function bindSprint2IETools() {
    $('ob-btn-zone-ws')?.addEventListener('click', () => {
      const used = new Set((state.doc.operations || []).map((o) => String(o.workstation_id || '').trim().toUpperCase()).filter(Boolean));
      let n = 0;
      for (const op of state.doc.operations || []) {
        if (!String(op.workstation_id || '').trim()) { op.workstation_id = suggestZoneWSId(op.section, used); n += 1; }
      }
      if (n > 0) { markDirty(); renderSheet(); setStatus(`Auto-assigned ${n} zone W/S ID(s).`, 'ok'); }
      else setStatus('All rows already have a Workstation ID.', 'ok');
    });
    $('ob-btn-lean-delta')?.addEventListener('click', () => { renderLeanDeltaModal(); $('ob-lean-delta-dialog')?.showModal(); });
    $('ob-lean-close')?.addEventListener('click', () => $('ob-lean-delta-dialog')?.close());
    $('ob-lean-done')?.addEventListener('click', () => $('ob-lean-delta-dialog')?.close());
    $('ob-lean-snapshot')?.addEventListener('click', () => { snapshotLeanBaseline(); renderLeanDeltaModal(); setStatus('Baseline updated.', 'ok'); });
    $('ob-lean-clone')?.addEventListener('click', () => {
      snapshotLeanBaseline(); state.doc.id = ''; state.doc.status = 'DRAFT';
      const curRef = String(state.doc.ref_no || '').trim();
      if (!curRef.toUpperCase().endsWith('-LEAN')) state.doc.ref_no = curRef ? `${curRef}-LEAN` : 'LEAN-V1';
      if ($('inp-ref')) $('inp-ref').value = state.doc.ref_no;
      markDirty(); renderSheet(); $('ob-lean-delta-dialog')?.close();
      setStatus('Cloned as new Lean Draft.', 'ok');
    });
  }
  function bindOBTableViewToggle() {
    const btns = Array.from(document.querySelectorAll('.ob-view-btn'));
    const tbl = $('ob-ops-table');
    if (!btns.length || !tbl) return;
    for (const btn of btns) {
      btn.addEventListener('click', () => {
        const mode = btn.getAttribute('data-view') || 'all';
        tbl.setAttribute('data-ob-table-view', mode);
        for (const b of btns) b.classList.toggle('is-active', b === btn);
      });
    }
  }

  function bindV66Dialogs() {
    // Operator Allocation Worksheet Modal events
    $('ob-oa-close')?.addEventListener('click', () => $('ob-op-alloc-dialog')?.close());
    $('ob-oa-cancel')?.addEventListener('click', () => $('ob-op-alloc-dialog')?.close());
    $('ob-oa-search')?.addEventListener('input', renderOperatorAllocRows);
    $('ob-oa-add-new-btn')?.addEventListener('click', () => {
      $('ob-op-alloc-dialog')?.close();
      openQuickAddOperatorModal(allocTargetIdx);
    });
    $('ob-op-alloc-form')?.addEventListener('submit', (e) => {
      e.preventDefault();
      if (allocTargetIdx >= 0 && state.doc.operations[allocTargetIdx]) {
        const base = state.doc.operations[allocTargetIdx];
        const { planned, effShift } = getOBRowDailyTarget(base);
        const selOps = Array.from(allocSelectedOps.values());
        if (selOps.length) {
          const splitRows = splitOperationByAllocations(base, selOps, [], planned, effShift);
          state.doc.operations.splice(allocTargetIdx, 1, ...splitRows);
          markDirty();
          renderSheet();
          setStatus(`Assigned ${selOps.length} operator(s) to ${base.operation_id}${splitRows.length > 1 ? ` (split into ${splitRows.length} sub-rows)` : ''}.`, 'ok');
        }
      }
      $('ob-op-alloc-dialog')?.close();
    });

    // Workstation / Machine Allocation Worksheet Modal events
    $('ob-wa-close')?.addEventListener('click', () => $('ob-ws-alloc-dialog')?.close());
    $('ob-wa-cancel')?.addEventListener('click', () => $('ob-ws-alloc-dialog')?.close());
    $('ob-wa-search')?.addEventListener('input', renderWSAllocRows);
    $('ob-wa-show-all')?.addEventListener('change', renderWSAllocRows);
    $('ob-wa-add-new-btn')?.addEventListener('click', () => {
      $('ob-ws-alloc-dialog')?.close();
      openQuickAddWSModal(allocTargetIdx);
    });
    $('ob-ws-alloc-form')?.addEventListener('submit', (e) => {
      e.preventDefault();
      if (allocTargetIdx >= 0 && state.doc.operations[allocTargetIdx]) {
        const row = state.doc.operations[allocTargetIdx];
        const selMc = Array.from(allocSelectedMcs.values())[0];
        if (selMc) {
          row.workstation_id = selMc.workstation_id;
          row.machine_id = selMc.machine_id || selMc.workstation_id;
          if (!row.machine_type) row.machine_type = normalizeIEMachineType(selMc.machine_type);
          row.machine_eff_pct = Number(selMc.machine_eff_pct) || 100;
          row.is_shared_decoupled = !!selMc.is_shared_resource;
          row.no_of_ws = selMc.is_shared_resource ? 0.5 : Math.min(1.0, Number(row.operator_alloc) || 1.0);
          markDirty();
          renderSheet();
          setStatus(`Assigned machine ${row.workstation_id} to ${row.operation_id}.`, 'ok');
        }
      }
      $('ob-ws-alloc-dialog')?.close();
    });

    // Sync Latest Shared WIP from PostgreSQL (dev <-> dev1 handoff)
    $('btn-sync-latest-wip')?.addEventListener('click', async () => {
      if (state.doc.id) {
        await loadBulletinByQuery('id=' + encodeURIComponent(state.doc.id));
      } else if (state.doc.style_code) {
        await loadBulletinByQuery('style=' + encodeURIComponent(state.doc.style_code) + (state.doc.po_number ? '&po=' + encodeURIComponent(state.doc.po_number) : ''));
      } else {
        await refreshBulletinsList();
      }
    });

    // Quick Add Operator modal (saves straight to /api/v1/factory/operators)
    $('ob-qop-close')?.addEventListener('click', () => $('ob-quick-op-dialog')?.close());
    $('ob-qop-cancel')?.addEventListener('click', () => $('ob-quick-op-dialog')?.close());
    $('ob-qop-add-sec-skill')?.addEventListener('click', () => {
      const wrap = $('ob-qop-sec-skills-wrap');
      if (!wrap) return;
      const row = document.createElement('div');
      row.style.cssText = 'display:flex;gap:6px;align-items:center;';
      row.innerHTML = '<input type="text" class="ob-qop-sec-skill-inp" placeholder="Secondary skill or operation name…" style="flex:1;padding:6px 8px;border:1px solid #cbd5e1;border-radius:6px;" /><button type="button" class="ob-mini-btn ob-qop-rm-sec" title="Remove">×</button>';
      row.querySelector('.ob-qop-rm-sec')?.addEventListener('click', () => row.remove());
      wrap.appendChild(row);
      row.querySelector('input')?.focus();
    });
    $('ob-quick-op-form')?.addEventListener('submit', async (e) => {
      e.preventDefault();
      const empCode = $('ob-qop-id').value.trim();
      const name = $('ob-qop-name').value.trim();
      const role = $('ob-qop-role').value;
      const eff = Math.min(200, Math.max(10, Number($('ob-qop-eff').value) || 100));
      const skill = $('ob-qop-skill').value.trim();
      const secSkills = Array.from(document.querySelectorAll('#ob-qop-sec-skills-wrap .ob-qop-sec-skill-inp'))
        .map((el) => el.value.trim())
        .filter(Boolean);
      const rowOp = quickTargetRowIdx >= 0 ? state.doc.operations[quickTargetRowIdx] : null;
      const caps = [];
      if (skill) {
        caps.push({
          operation_name: skill,
          operation_id: rowOp ? rowOp.operation_id : '',
          machine_type: rowOp ? rowOp.machine_type : 'SNLS',
          efficiency_pct: eff,
          dhu: 0,
          score: Math.min(100, eff)
        });
      }
      for (const ss of secSkills) {
        caps.push({
          operation_name: ss,
          operation_id: '',
          machine_type: rowOp ? rowOp.machine_type : 'SNLS',
          efficiency_pct: eff,
          dhu: 0,
          score: Math.min(100, eff)
        });
      }
      const payload = {
        id: empCode,
        employee_code: empCode,
        name,
        role,
        unit_code: ($('ob-qop-unit')?.value || 'UNIT-01').trim() || 'UNIT-01',
        default_efficiency_pct: eff,
        primary_skill: skill || (rowOp ? rowOp.description : 'GENERAL_SEWING'),
        secondary_skill: secSkills.join(', '),
        capabilities: caps
      };
      try {
        const res = await fetch('/api/v1/factory/operators', {
          method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(payload)
        });
        if (!res.ok) { setStatus(`Could not add operator: ${await res.text()}`, 'err'); return; }
        const data = await res.json();
        if (Array.isArray(data.operators)) state.factoryOperators = data.operators;
        if (rowOp) {
          rowOp.operator_id = empCode;
          rowOp.operator_eff_pct = eff;
        }
        $('ob-quick-op-dialog')?.close();
        renderSheet();
        setStatus(`✓ Added operator ${empCode} · ${name} to DB & assigned.`, 'ok');
      } catch (err) { setStatus(err.message, 'err'); }
    });

    // Quick Add Workstation / Machine modal (saves straight to /api/v1/factory/machines)
    $('ob-qws-close')?.addEventListener('click', () => $('ob-quick-ws-dialog')?.close());
    $('ob-qws-cancel')?.addEventListener('click', () => $('ob-quick-ws-dialog')?.close());
    $('ob-quick-ws-form')?.addEventListener('submit', async (e) => {
      e.preventDefault();
      const mcID = $('ob-qws-id').value.trim();
      const mcType = $('ob-qws-type').value;
      const isShared = $('ob-qws-shared').checked;
      const payload = {
        id: mcID,
        station_id: mcID,
        name: $('ob-qws-name').value.trim() || mcID,
        machine_type: mcType,
        line_id: $('ob-qws-line').value.trim() || 'LINE_01',
        status: 'ACTIVE',
        efficiency_pct: Number($('ob-qws-eff')?.value) || 100,
        is_shared_resource: isShared,
        shared_heads: 1,
        shared_lines_served: isShared ? 2 : 1,
        mechanics_required: 1,
        requires_spare_parts: true
      };
      try {
        const res = await fetch('/api/v1/factory/machines', {
          method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(payload)
        });
        if (!res.ok) { setStatus(`Could not add W/S: ${await res.text()}`, 'err'); return; }
        const data = await res.json();
        if (Array.isArray(data.machines)) state.factoryMachines = data.machines;
        const rowOp = quickTargetRowIdx >= 0 ? state.doc.operations[quickTargetRowIdx] : null;
        if (rowOp) {
          rowOp.workstation_id = mcID;
          rowOp.machine_id = mcID;
          rowOp.machine_type = mcType;
          rowOp.machine_eff_pct = 100;
          if (isShared) rowOp.is_shared_decoupled = true;
        }
        $('ob-quick-ws-dialog')?.close();
        renderSheet();
        setStatus(`✓ Added W/S ${mcID} (${mcType}) to DB & assigned.`, 'ok');
      } catch (err) { setStatus(err.message, 'err'); }
    });

    // Quick Add Master Operation modal (saves straight to /api/v1/ob-master-library)
    $('ob-qmop-close')?.addEventListener('click', () => $('ob-quick-master-op-dialog')?.close());
    $('ob-qmop-cancel')?.addEventListener('click', () => $('ob-quick-master-op-dialog')?.close());
    $('ob-quick-master-op-form')?.addEventListener('submit', async (e) => {
      e.preventDefault();
      const opCode = $('ob-qmop-code').value.trim().toUpperCase();
      const opName = $('ob-qmop-name').value.trim();
      const secName = $('ob-qmop-sec').value.trim() || 'Prep & Fusing';
      const mcType = $('ob-qmop-mc').value || 'SNLS';
      const baseSAM = Math.max(0, Number($('ob-qmop-sam').value) || 0);
      const payload = {
        op_code: opCode,
        op_name: opName,
        section_name: secName,
        machine_type: mcType,
        base_sam: baseSAM,
        active: true
      };
      try {
        const res = await fetch('/api/v1/ob-master-library', {
          method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(payload)
        });
        if (!res.ok) { setStatus(`Could not add operation: ${await res.text()}`, 'err'); return; }
        const data = await res.json();
        const saved = data.operation || payload;
        state.masterOperations = (state.masterOperations || []).filter((x) => x.op_code !== saved.op_code);
        state.masterOperations.push(saved);
        const rowOp = quickTargetRowIdx >= 0 ? state.doc.operations[quickTargetRowIdx] : null;
        if (rowOp) {
          rowOp.operation_id = saved.op_code;
          rowOp.description = saved.op_name;
          rowOp.section = normalizeSectionName(secName);
          const sVal = Number(saved.base_sam || baseSAM) || 0;
          rowOp.sam = sVal;
          rowOp.desired_sam = sVal;
          rowOp.planning_sam = sVal;
          if (!rowOp.machine_id && saved.machine_type) rowOp.machine_type = normalizeIEMachineType(saved.machine_type);
          markDirty();
        }
        $('ob-quick-master-op-dialog')?.close();
        renderSheet();
        setStatus(`✓ Added operation ${saved.op_code} · ${saved.op_name} to Master Library DB.`, 'ok');
      } catch (err) { setStatus(err.message, 'err'); }
    });

    // Dynamic RFID Reader Service Pool modal
    $('btn-manage-readers')?.addEventListener('click', openReadersManagerModal);
    $('ob-rdr-close')?.addEventListener('click', () => $('ob-readers-dialog')?.close());
    $('ob-rdr-add-form')?.addEventListener('submit', async (e) => {
      e.preventDefault();
      const rid = $('ob-rdr-new-id').value.trim().toUpperCase();
      const rType = $('ob-rdr-new-type').value;
      if (!rid) return;
      try {
        const res = await fetch('/api/v1/rfid/readers', {
          method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ action: 'upsert', reader_id: rid, reader_type: rType, status: 'IN_SERVICE' })
        });
        if (res.ok) {
          const data = await res.json();
          state.rfidReaders = data.readers || state.rfidReaders;
          $('ob-rdr-new-id').value = '';
          updateReadersPill();
          renderReadersModalList();
          renderSheet();
          setStatus(`✓ Registered ${rid} (${rType}) IN SERVICE.`, 'ok');
        }
      } catch {}
    });

    $('ob-rc-close')?.addEventListener('click', () => $('ob-row-config-dialog')?.close());
    $('ob-rc-cancel')?.addEventListener('click', () => $('ob-row-config-dialog')?.close());
    $('ob-row-config-form')?.addEventListener('submit', (e) => {
      e.preventDefault();
      if (rowConfigIdx >= 0 && state.doc.operations[rowConfigIdx]) {
        const op = state.doc.operations[rowConfigIdx];
        op.is_shared_decoupled = $('ob-rc-shared').checked;
        op.avail_window = $('ob-rc-avail').value.trim();
        const durVal = Number($('ob-rc-dur').value);
        if (durVal > 0) op.manual_duration_hrs = durVal;
        else delete op.manual_duration_hrs;
        op.qc_scope_ops = $('ob-rc-qc-scope').value.trim();
        op.qc_escalate_to = $('ob-rc-qc-esc').value.trim() || 'Line Supervisor';
        op.qc_dhu_limit = Number($('ob-rc-qc-dhu').value) || 3.0;
        op.qc_how_to_check = $('ob-rc-qc-how').value.trim();
        op.notes = $('ob-rc-notes').value.trim();
        renderSheet();
        setStatus(`Updated settings for ${op.operation_id}${op.is_shared_decoupled ? ' (Shared / Decoupled)' : ''}.`, 'ok');
      }
      $('ob-row-config-dialog')?.close();
    });

    $('btn-qc-workbench')?.addEventListener('click', () => openQCWorkbenchModal(null));
    $('ob-qc-close')?.addEventListener('click', () => $('ob-qc-dialog')?.close());
    const submitQC = async (isPass) => {
      let target = {};
      try { target = JSON.parse($('ob-qc-target-op')?.value || '{}'); } catch {}
      const payload = {
        bulletin_id: state.doc.id || '',
        style_code: state.doc.style_code || '',
        po_number: state.doc.po_number || '',
        line_id: $('inp-floor-unit')?.value || 'UNIT-01',
        checker_name: $('ob-qc-checker').value.trim(),
        checkpoint_op_id: $('ob-qc-cp').value.trim(),
        attributed_op_id: target.op_id || '',
        attributed_op_name: target.op_name || '',
        attributed_operator_id: target.operator_id || '',
        attributed_machine_id: target.machine_id || '',
        status: isPass ? 'RESOLVED' : 'ESCALATED',
        defect_type: isPass ? '' : ($('ob-qc-defect').value.trim() || 'In-Line Defect'),
        defect_count: isPass ? 0 : Math.max(1, Number($('ob-qc-def-cnt').value) || 1),
        checked_count: Math.max(1, Number($('ob-qc-checked').value) || 1),
        escalate_to: $('ob-qc-escalate-to').value.trim() || 'Line Supervisor',
        notes: $('ob-qc-notes').value.trim()
      };
      try {
        const r = await fetch('/api/v1/qc/escalations', {
          method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(payload)
        });
        if (!r.ok) { setStatus(`QC report failed: ${await r.text()}`, 'err'); return; }
        setStatus(isPass ? '✓ QC Pass logged.' : `⚠ Defect attributed to ${target.op_name || 'operation'} & escalated to ${payload.escalate_to}.`, 'ok');
        await loadQCEscalationsList();
        await loadOperatorEfficiencies();
      } catch (err) { setStatus(err.message, true); }
    };
    $('ob-qc-pass-btn')?.addEventListener('click', () => void submitQC(true));
    $('ob-qc-form')?.addEventListener('submit', (e) => { e.preventDefault(); void submitQC(false); });
  }

  async function init() {
    bindEvents();
    bindOBTableViewToggle();
    bindSprint2IETools();
    bindV66Dialogs();
    await Promise.all([refreshBulletinsList(), loadOperatorEfficiencies()]);

    const params = new URLSearchParams(window.location.search);
    const id = params.get('id') || '';
    const style = (params.get('style') || '').trim().toUpperCase();
    const po = (params.get('po') || '').trim();
    const buyer = (params.get('buyer') || '').trim();
    const ref = (params.get('ref') || '').trim();
    const fabric = (params.get('fabric') || '').trim();
    const desc = (params.get('desc') || '').trim();
    const sizeRange = (params.get('size_range') || '').trim();
    const orderQty = Number(params.get('order_qty') || 0);
    const fobPrice = Number(params.get('fob') || 0);
    const shipDate = (params.get('ship_date') || '').trim();
    if (orderQty > 0 && $('inp-order-qty')) $('inp-order-qty').value = String(orderQty);
    if (fobPrice > 0 && $('inp-fob-price')) $('inp-fob-price').value = fobPrice.toFixed(2);
    ensureDefaultValidityWindow(shipDate);
    // Wire "← Back to Order" button so users return straight to their exact PO + Tech Pack + Step 4
    const backBtn = $('btn-back-to-order');
    if (backBtn) {
      const bqs = new URLSearchParams();
      bqs.set('mode', 'po');
      const poDoc = params.get('po_doc') || '';
      const bomDoc = params.get('bom_doc') || '';
      const retPO = params.get('return_po') || po || '';
      const retStep = params.get('return_step') || '4';
      if (poDoc) bqs.set('po_doc', poDoc);
      if (bomDoc) bqs.set('bom_doc', bomDoc);
      if (retPO) bqs.set('po', retPO);
      bqs.set('step', retStep);
      backBtn.href = '/buyer-review?' + bqs.toString();
    }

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
        if (orderQty > 0) state.doc.order_qty = orderQty;
        ensureDefaultValidityWindow(shipDate);
        const imported = importFromCh02LocalCache(style);
        if (imported && orderQty > 0) {
          const info = computeOBValidityDuration(state.doc.valid_from, state.doc.valid_to, state.doc.shift_minutes || 480);
          state.doc.operations = autoPopulateWorkstationsFromPO(
            state.doc.operations, state.doc.shift_minutes || 480, state.doc.target_efficiency_pct || 100, orderQty, info.days || 14, state.doc.planned_target_per_day || 0
          );
          renderSheet();
        }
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
      setStatus('Create a new Operation Breakdown Bulletin or open one from Module 02 / Costing.');
    }
    populatePickers();

    async function pollSharedWipSync() {
      if (!state.doc.id || document.hidden) return;
      try {
        const res = await fetch('/api/v1/operation-bulletin?id=' + encodeURIComponent(state.doc.id), {
          credentials: 'same-origin', cache: 'no-store'
        });
        if (!res.ok) return;
        const data = await res.json();
        const remote = data && data.bulletin;
        if (!remote || !remote.updated_at) return;
        if (String(remote.updated_at) === String(state.doc.updated_at || '')) return;
        const rWho = remote.approved_by || (remote.status === 'MANAGER_REVIEWED' ? remote.reviewed_by : '') || remote.prepared_by || 'another user';
        if (state.dirty) {
          const txt = $('ob-wip-sync-text');
          if (txt) txt.textContent = `Newer save by ${rWho} — click ↻ Sync Latest`;
          return;
        }
        state.doc = remote;
        if (Array.isArray(data.versions)) state.versions = data.versions;
        syncHeaderInputsFromState();
        renderSheet();
        populatePickers();
        showToast(`Synced latest changes from ${rWho} (${fmtDate(remote.updated_at)}).`, 'ok');
      } catch {}
    }

    setInterval(pollSharedWipSync, 15000);
    document.addEventListener('visibilitychange', () => { if (!document.hidden) void pollSharedWipSync(); });
    window.addEventListener('focus', () => { void pollSharedWipSync(); });
  }

  init();
})();


// Canonical Order / PO Switcher + Internal Consistency Guard (strict PO/Style segregation)
(function initCanonicalOrderSwitcherAndGuard() {
  if (typeof document === 'undefined') return;
  document.addEventListener('DOMContentLoaded', async () => {
    const step1 = document.getElementById('ob-step-1');
    if (!step1 || document.getElementById('ob-canonical-order-bar')) return;

    const bar = document.createElement('div');
    bar.id = 'ob-canonical-order-bar';
    bar.className = 'no-print';
    bar.style.cssText = 'display:flex;align-items:center;justify-content:space-between;flex-wrap:wrap;gap:10px;margin:0 0 10px;padding:8px 12px;background:#f8fafc;border:1px solid #cbd5e1;border-radius:8px;';
    bar.innerHTML = `
      <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap;">
        <label for="ob-order-switcher" style="font-size:11px;font-weight:700;color:#334155;text-transform:uppercase;letter-spacing:.04em;">Active Order / Tech Pack</label>
        <select id="ob-order-switcher" style="min-width:300px;padding:5px 8px;font-size:12px;font-weight:600;border:1px solid #94a3b8;border-radius:6px;background:#fff;color:#0f172a;">
          <option value="">Loading approved orders…</option>
        </select>
      </div>
      <div id="ob-consistency-badge" style="font-size:12px;font-weight:600;padding:4px 10px;border-radius:6px;display:none;"></div>
    `;
    step1.parentElement.insertBefore(bar, step1);

    const sel = document.getElementById('ob-order-switcher');
    const badge = document.getElementById('ob-consistency-badge');

    let intakes = [];
    let bulletins = [];
    try {
      const [intRes, bulRes] = await Promise.all([
        fetch('/api/v1/po-staging/approved', { credentials: 'same-origin', cache: 'no-store' }),
        fetch('/api/v1/operation-bulletin', { credentials: 'same-origin', cache: 'no-store' })
      ]);
      if (intRes.ok) {
        const d = await intRes.json();
        intakes = Array.isArray(d.intakes) ? d.intakes : [];
      }
      if (bulRes.ok) {
        const b = await bulRes.json();
        bulletins = Array.isArray(b.items) ? b.items : (Array.isArray(b.bulletins) ? b.bulletins : []);
      }
    } catch (_) {}

    const norm = (v) => String(v || '').trim().toUpperCase();
    const qp = new URLSearchParams(location.search);
    const curPO = norm(qp.get('po') || document.getElementById('inp-po')?.value);
    const curStyle = norm(qp.get('style') || document.getElementById('inp-style')?.value);

    sel.innerHTML = '';
    const ph = document.createElement('option');
    ph.value = '';
    ph.textContent = intakes.length ? 'Select Order / Tech Pack to load…' : 'No approved orders found';
    sel.appendChild(ph);

    for (const item of intakes) {
      const opt = document.createElement('option');
      const key = `${norm(item.po_number)}|${norm(item.style_code)}`;
      opt.value = key;
      opt.dataset.po = item.po_number || '';
      opt.dataset.style = item.style_code || '';
      opt.dataset.buyer = item.buyer_org || '';
      opt.dataset.qty = String(item.ordered_qty || 0);
      const matchedBul = bulletins.find((b) => norm(b.po_number) === norm(item.po_number) && norm(b.style_code) === norm(item.style_code));
      if (matchedBul && matchedBul.id) opt.dataset.bulletinId = matchedBul.id;
      const qtyTxt = Number(item.ordered_qty || 0).toLocaleString();
      opt.textContent = `${item.po_number} · ${item.style_code} · ${qtyTxt} pcs${matchedBul ? ' [OB Linked]' : ' [New OB]'}`;
      if (key === `${curPO}|${curStyle}`) opt.selected = true;
      sel.appendChild(opt);
    }

    sel.addEventListener('change', () => {
      const opt = sel.options[sel.selectedIndex];
      if (!opt || !opt.value) return;
      const params = new URLSearchParams();
      if (opt.dataset.bulletinId) params.set('id', opt.dataset.bulletinId);
      if (opt.dataset.style) params.set('style', opt.dataset.style);
      if (opt.dataset.po) params.set('po', opt.dataset.po);
      if (opt.dataset.buyer) params.set('buyer', opt.dataset.buyer);
      if (opt.dataset.qty && Number(opt.dataset.qty) > 0) params.set('order_qty', opt.dataset.qty);
      window.location.href = '/operation-bulletin?' + params.toString();
    });

    function runConsistencyCheck() {
      const obPO = norm(document.getElementById('inp-po')?.value);
      const obStyle = norm(document.getElementById('inp-style')?.value);
      const obQty = Number(document.getElementById('inp-order-qty')?.value || 0);
      if (!obPO && !obStyle) return;

      // Keep switcher and Product Type aligned to the loaded OB's canonical (PO, Style)
      const activeKey = `${obPO}|${obStyle}`;
      if (sel.value !== activeKey && Array.from(sel.options).some((o) => o.value === activeKey)) {
        sel.value = activeKey;
      }
      const ptypeSel = document.getElementById('v70-ptype-sel');
      if (ptypeSel && obStyle) {
        const pOpt = Array.from(ptypeSel.options).find((o) => norm(o.textContent).includes(obStyle));
        if (pOpt && ptypeSel.value !== pOpt.value) ptypeSel.value = pOpt.value;
      }

      const match = intakes.find((x) => norm(x.po_number) === obPO && norm(x.style_code) === obStyle);
      if (!match) {
        badge.style.display = 'inline-block';
        badge.style.background = '#fffbeb';
        badge.style.color = '#92400e';
        badge.style.border = '1px solid #fcd34d';
        badge.textContent = `⚠ Unlinked OB (${obPO || 'No PO'} / ${obStyle || 'No Style'}) — not matched to an approved Module 02 order`;
        return;
      }
      const mismatches = [];
      if (obQty > 0 && Number(match.ordered_qty || 0) > 0 && obQty !== Number(match.ordered_qty)) {
        mismatches.push(`Qty mismatch: OB=${obQty.toLocaleString()} vs Approved PO=${Number(match.ordered_qty).toLocaleString()}`);
      }
      badge.style.display = 'inline-block';
      if (mismatches.length) {
        badge.style.background = '#fef2f2';
        badge.style.color = '#991b1b';
        badge.style.border = '1px solid #fecaca';
        badge.textContent = `✖ Consistency Alert: ${mismatches.join(' · ')}`;
      } else {
        badge.style.background = '#ecfdf5';
        badge.style.color = '#065f46';
        badge.style.border = '1px solid #a7f3d0';
        badge.textContent = `✓ Verified Match: ${match.po_number} · ${match.style_code} · ${Number(match.ordered_qty || 0).toLocaleString()} pcs`;
      }
    }
    setTimeout(runConsistencyCheck, 900);
  });
})();
