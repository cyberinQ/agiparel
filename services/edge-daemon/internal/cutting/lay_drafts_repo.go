// Author: Sunil Jain, CyberinQ LLC
// Domain repository for cutting lay drafts, source SKU matrices, snapshots, and bundle drafts.
// All methods accept an active tenant-scoped *sql.Tx to preserve PostgreSQL RLS.
package cutting

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type OrderOption struct {
	IntakeID  string `json:"intake_id"`
	PONumber  string `json:"po_number"`
	StyleCode string `json:"style_code"`
	Quantity  int64  `json:"ordered_qty"`
	Status    string `json:"status"`
}

type SourceSKU struct {
	ColorCode    string `json:"color_code"`
	SizeCode     string `json:"size_code"`
	Quantity     int64  `json:"ordered_qty"`
	PlannedQty   int64  `json:"planned_qty"`
	RemainingQty int64  `json:"remaining_qty"`
}

type SnapshotRow struct {
	Raw []byte
	SHA string
}

type LayDraftInsert struct {
	IntakeID           string
	CutNo              int
	Revision           int
	RequestKey         string
	InputSHA256        string
	SourceOrderSHA256  string
	MarkerCode         string
	FabricSKU          string
	ShadeBand          string
	MarkerLengthMM     int64
	UsableWidthMM      int
	ReportedPlies      int
	BundlePlyGroupSize int
	PlannedGarments    int
	ReviewNote         string
}

type LayPositionInsert struct {
	Position  int
	ColorCode string
	SizeCode  string
}

type BundleDraftInsert struct {
	LabelCode        string
	Position         int
	ColorCode        string
	SizeCode         string
	PartCode         string
	PiecesPerGarment int
	PlyGroup         int
	PlyStart         int
	PlyEnd           int
	PieceCount       int
}

