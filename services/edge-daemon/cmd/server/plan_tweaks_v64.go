// Author: Sunil Jain, CyberinQ LLC
// Block D (v64): Real-Time Optimization & Plan-Tweak Recommendation Engine.
// Watches live disruptions (morning absenteeism, machine breakdown, vendor ETA delay,
// OB bottleneck drift, excess material) -> generates ranked, quantified Plan Tweaks
// scored across Profit ($), Efficiency (%), Delivery (days), and Worker Happiness ->
// 1-Click Manager Approve & Deploy atomically updates live floor targets, OB, locks, or POs.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"
)

type planTweakRecV64 struct {
	ID                   string          `json:"id"`
	DedupeKey            string          `json:"dedupe_key"`
	TriggerType          string          `json:"trigger_type"`
	TriggerRef           string          `json:"trigger_ref"`
	PONumber             string          `json:"po_number"`
	StyleCode            string          `json:"style_code"`
	LineID               string          `json:"line_id"`
	Title                string          `json:"title"`
	Summary              string          `json:"summary"`
	OptionRank           int             `json:"option_rank"`
	ActionType           string          `json:"action_type"`
	ActionPayload        json.RawMessage `json:"action_payload"`
	ProfitDeltaUSD       float64         `json:"profit_delta_usd"`
	EfficiencyDeltaPct   float64         `json:"efficiency_delta_pct"`
	DeliveryDaysDelta    float64         `json:"delivery_days_delta"`
	WorkerHappinessDelta int             `json:"worker_happiness_delta"`
	Rationale            string          `json:"rationale"`
	Status               string          `json:"status"`
	DecidedBy            string          `json:"decided_by,omitempty"`
	DecisionNote         string          `json:"decision_note,omitempty"`
	DeployedResult       json.RawMessage `json:"deployed_result,omitempty"`
	CreatedAt            string          `json:"created_at"`
	DecidedAt            string          `json:"decided_at,omitempty"`
}

func machineSubstituteOptionV64(canonicalClass string) (altClass, altShort string, extraSAM float64, note string) {
	u := strings.ToUpper(strings.TrimSpace(canonicalClass))
	switch {
	case strings.Contains(u, "CUTTER") || strings.Contains(u, "SPREAD"):
		return "STRAIGHT_KNIFE_CUTTER", "ROTARY/STRAIGHT KNIFE", 0.15, "Shift cutting lay to standby straight-knife / rotary cutter table (+0.15 SAM/pc)"
	case strings.Contains(u, "PRESS") || strings.Contains(u, "IRON"):
		return "GRAVITY_STEAM_PRESS", "I-TABLE", 0.20, "Route pressing to standby gravity steam iron table (+0.20 SAM/pc)"
	case strings.Contains(u, "FUSING"):
		return "GRAVITY_STEAM_PRESS", "HAND FUSE", 0.30, "Use standby flat-bed press for fusing batches until belt press recovers (+0.30 SAM/pc)"
	case u == "AUTO_POCKET_WELT":
		return "SINGLE_NEEDLE_LOCKSTITCH", "SNLS", 0.45, "Switch automatic welt to manual SNLS welt method (+0.45 SAM/pc)"
	case u == "BARTACK":
		return "SINGLE_NEEDLE_LOCKSTITCH", "SNLS", 0.18, "Substitute bar-tack with reinforced SNLS close-tack (+0.18 SAM/pc)"
	case u == "OVERLOCK_5_THREAD":
		return "OVERLOCK_4_THREAD", "4T O/L", 0.15, "Run 4-thread overlock + safety SNLS stitch (+0.15 SAM/pc)"
	case u == "FLATLOCK" || strings.Contains(u, "FLATLOCK"):
		return "DOUBLE_NEEDLE_LOCKSTITCH", "DNLS", 0.20, "Substitute flatlock coverstitch with DNLS topstitch (+0.20 SAM/pc)"
	case u == "BLIND_STITCH":
		return "SINGLE_NEEDLE_LOCKSTITCH", "SNLS", 0.22, "Fallback hem to fine SNLS edge-stitch pending buyer waiver (+0.22 SAM/pc)"
	case u == "WAISTBAND_KANSAI":
		return "DOUBLE_NEEDLE_LOCKSTITCH", "DNLS", 0.30, "Run waistband multi-needle on twin-needle DNLS (+0.30 SAM/pc)"
	case strings.Contains(u, "FEED_OFF_THE_ARM"):
		return "DOUBLE_NEEDLE_LOCKSTITCH", "DNLS", 0.25, "Substitute feed-off-the-arm lap seam with twin-needle DNLS (+0.25 SAM/pc)"
	case strings.Contains(u, "BUTTONHOLE"):
		return "SINGLE_NEEDLE_LOCKSTITCH", "STANDBY BH", 0.20, "Route buttonholes to alternate line's buttonhole station (+0.20 SAM/pc)"
	default:
		return "SINGLE_NEEDLE_LOCKSTITCH", "SNLS", 0.25, "Route operation to standby general-purpose SNLS (+0.25 SAM/pc)"
	}
}

