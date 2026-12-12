// Author: Sunil Jain, CyberinQ LLC
// Block A (v64): Prospect / RFQ Iterative Quote Negotiation Rounds & Quote-to-PO Diff + Promotion.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"
)

type negotiationRoundV64 struct {
	ID                string          `json:"id"`
	SheetID           string          `json:"sheet_id,omitempty"`
	RFQCode           string          `json:"rfq_code"`
	StyleCode         string          `json:"style_code"`
	BuyerName         string          `json:"buyer_name"`
	RoundNo           int             `json:"round_no"`
	Party             string          `json:"party"`
	QuotedFOB         float64         `json:"quoted_fob"`
	Currency          string          `json:"currency"`
	TargetQty         int             `json:"target_qty"`
	RequestedShipDate string          `json:"requested_ship_date,omitempty"`
	Incoterms         string          `json:"incoterms"`
	PaymentTerms      string          `json:"payment_terms"`
	MarginPct         float64         `json:"margin_pct"`
	Notes             string          `json:"notes"`
	LinkedPONumber    string          `json:"linked_po_number,omitempty"`
	PODiff            json.RawMessage `json:"po_diff,omitempty"`
	Status            string          `json:"status"`
	ActorID           string          `json:"actor_id"`
	CreatedAt         string          `json:"created_at"`
}

