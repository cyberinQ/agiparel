// Author: Sunil Jain, CyberinQ LLC
// Domain repository for Cut-SOP-2 frozen targets, control tower board, and 4-point roll inspections.
// All methods accept an active tenant-scoped *sql.Tx to preserve PostgreSQL RLS.
package cutting

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/cyberinq/agiparel/services/edge-daemon/pkg/cutting/sop2"
)

var (
	ErrNotFound    = errors.New("cutting: record not found")
	ErrStaleSource = errors.New("FROZEN_TARGET_STALE_SOURCE_ORDER_CHANGE_CONTROL_REQUIRED")
	ErrSKUDiverged = errors.New("FROZEN_TARGET_SKU_SOURCE_DIVERGENCE")
	ErrIncomplete  = errors.New("FROZEN_TARGET_INCOMPLETE")
)

type TargetLineInput struct {
	Color       string
	Size        string
	OrderedQty  int64
	MinExtraBP  int64
	MaxExtraBP  int64
	MinExtraPcs int64
	MaxExtraPcs int64
	Target      int64
}

type InsertTargetVersionInput struct {
	IntakeID      string
	POMinExtraBP  int64
	POMaxExtraBP  int64
	POMinExtraPcs int64
	POMaxExtraPcs int64
	GroupByShade  bool
	ColourOrder   []string
	SourceHash    string
	RequestKey    string
	RequestHash   string
	ActorNote     string
	Reason        string
	Lines         []TargetLineInput
}

type BoardData struct {
	IntakeID      string
	PONumber      string
	Style         string
	TargetVersion int
	TargetID      string
	Lines         []map[string]any
	Alerts        []string
}

type RollPassport struct {
	FabricSKU      string
	ShadeBand      string
	TicketLengthMM int64
}

type InsertInspectionInput struct {
	RollID         string
	PolicySKU      string
	PolicyRevision int
	TicketLengthMM int64
	ActualLengthMM int64
	UsableWidthMM  int64
	Shade          string
	WidthSamplesMM []int64
	Defects        any
	DefectPoints   int64
	Decision       string
	Reasons        []string
	InspectedBy    string
}

