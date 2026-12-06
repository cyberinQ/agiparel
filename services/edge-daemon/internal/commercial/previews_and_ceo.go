// Author: Sunil Jain, CyberinQ LLC
// Repository methods for costing P1/P2 previews, scenarios, sampling TNA, OCR variance, and CEO 6-stage sync.
package commercial

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/cyberinq/agiparel/services/edge-daemon/pkg/costing"
)

func LoadOrderMatrix(ctx context.Context, tx *sql.Tx, tenant, versionID string) ([]costing.OrderMatrixLine, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT colour, size, upc, qty
		FROM costing_order_matrix_lines_v52
		WHERE tenant_id=$1 AND version_id=$2::uuid`, tenant, versionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	matrix := []costing.OrderMatrixLine{}
	for rows.Next() {
		var m costing.OrderMatrixLine
		if err = rows.Scan(&m.Colour, &m.Size, &m.UPC, &m.Qty); err != nil {
			return nil, err
		}
		matrix = append(matrix, m)
	}
	return matrix, rows.Err()
}

func SaveCutTagPreview(ctx context.Context, tx *sql.Tx, tenant, versionID string, rule costing.CutPreviewRule, res costing.CutTagPreviewResult) error {
	bWarn, err := json.Marshal(res.Warnings)
	if err != nil {
		return err
	}
	bBrk, err := json.Marshal(res.Breakdown)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO costing_cut_previews_v53 (
			tenant_id, version_id, allowance_pct, min_extra_pcs, max_extra_pcs, max_plies,
			bundle_size, cut_parts_per_garment, total_order_qty, total_cut_qty,
			estimated_cuts, estimated_bundles, garment_rfid_tags, bundle_rfid_tags, total_rfid_tags,
			warnings, breakdown, computed_at
		) VALUES ($1,$2::uuid,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16::jsonb,$17::jsonb,clock_timestamp())
		ON CONFLICT (tenant_id, version_id) DO UPDATE SET
			allowance_pct=EXCLUDED.allowance_pct, min_extra_pcs=EXCLUDED.min_extra_pcs,
			max_extra_pcs=EXCLUDED.max_extra_pcs, total_cut_qty=EXCLUDED.total_cut_qty,
			estimated_cuts=EXCLUDED.estimated_cuts, estimated_bundles=EXCLUDED.estimated_bundles,
			garment_rfid_tags=EXCLUDED.garment_rfid_tags, bundle_rfid_tags=EXCLUDED.bundle_rfid_tags,
			total_rfid_tags=EXCLUDED.total_rfid_tags, warnings=EXCLUDED.warnings,
			breakdown=EXCLUDED.breakdown, computed_at=clock_timestamp()`,
		tenant, versionID, rule.AllowancePct, rule.MinExtraPcs, rule.MaxExtraPcs, rule.MaxPlies,
		rule.BundleSize, rule.CutPartsPerGarment, res.TotalOrderQty, res.TotalCutQty,
		res.EstimatedCuts, res.EstimatedBundles, res.GarmentRFIDTags, res.BundleRFIDTags,
		res.TotalRFIDTags, string(bWarn), string(bBrk))
	return err
}

