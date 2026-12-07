// Author: Sunil Jain, CyberinQ LLC
// Transactional costing lifecycle repository (S2 Draft -> Preview -> Replan -> Submit -> Decide -> Confirm).
package commercial

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/cyberinq/agiparel/services/edge-daemon/pkg/costing"
)

var ErrMatrixLineConflict = errors.New("ERR_V3_MATRIX_LINE_CONFLICT")

func nonZeroFloat(v, def float64) float64 {
	if v > 0 {
		return v
	}
	return def
}

func nonZeroInt(v, def int) int {
	if v > 0 {
		return v
	}
	return def
}

func nonEmptyOr(v, def string) string {
	if strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return def
}

func LoadOpenUPCs(ctx context.Context, tx *sql.Tx, tenant, buyerID string) (map[string]string, error) {
	out := map[string]string{}
	rows, err := tx.QueryContext(ctx, `
		SELECT m.upc, cs.po_ref
		FROM costing_order_matrix_lines_v52 m
		JOIN costing_sheets_v52 cs ON cs.tenant_id=m.tenant_id AND cs.id=m.sheet_id
		WHERE m.tenant_id=$1 AND m.buyer_id=$2 AND m.sheet_active=true`, tenant, buyerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var u, p string
		if err = rows.Scan(&u, &p); err != nil {
			return nil, err
		}
		out[u] = p
	}
	return out, rows.Err()
}

func LoadActiveCPM(ctx context.Context, tx *sql.Tx, tenant, unitID string) (float64, string, error) {
	var cpm float64
	var period string
	err := tx.QueryRowContext(ctx, `
		SELECT cpm::double precision, period_label
		FROM cost_rates_v52
		WHERE tenant_id=$1 AND unit_id=$2 AND active=true
		ORDER BY period_label DESC LIMIT 1`, tenant, unitID).Scan(&cpm, &period)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", ErrNotFound
	}
	return cpm, period, err
}

type DraftPersistInput struct {
	UnitID                    string
	BuyerID                   string
	StyleID                   string
	PORef                     string
	Currency                  string
	OrderDate                 time.Time
	RequestedShipDate         time.Time
	TentativeConfirmationDate time.Time
	QuoteValidUntil           time.Time
	Actor                     string
	Lines                     []costing.OrderMatrixLine
	ComputedBOM               []costing.BOMLineComputed
	CostLines                 []costing.CostLine
	OBID                      string
	OBVersion                 int
	TotalSAM                  float64
	CPM                       float64
	CPMPeriod                 string
	PriceSummary              costing.PriceSummary
	FXRateRef                 string
}

type DraftPersistResult struct {
	SheetID   string
	VersionID string
	VersionNo int
}