func ResolveCutLimits(ctx context.Context, tx *sql.Tx, tenant, intake string, buyer map[string]int64, buyerTotal int64) (map[string]int64, int64, bool, error) {
	var schemaAvailable bool
	if err := tx.QueryRowContext(ctx, `SELECT to_regclass('public.cut_sop2_target_versions_v46') IS NOT NULL`).Scan(&schemaAvailable); err != nil {
		return nil, 0, false, err
	}
	if !schemaAvailable {
		return buyer, buyerTotal, false, nil
	}
	var frozenID, sourceHash string
	err := tx.QueryRowContext(ctx, `
		SELECT id::text, source_order_sha256
		FROM cut_sop2_target_versions_v46
		WHERE tenant_id=$1 AND intake_id=$2
		ORDER BY version DESC LIMIT 1`, tenant, intake).Scan(&frozenID, &sourceHash)
	if errors.Is(err, sql.ErrNoRows) {
		return buyer, buyerTotal, false, nil
	}
	if err != nil {
		return nil, 0, false, err
	}
	var currentHash string
	if err = tx.QueryRowContext(ctx, `SELECT source_sha256 FROM order_intakes_v5 WHERE tenant_id=$1 AND id=$2`, tenant, intake).Scan(&currentHash); err != nil {
		return nil, 0, false, err
	}
	if currentHash != sourceHash {
		return nil, 0, false, ErrStaleSource
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT color_code, size_code, ordered_qty, frozen_target
		FROM cut_sop2_target_skus_v46
		WHERE tenant_id=$1 AND target_id=$2::uuid`, tenant, frozenID)
	if err != nil {
		return nil, 0, false, err
	}
	defer rows.Close()

	allowed := map[string]int64{}
	var total int64
	for rows.Next() {
		var c, z string
		var ordered, target int64
		if err = rows.Scan(&c, &z, &ordered, &target); err != nil {
			return nil, 0, false, err
		}
		k := c + "\x00" + z
		if buyer[k] != ordered || target < ordered || target < 1 {
			return nil, 0, false, ErrSKUDiverged
		}
		allowed[k] = target
		total += target
	}
	if err = rows.Err(); err != nil {
		return nil, 0, false, err
	}
	if len(allowed) != len(buyer) || total < buyerTotal {
		return nil, 0, false, ErrIncomplete
	}
	return allowed, total, true, nil
}

func FindTargetReplay(ctx context.Context, tx *sql.Tx, tenant, requestKey string) (string, string, bool, error) {
	var replayID, oldHash string
	err := tx.QueryRowContext(ctx, `
		SELECT id::text, request_sha256
		FROM cut_sop2_target_versions_v46
		WHERE tenant_id=$1 AND request_key=$2`, tenant, requestKey).Scan(&replayID, &oldHash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, err
	}
	return replayID, oldHash, true, nil
}

func CountTargetVersions(ctx context.Context, tx *sql.Tx, tenant, intakeID string) (int, error) {
	var versions int
	err := tx.QueryRowContext(ctx, `
		SELECT count(*)::int FROM cut_sop2_target_versions_v46
		WHERE tenant_id=$1 AND intake_id=$2`, tenant, intakeID).Scan(&versions)
	return versions, err
}

func LoadOrderForTargets(ctx context.Context, tx *sql.Tx, tenant, intakeID string) (string, string, map[string]int64, error) {
	var sourceHash, status string
	err := tx.QueryRowContext(ctx, `
		SELECT source_sha256, status FROM order_intakes_v5
		WHERE tenant_id=$1 AND id=$2`, tenant, intakeID).Scan(&sourceHash, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil, ErrNotFound
	}
	if err != nil {
		return "", "", nil, err
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT color_code, size_code, ordered_qty
		FROM order_intake_skus_v5
		WHERE tenant_id=$1 AND intake_id=$2`, tenant, intakeID)
	if err != nil {
		return "", "", nil, err
	}
	defer rows.Close()
	ordered := map[string]int64{}
	for rows.Next() {
		var color, size string
		var qty int64
		if err = rows.Scan(&color, &size, &qty); err != nil {
			return "", "", nil, err
		}
		ordered[color+"\x00"+size] += qty
	}
	return sourceHash, status, ordered, rows.Err()
}

func LoadDraftPlannedBySKU(ctx context.Context, tx *sql.Tx, tenant, intakeID string) (map[string]int64, error) {
	rows, err := tx.QueryContext(ctx, `
		WITH pos_counts AS (
			SELECT tenant_id, lay_draft_id, color_code, size_code, COUNT(*)::bigint AS pos_mult
			FROM cut_lay_positions_v8
			GROUP BY tenant_id, lay_draft_id, color_code, size_code
		)
		SELECT pc.color_code, pc.size_code, COALESCE(SUM(d.reported_plies * pc.pos_mult), 0)::bigint
		FROM cut_lay_drafts_v8 d
		JOIN pos_counts pc ON pc.tenant_id=d.tenant_id AND pc.lay_draft_id=d.id
		WHERE d.tenant_id=$1 AND d.intake_id=$2
		  AND d.revision=(SELECT max(x.revision) FROM cut_lay_drafts_v8 x WHERE x.tenant_id=d.tenant_id AND x.intake_id=d.intake_id AND x.cut_no=d.cut_no)
		GROUP BY pc.color_code, pc.size_code`, tenant, intakeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var c, z string
		var n int64
		if err = rows.Scan(&c, &z, &n); err != nil {
			return nil, err
		}
		out[c+"\x00"+z] = n
	}
	return out, rows.Err()
}

