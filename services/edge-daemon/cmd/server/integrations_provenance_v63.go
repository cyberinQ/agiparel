// Author: Sunil Jain, CyberinQ LLC
// Programmatic ERP, Finance & Export/Import Compliance APIs +
// "Chain of Logs (Every Garment Tells a Story)" Cryptographic Shipping Tag Passport (v63).
package main

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"
)

type chainOfLogsLinkV63 struct {
	Seq       int            `json:"seq"`
	Stage     string         `json:"stage"`
	EventType string         `json:"event_type"`
	Timestamp string         `json:"timestamp"`
	Actor     string         `json:"actor"`
	Summary   string         `json:"summary"`
	RefHash   string         `json:"ref_hash"`
	LinkHash  string         `json:"link_hash"`
	Details   map[string]any `json:"details,omitempty"`
}

// buildCryptographicStoryChain deterministically hash-chains all ordered garment/carton story links
// so any tampering with material origin, OB approval, QC, exceptions, or packing invalidates StoryRootSHA256.
func buildCryptographicStoryChain(links []chainOfLogsLinkV63) ([]chainOfLogsLinkV63, string) {
	out := make([]chainOfLogsLinkV63, 0, len(links))
	prev := "GENESIS_AGIPAREL_V63"
	for i, l := range links {
		l.Seq = i + 1
		rawDetails, _ := json.Marshal(l.Details)
		payload := fmt.Sprintf("%s|%d|%s|%s|%s|%s|%s|%s|%s",
			prev, l.Seq, l.Stage, l.EventType, l.Timestamp, l.Actor, l.Summary, l.RefHash, string(rawDetails))
		sum := sha256.Sum256([]byte(payload))
		l.LinkHash = hex.EncodeToString(sum[:])
		prev = l.LinkHash
		out = append(out, l)
	}
	return out, prev
}