func SaveCartonPlan(ctx context.Context, tx *sql.Tx, tenant, versionID string, res costing.CartonPlanResult) error {
	bGaps, err := json.Marshal(res.Gaps)
	if err != nil {
		return err
	}
	bLines, err := json.Marshal(res.Lines)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO costing_carton_plans_v53 (
			tenant_id, version_id, assortment_mode, total_order_qty, packed_qty,
			declared_cartons, computed_cartons, total_cbm, total_gross_weight_kg,
			total_carton_cost, is_complete, gaps, lines, computed_at
		) VALUES ($1,$2::uuid,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12::jsonb,$13::jsonb,clock_timestamp())
		ON CONFLICT (tenant_id, version_id) DO UPDATE SET
			assortment_mode=EXCLUDED.assortment_mode, packed_qty=EXCLUDED.packed_qty,
			declared_cartons=EXCLUDED.declared_cartons, computed_cartons=EXCLUDED.computed_cartons,
			total_cbm=EXCLUDED.total_cbm, total_gross_weight_kg=EXCLUDED.total_gross_weight_kg,
			total_carton_cost=EXCLUDED.total_carton_cost, is_complete=EXCLUDED.is_complete,
			gaps=EXCLUDED.gaps, lines=EXCLUDED.lines, computed_at=clock_timestamp()`,
		tenant, versionID, res.AssortmentMode, res.TotalOrderQty, res.PackedQty,
		res.DeclaredCartons, res.ComputedCartons, res.TotalCBM, res.TotalGrossWeightKG,
		res.TotalCartonCost, res.IsComplete, string(bGaps), string(bLines))
	return err
}

func ListScenarios(ctx context.Context, tx *sql.Tx, tenant, sheetID string) ([]map[string]any, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id::text, version_no, scenario_slot, name, parameters, is_quoted, created_at
		FROM costing_scenarios_v52
		WHERE tenant_id=$1 AND sheet_id=$2::uuid
		ORDER BY version_no DESC, scenario_slot ASC`, tenant, sheetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, name string
		var verNo, slot int
		var rawParams []byte
		var quoted bool
		var created time.Time
		if err = rows.Scan(&id, &verNo, &slot, &name, &rawParams, &quoted, &created); err != nil {
			return nil, err
		}
		var params any
		if err = json.Unmarshal(rawParams, &params); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{
			"id": id, "version_no": verNo, "scenario_slot": slot,
			"name": name, "parameters": params, "is_quoted": quoted, "created_at": created,
		})
	}
	return out, rows.Err()
}

type ScenarioUpsertInput struct {
	SheetID      string
	VersionNo    int
	ScenarioSlot int
	Name         string
	Parameters   any
	IsQuoted     bool
	Actor        string
}

func UpsertScenario(ctx context.Context, tx *sql.Tx, tenant string, in ScenarioUpsertInput) (string, error) {
	verNo := nonZeroInt(in.VersionNo, 1)
	if in.IsQuoted {
		if _, err := tx.ExecContext(ctx, `
			UPDATE costing_scenarios_v52 SET is_quoted=false
			WHERE tenant_id=$1 AND sheet_id=$2::uuid AND version_no=$3`,
			tenant, in.SheetID, verNo); err != nil {
			return "", err
		}
	}
	bParams, err := json.Marshal(in.Parameters)
	if err != nil {
		return "", err
	}
	var id string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO costing_scenarios_v52 (
			tenant_id, sheet_id, version_no, scenario_slot, name, parameters, is_quoted, created_by
		) VALUES ($1,$2::uuid,$3,$4,$5,$6::jsonb,$7,$8)
		ON CONFLICT (tenant_id, sheet_id, version_no, scenario_slot) DO UPDATE SET
			name=EXCLUDED.name, parameters=EXCLUDED.parameters, is_quoted=EXCLUDED.is_quoted
		RETURNING id::text`,
		tenant, in.SheetID, verNo, in.ScenarioSlot,
		nonEmptyOr(in.Name, "Scenario"), string(bParams), in.IsQuoted, in.Actor).Scan(&id)
	return id, err
}

func LoadSamplingTNADates(ctx context.Context, tx *sql.Tx, tenant, versionID string) (time.Time, time.Time, error) {
	var ordDate, cutDate time.Time
	err := tx.QueryRowContext(ctx, `
		SELECT cs.order_date, pr.latest_plan_cut_date
		FROM costing_versions_v52 cv
		JOIN costing_sheets_v52 cs ON cs.tenant_id=cv.tenant_id AND cs.id=cv.sheet_id
		JOIN LATERAL (
			SELECT latest_plan_cut_date FROM costing_preview_runs_v52
			WHERE tenant_id=cv.tenant_id AND version_id=cv.id ORDER BY run_at DESC LIMIT 1
		) pr ON true
		WHERE cv.tenant_id=$1 AND cv.id=$2::uuid`, tenant, versionID).Scan(&ordDate, &cutDate)
	if errors.Is(err, sql.ErrNoRows) {
		return ordDate, cutDate, ErrNotFound
	}
	return ordDate, cutDate, err
}

func SaveSamplingTNA(ctx context.Context, tx *sql.Tx, tenant, versionID string, ordDate, cutDate time.Time, tna costing.SamplingTNAResult) error {
	bMiles, err := json.Marshal(tna.Milestones)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO costing_sampling_tna_v53 (
			tenant_id, version_id, order_date, plan_cut_date, milestones, has_past_or_pre_order_flag, computed_at
		) VALUES ($1,$2::uuid,$3,$4,$5::jsonb,$6,clock_timestamp())
		ON CONFLICT (tenant_id, version_id) DO UPDATE SET
			order_date=EXCLUDED.order_date, plan_cut_date=EXCLUDED.plan_cut_date,
			milestones=EXCLUDED.milestones, has_past_or_pre_order_flag=EXCLUDED.has_past_or_pre_order_flag,
			computed_at=clock_timestamp()`,
		tenant, versionID, ordDate, cutDate, string(bMiles), tna.HasPastOrPreOrderFlags)
	return err
}