func InsertTargetVersion(ctx context.Context, tx *sql.Tx, tenant string, in InsertTargetVersionInput) (string, error) {
	colourOrderJSON, _ := json.Marshal(in.ColourOrder)
	var id string
	err := tx.QueryRowContext(ctx, `
		INSERT INTO cut_sop2_target_versions_v46(
			tenant_id, intake_id, version, po_min_extra_bp, po_max_extra_bp,
			po_min_extra_pcs, po_max_extra_pcs, group_by_shade, colour_order,
			source_order_sha256, request_key, request_sha256, actor_note, reason
		) VALUES($1,$2,1,$3,$4,$5,$6,$7,$8::jsonb,$9,$10,$11,$12,$13)
		RETURNING id::text`,
		tenant, in.IntakeID, in.POMinExtraBP, in.POMaxExtraBP,
		in.POMinExtraPcs, in.POMaxExtraPcs, in.GroupByShade, string(colourOrderJSON),
		in.SourceHash, in.RequestKey, in.RequestHash, in.ActorNote, in.Reason).Scan(&id)
	if err != nil {
		return "", err
	}
	for _, line := range in.Lines {
		if _, err = tx.ExecContext(ctx, `
			INSERT INTO cut_sop2_target_skus_v46(
				tenant_id, target_id, color_code, size_code, ordered_qty,
				min_extra_bp, max_extra_bp, min_extra_pcs, max_extra_pcs, frozen_target
			) VALUES($1,$2::uuid,$3,$4,$5,$6,$7,$8,$9,$10)`,
			tenant, id, line.Color, line.Size, line.OrderedQty,
			line.MinExtraBP, line.MaxExtraBP, line.MinExtraPcs, line.MaxExtraPcs, line.Target); err != nil {
			return "", err
		}
	}
	return id, nil
}