func PersistDraft(ctx context.Context, tx *sql.Tx, tenant string, in DraftPersistInput) (DraftPersistResult, error) {
	var res DraftPersistResult
	err := tx.QueryRowContext(ctx, `
		INSERT INTO costing_sheets_v52 (
			tenant_id, unit_id, buyer_id, style_id, po_ref, currency,
			order_date, requested_ship_date, tentative_confirmation_date, quote_valid_until,
			state, current_version_no, created_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'DRAFT',1,$11)
		ON CONFLICT (tenant_id, buyer_id, po_ref, style_id) DO UPDATE SET
			updated_at = clock_timestamp()
		RETURNING id::text, current_version_no`,
		tenant, in.UnitID, in.BuyerID, in.StyleID, in.PORef, nonEmptyOr(in.Currency, "USD"),
		in.OrderDate, in.RequestedShipDate, in.TentativeConfirmationDate, in.QuoteValidUntil, in.Actor).Scan(&res.SheetID, &res.VersionNo)
	if err != nil {
		return res, fmt.Errorf("upsert costing sheet: %w", err)
	}

	var isFrozen bool
	err = tx.QueryRowContext(ctx, `
		SELECT id::text, frozen FROM costing_versions_v52
		WHERE tenant_id=$1 AND sheet_id=$2::uuid AND version_no=$3`,
		tenant, res.SheetID, res.VersionNo).Scan(&res.VersionID, &isFrozen)
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRowContext(ctx, `
			INSERT INTO costing_versions_v52 (tenant_id, sheet_id, version_no, created_by)
			VALUES ($1,$2::uuid,$3,$4) RETURNING id::text`,
			tenant, res.SheetID, res.VersionNo, in.Actor).Scan(&res.VersionID)
	} else if err == nil && isFrozen {
		nextVer := res.VersionNo + 1
		err = tx.QueryRowContext(ctx, `
			INSERT INTO costing_versions_v52 (tenant_id, sheet_id, version_no, parent_version_no, change_reason, created_by)
			VALUES ($1,$2::uuid,$3,$4,'Revision after submission',$5) RETURNING id::text`,
			tenant, res.SheetID, nextVer, res.VersionNo, in.Actor).Scan(&res.VersionID)
		if err == nil {
			_, err = tx.ExecContext(ctx, `
				UPDATE costing_sheets_v52 SET current_version_no=$3, state='DRAFT', updated_at=clock_timestamp()
				WHERE tenant_id=$1 AND id=$2::uuid`, tenant, res.SheetID, nextVer)
			res.VersionNo = nextVer
		}
		if err == nil {
			_, err = tx.ExecContext(ctx, `
				UPDATE costing_order_matrix_lines_v52
				SET sheet_active = false
				WHERE tenant_id = $1 AND sheet_id = $2::uuid AND version_id <> $3::uuid AND sheet_active = true`,
				tenant, res.SheetID, res.VersionID)
		}
	}
	if err != nil {
		return res, fmt.Errorf("prepare costing version: %w", err)
	}

	if _, err = tx.ExecContext(ctx, `DELETE FROM costing_order_matrix_lines_v52 WHERE tenant_id=$1 AND version_id=$2::uuid`, tenant, res.VersionID); err != nil {
		return res, fmt.Errorf("clear prior matrix lines: %w", err)
	}
	for _, l := range in.Lines {
		_, err = tx.ExecContext(ctx, `
			INSERT INTO costing_order_matrix_lines_v52 (
				tenant_id, buyer_id, sheet_id, version_id, colour, size, upc, qty, created_by
			) VALUES ($1,$2,$3::uuid,$4::uuid,$5,$6,$7,$8,$9)`,
			tenant, in.BuyerID, res.SheetID, res.VersionID, strings.ToUpper(strings.TrimSpace(l.Colour)),
			strings.ToUpper(strings.TrimSpace(l.Size)), strings.TrimSpace(l.UPC), l.Qty, in.Actor)
		if err != nil {
			return res, fmt.Errorf("%w: %v", ErrMatrixLineConflict, err)
		}
	}

	if _, err = tx.ExecContext(ctx, `DELETE FROM costing_bom_lines_v52 WHERE tenant_id=$1 AND version_id=$2::uuid`, tenant, res.VersionID); err != nil {
		return res, fmt.Errorf("clear prior BOM lines: %w", err)
	}
	for _, b := range in.ComputedBOM {
		_, err = tx.ExecContext(ctx, `
			INSERT INTO costing_bom_lines_v52 (
				tenant_id, version_id, line_no, item_id, category, colour, supplier_id,
				consumption, uom, purchase_unit_multiple, wastage_pct, unit_price, price_currency,
				gross_qty, stock_snapshot_qty, stock_snapshot_at, net_qty, line_cost_per_pc, lead_time_days, created_by
			) VALUES ($1,$2::uuid,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20)`,
			tenant, res.VersionID, b.LineNo, b.ItemID, strings.ToUpper(b.Category), b.Colour, b.SupplierID,
			b.Consumption, b.UOM, nonZeroFloat(b.PurchaseUnitMultiple, 1), b.WastagePct, b.UnitPrice,
			nonEmptyOr(b.PriceCurrency, "USD"), b.GrossQty, b.AvailUnreservedStock, b.StockSnapshotAt,
			b.NetQty, b.LineCostPerPc, nonZeroInt(b.LeadTimeDays, 21), in.Actor)
		if err != nil {
			return res, fmt.Errorf("save BOM line: %w", err)
		}
	}

	if _, err = tx.ExecContext(ctx, `DELETE FROM costing_cost_lines_v52 WHERE tenant_id=$1 AND version_id=$2::uuid`, tenant, res.VersionID); err != nil {
		return res, fmt.Errorf("clear prior cost lines: %w", err)
	}
	for _, cl := range in.CostLines {
		cType := strings.ToUpper(strings.TrimSpace(cl.CostType))
		if cType == "PACKING" {
			cType = "PACKING_MATERIAL"
		}
		switch cType {
		case "WASH", "EMBELLISHMENT", "TESTING", "PACKING_MATERIAL", "RFID_TAGS", "FREIGHT", "OVERHEAD", "COMMISSION", "MARGIN", "OTHER":
		default:
			cType = "OTHER"
		}
		basis := strings.ToUpper(strings.TrimSpace(cl.Basis))
		if basis != "MANUAL" {
			basis = "RATE"
		}
		note := strings.TrimSpace(cl.Note)
		if basis == "MANUAL" && len(note) < 5 {
			note = "Manual commercial cost entry"
		}
		if _, err = tx.ExecContext(ctx, `
			INSERT INTO costing_cost_lines_v52 (
				tenant_id, version_id, cost_type, basis, rate_ref, amount_per_pc, note, created_by
			) VALUES ($1,$2::uuid,$3,$4,$5,$6,$7,$8)`,
			tenant, res.VersionID, cType, basis, strings.TrimSpace(cl.RateRef), cl.AmountPerPc, note, in.Actor); err != nil {
			return res, fmt.Errorf("save cost line: %w", err)
		}
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO costing_ob_pins_v52 (
			tenant_id, version_id, ob_id, ob_version, ob_state, total_sam, cpm_used, cpm_period, created_by
		) VALUES ($1,$2::uuid,$3,$4,'RELEASED',$5,$6,$7,$8)
		ON CONFLICT (tenant_id, version_id) DO UPDATE SET
			ob_id=EXCLUDED.ob_id, ob_version=EXCLUDED.ob_version, total_sam=EXCLUDED.total_sam,
			cpm_used=EXCLUDED.cpm_used, cpm_period=EXCLUDED.cpm_period`,
		tenant, res.VersionID, in.OBID, in.OBVersion, in.TotalSAM, in.CPM, in.CPMPeriod, in.Actor)
	if err != nil {
		return res, fmt.Errorf("pin OB version: %w", err)
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO costing_price_summaries_v52 (
			version_id, tenant_id, total_qty, material_pc, cm_pc, other_pc, overhead_pc,
			margin_pct, fob_pc, order_value, base_fob_pc, base_order_value, fx_rate_ref, fx_rate
		) VALUES ($1::uuid,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
		ON CONFLICT (version_id) DO UPDATE SET
			total_qty=EXCLUDED.total_qty, material_pc=EXCLUDED.material_pc, cm_pc=EXCLUDED.cm_pc,
			other_pc=EXCLUDED.other_pc, overhead_pc=EXCLUDED.overhead_pc, margin_pct=EXCLUDED.margin_pct,
			fob_pc=EXCLUDED.fob_pc, order_value=EXCLUDED.order_value, base_fob_pc=EXCLUDED.base_fob_pc,
			base_order_value=EXCLUDED.base_order_value, computed_at=clock_timestamp()`,
		res.VersionID, tenant, in.PriceSummary.TotalQty, in.PriceSummary.MaterialPerPc, in.PriceSummary.CMPerPc,
		in.PriceSummary.OtherPerPc, in.PriceSummary.OverheadPerPc, in.PriceSummary.MarginPct,
		in.PriceSummary.FOBPerPc, in.PriceSummary.OrderValue, in.PriceSummary.BaseFOBPerPc,
		in.PriceSummary.BaseOrderValue, nonEmptyOr(in.FXRateRef, "SPOT"), in.PriceSummary.FXRate)
	if err != nil {
		return res, fmt.Errorf("save price summary: %w", err)
	}

	if _, err = tx.ExecContext(ctx, `
		UPDATE costing_preview_runs_v52 SET is_stale=true, stale_reason='Inputs modified after preview'
		WHERE tenant_id=$1 AND version_id=$2::uuid AND is_stale=false`, tenant, res.VersionID); err != nil {
		return res, fmt.Errorf("invalidate stale preview runs: %w", err)
	}
	return res, nil
}

