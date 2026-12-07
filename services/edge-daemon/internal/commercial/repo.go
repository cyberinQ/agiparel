// Author: Sunil Jain, CyberinQ LLC
// Domain repository for commercial costing sheets, rates, and audit events.
// All methods accept an active tenant-scoped *sql.Tx to preserve PostgreSQL RLS.
package commercial

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/cyberinq/agiparel/services/edge-daemon/pkg/costing"
)

var ErrNotFound = errors.New("commercial: record not found")

type CostRate struct {
	UnitID               string  `json:"unit_id"`
	PeriodLabel          string  `json:"period_label"`
	TotalFactoryExpense  float64 `json:"total_factory_expense"`
	TotalPaidWorkMinutes float64 `json:"total_paid_work_minutes"`
	CPM                  float64 `json:"cpm"`
	BaseCurrency         string  `json:"base_currency"`
	DefaultOverheadPct   float64 `json:"default_overhead_pct"`
	MinMarginFloorPct    float64 `json:"min_margin_floor_pct"`
	Active               bool    `json:"active"`
}

type RegisterItem struct {
	ID                        string  `json:"id"`
	BuyerID                   string  `json:"buyer_id"`
	StyleID                   string  `json:"style_id"`
	PORef                     string  `json:"po_ref"`
	Currency                  string  `json:"currency"`
	RequestedShipDate         string  `json:"requested_ship_date"`
	TentativeConfirmationDate string  `json:"tentative_confirmation_date"`
	QuoteValidUntil           string  `json:"quote_valid_until"`
	State                     string  `json:"state"`
	VersionNo                 int     `json:"version_no"`
	FOBPc                     float64 `json:"fob_pc"`
	MarginPct                 float64 `json:"margin_pct"`
	Verdict                   string  `json:"verdict"`
}

type SheetMatrixLine struct {
	Colour string `json:"colour"`
	Size   string `json:"size"`
	UPC    string `json:"upc"`
	Qty    int    `json:"qty"`
}

type SheetBOMLine struct {
	ItemID               string  `json:"item_id"`
	Category             string  `json:"category"`
	SupplierID           string  `json:"supplier_id"`
	Consumption          float64 `json:"consumption"`
	UOM                  string  `json:"uom"`
	WastagePct           float64 `json:"wastage_pct"`
	UnitPrice            float64 `json:"unit_price"`
	AvailUnreservedStock float64 `json:"avail_unreserved_stock"`
	LeadTimeDays         int     `json:"lead_time_days"`
}

type SheetPriceSummary struct {
	TotalQty       int     `json:"total_qty"`
	MaterialPerPc  float64 `json:"material_per_pc"`
	CMPerPc        float64 `json:"cm_per_pc"`
	OtherPerPc     float64 `json:"other_per_pc"`
	OverheadPerPc  float64 `json:"overhead_per_pc"`
	MarginPct      float64 `json:"margin_pct"`
	FOBPc          float64 `json:"fob_pc"`
	OrderValue     float64 `json:"order_value"`
	BaseFOBPc      float64 `json:"base_fob_pc"`
	BaseOrderValue float64 `json:"base_order_value"`
	FXRate         float64 `json:"fx_rate"`
}

type SheetDetail struct {
	SheetID                   string             `json:"sheet_id"`
	VersionID                 string             `json:"version_id"`
	VersionNo                 int                `json:"version_no"`
	State                     string             `json:"state"`
	UnitID                    string             `json:"unit_id"`
	BuyerID                   string             `json:"buyer_id"`
	StyleID                   string             `json:"style_id"`
	PORef                     string             `json:"po_ref"`
	Currency                  string             `json:"currency"`
	OrderDate                 string             `json:"order_date"`
	RequestedShipDate         string             `json:"requested_ship_date"`
	TentativeConfirmationDate string             `json:"tentative_confirmation_date"`
	QuoteValidUntil           string             `json:"quote_valid_until"`
	OBID                      string             `json:"ob_id"`
	OBVersion                 int                `json:"ob_version"`
	TotalSAM                  float64            `json:"total_sam"`
	CPMUsed                   float64            `json:"cpm_used"`
	Lines                     []SheetMatrixLine  `json:"lines"`
	BOMLines                  []SheetBOMLine     `json:"bom_lines"`
	CostLines                 []costing.CostLine `json:"cost_lines"`
	PriceSummary              SheetPriceSummary  `json:"price_summary"`
}