func LoadControlTowerBoard(ctx context.Context, tx *sql.Tx, tenant, intakeID string) (BoardData, error) {
	out := BoardData{IntakeID: intakeID, Lines: []map[string]any{}, Alerts: []string{}}
	if err := tx.QueryRowContext(ctx, `SELECT po_number, style_code FROM order_intakes_v5 WHERE tenant_id=$1 AND id=$2`, tenant, intakeID).Scan(&out.PONumber, &out.Style); err != nil {
		return out, err
	}
	err := tx.QueryRowContext(ctx, `
		SELECT id::text, version FROM cut_sop2_target_versions_v46
		WHERE tenant_id=$1 AND intake_id=$2 ORDER BY version DESC LIMIT 1`, tenant, intakeID).Scan(&out.TargetID, &out.TargetVersion)
	if errors.Is(err, sql.ErrNoRows) {
		out.TargetID = ""
		out.TargetVersion = 0
	} else if err != nil {
		return out, err
	}

	targetMap := map[string]int64{}
	if out.TargetID != "" {
		rows, e := tx.QueryContext(ctx, `
			SELECT color_code, size_code, frozen_target
			FROM cut_sop2_target_skus_v46
			WHERE tenant_id=$1 AND target_id=$2::uuid`, tenant, out.TargetID)
		if e != nil {
			return out, e
		}
		for rows.Next() {
			var c, z string
			var n int64
			if e = rows.Scan(&c, &z, &n); e != nil {
				break
			}
			targetMap[c+"\x00"+z] = n
		}
		if x := rows.Err(); e == nil {
			e = x
		}
		rows.Close()
		if e != nil {
			return out, e
		}
	}

	type quantities struct{ Planned, Reported, Signed int64 }
	qmap := map[string]*quantities{}
	rows, err := tx.QueryContext(ctx, `
		WITH pos_counts AS (
			SELECT tenant_id, lay_draft_id, color_code, size_code, COUNT(*)::bigint AS pos_mult
			FROM cut_lay_positions_v8
			GROUP BY tenant_id, lay_draft_id, color_code, size_code
		),
		latest_drafts AS (
			SELECT d.*
			FROM cut_lay_drafts_v8 d
			WHERE d.tenant_id=$1 AND d.intake_id=$2
			  AND d.revision=(SELECT MAX(x.revision) FROM cut_lay_drafts_v8 x WHERE x.tenant_id=d.tenant_id AND x.intake_id=d.intake_id AND x.cut_no=d.cut_no)
		)
		SELECT
			pc.color_code,
			pc.size_code,
			COALESCE(SUM(d.reported_plies * pc.pos_mult), 0)::bigint,
			COALESCE(SUM(CASE WHEN s.id IS NOT NULL THEN s.reported_actual_plies * pc.pos_mult ELSE 0 END), 0)::bigint,
			COALESCE(SUM(CASE WHEN rel.id IS NOT NULL THEN s.reported_actual_plies * pc.pos_mult ELSE 0 END), 0)::bigint
		FROM latest_drafts d
		JOIN pos_counts pc ON pc.tenant_id=d.tenant_id AND pc.lay_draft_id=d.id
		LEFT JOIN cut_spread_reports_v8 s ON s.tenant_id=d.tenant_id AND s.lay_draft_id=d.id
		LEFT JOIN cut_sewing_releases_v8 rel ON rel.tenant_id=s.tenant_id AND rel.spread_report_id=s.id
		GROUP BY pc.color_code, pc.size_code`, tenant, intakeID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var c, z string
		var n quantities
		if err = rows.Scan(&c, &z, &n.Planned, &n.Reported, &n.Signed); err != nil {
			break
		}
		qmap[c+"\x00"+z] = &n
	}
	if x := rows.Err(); err == nil {
		err = x
	}
	rows.Close()
	if err != nil {
		return out, err
	}

	baseRows, err := tx.QueryContext(ctx, `
		SELECT color_code, size_code, sum(ordered_qty)::bigint
		FROM order_intake_skus_v5
		WHERE tenant_id=$1 AND intake_id=$2
		GROUP BY color_code, size_code ORDER BY color_code, size_code`, tenant, intakeID)
	if err != nil {
		return out, err
	}
	for baseRows.Next() {
		var c, z string
		var n int64
		if err = baseRows.Scan(&c, &z, &n); err != nil {
			break
		}
		k := c + "\x00" + z
		q := qmap[k]
		if q == nil {
			q = &quantities{}
		}
		entry := map[string]any{
			"color_code": c, "size_code": z, "buyer_ordered": n,
			"draft_planned": q.Planned, "operator_reported": q.Reported,
			"signed_released_equivalent": q.Signed,
		}
		if q.Planned > q.Reported {
			out.Alerts = append(out.Alerts, "CUT_DRAFT_AWAITING_SPREAD:"+c+":"+z)
		}
		if q.Reported > q.Signed {
			out.Alerts = append(out.Alerts, "SPREAD_AWAITING_SIGNED_RELEASE:"+c+":"+z)
		}
		if out.TargetID != "" {
			target := targetMap[k]
			entry["frozen_target"] = target
			entry["balance_after_signed_release"] = target - q.Signed
			entry["draft_remaining"] = target - q.Planned
			if q.Planned > target {
				out.Alerts = append(out.Alerts, "DRAFT_OVER_TARGET:"+c+":"+z)
			}
			if q.Signed > target {
				out.Alerts = append(out.Alerts, "SIGNED_RELEASE_OVER_TARGET:"+c+":"+z)
			}
		}
		out.Lines = append(out.Lines, entry)
	}
	if x := baseRows.Err(); err == nil {
		err = x
	}
	baseRows.Close()
	if err != nil {
		return out, err
	}

	// SOP-2 §10.3 System Alerts (all 8 mandatory conditions)
	var overdueSchedules, lowLineStock, plyVariances, blockedIssues, reconDiffs, sewingChanges, rejectedRolls, tagMismatches int
	_ = tx.QueryRowContext(ctx, `SELECT COUNT(*)::int FROM cut_sop2_schedule_versions_v46 WHERE tenant_id=$1 AND COALESCE(plan_date, factory_date) < CURRENT_DATE AND status IN ('PROPOSED', 'FROZEN')`, tenant).Scan(&overdueSchedules)
	if overdueSchedules > 0 {
		out.Alerts = append(out.Alerts, fmt.Sprintf("CUT_MISSED_CUT_READY_DATE:%d", overdueSchedules))
	}
	_ = tx.QueryRowContext(ctx, `SELECT COUNT(*)::int FROM cut_sop2_line_stock_v55 WHERE tenant_id=$1 AND intake_id=$2 AND available_pcs < min_stock_pcs`, tenant, intakeID).Scan(&lowLineStock)
	if lowLineStock > 0 {
		out.Alerts = append(out.Alerts, fmt.Sprintf("LINE_CUT_STOCK_BELOW_MINIMUM:%d", lowLineStock))
	}
	_ = tx.QueryRowContext(ctx, `SELECT COUNT(*)::int FROM cut_spread_reports_v8 s JOIN cut_lay_drafts_v8 d ON d.tenant_id=s.tenant_id AND d.id=s.lay_draft_id WHERE d.tenant_id=$1 AND d.intake_id=$2 AND s.reported_actual_plies <> d.reported_plies`, tenant, intakeID).Scan(&plyVariances)
	if plyVariances > 0 {
		out.Alerts = append(out.Alerts, fmt.Sprintf("ACTUAL_PLIES_DIFFER_FROM_PLANNED:%d", plyVariances))
	}
	_ = tx.QueryRowContext(ctx, `SELECT COUNT(*)::int FROM cut_sop2_bundle_issues_v54 WHERE tenant_id=$1 AND intake_id=$2 AND event_kind='BLOCKED'`, tenant, intakeID).Scan(&blockedIssues)
	if blockedIssues > 0 {
		out.Alerts = append(out.Alerts, fmt.Sprintf("INCOMPLETE_BUNDLE_ISSUE_BLOCKED:%d", blockedIssues))
	}
	_ = tx.QueryRowContext(ctx, `SELECT COUNT(*)::int FROM cut_sop2_material_reconciliations_v46 WHERE tenant_id=$1 AND intake_id=$2 AND NOT balanced`, tenant, intakeID).Scan(&reconDiffs)
	if reconDiffs > 0 {
		out.Alerts = append(out.Alerts, fmt.Sprintf("FABRIC_RECONCILIATION_VARIANCE:%d", reconDiffs))
	}
	_ = tx.QueryRowContext(ctx, `SELECT COUNT(*)::int FROM cut_sop2_change_requests_v46 WHERE tenant_id=$1 AND intake_id=$2 AND plan_kind='SEWING_PLAN' AND status='PENDING'`, tenant, intakeID).Scan(&sewingChanges)
	if sewingChanges > 0 {
		out.Alerts = append(out.Alerts, fmt.Sprintf("SEWING_PLAN_CHANGE_AFFECTS_CUT:%d", sewingChanges))
	}
	_ = tx.QueryRowContext(ctx, `SELECT COUNT(*)::int FROM cut_sop2_roll_inspections_v46 i WHERE i.tenant_id=$1 AND i.decision='REJECTED' AND NOT EXISTS (SELECT 1 FROM cut_sop2_roll_overrides_v54 o WHERE o.tenant_id=i.tenant_id AND o.inspection_id=i.id)`, tenant).Scan(&rejectedRolls)
	if rejectedRolls > 0 {
		out.Alerts = append(out.Alerts, fmt.Sprintf("ROLL_REJECTED_OVER_40_PTS:%d", rejectedRolls))
	}
	_ = tx.QueryRowContext(ctx, `SELECT COUNT(*)::int FROM cut_sop2_nfc_handovers_v55 WHERE tenant_id=$1 AND (delta_cards <> 0 OR delta_uhf <> 0)`, tenant).Scan(&tagMismatches)
	if tagMismatches > 0 {
		out.Alerts = append(out.Alerts, fmt.Sprintf("NFC_UHF_RETURN_COUNT_MISMATCH:%d", tagMismatches))
	}

	return out, nil
}