func LoadOrderSourceForCut(ctx context.Context, tx *sql.Tx, tenant, intakeID string) (OrderOption, []SourceSKU, []string, error) {
	var o OrderOption
	err := tx.QueryRowContext(ctx, `
		SELECT id, po_number, style_code, ordered_qty, status
		FROM order_intakes_v5 WHERE tenant_id=$1 AND id=$2`, tenant, intakeID).Scan(
		&o.IntakeID, &o.PONumber, &o.StyleCode, &o.Quantity, &o.Status)
	if err != nil {
		return o, nil, nil, err
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT color_code, size_code, ordered_qty
		FROM order_intake_skus_v5
		WHERE tenant_id=$1 AND intake_id=$2
		ORDER BY color_code, size_code LIMIT 501`, tenant, intakeID)
	if err != nil {
		return o, nil, nil, err
	}
	skus := []SourceSKU{}
	for rows.Next() {
		var v SourceSKU
		if err = rows.Scan(&v.ColorCode, &v.SizeCode, &v.Quantity); err != nil {
			break
		}
		skus = append(skus, v)
	}
	if x := rows.Err(); err == nil {
		err = x
	}
	rows.Close()
	if err != nil {
		return o, nil, nil, err
	}
	if len(skus) > 500 {
		return o, nil, nil, errors.New("SOURCE_SKU_MATRIX_TOO_LARGE")
	}

	rows, err = tx.QueryContext(ctx, `
		SELECT p.color_code, p.size_code, COALESCE(SUM(d.reported_plies),0)::bigint
		FROM cut_lay_positions_v8 p
		JOIN cut_lay_drafts_v8 d ON d.tenant_id=p.tenant_id AND d.id=p.lay_draft_id
		WHERE d.tenant_id=$1 AND d.intake_id=$2 AND
		      d.revision=(SELECT MAX(x.revision) FROM cut_lay_drafts_v8 x WHERE x.tenant_id=d.tenant_id AND x.intake_id=d.intake_id AND x.cut_no=d.cut_no)
		GROUP BY p.color_code, p.size_code`, tenant, intakeID)
	if err != nil {
		return o, nil, nil, err
	}
	planned := make(map[string]int64)
	for rows.Next() {
		var color, size string
		var qty int64
		if err = rows.Scan(&color, &size, &qty); err != nil {
			break
		}
		planned[color+"\x00"+size] = qty
	}
	if x := rows.Err(); err == nil {
		err = x
	}
	rows.Close()
	if err != nil {
		return o, nil, nil, err
	}
	for i := range skus {
		skus[i].PlannedQty = planned[skus[i].ColorCode+"\x00"+skus[i].SizeCode]
		skus[i].RemainingQty = skus[i].Quantity - skus[i].PlannedQty
	}

	rows, err = tx.QueryContext(ctx, `
		SELECT DISTINCT material_sku
		FROM order_intake_bom_v5
		WHERE tenant_id=$1 AND intake_id=$2 AND category='FABRIC'
		ORDER BY material_sku LIMIT 101`, tenant, intakeID)
	if err != nil {
		return o, nil, nil, err
	}
	fabrics := []string{}
	for rows.Next() {
		var v string
		if err = rows.Scan(&v); err != nil {
			break
		}
		fabrics = append(fabrics, v)
	}
	if x := rows.Err(); err == nil {
		err = x
	}
	rows.Close()
	if err != nil {
		return o, nil, nil, err
	}
	if len(fabrics) > 100 {
		return o, nil, nil, errors.New("SOURCE_FABRIC_BOM_TOO_LARGE")
	}
	return o, skus, fabrics, nil
}

func ListProposedOrdersForCut(ctx context.Context, tx *sql.Tx, tenant string) ([]OrderOption, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id, po_number, style_code, ordered_qty, status
		FROM (
			SELECT DISTINCT ON (po_number, style_code)
			       id, po_number, style_code, ordered_qty, status, captured_at
			FROM order_intakes_v5
			WHERE tenant_id=$1 AND status='PROPOSED'
			ORDER BY po_number, style_code, captured_at DESC, id DESC
		) latest
		ORDER BY captured_at DESC, id DESC LIMIT 100`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	orders := []OrderOption{}
	for rows.Next() {
		var o OrderOption
		if err = rows.Scan(&o.IntakeID, &o.PONumber, &o.StyleCode, &o.Quantity, &o.Status); err != nil {
			return nil, err
		}
		orders = append(orders, o)
	}
	return orders, rows.Err()
}

func ListLayDraftSnapshots(ctx context.Context, tx *sql.Tx, tenant, draftID string) ([]SnapshotRow, error) {
	var rows *sql.Rows
	var err error
	if draftID != "" {
		rows, err = tx.QueryContext(ctx, `
			SELECT snap.snapshot, snap.snapshot_sha256
			FROM cut_lay_snapshots_v8 snap
			WHERE snap.tenant_id=$1 AND snap.lay_draft_id=$2`, tenant, draftID)
	} else {
		rows, err = tx.QueryContext(ctx, `
			SELECT snap.snapshot, snap.snapshot_sha256
			FROM cut_lay_drafts_v8 d
			JOIN cut_lay_snapshots_v8 snap ON snap.tenant_id=d.tenant_id AND snap.lay_draft_id=d.id
			WHERE d.tenant_id=$1 AND d.revision=(SELECT MAX(x.revision) FROM cut_lay_drafts_v8 x
			  WHERE x.tenant_id=d.tenant_id AND x.intake_id=d.intake_id AND x.cut_no=d.cut_no)
			ORDER BY d.created_at DESC, d.id DESC LIMIT 61`, tenant)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SnapshotRow{}
	for rows.Next() {
		var r SnapshotRow
		if err = rows.Scan(&r.Raw, &r.SHA); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func FindLayDraftReplay(ctx context.Context, tx *sql.Tx, tenant, requestKey string) ([]byte, string, string, bool, error) {
	var raw []byte
	var savedSHA, oldHash string
	err := tx.QueryRowContext(ctx, `
		SELECT snap.snapshot, snap.snapshot_sha256, d.input_sha256
		FROM cut_lay_drafts_v8 d
		JOIN cut_lay_snapshots_v8 snap ON snap.tenant_id=d.tenant_id AND snap.lay_draft_id=d.id
		WHERE d.tenant_id=$1 AND d.request_key=$2`, tenant, requestKey).Scan(&raw, &savedSHA, &oldHash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", "", false, nil
	}
	if err != nil {
		return nil, "", "", false, err
	}
	return raw, savedSHA, oldHash, true, nil
}

func LoadIntakeHeaderForCut(ctx context.Context, tx *sql.Tx, tenant, intakeID string) (string, string, string, int64, error) {
	var po, orderHash, status string
	var totalQty int64
	err := tx.QueryRowContext(ctx, `
		SELECT po_number, source_sha256, status, ordered_qty
		FROM order_intakes_v5 WHERE tenant_id=$1 AND id=$2`, tenant, intakeID).Scan(&po, &orderHash, &status, &totalQty)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", "", 0, ErrNotFound
	}
	return po, orderHash, status, totalQty, err
}

func HasFabricInBOM(ctx context.Context, tx *sql.Tx, tenant, intakeID, fabricSKU string) (bool, error) {
	var count int
	err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM order_intake_bom_v5
		WHERE tenant_id=$1 AND intake_id=$2 AND material_sku=$3 AND category='FABRIC'`, tenant, intakeID, fabricSKU).Scan(&count)
	return count > 0, err
}

func MaxLayDraftRevision(ctx context.Context, tx *sql.Tx, tenant, intakeID string, cutNo int) (int, error) {
	var lastRev int
	err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(MAX(revision),0)
		FROM cut_lay_drafts_v8
		WHERE tenant_id=$1 AND intake_id=$2 AND cut_no=$3`, tenant, intakeID, cutNo).Scan(&lastRev)
	return lastRev, err
}

func CountSpreadReportsForCut(ctx context.Context, tx *sql.Tx, tenant, intakeID string, cutNo int) (int, error) {
	var reported int
	err := tx.QueryRowContext(ctx, `
		SELECT count(*)
		FROM cut_spread_reports_v8 s
		JOIN cut_lay_drafts_v8 d ON d.tenant_id=s.tenant_id AND d.id=s.lay_draft_id
		WHERE d.tenant_id=$1 AND d.intake_id=$2 AND d.cut_no=$3`, tenant, intakeID, cutNo).Scan(&reported)
	return reported, err
}

func LoadIntakeSKUQuantities(ctx context.Context, tx *sql.Tx, tenant, intakeID string) (map[string]int64, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT color_code, size_code, ordered_qty
		FROM order_intake_skus_v5 WHERE tenant_id=$1 AND intake_id=$2`, tenant, intakeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]int64)
	for rows.Next() {
		var c, z string
		var qty int64
		if err = rows.Scan(&c, &z, &qty); err != nil {
			return nil, err
		}
		out[c+"\x00"+z] += qty
	}
	return out, rows.Err()
}

func LoadOtherCutsPlannedBySKU(ctx context.Context, tx *sql.Tx, tenant, intakeID string, excludeCutNo int) (map[string]int64, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT p.color_code, p.size_code, COALESCE(SUM(d.reported_plies),0)::bigint
		FROM cut_lay_positions_v8 p
		JOIN cut_lay_drafts_v8 d ON d.tenant_id=p.tenant_id AND d.id=p.lay_draft_id
		WHERE d.tenant_id=$1 AND d.intake_id=$2 AND d.cut_no<>$3 AND
		      d.revision=(SELECT MAX(x.revision) FROM cut_lay_drafts_v8 x WHERE x.tenant_id=d.tenant_id AND x.intake_id=d.intake_id AND x.cut_no=d.cut_no)
		GROUP BY p.color_code, p.size_code`, tenant, intakeID, excludeCutNo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]int64)
	for rows.Next() {
		var c, z string
		var qty int64
		if err = rows.Scan(&c, &z, &qty); err != nil {
			return nil, err
		}
		out[c+"\x00"+z] = qty
	}
	return out, rows.Err()
}