func AppendAudit(ctx context.Context, tx *sql.Tx, tenant, entity, entityID, actor, role, action string, beforeObj, afterObj any, reason string) error {
	bBefore, err := json.Marshal(beforeObj)
	if err != nil {
		return err
	}
	bAfter, err := json.Marshal(afterObj)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO costing_audit_events_v52 (
			tenant_id, entity, entity_id, actor_id, role, action, before_state, after_state, reason
		) VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8::jsonb,$9)`,
		tenant, entity, entityID, actor, role, action, string(bBefore), string(bAfter), reason)
	return err
}

func ListRates(ctx context.Context, tx *sql.Tx, tenant string) ([]CostRate, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT unit_id, period_label, total_factory_expense::double precision,
		       total_paid_work_minutes::double precision, cpm::double precision,
		       TRIM(base_currency), default_overhead_pct::double precision,
		       min_margin_floor_pct::double precision, active
		FROM cost_rates_v52
		WHERE tenant_id=$1
		ORDER BY active DESC, period_label DESC, unit_id ASC LIMIT 50`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []CostRate{}
	for rows.Next() {
		var r CostRate
		if err = rows.Scan(&r.UnitID, &r.PeriodLabel, &r.TotalFactoryExpense, &r.TotalPaidWorkMinutes,
			&r.CPM, &r.BaseCurrency, &r.DefaultOverheadPct, &r.MinMarginFloorPct, &r.Active); err != nil {
			return nil, err
		}
		items = append(items, r)
	}
	return items, rows.Err()
}

func UpsertRate(ctx context.Context, tx *sql.Tx, tenant string, in CostRate, actor string) (float64, error) {
	var cpm float64
	err := tx.QueryRowContext(ctx, `
		INSERT INTO cost_rates_v52 (
			tenant_id, unit_id, period_label, total_factory_expense, total_paid_work_minutes,
			base_currency, default_overhead_pct, min_margin_floor_pct, active, created_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,true,$9)
		ON CONFLICT (tenant_id, unit_id, period_label) DO UPDATE SET
			total_factory_expense=EXCLUDED.total_factory_expense,
			total_paid_work_minutes=EXCLUDED.total_paid_work_minutes,
			base_currency=EXCLUDED.base_currency,
			default_overhead_pct=EXCLUDED.default_overhead_pct,
			min_margin_floor_pct=EXCLUDED.min_margin_floor_pct,
			active=true
		RETURNING cpm::double precision`,
		tenant, in.UnitID, in.PeriodLabel, in.TotalFactoryExpense, in.TotalPaidWorkMinutes,
		in.BaseCurrency, in.DefaultOverheadPct, in.MinMarginFloorPct, actor).Scan(&cpm)
	return cpm, err
}