func ListRollInspections(ctx context.Context, tx *sql.Tx, tenant, rollID string) ([]map[string]any, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id::text, decision, policy_sku, policy_revision, usable_width_mm, points, reasons, measured_at
		FROM cut_sop2_roll_inspections_v46
		WHERE tenant_id=$1 AND roll_id=$2
		ORDER BY measured_at DESC LIMIT 30`, tenant, rollID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries := []map[string]any{}
	for rows.Next() {
		var id, state, sku string
		var version int
		var width, points int64
		var raw []byte
		var at time.Time
		if err = rows.Scan(&id, &state, &sku, &version, &width, &points, &raw, &at); err != nil {
			return nil, err
		}
		var reasons []string
		_ = json.Unmarshal(raw, &reasons)
		entries = append(entries, map[string]any{
			"id": id, "decision": state, "fabric_sku": sku, "policy_revision": version,
			"usable_width_mm": width, "points": points, "reasons": reasons, "measured_at": at,
		})
	}
	return entries, rows.Err()
}

func LoadRollPassport(ctx context.Context, tx *sql.Tx, tenant, rollID string) (RollPassport, error) {
	var r RollPassport
	err := tx.QueryRowContext(ctx, `
		SELECT factory_sku, shade_band, (original_length_m*1000)::bigint
		FROM store_rolls WHERE tenant_id=$1 AND id=$2`, tenant, rollID).Scan(&r.FabricSKU, &r.ShadeBand, &r.TicketLengthMM)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

func LoadInspectionPolicy(ctx context.Context, tx *sql.Tx, tenant, fabricSKU string) (int, sop2.InspectionPolicy, error) {
	var rev int
	var policy sop2.InspectionPolicy
	err := tx.QueryRowContext(ctx, `
		SELECT revision, min_width_mm, max_defect_points, max_length_loss_bp, width_samples, relax_hours
		FROM cut_sop2_inspection_policies_v46
		WHERE tenant_id=$1 AND fabric_sku=$2
		ORDER BY revision DESC LIMIT 1`, tenant, fabricSKU).Scan(
		&rev, &policy.MinUsableWidthMM, &policy.MaxDefectPoints, &policy.MaxLengthLossBP, &policy.RequiredSamples, &policy.RequiredRelaxHours)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, policy, ErrNotFound
	}
	return rev, policy, err
}

func InsertRollInspection(ctx context.Context, tx *sql.Tx, tenant string, in InsertInspectionInput) (string, error) {
	widths, _ := json.Marshal(in.WidthSamplesMM)
	defects, _ := json.Marshal(in.Defects)
	reasons, _ := json.Marshal(in.Reasons)
	var id string
	err := tx.QueryRowContext(ctx, `
		INSERT INTO cut_sop2_roll_inspections_v46(
			tenant_id, roll_id, policy_sku, policy_revision, ticket_length_mm, measured_length_mm,
			usable_width_mm, shade, measurements, defects, points, decision, reasons, inspected_by
		) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9::jsonb,$10::jsonb,$11,$12,$13::jsonb,$14)
		RETURNING id::text`,
		tenant, in.RollID, in.PolicySKU, in.PolicyRevision, in.TicketLengthMM, in.ActualLengthMM,
		in.UsableWidthMM, in.Shade, string(widths), string(defects), in.DefectPoints, in.Decision,
		string(reasons), in.InspectedBy).Scan(&id)
	return id, err
}
