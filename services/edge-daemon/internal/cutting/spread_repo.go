// Author: Sunil Jain, CyberinQ LLC
// Domain repository for cutting spread reports, signed issue attributions, and bundle scan witnesses.
// All methods accept an active tenant-scoped *sql.Tx to preserve PostgreSQL RLS.
package cutting

import (
	"context"
	"database/sql"
	"errors"
)

type SpreadDraftHeader struct {
	IntakeID  string
	CutNo     int
	PONumber  string
	FabricSKU string
	ShadeBand string
}

type SpreadReceiptRow struct {
	ReportID               string
	DraftID                string
	RequestKey             string
	InputSHA256            string
	ActualPlies            int
	MeasuredMarkerLengthMM int64
	ConsumptionMM          int64
	SnapshotSHA            string
	State                  string
	CreatedAt              string
	ScannedBundles         int
	TotalBundles           int
}

type SpreadAllocationInsert struct {
	IssueID     string
	AllocatedMM int64
}

type EligibleIssueRow struct {
	IssueID                   string
	RollID                    string
	IssuedMM                  int64
	AlreadyAttributedMM       int64
	AvailableForAttributionMM int64
}

func LoadLaySnapshot(ctx context.Context, tx *sql.Tx, tenant, draftID string) ([]byte, string, error) {
	var raw []byte
	var sha string
	err := tx.QueryRowContext(ctx, `
		SELECT s.snapshot, s.snapshot_sha256
		FROM cut_lay_snapshots_v8 s
		WHERE s.tenant_id=$1 AND s.lay_draft_id=$2::uuid`, tenant, draftID).Scan(&raw, &sha)
	return raw, sha, err
}

func LoadDraftHeaderForSpread(ctx context.Context, tx *sql.Tx, tenant, draftID string) (SpreadDraftHeader, error) {
	var h SpreadDraftHeader
	err := tx.QueryRowContext(ctx, `
		SELECT d.intake_id, d.cut_no, o.po_number, d.fabric_sku, d.shade_band
		FROM cut_lay_drafts_v8 d
		JOIN order_intakes_v5 o ON o.tenant_id=d.tenant_id AND o.id=d.intake_id
		WHERE d.tenant_id=$1 AND d.id=$2::uuid`, tenant, draftID).Scan(
		&h.IntakeID, &h.CutNo, &h.PONumber, &h.FabricSKU, &h.ShadeBand)
	if errors.Is(err, sql.ErrNoRows) {
		return h, ErrNotFound
	}
	return h, err
}

func FindSpreadReplay(ctx context.Context, tx *sql.Tx, tenant, requestKey string) (SpreadReceiptRow, bool, error) {
	var r SpreadReceiptRow
	err := tx.QueryRowContext(ctx, `
		SELECT id::text, lay_draft_id::text, request_key, input_sha256,
		       reported_actual_plies, measured_marker_length_mm, reported_consumption_mm,
		       draft_snapshot_sha256, state, created_at::text
		FROM cut_spread_reports_v8
		WHERE tenant_id=$1 AND request_key=$2`, tenant, requestKey).Scan(
		&r.ReportID, &r.DraftID, &r.RequestKey, &r.InputSHA256,
		&r.ActualPlies, &r.MeasuredMarkerLengthMM, &r.ConsumptionMM,
		&r.SnapshotSHA, &r.State, &r.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return r, false, nil
	}
	if err != nil {
		return r, false, err
	}
	return r, true, nil
}

func CountSpreadReportsForDraft(ctx context.Context, tx *sql.Tx, tenant, draftID string) (int, error) {
	var existing int
	err := tx.QueryRowContext(ctx, `
		SELECT count(*) FROM cut_spread_reports_v8
		WHERE tenant_id=$1 AND lay_draft_id=$2::uuid`, tenant, draftID).Scan(&existing)
	return existing, err
}

