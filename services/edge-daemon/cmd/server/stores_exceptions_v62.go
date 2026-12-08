// Author: Sunil Jain, CyberinQ LLC
// Pragmatic Factory Exception, In-Flight Change & Excess Over-Run Engine (v62):
// Handles real-world garment factory chaos cleanly with immutable audit & cost impact:
// 1. Incoming Store QC Reject / RTV + Vendor Debit Note
// 2. Catastrophic In-Process Production Reject -> Automatic Recut Replenishment Lock
// 3. In-Flight Vendor Switch (short-close Vendor A PO -> spawn Vendor B PO + cost delta & shade alert)
// 4. In-Flight BOM Substitution (ECO split at cut/issued watermark)
// 5. In-Flight Buyer PO Amendment (qty up/down, date shift, buyer cancellation exposure)
// 6. Excess-to-Extra-Pieces Buyer Consent Over-Run Calculator & Approval Workflow
// 7. Physical Cycle-Count Reconciliation & Manager Override Hard-Lock Transfer
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"
)

type obExceptionRecordV62 struct {
	ID              string         `json:"id"`
	EventType       string         `json:"event_type"`
	BulletinID      string         `json:"bulletin_id,omitempty"`
	StyleCode       string         `json:"style_code,omitempty"`
	PONumber        string         `json:"po_number,omitempty"`
	SKUCode         string         `json:"sku_code,omitempty"`
	LotCode         string         `json:"lot_code,omitempty"`
	QtyDelta        float64        `json:"qty_delta"`
	ExtraPcs        int            `json:"extra_pcs"`
	CostImpactUSD   float64        `json:"cost_impact_usd"`
	BuyerConsentRef string         `json:"buyer_consent_ref,omitempty"`
	AgreedUnitPrice float64        `json:"agreed_unit_price"`
	Status          string         `json:"status"`
	RootCause       string         `json:"root_cause,omitempty"`
	Payload         map[string]any `json:"payload,omitempty"`
	CreatedBy       string         `json:"created_by"`
	ApprovedBy      string         `json:"approved_by,omitempty"`
	CreatedAt       time.Time      `json:"created_at"`
}

type excessOverrunComponent struct {
	SKUCode          string  `json:"sku_code"`
	UOM              string  `json:"uom"`
	ExcessQty        float64 `json:"excess_qty"`
	ConsumptionPerPc float64 `json:"consumption_per_pc"`
	MaxBuildablePcs  int     `json:"max_buildable_pcs"`
}

type excessOverrunEstimate struct {
	MaxExtraPcs           int                      `json:"max_extra_pcs"`
	BottleneckSKU         string                   `json:"bottleneck_sku,omitempty"`
	AgreedUnitPrice       float64                  `json:"agreed_unit_price"`
	RecoverableRevenueUSD float64                  `json:"recoverable_revenue_usd"`
	Components            []excessOverrunComponent `json:"components"`
}

// computeExcessOverrunEstimate calculates the maximum extra garments buildable from
// leftover excess material across all BOM SKUs (bottleneck-limited minimum).
func computeExcessOverrunEstimate(comps []excessOverrunComponent, fobPrice float64) excessOverrunEstimate {
	if len(comps) == 0 {
		return excessOverrunEstimate{AgreedUnitPrice: fobPrice, Components: []excessOverrunComponent{}}
	}
	out := make([]excessOverrunComponent, 0, len(comps))
	minPcs := -1
	bnSKU := ""
	for _, c := range comps {
		buildable := 0
		if c.ExcessQty > 0 && c.ConsumptionPerPc > 0 {
			buildable = int(math.Floor(c.ExcessQty / c.ConsumptionPerPc))
		}
		c.MaxBuildablePcs = buildable
		out = append(out, c)
		if minPcs < 0 || buildable < minPcs {
			minPcs = buildable
			bnSKU = c.SKUCode
		}
	}
	if minPcs < 0 {
		minPcs = 0
	}
	return excessOverrunEstimate{
		MaxExtraPcs:           minPcs,
		BottleneckSKU:         bnSKU,
		AgreedUnitPrice:       roundTo2(fobPrice),
		RecoverableRevenueUSD: roundTo2(float64(minPcs) * fobPrice),
		Components:            out,
	}
}

