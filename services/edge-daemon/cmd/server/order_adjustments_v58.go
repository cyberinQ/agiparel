// Author: Sunil Jain, CyberinQ LLC
// Post-intake order adjustments: signed quantity increases (excess BOM / buyer add),
// cut/sew floor-guarded partial cancellations, and linked supplemental PO creation.
package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cyberinq/agiparel/services/edge-daemon/internal/intake"
)

type orderAdjustmentRequest struct {
	IntakeID       string  `json:"intake_id"`
	Mode           string  `json:"mode"` // DELTA_INCREASE, DELTA_CANCEL, SUPPLEMENTAL_PO
	DeltaQty       int64   `json:"delta_qty"`
	ExcessBOMItem  string  `json:"excess_bom_item,omitempty"`
	ExcessBOMQty   float64 `json:"excess_bom_qty,omitempty"`
	PcsPerCarton   int     `json:"pcs_per_carton,omitempty"`
	SupplementalPO string  `json:"supplemental_po,omitempty"`
	NewShipDate    string  `json:"new_ship_date,omitempty"`
	BuyerRef       string  `json:"buyer_ref"`
	Reason         string  `json:"reason"`
	ActorID        string  `json:"actor_id,omitempty"`
}

func alignToCartonMultiple(rawDelta, pcsPerCarton int64) (aligned int64, dropped int64) {
	if rawDelta <= 0 {
		return rawDelta, 0
	}
	if pcsPerCarton <= 1 {
		return rawDelta, 0
	}
	boxes := rawDelta / pcsPerCarton
	aligned = boxes * pcsPerCarton
	dropped = rawDelta - aligned
	return aligned, dropped
}

func queryCutFloorProtectedQty(ctx context.Context, tx *sql.Tx, tenant, intakeID string) int64 {
	var floorQty int64
	if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_adj_floor`); spErr != nil {
		return 0
	}
	if err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(MAX(planned_garments), 0)::bigint
		FROM cut_lay_drafts_v8
		WHERE tenant_id=$1 AND intake_id=$2`, tenant, intakeID).Scan(&floorQty); err != nil {
		_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_adj_floor`)
		floorQty = 0
	}
	_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_adj_floor`)
	return floorQty
}