func normalizeGradeKey(raw string) string {
	g := strings.ToUpper(strings.TrimSpace(raw))
	g = strings.TrimPrefix(g, "GRADE_")
	g = strings.TrimPrefix(g, "GRADE ")
	if g == "" {
		return "B"
	}
	return g
}

type PreviewContext struct {
	SheetID               string
	UnitID                string
	OrderDate             time.Time
	ShipDate              time.Time
	TotalQty              int
	HeldMinutes           int
	BlockedMachines       map[string]int
	BlockedOps            map[string]int
	BOMLines              []costing.BOMLineComputed
	OwnedMachines         map[string]int
	PoolOperators         map[string]int
	DailyAvailableMinutes int
	DailyCommittedMinutes int
}

func LoadPreviewContext(ctx context.Context, tx *sql.Tx, tenant, versionID string, obOps []costing.OBOperation, fallbackMachines map[string]int) (PreviewContext, error) {
	out := PreviewContext{
		BlockedMachines: map[string]int{},
		BlockedOps:      map[string]int{},
		BOMLines:        []costing.BOMLineComputed{},
		OwnedMachines:   fallbackMachines,
		PoolOperators:   map[string]int{},
	}
	err := tx.QueryRowContext(ctx, `
		SELECT cs.id::text, cs.unit_id, cs.order_date, cs.requested_ship_date, ps.total_qty
		FROM costing_versions_v52 cv
		JOIN costing_sheets_v52 cs ON cs.tenant_id=cv.tenant_id AND cs.id=cv.sheet_id
		JOIN costing_price_summaries_v52 ps ON ps.tenant_id=cv.tenant_id AND ps.version_id=cv.id
		WHERE cv.tenant_id=$1 AND cv.id=$2::uuid`, tenant, versionID).Scan(&out.SheetID, &out.UnitID, &out.OrderDate, &out.ShipDate, &out.TotalQty)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrNotFound
	}
	if err != nil {
		return out, err
	}

	if err = tx.QueryRowContext(ctx, `
		SELECT COALESCE(MAX(day_total), 0) FROM (
			SELECT hold_date, SUM(held_minutes)::int AS day_total
			FROM costing_capacity_holds_v52
			WHERE tenant_id=$1 AND unit_id=$2 AND sheet_id <> $3::uuid
			  AND status='HELD' AND hold_until >= CURRENT_DATE
			GROUP BY hold_date
		) q`, tenant, out.UnitID, out.SheetID).Scan(&out.HeldMinutes); err != nil {
		return out, err
	}

	opMachType := make(map[string]string, len(obOps))
	opSkill := make(map[string]string, len(obOps))
	for _, op := range obOps {
		opMachType[op.OperationID] = strings.ToUpper(strings.TrimSpace(op.MachineTypeID))
		opSkill[op.OperationID] = normalizeGradeKey(op.SkillGrade)
	}
	if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_ob_blocks`); spErr == nil {
		obRows, obErr := tx.QueryContext(ctx, `
			SELECT a.operation_id,
			       UPPER(TRIM(COALESCE(mr.canonical_class, ''))),
			       UPPER(TRIM(COALESCE(w.skill_grade, ''))),
			       COUNT(DISTINCT a.machine_no)::int,
			       COUNT(DISTINCT a.operator_id)::int,
			       COALESCE(SUM(CASE WHEN a.block_to >= a.block_from
			           THEN (GREATEST(0, a.target_qty - a.completed_qty) * a.sam) / GREATEST(1, (a.block_to - a.block_from + 1))
			           ELSE 0 END), 0)::double precision
			FROM ob_assignments_v52 a
			LEFT JOIN machine_roster mr ON mr.tenant_id = a.tenant_id AND (mr.id = a.machine_id OR mr.station_id = a.machine_no)
			LEFT JOIN workers w ON w.tenant_id = a.tenant_id AND w.id = a.operator_id
			WHERE a.tenant_id=$1 AND a.unit_id=$2 AND a.status='ASSIGNED'
			GROUP BY a.operation_id, UPPER(TRIM(COALESCE(mr.canonical_class, ''))), UPPER(TRIM(COALESCE(w.skill_grade, '')))`, tenant, out.UnitID)
		if obErr == nil {
			var committedMin float64
			for obRows.Next() {
				var opID, mrCls, wGrade string
				var bM, bO int
				var dayMin float64
				if obRows.Scan(&opID, &mrCls, &wGrade, &bM, &bO, &dayMin) == nil {
					mt := mrCls
					if mt == "" {
						mt = opMachType[opID]
					}
					if mt != "" {
						out.BlockedMachines[mt] += bM
					}
					sk := ""
					if wGrade != "" {
						sk = normalizeGradeKey(wGrade)
					} else {
						sk = opSkill[opID]
					}
					if sk != "" {
						out.BlockedOps[sk] += bO
					}
					committedMin += dayMin
				}
			}
			obRows.Close()
			out.DailyCommittedMinutes = int(math.Ceil(committedMin))
		} else {
			_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_ob_blocks`)
		}
		_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_ob_blocks`)
	}

	bomRows, err := tx.QueryContext(ctx, `
		SELECT line_no, item_id, category, supplier_id, consumption::double precision, uom,
		       wastage_pct::double precision, unit_price::double precision, gross_qty::double precision,
		       stock_snapshot_qty::double precision, stock_snapshot_at, net_qty::double precision,
		       line_cost_per_pc::double precision, COALESCE(lead_time_days, 21)
		FROM costing_bom_lines_v52 WHERE tenant_id=$1 AND version_id=$2::uuid ORDER BY line_no`, tenant, versionID)
	if err != nil {
		return out, err
	}
	for bomRows.Next() {
		var b costing.BOMLineComputed
		if err = bomRows.Scan(&b.LineNo, &b.ItemID, &b.Category, &b.SupplierID, &b.Consumption, &b.UOM,
			&b.WastagePct, &b.UnitPrice, &b.GrossQty, &b.AvailUnreservedStock, &b.StockSnapshotAt,
			&b.NetQty, &b.LineCostPerPc, &b.LeadTimeDays); err != nil {
			bomRows.Close()
			return out, err
		}
		out.BOMLines = append(out.BOMLines, b)
	}
	if err = bomRows.Err(); err != nil {
		bomRows.Close()
		return out, err
	}
	bomRows.Close()

	if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_mach_roster`); spErr == nil {
		dbMach := map[string]int{}
		if mRows, mErr := tx.QueryContext(ctx, `
			SELECT UPPER(TRIM(canonical_class)), COUNT(*)::int
			FROM machine_roster
			WHERE tenant_id=$1 AND UPPER(COALESCE(status,'ACTIVE')) NOT IN ('BREAKDOWN','DOWN','MAINTENANCE','RETIRED')
			GROUP BY UPPER(TRIM(canonical_class))`, tenant); mErr == nil {
			for mRows.Next() {
				var mt string
				var cnt int
				if mRows.Scan(&mt, &cnt) == nil && mt != "" {
					dbMach[mt] = cnt
				}
			}
			mRows.Close()
		} else {
			_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_mach_roster`)
		}
		_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_mach_roster`)
		if len(dbMach) > 0 {
			out.OwnedMachines = dbMach
		}
	}

	shiftMinutes := 480
	if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_shift_hours`); spErr == nil {
		var hrsStr string
		if qErr := tx.QueryRowContext(ctx, `
			SELECT value_text FROM factory_fact_events_v65b
			WHERE tenant_id=$1 AND field_key='calendar.shift_hours' AND review_state='CONFIRMED'
			ORDER BY revision DESC LIMIT 1`, tenant).Scan(&hrsStr); qErr == nil {
			if hrs, pErr := strconv.ParseFloat(strings.TrimSpace(hrsStr), 64); pErr == nil && hrs > 0 && hrs <= 24 {
				shiftMinutes = int(math.Round(hrs * 60.0))
			}
		} else {
			_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_shift_hours`)
		}
		_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_shift_hours`)
	}

	if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_workers_pool`); spErr == nil {
		totalWorkers := 0
		if wRows, wErr := tx.QueryContext(ctx, `
			SELECT COALESCE(skill_grade, 'B') FROM workers WHERE tenant_id=$1`, tenant); wErr == nil {
			for wRows.Next() {
				var g string
				if wRows.Scan(&g) == nil {
					out.PoolOperators[normalizeGradeKey(g)]++
					totalWorkers++
				}
			}
			wRows.Close()
		} else {
			_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_workers_pool`)
		}
		_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_workers_pool`)
		if totalWorkers > 0 {
			out.DailyAvailableMinutes = totalWorkers * shiftMinutes
		}
	}
	return out, nil
}