func ListOCRVariances(ctx context.Context, tx *sql.Tx, tenant string) ([]map[string]any, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT po_id, costed_qty, actual_shipped_qty, costed_sam::double precision,
		       actual_avg_sam::double precision, cm_variance_pct::double precision,
		       material_variance_pct::double precision, schedule_variance_days, shipped_on_time, recorded_at
		FROM costing_ocr_actuals_v53
		WHERE tenant_id=$1 ORDER BY recorded_at DESC LIMIT 100`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var po string
		var cQty, aQty, schedDays int
		var cSAM, aSAM, cmVar, matVar float64
		var onTime bool
		var recAt time.Time
		if err = rows.Scan(&po, &cQty, &aQty, &cSAM, &aSAM, &cmVar, &matVar, &schedDays, &onTime, &recAt); err != nil {
			return nil, err
		}
		items = append(items, map[string]any{
			"po_id": po, "costed_qty": cQty, "actual_shipped_qty": aQty,
			"costed_sam": cSAM, "actual_avg_sam": aSAM, "cm_variance_pct": cmVar,
			"material_variance_pct": matVar, "schedule_variance_days": schedDays,
			"shipped_on_time": onTime, "recorded_at": recAt,
		})
	}
	return items, rows.Err()
}

type OCRBaseline struct {
	BaselineID  string
	CostedQty   int
	CostedSAM   float64
	CostedCMPc  float64
	CostedMatPc float64
	QuotedShip  time.Time
}

func LoadOCRBaseline(ctx context.Context, tx *sql.Tx, tenant, poID string) (OCRBaseline, error) {
	var b OCRBaseline
	err := tx.QueryRowContext(ctx, `
		SELECT pb.id::text, ps.total_qty, ob.total_sam::double precision,
		       ps.cm_pc::double precision, ps.material_pc::double precision, cs.requested_ship_date
		FROM planning_baselines_v52 pb
		JOIN costing_sheets_v52 cs ON cs.tenant_id=pb.tenant_id AND cs.id=pb.sheet_id
		JOIN costing_price_summaries_v52 ps ON ps.tenant_id=pb.tenant_id AND ps.version_id=pb.version_id
		JOIN costing_ob_pins_v52 ob ON ob.tenant_id=pb.tenant_id AND ob.version_id=pb.version_id
		WHERE pb.tenant_id=$1 AND pb.po_id=$2`, tenant, poID).Scan(
		&b.BaselineID, &b.CostedQty, &b.CostedSAM, &b.CostedCMPc, &b.CostedMatPc, &b.QuotedShip)
	if errors.Is(err, sql.ErrNoRows) {
		return b, ErrNotFound
	}
	return b, err
}

func UpsertOCRActual(ctx context.Context, tx *sql.Tx, tenant, poID, baseID string, v costing.OCRActualVariance) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO costing_ocr_actuals_v53 (
			tenant_id, po_id, baseline_id, costed_qty, actual_shipped_qty, costed_sam, actual_avg_sam,
			costed_cm_total, actual_cm_total, costed_material_total, actual_material_total,
			quoted_ex_factory, actual_ex_factory, cm_variance_pct, material_variance_pct,
			schedule_variance_days, shipped_on_time
		) VALUES ($1,$2,$3::uuid,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)
		ON CONFLICT (tenant_id, po_id) DO UPDATE SET
			actual_shipped_qty=EXCLUDED.actual_shipped_qty, actual_avg_sam=EXCLUDED.actual_avg_sam,
			actual_cm_total=EXCLUDED.actual_cm_total, actual_material_total=EXCLUDED.actual_material_total,
			actual_ex_factory=EXCLUDED.actual_ex_factory, cm_variance_pct=EXCLUDED.cm_variance_pct,
			material_variance_pct=EXCLUDED.material_variance_pct, schedule_variance_days=EXCLUDED.schedule_variance_days,
			shipped_on_time=EXCLUDED.shipped_on_time, recorded_at=clock_timestamp()`,
		tenant, poID, baseID, v.CostedQty, v.ActualShippedQty, v.CostedSAM, v.ActualAvgSAM,
		v.CostedCMTotal, v.ActualCMTotal, v.CostedMaterialTotal, v.ActualMaterialTotal,
		v.QuotedExFactory, v.ActualExFactory, v.CMVariancePct, v.MaterialVariancePct,
		v.ScheduleVarianceDay, v.ShippedOnTime)
	return err
}