func (s *EdgeServer) handleCostingNegotiationsV64(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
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
		sheetID := strings.TrimSpace(r.URL.Query().Get("sheet_id"))
		style := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("style_code")))
		rfq := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("rfq_code")))

		query := `
			SELECT id::text, COALESCE(sheet_id::text,''), rfq_code, style_code, buyer_name,
			       round_no, party, quoted_fob, currency, target_qty,
			       COALESCE(requested_ship_date::text,''), incoterms, payment_terms,
			       margin_pct, notes, linked_po_number, COALESCE(po_diff_json,'{}'::jsonb),
			       status, actor_id, created_at
			FROM public.quote_negotiation_rounds_v64
			WHERE tenant_id=$1`
		args := []any{tenant}
		if sheetID != "" && cutDraftUUID.MatchString(sheetID) {
			args = append(args, sheetID)
			query += fmt.Sprintf(" AND sheet_id=$%d::uuid", len(args))
		} else if style != "" {
			args = append(args, style)
			query += fmt.Sprintf(" AND UPPER(style_code)=$%d", len(args))
		} else if rfq != "" {
			args = append(args, rfq)
			query += fmt.Sprintf(" AND UPPER(rfq_code)=$%d", len(args))
		}
		query += " ORDER BY created_at DESC, round_no DESC LIMIT 100"

		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			http.Error(w, "Failed to query negotiation rounds", http.StatusInternalServerError)
			return
		}
		defer rows.Close()
		out := []negotiationRoundV64{}
		for rows.Next() {
			var rec negotiationRoundV64
			var created time.Time
			var rawDiff []byte
			if err := rows.Scan(
				&rec.ID, &rec.SheetID, &rec.RFQCode, &rec.StyleCode, &rec.BuyerName,
				&rec.RoundNo, &rec.Party, &rec.QuotedFOB, &rec.Currency, &rec.TargetQty,
				&rec.RequestedShipDate, &rec.Incoterms, &rec.PaymentTerms,
				&rec.MarginPct, &rec.Notes, &rec.LinkedPONumber, &rawDiff,
				&rec.Status, &rec.ActorID, &created,
			); err != nil {
				continue
			}
			rec.PODiff = rawDiff
			rec.CreatedAt = created.UTC().Format(time.RFC3339)
			out = append(out, rec)
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"rounds": out})
		return
	}

	var req struct {
		SheetID           string  `json:"sheet_id"`
		RFQCode           string  `json:"rfq_code"`
		StyleCode         string  `json:"style_code"`
		BuyerName         string  `json:"buyer_name"`
		Party             string  `json:"party"`
		QuotedFOB         float64 `json:"quoted_fob"`
		Currency          string  `json:"currency"`
		TargetQty         int     `json:"target_qty"`
		RequestedShipDate string  `json:"requested_ship_date"`
		Incoterms         string  `json:"incoterms"`
		PaymentTerms      string  `json:"payment_terms"`
		MarginPct         float64 `json:"margin_pct"`
		Notes             string  `json:"notes"`
	}
	if !candidateJSONBody(w, r, 32768, &req) {
		return
	}
	req.StyleCode = strings.ToUpper(strings.TrimSpace(req.StyleCode))
	req.RFQCode = strings.ToUpper(strings.TrimSpace(req.RFQCode))
	req.Party = strings.ToUpper(strings.TrimSpace(req.Party))
	if req.StyleCode == "" && req.RFQCode == "" {
		http.Error(w, "style_code or rfq_code required", http.StatusBadRequest)
		return
	}
	switch req.Party {
	case "FACTORY_QUOTE", "BUYER_COUNTER", "CONVERGED_DEAL", "PO_RECEIVED":
	default:
		req.Party = "FACTORY_QUOTE"
	}
	if req.Currency == "" {
		req.Currency = "USD"
	}
	if req.Incoterms == "" {
		req.Incoterms = "FOB"
	}
	if req.RFQCode == "" {
		req.RFQCode = "RFQ-" + req.StyleCode
	}
	status := "OPEN"
	switch req.Party {
	case "BUYER_COUNTER":
		status = "COUNTERED"
	case "CONVERGED_DEAL":
		status = "CONVERGED"
	case "PO_RECEIVED":
		status = "CONVERTED_TO_PO"
	}

	var nextRound int
	_ = tx.QueryRowContext(ctx, `
		SELECT COALESCE(MAX(round_no), 0) + 1
		FROM public.quote_negotiation_rounds_v64
		WHERE tenant_id=$1 AND (UPPER(style_code)=$2 OR UPPER(rfq_code)=$3)`,
		tenant, req.StyleCode, req.RFQCode,
	).Scan(&nextRound)
	if nextRound < 1 {
		nextRound = 1
	}

	var sheetParam any
	if cutDraftUUID.MatchString(strings.TrimSpace(req.SheetID)) {
		sheetParam = strings.TrimSpace(req.SheetID)
	}
	var shipDateParam any
	if len(strings.TrimSpace(req.RequestedShipDate)) >= 10 {
		shipDateParam = strings.TrimSpace(req.RequestedShipDate)[:10]
	}

	actor := resolveOperatorID(r, "merchandiser")
	var newID string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO public.quote_negotiation_rounds_v64 (
			tenant_id, sheet_id, rfq_code, style_code, buyer_name, round_no, party,
			quoted_fob, currency, target_qty, requested_ship_date, incoterms, payment_terms,
			margin_pct, notes, status, actor_id
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)
		RETURNING id::text`,
		tenant, sheetParam, req.RFQCode, req.StyleCode, strings.TrimSpace(req.BuyerName),
		nextRound, req.Party, math.Max(0, req.QuotedFOB), req.Currency, maxInt(0, req.TargetQty),
		shipDateParam, req.Incoterms, strings.TrimSpace(req.PaymentTerms),
		req.MarginPct, strings.TrimSpace(req.Notes), status, actor,
	).Scan(&newID)
	if err != nil {
		http.Error(w, "Failed to record negotiation round: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if err := tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusCreated, map[string]any{
		"id":       newID,
		"round_no": nextRound,
		"party":    req.Party,
		"status":   status,
	})
}

func (s *EdgeServer) handleCostingLinkPODiffV64(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	var req struct {
		SheetID        string  `json:"sheet_id"`
		RFQCode        string  `json:"rfq_code"`
		StyleCode      string  `json:"style_code"`
		IntakeID       string  `json:"intake_id"`
		PONumber       string  `json:"po_number"`
		QuotedFOB      float64 `json:"quoted_fob"`
		QuotedQty      int     `json:"quoted_qty"`
		QuotedMargin   float64 `json:"quoted_margin_pct"`
		QuotedShip     string  `json:"quoted_ship_date"`
		POUnitFOB      float64 `json:"po_unit_fob"`
		POShipDate     string  `json:"po_ship_date"`
		PromoteToOB    bool    `json:"promote_to_ob"`
		CEOOverride    bool    `json:"ceo_override"`
		OverrideReason string  `json:"override_reason"`
	}
	if !candidateJSONBody(w, r, 32768, &req) {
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

	// 1. Load target PO from order_intakes_v5
	var intakeID, poNum, poStyle string
	var poQty int64
	if strings.TrimSpace(req.IntakeID) != "" {
		err = tx.QueryRowContext(ctx, `
			SELECT id, po_number, style_code, ordered_qty
			FROM public.order_intakes_v5
			WHERE tenant_id=$1 AND id=$2`, tenant, strings.TrimSpace(req.IntakeID),
		).Scan(&intakeID, &poNum, &poStyle, &poQty)
	} else if strings.TrimSpace(req.PONumber) != "" {
		err = tx.QueryRowContext(ctx, `
			SELECT id, po_number, style_code, ordered_qty
			FROM public.order_intakes_v5
			WHERE tenant_id=$1 AND UPPER(po_number)=UPPER($2)
			ORDER BY captured_at DESC LIMIT 1`, tenant, strings.TrimSpace(req.PONumber),
		).Scan(&intakeID, &poNum, &poStyle, &poQty)
	} else {
		http.Error(w, "intake_id or po_number required", http.StatusBadRequest)
		return
	}
	if err == sql.ErrNoRows {
		http.Error(w, "Saved PO intake not found in Module 02", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "Failed to load PO intake: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Load PO colorway & SKU breakdown
	colorSet := map[string]int64{}
	skuCount := 0
	sRows, err := tx.QueryContext(ctx, `
		SELECT color_code, ordered_qty FROM public.order_intake_skus_v5
		WHERE tenant_id=$1 AND intake_id=$2`, tenant, intakeID)
	if err == nil {
		for sRows.Next() {
			var c string
			var q int64
			if sRows.Scan(&c, &q) == nil {
				colorSet[strings.ToUpper(strings.TrimSpace(c))] += q
				skuCount++
			}
		}
		sRows.Close()
	}

	// 2. Load latest converged (or latest) negotiation round if caller omitted baseline quote numbers
	styleKey := strings.ToUpper(strings.TrimSpace(req.StyleCode))
	if styleKey == "" {
		styleKey = strings.ToUpper(strings.TrimSpace(poStyle))
	}
	rfqKey := strings.ToUpper(strings.TrimSpace(req.RFQCode))
	if rfqKey == "" {
		rfqKey = "RFQ-" + styleKey
	}
	var lastFOB, lastMargin float64
	var lastQty, lastRound int
	var lastBuyer, lastShip, lastIncoterms, lastPayment string
	_ = tx.QueryRowContext(ctx, `
		SELECT round_no, buyer_name, quoted_fob, target_qty, margin_pct,
		       COALESCE(requested_ship_date::text,''), incoterms, payment_terms
		FROM public.quote_negotiation_rounds_v64
		WHERE tenant_id=$1 AND (UPPER(style_code)=$2 OR UPPER(rfq_code)=$3)
		ORDER BY (CASE WHEN party='CONVERGED_DEAL' THEN 0 ELSE 1 END), round_no DESC, created_at DESC
		LIMIT 1`, tenant, styleKey, rfqKey,
	).Scan(&lastRound, &lastBuyer, &lastFOB, &lastQty, &lastMargin, &lastShip, &lastIncoterms, &lastPayment)

	quotedQty := req.QuotedQty
	if quotedQty <= 0 {
		quotedQty = lastQty
	}
	quotedFOB := req.QuotedFOB
	if quotedFOB <= 0 {
		quotedFOB = lastFOB
	}
	quotedMargin := req.QuotedMargin
	if quotedMargin == 0 {
		quotedMargin = lastMargin
	}
	quotedShip := strings.TrimSpace(req.QuotedShip)
	if quotedShip == "" {
		quotedShip = lastShip
	}
	poFOB := req.POUnitFOB
	if poFOB <= 0 {
		poFOB = quotedFOB
	}

	qtyDelta := int(poQty) - quotedQty
	qtyDeltaPct := 0.0
	if quotedQty > 0 {
		qtyDeltaPct = math.Round((float64(qtyDelta)/float64(quotedQty))*1000) / 10
	}
	fobDelta := math.Round((poFOB-quotedFOB)*10000) / 10000
	revenueDelta := math.Round((float64(poQty)*poFOB-float64(quotedQty)*quotedFOB)*100) / 100
	marginDeltaPct := 0.0
	if quotedFOB > 0 && poFOB > 0 {
		costBase := quotedFOB * (1.0 - quotedMargin/100.0)
		newMargin := ((poFOB - costBase) / poFOB) * 100.0
		marginDeltaPct = math.Round((newMargin-quotedMargin)*100) / 100
		if poFOB < costBase-0.0001 {
			if !req.CEOOverride || !isCEOOrApprover(r) || len(strings.TrimSpace(req.OverrideReason)) < 10 {
				docJSON(w, http.StatusConflict, map[string]any{
					"error":        "ERR_PO_BELOW_COST_REQUIRES_CEO_OVERRIDE",
					"po_fob":       poFOB,
					"cost_base":    math.Round(costBase*10000) / 10000,
					"new_margin":   math.Round(newMargin*100) / 100,
					"requirements": "CEO/Approver must pass ceo_override=true with override_reason (min 10 chars)",
				})
				return
			}
		}
	}
	shipDeltaDays := 0
	if len(quotedShip) >= 10 && len(strings.TrimSpace(req.POShipDate)) >= 10 {
		t1, e1 := time.Parse("2006-01-02", quotedShip[:10])
		t2, e2 := time.Parse("2006-01-02", strings.TrimSpace(req.POShipDate)[:10])
		if e1 == nil && e2 == nil {
			shipDeltaDays = int(t2.Sub(t1).Hours() / 24)
		}
	}

	alerts := []string{}
	if math.Abs(qtyDeltaPct) >= 10 {
		alerts = append(alerts, fmt.Sprintf("PO quantity drifted %.1f%% (%+d pcs vs. quoted %d pcs) — re-verify fabric MOQ & sewing line days.", qtyDeltaPct, qtyDelta, quotedQty))
	}
	if fobDelta < -0.01 {
		alerts = append(alerts, fmt.Sprintf("PO unit price is $%.2f lower than converged quote (margin impact %.2f%%) — requires CEO sign-off.", math.Abs(fobDelta), marginDeltaPct))
	}
	if shipDeltaDays < 0 {
		alerts = append(alerts, fmt.Sprintf("PO ship date pulled forward by %d day(s) — check critical path & vendor lead times.", -shipDeltaDays))
	}
	if len(alerts) == 0 {
		alerts = append(alerts, "PO matches converged quote terms within commercial tolerance — ready to promote into official Operation Bulletin & Hard Locks.")
	}

	diffObj := map[string]any{
		"intake_id":         intakeID,
		"po_number":         poNum,
		"po_style_code":     poStyle,
		"quoted_qty":        quotedQty,
		"po_qty":            poQty,
		"qty_delta":         qtyDelta,
		"qty_delta_pct":     qtyDeltaPct,
		"quoted_fob":        quotedFOB,
		"po_fob":            poFOB,
		"fob_delta":         fobDelta,
		"revenue_delta_usd": revenueDelta,
		"margin_delta_pct":  marginDeltaPct,
		"quoted_ship_date":  quotedShip,
		"po_ship_date":      strings.TrimSpace(req.POShipDate),
		"ship_delta_days":   shipDeltaDays,
		"po_sku_lines":      skuCount,
		"po_colorways":      colorSet,
		"commercial_alerts": alerts,
	}
	diffBytes, _ := json.Marshal(diffObj)

	var sheetParam any
	if cutDraftUUID.MatchString(strings.TrimSpace(req.SheetID)) {
		sheetParam = strings.TrimSpace(req.SheetID)
	}
	var shipParam any
	if len(strings.TrimSpace(req.POShipDate)) >= 10 {
		shipParam = strings.TrimSpace(req.POShipDate)[:10]
	} else if len(quotedShip) >= 10 {
		shipParam = quotedShip[:10]
	}
	actor := resolveOperatorID(r, "merchandiser")
	nextRound := lastRound + 1
	if nextRound < 1 {
		nextRound = 1
	}

	var recID string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO public.quote_negotiation_rounds_v64 (
			tenant_id, sheet_id, rfq_code, style_code, buyer_name, round_no, party,
			quoted_fob, currency, target_qty, requested_ship_date, incoterms, payment_terms,
			margin_pct, notes, linked_po_number, po_diff_json, status, actor_id
		) VALUES ($1,$2,$3,$4,$5,$6,'PO_RECEIVED',$7,'USD',$8,$9,$10,$11,$12,$13,$14,$15::jsonb,'CONVERTED_TO_PO',$16)
		RETURNING id::text`,
		tenant, sheetParam, rfqKey, styleKey, nonEmptyOr(lastBuyer, "BUYER"),
		nextRound, poFOB, int(poQty), shipParam, nonEmptyOr(lastIncoterms, "FOB"),
		lastPayment, quotedMargin+marginDeltaPct,
		fmt.Sprintf("Formal PO %s linked to quote & diffed (%+d pcs, FOB Δ $%.2f).", poNum, qtyDelta, fobDelta),
		poNum, string(diffBytes), actor,
	).Scan(&recID)
	if err != nil {
		http.Error(w, "Failed to save PO diff record: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Optional 1-click promotion: if a prior RFQ/Style OB exists, clone it into a new DRAFT OB for the formal PO
	promotedOBID := ""
	if req.PromoteToOB {
		var buyerOB, refNo, sizeRange, descOB, fabricOB string
		var shiftMin, plannedTarget int
		var targetEff float64
		var opsJSON, sumJSON []byte
		errOB := tx.QueryRowContext(ctx, `
			SELECT buyer, ref_no, size_range, description, fabric, shift_minutes, target_efficiency_pct,
			       planned_target_per_day, operations, summary
			FROM public.operation_bulletins_v59
			WHERE tenant_id=$1 AND UPPER(style_code)=$2
			ORDER BY updated_at DESC, version_no DESC LIMIT 1`, tenant, styleKey,
		).Scan(&buyerOB, &refNo, &sizeRange, &descOB, &fabricOB, &shiftMin, &targetEff, &plannedTarget, &opsJSON, &sumJSON)
		if errOB == nil && len(opsJSON) > 0 {
			var nextVer int
			_ = tx.QueryRowContext(ctx, `
				SELECT COALESCE(MAX(version_no), 0) + 1
				FROM public.operation_bulletins_v59
				WHERE tenant_id=$1 AND UPPER(style_code)=$2 AND UPPER(po_number)=UPPER($3)`,
				tenant, styleKey, poNum,
			).Scan(&nextVer)
			if nextVer < 1 {
				nextVer = 1
			}
			errIns := tx.QueryRowContext(ctx, `
				INSERT INTO public.operation_bulletins_v59 (
					tenant_id, style_code, po_number, version_no, status, buyer, ref_no, size_range,
					description, fabric, shift_minutes, target_efficiency_pct, planned_target_per_day,
					operations, summary, prepared_by, updated_at
				) VALUES ($1,$2,$3,$4,'DRAFT',$5,$6,$7,$8,$9,$10,$11,$12,$13::jsonb,$14::jsonb,$15,clock_timestamp())
				RETURNING id::text`,
				tenant, styleKey, poNum, nextVer, nonEmptyOr(buyerOB, lastBuyer), refNo, sizeRange,
				descOB, fabricOB, shiftMin, targetEff, plannedTarget, string(opsJSON), string(sumJSON), actor,
			).Scan(&promotedOBID)
			if errIns == nil && promotedOBID != "" {
				var ops []operationBulletinOp
				var sum operationBulletinSummary
				_ = json.Unmarshal(opsJSON, &ops)
				_ = json.Unmarshal(sumJSON, &sum)
				rec := operationBulletinRecord{
					ID:                  promotedOBID,
					StyleCode:           styleKey,
					PONumber:            poNum,
					VersionNo:           nextVer,
					Status:              "DRAFT",
					Buyer:               nonEmptyOr(buyerOB, lastBuyer),
					ShiftMinutes:        shiftMin,
					TargetEfficiencyPct: targetEff,
					PlannedTargetPerDay: plannedTarget,
					Operations:          ops,
					Summary:             sum,
				}
				_ = syncOBLocksForBulletinV62(ctx, tx, tenant, rec, "", strings.TrimSpace(req.POShipDate), nil, actor)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	obURL := fmt.Sprintf("/operation-bulletin?style=%s&po=%s", styleKey, poNum)
	docJSON(w, http.StatusOK, map[string]any{
		"id":             recID,
		"diff":           diffObj,
		"promoted_ob_id": promotedOBID,
		"ob_url":         obURL,
	})
}