func SavePreviewRun(ctx context.Context, tx *sql.Tx, tenant, sheetID, versionID string, prevIn costing.PreviewInput, prevRes costing.PreviewResult) (string, error) {
	snapJSON, err := json.Marshal(prevIn)
	if err != nil {
		return "", err
	}
	reasonsJSON, err := json.Marshal(prevRes.Reasons)
	if err != nil {
		return "", err
	}
	var runID string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO costing_preview_runs_v52 (
			tenant_id, version_id, input_snapshot_hash, input_snapshot, verdict, reasons,
			latest_plan_cut_date, sewing_start_date, sewing_end_date, finishing_end_date,
			earliest_feasible_ex_factory, slack_days, is_stale
		) VALUES ($1,$2::uuid,$3,$4::jsonb,$5,$6::jsonb,$7,$8,$9,$10,$11,$12,false)
		RETURNING id::text`,
		tenant, versionID, prevRes.InputSnapshotHash, string(snapJSON), string(prevRes.Verdict),
		string(reasonsJSON), prevRes.LatestPlanCutDate, prevRes.SewingStartDate, prevRes.SewingEndDate,
		prevRes.FinishingEndDate, prevRes.EarliestFeasibleExFactory, prevRes.SlackDays).Scan(&runID)
	if err != nil {
		return "", err
	}
	_, err = tx.ExecContext(ctx, `
		UPDATE costing_sheets_v52 SET state='PREVIEWED', updated_at=clock_timestamp()
		WHERE tenant_id=$1 AND id=$2::uuid AND state='DRAFT'`, tenant, sheetID)
	return runID, err
}

func InsertReplan(ctx context.Context, tx *sql.Tx, tenant, sheetID, triggerKind string, participants []string, changes any, reason string) (string, error) {
	bPart, err := json.Marshal(participants)
	if err != nil {
		return "", err
	}
	bChg, err := json.Marshal(changes)
	if err != nil {
		return "", err
	}
	var id string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO costing_replan_records_v52 (tenant_id, sheet_id, trigger_kind, participants, changes, reason)
		VALUES ($1,$2::uuid,$3,$4::jsonb,$5::jsonb,$6) RETURNING id::text`,
		tenant, sheetID, nonEmptyOr(triggerKind, "AMBER"), string(bPart), string(bChg), strings.TrimSpace(reason)).Scan(&id)
	return id, err
}