func RecordFactorySyncEvent(ctx context.Context, tx *sql.Tx, tenant, factoryID, eventID, streamName, aggregateID, payloadJSON string, occ time.Time) (bool, error) {
	res, err := tx.ExecContext(ctx, `
		INSERT INTO cloud_sync_outbox_v53 (
			event_id, tenant_id, factory_id, stream_name, aggregate_id, payload, occurred_at, synced_at
		) VALUES ($1::uuid,$2,$3,$4,$5,$6::jsonb,$7,clock_timestamp())
		ON CONFLICT (event_id) DO NOTHING`,
		eventID, tenant, factoryID, nonEmptyOr(streamName, "SHOPFLOOR"), aggregateID, payloadJSON, occ)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func UpsertFactorySyncStatus(ctx context.Context, tx *sql.Tx, tenant, factoryID, factoryName string, accepted int) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO cloud_sync_factory_status_v53 (
			tenant_id, factory_id, factory_name, last_sync_at, pending_events, last_batch_count, sync_status
		) VALUES ($1,$2,$3,clock_timestamp(),0,$4,'HEALTHY')
		ON CONFLICT (tenant_id, factory_id) DO UPDATE SET
			factory_name=EXCLUDED.factory_name, last_sync_at=clock_timestamp(),
			pending_events=0, last_batch_count=EXCLUDED.last_batch_count, sync_status='HEALTHY'`,
		tenant, factoryID, nonEmptyOr(factoryName, factoryID), accepted)
	return err
}

func UpdateStageShortfallReason(ctx context.Context, tx *sql.Tx, tenant, factoryID, poID, planDate, stage, reasonCode, note, recordedBy string) (int64, error) {
	res, err := tx.ExecContext(ctx, `
		UPDATE factory_stage_daily_plan_v53
		SET shortfall_reason_code=$6, shortfall_note=$7, shortfall_recorded_by=$8, updated_at=clock_timestamp()
		WHERE tenant_id=$1 AND factory_id=$2 AND po_id=$3 AND plan_date=$4::date AND stage=$5`,
		tenant, factoryID, poID, planDate, stage, reasonCode, note, recordedBy)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

type StageDailyPlanInput struct {
	FactoryID           string
	FactoryName         string
	POID                string
	BuyerID             string
	StyleID             string
	PlanDate            string
	Stage               string
	PlannedQty          int
	ActualQty           int
	ShortfallReasonCode string
	ShortfallNote       string
	RecordedBy          string
}

func UpsertStageDailyPlan(ctx context.Context, tx *sql.Tx, tenant string, in StageDailyPlanInput) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO factory_stage_daily_plan_v53 (
			tenant_id, factory_id, factory_name, po_id, buyer_id, style_id, plan_date,
			stage, planned_qty, actual_qty, shortfall_reason_code, shortfall_note, shortfall_recorded_by, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7::date,$8,$9,$10,$11,$12,$13,clock_timestamp())
		ON CONFLICT (tenant_id, factory_id, po_id, plan_date, stage) DO UPDATE SET
			planned_qty=EXCLUDED.planned_qty, actual_qty=EXCLUDED.actual_qty,
			shortfall_reason_code=EXCLUDED.shortfall_reason_code,
			shortfall_note=EXCLUDED.shortfall_note,
			shortfall_recorded_by=EXCLUDED.shortfall_recorded_by,
			updated_at=clock_timestamp()`,
		tenant, in.FactoryID, nonEmptyOr(in.FactoryName, in.FactoryID), in.POID,
		in.BuyerID, in.StyleID, in.PlanDate, in.Stage,
		in.PlannedQty, in.ActualQty, in.ShortfallReasonCode, in.ShortfallNote, in.RecordedBy)
	return err
}

