// Author: Sunil Jain, CyberinQ LLC
// Domain repository for staged PO/BOM order intakes (order_intakes_v5, skus, bom).
// All methods accept an active tenant-scoped *sql.Tx to preserve PostgreSQL RLS.
package intake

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
)

type OrderSKU struct {
	Color        string `json:"color"`
	Size         string `json:"size"`
	UPC          string `json:"upc"`
	Quantity     int64  `json:"quantity"`
	PackRatio    string `json:"pack_ratio,omitempty"`
	BlisterRatio int    `json:"blister_ratio,omitempty"`
	UnitCost     string `json:"unit_cost,omitempty"`
}

type OrderMaterial struct {
	ColorCode      string `json:"color_code,omitempty"`
	SKU            string `json:"material_sku"`
	Category       string `json:"category"`
	Description    string `json:"description,omitempty"`
	SupplierName   string `json:"supplier_name,omitempty"`
	PerGarment     string `json:"per_garment"`
	UOM            string `json:"uom"`
	AllowanceValue string `json:"allowance_value,omitempty"`
	AllowanceMode  string `json:"allowance_mode,omitempty"`
	UnitCost       string `json:"unit_cost,omitempty"`
	Required       string `json:"required"`
}

type OrderReport struct {
	ID           string          `json:"id,omitempty"`
	PONumber     string          `json:"po_number"`
	StyleCode    string          `json:"style_code"`
	OrderedQty   int64           `json:"ordered_qty"`
	Status       string          `json:"status"`
	Readiness    string          `json:"readiness"`
	Origin       string          `json:"origin"`
	SourceSHA256 string          `json:"source_sha256"`
	POFile       string          `json:"po_filename"`
	BOMFile      string          `json:"bom_filename"`
	CapturedAt   *time.Time      `json:"captured_at,omitempty"`
	OrderDetails json.RawMessage `json:"order_details,omitempty"`
	SKUs         []OrderSKU      `json:"skus"`
	Materials    []OrderMaterial `json:"materials"`
	Holds        []string        `json:"holds"`
}

type OrderListRow struct {
	ID         string    `json:"id"`
	PONumber   string    `json:"po_number"`
	StyleCode  string    `json:"style_code"`
	OrderedQty int64     `json:"ordered_qty"`
	Status     string    `json:"status"`
	CapturedAt time.Time `json:"captured_at"`
}

func PersistOrderIntakeTx(ctx context.Context, tx *sql.Tx, tenant, id string, report OrderReport, poRaw, bomRaw []byte) (OrderReport, bool, error) {
	res, err := tx.ExecContext(ctx, `
		INSERT INTO order_intakes_v5(
			id, tenant_id, po_number, style_code, ordered_qty, source_sha256,
			po_filename, bom_filename, po_original, bom_original
		) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		ON CONFLICT (tenant_id, source_sha256) DO NOTHING`,
		id, tenant, report.PONumber, report.StyleCode, report.OrderedQty, report.SourceSHA256,
		report.POFile, report.BOMFile, poRaw, bomRaw)
	if err != nil {
		return OrderReport{}, false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return OrderReport{}, false, err
	}
	if n == 0 {
		if err = tx.QueryRowContext(ctx, `
			SELECT id, captured_at FROM order_intakes_v5
			WHERE tenant_id=$1 AND source_sha256=$2`, tenant, report.SourceSHA256).Scan(&report.ID, &report.CapturedAt); err != nil {
			return OrderReport{}, false, err
		}
		return report, true, nil
	}
	for i, line := range report.SKUs {
		if _, err = tx.ExecContext(ctx, `
			INSERT INTO order_intake_skus_v5(tenant_id, intake_id, line_no, color_code, size_code, upc, ordered_qty)
			VALUES($1,$2,$3,$4,$5,$6,$7)`,
			tenant, id, i+1, line.Color, line.Size, line.UPC, line.Quantity); err != nil {
			return OrderReport{}, false, err
		}
	}
	for i, line := range report.Materials {
		if _, err = tx.ExecContext(ctx, `
			INSERT INTO order_intake_bom_v5(tenant_id, intake_id, line_no, material_sku, category, qty_per_garment, uom, color_code)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8)`,
			tenant, id, i+1, line.SKU, line.Category, line.PerGarment, line.UOM, strings.TrimSpace(line.ColorCode)); err != nil {
			return OrderReport{}, false, err
		}
	}
	now := time.Now().UTC()
	report.ID = id
	report.CapturedAt = &now
	return report, false, nil
}