func LoadVerifiedIssueStats(ctx context.Context, tx *sql.Tx, tenant, intakeID, po string, cutNo int, fabricSKU, shadeBand string) (int, int64, error) {
	var count int
	var issuedMM int64
	err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*)::int, COALESCE(SUM(mi.length_mm),0)::bigint
		FROM material_issues_v5 mi
		JOIN store_rolls sr ON sr.tenant_id=mi.tenant_id AND sr.id=mi.roll_id
		WHERE mi.tenant_id=$1 AND mi.order_id IN ($2,$3) AND mi.cut_no=$4
		  AND sr.factory_sku=$5 AND sr.shade_band=$6`, tenant, intakeID, po, cutNo, fabricSKU, shadeBand).Scan(&count, &issuedMM)
	return count, issuedMM, err
}

func InsertLayDraftHeader(ctx context.Context, tx *sql.Tx, tenant string, in LayDraftInsert) (string, time.Time, error) {
	var id string
	var createdAt time.Time
	err := tx.QueryRowContext(ctx, `
		INSERT INTO cut_lay_drafts_v8
			(tenant_id, intake_id, cut_no, revision, request_key, input_sha256, source_order_sha256,
			 marker_code, fabric_sku, shade_band, marker_length_mm, usable_width_mm, reported_plies,
			 bundle_ply_group_size, planned_garments, review_note)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)
		RETURNING id::text, created_at`,
		tenant, in.IntakeID, in.CutNo, in.Revision, in.RequestKey, in.InputSHA256, in.SourceOrderSHA256,
		in.MarkerCode, in.FabricSKU, in.ShadeBand, in.MarkerLengthMM, in.UsableWidthMM, in.ReportedPlies,
		in.BundlePlyGroupSize, in.PlannedGarments, in.ReviewNote).Scan(&id, &createdAt)
	return id, createdAt, err
}

func InsertLayDraftDetails(ctx context.Context, tx *sql.Tx, tenant, draftID string, snapshotJSON, snapshotSHA string, positions []LayPositionInsert, bundles []BundleDraftInsert) error {
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO cut_lay_snapshots_v8(tenant_id, lay_draft_id, snapshot, snapshot_sha256)
		VALUES($1,$2,$3::jsonb,$4)`, tenant, draftID, snapshotJSON, snapshotSHA); err != nil {
		return err
	}
	for _, p := range positions {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO cut_lay_positions_v8(tenant_id, lay_draft_id, marker_position, color_code, size_code)
			VALUES($1,$2,$3,$4,$5)`, tenant, draftID, p.Position, p.ColorCode, p.SizeCode); err != nil {
			return err
		}
	}
	for _, b := range bundles {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO cut_bundle_drafts_v8(tenant_id, lay_draft_id, label_code, marker_position, color_code, size_code, part_code, pieces_per_garment, ply_group, ply_start, ply_end, piece_count)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
			tenant, draftID, b.LabelCode, b.Position, b.ColorCode, b.SizeCode, b.PartCode, b.PiecesPerGarment, b.PlyGroup, b.PlyStart, b.PlyEnd, b.PieceCount); err != nil {
			return err
		}
	}
	return nil
}