func (s *EdgeServer) handleOrderAdjustmentsV58(w http.ResponseWriter, r *http.Request) {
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
		intakeID := strings.TrimSpace(r.URL.Query().Get("intake_id"))
		if !strings.HasPrefix(intakeID, "OI-") || len(intakeID) != 35 {
			http.Error(w, "Valid intake_id required", http.StatusBadRequest)
			return
		}
		var baseQty int64
		var poNum, styleCode string
		if err = tx.QueryRowContext(ctx, `SELECT po_number, style_code, ordered_qty FROM order_intakes_v5 WHERE tenant_id=$1 AND id=$2`, tenant, intakeID).Scan(&poNum, &styleCode, &baseQty); err != nil {
			http.Error(w, "Order not found", http.StatusNotFound)
			return
		}
		floorQty := queryCutFloorProtectedQty(ctx, tx, tenant, intakeID)

		var deltaSum int64
		if sumErr := tx.QueryRowContext(ctx, `
			SELECT COALESCE(SUM(delta_qty), 0)::bigint
			FROM order_amendments_v58
			WHERE tenant_id=$1 AND intake_id=$2 AND kind <> 'SUPPLEMENTAL_PO'`, tenant, intakeID).Scan(&deltaSum); sumErr != nil {
			http.Error(w, "Failed to load adjustments (apply migration 0018)", http.StatusServiceUnavailable)
			return
		}

		rows, qErr := tx.QueryContext(ctx, `
			SELECT id::text, kind, COALESCE(supplemental_intake_id,''), delta_qty, effective_qty,
			       floor_protected_qty, excess_bom_item, excess_bom_qty::text, buyer_ref, reason, created_by, created_at
			FROM order_amendments_v58
			WHERE tenant_id=$1 AND intake_id=$2
			ORDER BY created_at DESC LIMIT 50`, tenant, intakeID)
		if qErr != nil {
			http.Error(w, "Failed to load adjustments (apply migration 0018)", http.StatusServiceUnavailable)
			return
		}
		defer rows.Close()
		history := []map[string]any{}
		effectiveQty := baseQty + deltaSum
		for rows.Next() {
			var id, kind, supID, bomItem, bomQty, bRef, rsn, by string
			var dQty, effQty, flQty int64
			var at time.Time
			if rows.Scan(&id, &kind, &supID, &dQty, &effQty, &flQty, &bomItem, &bomQty, &bRef, &rsn, &by, &at) == nil {
				history = append(history, map[string]any{
					"id": id, "kind": kind, "supplemental_intake_id": supID,
					"delta_qty": dQty, "effective_qty": effQty, "floor_protected_qty": flQty,
					"excess_bom_item": bomItem, "excess_bom_qty": bomQty,
					"buyer_ref": bRef, "reason": rsn, "created_by": by, "created_at": at,
				})
			}
		}
		if rErr := rows.Err(); rErr != nil {
			http.Error(w, "Failed to read adjustments", http.StatusServiceUnavailable)
			return
		}
		var supCount int
		if cErr := tx.QueryRowContext(ctx, `SELECT COUNT(*)::int FROM order_intakes_v5 WHERE tenant_id=$1 AND parent_intake_id=$2`, tenant, intakeID).Scan(&supCount); cErr != nil {
			http.Error(w, "Failed to count supplemental POs (apply migration 0018)", http.StatusServiceUnavailable)
			return
		}
		if err = tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusServiceUnavailable)
			return
		}
		docJSON(w, http.StatusOK, map[string]any{
			"intake_id":             intakeID,
			"po_number":             poNum,
			"style_code":            styleCode,
			"baseline_qty":          baseQty,
			"effective_qty":         effectiveQty,
			"floor_protected_qty":   floorQty,
			"supplemental_po_count": supCount,
			"amendments":            history,
		})
		return
	}

	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req orderAdjustmentRequest
	if !candidateJSONBody(w, r, 32768, &req) {
		return
	}
	if !strings.HasPrefix(strings.TrimSpace(req.IntakeID), "OI-") || len(strings.TrimSpace(req.IntakeID)) != 35 {
		http.Error(w, "Valid intake_id required", http.StatusBadRequest)
		return
	}
	if len(strings.TrimSpace(req.BuyerRef)) < 3 {
		http.Error(w, "ERR_ADJ_BUYER_REF_REQUIRED: provide buyer email/amendment reference (min 3 chars)", http.StatusUnprocessableEntity)
		return
	}
	if len(strings.TrimSpace(req.Reason)) < 12 {
		http.Error(w, "ERR_ADJ_REASON_MIN_12_CHARS: provide justification (min 12 chars)", http.StatusUnprocessableEntity)
		return
	}

	parentDetail, err := intake.LoadOrderIntakeDetail(ctx, tx, tenant, strings.TrimSpace(req.IntakeID))
	if errors.Is(err, intake.ErrNotFound) {
		http.Error(w, "Parent buyer order not found", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "Failed to load parent buyer order", http.StatusServiceUnavailable)
		return
	}

	floorQty := queryCutFloorProtectedQty(ctx, tx, tenant, parentDetail.ID)

	var prevDeltaSum int64
	if err = tx.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(delta_qty), 0)::bigint
		FROM order_amendments_v58
		WHERE tenant_id=$1 AND intake_id=$2 AND kind <> 'SUPPLEMENTAL_PO'`, tenant, parentDetail.ID).Scan(&prevDeltaSum); err != nil {
		http.Error(w, "Failed to load prior order adjustments (apply migration 0018)", http.StatusServiceUnavailable)
		return
	}

	currentEffQty := parentDetail.OrderedQty + prevDeltaSum
	actor := resolveOperatorID(r, req.ActorID)
	mode := strings.ToUpper(strings.TrimSpace(req.Mode))
	pcsPerCtn := int64(req.PcsPerCarton)
	if pcsPerCtn <= 0 {
		pcsPerCtn = 24
	}

	switch mode {
	case "DELTA_INCREASE":
		rawDelta := req.DeltaQty
		kind := "INCREASE_BUYER_ADD"
		if strings.TrimSpace(req.ExcessBOMItem) != "" && req.ExcessBOMQty > 0 {
			kind = "INCREASE_EXCESS_BOM"
			var cons float64
			for _, m := range parentDetail.Materials {
				if strings.EqualFold(strings.TrimSpace(m.SKU), strings.TrimSpace(req.ExcessBOMItem)) {
					_, _ = fmt.Sscanf(m.PerGarment, "%f", &cons)
					break
				}
			}
			if cons > 0 {
				rawDelta = int64(math.Floor(req.ExcessBOMQty / cons))
			}
		}
		alignedDelta, dropped := alignToCartonMultiple(rawDelta, pcsPerCtn)
		if alignedDelta <= 0 {
			http.Error(w, "ERR_ADJ_POSITIVE_DELTA_REQUIRED", http.StatusUnprocessableEntity)
			return
		}
		nextEff := currentEffQty + alignedDelta
		var adjID string
		err = tx.QueryRowContext(ctx, `
			INSERT INTO order_amendments_v58 (
				tenant_id, intake_id, po_number, style_code, kind, delta_qty, effective_qty,
				floor_protected_qty, excess_bom_item, excess_bom_qty, buyer_ref, reason, created_by
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
			RETURNING id::text`,
			tenant, parentDetail.ID, parentDetail.PONumber, parentDetail.StyleCode, kind,
			alignedDelta, nextEff, floorQty, strings.TrimSpace(req.ExcessBOMItem), req.ExcessBOMQty,
			strings.TrimSpace(req.BuyerRef), strings.TrimSpace(req.Reason), actor).Scan(&adjID)
		if err != nil {
			http.Error(w, "Failed to record order increase (apply migration 0018): "+err.Error(), http.StatusServiceUnavailable)
			return
		}
		if err = tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusServiceUnavailable)
			return
		}
		docJSON(w, http.StatusCreated, map[string]any{
			"adjustment_id":         adjID,
			"kind":                  kind,
			"baseline_qty":          parentDetail.OrderedQty,
			"delta_qty":             alignedDelta,
			"dropped_remainder_pcs": dropped,
			"effective_qty":         nextEff,
			"floor_protected_qty":   floorQty,
		})

	case "DELTA_CANCEL":
		cancelPcs := req.DeltaQty
		if cancelPcs < 0 {
			cancelPcs = -cancelPcs
		}
		if cancelPcs <= 0 {
			http.Error(w, "ERR_ADJ_CANCEL_QTY_REQUIRED", http.StatusUnprocessableEntity)
			return
		}
		nextEff := currentEffQty - cancelPcs
		if nextEff <= 0 {
			http.Error(w, "ERR_ADJ_EFFECTIVE_QTY_MUST_BE_POSITIVE", http.StatusUnprocessableEntity)
			return
		}
		if nextEff < floorQty {
			http.Error(w, fmt.Sprintf("ERR_ADJ_BELOW_CUT_SEW_FLOOR: requested %d pcs is below %d cut/sewn piece(s); billable liability = %d pcs", nextEff, floorQty, floorQty-nextEff), http.StatusConflict)
			return
		}
		var adjID string
		err = tx.QueryRowContext(ctx, `
			INSERT INTO order_amendments_v58 (
				tenant_id, intake_id, po_number, style_code, kind, delta_qty, effective_qty,
				floor_protected_qty, excess_bom_item, excess_bom_qty, buyer_ref, reason, created_by
			) VALUES ($1,$2,$3,$4,'DECREASE_CANCEL',$5,$6,$7,$8,$9,$10,$11,$12)
			RETURNING id::text`,
			tenant, parentDetail.ID, parentDetail.PONumber, parentDetail.StyleCode,
			-cancelPcs, nextEff, floorQty, strings.TrimSpace(req.ExcessBOMItem), req.ExcessBOMQty,
			strings.TrimSpace(req.BuyerRef), strings.TrimSpace(req.Reason), actor).Scan(&adjID)
		if err != nil {
			http.Error(w, "Failed to record partial cancellation (apply migration 0018): "+err.Error(), http.StatusServiceUnavailable)
			return
		}
		if err = tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusServiceUnavailable)
			return
		}
		docJSON(w, http.StatusCreated, map[string]any{
			"adjustment_id":       adjID,
			"kind":                "DECREASE_CANCEL",
			"baseline_qty":        parentDetail.OrderedQty,
			"delta_qty":           -cancelPcs,
			"effective_qty":       nextEff,
			"floor_protected_qty": floorQty,
		})

	case "SUPPLEMENTAL_PO":
		rawDelta := req.DeltaQty
		if strings.TrimSpace(req.ExcessBOMItem) != "" && req.ExcessBOMQty > 0 {
			for _, m := range parentDetail.Materials {
				if strings.EqualFold(strings.TrimSpace(m.SKU), strings.TrimSpace(req.ExcessBOMItem)) {
					var cons float64
					_, _ = fmt.Sscanf(m.PerGarment, "%f", &cons)
					if cons > 0 {
						rawDelta = int64(math.Floor(req.ExcessBOMQty / cons))
					}
					break
				}
			}
		}
		alignedQty, dropped := alignToCartonMultiple(rawDelta, pcsPerCtn)
		if alignedQty <= 0 || parentDetail.OrderedQty <= 0 || len(parentDetail.SKUs) == 0 || len(parentDetail.Materials) == 0 {
			http.Error(w, "ERR_SUP_PO_INVALID_QTY_OR_PARENT_LINES", http.StatusUnprocessableEntity)
			return
		}
		supPONum := strings.TrimSpace(req.SupplementalPO)
		if supPONum == "" {
			supPONum = parentDetail.PONumber + "-SUP"
		}
		scaledSKUs := []intake.OrderSKU{}
		var allocated int64
		for i, sk := range parentDetail.SKUs {
			var q int64
			if i == len(parentDetail.SKUs)-1 {
				q = alignedQty - allocated
			} else {
				q = (alignedQty * sk.Quantity) / parentDetail.OrderedQty
				allocated += q
			}
			if q > 0 {
				scaledSKUs = append(scaledSKUs, intake.OrderSKU{
					Color: sk.Color, Size: sk.Size, UPC: sk.UPC, Quantity: q,
					PackRatio: sk.PackRatio, BlisterRatio: sk.BlisterRatio, UnitCost: sk.UnitCost,
				})
			}
		}
		if len(scaledSKUs) == 0 {
			scaledSKUs = []intake.OrderSKU{{Color: parentDetail.SKUs[0].Color, Size: parentDetail.SKUs[0].Size, UPC: parentDetail.SKUs[0].UPC, Quantity: alignedQty}}
		}
		h := sha256.Sum256([]byte("AGIPAREL-SUP-PO-V58\x00" + tenant + "\x00" + parentDetail.ID + "\x00" + supPONum + "\x00" + time.Now().UTC().Format(time.RFC3339Nano)))
		supID, e := newOrderIntakeID()
		if e != nil {
			http.Error(w, "ID generation failed", 503)
			return
		}
		rep := intake.OrderReport{
			PONumber:     supPONum,
			StyleCode:    parentDetail.StyleCode,
			OrderedQty:   alignedQty,
			Status:       "PROPOSED",
			Readiness:    "HOLD",
			Origin:       "SUPPLEMENTAL_PO",
			SourceSHA256: hex.EncodeToString(h[:]),
			POFile:       "supplemental-" + parentDetail.PONumber + ".csv",
			BOMFile:      parentDetail.BOMFile,
			SKUs:         scaledSKUs,
			Materials:    parentDetail.Materials,
			Holds:        append(parentDetail.Holds, "Supplemental PO linked to "+parentDetail.ID+" ("+strings.TrimSpace(req.BuyerRef)+")"),
		}
		created, _, e := intake.PersistOrderIntakeTx(ctx, tx, tenant, supID, rep, []byte("supplemental"), []byte("parent-bom"))
		if e != nil {
			http.Error(w, "Failed to create supplemental PO: "+e.Error(), 503)
			return
		}
		for _, m := range parentDetail.Materials {
			allowVal, _ := strconv.ParseFloat(strings.TrimSpace(m.AllowanceValue), 64)
			if allowVal < 0 {
				allowVal = 0
			}
			allowMode := strings.ToUpper(strings.TrimSpace(m.AllowanceMode))
			if allowMode != "FIXED" {
				allowMode = "PCT"
			}
			intake.UpdateOrderIntakeBOMMeta(ctx, tx, tenant, created.ID, strings.TrimSpace(m.ColorCode), strings.TrimSpace(m.SKU), strings.TrimSpace(m.Description), strings.TrimSpace(m.SupplierName), allowVal, allowMode)
		}
		if _, err = tx.ExecContext(ctx, `UPDATE order_intakes_v5 SET parent_intake_id=$3 WHERE tenant_id=$1 AND id=$2`, tenant, created.ID, parentDetail.ID); err != nil {
			http.Error(w, "Failed to link supplemental PO to parent (apply migration 0018): "+err.Error(), http.StatusServiceUnavailable)
			return
		}
		var adjID string
		err = tx.QueryRowContext(ctx, `
			INSERT INTO order_amendments_v58 (
				tenant_id, intake_id, po_number, style_code, kind, supplemental_intake_id,
				delta_qty, effective_qty, floor_protected_qty, excess_bom_item, excess_bom_qty,
				buyer_ref, reason, created_by
			) VALUES ($1,$2,$3,$4,'SUPPLEMENTAL_PO',$5,$6,$7,$8,$9,$10,$11,$12,$13)
			RETURNING id::text`,
			tenant, parentDetail.ID, parentDetail.PONumber, parentDetail.StyleCode, created.ID,
			alignedQty, currentEffQty, floorQty, strings.TrimSpace(req.ExcessBOMItem), req.ExcessBOMQty,
			strings.TrimSpace(req.BuyerRef), strings.TrimSpace(req.Reason), actor).Scan(&adjID)
		if err != nil {
			http.Error(w, "Failed to log supplemental PO amendment: "+err.Error(), 503)
			return
		}
		if err = tx.Commit(); err != nil {
			http.Error(w, "Commit failed", 503)
			return
		}
		docJSON(w, http.StatusCreated, map[string]any{
			"adjustment_id":         adjID,
			"kind":                  "SUPPLEMENTAL_PO",
			"parent_intake_id":      parentDetail.ID,
			"supplemental_intake":   created,
			"dropped_remainder_pcs": dropped,
		})

	default:
		http.Error(w, "mode must be DELTA_INCREASE, DELTA_CANCEL, or SUPPLEMENTAL_PO", http.StatusBadRequest)
	}
}