type SubmitContext struct {
	SheetID      string
	OBState      string
	Verdict      string
	IsStale      bool
	ReplanReason string
}

func LoadSubmitContext(ctx context.Context, tx *sql.Tx, tenant, versionID string) (SubmitContext, error) {
	var out SubmitContext
	err := tx.QueryRowContext(ctx, `
		SELECT cv.sheet_id::text, ob.ob_state, pr.verdict, pr.is_stale
		FROM costing_versions_v52 cv
		JOIN costing_ob_pins_v52 ob ON ob.tenant_id=cv.tenant_id AND ob.version_id=cv.id
		JOIN LATERAL (
			SELECT verdict, is_stale FROM costing_preview_runs_v52
			WHERE tenant_id=cv.tenant_id AND version_id=cv.id
			ORDER BY run_at DESC LIMIT 1
		) pr ON true
		WHERE cv.tenant_id=$1 AND cv.id=$2::uuid`, tenant, versionID).Scan(&out.SheetID, &out.OBState, &out.Verdict, &out.IsStale)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrNotFound
	}
	if err != nil {
		return out, err
	}
	err = tx.QueryRowContext(ctx, `
		SELECT reason FROM costing_replan_records_v52
		WHERE tenant_id=$1 AND sheet_id=$2::uuid
		ORDER BY recorded_at DESC LIMIT 1`, tenant, out.SheetID).Scan(&out.ReplanReason)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	return out, nil
}

