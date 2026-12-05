package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/cyberinq/agiparel/services/edge-daemon/pkg/costing"
)

func registerCostingAndShopfloorRoutesV52(mux *http.ServeMux, s *EdgeServer) {
	mux.HandleFunc("/api/v1/costing/rates", s.handleCostingRatesV52)
	mux.HandleFunc("/api/v1/costing/sheets", s.handleCostingSheetsV52)
	mux.HandleFunc("/api/v1/costing/preview", s.handleCostingPreviewV52)
	mux.HandleFunc("/api/v1/costing/replan", s.handleCostingReplanV52)
	mux.HandleFunc("/api/v1/costing/submit", s.handleCostingSubmitV52)
	mux.HandleFunc("/api/v1/costing/decide", s.handleCostingDecideV52)
	mux.HandleFunc("/api/v1/costing/confirm", s.handleCostingConfirmV52)

	mux.HandleFunc("/api/v1/planning/assigned-ob", s.handleAssignedOBV52)
	mux.HandleFunc("/api/v1/planning/assigned-ob/piece-scanout", s.handleAssignedOBPieceScanoutV52)

	mux.HandleFunc("/api/v1/shopfloor/checker-pass", s.handleCheckerStagePassV52)
	mux.HandleFunc("/api/v1/shopfloor/stoppages", s.handleWorkstationStoppageV52)
	mux.HandleFunc("/api/v1/shopfloor/skill-matrix", s.handleOperatorSkillMatrixV52)
	mux.HandleFunc("/api/v1/jobwork/challans", s.handleOutsideProcessChallanV52)
	mux.HandleFunc("/api/v1/stores/reusable-roll-tag", s.handleReusableRollTagIntervalV52)
}

