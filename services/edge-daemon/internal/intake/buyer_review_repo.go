// Author: Sunil Jain, CyberinQ LLC
// Domain repository for Ch 02 buyer document review drafts, source segments,
// supplier catalogs, BOM metadata enrichment, and handoff persistence.
// All methods accept an active tenant-scoped *sql.Tx to preserve PostgreSQL RLS.
package intake

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

type BuyerDraftRow struct {
	HandoffID    string
	IntakeID     string
	PONumber     string
	StyleCode    string
	OrderedQty   int64
	SourceDigest string
	ReviewedBy   string
	ReviewNote   string
	CapturedAt   time.Time
	RawMapping   []byte
}

type BuyerSourceSegment struct {
	Ordinal int
	Kind    string
	Locator json.RawMessage
	Content string
}

type BuyerSourceRow struct {
	ID        string
	Filename  string
	SHA256    string
	Format    string
	Status    string
	Segments  []BuyerSourceSegment
	Truncated bool
}

func ListBuyerDrafts(ctx context.Context, tx *sql.Tx, tenant, poDocID, bomDocID string) ([]BuyerDraftRow, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT h.id::text, h.intake_id, o.po_number, o.style_code, o.ordered_qty,
		       h.source_digest, h.reviewed_by, h.review_note, h.captured_at, h.mapping
		FROM buyer_order_handoffs_v65c1 h
		JOIN order_intakes_v5 o ON o.tenant_id = h.tenant_id AND o.id = h.intake_id
		WHERE h.tenant_id = $1 AND (h.po_document_id = $2 OR h.bom_document_id = $3)
		ORDER BY h.captured_at DESC, h.id DESC LIMIT 25`, tenant, poDocID, bomDocID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BuyerDraftRow{}
	for rows.Next() {
		var d BuyerDraftRow
		if err := rows.Scan(&d.HandoffID, &d.IntakeID, &d.PONumber, &d.StyleCode, &d.OrderedQty,
			&d.SourceDigest, &d.ReviewedBy, &d.ReviewNote, &d.CapturedAt, &d.RawMapping); err != nil {
			continue
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func FindConflictingBuyerDraft(ctx context.Context, tx *sql.Tx, tenant, poDocID, poNumber, newDigest string) (*BuyerDraftRow, error) {
	var d BuyerDraftRow
	err := tx.QueryRowContext(ctx, `
		SELECT h.id::text, h.intake_id, o.po_number, o.style_code, o.ordered_qty,
		       h.source_digest, h.reviewed_by, h.review_note, h.captured_at, h.mapping
		FROM buyer_order_handoffs_v65c1 h
		JOIN order_intakes_v5 o ON o.tenant_id = h.tenant_id AND o.id = h.intake_id
		WHERE h.tenant_id = $1 AND (o.po_number = $2 OR h.po_document_id = $3 AND o.po_number = $2)
		ORDER BY h.captured_at DESC, h.id DESC LIMIT 1`, tenant, poNumber, poDocID).Scan(
		&d.HandoffID, &d.IntakeID, &d.PONumber, &d.StyleCode, &d.OrderedQty,
		&d.SourceDigest, &d.ReviewedBy, &d.ReviewNote, &d.CapturedAt, &d.RawMapping)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if d.SourceDigest == newDigest {
		return nil, nil
	}
	return &d, nil
}

func LoadBuyerSource(ctx context.Context, tx *sql.Tx, tenant, id string) (BuyerSourceRow, error) {
	var out BuyerSourceRow
	err := tx.QueryRowContext(ctx, `
		SELECT d.id, d.filename, d.sha256, d.format, j.status
		FROM document_sources_v65 d
		JOIN document_jobs_v65 j ON j.tenant_id=d.tenant_id AND j.document_id=d.id
		WHERE d.tenant_id=$1 AND d.id=$2`, tenant, id).Scan(
		&out.ID, &out.Filename, &out.SHA256, &out.Format, &out.Status)
	if err != nil {
		return out, err
	}
	if out.Status != "EXTRACTED" && out.Status != "PARTIAL" {
		return out, errors.New("source has not completed extraction")
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT ordinal, kind, locator, content
		FROM document_segments_v65
		WHERE tenant_id=$1 AND document_id=$2
		ORDER BY ordinal LIMIT 1201`, tenant, id)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	out.Segments = []BuyerSourceSegment{}
	for rows.Next() {
		var x BuyerSourceSegment
		var loc []byte
		if err = rows.Scan(&x.Ordinal, &x.Kind, &loc, &x.Content); err != nil {
			return out, err
		}
		if len(out.Segments) >= 1200 {
			out.Truncated = true
			break
		}
		x.Locator = loc
		out.Segments = append(out.Segments, x)
	}
	return out, rows.Err()
}