func FreezeAndSubmit(ctx context.Context, tx *sql.Tx, tenant, sheetID, versionID string) error {
	if _, err := tx.ExecContext(ctx, `UPDATE costing_versions_v52 SET frozen=true WHERE tenant_id=$1 AND id=$2::uuid`, tenant, versionID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE costing_sheets_v52 SET state='SUBMITTED', updated_at=clock_timestamp() WHERE tenant_id=$1 AND id=$2::uuid`, tenant, sheetID)
	return err
}

func RecordDecision(ctx context.Context, tx *sql.Tx, tenant, versionID, approverID, decision, reason, device string) (string, error) {
	var sheetID, unitID string
	var verNo, totalQty int
	var tentDate, sewStart, sewEnd time.Time
	var totalSAM float64
	err := tx.QueryRowContext(ctx, `
		SELECT cs.id::text, cs.unit_id, cv.version_no, cs.tentative_confirmation_date,
		       ps.total_qty, ob.total_sam, pr.sewing_start_date, pr.sewing_end_date
		FROM costing_versions_v52 cv
		JOIN costing_sheets_v52 cs ON cs.tenant_id=cv.tenant_id AND cs.id=cv.sheet_id
		JOIN costing_price_summaries_v52 ps ON ps.tenant_id=cv.tenant_id AND ps.version_id=cv.id
		JOIN costing_ob_pins_v52 ob ON ob.tenant_id=cv.tenant_id AND ob.version_id=cv.id
		JOIN LATERAL (
			SELECT sewing_start_date, sewing_end_date FROM costing_preview_runs_v52
			WHERE tenant_id=cv.tenant_id AND version_id=cv.id ORDER BY run_at DESC LIMIT 1
		) pr ON true
		WHERE cv.tenant_id=$1 AND cv.id=$2::uuid`, tenant, versionID).Scan(&sheetID, &unitID, &verNo, &tentDate, &totalQty, &totalSAM, &sewStart, &sewEnd)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}

	if _, err = tx.ExecContext(ctx, `
		INSERT INTO costing_approvals_v52 (tenant_id, version_id, approval_level, approver_id, decision, reason, device)
		VALUES ($1,$2::uuid,1,$3,$4,$5,$6)`,
		tenant, versionID, approverID, decision, strings.TrimSpace(reason), nonEmptyOr(device, "DESKTOP")); err != nil {
		return "", err
	}

	newState := "REJECTED"
	if decision == "APPROVED" {
		newState = "QUOTED"
		days := int(sewEnd.Sub(sewStart).Hours()/24) + 1
		if days < 1 {
			days = 1
		}
		dailyMin := int((float64(totalQty) * totalSAM) / float64(days))
		for d := 0; d < days; d++ {
			if _, err = tx.ExecContext(ctx, `
				INSERT INTO costing_capacity_holds_v52 (
					tenant_id, sheet_id, version_no, unit_id, hold_date, held_minutes, hold_until, status
				) VALUES ($1,$2::uuid,$3,$4,$5,$6,$7,'HELD')`,
				tenant, sheetID, verNo, unitID, sewStart.AddDate(0, 0, d), dailyMin, tentDate); err != nil {
				return "", err
			}
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE costing_sheets_v52 SET state=$3, updated_at=clock_timestamp() WHERE tenant_id=$1 AND id=$2::uuid`, tenant, sheetID, newState); err != nil {
		return "", err
	}
	return newState, nil
}