func (s *EdgeServer) appendCostingAudit(ctx context.Context, tx *sql.Tx, tenant, entity, entityID, actor, role, action string, beforeObj, afterObj any, reason string) error {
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

func (s *EdgeServer) handleCostingSheetsV52(w http.ResponseWriter, r *http.Request) {
	tenant, ok := sop2Ready(s, w)
	if !ok {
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

	if r.Method == http.MethodGet {
		if sheetID := strings.TrimSpace(r.URL.Query().Get("id")); sheetID != "" {
			if !cutDraftUUID.MatchString(sheetID) {
				http.Error(w, "Invalid sheet id", http.StatusBadRequest)
				return
			}
			var unit, buyer, style, po, curr, ordD, shipD, tentD, validD, stateStr, verID, obID string
			var verNo, obVer, totalQty int
			var totalSAM, cpmUsed, matPc, cmPc, otherPc, ohPc, marginPct, fobPc, orderVal, baseFob, baseVal, fxRate float64
			err = tx.QueryRowContext(ctx, `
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
				&unit, &buyer, &style, &po, &curr, &ordD, &shipD, &tentD, &validD, &stateStr, &verNo, &verID,
				&obID, &obVer, &totalSAM, &cpmUsed, &totalQty, &matPc, &cmPc, &otherPc, &ohPc, &marginPct,
				&fobPc, &orderVal, &baseFob, &baseVal, &fxRate)
			if errors.Is(err, sql.ErrNoRows) {
				http.Error(w, "Costing sheet not found", http.StatusNotFound)
				return
			}
			if err != nil {
				http.Error(w, "Failed to load costing sheet", http.StatusServiceUnavailable)
				return
			}
			lines := []map[string]any{}
			if lRows, lErr := tx.QueryContext(ctx, `SELECT colour, size, upc, qty FROM costing_order_matrix_lines_v52 WHERE tenant_id=$1 AND version_id=$2::uuid ORDER BY colour, size`, tenant, verID); lErr == nil {
				for lRows.Next() {
					var col, sz, upc string
					var qty int
					if lRows.Scan(&col, &sz, &upc, &qty) == nil {
						lines = append(lines, map[string]any{"colour": col, "size": sz, "upc": upc, "qty": qty})
					}
				}
				lRows.Close()
			}
			bomLines := []map[string]any{}
			if bRows, bErr := tx.QueryContext(ctx, `SELECT item_id, category, COALESCE(supplier_id,''), consumption::double precision, uom, wastage_pct::double precision, unit_price::double precision, stock_snapshot_qty::double precision, COALESCE(lead_time_days,21) FROM costing_bom_lines_v52 WHERE tenant_id=$1 AND version_id=$2::uuid ORDER BY line_no`, tenant, verID); bErr == nil {
				for bRows.Next() {
					var item, cat, supp, uom string
					var cons, wast, price, stock float64
					var lead int
					if bRows.Scan(&item, &cat, &supp, &cons, &uom, &wast, &price, &stock, &lead) == nil {
						bomLines = append(bomLines, map[string]any{
							"item_id": item, "category": cat, "supplier_id": supp,
							"consumption": cons, "uom": uom, "wastage_pct": wast,
							"unit_price": price, "avail_unreserved_stock": stock, "lead_time_days": lead,
						})
					}
				}
				bRows.Close()
			}
			if err = tx.Commit(); err != nil {
				http.Error(w, "Commit failed", http.StatusServiceUnavailable)
				return
			}
			docJSON(w, http.StatusOK, map[string]any{
				"sheet_id": sheetID, "version_id": verID, "version_no": verNo, "state": stateStr,
				"unit_id": unit, "buyer_id": buyer, "style_id": style, "po_ref": po, "currency": curr,
				"order_date": ordD, "requested_ship_date": shipD,
				"tentative_confirmation_date": tentD, "quote_valid_until": validD,
				"ob_id": obID, "ob_version": obVer, "total_sam": totalSAM, "cpm_used": cpmUsed,
				"lines": lines, "bom_lines": bomLines,
				"price_summary": map[string]any{
					"total_qty": totalQty, "material_per_pc": matPc, "cm_per_pc": cmPc,
					"other_per_pc": otherPc, "overhead_per_pc": ohPc, "margin_pct": marginPct,
					"fob_pc": fobPc, "order_value": orderVal, "base_fob_pc": baseFob,
					"base_order_value": baseVal, "fx_rate": fxRate,
				},
			})
			return
		}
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
			http.Error(w, "Failed to query costing register", http.StatusServiceUnavailable)
			return
		}
		defer rows.Close()
		items := []map[string]any{}
		for rows.Next() {
			var id, buyer, style, po, curr, ship, tent, valid, state, verdict string
			var ver int
			var fob, margin float64
			if err = rows.Scan(&id, &buyer, &style, &po, &curr, &ship, &tent, &valid, &state, &ver, &fob, &margin, &verdict); err != nil {
				http.Error(w, "Failed to read costing register row", http.StatusServiceUnavailable)
				return
			}
			items = append(items, map[string]any{
				"id": id, "buyer_id": buyer, "style_id": style, "po_ref": po, "currency": curr,
				"requested_ship_date": ship, "tentative_confirmation_date": tent,
				"quote_valid_until": valid, "state": state, "version_no": ver,
				"fob_pc": fob, "margin_pct": margin, "verdict": verdict,
			})
		}
		if err = rows.Err(); err != nil {
			http.Error(w, "Costing register scan failed", http.StatusServiceUnavailable)
			return
		}
		if err = tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusServiceUnavailable)
			return
		}
		docJSON(w, http.StatusOK, map[string]any{"sheets": items})
		return
	}

	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		UnitID                    string                    `json:"unit_id"`
		BuyerID                   string                    `json:"buyer_id"`
		StyleID                   string                    `json:"style_id"`
		PORef                     string                    `json:"po_ref"`
		Currency                  string                    `json:"currency"`
		OrderDate                 string                    `json:"order_date"`
		RequestedShipDate         string                    `json:"requested_ship_date"`
		TentativeConfirmationDate string                    `json:"tentative_confirmation_date"`
		QuoteValidUntil           string                    `json:"quote_valid_until"`
		StatedGrandTotal          *int                      `json:"stated_grand_total,omitempty"`
		StatedColourTotals        map[string]int            `json:"stated_colour_totals,omitempty"`
		Lines                     []costing.OrderMatrixLine `json:"lines"`
		BOMLines                  []costing.BOMLineInput    `json:"bom_lines"`
		OBID                      string                    `json:"ob_id"`
		OBVersion                 int                       `json:"ob_version"`
		OBState                   string                    `json:"ob_state"`
		OBOperations              []costing.OBOperation     `json:"ob_operations"`
		CostLines                 []costing.CostLine        `json:"cost_lines"`
		MarginPct                 float64                   `json:"margin_pct"`
		FXRateRef                 string                    `json:"fx_rate_ref"`
		FXRate                    float64                   `json:"fx_rate"`
		ActorID                   string                    `json:"actor_id"`
	}
	if !candidateJSONBody(w, r, 262144, &req) {
		return
	}
	actor, authOK := s.sop2AuthorizeTx(ctx, tx, w, r, tenant, "orders.manage", "merchandiser", "COSTING_DRAFT_V1", req.ActorID)
	if !authOK {
		return
	}
	req.ActorID = actor
	ordDate, err1 := time.Parse("2006-01-02", req.OrderDate)
	shipDate, err2 := time.Parse("2006-01-02", req.RequestedShipDate)
	tentDate, err3 := time.Parse("2006-01-02", req.TentativeConfirmationDate)
	validDate, err4 := time.Parse("2006-01-02", req.QuoteValidUntil)
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
		http.Error(w, "ERR_V5_INVALID_ISO_DATES", http.StatusBadRequest)
		return
	}

	openUPCs := map[string]string{}
	upcRows, err := tx.QueryContext(ctx, `
		SELECT m.upc, cs.po_ref
		FROM costing_order_matrix_lines_v52 m
		JOIN costing_sheets_v52 cs ON cs.tenant_id=m.tenant_id AND cs.id=m.sheet_id
		WHERE m.tenant_id=$1 AND m.buyer_id=$2 AND m.sheet_active=true`, tenant, req.BuyerID)
	if err != nil {
		http.Error(w, "Failed to query open UPCs", http.StatusServiceUnavailable)
		return
	}
	for upcRows.Next() {
		var u, p string
		if err = upcRows.Scan(&u, &p); err != nil {
			upcRows.Close()
			http.Error(w, "Failed to read open UPC row", http.StatusServiceUnavailable)
			return
		}
		openUPCs[u] = p
	}
	if err = upcRows.Err(); err != nil {
		upcRows.Close()
		http.Error(w, "Open UPC scan failed", http.StatusServiceUnavailable)
		return
	}
	upcRows.Close()

	matrixSummary, err := costing.ValidateOrderMatrix(costing.OrderMatrixInput{
		BuyerID: req.BuyerID, StyleID: req.StyleID, PORef: req.PORef, Currency: req.Currency,
		OrderDate: ordDate, RequestedShipDate: shipDate,
		TentativeConfirmationDate: tentDate, QuoteValidUntil: validDate,
		StatedGrandTotal: req.StatedGrandTotal, StatedColourTotals: req.StatedColourTotals,
		Lines: req.Lines, ExistingBuyerOpenUPCs: openUPCs,
	}, time.Now().UTC())
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}

	var cpm float64
	var cpmPeriod string
	err = tx.QueryRowContext(ctx, `
		SELECT cpm::double precision, period_label
		FROM cost_rates_v52
		WHERE tenant_id=$1 AND unit_id=$2 AND active=true
		ORDER BY period_label DESC LIMIT 1`, tenant, req.UnitID).Scan(&cpm, &cpmPeriod)
	if err != nil {
		http.Error(w, "ERR_D3_ACTIVE_PAID_MINUTES_CPM_NOT_FOUND", http.StatusUnprocessableEntity)
		return
	}

	computedBOM := make([]costing.BOMLineComputed, 0, len(req.BOMLines))
	for i, bl := range req.BOMLines {
		bl.LineNo = i + 1
		cb, err := costing.ComputeBOMLine(bl, matrixSummary.TotalQty)
		if err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		computedBOM = append(computedBOM, cb)
	}

	if strings.ToUpper(strings.TrimSpace(req.OBState)) != "RELEASED" {
		http.Error(w, "ERR_V7_PINNED_OB_MUST_BE_RELEASED", http.StatusUnprocessableEntity)
		return
	}
	priceSummary, totalSAM, err := costing.BuildPriceSummary(
		matrixSummary.TotalQty, computedBOM, req.OBOperations, cpm, req.CostLines, req.MarginPct, req.FXRate,
	)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}

	var sheetID string
	var verNo int
	err = tx.QueryRowContext(ctx, `
		INSERT INTO costing_sheets_v52 (
			tenant_id, unit_id, buyer_id, style_id, po_ref, currency,
			order_date, requested_ship_date, tentative_confirmation_date, quote_valid_until,
			state, current_version_no, created_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'DRAFT',1,$11)
		ON CONFLICT (tenant_id, buyer_id, po_ref, style_id) DO UPDATE SET
			updated_at = clock_timestamp()
		RETURNING id::text, current_version_no`,
		tenant, req.UnitID, req.BuyerID, req.StyleID, req.PORef, nonEmptyOr(req.Currency, "USD"),
		ordDate, shipDate, tentDate, validDate, actor).Scan(&sheetID, &verNo)
	if err != nil {
		http.Error(w, "Failed to upsert costing sheet: "+err.Error(), http.StatusServiceUnavailable)
		return
	}

	var verID string
	var isFrozen bool
	err = tx.QueryRowContext(ctx, `
		SELECT id::text, frozen FROM costing_versions_v52
		WHERE tenant_id=$1 AND sheet_id=$2::uuid AND version_no=$3`,
		tenant, sheetID, verNo).Scan(&verID, &isFrozen)
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRowContext(ctx, `
			INSERT INTO costing_versions_v52 (tenant_id, sheet_id, version_no, created_by)
			VALUES ($1,$2::uuid,$3,$4) RETURNING id::text`,
			tenant, sheetID, verNo, actor).Scan(&verID)
	} else if err == nil && isFrozen {
		nextVer := verNo + 1
		err = tx.QueryRowContext(ctx, `
			INSERT INTO costing_versions_v52 (tenant_id, sheet_id, version_no, parent_version_no, change_reason, created_by)
			VALUES ($1,$2::uuid,$3,$4,'Revision after submission',$5) RETURNING id::text`,
			tenant, sheetID, nextVer, verNo, actor).Scan(&verID)
		if err == nil {
			_, err = tx.ExecContext(ctx, `
				UPDATE costing_sheets_v52 SET current_version_no=$3, state='DRAFT', updated_at=clock_timestamp()
				WHERE tenant_id=$1 AND id=$2::uuid`, tenant, sheetID, nextVer)
			verNo = nextVer
		}
		if err == nil {
			_, err = tx.ExecContext(ctx, `
				UPDATE costing_order_matrix_lines_v52
				SET sheet_active = false
				WHERE tenant_id = $1 AND sheet_id = $2::uuid AND version_id <> $3::uuid AND sheet_active = true`,
				tenant, sheetID, verID)
		}
	}
	if err != nil {
		http.Error(w, "Failed to prepare costing version: "+err.Error(), http.StatusServiceUnavailable)
		return
	}

	if _, err = tx.ExecContext(ctx, `DELETE FROM costing_order_matrix_lines_v52 WHERE tenant_id=$1 AND version_id=$2::uuid`, tenant, verID); err != nil {
		http.Error(w, "Failed to clear prior matrix lines", http.StatusServiceUnavailable)
		return
	}
	for _, l := range req.Lines {
		_, err = tx.ExecContext(ctx, `
			INSERT INTO costing_order_matrix_lines_v52 (
				tenant_id, buyer_id, sheet_id, version_id, colour, size, upc, qty, created_by
			) VALUES ($1,$2,$3::uuid,$4::uuid,$5,$6,$7,$8,$9)`,
			tenant, req.BuyerID, sheetID, verID, strings.ToUpper(strings.TrimSpace(l.Colour)),
			strings.ToUpper(strings.TrimSpace(l.Size)), strings.TrimSpace(l.UPC), l.Qty, actor)
		if err != nil {
			http.Error(w, "ERR_V3_MATRIX_LINE_CONFLICT: "+err.Error(), http.StatusUnprocessableEntity)
			return
		}
	}

	if _, err = tx.ExecContext(ctx, `DELETE FROM costing_bom_lines_v52 WHERE tenant_id=$1 AND version_id=$2::uuid`, tenant, verID); err != nil {
		http.Error(w, "Failed to clear prior BOM lines", http.StatusServiceUnavailable)
		return
	}
	for _, b := range computedBOM {
		_, err = tx.ExecContext(ctx, `
			INSERT INTO costing_bom_lines_v52 (
				tenant_id, version_id, line_no, item_id, category, colour, supplier_id,
				consumption, uom, purchase_unit_multiple, wastage_pct, unit_price, price_currency,
				gross_qty, stock_snapshot_qty, stock_snapshot_at, net_qty, line_cost_per_pc, lead_time_days, created_by
			) VALUES ($1,$2::uuid,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20)`,
			tenant, verID, b.LineNo, b.ItemID, strings.ToUpper(b.Category), b.Colour, b.SupplierID,
			b.Consumption, b.UOM, nonZeroFloat(b.PurchaseUnitMultiple, 1), b.WastagePct, b.UnitPrice,
			nonEmptyOr(b.PriceCurrency, "USD"), b.GrossQty, b.AvailUnreservedStock, b.StockSnapshotAt,
			b.NetQty, b.LineCostPerPc, nonZeroInt(b.LeadTimeDays, 21), actor)
		if err != nil {
			http.Error(w, "Failed to save BOM line: "+err.Error(), http.StatusUnprocessableEntity)
			return
		}
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO costing_ob_pins_v52 (
			tenant_id, version_id, ob_id, ob_version, ob_state, total_sam, cpm_used, cpm_period, created_by
		) VALUES ($1,$2::uuid,$3,$4,'RELEASED',$5,$6,$7,$8)
		ON CONFLICT (tenant_id, version_id) DO UPDATE SET
			ob_id=EXCLUDED.ob_id, ob_version=EXCLUDED.ob_version, total_sam=EXCLUDED.total_sam,
			cpm_used=EXCLUDED.cpm_used, cpm_period=EXCLUDED.cpm_period`,
		tenant, verID, req.OBID, req.OBVersion, totalSAM, cpm, cpmPeriod, actor)
	if err != nil {
		http.Error(w, "Failed to pin OB version: "+err.Error(), http.StatusUnprocessableEntity)
		return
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
		verID, tenant, priceSummary.TotalQty, priceSummary.MaterialPerPc, priceSummary.CMPerPc,
		priceSummary.OtherPerPc, priceSummary.OverheadPerPc, priceSummary.MarginPct,
		priceSummary.FOBPerPc, priceSummary.OrderValue, priceSummary.BaseFOBPerPc,
		priceSummary.BaseOrderValue, nonEmptyOr(req.FXRateRef, "SPOT"), priceSummary.FXRate)
	if err != nil {
		http.Error(w, "Failed to save price summary: "+err.Error(), http.StatusServiceUnavailable)
		return
	}

	if _, err = tx.ExecContext(ctx, `
		UPDATE costing_preview_runs_v52 SET is_stale=true, stale_reason='Inputs modified after preview'
		WHERE tenant_id=$1 AND version_id=$2::uuid AND is_stale=false`, tenant, verID); err != nil {
		http.Error(w, "Failed to invalidate stale preview runs", http.StatusServiceUnavailable)
		return
	}

	if err = s.appendCostingAudit(ctx, tx, tenant, "COSTING_VERSION", verID, actor, "MERCHANDISER", "SAVE_DRAFT", nil, priceSummary, "Saved costing draft"); err != nil {
		http.Error(w, "Failed to write audit log", http.StatusServiceUnavailable)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusCreated, map[string]any{
		"sheet_id":      sheetID,
		"version_id":    verID,
		"version_no":    verNo,
		"matrix":        matrixSummary,
		"price_summary": priceSummary,
		"cpm_used":      cpm,
		"cpm_period":    cpmPeriod,
		"preview_stale": true,
	})
}

func (s *EdgeServer) handleCostingPreviewV52(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	var req struct {
		VersionID                string                `json:"version_id"`
		PeakTargetPcsPerDay      int                   `json:"peak_target_pcs_per_day"`
		MinutesPerOperatorPerDay int                   `json:"minutes_per_operator_per_day"`
		DailyRampPcs             []int                 `json:"daily_ramp_pcs"`
		OBOperations             []costing.OBOperation `json:"ob_operations"`
		OwnedMachinesByType      map[string]int        `json:"owned_machines_by_type"`
		PoolOperatorsByGrade     map[string]int        `json:"pool_operators_by_grade"`
		DailyAvailableMinutes    int                   `json:"daily_available_minutes"`
		DailyCommittedMinutes    int                   `json:"daily_committed_minutes"`
	}
	if !candidateJSONBody(w, r, 131072, &req) {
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
	if _, authCode, authErr := s.authorizeV55Write(ctx, tx, r, tenant, "orders.manage", "merchandiser", "COSTING_PREVIEW_V1", ""); authErr != nil {
		docJSON(w, authCode, map[string]string{"error": authErr.Error()})
		return
	}

	var sheetID, unitID string
	var ordDate, shipDate time.Time
	var totalQty int
	err = tx.QueryRowContext(ctx, `
		SELECT cs.id::text, cs.unit_id, cs.order_date, cs.requested_ship_date, ps.total_qty
		FROM costing_versions_v52 cv
		JOIN costing_sheets_v52 cs ON cs.tenant_id=cv.tenant_id AND cs.id=cv.sheet_id
		JOIN costing_price_summaries_v52 ps ON ps.tenant_id=cv.tenant_id AND ps.version_id=cv.id
		WHERE cv.tenant_id=$1 AND cv.id=$2::uuid`, tenant, req.VersionID).Scan(&sheetID, &unitID, &ordDate, &shipDate, &totalQty)
	if err != nil {
		http.Error(w, "Costing version or price summary not found", http.StatusNotFound)
		return
	}

	var heldMinutes int
	err = tx.QueryRowContext(ctx, `
		SELECT COALESCE(MAX(held_minutes), 0)
		FROM costing_capacity_holds_v52
		WHERE tenant_id=$1 AND unit_id=$2 AND sheet_id <> $3::uuid
		  AND status='HELD' AND hold_until >= CURRENT_DATE`, tenant, unitID, sheetID).Scan(&heldMinutes)
	if err != nil {
		http.Error(w, "Failed to read active capacity holds", http.StatusServiceUnavailable)
		return
	}

	blockedMach := map[string]int{}
	blockedOps := map[string]int{}
	obRows, err := tx.QueryContext(ctx, `
		SELECT operation_id, COUNT(DISTINCT machine_no)::int AS blocked_m, COUNT(DISTINCT operator_id)::int AS blocked_o
		FROM ob_assignments_v52
		WHERE tenant_id=$1 AND unit_id=$2 AND status='ASSIGNED'
		GROUP BY operation_id`, tenant, unitID)
	if err != nil {
		http.Error(w, "Failed to query active OB assignments", http.StatusServiceUnavailable)
		return
	}
	opMachType := make(map[string]string, len(req.OBOperations))
	opSkill := make(map[string]string, len(req.OBOperations))
	for _, op := range req.OBOperations {
		opMachType[op.OperationID] = op.MachineTypeID
		opSkill[op.OperationID] = op.SkillGrade
	}
	for obRows.Next() {
		var opID string
		var bM, bO int
		if err = obRows.Scan(&opID, &bM, &bO); err != nil {
			obRows.Close()
			http.Error(w, "Failed to read OB assignment row", http.StatusServiceUnavailable)
			return
		}
		if mt := opMachType[opID]; mt != "" {
			blockedMach[mt] += bM
		}
		if sk := opSkill[opID]; sk != "" {
			blockedOps[sk] += bO
		}
	}
	if err = obRows.Err(); err != nil {
		obRows.Close()
		http.Error(w, "OB assignment scan failed", http.StatusServiceUnavailable)
		return
	}
	obRows.Close()

	bomRows, err := tx.QueryContext(ctx, `
		SELECT line_no, item_id, category, supplier_id, consumption::double precision, uom,
		       wastage_pct::double precision, unit_price::double precision, gross_qty::double precision,
		       stock_snapshot_qty::double precision, stock_snapshot_at, net_qty::double precision,
		       line_cost_per_pc::double precision, COALESCE(lead_time_days, 21)
		FROM costing_bom_lines_v52 WHERE tenant_id=$1 AND version_id=$2::uuid ORDER BY line_no`, tenant, req.VersionID)
	if err != nil {
		http.Error(w, "Failed to load BOM lines", http.StatusServiceUnavailable)
		return
	}
	bomList := []costing.BOMLineComputed{}
	for bomRows.Next() {
		var b costing.BOMLineComputed
		if err = bomRows.Scan(&b.LineNo, &b.ItemID, &b.Category, &b.SupplierID, &b.Consumption, &b.UOM,
			&b.WastagePct, &b.UnitPrice, &b.GrossQty, &b.AvailUnreservedStock, &b.StockSnapshotAt,
			&b.NetQty, &b.LineCostPerPc, &b.LeadTimeDays); err != nil {
			bomRows.Close()
			http.Error(w, "Failed to read BOM line row", http.StatusServiceUnavailable)
			return
		}
		bomList = append(bomList, b)
	}
	if err = bomRows.Err(); err != nil {
		bomRows.Close()
		http.Error(w, "BOM lines scan failed", http.StatusServiceUnavailable)
		return
	}
	bomRows.Close()

	ownedMach := req.OwnedMachinesByType
	if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_mach_roster`); spErr == nil {
		dbMach := map[string]int{}
		if mRows, mErr := tx.QueryContext(ctx, `
			SELECT UPPER(TRIM(machine_type)), COUNT(*)::int
			FROM machine_roster
			WHERE tenant_id=$1 AND UPPER(COALESCE(status,'RUNNING')) NOT IN ('BREAKDOWN','DOWN','RETIRED')
			GROUP BY UPPER(TRIM(machine_type))`, tenant); mErr == nil {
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
			ownedMach = dbMach
		}
	}

	prevIn := costing.PreviewInput{
		OrderDate:                ordDate,
		RequestedShipDate:        shipDate,
		TransitHandoverDays:      2,
		AuditLoadBufferDays:      2,
		FinishingLagDays:         1,
		MaterialBufferDays:       3,
		AmberSlackThresholdDays:  7,
		MinutesPerOperatorPerDay: nonZeroInt(req.MinutesPerOperatorPerDay, 480),
		PeakTargetPcsPerDay:      nonZeroInt(req.PeakTargetPcsPerDay, 1000),
		MachineSparePct:          0.05,
		OrderQty:                 totalQty,
		BOMLines:                 bomList,
		OBOperations:             req.OBOperations,
		OwnedMachinesByType:      ownedMach,
		BlockedMachinesByType:    blockedMach,
		PoolOperatorsByGrade:     req.PoolOperatorsByGrade,
		BlockedOperatorsByGrade:  blockedOps,
		DailyRampPcs:             req.DailyRampPcs,
		DailyAvailableMinutes:    req.DailyAvailableMinutes,
		DailyCommittedMinutes:    req.DailyCommittedMinutes,
		DailyHeldMinutes:         heldMinutes,
	}
	prevRes, err := costing.RunPlanningPreview(prevIn)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}

	snapJSON, err := json.Marshal(prevIn)
	if err != nil {
		http.Error(w, "Failed to encode preview snapshot", http.StatusInternalServerError)
		return
	}
	reasonsJSON, err := json.Marshal(prevRes.Reasons)
	if err != nil {
		http.Error(w, "Failed to encode preview reasons", http.StatusInternalServerError)
		return
	}
	var runID string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO costing_preview_runs_v52 (
			tenant_id, version_id, input_snapshot_hash, input_snapshot, verdict, reasons,
			latest_plan_cut_date, sewing_start_date, sewing_end_date, finishing_end_date,
			earliest_feasible_ex_factory, slack_days, is_stale
		) VALUES ($1,$2::uuid,$3,$4::jsonb,$5,$6::jsonb,$7,$8,$9,$10,$11,$12,false)
		RETURNING id::text`,
		tenant, req.VersionID, prevRes.InputSnapshotHash, string(snapJSON), string(prevRes.Verdict),
		string(reasonsJSON), prevRes.LatestPlanCutDate, prevRes.SewingStartDate, prevRes.SewingEndDate,
		prevRes.FinishingEndDate, prevRes.EarliestFeasibleExFactory, prevRes.SlackDays).Scan(&runID)
	if err != nil {
		http.Error(w, "Failed to persist preview run: "+err.Error(), http.StatusServiceUnavailable)
		return
	}

	if _, err = tx.ExecContext(ctx, `
		UPDATE costing_sheets_v52 SET state='PREVIEWED', updated_at=clock_timestamp()
		WHERE tenant_id=$1 AND id=$2::uuid AND state='DRAFT'`, tenant, sheetID); err != nil {
		http.Error(w, "Failed to advance sheet state to PREVIEWED", http.StatusServiceUnavailable)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusOK, map[string]any{"run_id": runID, "preview": prevRes})
}

func (s *EdgeServer) handleCostingReplanV52(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	var req struct {
		SheetID      string   `json:"sheet_id"`
		TriggerKind  string   `json:"trigger_kind"`
		Participants []string `json:"participants"`
		Changes      any      `json:"changes"`
		Reason       string   `json:"reason"`
	}
	if !candidateJSONBody(w, r, 65536, &req) {
		return
	}
	if !cutDraftUUID.MatchString(req.SheetID) {
		http.Error(w, "Valid sheet_id required", http.StatusBadRequest)
		return
	}
	if len(strings.TrimSpace(req.Reason)) < 20 || len(req.Participants) < 2 {
		http.Error(w, "ERR_D5_JOINT_REPLAN_REQUIRES_PARTICIPANTS_AND_20_CHAR_REASON", http.StatusUnprocessableEntity)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()
	if _, authCode, authErr := s.authorizeV55Write(ctx, tx, r, tenant, "planning.approve", "planning_lead", "COSTING_REPLAN_V1", ""); authErr != nil {
		docJSON(w, authCode, map[string]string{"error": authErr.Error()})
		return
	}

	bPart, err := json.Marshal(req.Participants)
	if err != nil {
		http.Error(w, "Invalid participants payload", http.StatusBadRequest)
		return
	}
	bChg, err := json.Marshal(req.Changes)
	if err != nil {
		http.Error(w, "Invalid changes payload", http.StatusBadRequest)
		return
	}
	var id string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO costing_replan_records_v52 (tenant_id, sheet_id, trigger_kind, participants, changes, reason)
		VALUES ($1,$2::uuid,$3,$4::jsonb,$5::jsonb,$6) RETURNING id::text`,
		tenant, req.SheetID, nonEmptyOr(req.TriggerKind, "AMBER"), string(bPart), string(bChg), strings.TrimSpace(req.Reason)).Scan(&id)
	if err != nil {
		http.Error(w, "Failed to record joint replan: "+err.Error(), http.StatusUnprocessableEntity)
		return
	}
	if err = s.appendCostingAudit(ctx, tx, tenant, "COSTING_SHEET", req.SheetID, strings.Join(req.Participants, ","), "JOINT_TEAM", "REPLAN_RECORDED", nil, req.Changes, req.Reason); err != nil {
		http.Error(w, "Failed to write replan audit event", http.StatusServiceUnavailable)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusCreated, map[string]any{"replan_id": id})
}

func (s *EdgeServer) handleCostingSubmitV52(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	var req struct {
		VersionID string `json:"version_id"`
		ActorID   string `json:"actor_id"`
	}
	if !candidateJSONBody(w, r, 16384, &req) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()
	actor, authCode, authErr := s.authorizeV55Write(ctx, tx, r, tenant, "orders.manage", "merchandiser", "COSTING_SUBMIT_V1", req.ActorID)
	if authErr != nil {
		docJSON(w, authCode, map[string]string{"error": authErr.Error()})
		return
	}
	req.ActorID = actor

	var sheetID, obState, verdict string
	var isStale bool
	err = tx.QueryRowContext(ctx, `
		SELECT cv.sheet_id::text, ob.ob_state, pr.verdict, pr.is_stale
		FROM costing_versions_v52 cv
		JOIN costing_ob_pins_v52 ob ON ob.tenant_id=cv.tenant_id AND ob.version_id=cv.id
		JOIN LATERAL (
			SELECT verdict, is_stale FROM costing_preview_runs_v52
			WHERE tenant_id=cv.tenant_id AND version_id=cv.id
			ORDER BY run_at DESC LIMIT 1
		) pr ON true
		WHERE cv.tenant_id=$1 AND cv.id=$2::uuid`, tenant, req.VersionID).Scan(&sheetID, &obState, &verdict, &isStale)
	if err != nil {
		http.Error(w, "ERR_V7_PREVIEW_OR_OB_PIN_MISSING", http.StatusUnprocessableEntity)
		return
	}

	var replanReason string
	err = tx.QueryRowContext(ctx, `
		SELECT reason FROM costing_replan_records_v52
		WHERE tenant_id=$1 AND sheet_id=$2::uuid
		ORDER BY recorded_at DESC LIMIT 1`, tenant, sheetID).Scan(&replanReason)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "Failed to query replan records", http.StatusServiceUnavailable)
		return
	}

	if err := costing.ValidateSubmitAndConfirmGate(isStale, obState, costing.Verdict(verdict), replanReason != "", replanReason); err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}

	_, err = tx.ExecContext(ctx, `UPDATE costing_versions_v52 SET frozen=true WHERE tenant_id=$1 AND id=$2::uuid`, tenant, req.VersionID)
	if err != nil {
		http.Error(w, "Failed to freeze version", http.StatusServiceUnavailable)
		return
	}
	if _, err = tx.ExecContext(ctx, `UPDATE costing_sheets_v52 SET state='SUBMITTED', updated_at=clock_timestamp() WHERE tenant_id=$1 AND id=$2::uuid`, tenant, sheetID); err != nil {
		http.Error(w, "Failed to update sheet state to SUBMITTED", http.StatusServiceUnavailable)
		return
	}
	if err = s.appendCostingAudit(ctx, tx, tenant, "COSTING_VERSION", req.VersionID, req.ActorID, "MERCHANDISER", "SUBMIT_FOR_APPROVAL", nil, map[string]any{"verdict": verdict}, "Submitted with fresh preview"); err != nil {
		http.Error(w, "Failed to write submission audit event", http.StatusServiceUnavailable)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusOK, map[string]any{"version_id": req.VersionID, "state": "SUBMITTED", "frozen": true})
}

func (s *EdgeServer) handleCostingDecideV52(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	var req struct {
		VersionID  string `json:"version_id"`
		ApproverID string `json:"approver_id"`
		Decision   string `json:"decision"`
		Reason     string `json:"reason"`
		Device     string `json:"device"`
	}
	if !candidateJSONBody(w, r, 32768, &req) {
		return
	}
	decision := strings.ToUpper(strings.TrimSpace(req.Decision))
	if decision != "APPROVED" && decision != "REJECTED" {
		http.Error(w, "decision must be APPROVED or REJECTED", http.StatusBadRequest)
		return
	}
	if decision == "REJECTED" && len(strings.TrimSpace(req.Reason)) < 20 {
		http.Error(w, "ERR_V8_REJECTION_REASON_MIN_20_CHARS", http.StatusUnprocessableEntity)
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
	approver, authCode, authErr := s.authorizeV55Write(ctx, tx, r, tenant, "orders.manage", "factory_head", "COSTING_DECIDE_V1", req.ApproverID)
	if authErr != nil {
		docJSON(w, authCode, map[string]string{"error": authErr.Error()})
		return
	}
	req.ApproverID = approver

	var sheetID, unitID string
	var verNo, totalQty int
	var tentDate, sewStart, sewEnd time.Time
	var totalSAM float64
	err = tx.QueryRowContext(ctx, `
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
		WHERE cv.tenant_id=$1 AND cv.id=$2::uuid`, tenant, req.VersionID).Scan(&sheetID, &unitID, &verNo, &tentDate, &totalQty, &totalSAM, &sewStart, &sewEnd)
	if err != nil {
		http.Error(w, "Submitted costing version not found", http.StatusNotFound)
		return
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO costing_approvals_v52 (tenant_id, version_id, approval_level, approver_id, decision, reason, device)
		VALUES ($1,$2::uuid,1,$3,$4,$5,$6)`,
		tenant, req.VersionID, req.ApproverID, decision, strings.TrimSpace(req.Reason), nonEmptyOr(req.Device, "DESKTOP"))
	if err != nil {
		http.Error(w, "Failed to record approval decision", http.StatusServiceUnavailable)
		return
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
				http.Error(w, "Failed to place capacity hold", http.StatusServiceUnavailable)
				return
			}
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE costing_sheets_v52 SET state=$3, updated_at=clock_timestamp() WHERE tenant_id=$1 AND id=$2::uuid`, tenant, sheetID, newState); err != nil {
		http.Error(w, "Failed to update sheet decision state", http.StatusServiceUnavailable)
		return
	}
	if err = s.appendCostingAudit(ctx, tx, tenant, "COSTING_VERSION", req.VersionID, req.ApproverID, "APPROVER", decision, nil, map[string]any{"state": newState}, req.Reason); err != nil {
		http.Error(w, "Failed to write decision audit event", http.StatusServiceUnavailable)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusOK, map[string]any{"version_id": req.VersionID, "state": newState})
}

func (s *EdgeServer) handleCostingConfirmV52(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	var req struct {
		VersionID string `json:"version_id"`
		ActorID   string `json:"actor_id"`
	}
	if !candidateJSONBody(w, r, 16384, &req) {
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
	actor, authCode, authErr := s.authorizeV55Write(ctx, tx, r, tenant, "orders.manage", "merchandiser", "COSTING_CONFIRM_V1", req.ActorID)
	if authErr != nil {
		docJSON(w, authCode, map[string]string{"error": authErr.Error()})
		return
	}
	req.ActorID = actor

	var sheetID, poRef, styleID, buyerID, runID, verdict string
	var isStale bool
	var fobPc, orderVal, matPc, cmPc float64
	var totalQty int
	err = tx.QueryRowContext(ctx, `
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
		WHERE cv.tenant_id=$1 AND cv.id=$2::uuid AND cs.state='QUOTED'`, tenant, req.VersionID).Scan(
		&sheetID, &poRef, &styleID, &buyerID, &runID, &verdict, &isStale, &fobPc, &orderVal, &matPc, &cmPc, &totalQty)
	if err != nil {
		http.Error(w, "Quoted costing version not found", http.StatusNotFound)
		return
	}
	if isStale {
		http.Error(w, "ERR_FR13_PREVIEW_STALE_RERUN_BEFORE_CONFIRM", http.StatusConflict)
		return
	}

	payload, err := json.Marshal(map[string]any{
		"po_ref": poRef, "style_id": styleID, "buyer_id": buyerID, "total_qty": totalQty,
		"costed_fob_pc": fobPc, "costed_order_value": orderVal, "costed_material_pc": matPc,
		"costed_cm_pc": cmPc, "verdict": verdict,
	})
	if err != nil {
		http.Error(w, "Failed to encode baseline payload", http.StatusInternalServerError)
		return
	}
	var baselineID string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO planning_baselines_v52 (tenant_id, po_id, sheet_id, version_id, run_id, payload)
		VALUES ($1,$2,$3::uuid,$4::uuid,$5::uuid,$6::jsonb)
		RETURNING id::text`, tenant, poRef, sheetID, req.VersionID, runID, string(payload)).Scan(&baselineID)
	if err != nil {
		http.Error(w, "Failed to freeze PlanningBaseline: "+err.Error(), http.StatusConflict)
		return
	}

	if _, err = tx.ExecContext(ctx, `UPDATE costing_capacity_holds_v52 SET status='CONVERTED', updated_at=clock_timestamp() WHERE tenant_id=$1 AND sheet_id=$2::uuid AND status='HELD'`, tenant, sheetID); err != nil {
		http.Error(w, "Failed to convert capacity holds", http.StatusServiceUnavailable)
		return
	}
	if _, err = tx.ExecContext(ctx, `UPDATE costing_order_matrix_lines_v52 SET sheet_active=false WHERE tenant_id=$1 AND sheet_id=$2::uuid`, tenant, sheetID); err != nil {
		http.Error(w, "Failed to deactivate open UPC lines", http.StatusServiceUnavailable)
		return
	}
	if _, err = tx.ExecContext(ctx, `UPDATE costing_sheets_v52 SET state='CONFIRMED', updated_at=clock_timestamp() WHERE tenant_id=$1 AND id=$2::uuid`, tenant, sheetID); err != nil {
		http.Error(w, "Failed to confirm costing sheet", http.StatusServiceUnavailable)
		return
	}
	if err = s.appendCostingAudit(ctx, tx, tenant, "PLANNING_BASELINE", baselineID, req.ActorID, "MERCHANDISER", "CONFIRM_ORDER_HANDOFF", nil, json.RawMessage(payload), "Confirmed order and froze baseline"); err != nil {
		http.Error(w, "Failed to write confirmation audit event", http.StatusServiceUnavailable)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusOK, map[string]any{"baseline_id": baselineID, "po_id": poRef, "state": "CONFIRMED"})
}

func (s *EdgeServer) handleAssignedOBV52(w http.ResponseWriter, r *http.Request) {
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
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

	if r.Method == http.MethodGet {
		poID := strings.TrimSpace(r.URL.Query().Get("po_id"))
		rows, err := tx.QueryContext(ctx, `
			SELECT id::text, unit_id, po_id, ob_id, ob_version, plan_version, operation_id, operation_seq,
			       sam::double precision, target_qty, completed_qty, operator_id, operator_name,
			       machine_id, machine_no, machine_name, block_from::text, block_to::text,
			       status, changed_by, changer_role, change_reason, changed_at
			FROM ob_assignments_v52
			WHERE tenant_id=$1 AND ($2='' OR po_id=$2) AND status='ASSIGNED'
			ORDER BY po_id ASC, operation_seq ASC`, tenant, poID)
		if err != nil {
			http.Error(w, "Failed to query assigned OB", http.StatusServiceUnavailable)
			return
		}
		defer rows.Close()
		out := []map[string]any{}
		for rows.Next() {
			var id, unit, po, obID, opID, empID, empName, mID, mNo, mName, bFrom, bTo, status, chgBy, role, reason string
			var obVer, planVer, opSeq, tgt, comp int
			var sam float64
			var chgAt time.Time
			if err = rows.Scan(&id, &unit, &po, &obID, &obVer, &planVer, &opID, &opSeq, &sam, &tgt, &comp,
				&empID, &empName, &mID, &mNo, &mName, &bFrom, &bTo, &status, &chgBy, &role, &reason, &chgAt); err != nil {
				http.Error(w, "Failed to read assigned OB row", http.StatusServiceUnavailable)
				return
			}
			out = append(out, map[string]any{
				"id": id, "unit_id": unit, "po_id": po, "ob_id": obID, "ob_version": obVer,
				"plan_version": planVer, "operation_id": opID, "operation_seq": opSeq,
				"sam": sam, "target_qty": tgt, "completed_qty": comp,
				"operator_id": empID, "operator_name": empName,
				"machine_id": mID, "machine_no": mNo, "machine_name": mName,
				"block_from": bFrom, "block_to": bTo, "status": status,
				"changed_by": chgBy, "changer_role": role, "change_reason": reason, "changed_at": chgAt,
			})
		}
		if err = rows.Err(); err != nil {
			http.Error(w, "Assigned OB scan failed", http.StatusServiceUnavailable)
			return
		}
		if err = tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusServiceUnavailable)
			return
		}
		docJSON(w, http.StatusOK, map[string]any{"assigned_ob": out})
		return
	}

	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if _, authCode, authErr := s.authorizeV55Write(ctx, tx, r, tenant, "planning.approve", "ie_lead", "ASSIGNED_OB_WRITE_V1", ""); authErr != nil {
		docJSON(w, authCode, map[string]string{"error": authErr.Error()})
		return
	}

	var req struct {
		UnitID       string `json:"unit_id"`
		POID         string `json:"po_id"`
		OBID         string `json:"ob_id"`
		OBVersion    int    `json:"ob_version"`
		ChangedBy    string `json:"changed_by"`
		ChangerRole  string `json:"changer_role"`
		ChangeReason string `json:"change_reason"`
		Operations   []struct {
			OperationID  string  `json:"operation_id"`
			OperationSeq int     `json:"operation_seq"`
			SAM          float64 `json:"sam"`
			TargetQty    int     `json:"target_qty"`
			OperatorID   string  `json:"operator_id"`
			OperatorName string  `json:"operator_name"`
			MachineID    string  `json:"machine_id"`
			MachineNo    string  `json:"machine_no"`
			MachineName  string  `json:"machine_name"`
			BlockFrom    string  `json:"block_from"`
			BlockTo      string  `json:"block_to"`
		} `json:"operations"`
	}
	if !candidateJSONBody(w, r, 131072, &req) {
		return
	}
	role := strings.ToUpper(strings.TrimSpace(req.ChangerRole))
	if role != "PLANNING_MANAGER" && role != "IE" && role != "FACTORY_MANAGER" && role != "SUPERVISOR" {
		http.Error(w, "ERR_V14_UNAUTHORIZED_ROLE_FOR_OB_ASSIGNMENT_OR_SHUFFLE", http.StatusForbidden)
		return
	}
	if strings.TrimSpace(req.ChangedBy) == "" || len(req.Operations) == 0 {
		http.Error(w, "ERR_V13_CHANGER_ID_AND_OPERATIONS_REQUIRED", http.StatusBadRequest)
		return
	}

	var curPlanVer int
	err = tx.QueryRowContext(ctx, `
		SELECT COALESCE(MAX(plan_version), 0) FROM ob_assignments_v52
		WHERE tenant_id=$1 AND po_id=$2`, tenant, req.POID).Scan(&curPlanVer)
	if err != nil {
		http.Error(w, "Failed to query current plan version", http.StatusServiceUnavailable)
		return
	}
	nextPlanVer := curPlanVer + 1

	if _, err = tx.ExecContext(ctx, `
		UPDATE ob_assignments_v52 SET status='SUPERSEDED'
		WHERE tenant_id=$1 AND po_id=$2 AND status='ASSIGNED'`, tenant, req.POID); err != nil {
		http.Error(w, "Failed to supersede prior OB assignments", http.StatusServiceUnavailable)
		return
	}

	for _, op := range req.Operations {
		if !validCanonicalID(op.OperatorID) || !validCanonicalID(op.MachineID) {
			http.Error(w, "ERR_INVALID_OPERATOR_OR_MACHINE_ID", http.StatusUnprocessableEntity)
			return
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO ob_assignments_v52 (
				tenant_id, unit_id, po_id, ob_id, ob_version, plan_version,
				operation_id, operation_seq, sam, target_qty,
				operator_id, operator_name, machine_id, machine_no, machine_name,
				block_from, block_to, status, changed_by, changer_role, change_reason
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16::date,$17::date,'ASSIGNED',$18,$19,$20)`,
			tenant, req.UnitID, req.POID, req.OBID, req.OBVersion, nextPlanVer,
			op.OperationID, op.OperationSeq, op.SAM, op.TargetQty,
			op.OperatorID, op.OperatorName, op.MachineID, op.MachineNo, op.MachineName,
			op.BlockFrom, op.BlockTo, req.ChangedBy, role, req.ChangeReason)
		if err != nil {
			http.Error(w, "Failed to save assigned OB operation: "+err.Error(), http.StatusUnprocessableEntity)
			return
		}
	}
	if err = s.appendCostingAudit(ctx, tx, tenant, "ASSIGNED_OB", req.POID, req.ChangedBy, role, "PUBLISH_PLAN_VERSION", nil, map[string]any{"plan_version": nextPlanVer}, req.ChangeReason); err != nil {
		http.Error(w, "Failed to write OB assignment audit event", http.StatusServiceUnavailable)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusCreated, map[string]any{"po_id": req.POID, "plan_version": nextPlanVer, "status": "ASSIGNED"})
}

func (s *EdgeServer) handleAssignedOBPieceScanoutV52(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	var req struct {
		POID        string `json:"po_id"`
		OperationID string `json:"operation_id"`
		PiecesDelta int    `json:"pieces_delta"`
	}
	if !candidateJSONBody(w, r, 8192, &req) || req.PiecesDelta <= 0 {
		http.Error(w, "Invalid scanout payload", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()
	if _, authCode, authErr := s.authorizeV55Write(ctx, tx, r, tenant, "sewing.complete", "sewing_operator", "ASSIGNED_OB_SCANOUT_V1", ""); authErr != nil {
		docJSON(w, authCode, map[string]string{"error": authErr.Error()})
		return
	}

	var status string
	var comp, tgt int
	err = tx.QueryRowContext(ctx, `
		UPDATE ob_assignments_v52
		SET completed_qty = completed_qty + $4
		WHERE tenant_id=$1 AND po_id=$2 AND operation_id=$3 AND status='ASSIGNED'
		RETURNING status, completed_qty, target_qty`,
		tenant, req.POID, req.OperationID, req.PiecesDelta).Scan(&status, &comp, &tgt)
	if err != nil {
		http.Error(w, "Active OB assignment not found", http.StatusNotFound)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusOK, map[string]any{
		"po_id": req.POID, "operation_id": req.OperationID,
		"completed_qty": comp, "target_qty": tgt,
		"status": status, "auto_released": status == "RELEASED",
	})
}

func (s *EdgeServer) handleCheckerStagePassV52(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		GarmentID   string            `json:"garment_id"`
		CheckerID   string            `json:"checker_id"`
		StageOps    []string          `json:"stage_operations"`
		RecordedOps []string          `json:"recorded_operations"`
		StationByOp map[string]string `json:"station_by_op"`
	}
	if !candidateJSONBody(w, r, 32768, &req) {
		return
	}
	recSet := map[string]bool{}
	for _, op := range req.RecordedOps {
		recSet[op] = true
	}
	backCredited := []string{}
	missedReadStations := []string{}
	for _, op := range req.StageOps {
		if !recSet[op] {
			backCredited = append(backCredited, op)
			if stn, ok := req.StationByOp[op]; ok {
				missedReadStations = append(missedReadStations, stn)
			}
		}
	}
	docJSON(w, http.StatusOK, map[string]any{
		"garment_id":             req.GarmentID,
		"checker_id":             req.CheckerID,
		"back_credited_ops":      backCredited,
		"missed_read_stations":   missedReadStations,
		"authoritative_stage_ok": true,
	})
}

func (s *EdgeServer) handleWorkstationStoppageV52(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	var req struct {
		PlantID     string `json:"plant_id"`
		LineID      string `json:"line_id"`
		StationID   string `json:"station_id"`
		OperatorID  string `json:"operator_id"`
		OperationID string `json:"operation_id"`
		Category    string `json:"category"`
	}
	if !candidateJSONBody(w, r, 16384, &req) {
		return
	}
	if !validCanonicalID(req.StationID) || !validCanonicalID(req.OperatorID) {
		http.Error(w, "ERR_INVALID_STATION_OR_OPERATOR_ID", http.StatusUnprocessableEntity)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()
	if _, authCode, authErr := s.authorizeV55Write(ctx, tx, r, tenant, "sewing.complete", "line_supervisor", "WORKSTATION_STOPPAGE_V1", req.OperatorID); authErr != nil {
		docJSON(w, authCode, map[string]string{"error": authErr.Error()})
		return
	}

	var id string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO workstation_stoppages_v52 (
			tenant_id, plant_id, line_id, station_id, operator_id, operation_id,
			category, started_at, supervisor_alerted_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,clock_timestamp(),clock_timestamp())
		RETURNING id::text`,
		tenant, nonEmptyOr(req.PlantID, "PLANT_DEFAULT"), req.LineID, req.StationID,
		req.OperatorID, req.OperationID, strings.ToUpper(req.Category)).Scan(&id)
	if err != nil {
		http.Error(w, "Failed to log stoppage: "+err.Error(), http.StatusUnprocessableEntity)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusCreated, map[string]any{"stoppage_id": id, "supervisor_alerted": true})
}

func (s *EdgeServer) handleOperatorSkillMatrixV52(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, `
		SELECT a.operator_id, a.operator_name, a.operation_id,
		       SUM(a.completed_qty)::int AS pieces,
		       SUM(a.completed_qty * a.sam)::double precision AS earned_min,
		       COALESCE((
		           SELECT COUNT(*) FROM operator_defect_ledger_v52 d
		           WHERE d.tenant_id=a.tenant_id AND d.responsible_operator_id=a.operator_id
		             AND d.operation_id=a.operation_id
		       ), 0)::int AS defects,
		       COALESCE((
		           SELECT COUNT(*) FROM operator_defect_ledger_v52 d
		           WHERE d.tenant_id=a.tenant_id AND d.responsible_operator_id=a.operator_id
		             AND d.operation_id=a.operation_id AND d.status='OPEN'
		       ), 0)::int AS open_alterations
		FROM ob_assignments_v52 a
		WHERE a.tenant_id=$1
		GROUP BY a.tenant_id, a.operator_id, a.operator_name, a.operation_id
		ORDER BY a.operator_id, a.operation_id`, tenant)
	if err != nil {
		http.Error(w, "Failed to query skill matrix", http.StatusServiceUnavailable)
		return
	}
	defer rows.Close()
	matrix := []map[string]any{}
	for rows.Next() {
		var opID, opName, operation string
		var pcs, defects, openAlt int
		var earnedMin float64
		if err = rows.Scan(&opID, &opName, &operation, &pcs, &earnedMin, &defects, &openAlt); err != nil {
			http.Error(w, "Failed to read skill matrix row", http.StatusServiceUnavailable)
			return
		}
		dhu := 0.0
		if pcs > 0 {
			dhu = (float64(defects) / float64(pcs)) * 100.0
		}
		matrix = append(matrix, map[string]any{
			"operator_id": opID, "operator_name": opName, "operation_id": operation,
			"pieces_completed": pcs, "earned_sam_minutes": earnedMin,
			"dhu": dhu, "open_alterations": openAlt,
		})
	}
	if err = rows.Err(); err != nil {
		http.Error(w, "Skill matrix scan failed", http.StatusServiceUnavailable)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusOK, map[string]any{"skill_matrix": matrix})
}

func (s *EdgeServer) handleOutsideProcessChallanV52(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	var req struct {
		PlantID     string `json:"plant_id"`
		LotNumber   string `json:"lot_number"`
		VendorID    string `json:"vendor_id"`
		ProcessCode string `json:"process_code"`
		POID        string `json:"po_id"`
		StyleID     string `json:"style_id"`
		ColorCode   string `json:"color_code"`
		SentQty     int    `json:"sent_qty"`
		TagsSent    int    `json:"tags_sent"`
		SLAHours    int    `json:"agreed_turnaround_hours"`
	}
	if !candidateJSONBody(w, r, 16384, &req) {
		return
	}
	h := sha256.Sum256([]byte(tenant + "|" + req.LotNumber))
	barcode := "CHLN-" + strings.ToUpper(hex.EncodeToString(h[:8]))

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()
	if _, authCode, authErr := s.authorizeV55Write(ctx, tx, r, tenant, "jobwork.outward", "jobwork_incharge", "OUTSIDE_PROCESS_CHALLAN_V1", ""); authErr != nil {
		docJSON(w, authCode, map[string]string{"error": authErr.Error()})
		return
	}

	var id string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO outside_process_challans_v52 (
			tenant_id, plant_id, lot_number, challan_barcode, vendor_id, process_code,
			po_id, style_id, color_code, sent_qty, tags_sent_count, agreed_turnaround_hours
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		RETURNING id::text`,
		tenant, nonEmptyOr(req.PlantID, "PLANT_DEFAULT"), req.LotNumber, barcode, req.VendorID,
		req.ProcessCode, req.POID, req.StyleID, req.ColorCode, req.SentQty, req.TagsSent,
		nonZeroInt(req.SLAHours, 48)).Scan(&id)
	if err != nil {
		http.Error(w, "Failed to issue vendor challan: "+err.Error(), http.StatusUnprocessableEntity)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusCreated, map[string]any{"challan_id": id, "challan_barcode": barcode})
}

func (s *EdgeServer) handleReusableRollTagIntervalV52(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	var req struct {
		Action        string `json:"action"`
		PlantID       string `json:"plant_id"`
		EPCHex        string `json:"epc_hex"`
		TagType       string `json:"tag_type"`
		TargetType    string `json:"target_type"`
		TargetID      string `json:"target_id"`
		ActorID       string `json:"actor_id"`
		ReleaseReason string `json:"release_reason"`
	}
	if !candidateJSONBody(w, r, 16384, &req) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()
	actor, authCode, authErr := s.authorizeV55Write(ctx, tx, r, tenant, "stores.move", "store_operator", "ROLL_TAG_INTERVAL_V1", req.ActorID)
	if authErr != nil {
		docJSON(w, authCode, map[string]string{"error": authErr.Error()})
		return
	}
	req.ActorID = actor

	epc := strings.ToUpper(strings.TrimSpace(req.EPCHex))
	if strings.ToUpper(req.Action) == "RELEASE" {
		if _, err = tx.ExecContext(ctx, `
			UPDATE roll_tag_mappings_v52
			SET released_at=clock_timestamp(), release_reason=$3
			WHERE tenant_id=$1 AND epc_hex=$2 AND released_at IS NULL`,
			tenant, epc, nonEmptyOr(req.ReleaseReason, "COMPLETED_AND_RETURNED_TO_POOL")); err != nil {
			http.Error(w, "Failed to release tag mapping", http.StatusServiceUnavailable)
			return
		}
		if err = tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusServiceUnavailable)
			return
		}
		docJSON(w, http.StatusOK, map[string]any{"epc_hex": epc, "status": "UNUSED_IN_POOL"})
		return
	}

	var id string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO roll_tag_mappings_v52 (
			tenant_id, plant_id, epc_hex, tag_type, target_type, target_id, mapped_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7)
		RETURNING id::text`,
		tenant, nonEmptyOr(req.PlantID, "PLANT_DEFAULT"), epc,
		nonEmptyOr(strings.ToUpper(req.TagType), "ACTIVE"),
		nonEmptyOr(strings.ToUpper(req.TargetType), "ROLL"),
		req.TargetID, req.ActorID).Scan(&id)
	if err != nil {
		http.Error(w, "ERR_TAG_ALREADY_MAPPED_OR_INVALID: "+err.Error(), http.StatusConflict)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusCreated, map[string]any{"mapping_id": id, "epc_hex": epc, "status": "MAPPED"})
}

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

func (s *EdgeServer) handleCostingRatesV52(w http.ResponseWriter, r *http.Request) {
	tenant, ok := sop2Ready(s, w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	if r.Method == http.MethodGet {
		rows, err := tx.QueryContext(ctx, `
			SELECT unit_id, period_label, total_factory_expense::double precision,
			       total_paid_work_minutes::double precision, cpm::double precision,
			       TRIM(base_currency), default_overhead_pct::double precision,
			       min_margin_floor_pct::double precision, active
			FROM cost_rates_v52
			WHERE tenant_id=$1
			ORDER BY active DESC, period_label DESC, unit_id ASC LIMIT 50`, tenant)
		if err != nil {
			http.Error(w, "Failed to query cost rates", http.StatusServiceUnavailable)
			return
		}
		defer rows.Close()
		items := []map[string]any{}
		for rows.Next() {
			var unit, period, curr string
			var exp, mins, cpm, oh, floor float64
			var active bool
			if err = rows.Scan(&unit, &period, &exp, &mins, &cpm, &curr, &oh, &floor, &active); err != nil {
				http.Error(w, "Failed to read cost rate row", http.StatusServiceUnavailable)
				return
			}
			items = append(items, map[string]any{
				"unit_id": unit, "period_label": period,
				"total_factory_expense": exp, "total_paid_work_minutes": mins,
				"cpm": cpm, "base_currency": curr,
				"default_overhead_pct": oh, "min_margin_floor_pct": floor, "active": active,
			})
		}
		if err = tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusServiceUnavailable)
			return
		}
		docJSON(w, http.StatusOK, map[string]any{"rates": items})
		return
	}

	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		UnitID               string  `json:"unit_id"`
		PeriodLabel          string  `json:"period_label"`
		TotalFactoryExpense  float64 `json:"total_factory_expense"`
		TotalPaidWorkMinutes float64 `json:"total_paid_work_minutes"`
		BaseCurrency         string  `json:"base_currency"`
		DefaultOverheadPct   float64 `json:"default_overhead_pct"`
		MinMarginFloorPct    float64 `json:"min_margin_floor_pct"`
		ActorID              string  `json:"actor_id"`
	}
	if !candidateJSONBody(w, r, 16384, &req) {
		return
	}
	actor, authOK := s.sop2AuthorizeTx(ctx, tx, w, r, tenant, "orders.manage", "finance", "COSTING_RATE_V1", req.ActorID)
	if !authOK {
		return
	}
	unitID := strings.TrimSpace(req.UnitID)
	period := strings.TrimSpace(req.PeriodLabel)
	if unitID == "" || period == "" || req.TotalFactoryExpense < 0 || req.TotalPaidWorkMinutes <= 0 {
		http.Error(w, "unit_id, period_label, non-negative expense, and positive paid minutes are required", http.StatusBadRequest)
		return
	}
	curr := strings.ToUpper(nonEmptyOr(req.BaseCurrency, "USD"))
	if len(curr) != 3 {
		curr = "USD"
	}
	floor := req.MinMarginFloorPct
	if floor <= 0 {
		floor = 8.0
	}
	var cpm float64
	err = tx.QueryRowContext(ctx, `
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
		tenant, unitID, period, req.TotalFactoryExpense, req.TotalPaidWorkMinutes,
		curr, req.DefaultOverheadPct, floor, actor).Scan(&cpm)
	if err != nil {
		http.Error(w, "Failed to save cost rate: "+err.Error(), http.StatusUnprocessableEntity)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusCreated, map[string]any{
		"unit_id": unitID, "period_label": period, "cpm": cpm, "base_currency": curr, "active": true,
	})
}