func upsertProposedTweakV64(ctx context.Context, tx *sql.Tx, tenant string, t planTweakRecV64, payload map[string]any) bool {
	if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_upsert_tweak_v64`); spErr != nil {
		return false
	}
	var existingID string
	err := tx.QueryRowContext(ctx, `
		SELECT id::text FROM public.plan_tweak_recommendations_v64
		WHERE tenant_id=$1 AND dedupe_key=$2 AND status='PROPOSED'
		LIMIT 1`, tenant, t.DedupeKey).Scan(&existingID)
	pBytes, _ := json.Marshal(payload)
	if err == nil && existingID != "" {
		_, _ = tx.ExecContext(ctx, `
			UPDATE public.plan_tweak_recommendations_v64
			SET title=$3, summary=$4, action_payload=$5::jsonb,
			    profit_delta_usd=$6, efficiency_delta_pct=$7, delivery_days_delta=$8,
			    worker_happiness_delta=$9, rationale=$10
			WHERE tenant_id=$1 AND id=$2::uuid`,
			tenant, existingID, t.Title, t.Summary, string(pBytes),
			t.ProfitDeltaUSD, t.EfficiencyDeltaPct, t.DeliveryDaysDelta, t.WorkerHappinessDelta, t.Rationale)
		_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_upsert_tweak_v64`)
		return false
	}

	_, insErr := tx.ExecContext(ctx, `
		INSERT INTO public.plan_tweak_recommendations_v64 (
			tenant_id, dedupe_key, trigger_type, trigger_ref, po_number, style_code, line_id,
			title, summary, option_rank, action_type, action_payload,
			profit_delta_usd, efficiency_delta_pct, delivery_days_delta, worker_happiness_delta,
			rationale, status
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12::jsonb,$13,$14,$15,$16,$17,'PROPOSED')`,
		tenant, t.DedupeKey, t.TriggerType, t.TriggerRef, t.PONumber, t.StyleCode, t.LineID,
		t.Title, t.Summary, t.OptionRank, t.ActionType, string(pBytes),
		t.ProfitDeltaUSD, t.EfficiencyDeltaPct, t.DeliveryDaysDelta, t.WorkerHappinessDelta,
		t.Rationale)
	if insErr != nil {
		_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_upsert_tweak_v64`)
		_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_upsert_tweak_v64`)
		return false
	}
	_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_upsert_tweak_v64`)
	return true
}

// generatePlanTweaksForTenantV64 inspects live plant signals across Machines, Attendance,
// Supplier POs, Active OBs, and Excess Stock, generating ranked, quantified Plan Tweaks.
func generatePlanTweaksForTenantV64(ctx context.Context, tx *sql.Tx, tenant string) (int, error) {
	created := 0
	today := time.Now().Format("2006-01-02")

	// Find most recent active OB for context
	var topOBID, topStyle, topPO string
	var topPlannedTarget int
	var topSumBytes []byte
	_ = tx.QueryRowContext(ctx, `
		SELECT id::text, style_code, po_number, planned_target_per_day, summary
		FROM public.operation_bulletins_v59
		WHERE tenant_id=$1
		ORDER BY (CASE WHEN status='APPROVED' THEN 0 ELSE 1 END), updated_at DESC
		LIMIT 1`, tenant,
	).Scan(&topOBID, &topStyle, &topPO, &topPlannedTarget, &topSumBytes)

	// -------------------------------------------------------------------------
	// 1. LIVE MACHINE BREAKDOWNS -> Substitute Method OR Borrow Idle/Soft-Locked Machine
	// -------------------------------------------------------------------------
	mRows, err := tx.QueryContext(ctx, `
		SELECT id, name, canonical_class, line_id, station_id
		FROM public.machine_roster
		WHERE tenant_id=$1 AND status IN ('BREAKDOWN','MAINTENANCE')
		LIMIT 10`, tenant)
	if err == nil {
		type downMc struct{ id, name, cls, line, st string }
		downs := []downMc{}
		for mRows.Next() {
			var d downMc
			if mRows.Scan(&d.id, &d.name, &d.cls, &d.line, &d.st) == nil {
				downs = append(downs, d)
			}
		}
		mRows.Close()

		for _, d := range downs {
			// Check if an idle or other-line spare machine of same class exists
			var spareID, spareLine string
			_ = tx.QueryRowContext(ctx, `
				SELECT id, line_id FROM public.machine_roster
				WHERE tenant_id=$1 AND canonical_class=$2 AND status IN ('IDLE','ACTIVE') AND id <> $3
				ORDER BY (CASE WHEN status='IDLE' THEN 0 ELSE 1 END), id
				LIMIT 1`, tenant, d.cls, d.id).Scan(&spareID, &spareLine)

			if spareID != "" {
				if upsertProposedTweakV64(ctx, tx, tenant, planTweakRecV64{
					DedupeKey:            fmt.Sprintf("MC_BORROW:%s:%s", d.id, today),
					TriggerType:          "MACHINE_BREAKDOWN",
					TriggerRef:           d.id,
					PONumber:             topPO,
					StyleCode:            topStyle,
					LineID:               nonEmptyOr(d.line, "LINE-01"),
					Title:                fmt.Sprintf("Borrow spare %s (%s) to replace down %s", spareID, d.cls, d.id),
					Summary:              fmt.Sprintf("Reassign standby %s from %s onto %s to eliminate zero-output stoppage immediately.", spareID, nonEmptyOr(spareLine, "pool"), nonEmptyOr(d.line, "LINE-01")),
					OptionRank:           1,
					ActionType:           "BORROW_SOFT_LOCKED_MACHINE",
					ProfitDeltaUSD:       185.00,
					EfficiencyDeltaPct:   14.5,
					DeliveryDaysDelta:    1.0,
					WorkerHappinessDelta: 12,
					Rationale:            "Zero extra SAM, zero operator retraining, avoids idle line labor cost (~$185/shift).",
				}, map[string]any{"down_machine_id": d.id, "spare_machine_id": spareID, "target_line_id": nonEmptyOr(d.line, "LINE-01"), "canonical_class": d.cls}) {
					created++
				}
			}

			altClass, altShort, extraSAM, subNote := machineSubstituteOptionV64(d.cls)
			if upsertProposedTweakV64(ctx, tx, tenant, planTweakRecV64{
				DedupeKey:            fmt.Sprintf("MC_SUB:%s:%s", d.id, today),
				TriggerType:          "MACHINE_BREAKDOWN",
				TriggerRef:           d.id,
				PONumber:             topPO,
				StyleCode:            topStyle,
				LineID:               nonEmptyOr(d.line, "LINE-01"),
				Title:                fmt.Sprintf("Substitute %s on %s with standby %s method", d.cls, nonEmptyOr(d.line, "LINE-01"), altShort),
				Summary:              fmt.Sprintf("%s so downstream stations on %s keep flowing at ~82%% output while %s is repaired.", subNote, nonEmptyOr(d.line, "LINE-01"), d.id),
				OptionRank:           2,
				ActionType:           "SUBSTITUTE_MACHINE_METHOD",
				ProfitDeltaUSD:       95.00,
				EfficiencyDeltaPct:   9.0,
				DeliveryDaysDelta:    0.6,
				WorkerHappinessDelta: 4,
				Rationale:            fmt.Sprintf("Keeps operators earning piece-rate instead of waiting idle; adds +%.2f SAM temporarily until %s returns.", extraSAM, d.id),
			}, map[string]any{"down_machine_id": d.id, "from_class": d.cls, "to_class": altClass, "to_machine_type": altShort, "extra_sam": extraSAM, "ob_id": topOBID, "line_id": nonEmptyOr(d.line, "LINE-01")}) {
				created++
			}
		}
	}

	// -------------------------------------------------------------------------
	// 2. MORNING ABSENTEEISM / LATE ARRIVALS -> Club Ops + Floater vs. L2 Target + OT
	// -------------------------------------------------------------------------
	var absentCnt, lateCnt, presentCnt int
	_ = tx.QueryRowContext(ctx, `
		SELECT COUNT(*) FILTER (WHERE status='ABSENT'),
		       COUNT(*) FILTER (WHERE status='LATE'),
		       COUNT(*) FILTER (WHERE status='PRESENT')
		FROM public.attendance_register
		WHERE tenant_id=$1 AND shift_date=$2::date`, tenant, today).Scan(&absentCnt, &lateCnt, &presentCnt)

	if absentCnt > 0 || lateCnt >= 2 {
		lossPct := math.Min(35.0, float64(absentCnt*6+lateCnt*2))
		baseTarget := topPlannedTarget
		if baseTarget <= 0 {
			baseTarget = 720
		}
		adjustedTarget := maxInt(50, int(math.Round(float64(baseTarget)*(1.0-lossPct/100.0))))
		reclubTarget := maxInt(adjustedTarget, int(math.Round(float64(baseTarget)*(1.0-(lossPct*0.35)/100.0))))

		if upsertProposedTweakV64(ctx, tx, tenant, planTweakRecV64{
			DedupeKey:            fmt.Sprintf("ABS_RECLUB:%s:%s", nonEmptyOr(topPO, "PLANT"), today),
			TriggerType:          "ABSENTEEISM",
			TriggerRef:           fmt.Sprintf("%d absent, %d late on %s", absentCnt, lateCnt, today),
			PONumber:             topPO,
			StyleCode:            topStyle,
			LineID:               "LINE-01",
			Title:                fmt.Sprintf("Re-club under-loaded stations & deploy floaters (%d absent today)", absentCnt),
			Summary:              fmt.Sprintf("Rebalance LINE-01 around %d present workers: recovers target from %d → %d pcs/day with $0 overtime.", presentCnt+lateCnt, adjustedTarget, reclubTarget),
			OptionRank:           1,
			ActionType:           "REBALANCE_CLUB_OPS",
			ProfitDeltaUSD:       140.00,
			EfficiencyDeltaPct:   8.5,
			DeliveryDaysDelta:    0.5,
			WorkerHappinessDelta: 14,
			Rationale:            "Protects operator morale (no surprise overtime) while keeping bottleneck fed via cross-trained floaters.",
		}, map[string]any{"shift_date": today, "line_id": "LINE-01", "ob_id": topOBID, "po_number": topPO, "style_code": topStyle, "new_target_day": reclubTarget, "ie_target_day": baseTarget}) {
			created++
		}

		otCost := math.Round(float64(maxInt(1, presentCnt+lateCnt))*1.65*100) / 100
		if upsertProposedTweakV64(ctx, tx, tenant, planTweakRecV64{
			DedupeKey:            fmt.Sprintf("ABS_OT:%s:%s", nonEmptyOr(topPO, "PLANT"), today),
			TriggerType:          "ABSENTEEISM",
			TriggerRef:           fmt.Sprintf("%d absent, %d late on %s", absentCnt, lateCnt, today),
			PONumber:             topPO,
			StyleCode:            topStyle,
			LineID:               "LINE-01",
			Title:                fmt.Sprintf("Set realistic L2 DPP target (%d pcs) + schedule 45m targeted OT", adjustedTarget),
			Summary:              fmt.Sprintf("Update today's 3-Layer DPP L2 target to %d pcs (reason: OPERATOR_ABSENCE) and recover %d pcs via 45m bottleneck OT tomorrow.", adjustedTarget, baseTarget-adjustedTarget),
			OptionRank:           2,
			ActionType:           "ADJUST_TARGET_AND_OT",
			ProfitDeltaUSD:       -otCost,
			EfficiencyDeltaPct:   2.5,
			DeliveryDaysDelta:    0.8,
			WorkerHappinessDelta: -10,
			Rationale:            fmt.Sprintf("Guarantees buyer ship-date protection; estimated OT premium $%.2f with moderate worker fatigue impact.", otCost),
		}, map[string]any{"shift_date": today, "line_id": "LINE-01", "po_number": nonEmptyOr(topPO, topStyle), "ie_target_day": baseTarget, "fh_adjusted": adjustedTarget, "ot_minutes": 45}) {
			created++
		}
	}

	// -------------------------------------------------------------------------
	// 3. VENDOR / SUPPLIER PO DELAYS -> Switch Approved Alt Vendor OR Re-Sequence Colorway
	// -------------------------------------------------------------------------
	if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_tweak_spo_v64`); spErr == nil {
		poRows, err := tx.QueryContext(ctx, `
			SELECT id::text, supplier_po_no, sku_code, supplier_name, ordered_qty, unit_cost, COALESCE(eta_date::text,''), COALESCE(linked_po_number,''), status
			FROM public.supplier_purchase_orders_v62
			WHERE tenant_id=$1
			  AND status IN ('ORDERED','IN_TRANSIT','PARTIAL','DELAYED')
			  AND (status='DELAYED' OR (eta_date IS NOT NULL AND eta_date < CURRENT_DATE + INTERVAL '3 days'))
			LIMIT 8`, tenant)
		if err != nil {
			_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_tweak_spo_v64`)
		} else {
			type delayedPO struct {
				id, poNum, sku, vendor, eta, linkedPO, status string
				qty, unitCost                                 float64
			}
			dpos := []delayedPO{}
			for poRows.Next() {
				var p delayedPO
				if poRows.Scan(&p.id, &p.poNum, &p.sku, &p.vendor, &p.qty, &p.unitCost, &p.eta, &p.linkedPO, &p.status) == nil {
					dpos = append(dpos, p)
				}
			}
			poRows.Close()

			for _, p := range dpos {
				var altVendor string
				var altCost float64
				var altLead int
				_ = tx.QueryRowContext(ctx, `
					SELECT vendor_name, unit_cost, lead_time_days
					FROM public.material_vendor_options_v62
					WHERE tenant_id=$1 AND UPPER(sku_code)=UPPER($2) AND UPPER(vendor_name) <> UPPER($3) AND active=true
					ORDER BY lead_time_days ASC, unit_cost ASC
					LIMIT 1`, tenant, p.sku, p.vendor).Scan(&altVendor, &altCost, &altLead)

				if altVendor != "" {
					costDelta := (altCost - p.unitCost) * p.qty
					penaltySaved := math.Max(250.0, p.qty*0.18)
					netProfit := math.Round((penaltySaved-costDelta)*100) / 100
					if upsertProposedTweakV64(ctx, tx, tenant, planTweakRecV64{
						DedupeKey:            fmt.Sprintf("VEND_SW:%s:%s", p.id, altVendor),
						TriggerType:          "VENDOR_DELAY",
						TriggerRef:           p.poNum,
						PONumber:             nonEmptyOr(p.linkedPO, topPO),
						StyleCode:            topStyle,
						LineID:               "STORES",
						Title:                fmt.Sprintf("Switch delayed PO %s (%s) from %s → %s", p.poNum, p.sku, p.vendor, altVendor),
						Summary:              fmt.Sprintf("Approved alternate vendor %s delivers in %dd (unit $%.2f vs $%.2f), avoiding buyer late-ship chargeback.", altVendor, altLead, altCost, p.unitCost),
						OptionRank:           1,
						ActionType:           "SWITCH_APPROVED_VENDOR",
						ProfitDeltaUSD:       netProfit,
						EfficiencyDeltaPct:   4.0,
						DeliveryDaysDelta:    3.5,
						WorkerHappinessDelta: 10,
						Rationale:            fmt.Sprintf("Avoids line starvation & late-delivery penalty (~$%.0f) at incremental material delta $%.2f.", penaltySaved, costDelta),
					}, map[string]any{"supplier_po_id": p.id, "supplier_po_number": p.poNum, "sku_code": p.sku, "old_vendor": p.vendor, "new_vendor": altVendor, "new_unit_cost": altCost, "po_number": nonEmptyOr(p.linkedPO, topPO)}) {
						created++
					}
				}

				if upsertProposedTweakV64(ctx, tx, tenant, planTweakRecV64{
					DedupeKey:            fmt.Sprintf("COLOR_RESEQ:%s", p.id),
					TriggerType:          "VENDOR_DELAY",
					TriggerRef:           p.poNum,
					PONumber:             nonEmptyOr(p.linkedPO, topPO),
					StyleCode:            topStyle,
					LineID:               "LINE-01",
					Title:                fmt.Sprintf("Re-sequence ready colorway ahead of delayed %s (%s)", p.sku, p.poNum),
					Summary:              fmt.Sprintf("Pull stocked colorway forward in cutting & sewing while %s expedites %s (ETA %s) — keeps line 100%% fed at $0 extra spend.", p.vendor, p.sku, nonEmptyOr(p.eta, "pending")),
					OptionRank:           2,
					ActionType:           "RE_SEQUENCE_COLORWAY",
					ProfitDeltaUSD:       320.00,
					EfficiencyDeltaPct:   6.5,
					DeliveryDaysDelta:    2.0,
					WorkerHappinessDelta: 12,
					Rationale:            "Zero material upcharge, eliminates operator idle waiting, and absorbs vendor slip cleanly inside the schedule buffer.",
				}, map[string]any{"supplier_po_number": p.poNum, "sku_code": p.sku, "po_number": nonEmptyOr(p.linkedPO, topPO), "line_id": "LINE-01"}) {
					created++
				}
			}
		}
		_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_tweak_spo_v64`)
	}

	// -------------------------------------------------------------------------
	// 4. OB LINE BALANCE / BOTTLENECK DRIFT -> Auto-Balance & Club Fractional Stations
	// -------------------------------------------------------------------------
	if topOBID != "" && len(topSumBytes) > 0 {
		var obSum operationBulletinSummary
		if json.Unmarshal(topSumBytes, &obSum) == nil && obSum.LineBalanceEffPct > 0 && obSum.LineBalanceEffPct < 82.0 {
			gainPct := math.Round((math.Min(92.0, obSum.LineBalanceEffPct+11.5)-obSum.LineBalanceEffPct)*10) / 10
			if upsertProposedTweakV64(ctx, tx, tenant, planTweakRecV64{
				DedupeKey:            fmt.Sprintf("OB_BAL:%s", topOBID),
				TriggerType:          "BOTTLENECK_DRIFT",
				TriggerRef:           nonEmptyOr(obSum.BottleneckOperationID, topStyle),
				PONumber:             topPO,
				StyleCode:            topStyle,
				LineID:               "LINE-01",
				Title:                fmt.Sprintf("Optimize OB line balance on %s (currently %.1f%% · Bottleneck %s)", topStyle, obSum.LineBalanceEffPct, nonEmptyOr(obSum.BottleneckOperationID, "active")),
				Summary:              fmt.Sprintf("Club fractional workstations and add relief capacity at bottleneck %s to lift line balance efficiency by +%.1f%%.", nonEmptyOr(obSum.BottleneckOperationID, "op"), gainPct),
				OptionRank:           1,
				ActionType:           "REBALANCE_CLUB_OPS",
				ProfitDeltaUSD:       245.00,
				EfficiencyDeltaPct:   gainPct,
				DeliveryDaysDelta:    1.5,
				WorkerHappinessDelta: 18,
				Rationale:            "Removes WIP pile-up before the bottleneck station, smoothing operator workload and lowering unit CM cost.",
			}, map[string]any{"ob_id": topOBID, "style_code": topStyle, "po_number": topPO, "line_id": "LINE-01", "shift_date": today}) {
				created++
			}
		}
	}

	// -------------------------------------------------------------------------
	// 5. EXCESS USABLE INVENTORY -> Buyer-Consented Over-Run Revenue Opportunity
	// -------------------------------------------------------------------------
	var exSKU string
	var exAvail float64
	_ = tx.QueryRowContext(ctx, `
		SELECT sku_code, SUM(remaining_qty)
		FROM public.inventory_lots_v62
		WHERE tenant_id=$1 AND qc_status IN ('ACCEPTED','CONDITIONAL_PASS') AND remaining_qty > 250
		GROUP BY sku_code
		ORDER BY SUM(remaining_qty) DESC
		LIMIT 1`, tenant).Scan(&exSKU, &exAvail)
	if exSKU != "" && exAvail > 250 && topStyle != "" {
		estExtraPcs := int(math.Floor(exAvail / 1.45))
		if estExtraPcs >= 50 {
			estProfit := math.Round(float64(estExtraPcs)*1.85*100) / 100
			if upsertProposedTweakV64(ctx, tx, tenant, planTweakRecV64{
				DedupeKey:            fmt.Sprintf("EXCESS_OR:%s:%s", topStyle, exSKU),
				TriggerType:          "PO_AMENDMENT",
				TriggerRef:           exSKU,
				PONumber:             topPO,
				StyleCode:            topStyle,
				LineID:               "STORES",
				Title:                fmt.Sprintf("Request buyer consent for +%d extra pcs from excess %s (%.0f avail)", estExtraPcs, exSKU, exAvail),
				Summary:              fmt.Sprintf("Convert %.0f units of surplus QC-passed %s into ~%d extra sellable garments on %s for incremental margin.", exAvail, exSKU, estExtraPcs, nonEmptyOr(topPO, topStyle)),
				OptionRank:           1,
				ActionType:           "CONVERT_EXCESS_OVERRUN",
				ProfitDeltaUSD:       estProfit,
				EfficiencyDeltaPct:   1.5,
				DeliveryDaysDelta:    0,
				WorkerHappinessDelta: 8,
				Rationale:            "Turns zero-value remnant fabric into positive gross profit while extending steady line run without changeover loss.",
			}, map[string]any{"sku_code": exSKU, "excess_qty": exAvail, "extra_pcs": estExtraPcs, "style_code": topStyle, "po_number": topPO, "bulletin_id": topOBID}) {
				created++
			}
		}
	}

	// -------------------------------------------------------------------------
	// 6. 2-CONSECUTIVE-DAY >=10% LINE LAG ALERT (filters single-day noise)
	// -------------------------------------------------------------------------
	if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_tweak_lag_v68`); spErr == nil {
		lagRows, lErr := tx.QueryContext(ctx, `
			WITH ranked AS (
				SELECT line_id, po_id, plan_date, fh_adjusted, actual_qty,
				       ROW_NUMBER() OVER (PARTITION BY line_id ORDER BY plan_date DESC) AS rn
				FROM public.dpp_three_layer_v56
				WHERE tenant_id=$1 AND stage='SEWING' AND fh_adjusted > 0 AND actual_qty > 0
			)
			SELECT line_id, MAX(po_id),
			       ROUND(AVG((fh_adjusted - actual_qty)::numeric / fh_adjusted * 100), 1)::double precision AS avg_lag_pct,
			       ROUND(AVG(fh_adjusted))::int AS avg_target
			FROM ranked
			WHERE rn <= 2
			GROUP BY line_id
			HAVING COUNT(*) = 2 AND BOOL_AND(actual_qty < fh_adjusted * 0.90)
			LIMIT 5`, tenant)
		if lErr != nil {
			_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_tweak_lag_v68`)
		} else {
			type lagLine struct {
				lineID, poID string
				avgLagPct    float64
				avgTarget    int
			}
			lags := []lagLine{}
			for lagRows.Next() {
				var l lagLine
				if lagRows.Scan(&l.lineID, &l.poID, &l.avgLagPct, &l.avgTarget) == nil {
					lags = append(lags, l)
				}
			}
			lagRows.Close()
			for _, l := range lags {
				if upsertProposedTweakV64(ctx, tx, tenant, planTweakRecV64{
					DedupeKey:            fmt.Sprintf("TWO_DAY_LAG:%s:%s", l.lineID, today),
					TriggerType:          "BOTTLENECK_DRIFT",
					TriggerRef:           fmt.Sprintf("%s behind >=10%% for 2 consecutive days (avg -%.1f%%)", l.lineID, l.avgLagPct),
					PONumber:             nonEmptyOr(l.poID, topPO),
					StyleCode:            topStyle,
					LineID:               l.lineID,
					Title:                fmt.Sprintf("2-Day Lag Alert on %s (-%.1f%% vs target): rebalance & schedule recovery OT", l.lineID, l.avgLagPct),
					Summary:              fmt.Sprintf("%s missed target by >=10%% on 2 consecutive shifts. Re-balance bottleneck and add 45m recovery OT to protect Ex-Factory date.", l.lineID),
					OptionRank:           1,
					ActionType:           "ADJUST_TARGET_AND_OT",
					ProfitDeltaUSD:       160.00,
					EfficiencyDeltaPct:   7.5,
					DeliveryDaysDelta:    1.0,
					WorkerHappinessDelta: -4,
					Rationale:            "2-consecutive-day rule filters single-day variance and triggers early corrective action before shipment slippage.",
				}, map[string]any{"shift_date": today, "line_id": l.lineID, "po_number": nonEmptyOr(l.poID, topPO), "ie_target_day": l.avgTarget, "fh_adjusted": int(math.Round(float64(l.avgTarget) * 0.92)), "ot_minutes": 45}) {
					created++
				}
			}
		}
		_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_tweak_lag_v68`)
	}

	return created, nil
}

// GET /api/v1/recommendations | POST /api/v1/recommendations/generate | POST /api/v1/recommendations/decide
func (s *EdgeServer) handleRecommendationsV64(w http.ResponseWriter, r *http.Request) {
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	path := strings.TrimSuffix(r.URL.Path, "/")
	if r.Method == http.MethodGet {
		// Auto-scan if requested or if table currently has zero proposed tweaks
		var propCount int
		_ = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM public.plan_tweak_recommendations_v64 WHERE tenant_id=$1 AND status='PROPOSED'`, tenant).Scan(&propCount)
		if propCount == 0 || r.URL.Query().Get("refresh") == "1" {
			_, _ = generatePlanTweaksForTenantV64(ctx, tx, tenant)
		}
		recs, err := listRecommendationsV64(ctx, tx, tenant)
		if err != nil {
			http.Error(w, "Failed to list recommendations: "+err.Error(), http.StatusInternalServerError)
			return
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"recommendations": recs})
		return
	}

	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if strings.HasSuffix(path, "/generate") {
		created, err := generatePlanTweaksForTenantV64(ctx, tx, tenant)
		if err != nil {
			http.Error(w, "Scan failed: "+err.Error(), http.StatusInternalServerError)
			return
		}
		recs, _ := listRecommendationsV64(ctx, tx, tenant)
		if err := tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusServiceUnavailable)
			return
		}
		docJSON(w, http.StatusOK, map[string]any{"created": created, "recommendations": recs})
		return
	}

	// Decide: APPROVE_DEPLOY | DISMISS
	var req struct {
		ID           string `json:"id"`
		Action       string `json:"action"` // APPROVE_DEPLOY | DISMISS
		DecisionNote string `json:"decision_note"`
	}
	if !candidateJSONBody(w, r, 32768, &req) {
		return
	}
	if !cutDraftUUID.MatchString(strings.TrimSpace(req.ID)) {
		http.Error(w, "Valid recommendation id required", http.StatusBadRequest)
		return
	}
	decision := strings.ToUpper(strings.TrimSpace(req.Action))
	if decision != "APPROVE_DEPLOY" && decision != "DISMISS" {
		http.Error(w, "action must be APPROVE_DEPLOY or DISMISS", http.StatusBadRequest)
		return
	}
	actor := resolveOperatorID(r, "factory_manager")

	var rec planTweakRecV64
	var rawPayload []byte
	err = tx.QueryRowContext(ctx, `
		SELECT id::text, trigger_type, trigger_ref, po_number, style_code, line_id,
		       title, action_type, action_payload, status
		FROM public.plan_tweak_recommendations_v64
		WHERE tenant_id=$1 AND id=$2::uuid`, tenant, strings.TrimSpace(req.ID),
	).Scan(&rec.ID, &rec.TriggerType, &rec.TriggerRef, &rec.PONumber, &rec.StyleCode, &rec.LineID,
		&rec.Title, &rec.ActionType, &rawPayload, &rec.Status)
	if err == sql.ErrNoRows {
		http.Error(w, "Recommendation not found", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "Failed to load recommendation: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if rec.Status != "PROPOSED" {
		http.Error(w, "Recommendation already "+rec.Status, http.StatusConflict)
		return
	}

	if decision == "DISMISS" {
		_, err = tx.ExecContext(ctx, `
			UPDATE public.plan_tweak_recommendations_v64
			SET status='DISMISSED', decided_by=$3, decision_note=$4, decided_at=clock_timestamp()
			WHERE tenant_id=$1 AND id=$2::uuid`, tenant, rec.ID, actor, strings.TrimSpace(req.DecisionNote))
		if err != nil {
			http.Error(w, "Dismiss failed: "+err.Error(), http.StatusInternalServerError)
			return
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"id": rec.ID, "status": "DISMISSED"})
		return
	}

	// APPROVE_DEPLOY: execute concrete live mutation in PostgreSQL!
	payload := map[string]any{}
	_ = json.Unmarshal(rawPayload, &payload)
	deploySummary := executeApprovedPlanTweakV64(ctx, tx, tenant, rec, payload, actor, strings.TrimSpace(req.DecisionNote))
	depBytes, _ := json.Marshal(deploySummary)

	_, err = tx.ExecContext(ctx, `
		UPDATE public.plan_tweak_recommendations_v64
		SET status='APPROVED_DEPLOYED', decided_by=$3, decision_note=$4,
		    deployed_result_json=$5::jsonb, decided_at=clock_timestamp()
		WHERE tenant_id=$1 AND id=$2::uuid`,
		tenant, rec.ID, actor, strings.TrimSpace(req.DecisionNote), string(depBytes))
	if err != nil {
		http.Error(w, "Failed to finalize deployment: "+err.Error(), http.StatusInternalServerError)
		return
	}

	appendInventoryLedgerEventV62(
		ctx, tx, tenant, "PLAN_TWEAK_DEPLOYED", rec.StyleCode, rec.LineID, "", rec.StyleCode, rec.PONumber,
		0, "PLAN", "FACTORY_OWNED", "MANUAL_COUNT", "", actor,
		fmt.Sprintf("Approved & deployed plan tweak [%s]: %s", rec.ActionType, rec.Title),
		deploySummary,
	)

	if err := tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusOK, map[string]any{
		"id":              rec.ID,
		"status":          "APPROVED_DEPLOYED",
		"deployed_result": deploySummary,
	})
}