func LoadOrderIntakeDetail(ctx context.Context, tx *sql.Tx, tenant, id string) (OrderReport, error) {
	var rep OrderReport
	var pof, bomf, digest string
	var captured time.Time
	err := tx.QueryRowContext(ctx, `
		SELECT id, po_number, style_code, ordered_qty, status, source_sha256, po_filename, bom_filename, captured_at
		FROM order_intakes_v5
		WHERE tenant_id=$1 AND id=$2`, tenant, id).Scan(
		&rep.ID, &rep.PONumber, &rep.StyleCode, &rep.OrderedQty, &rep.Status, &digest, &pof, &bomf, &captured)
	if errors.Is(err, sql.ErrNoRows) {
		return rep, ErrNotFound
	}
	if err != nil {
		return rep, err
	}
	rep.Readiness = "HOLD"
	rep.Origin = "SOURCE_CSV"
	var rawMapping []byte
	mErr := tx.QueryRowContext(ctx, `
		SELECT mapping FROM buyer_order_handoffs_v65c1
		WHERE tenant_id=$1 AND intake_id=$2
		ORDER BY captured_at DESC, id DESC LIMIT 1`, tenant, id).Scan(&rawMapping)
	if mErr != nil && !errors.Is(mErr, sql.ErrNoRows) {
		return rep, mErr
	}
	skuMeta := map[string]struct {
		PackRatio    string
		BlisterRatio int
		UnitCost     string
	}{}
	if len(rawMapping) > 0 {
		rep.Origin = "REVIEWED_DOCUMENT_MAPPING"
		var mapped struct {
			OrderDetails json.RawMessage `json:"order_details"`
			SKUs         []struct {
				Color        string `json:"color"`
				Size         string `json:"size"`
				PackRatio    string `json:"pack_ratio"`
				BlisterRatio int    `json:"blister_ratio"`
				UnitCost     string `json:"unit_cost"`
			} `json:"skus"`
		}
		if json.Unmarshal(rawMapping, &mapped) == nil {
			if len(mapped.OrderDetails) > 0 && string(mapped.OrderDetails) != "null" {
				rep.OrderDetails = mapped.OrderDetails
			}
			for _, ms := range mapped.SKUs {
				k := strings.ToUpper(strings.TrimSpace(ms.Color)) + "\x00" + strings.ToUpper(strings.TrimSpace(ms.Size))
				skuMeta[k] = struct {
					PackRatio    string
					BlisterRatio int
					UnitCost     string
				}{ms.PackRatio, ms.BlisterRatio, ms.UnitCost}
			}
		}
	}
	rep.SourceSHA256 = digest
	rep.POFile = pof
	rep.BOMFile = bomf
	rep.CapturedAt = &captured
	rep.Holds = []string{
		"Source data is proposed; buyer revisions and owner approvals are not verified",
		"Tech pack, OB, packing and shipment obligations remain unverified",
		"Material availability and release gates remain outstanding",
	}
	rep.SKUs = []OrderSKU{}
	rep.Materials = []OrderMaterial{}

	skuRows, err := tx.QueryContext(ctx, `
		SELECT color_code, size_code, upc, ordered_qty
		FROM order_intake_skus_v5
		WHERE tenant_id=$1 AND intake_id=$2 ORDER BY line_no`, tenant, id)
	if err != nil {
		return rep, err
	}
	for skuRows.Next() {
		var s OrderSKU
		if err = skuRows.Scan(&s.Color, &s.Size, &s.UPC, &s.Quantity); err != nil {
			break
		}
		k := strings.ToUpper(strings.TrimSpace(s.Color)) + "\x00" + strings.ToUpper(strings.TrimSpace(s.Size))
		if meta, ok := skuMeta[k]; ok {
			s.PackRatio = meta.PackRatio
			s.BlisterRatio = meta.BlisterRatio
			s.UnitCost = meta.UnitCost
		}
		rep.SKUs = append(rep.SKUs, s)
	}
	if err == nil {
		err = skuRows.Err()
	}
	skuRows.Close()
	if err != nil {
		return rep, err
	}

	colorQty := map[string]int64{}
	for _, sk := range rep.SKUs {
		colorQty[strings.ToUpper(strings.TrimSpace(sk.Color))] += sk.Quantity
	}

	bomRows, err := tx.QueryContext(ctx, `
		SELECT COALESCE(color_code,''), material_sku, category, COALESCE(description,''), COALESCE(supplier_name,''),
		       qty_per_garment::text, uom, COALESCE(allowance_value::text,'0'), COALESCE(allowance_mode,'PCT'),
		       (qty_per_garment*$3)::numeric(24,3)::text
		FROM order_intake_bom_v5
		WHERE tenant_id=$1 AND intake_id=$2 ORDER BY line_no`, tenant, id, rep.OrderedQty)
	if err != nil {
		return rep, err
	}
	for bomRows.Next() {
		var m OrderMaterial
		if err = bomRows.Scan(&m.ColorCode, &m.SKU, &m.Category, &m.Description, &m.SupplierName, &m.PerGarment, &m.UOM, &m.AllowanceValue, &m.AllowanceMode, &m.Required); err != nil {
			break
		}
		if colKey := strings.ToUpper(strings.TrimSpace(m.ColorCode)); colKey != "" {
			if cq := colorQty[colKey]; cq > 0 {
				if rate, pErr := strconv.ParseFloat(strings.TrimSpace(m.PerGarment), 64); pErr == nil && rate > 0 {
					milli := int64(math.Round(rate * 1000))
					reqMilli := milli * cq
					m.Required = fmt.Sprintf("%d.%03d", reqMilli/1000, reqMilli%1000)
				}
			}
		}
		rep.Materials = append(rep.Materials, m)
	}
	if err == nil {
		err = bomRows.Err()
	}
	bomRows.Close()
	return rep, err
}

func ListOrderIntakes(ctx context.Context, tx *sql.Tx, tenant string) ([]OrderListRow, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id, po_number, style_code, ordered_qty, status, captured_at
		FROM (
			SELECT DISTINCT ON (po_number, style_code)
			       id, po_number, style_code, ordered_qty, status, captured_at
			FROM order_intakes_v5
			WHERE tenant_id=$1
			ORDER BY po_number, style_code, captured_at DESC, id DESC
		) latest
		ORDER BY captured_at DESC LIMIT 30`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []OrderListRow{}
	for rows.Next() {
		var item OrderListRow
		if err = rows.Scan(&item.ID, &item.PONumber, &item.StyleCode, &item.OrderedQty, &item.Status, &item.CapturedAt); err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, rows.Err()
}