func ListRegister(ctx context.Context, tx *sql.Tx, tenant string) ([]RegisterItem, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT cs.id::text, cs.buyer_id, cs.style_id, cs.po_ref, cs.currency,
		       cs.requested_ship_date::text, cs.tentative_confirmation_date::text,
		       cs.quote_valid_until::text, cs.state, cs.current_version_no,
		       COALESCE(ps.fob_pc, 0), COALESCE(ps.margin_pct, 0), COALESCE(pr.verdict, 'PENDING')
		FROM costing_sheets_v52 cs
		LEFT JOIN costing_versions_v52 cv
		       ON cv.tenant_id=cs.tenant_id AND cv.sheet_id=cs.id AND cv.version_no=cs.current_version_no
		LEFT JOIN costing_price_summaries_v52 ps
		       ON ps.tenant_id=cv.tenant_id AND ps.version_id=cv.id
		LEFT JOIN LATERAL (
			SELECT verdict FROM costing_preview_runs_v52
			WHERE tenant_id=cv.tenant_id AND version_id=cv.id
			ORDER BY run_at DESC LIMIT 1
		) pr ON true
		WHERE cs.tenant_id=$1
		ORDER BY cs.updated_at DESC LIMIT 200`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []RegisterItem{}
	for rows.Next() {
		var it RegisterItem
		if err = rows.Scan(&it.ID, &it.BuyerID, &it.StyleID, &it.PORef, &it.Currency,
			&it.RequestedShipDate, &it.TentativeConfirmationDate, &it.QuoteValidUntil,
			&it.State, &it.VersionNo, &it.FOBPc, &it.MarginPct, &it.Verdict); err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	return items, rows.Err()
}

func LoadSheet(ctx context.Context, tx *sql.Tx, tenant, sheetID string) (*SheetDetail, error) {
	d := &SheetDetail{SheetID: sheetID, Lines: []SheetMatrixLine{}, BOMLines: []SheetBOMLine{}, CostLines: []costing.CostLine{}}
	err := tx.QueryRowContext(ctx, `
		SELECT cs.unit_id, cs.buyer_id, cs.style_id, cs.po_ref, cs.currency,
		       cs.order_date::text, cs.requested_ship_date::text,
		       cs.tentative_confirmation_date::text, cs.quote_valid_until::text,
		       cs.state, cs.current_version_no, cv.id::text,
		       COALESCE(ob.ob_id,''), COALESCE(ob.ob_version,1), COALESCE(ob.total_sam::double precision,0), COALESCE(ob.cpm_used::double precision,0),
		       COALESCE(ps.total_qty,0), COALESCE(ps.material_pc::double precision,0), COALESCE(ps.cm_pc::double precision,0),
		       COALESCE(ps.other_pc::double precision,0), COALESCE(ps.overhead_pc::double precision,0),
		       COALESCE(ps.margin_pct::double precision,0), COALESCE(ps.fob_pc::double precision,0),
		       COALESCE(ps.order_value::double precision,0), COALESCE(ps.base_fob_pc::double precision,0),
		       COALESCE(ps.base_order_value::double precision,0), COALESCE(ps.fx_rate::double precision,1)
		FROM costing_sheets_v52 cs
		JOIN costing_versions_v52 cv ON cv.tenant_id=cs.tenant_id AND cv.sheet_id=cs.id AND cv.version_no=cs.current_version_no
		LEFT JOIN costing_ob_pins_v52 ob ON ob.tenant_id=cv.tenant_id AND ob.version_id=cv.id
		LEFT JOIN costing_price_summaries_v52 ps ON ps.tenant_id=cv.tenant_id AND ps.version_id=cv.id
		WHERE cs.tenant_id=$1 AND cs.id=$2::uuid`, tenant, sheetID).Scan(
		&d.UnitID, &d.BuyerID, &d.StyleID, &d.PORef, &d.Currency,
		&d.OrderDate, &d.RequestedShipDate, &d.TentativeConfirmationDate, &d.QuoteValidUntil,
		&d.State, &d.VersionNo, &d.VersionID,
		&d.OBID, &d.OBVersion, &d.TotalSAM, &d.CPMUsed,
		&d.PriceSummary.TotalQty, &d.PriceSummary.MaterialPerPc, &d.PriceSummary.CMPerPc,
		&d.PriceSummary.OtherPerPc, &d.PriceSummary.OverheadPerPc, &d.PriceSummary.MarginPct,
		&d.PriceSummary.FOBPc, &d.PriceSummary.OrderValue, &d.PriceSummary.BaseFOBPc,
		&d.PriceSummary.BaseOrderValue, &d.PriceSummary.FXRate)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	if lRows, lErr := tx.QueryContext(ctx, `
		SELECT colour, size, upc, qty
		FROM costing_order_matrix_lines_v52
		WHERE tenant_id=$1 AND version_id=$2::uuid
		ORDER BY colour, size`, tenant, d.VersionID); lErr == nil {
		for lRows.Next() {
			var l SheetMatrixLine
			if lRows.Scan(&l.Colour, &l.Size, &l.UPC, &l.Qty) == nil {
				d.Lines = append(d.Lines, l)
			}
		}
		lRows.Close()
	}

	if bRows, bErr := tx.QueryContext(ctx, `
		SELECT item_id, category, COALESCE(supplier_id,''), consumption::double precision, uom,
		       wastage_pct::double precision, unit_price::double precision,
		       stock_snapshot_qty::double precision, COALESCE(lead_time_days,21)
		FROM costing_bom_lines_v52
		WHERE tenant_id=$1 AND version_id=$2::uuid
		ORDER BY line_no`, tenant, d.VersionID); bErr == nil {
		for bRows.Next() {
			var b SheetBOMLine
			if bRows.Scan(&b.ItemID, &b.Category, &b.SupplierID, &b.Consumption, &b.UOM,
				&b.WastagePct, &b.UnitPrice, &b.AvailUnreservedStock, &b.LeadTimeDays) == nil {
				d.BOMLines = append(d.BOMLines, b)
			}
		}
		bRows.Close()
	}

	if cRows, cErr := tx.QueryContext(ctx, `
		SELECT cost_type, basis, COALESCE(rate_ref,''), amount_per_pc::double precision, COALESCE(note,'')
		FROM costing_cost_lines_v52
		WHERE tenant_id=$1 AND version_id=$2::uuid
		ORDER BY created_at ASC`, tenant, d.VersionID); cErr == nil {
		for cRows.Next() {
			var cl costing.CostLine
			if cRows.Scan(&cl.CostType, &cl.Basis, &cl.RateRef, &cl.AmountPerPc, &cl.Note) == nil {
				d.CostLines = append(d.CostLines, cl)
			}
		}
		cRows.Close()
	}

	return d, nil
}