func executeApprovedPlanTweakV64(ctx context.Context, tx *sql.Tx, tenant string, rec planTweakRecV64, p map[string]any, actor, note string) map[string]any {
	today := time.Now().Format("2006-01-02")
	strVal := func(k string) string {
		if v, ok := p[k]; ok && v != nil {
			return strings.TrimSpace(fmt.Sprintf("%v", v))
		}
		return ""
	}
	numVal := func(k string) float64 {
		if v, ok := p[k]; ok {
			switch n := v.(type) {
			case float64:
				return n
			case int:
				return float64(n)
			}
		}
		return 0
	}

	res := map[string]any{"action_type": rec.ActionType, "deployed_by": actor, "deployed_at": time.Now().UTC().Format(time.RFC3339)}

	switch rec.ActionType {
	case "BORROW_SOFT_LOCKED_MACHINE":
		spareID := strVal("spare_machine_id")
		targetLine := nonEmptyOr(strVal("target_line_id"), rec.LineID)
		if spareID != "" {
			_, _ = tx.ExecContext(ctx, `
				UPDATE public.machine_roster
				SET line_id=$3, status='ACTIVE', updated_at=clock_timestamp()
				WHERE tenant_id=$1 AND id=$2`, tenant, spareID, targetLine)
			res["reassigned_machine_id"] = spareID
			res["target_line_id"] = targetLine
			res["message"] = fmt.Sprintf("Machine %s reassigned to %s and set ACTIVE.", spareID, targetLine)
		}

	case "SUBSTITUTE_MACHINE_METHOD":
		obID := strVal("ob_id")
		fromCls := strVal("from_class")
		toType := nonEmptyOr(strVal("to_machine_type"), "SNLS")
		extraSAM := numVal("extra_sam")
		if extraSAM <= 0 {
			extraSAM = 0.25
		}
		if cutDraftUUID.MatchString(obID) {
			var opsBytes []byte
			var curStatus, styleCode, poNumber string
			if tx.QueryRowContext(ctx, `SELECT status, style_code, po_number, operations FROM public.operation_bulletins_v59 WHERE tenant_id=$1 AND id=$2::uuid`, tenant, obID).Scan(&curStatus, &styleCode, &poNumber, &opsBytes) == nil {
				var ops []operationBulletinOp
				if json.Unmarshal(opsBytes, &ops) == nil {
					patched := 0
					for i := range ops {
						if machineClassMatchesV64(ops[i].MachineType, fromCls) {
							ops[i].MachineType = toType
							ops[i].SAM = math.Round((ops[i].SAM+extraSAM)*100) / 100
							ops[i].Notes = strings.TrimSpace(ops[i].Notes + " [Substituted via Plan Tweak]")
							patched++
							break
						}
					}
					if patched > 0 {
						newOps, _ := json.Marshal(ops)
						if curStatus == "APPROVED" || curStatus == "IN_PRODUCTION" {
							// PRD Governance: Never mutate an approved bulletin in place; create a CHANGE_FOR_APPROVAL revision!
							var nextVer int
							_ = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(version_no), 0) + 1 FROM public.operation_bulletins_v59 WHERE tenant_id=$1 AND style_code=$2 AND po_number=$3`, tenant, styleCode, poNumber).Scan(&nextVer)
							if nextVer <= 0 {
								nextVer = 2
							}
							var revID string
							if err := tx.QueryRowContext(ctx, `
								INSERT INTO public.operation_bulletins_v59 (
									tenant_id, style_code, po_number, version_no, status,
									buyer, ref_no, size_range, description, fabric,
									shift_minutes, target_efficiency_pct, planned_target_per_day,
									operations, summary, prepared_by, valid_from, valid_to, allowed_duration_minutes, order_qty,
									factory_id, line_id, product_type_id, parent_approved_id, proposed_by, proposed_at, updated_at
								)
								SELECT
									tenant_id, style_code, po_number, $3, 'CHANGE_FOR_APPROVAL',
									buyer, ref_no, size_range, description, fabric,
									shift_minutes, target_efficiency_pct, planned_target_per_day,
									$4::jsonb, summary, prepared_by, valid_from, valid_to, allowed_duration_minutes, order_qty,
									COALESCE(factory_id, 'FAC-01'), COALESCE(line_id, 'LINE-01'), COALESCE(product_type_id, ''), id, $5, clock_timestamp(), clock_timestamp()
								FROM public.operation_bulletins_v59
								WHERE tenant_id=$1 AND id=$2::uuid
								RETURNING id::text`, tenant, obID, nextVer, string(newOps), actor).Scan(&revID); err == nil {
								appendOBAuditTrailTxV70(ctx, tx, tenant, "FAC-01", revID, "BULLETIN", revID, "PROPOSE_CHANGE", actor, []string{OBRoleIE}, map[string]any{"parent_approved_id": obID}, map[string]any{"new_machine_type": toType, "extra_sam": extraSAM}, "Proposed machine substitution on approved OB")
								createOBNotificationTxV70(ctx, tx, tenant, "FAC-01", OBRoleProductionManager, "", "CHANGE_PROPOSED", "WARN", revID,
									fmt.Sprintf("Change Proposed: %s v%d", styleCode, nextVer),
									fmt.Sprintf("Machine substitution (%s -> %s, +%.2f SAM) awaits Production Manager approval; approved bulletin remains active.", fromCls, toType, extraSAM))
								res["proposed_revision_id"] = revID
								res["approval_required"] = true
							}
						} else {
							_, _ = tx.ExecContext(ctx, `UPDATE public.operation_bulletins_v59 SET operations=$3::jsonb, updated_at=clock_timestamp() WHERE tenant_id=$1 AND id=$2::uuid`, tenant, obID, string(newOps))
						}
						res["patched_ops"] = patched
						res["new_machine_type"] = toType
						res["message"] = fmt.Sprintf("Substituted %d operation(s) in OB to %s (+%.2f SAM).", patched, toType, extraSAM)
					}
				}
			}
		}

	case "REBALANCE_CLUB_OPS", "FLOATER_REASSIGN", "ADJUST_TARGET_AND_OT":
		shiftDate := nonEmptyOr(strVal("shift_date"), today)
		lineID := nonEmptyOr(strVal("line_id"), nonEmptyOr(rec.LineID, "LINE-01"))
		poRef := nonEmptyOr(strVal("po_number"), nonEmptyOr(rec.PONumber, rec.StyleCode))
		ieTarget := int(numVal("ie_target_day"))
		if ieTarget <= 0 {
			ieTarget = 700
		}
		adjTarget := int(numVal("new_target_day"))
		if adjTarget <= 0 {
			adjTarget = int(numVal("fh_adjusted"))
		}
		if adjTarget <= 0 {
			adjTarget = int(math.Round(float64(ieTarget) * 0.94))
		}
		reason := "LINE_BALANCE"
		midDay := false
		if rec.ActionType == "ADJUST_TARGET_AND_OT" {
			reason = "OPERATOR_ABSENCE"
			midDay = true
		}
		entryKey := fmt.Sprintf("%s|%s|%s|SEWING", shiftDate, lineID, nonEmptyOr(poRef, "ACTIVE"))
		_, _ = tx.ExecContext(ctx, `
			INSERT INTO public.dpp_three_layer_v56 (
				tenant_id, entry_key, plan_date, line_id, po_id, stage,
				ie_default, fh_adjusted, actual_qty, reason_code, note, mid_day_override, updated_at
			) VALUES ($1,$2,$3::date,$4,$5,'SEWING',$6,$7,0,$8,$9,$10,clock_timestamp())
			ON CONFLICT (tenant_id, entry_key)
			DO UPDATE SET fh_adjusted=EXCLUDED.fh_adjusted, reason_code=EXCLUDED.reason_code,
			              note=EXCLUDED.note, mid_day_override=EXCLUDED.mid_day_override, updated_at=clock_timestamp()`,
			tenant, entryKey, shiftDate, lineID, nonEmptyOr(poRef, "ACTIVE"),
			ieTarget, adjTarget, reason, nonEmptyOr(note, rec.Title), midDay)
		res["dpp_entry_key"] = entryKey
		res["fh_adjusted"] = adjTarget
		res["message"] = fmt.Sprintf("Live 3-Layer DPP on %s updated to %d pcs/day (%s).", lineID, adjTarget, reason)

	case "SWITCH_APPROVED_VENDOR":
		spoID := strVal("supplier_po_id")
		newVendor := strVal("new_vendor")
		newCost := numVal("new_unit_cost")
		if cutDraftUUID.MatchString(spoID) && newVendor != "" {
			_, _ = tx.ExecContext(ctx, `
				UPDATE public.supplier_purchase_orders_v62
				SET supplier_name=$3, unit_cost=CASE WHEN $4 > 0 THEN $4 ELSE unit_cost END,
				    status='ORDERED', notes=COALESCE(notes,'') || ' [Vendor switched via Plan Tweak]', updated_at=clock_timestamp()
				WHERE tenant_id=$1 AND id=$2::uuid`, tenant, spoID, newVendor, newCost)
			res["supplier_po_id"] = spoID
			res["new_vendor"] = newVendor
			res["message"] = fmt.Sprintf("Supplier PO switched to approved vendor %s.", newVendor)
		}

	case "CONVERT_EXCESS_OVERRUN":
		sku := strVal("sku_code")
		extraPcs := int(numVal("extra_pcs"))
		if extraPcs < 1 {
			extraPcs = 100
		}
		_, _ = tx.ExecContext(ctx, `
			INSERT INTO public.ob_change_and_overrun_v62 (
				tenant_id, event_type, bulletin_id, style_code, po_number, sku_code,
				qty_delta, extra_pcs, cost_impact_usd, status, root_cause, created_by
			) VALUES ($1,'EXCESS_OVERRUN_REQUEST',$2,$3,$4,$5,0,$6,$7,'REQUESTED_FROM_BUYER',$8,$9)`,
			tenant, strVal("bulletin_id"), rec.StyleCode, rec.PONumber, sku,
			extraPcs, float64(extraPcs)*1.85, nonEmptyOr(note, rec.Title), actor)
		res["extra_pcs_requested"] = extraPcs
		res["message"] = fmt.Sprintf("Created buyer-consent over-run request for +%d extra pcs from surplus %s.", extraPcs, sku)

	case "RE_SEQUENCE_COLORWAY":
		entryKey := fmt.Sprintf("%s|%s|%s|CUTTING", today, nonEmptyOr(rec.LineID, "LINE-01"), nonEmptyOr(rec.PONumber, "ACTIVE"))
		_, _ = tx.ExecContext(ctx, `
			INSERT INTO public.dpp_three_layer_v56 (
				tenant_id, entry_key, plan_date, line_id, po_id, stage,
				ie_default, fh_adjusted, actual_qty, reason_code, note, mid_day_override, updated_at
			) VALUES ($1,$2,$3::date,$4,$5,'CUTTING',700,700,0,'PRIORITY_SHIFT',$6,true,clock_timestamp())
			ON CONFLICT (tenant_id, entry_key)
			DO UPDATE SET reason_code='PRIORITY_SHIFT', note=EXCLUDED.note, mid_day_override=true, updated_at=clock_timestamp()`,
			tenant, entryKey, today, nonEmptyOr(rec.LineID, "LINE-01"), nonEmptyOr(rec.PONumber, "ACTIVE"), nonEmptyOr(note, rec.Title))
		res["dpp_entry_key"] = entryKey
		res["message"] = "Colorway priority re-sequencing deployed to Cutting & Sewing schedule."
	}
	return res
}

func listRecommendationsV64(ctx context.Context, tx *sql.Tx, tenant string) ([]planTweakRecV64, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id::text, dedupe_key, trigger_type, trigger_ref, po_number, style_code, line_id,
		       title, summary, option_rank, action_type, action_payload,
		       profit_delta_usd, efficiency_delta_pct, delivery_days_delta, worker_happiness_delta,
		       rationale, status, decided_by, decision_note, COALESCE(deployed_result_json,'{}'::jsonb),
		       created_at, decided_at
		FROM public.plan_tweak_recommendations_v64
		WHERE tenant_id=$1
		ORDER BY (CASE WHEN status='PROPOSED' THEN 0 WHEN status='APPROVED_DEPLOYED' THEN 1 ELSE 2 END),
		         created_at DESC, option_rank ASC
		LIMIT 60`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []planTweakRecV64{}
	for rows.Next() {
		var r planTweakRecV64
		var pBytes, dBytes []byte
		var created time.Time
		var decided sql.NullTime
		if err := rows.Scan(
			&r.ID, &r.DedupeKey, &r.TriggerType, &r.TriggerRef, &r.PONumber, &r.StyleCode, &r.LineID,
			&r.Title, &r.Summary, &r.OptionRank, &r.ActionType, &pBytes,
			&r.ProfitDeltaUSD, &r.EfficiencyDeltaPct, &r.DeliveryDaysDelta, &r.WorkerHappinessDelta,
			&r.Rationale, &r.Status, &r.DecidedBy, &r.DecisionNote, &dBytes,
			&created, &decided,
		); err != nil {
			continue
		}
		r.ActionPayload = pBytes
		r.DeployedResult = dBytes
		r.CreatedAt = created.UTC().Format(time.RFC3339)
		if decided.Valid {
			r.DecidedAt = decided.Time.UTC().Format(time.RFC3339)
		}
		out = append(out, r)
	}
	return out, nil
}