func ListBuyerSuppliers(ctx context.Context, tx *sql.Tx, tenant string) ([]string, map[string]string) {
	suppliers := []string{}
	supplierBySKU := map[string]string{}
	if sRows, sErr := tx.QueryContext(ctx, `
		SELECT DISTINCT s FROM (
			SELECT NULLIF(TRIM(supplier_name), '') AS s FROM order_intake_bom_v5 WHERE tenant_id=$1
			UNION
			SELECT NULLIF(TRIM(supplier_id), '') AS s FROM costing_bom_lines_v52 WHERE tenant_id=$1
		) q WHERE s IS NOT NULL ORDER BY s LIMIT 200`, tenant); sErr == nil {
		for sRows.Next() {
			var name string
			if sRows.Scan(&name) == nil && name != "" {
				suppliers = append(suppliers, name)
			}
		}
		sRows.Close()
	}
	if mRows, mErr := tx.QueryContext(ctx, `
		SELECT UPPER(TRIM(sku)), TRIM(supp) FROM (
			SELECT material_sku AS sku, supplier_name AS supp FROM order_intake_bom_v5 WHERE tenant_id=$1 AND TRIM(supplier_name) <> ''
			UNION ALL
			SELECT item_id AS sku, supplier_id AS supp FROM costing_bom_lines_v52 WHERE tenant_id=$1 AND TRIM(supplier_id) <> ''
		) q LIMIT 500`, tenant); mErr == nil {
		for mRows.Next() {
			var sku, supp string
			if mRows.Scan(&sku, &supp) == nil && sku != "" && supp != "" {
				if _, exists := supplierBySKU[sku]; !exists {
					supplierBySKU[sku] = supp
				}
			}
		}
		mRows.Close()
	}
	return suppliers, supplierBySKU
}

func UpdateOrderIntakeBOMMeta(ctx context.Context, tx *sql.Tx, tenant, intakeID, colorCode, sku, desc, supp string, allowVal float64, allowMode string) {
	if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_bom_meta`); spErr == nil {
		if _, uErr := tx.ExecContext(ctx, `
			UPDATE order_intake_bom_v5
			SET description = $5, supplier_name = $6, allowance_value = $7, allowance_mode = $8
			WHERE tenant_id = $1 AND intake_id = $2 AND color_code = $3 AND material_sku = $4`,
			tenant, intakeID, colorCode, sku, desc, supp, allowVal, allowMode); uErr != nil {
			_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_bom_meta`)
		}
		_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_bom_meta`)
	}
}

func UpsertBuyerOrderHandoff(ctx context.Context, tx *sql.Tx, tenant, intakeID, poDocID, bomDocID, digest, reviewedBy, reviewNote string, mapping []byte) (string, error) {
	var handoffID string
	err := tx.QueryRowContext(ctx, `
		INSERT INTO buyer_order_handoffs_v65c1(tenant_id, intake_id, po_document_id, bom_document_id, source_digest, reviewed_by, review_note, mapping)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (tenant_id, source_digest) DO NOTHING
		RETURNING id`, tenant, intakeID, poDocID, bomDocID, digest, reviewedBy, reviewNote, mapping).Scan(&handoffID)
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRowContext(ctx, `
			SELECT id::text FROM buyer_order_handoffs_v65c1
			WHERE tenant_id=$1 AND source_digest=$2`, tenant, digest).Scan(&handoffID)
	}
	return handoffID, err
}

type SharedWorkDraft struct {
	PODocumentID  string          `json:"po_document_id"`
	BOMDocumentID string          `json:"bom_document_id"`
	PONumber      string          `json:"po_number"`
	Payload       json.RawMessage `json:"payload"`
	UpdatedBy     string          `json:"updated_by"`
	UpdatedAt     time.Time       `json:"updated_at"`
}

func EnsureWorkDraftSchema(ctx context.Context, tx *sql.Tx) error {
	var reg sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT to_regclass('public.buyer_work_drafts_v56')::text`).Scan(&reg); err == nil && reg.Valid && reg.String != "" {
		return nil
	}
	_, err := tx.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS public.buyer_work_drafts_v56 (
			tenant_id varchar(64) NOT NULL,
			po_document_id varchar(64) NOT NULL,
			bom_document_id varchar(64) NOT NULL,
			po_number varchar(64) NOT NULL,
			payload jsonb NOT NULL DEFAULT '{}'::jsonb,
			updated_by varchar(64) NOT NULL DEFAULT 'dev1',
			updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
			PRIMARY KEY (tenant_id, po_document_id, bom_document_id, po_number)
		)`)
	return err
}

func LoadSharedWorkDraft(ctx context.Context, tx *sql.Tx, tenant, poDocID, bomDocID, poNumber string) (*SharedWorkDraft, error) {
	if err := EnsureWorkDraftSchema(ctx, tx); err != nil {
		return nil, err
	}
	var d SharedWorkDraft
	var raw []byte
	err := tx.QueryRowContext(ctx, `
		SELECT po_document_id, bom_document_id, po_number, payload, updated_by, updated_at
		FROM public.buyer_work_drafts_v56
		WHERE tenant_id=$1 AND po_document_id=$2 AND bom_document_id=$3 AND po_number=$4`,
		tenant, poDocID, bomDocID, poNumber).Scan(
		&d.PODocumentID, &d.BOMDocumentID, &d.PONumber, &raw, &d.UpdatedBy, &d.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	d.Payload = json.RawMessage(raw)
	return &d, nil
}

func UpsertSharedWorkDraft(ctx context.Context, tx *sql.Tx, tenant, poDocID, bomDocID, poNumber string, payload []byte, updatedBy string) error {
	if err := EnsureWorkDraftSchema(ctx, tx); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO public.buyer_work_drafts_v56 (tenant_id, po_document_id, bom_document_id, po_number, payload, updated_by, updated_at)
		VALUES ($1, $2, $3, $4, $5::jsonb, $6, clock_timestamp())
		ON CONFLICT (tenant_id, po_document_id, bom_document_id, po_number) DO UPDATE SET
			payload = EXCLUDED.payload,
			updated_by = EXCLUDED.updated_by,
			updated_at = clock_timestamp()`,
		tenant, poDocID, bomDocID, poNumber, string(payload), updatedBy)
	return err
}