func (s *EdgeServer) handleStoresExceptionsV62(w http.ResponseWriter, r *http.Request) {
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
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
		rows, qErr := tx.QueryContext(ctx, `
			SELECT id::text, event_type, bulletin_id, style_code, po_number, sku_code, lot_code,
			       qty_delta::double precision, extra_pcs, cost_impact_usd::double precision,
			       buyer_consent_ref, agreed_unit_price::double precision, status, root_cause,
			       payload, created_by, approved_by, created_at
			FROM ob_change_and_overrun_v62
			WHERE tenant_id=$1
			ORDER BY created_at DESC LIMIT 80`, tenant)
		if qErr != nil {
			http.Error(w, "Failed to query store exceptions (apply migration 0024)", http.StatusServiceUnavailable)
			return
		}
		defer rows.Close()
		out := []obExceptionRecordV62{}
		for rows.Next() {
			var rec obExceptionRecordV62
			var pRaw []byte
			if rows.Scan(&rec.ID, &rec.EventType, &rec.BulletinID, &rec.StyleCode, &rec.PONumber, &rec.SKUCode, &rec.LotCode,
				&rec.QtyDelta, &rec.ExtraPcs, &rec.CostImpactUSD, &rec.BuyerConsentRef, &rec.AgreedUnitPrice,
				&rec.Status, &rec.RootCause, &pRaw, &rec.CreatedBy, &rec.ApprovedBy, &rec.CreatedAt) == nil {
				_ = json.Unmarshal(pRaw, &rec.Payload)
				out = append(out, rec)
			}
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"exceptions": out, "count": len(out), "can_approve": isCEOOrApprover(r)})
		return
	}

	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		Action                string                   `json:"action"`
		ExceptionID           string                   `json:"exception_id,omitempty"`
		BulletinID            string                   `json:"bulletin_id,omitempty"`
		TargetBulletinID      string                   `json:"target_bulletin_id,omitempty"`
		StyleCode             string                   `json:"style_code,omitempty"`
		PONumber              string                   `json:"po_number,omitempty"`
		SKUCode               string                   `json:"sku_code,omitempty"`
		NewSKUCode            string                   `json:"new_sku_code,omitempty"`
		NewSKULabel           string                   `json:"new_sku_label,omitempty"`
		UOM                   string                   `json:"uom,omitempty"`
		LotCode               string                   `json:"lot_code,omitempty"`
		OldPOID               string                   `json:"old_po_id,omitempty"`
		NewSupplierName       string                   `json:"new_supplier_name,omitempty"`
		NewSupplierPONo       string                   `json:"new_supplier_po_no,omitempty"`
		NewUnitCost           float64                  `json:"new_unit_cost,omitempty"`
		NewCurrency           string                   `json:"new_currency,omitempty"`
		NewFXRate             float64                  `json:"new_fx_rate,omitempty"`
		NewETADate            string                   `json:"new_eta_date,omitempty"`
		QtyDelta              float64                  `json:"qty_delta,omitempty"`
		PhysicalQty           float64                  `json:"physical_qty,omitempty"`
		AlreadyConsumedQty    float64                  `json:"already_consumed_qty,omitempty"`
		NewTotalQty           float64                  `json:"new_total_qty,omitempty"`
		NewWindowFrom         string                   `json:"new_window_from,omitempty"`
		NewWindowTo           string                   `json:"new_window_to,omitempty"`
		ExtraPcs              int                      `json:"extra_pcs,omitempty"`
		AgreedUnitPrice       float64                  `json:"agreed_unit_price,omitempty"`
		BuyerConsentRef       string                   `json:"buyer_consent_ref,omitempty"`
		CustomBrandedObsolete bool                     `json:"custom_branded_obsolete,omitempty"`
		RootCause             string                   `json:"root_cause,omitempty"`
		Components            []excessOverrunComponent `json:"components,omitempty"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	actor := resolveOperatorID(r, "dev")
	canApprove := isCEOOrApprover(r)

	insertExc := func(evType, bulID, style, po, sku, lot string, qtyDelta float64, extraPcs int, costUSD float64, consentRef string, agreedPrice float64, status, cause string, payload map[string]any) (string, error) {
		pBytes, _ := json.Marshal(payload)
		if len(pBytes) == 0 {
			pBytes = []byte("{}")
		}
		var id string
		err := tx.QueryRowContext(ctx, `
			INSERT INTO ob_change_and_overrun_v62 (
				tenant_id, event_type, bulletin_id, style_code, po_number, sku_code, lot_code,
				qty_delta, extra_pcs, cost_impact_usd, buyer_consent_ref, agreed_unit_price,
				status, root_cause, payload, created_by
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15::jsonb,$16)
			RETURNING id::text`,
			tenant, evType, strings.TrimSpace(bulID), strings.ToUpper(strings.TrimSpace(style)),
			strings.TrimSpace(po), strings.ToUpper(strings.TrimSpace(sku)), strings.ToUpper(strings.TrimSpace(lot)),
			roundTo3(qtyDelta), extraPcs, roundTo2(costUSD), strings.TrimSpace(consentRef), roundTo2(agreedPrice),
			status, strings.TrimSpace(cause), string(pBytes), actor).Scan(&id)
		return id, err
	}

	switch action {
	case "store_qc_reject_rtv":
		lot := strings.ToUpper(strings.TrimSpace(req.LotCode))
		if lot == "" {
			http.Error(w, "lot_code is required", http.StatusBadRequest)
			return
		}
		var sku, uom, own, track, epc, vendor string
		var remQty, uCost, fx float64
		if err := tx.QueryRowContext(ctx, `
			SELECT sku_code, uom, ownership_type, tracking_mode, rfid_epc, vendor_name,
			       remaining_qty::double precision, unit_cost::double precision, fx_rate_to_usd::double precision
			FROM inventory_lots_v62 WHERE tenant_id=$1 AND lot_code=$2`, tenant, lot).Scan(
			&sku, &uom, &own, &track, &epc, &vendor, &remQty, &uCost, &fx); err != nil {
			http.Error(w, "Lot not found", http.StatusNotFound)
			return
		}
		debitUSD := roundTo2(remQty * uCost * fx)
		_, _ = tx.ExecContext(ctx, `
			UPDATE inventory_lots_v62
			SET qc_status='REJECTED_RTV', notes=CONCAT(notes, ' | RTV: ', $3), updated_by=$4, updated_at=clock_timestamp()
			WHERE tenant_id=$1 AND lot_code=$2`, tenant, lot, firstNonEmptyStr(req.RootCause, "Quality rejection"), actor)
		if epc != "" {
			syncLotRFIDTagV62(ctx, tx, tenant, inventoryLotV62{
				LotCode: lot, SKUCode: sku, UOM: uom, OwnershipType: own, QCStatus: "REJECTED_RTV", TrackingMode: track, RFIDEPC: epc,
			}, "OTHER", epc, actor)
		}
		id, err := insertExc("STORE_QC_REJECT_RTV", req.BulletinID, req.StyleCode, req.PONumber, sku, lot, -remQty, 0, debitUSD, "", 0, "APPLIED",
			firstNonEmptyStr(req.RootCause, "Incoming/store quality reject — debit note raised"),
			map[string]any{"vendor": vendor, "debit_note_usd": debitUSD, "ownership": own})
		if err != nil {
			http.Error(w, "Failed to log QC reject RTV", http.StatusServiceUnavailable)
			return
		}
		evHash := appendInventoryLedgerEventV62(ctx, tx, tenant, "STORE_QC_REJECT_RTV", sku, lot, req.BulletinID, req.StyleCode, req.PONumber,
			-remQty, uom, own, track, epc, actor, firstNonEmptyStr(req.RootCause, "Quality rejection RTV"),
			map[string]any{"debit_note_usd": debitUSD, "vendor": vendor})
		if err := tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusServiceUnavailable)
			return
		}
		docJSON(w, http.StatusOK, map[string]any{"id": id, "lot_code": lot, "sku_code": sku, "rejected_qty": remQty, "debit_note_usd": debitUSD, "event_hash": evHash})
		return

	case "prod_reject_recut":
		sku := strings.ToUpper(strings.TrimSpace(req.SKUCode))
		if strings.TrimSpace(req.BulletinID) == "" || sku == "" || req.QtyDelta <= 0 {
			http.Error(w, "bulletin_id, sku_code, and positive qty_delta are required", http.StatusBadRequest)
			return
		}
		var style, po, uom string
		if err := tx.QueryRowContext(ctx, `
			UPDATE ob_resource_locks_v62
			SET reject_replenish_qty = reject_replenish_qty + $4,
			    locked_qty = locked_qty + $4,
			    updated_by = $5, updated_at = clock_timestamp()
			WHERE tenant_id=$1 AND bulletin_id=$2 AND resource_type='MATERIAL' AND resource_key=$3 AND status='ACTIVE'
			RETURNING style_code, po_number, uom`,
			tenant, req.BulletinID, sku, roundTo3(req.QtyDelta), actor).Scan(&style, &po, &uom); err != nil {
			http.Error(w, "No active material lock found on this OB for SKU "+sku, http.StatusNotFound)
			return
		}
		// Estimate financial loss using weighted avg unit cost in store
		var avgCostUSD float64
		_ = tx.QueryRowContext(ctx, `
			SELECT COALESCE(AVG(unit_cost * fx_rate_to_usd), 0)::double precision
			FROM inventory_lots_v62 WHERE tenant_id=$1 AND sku_code=$2 AND unit_cost > 0`, tenant, sku).Scan(&avgCostUSD)
		lossUSD := roundTo2(req.QtyDelta * avgCostUSD)
		id, err := insertExc("PROD_REJECT_RECUT", req.BulletinID, style, po, sku, req.LotCode, req.QtyDelta, req.ExtraPcs, lossUSD, "", 0, "APPLIED",
			firstNonEmptyStr(req.RootCause, "In-process quality reject requiring recut replenishment"),
			map[string]any{"extra_material_qty": req.QtyDelta, "uom": uom, "avg_unit_cost_usd": avgCostUSD})
		if err != nil {
			http.Error(w, "Failed to log production reject", http.StatusServiceUnavailable)
			return
		}
		evHash := appendInventoryLedgerEventV62(ctx, tx, tenant, "PROD_REJECT_RECUT", sku, req.LotCode, req.BulletinID, style, po,
			req.QtyDelta, uom, "FACTORY_OWNED", "MANUAL_COUNT", "", actor,
			firstNonEmptyStr(req.RootCause, "Production reject recut demand"), map[string]any{"loss_usd": lossUSD, "rejected_pcs": req.ExtraPcs})
		if err := tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusServiceUnavailable)
			return
		}
		docJSON(w, http.StatusOK, map[string]any{"id": id, "sku_code": sku, "replenish_qty": req.QtyDelta, "loss_usd": lossUSD, "event_hash": evHash})
		return

	case "vendor_switch":
		if strings.TrimSpace(req.OldPOID) == "" || strings.TrimSpace(req.NewSupplierName) == "" || strings.TrimSpace(req.NewSupplierPONo) == "" {
			http.Error(w, "old_po_id, new_supplier_name, and new_supplier_po_no are required", http.StatusBadRequest)
			return
		}
		var oldPO supplierPOV62
		if err := tx.QueryRowContext(ctx, `
			SELECT id::text, supplier_po_no, supplier_name, sku_code, ownership_type,
			       ordered_qty::double precision, received_qty::double precision, uom,
			       unit_cost::double precision, currency, fx_rate_to_usd::double precision, linked_bulletin_id, linked_po_number
			FROM supplier_purchase_orders_v62 WHERE tenant_id=$1 AND id=$2::uuid`, tenant, req.OldPOID).Scan(
			&oldPO.ID, &oldPO.SupplierPONo, &oldPO.SupplierName, &oldPO.SKUCode, &oldPO.OwnershipType,
			&oldPO.OrderedQty, &oldPO.ReceivedQty, &oldPO.UOM, &oldPO.UnitCost, &oldPO.Currency, &oldPO.FXRateToUSD,
			&oldPO.LinkedBulletinID, &oldPO.LinkedPONumber); err != nil {
			http.Error(w, "Original supplier PO not found", http.StatusNotFound)
			return
		}
		remQty := roundTo3(math.Max(0, oldPO.OrderedQty-oldPO.ReceivedQty))
		if remQty <= 0 {
			http.Error(w, "Original PO has zero pending balance to switch", http.StatusBadRequest)
			return
		}
		oldStatus := "CANCELLED"
		if oldPO.ReceivedQty > 0 {
			oldStatus = "SHORT_CLOSED"
		}
		_, _ = tx.ExecContext(ctx, `
			UPDATE supplier_purchase_orders_v62 SET status=$3, updated_by=$4, updated_at=clock_timestamp()
			WHERE tenant_id=$1 AND id=$2::uuid`, tenant, oldPO.ID, oldStatus, actor)
		newCurr := firstNonEmptyStr(strings.ToUpper(req.NewCurrency), oldPO.Currency, "USD")
		newFX := req.NewFXRate
		if newFX <= 0 {
			newFX = 1.0
		}
		newCost := req.NewUnitCost
		if newCost <= 0 {
			newCost = oldPO.UnitCost
		}
		var etaVal any
		if strings.TrimSpace(req.NewETADate) != "" {
			etaVal = strings.TrimSpace(req.NewETADate)
		}
		var newPOID string
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO supplier_purchase_orders_v62 (
				tenant_id, supplier_po_no, supplier_name, sku_code, ownership_type,
				ordered_qty, received_qty, uom, unit_cost, currency, fx_rate_to_usd,
				eta_date, status, linked_bulletin_id, linked_po_number, supersedes_po_id,
				shade_approval_required, notes, updated_by
			) VALUES ($1,$2,$3,$4,$5,$6,0,$7,$8,$9,$10,$11::date,'ORDERED',$12,$13,$14,true,$15,$16)
			RETURNING id::text`,
			tenant, strings.ToUpper(strings.TrimSpace(req.NewSupplierPONo)), strings.TrimSpace(req.NewSupplierName),
			oldPO.SKUCode, oldPO.OwnershipType, remQty, oldPO.UOM, newCost, newCurr, newFX, etaVal,
			oldPO.LinkedBulletinID, oldPO.LinkedPONumber, oldPO.ID,
			"Switched from "+oldPO.SupplierName+" ("+oldPO.SupplierPONo+"): "+firstNonEmptyStr(req.RootCause, "Vendor switch"), actor).Scan(&newPOID); err != nil {
			http.Error(w, "Failed to create replacement supplier PO: "+err.Error(), http.StatusServiceUnavailable)
			return
		}
		costDelta := roundTo2(remQty * ((newCost * newFX) - (oldPO.UnitCost * oldPO.FXRateToUSD)))
		id, _ := insertExc("VENDOR_SWITCH", oldPO.LinkedBulletinID, req.StyleCode, oldPO.LinkedPONumber, oldPO.SKUCode, "", remQty, 0, costDelta, "", newCost, "APPLIED",
			firstNonEmptyStr(req.RootCause, fmt.Sprintf("Switched vendor %s -> %s", oldPO.SupplierName, req.NewSupplierName)),
			map[string]any{"old_po": oldPO.SupplierPONo, "new_po": req.NewSupplierPONo, "new_po_id": newPOID, "shade_approval_required": true})
		appendInventoryLedgerEventV62(ctx, tx, tenant, "VENDOR_SWITCH", oldPO.SKUCode, "", oldPO.LinkedBulletinID, req.StyleCode, oldPO.LinkedPONumber,
			remQty, oldPO.UOM, oldPO.OwnershipType, "MANUAL_COUNT", "", actor,
			fmt.Sprintf("Vendor switch %s -> %s (cost delta $%.2f)", oldPO.SupplierName, req.NewSupplierName, costDelta),
			map[string]any{"cost_delta_usd": costDelta, "shade_approval_required": true})
		if err := tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusServiceUnavailable)
			return
		}
		docJSON(w, http.StatusOK, map[string]any{"id": id, "old_po_status": oldStatus, "new_po_id": newPOID, "switched_qty": remQty, "cost_delta_usd": costDelta, "shade_approval_required": true})
		return

	case "bom_eco_swap":
		oldSKU := strings.ToUpper(strings.TrimSpace(req.SKUCode))
		newSKU := strings.ToUpper(strings.TrimSpace(req.NewSKUCode))
		if strings.TrimSpace(req.BulletinID) == "" || oldSKU == "" || newSKU == "" {
			http.Error(w, "bulletin_id, sku_code, and new_sku_code are required", http.StatusBadRequest)
			return
		}
		var style, po, buyer, uom, lockTier, wFrom, wTo string
		var oldLocked, oldIssued, wastePct float64
		if err := tx.QueryRowContext(ctx, `
			SELECT style_code, po_number, buyer, uom, lock_tier,
			       to_char(window_from,'YYYY-MM-DD'), to_char(window_to,'YYYY-MM-DD'),
			       locked_qty::double precision, issued_qty::double precision, wastage_pct::double precision
			FROM ob_resource_locks_v62
			WHERE tenant_id=$1 AND bulletin_id=$2 AND resource_type='MATERIAL' AND resource_key=$3 AND status='ACTIVE'`,
			tenant, req.BulletinID, oldSKU).Scan(&style, &po, &buyer, &uom, &lockTier, &wFrom, &wTo, &oldLocked, &oldIssued, &wastePct); err != nil {
			http.Error(w, "Active lock for old SKU "+oldSKU+" not found on OB", http.StatusNotFound)
			return
		}
		consumed := req.AlreadyConsumedQty
		if consumed < oldIssued {
			consumed = oldIssued
		}
		releasedOld := roundTo3(math.Max(0, oldLocked-consumed))
		newQty := req.NewTotalQty
		if newQty <= 0 {
			newQty = releasedOld
		}
		nextOldStatus := "RELEASED"
		if consumed > 0 {
			nextOldStatus = "CONSUMED"
		}
		_, _ = tx.ExecContext(ctx, `
			UPDATE ob_resource_locks_v62
			SET locked_qty=$4, status=$5, updated_by=$6, updated_at=clock_timestamp()
			WHERE tenant_id=$1 AND bulletin_id=$2 AND resource_type='MATERIAL' AND resource_key=$3`,
			tenant, req.BulletinID, oldSKU, roundTo3(consumed), nextOldStatus, actor)

		newUOM := firstNonEmptyStr(req.UOM, uom, "pcs")
		newLabel := firstNonEmptyStr(req.NewSKULabel, newSKU)
		_, _ = tx.ExecContext(ctx, `
			INSERT INTO ob_resource_locks_v62 (
				tenant_id, bulletin_id, style_code, po_number, buyer,
				resource_type, resource_key, resource_label, uom,
				planned_qty, wastage_pct, locked_qty, issued_qty, lock_tier, status,
				window_from, window_to, updated_by
			) VALUES ($1,$2,$3,$4,$5,'MATERIAL',$6,$7,$8,$9,$10,$9,0,$11,'ACTIVE',$12::date,$13::date,$14)
			ON CONFLICT (tenant_id, bulletin_id, resource_type, resource_key) DO UPDATE SET
				locked_qty=EXCLUDED.locked_qty, status='ACTIVE', lock_tier=EXCLUDED.lock_tier,
				updated_by=EXCLUDED.updated_by, updated_at=clock_timestamp()`,
			tenant, req.BulletinID, style, po, buyer, newSKU, newLabel, newUOM, roundTo3(newQty), wastePct, lockTier, wFrom, wTo, actor)

		id, _ := insertExc("BOM_ECO_SWAP", req.BulletinID, style, po, oldSKU, "", releasedOld, 0, 0, req.BuyerConsentRef, 0, "APPLIED",
			firstNonEmptyStr(req.RootCause, fmt.Sprintf("In-flight BOM ECO swap %s -> %s", oldSKU, newSKU)),
			map[string]any{"old_sku": oldSKU, "new_sku": newSKU, "consumed_old": consumed, "released_old": releasedOld, "locked_new": newQty, "buyer_liability_obsolete": req.CustomBrandedObsolete})
		appendInventoryLedgerEventV62(ctx, tx, tenant, "BOM_ECO_SWAP", newSKU, "", req.BulletinID, style, po,
			newQty, newUOM, "FACTORY_OWNED", "MANUAL_COUNT", "", actor,
			fmt.Sprintf("BOM ECO swap %s (released %.2f) -> %s (locked %.2f)", oldSKU, releasedOld, newSKU, newQty),
			map[string]any{"old_sku": oldSKU, "buyer_liability_obsolete": req.CustomBrandedObsolete})
		if err := tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusServiceUnavailable)
			return
		}
		docJSON(w, http.StatusOK, map[string]any{"id": id, "released_old_qty": releasedOld, "locked_new_qty": newQty, "buyer_liability_obsolete": req.CustomBrandedObsolete})
		return

	case "po_amendment":
		sku := strings.ToUpper(strings.TrimSpace(req.SKUCode))
		if strings.TrimSpace(req.BulletinID) == "" {
			http.Error(w, "bulletin_id is required", http.StatusBadRequest)
			return
		}
		var exposureQty float64
		var style, po, uom string
		if sku != "" && req.NewTotalQty >= 0 {
			var issued float64
			if err := tx.QueryRowContext(ctx, `
				SELECT style_code, po_number, uom, issued_qty::double precision
				FROM ob_resource_locks_v62
				WHERE tenant_id=$1 AND bulletin_id=$2 AND resource_type='MATERIAL' AND resource_key=$3 AND status='ACTIVE'`,
				tenant, req.BulletinID, sku).Scan(&style, &po, &uom, &issued); err != nil {
				http.Error(w, "Active material lock not found for OB & SKU", http.StatusNotFound)
				return
			}
			if issued > req.NewTotalQty {
				exposureQty = roundTo3(issued - req.NewTotalQty)
			}
			_, _ = tx.ExecContext(ctx, `
				UPDATE ob_resource_locks_v62
				SET locked_qty=$4, updated_by=$5, updated_at=clock_timestamp()
				WHERE tenant_id=$1 AND bulletin_id=$2 AND resource_type='MATERIAL' AND resource_key=$3`,
				tenant, req.BulletinID, sku, roundTo3(math.Max(req.NewTotalQty, issued)), actor)
		}
		if req.NewWindowFrom != "" && req.NewWindowTo != "" {
			_, _ = tx.ExecContext(ctx, `
				UPDATE ob_resource_locks_v62
				SET window_from=$3::date, window_to=$4::date, updated_by=$5, updated_at=clock_timestamp()
				WHERE tenant_id=$1 AND bulletin_id=$2 AND status='ACTIVE'`,
				tenant, req.BulletinID, req.NewWindowFrom, req.NewWindowTo, actor)
		}
		id, _ := insertExc("PO_AMENDMENT", req.BulletinID, firstNonEmptyStr(style, req.StyleCode), firstNonEmptyStr(po, req.PONumber), sku, "", req.NewTotalQty, 0, 0, req.BuyerConsentRef, 0, "APPLIED",
			firstNonEmptyStr(req.RootCause, "In-flight buyer PO amendment applied"),
			map[string]any{"new_total_qty": req.NewTotalQty, "window_from": req.NewWindowFrom, "window_to": req.NewWindowTo, "buyer_cancellation_exposure_qty": exposureQty})
		if err := tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusServiceUnavailable)
			return
		}
		docJSON(w, http.StatusOK, map[string]any{"id": id, "buyer_cancellation_exposure_qty": exposureQty})
		return

	case "excess_overrun_calc":
		est := computeExcessOverrunEstimate(req.Components, req.AgreedUnitPrice)
		_ = tx.Commit()
		docJSON(w, http.StatusOK, est)
		return

	case "excess_overrun_request":
		if strings.TrimSpace(req.BulletinID) == "" || req.ExtraPcs <= 0 {
			http.Error(w, "bulletin_id and positive extra_pcs are required", http.StatusBadRequest)
			return
		}
		revUSD := roundTo2(float64(req.ExtraPcs) * req.AgreedUnitPrice)
		id, err := insertExc("EXCESS_OVERRUN_REQUEST", req.BulletinID, req.StyleCode, req.PONumber, req.SKUCode, "", 0, req.ExtraPcs, revUSD,
			req.BuyerConsentRef, req.AgreedUnitPrice, "REQUESTED_FROM_BUYER",
			firstNonEmptyStr(req.RootCause, "Requesting buyer consent to build extra pieces from leftover excess material"),
			map[string]any{"components": req.Components, "recoverable_revenue_usd": revUSD})
		if err != nil {
			http.Error(w, "Failed to log excess overrun request", http.StatusServiceUnavailable)
			return
		}
		if err := tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusServiceUnavailable)
			return
		}
		docJSON(w, http.StatusOK, map[string]any{"id": id, "status": "REQUESTED_FROM_BUYER", "extra_pcs": req.ExtraPcs, "recoverable_revenue_usd": revUSD})
		return

	case "excess_overrun_approve":
		if !canApprove {
			http.Error(w, "ERR_CEO_ONLY: Only Manager/CEO Approver can finalize buyer-consented extra-piece over-runs.", http.StatusForbidden)
			return
		}
		if strings.TrimSpace(req.ExceptionID) == "" {
			http.Error(w, "exception_id is required", http.StatusBadRequest)
			return
		}
		var bulID, style, po string
		var extraPcs int
		var pRaw []byte
		if err := tx.QueryRowContext(ctx, `
			UPDATE ob_change_and_overrun_v62
			SET status='APPROVED', buyer_consent_ref=CASE WHEN $3<>'' THEN $3 ELSE buyer_consent_ref END,
			    approved_by=$4, approved_at=clock_timestamp(), updated_at=clock_timestamp()
			WHERE tenant_id=$1 AND id=$2::uuid AND event_type='EXCESS_OVERRUN_REQUEST'
			RETURNING bulletin_id, style_code, po_number, extra_pcs, payload`,
			tenant, req.ExceptionID, strings.TrimSpace(req.BuyerConsentRef), actor).Scan(&bulID, &style, &po, &extraPcs, &pRaw); err != nil {
			http.Error(w, "Over-run request not found", http.StatusNotFound)
			return
		}
		// Extend OB material locks for any components supplied in the overrun payload
		var pMap struct {
			Components []excessOverrunComponent `json:"components"`
		}
		_ = json.Unmarshal(pRaw, &pMap)
		for _, c := range pMap.Components {
			addQty := roundTo3(float64(extraPcs) * c.ConsumptionPerPc)
			if addQty > 0 && c.SKUCode != "" {
				_, _ = tx.ExecContext(ctx, `
					UPDATE ob_resource_locks_v62
					SET locked_qty = locked_qty + $4, updated_by=$5, updated_at=clock_timestamp()
					WHERE tenant_id=$1 AND bulletin_id=$2 AND resource_type='MATERIAL' AND resource_key=$3 AND status='ACTIVE'`,
					tenant, bulID, strings.ToUpper(c.SKUCode), addQty, actor)
			}
		}
		evHash := appendInventoryLedgerEventV62(ctx, tx, tenant, "EXCESS_OVERRUN_APPROVED", "", "", bulID, style, po,
			float64(extraPcs), "pcs", "FACTORY_OWNED", "MANUAL_COUNT", "", actor,
			fmt.Sprintf("Buyer-consented over-run approved (+%d extra pcs · ref %s)", extraPcs, req.BuyerConsentRef),
			map[string]any{"extra_pcs": extraPcs, "buyer_consent_ref": req.BuyerConsentRef})
		if err := tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusServiceUnavailable)
			return
		}
		docJSON(w, http.StatusOK, map[string]any{"status": "APPROVED", "extra_pcs": extraPcs, "event_hash": evHash})
		return

	case "cycle_count_adj":
		lot := strings.ToUpper(strings.TrimSpace(req.LotCode))
		if lot == "" || req.PhysicalQty < 0 {
			http.Error(w, "lot_code and non-negative physical_qty are required", http.StatusBadRequest)
			return
		}
		var sku, uom, own, track, epc string
		var bookQty, uCost, fx float64
		if err := tx.QueryRowContext(ctx, `
			SELECT sku_code, uom, ownership_type, tracking_mode, rfid_epc,
			       remaining_qty::double precision, unit_cost::double precision, fx_rate_to_usd::double precision
			FROM inventory_lots_v62 WHERE tenant_id=$1 AND lot_code=$2`, tenant, lot).Scan(
			&sku, &uom, &own, &track, &epc, &bookQty, &uCost, &fx); err != nil {
			http.Error(w, "Lot not found", http.StatusNotFound)
			return
		}
		delta := roundTo3(req.PhysicalQty - bookQty)
		costDelta := roundTo2(delta * uCost * fx)
		_, _ = tx.ExecContext(ctx, `
			UPDATE inventory_lots_v62 SET remaining_qty=$3, updated_by=$4, updated_at=clock_timestamp()
			WHERE tenant_id=$1 AND lot_code=$2`, tenant, lot, roundTo3(req.PhysicalQty), actor)
		id, _ := insertExc("CYCLE_COUNT_ADJ", "", "", "", sku, lot, delta, 0, costDelta, "", 0, "APPLIED",
			firstNonEmptyStr(req.RootCause, fmt.Sprintf("Physical stock-take: book %.2f vs physical %.2f", bookQty, req.PhysicalQty)),
			map[string]any{"book_qty": bookQty, "physical_qty": req.PhysicalQty})
		evHash := appendInventoryLedgerEventV62(ctx, tx, tenant, "CYCLE_COUNT_ADJ", sku, lot, "", "", "",
			delta, uom, own, track, epc, actor, firstNonEmptyStr(req.RootCause, "Physical cycle-count adjustment"),
			map[string]any{"book_qty": bookQty, "physical_qty": req.PhysicalQty, "variance_usd": costDelta})
		if err := tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusServiceUnavailable)
			return
		}
		docJSON(w, http.StatusOK, map[string]any{"id": id, "book_qty": bookQty, "physical_qty": req.PhysicalQty, "variance_qty": delta, "variance_usd": costDelta, "event_hash": evHash})
		return

	default:
		http.Error(w, "Unsupported action: "+action, http.StatusBadRequest)
	}
}