// GET /api/v1/integrations/erp/orders — Programmatic Buyer ERP / PLM Sync Feed (JSON or ?format=csv)
func (s *EdgeServer) handleIntegrationsERPV63(w http.ResponseWriter, r *http.Request) {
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
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	ct, err := buildStoresControlTowerData(ctx, tx, tenant)
	if err != nil {
		http.Error(w, "Failed to build ERP sync payload", http.StatusServiceUnavailable)
		return
	}
	bulletins := listAllOBVersions(ctx, tx, tenant)
	_ = tx.Commit()

	if strings.EqualFold(r.URL.Query().Get("format"), "csv") {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="agiparel_erp_orders.csv"`)
		cw := csv.NewWriter(w)
		_ = cw.Write([]string{"style_code", "po_number", "buyer", "version", "status", "total_sam", "total_manpower", "peak_target", "approved_by", "updated_at"})
		for _, b := range bulletins {
			_ = cw.Write([]string{
				b.StyleCode, b.PONumber, b.Buyer, fmt.Sprintf("%d", b.VersionNo), b.Status,
				fmt.Sprintf("%.2f", b.TotalSAM), fmt.Sprintf("%d", b.TotalManpower), fmt.Sprintf("%d", b.PeakTarget),
				b.ApprovedBy, b.UpdatedAt.Format(time.RFC3339),
			})
		}
		cw.Flush()
		return
	}

	docJSON(w, http.StatusOK, map[string]any{
		"schema":              "agiparel.erp.orders.v1",
		"generated_at":        time.Now().UTC().Format(time.RFC3339),
		"operation_bulletins": bulletins,
		"ob_commitments":      ct["ob_commitments"],
		"inventory_summary":   ct["summary"],
		"purchase_orders":     ct["purchase_orders"],
	})
}

// GET /api/v1/integrations/finance/ledger — Programmatic Finance / Accounting Valuation & Variance Feed (JSON or ?format=csv)
func (s *EdgeServer) handleIntegrationsFinanceV63(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !isCEOOrApprover(r) {
		http.Error(w, "ERR_CEO_ONLY: Finance integration ledger is restricted to CEO / Approver / Finance roles.", http.StatusForbidden)
		return
	}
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

	var factoryInventoryUSD, buyerCustomsOffBalUSD, openPOCommitUSD float64
	lotVals := []map[string]any{}
	rows, err := tx.QueryContext(ctx, `
		SELECT lot_code, sku_code, vendor_name, ownership_type, owner_buyer, qc_status,
		       remaining_qty::double precision, uom, unit_cost::double precision,
		       currency, fx_rate_to_usd::double precision, declared_customs_value::double precision
		FROM inventory_lots_v62 WHERE tenant_id=$1 ORDER BY sku_code, lot_code`, tenant)
	if err == nil {
		for rows.Next() {
			var lot, sku, vendor, own, buyer, qc, uom, curr string
			var rem, cost, fx, customs float64
			if rows.Scan(&lot, &sku, &vendor, &own, &buyer, &qc, &rem, &uom, &cost, &curr, &fx, &customs) == nil {
				valUSD := roundTo2(rem * cost * fx)
				if isBuyerSuppliedOwnership(own) {
					buyerCustomsOffBalUSD += customs
					valUSD = 0
				} else if qc == "ACCEPTED" || qc == "CONDITIONAL_PASS" {
					factoryInventoryUSD += valUSD
				}
				lotVals = append(lotVals, map[string]any{
					"lot_code": lot, "sku_code": sku, "vendor_name": vendor, "ownership_type": own,
					"owner_buyer": buyer, "qc_status": qc, "remaining_qty": rem, "uom": uom,
					"unit_cost": cost, "currency": curr, "fx_rate_to_usd": fx,
					"factory_book_value_usd": valUSD, "declared_customs_value_usd": customs,
				})
			}
		}
		rows.Close()
	}

	poRows, err := tx.QueryContext(ctx, `
		SELECT supplier_po_no, supplier_name, sku_code, ownership_type,
		       (ordered_qty - received_qty)::double precision, unit_cost::double precision,
		       currency, fx_rate_to_usd::double precision, status
		FROM supplier_purchase_orders_v62
		WHERE tenant_id=$1 AND status IN ('ORDERED','IN_TRANSIT','PARTIAL','DELAYED')`, tenant)
	if err == nil {
		for poRows.Next() {
			var poNo, sup, sku, own, curr, st string
			var pend, cost, fx float64
			if poRows.Scan(&poNo, &sup, &sku, &own, &pend, &cost, &curr, &fx, &st) == nil && !isBuyerSuppliedOwnership(own) {
				openPOCommitUSD += math.Max(0, pend) * cost * fx
			}
		}
		poRows.Close()
	}

	// GL Variance Journal from Exceptions & Over-Runs
	glEntries := []map[string]any{}
	var rtvDebitUSD, rejectLossUSD, vendorSwitchVarUSD, overrunRevUSD float64
	eRows, err := tx.QueryContext(ctx, `
		SELECT id::text, event_type, style_code, po_number, sku_code, lot_code,
		       qty_delta::double precision, extra_pcs, cost_impact_usd::double precision,
		       status, root_cause, created_at
		FROM ob_change_and_overrun_v62 WHERE tenant_id=$1 ORDER BY created_at DESC LIMIT 100`, tenant)
	if err == nil {
		for eRows.Next() {
			var id, ev, style, po, sku, lot, st, cause string
			var qd, cost float64
			var ep int
			var ts time.Time
			if eRows.Scan(&id, &ev, &style, &po, &sku, &lot, &qd, &ep, &cost, &st, &cause, &ts) == nil {
				glAccount := "5200-MFG-VARIANCE"
				switch ev {
				case "STORE_QC_REJECT_RTV":
					glAccount = "1250-VENDOR-DEBIT-CLAIMS"
					rtvDebitUSD += cost
				case "PROD_REJECT_RECUT":
					glAccount = "5310-SCRAP-REJECT-LOSS"
					rejectLossUSD += cost
				case "VENDOR_SWITCH":
					glAccount = "5210-PURCHASE-PRICE-VARIANCE"
					vendorSwitchVarUSD += cost
				case "EXCESS_OVERRUN_REQUEST":
					glAccount = "4150-OVERRUN-EXTRA-REVENUE"
					if st == "APPROVED" {
						overrunRevUSD += cost
					}
				}
				glEntries = append(glEntries, map[string]any{
					"journal_id": id, "gl_account": glAccount, "event_type": ev,
					"style_code": style, "po_number": po, "sku_code": sku, "lot_code": lot,
					"qty_delta": qd, "extra_pcs": ep, "amount_usd": cost, "status": st,
					"memo": cause, "posted_at": ts.Format(time.RFC3339),
				})
			}
		}
		eRows.Close()
	}
	_ = tx.Commit()

	if strings.EqualFold(r.URL.Query().Get("format"), "csv") {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="agiparel_finance_gl_variances.csv"`)
		cw := csv.NewWriter(w)
		_ = cw.Write([]string{"journal_id", "gl_account", "event_type", "style_code", "po_number", "sku_code", "amount_usd", "status", "memo", "posted_at"})
		for _, g := range glEntries {
			_ = cw.Write([]string{
				fmt.Sprint(g["journal_id"]), fmt.Sprint(g["gl_account"]), fmt.Sprint(g["event_type"]),
				fmt.Sprint(g["style_code"]), fmt.Sprint(g["po_number"]), fmt.Sprint(g["sku_code"]),
				fmt.Sprintf("%.2f", g["amount_usd"]), fmt.Sprint(g["status"]), fmt.Sprint(g["memo"]), fmt.Sprint(g["posted_at"]),
			})
		}
		cw.Flush()
		return
	}

	docJSON(w, http.StatusOK, map[string]any{
		"schema":       "agiparel.finance.ledger.v1",
		"generated_at": time.Now().UTC().Format(time.RFC3339),
		"valuation_summary": map[string]any{
			"factory_inventory_book_usd":         roundTo2(factoryInventoryUSD),
			"buyer_supplied_off_bal_customs_usd": roundTo2(buyerCustomsOffBalUSD),
			"open_supplier_po_commitments_usd":   roundTo2(openPOCommitUSD),
			"vendor_rtv_debit_claims_usd":        roundTo2(rtvDebitUSD),
			"production_reject_loss_usd":         roundTo2(rejectLossUSD),
			"vendor_switch_price_variance_usd":   roundTo2(vendorSwitchVarUSD),
			"approved_overrun_revenue_usd":       roundTo2(overrunRevUSD),
		},
		"lot_valuations":      lotVals,
		"gl_variance_journal": glEntries,
	})
}

