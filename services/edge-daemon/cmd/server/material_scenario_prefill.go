// Author: Sunil Jain, CyberinQ LLC
// Read-only prefill for Chapter 03 Stock & Cost Workbench from tenant-scoped PostgreSQL records.
// Never invents prices or available stock; surfaces only previously saved rates and inspected rolls.
package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

type prefillRate struct {
	MaterialSKU      string `json:"material_sku"`
	Category         string `json:"category"`
	UOM              string `json:"uom"`
	UnitPrice        string `json:"unit_price"`
	Currency         string `json:"currency"`
	ProcurementOwner string `json:"procurement_owner"`
	PriceSource      string `json:"price_source"`
}

type prefillStockLot struct {
	LotID            string `json:"lot_id"`
	MaterialSKU      string `json:"material_sku"`
	UOM              string `json:"uom"`
	AvailableQty     string `json:"available_qty"`
	UsableWidthMM    int    `json:"usable_width_mm"`
	ShadeBand        string `json:"shade_band"`
	InspectionStatus string `json:"inspection_status"`
	SourceReference  string `json:"source_reference"`
}

func (s *EdgeServer) handleMaterialScenarioPrefill(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	intakeID := strings.TrimSpace(r.URL.Query().Get("intake"))
	if !strings.HasPrefix(intakeID, "OI-") || len(intakeID) != 35 {
		http.Error(w, "Valid intake ID required", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	ratesBySKU := map[string]prefillRate{}

	// 1. Latest saved material scenario for this intake (if any)
	if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_prev_scen`); spErr == nil {
		var rawReport []byte
		if qErr := tx.QueryRowContext(ctx, `
			SELECT report_json FROM material_scenarios_v6
			WHERE tenant_id=$1 AND intake_id=$2
			ORDER BY created_at DESC LIMIT 1`, tenant, intakeID).Scan(&rawReport); qErr == nil && len(rawReport) > 0 {
			var rep scenarioReport
			if json.Unmarshal(rawReport, &rep) == nil {
				for _, m := range rep.Materials {
					key := strings.ToUpper(strings.TrimSpace(m.MaterialSKU))
					ratesBySKU[key] = prefillRate{
						MaterialSKU:      m.MaterialSKU,
						Category:         m.Category,
						UOM:              m.UOM,
						UnitPrice:        m.UnitPrice,
						Currency:         nonEmptyOr(rep.Currency, "USD"),
						ProcurementOwner: nonEmptyOr(m.ProcurementOwner, "FACTORY"),
						PriceSource:      nonEmptyOr(m.PriceSource, "SAVED-SCENARIO"),
					}
				}
			}
		} else {
			_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_prev_scen`)
		}
		_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_prev_scen`)
	}

	// 2. Known unit prices from costing_bom_lines_v52 for this tenant
	if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_cost_bom`); spErr == nil {
		rows, qErr := tx.QueryContext(ctx, `
			SELECT DISTINCT ON (UPPER(TRIM(item_id)))
			       TRIM(item_id), category, uom, unit_price::numeric(18,4)::text,
			       TRIM(price_currency), COALESCE(NULLIF(TRIM(supplier_id),''), 'COSTING-BOM')
			FROM costing_bom_lines_v52
			WHERE tenant_id=$1 AND unit_price > 0
			ORDER BY UPPER(TRIM(item_id)), created_at DESC LIMIT 300`, tenant)
		if qErr == nil {
			for rows.Next() {
				var r prefillRate
				if rows.Scan(&r.MaterialSKU, &r.Category, &r.UOM, &r.UnitPrice, &r.Currency, &r.PriceSource) == nil {
					key := strings.ToUpper(strings.TrimSpace(r.MaterialSKU))
					if _, exists := ratesBySKU[key]; !exists {
						r.ProcurementOwner = "FACTORY"
						ratesBySKU[key] = r
					}
				}
			}
			rows.Close()
		} else {
			_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_cost_bom`)
		}
		_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_cost_bom`)
	}

	// 3. Available fabric rolls from store_supplier_roll_sheets_v51 (if any)
	stockLots := []prefillStockLot{}
	if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_roll_sheet`); spErr == nil {
		rows, qErr := tx.QueryContext(ctx, `
			SELECT serial_no, material_sku, (balance_length_mm::numeric / 1000.0)::numeric(18,3)::text,
			       COALESCE(actual_width_mm, declared_width_mm, 0), COALESCE(shade_band, ''),
			       COALESCE(inspection_status, 'PENDING'), COALESCE(NULLIF(grn_number,''), serial_no)
			FROM store_supplier_roll_sheets_v51
			WHERE tenant_id=$1 AND balance_length_mm > 0
			ORDER BY recorded_at DESC LIMIT 100`, tenant)
		if qErr == nil {
			for rows.Next() {
				var lot prefillStockLot
				if rows.Scan(&lot.LotID, &lot.MaterialSKU, &lot.AvailableQty, &lot.UsableWidthMM, &lot.ShadeBand, &lot.InspectionStatus, &lot.SourceReference) == nil {
					lot.UOM = "M"
					stockLots = append(stockLots, lot)
				}
			}
			rows.Close()
		} else {
			_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_roll_sheet`)
		}
		_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_roll_sheet`)
	}

	_ = tx.Commit()
	writeIntakeJSON(w, http.StatusOK, map[string]any{
		"intake_id":    intakeID,
		"rates_by_sku": ratesBySKU,
		"stock_lots":   stockLots,
	})
}