func CheckIssueMatchAndAttribution(ctx context.Context, tx *sql.Tx, tenant, issueID, intakeID, po string, cutNo int, fabric, shade string) (bool, int64, int64, error) {
	var rowCount int
	var issueMM, previousMM int64
	err := tx.QueryRowContext(ctx, `
		SELECT count(*)::int, COALESCE(max(i.length_mm),0)::bigint
		FROM material_issues_v5 i
		JOIN store_rolls sr ON sr.tenant_id=i.tenant_id AND sr.id=i.roll_id
		WHERE i.tenant_id=$1 AND i.id=$2::uuid
		  AND (i.order_id=$3 OR (i.order_id=$4 AND (SELECT count(*) FROM order_intakes_v5 oo WHERE oo.tenant_id=$1 AND oo.po_number=$4 AND oo.is_current=true)=1))
		  AND i.cut_no=$5 AND sr.factory_sku=$6 AND sr.shade_band=$7`,
		tenant, issueID, intakeID, po, cutNo, fabric, shade).Scan(&rowCount, &issueMM)
	if err != nil {
		return false, 0, 0, err
	}
	if rowCount != 1 {
		return false, 0, 0, nil
	}
	err = tx.QueryRowContext(ctx, `
		SELECT COALESCE(sum(allocated_mm),0)::bigint
		FROM cut_spread_issue_allocations_v8
		WHERE tenant_id=$1 AND issue_id=$2::uuid`, tenant, issueID).Scan(&previousMM)
	if err != nil {
		return false, 0, 0, err
	}
	return true, issueMM, previousMM, nil
}

func InsertSpreadReportAndAllocations(ctx context.Context, tx *sql.Tx, tenant, draftID, requestKey, inputHash, snapshotSHA string, actualPlies int, measuredMarkerMM, consumptionMM int64, note string, allocs []SpreadAllocationInsert) (string, string, error) {
	var reportID, createdAt string
	err := tx.QueryRowContext(ctx, `
		INSERT INTO cut_spread_reports_v8(
			tenant_id, lay_draft_id, request_key, input_sha256, draft_snapshot_sha256,
			reported_actual_plies, measured_marker_length_mm, reported_consumption_mm, evidence_note
		) VALUES($1,$2::uuid,$3,$4,$5,$6,$7,$8,$9)
		RETURNING id::text, created_at::text`,
		tenant, draftID, requestKey, inputHash, snapshotSHA, actualPlies, measuredMarkerMM, consumptionMM, note).Scan(&reportID, &createdAt)
	if err != nil {
		return "", "", err
	}
	for _, alloc := range allocs {
		if _, err = tx.ExecContext(ctx, `
			INSERT INTO cut_spread_issue_allocations_v8(tenant_id, spread_report_id, issue_id, allocated_mm)
			VALUES($1,$2::uuid,$3::uuid,$4)`, tenant, reportID, alloc.IssueID, alloc.AllocatedMM); err != nil {
			return "", "", err
		}
	}
	return reportID, createdAt, nil
}