type ConfirmResult struct {
	BaselineID string
	PORef      string
	Payload    []byte
}

var ErrPreviewStale = errors.New("ERR_FR13_PREVIEW_STALE_RERUN_BEFORE_CONFIRM")

func ConfirmVersion(ctx context.Context, tx *sql.Tx, tenant, versionID string) (ConfirmResult, error) {
	var out ConfirmResult
	var sheetID, styleID, buyerID, runID, verdict string
	var isStale bool
	var fobPc, orderVal, matPc, cmPc float64
	var totalQty int
	err := tx.QueryRowContext(ctx, `
		SELECT cs.id::text, cs.po_ref, cs.style_id, cs.buyer_id, pr.id::text, pr.verdict, pr.is_stale,
		       ps.fob_pc::double precision, ps.order_value::double precision,
		       ps.material_pc::double precision, ps.cm_pc::double precision, ps.total_qty
		FROM costing_versions_v52 cv
		JOIN costing_sheets_v52 cs ON cs.tenant_id=cv.tenant_id AND cs.id=cv.sheet_id
		JOIN costing_price_summaries_v52 ps ON ps.tenant_id=cv.tenant_id AND ps.version_id=cv.id
		JOIN LATERAL (
			SELECT id, verdict, is_stale FROM costing_preview_runs_v52
			WHERE tenant_id=cv.tenant_id AND version_id=cv.id ORDER BY run_at DESC LIMIT 1
		) pr ON true
		WHERE cv.tenant_id=$1 AND cv.id=$2::uuid AND cs.state='QUOTED'`, tenant, versionID).Scan(
		&sheetID, &out.PORef, &styleID, &buyerID, &runID, &verdict, &isStale, &fobPc, &orderVal, &matPc, &cmPc, &totalQty)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrNotFound
	}
	if err != nil {
		return out, err
	}
	if isStale {
		return out, ErrPreviewStale
	}

	payload, err := json.Marshal(map[string]any{
		"po_ref": out.PORef, "style_id": styleID, "buyer_id": buyerID, "total_qty": totalQty,
		"costed_fob_pc": fobPc, "costed_order_value": orderVal, "costed_material_pc": matPc,
		"costed_cm_pc": cmPc, "verdict": verdict,
	})
	if err != nil {
		return out, err
	}
	out.Payload = payload

	err = tx.QueryRowContext(ctx, `
		INSERT INTO planning_baselines_v52 (tenant_id, po_id, sheet_id, version_id, run_id, payload)
		VALUES ($1,$2,$3::uuid,$4::uuid,$5::uuid,$6::jsonb)
		RETURNING id::text`, tenant, out.PORef, sheetID, versionID, runID, string(payload)).Scan(&out.BaselineID)
	if err != nil {
		return out, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE costing_capacity_holds_v52 SET status='CONVERTED', updated_at=clock_timestamp() WHERE tenant_id=$1 AND sheet_id=$2::uuid AND status='HELD'`, tenant, sheetID); err != nil {
		return out, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE costing_order_matrix_lines_v52 SET sheet_active=false WHERE tenant_id=$1 AND sheet_id=$2::uuid`, tenant, sheetID); err != nil {
		return out, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE costing_sheets_v52 SET state='CONFIRMED', updated_at=clock_timestamp() WHERE tenant_id=$1 AND id=$2::uuid`, tenant, sheetID); err != nil {
		return out, err
	}
	return out, nil
}