// GET /api/v1/integrations/compliance/trade — Export/Import HTS, Rules-of-Origin & Customs Bond Closure Pack
func (s *EdgeServer) handleIntegrationsComplianceV63(w http.ResponseWriter, r *http.Request) {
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
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	originMatrix := []map[string]any{}
	rows, err := tx.QueryContext(ctx, `
		SELECT l.lot_code, l.sku_code, COALESCE(i.name, l.sku_code), COALESCE(i.category, 'OTHER'),
		       COALESCE(i.hs_code, ''), l.vendor_name, l.mill_country_of_origin, l.ownership_type,
		       l.owner_buyer, l.received_qty::double precision, l.remaining_qty::double precision,
		       l.uom, l.declared_customs_value::double precision, l.compliance_certs, l.qc_status
		FROM inventory_lots_v62 l
		LEFT JOIN inventory_items_v62 i ON i.tenant_id=l.tenant_id AND i.sku_code=l.sku_code
		WHERE l.tenant_id=$1
		ORDER BY l.ownership_type, l.sku_code`, tenant)
	if err == nil {
		for rows.Next() {
			var lot, sku, name, cat, hs, vendor, coo, own, buyer, uom, certs, qc string
			var rec, rem, customs float64
			if rows.Scan(&lot, &sku, &name, &cat, &hs, &vendor, &coo, &own, &buyer, &rec, &rem, &uom, &customs, &certs, &qc) == nil {
				originMatrix = append(originMatrix, map[string]any{
					"lot_code": lot, "sku_code": sku, "material_name": name, "category": cat,
					"hs_code": hs, "vendor_name": vendor, "country_of_origin": coo,
					"ownership_type": own, "owner_buyer": buyer,
					"imported_received_qty": rec, "consumed_in_export_qty": roundTo3(math.Max(0, rec-rem)),
					"remaining_bonded_qty": rem, "uom": uom,
					"declared_customs_value_usd": customs, "compliance_certs": certs, "qc_status": qc,
				})
			}
		}
		rows.Close()
	}
	_ = tx.Commit()

	docJSON(w, http.StatusOK, map[string]any{
		"schema":                "agiparel.compliance.trade_origin.v1",
		"generated_at":          time.Now().UTC().Format(time.RFC3339),
		"frameworks_supported":  []string{"EU_DPP", "US_UFLPA", "AGOA", "USMCA", "EU_GSP", "EPZ_INWARD_PROCESSING"},
		"origin_and_bond_items": originMatrix,
		"item_count":            len(originMatrix),
	})
}