func ListSpreadReports(ctx context.Context, tx *sql.Tx, tenant, draftID string) ([]SpreadReceiptRow, error) {
	var rows *sql.Rows
	var err error
	if draftID != "" {
		rows, err = tx.QueryContext(ctx, `
			SELECT s.id::text, s.lay_draft_id::text, s.request_key, s.reported_actual_plies,
			       s.measured_marker_length_mm, s.reported_consumption_mm, s.draft_snapshot_sha256,
			       s.state, s.created_at::text,
			       (SELECT count(*) FROM cut_bundle_scan_witnesses_v8 x WHERE x.tenant_id=s.tenant_id AND x.spread_report_id=s.id),
			       (SELECT count(*) FROM cut_bundle_drafts_v8 b WHERE b.tenant_id=s.tenant_id AND b.lay_draft_id=s.lay_draft_id)
			FROM cut_spread_reports_v8 s
			WHERE s.tenant_id=$1 AND s.lay_draft_id=$2::uuid`, tenant, draftID)
	} else {
		rows, err = tx.QueryContext(ctx, `
			SELECT s.id::text, s.lay_draft_id::text, s.request_key, s.reported_actual_plies,
			       s.measured_marker_length_mm, s.reported_consumption_mm, s.draft_snapshot_sha256,
			       s.state, s.created_at::text,
			       (SELECT count(*) FROM cut_bundle_scan_witnesses_v8 x WHERE x.tenant_id=s.tenant_id AND x.spread_report_id=s.id),
			       (SELECT count(*) FROM cut_bundle_drafts_v8 b WHERE b.tenant_id=s.tenant_id AND b.lay_draft_id=s.lay_draft_id)
			FROM cut_spread_reports_v8 s
			WHERE s.tenant_id=$1 ORDER BY s.created_at DESC LIMIT 100`, tenant)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SpreadReceiptRow{}
	for rows.Next() {
		var r SpreadReceiptRow
		if err = rows.Scan(&r.ReportID, &r.DraftID, &r.RequestKey, &r.ActualPlies,
			&r.MeasuredMarkerLengthMM, &r.ConsumptionMM, &r.SnapshotSHA, &r.State,
			&r.CreatedAt, &r.ScannedBundles, &r.TotalBundles); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func ListEligibleIssuesForSpread(ctx context.Context, tx *sql.Tx, tenant, intakeID, po string, cutNo int, fabric, shade string) ([]EligibleIssueRow, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT i.id::text, i.roll_id, i.length_mm,
		       COALESCE((SELECT sum(a.allocated_mm) FROM cut_spread_issue_allocations_v8 a WHERE a.tenant_id=i.tenant_id AND a.issue_id=i.id),0)::bigint
		FROM material_issues_v5 i
		JOIN store_rolls sr ON sr.tenant_id=i.tenant_id AND sr.id=i.roll_id
		WHERE i.tenant_id=$1
		  AND (i.order_id=$2 OR (i.order_id=$3 AND (SELECT count(*) FROM order_intakes_v5 oo WHERE oo.tenant_id=$1 AND oo.po_number=$3 AND oo.is_current=true)=1))
		  AND i.cut_no=$4 AND sr.factory_sku=$5 AND sr.shade_band=$6
		ORDER BY i.committed_at, i.id LIMIT 80`, tenant, intakeID, po, cutNo, fabric, shade)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	issues := []EligibleIssueRow{}
	for rows.Next() {
		var item EligibleIssueRow
		if err = rows.Scan(&item.IssueID, &item.RollID, &item.IssuedMM, &item.AlreadyAttributedMM); err != nil {
			return nil, err
		}
		item.AvailableForAttributionMM = item.IssuedMM - item.AlreadyAttributedMM
		if item.AvailableForAttributionMM < 0 {
			return nil, errors.New("CUT_ISSUE_LEDGER_CORRUPT")
		}
		issues = append(issues, item)
	}
	return issues, rows.Err()
}

func ListBundleWitnessesForDraft(ctx context.Context, tx *sql.Tx, tenant, draftID string) ([]map[string]any, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT label_code, epc_hex, scanner_subject, created_at::text, witness_state
		FROM cut_bundle_scan_witnesses_v8
		WHERE tenant_id=$1 AND lay_draft_id=$2::uuid
		ORDER BY created_at, label_code LIMIT 650`, tenant, draftID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	scans := []map[string]any{}
	for rows.Next() {
		var label, epc, subject, at, state string
		if err = rows.Scan(&label, &epc, &subject, &at, &state); err != nil {
			return nil, err
		}
		scans = append(scans, map[string]any{
			"label_code": label, "epc_hex": epc, "witness_subject": subject,
			"created_at": at, "state": state,
		})
	}
	return scans, rows.Err()
}