func LoadCEOSixStageBoard(ctx context.Context, tx *sql.Tx, tenant string) ([]map[string]any, []map[string]any, error) {
	freshness := []map[string]any{}
	fRows, err := tx.QueryContext(ctx, `
		SELECT factory_id, factory_name, last_sync_at, pending_events, sync_status
		FROM cloud_sync_factory_status_v53
		WHERE tenant_id=$1 ORDER BY factory_id ASC`, tenant)
	if err != nil {
		return nil, nil, err
	}
	for fRows.Next() {
		var fID, fName, status string
		var lastSync time.Time
		var pending int
		if err = fRows.Scan(&fID, &fName, &lastSync, &pending, &status); err != nil {
			fRows.Close()
			return nil, nil, err
		}
		freshness = append(freshness, map[string]any{
			"factory_id": fID, "factory_name": fName,
			"last_sync_at": lastSync, "pending_events": pending,
			"sync_status": status, "is_stale_over_15m": time.Since(lastSync) > 15*time.Minute,
		})
	}
	if err = fRows.Err(); err != nil {
		fRows.Close()
		return nil, nil, err
	}
	fRows.Close()

	sRows, err := tx.QueryContext(ctx, `
		SELECT factory_id, factory_name, po_id, buyer_id, style_id, plan_date::text,
		       stage, planned_qty, actual_qty, (actual_qty - planned_qty) AS variance_qty,
		       shortfall_reason_code, shortfall_note, shortfall_recorded_by
		FROM factory_stage_daily_plan_v53
		WHERE tenant_id=$1
		ORDER BY plan_date DESC, factory_id ASC, po_id ASC,
		         CASE stage
		           WHEN 'RAW_MATERIAL_ARRIVAL' THEN 1
		           WHEN 'CUTTING' THEN 2
		           WHEN 'SEWING' THEN 3
		           WHEN 'FINISHING' THEN 4
		           WHEN 'PACKING' THEN 5
		           WHEN 'SHIPMENT' THEN 6
		           ELSE 7
		         END`, tenant)
	if err != nil {
		return nil, nil, err
	}
	defer sRows.Close()
	stages := []map[string]any{}
	for sRows.Next() {
		var fID, fName, po, buyer, style, pDate, stg, rCode, rNote, rBy string
		var pQty, aQty, vQty int
		if err = sRows.Scan(&fID, &fName, &po, &buyer, &style, &pDate, &stg, &pQty, &aQty, &vQty, &rCode, &rNote, &rBy); err != nil {
			return nil, nil, err
		}
		stages = append(stages, map[string]any{
			"factory_id": fID, "factory_name": fName, "po_id": po, "buyer_id": buyer,
			"style_id": style, "plan_date": pDate, "stage": stg,
			"planned_qty": pQty, "actual_qty": aQty, "variance_qty": vQty,
			"shortfall_reason_code": rCode, "shortfall_note": rNote, "shortfall_recorded_by": rBy,
		})
	}
	return freshness, stages, sRows.Err()
}