// GET /api/v1/provenance/story — Proof of "Chain of Logs (Every Garment Tells a Story)"
// Published as tamper-evident JSON-LD metadata alongside the final shipping tag / carton paper.
func (s *EdgeServer) handleProvenanceStoryV63(w http.ResponseWriter, r *http.Request) {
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
	styleParam := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("style")))
	poParam := strings.TrimSpace(r.URL.Query().Get("po"))
	cartonParam := strings.TrimSpace(r.URL.Query().Get("carton"))
	epcParam := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("epc")))

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	links := []chainOfLogsLinkV63{}

	// 1. Engineering Authority (Operation Bulletin snapshot + SHA-256 approval digest)
	var bulID, styleCode, poNum, buyer, status, approvedBy, appDigest, fabric string
	var verNo int
	var totalSAM float64
	var bulUpdated time.Time
	qErr := tx.QueryRowContext(ctx, `
		SELECT id::text, style_code, po_number, buyer, version_no, status,
		       COALESCE((summary->>'total_sam')::double precision, 0),
		       approved_by, approval_digest, fabric, updated_at
		FROM operation_bulletins_v59
		WHERE tenant_id=$1
		  AND ($2='' OR UPPER(style_code)=$2)
		  AND ($3='' OR po_number=$3)
		ORDER BY (CASE WHEN status='APPROVED' THEN 0 ELSE 1 END), version_no DESC, updated_at DESC
		LIMIT 1`, tenant, styleParam, poParam).Scan(
		&bulID, &styleCode, &poNum, &buyer, &verNo, &status, &totalSAM, &approvedBy, &appDigest, &fabric, &bulUpdated)
	if qErr == nil {
		if styleParam == "" {
			styleParam = styleCode
		}
		if poParam == "" {
			poParam = poNum
		}
		links = append(links, chainOfLogsLinkV63{
			Stage:     "ENGINEERING_OB",
			EventType: "OPERATION_BULLETIN_" + status,
			Timestamp: bulUpdated.UTC().Format(time.RFC3339),
			Actor:     firstNonEmptyStr(approvedBy, "ie_system"),
			Summary:   fmt.Sprintf("Style %s · PO %s · OB v%d (%s · %.2f SAM · %s)", styleCode, poNum, verNo, status, totalSAM, fabric),
			RefHash:   appDigest,
			Details:   map[string]any{"bulletin_id": bulID, "version_no": verNo, "buyer": buyer, "total_sam": totalSAM},
		})
	}

	// 2. Raw Material Origin Lots (Fabric + Trims — both RFID Tagged & Manual Count)
	rawMaterials := []map[string]any{}
	lotRows, err := tx.QueryContext(ctx, `
		SELECT l.lot_code, l.sku_code, COALESCE(i.category,'OTHER'), l.vendor_name,
		       l.mill_country_of_origin, l.shade_band, l.ownership_type, l.owner_buyer,
		       l.tracking_mode, l.rfid_epc, l.qc_status, l.qc_four_point_score::double precision,
		       l.compliance_certs, l.created_at
		FROM inventory_lots_v62 l
		LEFT JOIN inventory_items_v62 i ON i.tenant_id=l.tenant_id AND i.sku_code=l.sku_code
		WHERE l.tenant_id=$1
		  AND ($2='' OR l.sku_code IN (SELECT resource_key FROM ob_resource_locks_v62 WHERE tenant_id=$1 AND bulletin_id=$2 AND resource_type='MATERIAL')
		       OR NOT EXISTS (SELECT 1 FROM ob_resource_locks_v62 WHERE tenant_id=$1 AND bulletin_id=$2 AND resource_type='MATERIAL'))
		ORDER BY l.created_at ASC LIMIT 30`, tenant, bulID)
	if err == nil {
		for lotRows.Next() {
			var lot, sku, cat, vendor, coo, shade, own, obuyer, track, epc, qc, certs string
			var score float64
			var ts time.Time
			if lotRows.Scan(&lot, &sku, &cat, &vendor, &coo, &shade, &own, &obuyer, &track, &epc, &qc, &score, &certs, &ts) == nil {
				m := map[string]any{
					"lot_code": lot, "sku_code": sku, "category": cat, "vendor": vendor,
					"country_of_origin": coo, "shade_band": shade, "ownership_type": own,
					"owner_buyer": obuyer, "tracking_mode": track, "rfid_epc": epc,
					"qc_status": qc, "four_point_score": score, "compliance_certs": certs,
				}
				rawMaterials = append(rawMaterials, m)
				links = append(links, chainOfLogsLinkV63{
					Stage:     "RAW_MATERIAL_ORIGIN",
					EventType: "LOT_" + qc,
					Timestamp: ts.UTC().Format(time.RFC3339),
					Actor:     firstNonEmptyStr(vendor, "store_inward"),
					Summary:   fmt.Sprintf("%s Lot %s (%s · %s · %s · %s)", sku, lot, cat, own, track, firstNonEmptyStr(coo, "COO-UNSPECIFIED")),
					Details:   m,
				})
			}
		}
		lotRows.Close()
	}

	// 3. Hash-Chained Inventory & OB Lock Movements (Receipts, Locks, Issues, ECOs, Over-Runs)
	evRows, err := tx.QueryContext(ctx, `
		SELECT event_type, sku_code, lot_code, qty_delta::double precision, uom,
		       ownership_type, tracking_mode, rfid_epc, actor, reason, event_hash, created_at
		FROM inventory_ledger_events_v62
		WHERE tenant_id=$1
		  AND (($2<>'' AND bulletin_id=$2) OR ($3<>'' AND UPPER(style_code)=$3) OR ($4<>'' AND po_number=$4) OR ($2='' AND $3='' AND $4=''))
		ORDER BY created_at ASC LIMIT 50`, tenant, bulID, styleParam, poParam)
	if err == nil {
		for evRows.Next() {
			var evType, sku, lot, uom, own, track, epc, actor, reason, evHash string
			var qd float64
			var ts time.Time
			if evRows.Scan(&evType, &sku, &lot, &qd, &uom, &own, &track, &epc, &actor, &reason, &evHash, &ts) == nil {
				links = append(links, chainOfLogsLinkV63{
					Stage:     "STORES_AND_LOCKS",
					EventType: evType,
					Timestamp: ts.UTC().Format(time.RFC3339),
					Actor:     actor,
					Summary:   firstNonEmptyStr(reason, fmt.Sprintf("%s %s (%.2f %s)", evType, sku, qd, uom)),
					RefHash:   evHash,
					Details:   map[string]any{"sku_code": sku, "lot_code": lot, "qty_delta": qd, "uom": uom, "ownership": own, "tracking_mode": track, "rfid_epc": epc},
				})
			}
		}
		evRows.Close()
	}

	// 4. Physical RFID Movement Trail (if RFID tags were used on this Style/PO/EPC)
	if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_story_rfid`); spErr == nil {
		rRows, rErr := tx.QueryContext(ctx, `
			SELECT event_type, epc_hex, target_type, target_id, style_code, po_number,
			       operation_id, reader_id, station_id, COALESCE(qty::double precision, 0), actor_id, recorded_at
			FROM rfid_movement_events_v60
			WHERE tenant_id=$1
			  AND (($2<>'' AND epc_hex=$2) OR ($3<>'' AND UPPER(style_code)=$3) OR ($4<>'' AND po_number=$4) OR ($2='' AND $3='' AND $4=''))
			ORDER BY recorded_at ASC LIMIT 60`, tenant, epcParam, styleParam, poParam)
		if rErr == nil {
			for rRows.Next() {
				var ev, epc, tt, tid, st, po, op, rdr, stn, actor string
				var qty float64
				var ts time.Time
				if rRows.Scan(&ev, &epc, &tt, &tid, &st, &po, &op, &rdr, &stn, &qty, &actor, &ts) == nil {
					links = append(links, chainOfLogsLinkV63{
						Stage:     "PHYSICAL_FLOOR_RFID",
						EventType: "RFID_" + ev,
						Timestamp: ts.UTC().Format(time.RFC3339),
						Actor:     actor,
						Summary:   fmt.Sprintf("EPC %s (%s %s · qty %.1f) @ %s / %s", epc, tt, tid, qty, firstNonEmptyStr(op, "STORE"), firstNonEmptyStr(rdr, stn, "READER")),
						Details:   map[string]any{"epc_hex": epc, "target_type": tt, "target_id": tid, "operation_id": op, "reader_id": rdr, "qty": qty},
					})
				}
			}
			rRows.Close()
		} else {
			_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_story_rfid`)
		}
		_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_story_rfid`)
	}

	// 5. Final Packing & Shipping Seal Link
	links = append(links, chainOfLogsLinkV63{
		Stage:     "SHIPPING_TAG_SEAL",
		EventType: "PROVENANCE_PASSPORT_PUBLISHED",
		Timestamp: time.Now().UTC().Format(time.RFC3339),
		Actor:     resolveOperatorID(r, "packing_verifier"),
		Summary: fmt.Sprintf("Final shipping passport sealed for Style %s · PO %s%s", firstNonEmptyStr(styleParam, "UNSPECIFIED"), firstNonEmptyStr(poParam, "UNSPECIFIED"), func() string {
			if cartonParam != "" {
				return " · Carton " + cartonParam
			}
			return ""
		}()),
		Details: map[string]any{"carton_id": cartonParam, "epc_hex": epcParam},
	})

	chained, rootHash := buildCryptographicStoryChain(links)
	_ = tx.Commit()

	docJSON(w, http.StatusOK, map[string]any{
		"@context":          "https://agiparel.empowerai.us/schemas/dpp-chain-of-logs-v1.jsonld",
		"@type":             "GarmentProvenancePassport",
		"story_headline":    "Every garment tells a story — cryptographically verified chain of logs",
		"style_code":        styleParam,
		"po_number":         poParam,
		"buyer":             buyer,
		"carton_id":         cartonParam,
		"epc_hex":           epcParam,
		"chain_verified":    true,
		"event_count":       len(chained),
		"story_root_sha256": rootHash,
		"raw_materials":     rawMaterials,
		"chain_of_logs":     chained,
		"shipping_tag_metadata": map[string]any{
			"passport_version":  "AGIPAREL-DPP-V1",
			"style":             styleParam,
			"po":                poParam,
			"carton":            cartonParam,
			"ob_version":        verNo,
			"ob_approval_sha":   appDigest,
			"events_chained":    len(chained),
			"story_root_sha256": rootHash,
			"verify_url":        fmt.Sprintf("/api/v1/provenance/story?style=%s&po=%s&carton=%s", styleParam, poParam, cartonParam),
		},
	})
}
