// Author: Sunil Jain, CyberinQ LLC — Tenant-scoped PostgreSQL persistence & entitlement summary for floor workbenches.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"time"
)

func registerWorkbenchRoutesV56(mux *http.ServeMux, s *EdgeServer) {
	mux.HandleFunc("/api/v1/workbench/dpp", s.handleWorkbenchDPPV56)
	mux.HandleFunc("/api/v1/workbench/roll-sheet", s.handleWorkbenchRollSheetV56)
	mux.HandleFunc("/api/v1/workbench/hid-mappings", s.handleWorkbenchHIDMappingsV56)
	mux.HandleFunc("/api/v1/workbench/rfid-tags", s.handleWorkbenchRFIDTagsV56)
	mux.HandleFunc("/api/v1/workbench/entitlement-summary", s.handleWorkbenchEntitlementSummaryV56)
	mux.HandleFunc("/api/v1/workbench/intelligence-pulse", s.handleWorkbenchIntelligencePulseV56)
}

func (s *EdgeServer) handleWorkbenchEntitlementSummaryV56(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "GET required", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	ent := resolveEntitlements(os.Getenv("AGIPAREL_BUNDLE"), os.Getenv("AGIPAREL_EXTRA_MODULES"))
	docJSON(w, http.StatusOK, map[string]any{
		"bundle":          ent.Bundle,
		"enabled_count":   len(ent.EnabledModules),
		"locked_count":    len(ent.LockedModules),
		"enabled_modules": ent.EnabledModules,
		"locked_modules":  ent.LockedModules,
		"locked_routes":   ent.LockedRoutes,
	})
}

func workbenchTableExists(ctx context.Context, tx *sql.Tx, table string) bool {
	var ok bool
	_ = tx.QueryRowContext(ctx, `SELECT to_regclass($1) IS NOT NULL`, "public."+table).Scan(&ok)
	return ok
}

func (s *EdgeServer) handleWorkbenchDPPV56(w http.ResponseWriter, r *http.Request) {
	tenant, ok := sop2Ready(s, w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if s.db == nil {
		if r.Method == http.MethodGet {
			docJSON(w, http.StatusOK, map[string]any{"entries": []any{}, "persisted": false})
			return
		}
		if r.Method == http.MethodPost {
			docJSON(w, http.StatusAccepted, map[string]any{"status": "ACCEPTED_TRANSIENT", "persisted": false})
			return
		}
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()
	if !workbenchTableExists(ctx, tx, "dpp_three_layer_v56") {
		if r.Method == http.MethodGet {
			docJSON(w, http.StatusOK, map[string]any{"entries": []any{}, "persisted": false})
			return
		}
		if r.Method == http.MethodPost {
			docJSON(w, http.StatusAccepted, map[string]any{"status": "ACCEPTED_TRANSIENT", "persisted": false})
			return
		}
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.Method == http.MethodGet {
		rows, err := tx.QueryContext(ctx, `
			SELECT entry_key, plan_date::text, line_id, po_id, stage, ie_default, fh_adjusted, actual_qty, reason_code, note, mid_day_override
			FROM dpp_three_layer_v56 WHERE tenant_id=$1 ORDER BY updated_at DESC LIMIT 200`, tenant)
		if err != nil {
			http.Error(w, "Query failed", http.StatusServiceUnavailable)
			return
		}
		defer rows.Close()
		out := []map[string]any{}
		for rows.Next() {
			var k, d, l, p, st, rc, n string
			var ie, adj, act int
			var mid bool
			if err = rows.Scan(&k, &d, &l, &p, &st, &ie, &adj, &act, &rc, &n, &mid); err != nil {
				http.Error(w, "Scan failed", http.StatusServiceUnavailable)
				return
			}
			out = append(out, map[string]any{
				"key": k, "plan_date": d, "line_id": l, "po_id": p, "stage": st,
				"ie_default": ie, "fh_adjusted": adj, "actual_qty": act,
				"reason_code": rc, "note": n, "mid_day_override": mid,
			})
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"entries": out, "persisted": true})
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Key            string `json:"key"`
		PlanDate       string `json:"plan_date"`
		LineID         string `json:"line_id"`
		POID           string `json:"po_id"`
		Stage          string `json:"stage"`
		IEDefault      int    `json:"ie_default"`
		FHAdjusted     int    `json:"fh_adjusted"`
		ActualQty      int    `json:"actual_qty"`
		ReasonCode     string `json:"reason_code"`
		Note           string `json:"note"`
		MidDayOverride bool   `json:"mid_day_override"`
	}
	if !candidateJSONBody(w, r, 32768, &req) || strings.TrimSpace(req.LineID) == "" || strings.TrimSpace(req.POID) == "" || req.IEDefault <= 0 {
		http.Error(w, "Invalid DPP payload", http.StatusBadRequest)
		return
	}
	key := strings.TrimSpace(req.Key)
	if key == "" {
		key = req.PlanDate + "|" + req.LineID + "|" + req.POID + "|" + req.Stage
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO dpp_three_layer_v56 (
			tenant_id, entry_key, plan_date, line_id, po_id, stage,
			ie_default, fh_adjusted, actual_qty, reason_code, note, mid_day_override, updated_at
		) VALUES ($1,$2,$3::date,$4,$5,$6,$7,$8,$9,$10,$11,$12,clock_timestamp())
		ON CONFLICT (tenant_id, entry_key) DO UPDATE SET
			fh_adjusted=EXCLUDED.fh_adjusted, actual_qty=EXCLUDED.actual_qty,
			reason_code=EXCLUDED.reason_code, note=EXCLUDED.note,
			mid_day_override=EXCLUDED.mid_day_override, updated_at=clock_timestamp()`,
		tenant, key, nonEmptyOr(req.PlanDate, time.Now().UTC().Format("2006-01-02")),
		req.LineID, req.POID, nonEmptyOr(req.Stage, "SEWING"), req.IEDefault, req.FHAdjusted,
		req.ActualQty, nonEmptyOr(req.ReasonCode, "NONE"), req.Note, req.MidDayOverride)
	if err != nil {
		http.Error(w, "Failed to save DPP entry: "+err.Error(), http.StatusUnprocessableEntity)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusOK, map[string]any{"status": "SAVED", "key": key, "persisted": true})
}

func (s *EdgeServer) handleWorkbenchRollSheetV56(w http.ResponseWriter, r *http.Request) {
	tenant, ok := sop2Ready(s, w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if s.db == nil {
		docJSON(w, http.StatusOK, map[string]any{"rows": []any{}, "persisted": false})
		return
	}
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()
	if !workbenchTableExists(ctx, tx, "supplier_roll_sheet_v56") {
		docJSON(w, http.StatusOK, map[string]any{"rows": []any{}, "persisted": false})
		return
	}
	if r.Method == http.MethodGet {
		rows, err := tx.QueryContext(ctx, `
			SELECT po_number, serial_no, supplier_code, fabric_desc, color, shade,
			       width_cm::float8, length_m::float8, actual_length_m, actual_width_cm, tag_epc, status
			FROM supplier_roll_sheet_v56 WHERE tenant_id=$1 ORDER BY serial_no ASC LIMIT 500`, tenant)
		if err != nil {
			http.Error(w, "Query failed", http.StatusServiceUnavailable)
			return
		}
		defer rows.Close()
		out := []map[string]any{}
		for rows.Next() {
			var po, ser, sup, desc, col, shd, epc, st string
			var wid, lenM float64
			var actLen, actWid sql.NullFloat64
			if err = rows.Scan(&po, &ser, &sup, &desc, &col, &shd, &wid, &lenM, &actLen, &actWid, &epc, &st); err != nil {
				http.Error(w, "Scan failed", http.StatusServiceUnavailable)
				return
			}
			var aL, aW any
			if actLen.Valid {
				aL = actLen.Float64
			}
			if actWid.Valid {
				aW = actWid.Float64
			}
			out = append(out, map[string]any{
				"po_number": po, "serial_no": ser, "supplier_code": sup, "fabric_desc": desc,
				"color": col, "shade": shd, "width_cm": wid, "length_m": lenM,
				"actual_length_m": aL, "actual_width_cm": aW, "tag_epc": epc, "status": st,
			})
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"rows": out, "persisted": true})
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		PONumber string `json:"po_number"`
		Rows     []struct {
			SerialNo     string   `json:"serial_no"`
			SupplierCode string   `json:"supplier_code"`
			FabricDesc   string   `json:"fabric_desc"`
			Color        string   `json:"color"`
			Shade        string   `json:"shade"`
			WidthCM      float64  `json:"width_cm"`
			LengthM      float64  `json:"length_m"`
			ActualLenM   *float64 `json:"actual_length_m"`
			ActualWidCM  *float64 `json:"actual_width_cm"`
			TagEPC       string   `json:"tag_epc"`
			Status       string   `json:"status"`
		} `json:"rows"`
	}
	if !candidateJSONBody(w, r, 262144, &req) {
		return
	}
	for _, item := range req.Rows {
		if strings.TrimSpace(item.SerialNo) == "" || item.LengthM <= 0 {
			continue
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO supplier_roll_sheet_v56 (
				tenant_id, po_number, serial_no, supplier_code, fabric_desc, color, shade,
				width_cm, length_m, actual_length_m, actual_width_cm, tag_epc, status, updated_at
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,clock_timestamp())
			ON CONFLICT (tenant_id, serial_no) DO UPDATE SET
				po_number=EXCLUDED.po_number, actual_length_m=EXCLUDED.actual_length_m,
				actual_width_cm=EXCLUDED.actual_width_cm, tag_epc=EXCLUDED.tag_epc,
				status=EXCLUDED.status, updated_at=clock_timestamp()`,
			tenant, req.PONumber, item.SerialNo, item.SupplierCode, item.FabricDesc,
			item.Color, item.Shade, item.WidthCM, item.LengthM, item.ActualLenM,
			item.ActualWidCM, item.TagEPC, nonEmptyOr(item.Status, "SHORT"))
		if err != nil {
			http.Error(w, "Failed to persist roll row: "+err.Error(), http.StatusUnprocessableEntity)
			return
		}
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusOK, map[string]any{"status": "SAVED", "count": len(req.Rows), "persisted": true})
}

func (s *EdgeServer) handleWorkbenchHIDMappingsV56(w http.ResponseWriter, r *http.Request) {
	tenant, ok := sop2Ready(s, w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if s.db == nil {
		docJSON(w, http.StatusOK, map[string]any{"mappings": map[string]string{}, "persisted": false})
		return
	}
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()
	if !workbenchTableExists(ctx, tx, "hid_bundle_mappings_v56") {
		docJSON(w, http.StatusOK, map[string]any{"mappings": map[string]string{}, "persisted": false})
		return
	}
	draftID := strings.TrimSpace(r.URL.Query().Get("draft_id"))
	if r.Method == http.MethodGet {
		m := map[string]string{}
		rows, err := tx.QueryContext(ctx, `
			SELECT label_code, epc_hex FROM hid_bundle_mappings_v56
			WHERE tenant_id=$1 AND draft_id=$2::uuid AND NOT faulty`, tenant, draftID)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var lbl, epc string
				if rows.Scan(&lbl, &epc) == nil {
					m[lbl] = epc
				}
			}
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"mappings": m, "persisted": true})
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		DraftID   string            `json:"draft_id"`
		LabelCode string            `json:"label_code"`
		EPCHex    string            `json:"epc_hex"`
		Remove    bool              `json:"remove"`
		Mappings  map[string]string `json:"mappings"`
	}
	if !candidateJSONBody(w, r, 131072, &req) || !cutDraftUUID.MatchString(req.DraftID) {
		http.Error(w, "Valid draft_id required", http.StatusBadRequest)
		return
	}
	if req.LabelCode != "" && req.Remove {
		_, _ = tx.ExecContext(ctx, `DELETE FROM hid_bundle_mappings_v56 WHERE tenant_id=$1 AND draft_id=$2::uuid AND label_code=$3`, tenant, req.DraftID, req.LabelCode)
	} else if req.LabelCode != "" && req.EPCHex != "" {
		_, _ = tx.ExecContext(ctx, `
			INSERT INTO hid_bundle_mappings_v56 (tenant_id, draft_id, label_code, epc_hex, faulty, mapped_at)
			VALUES ($1,$2::uuid,$3,$4,false,clock_timestamp())
			ON CONFLICT (tenant_id, draft_id, label_code) DO UPDATE SET epc_hex=EXCLUDED.epc_hex, mapped_at=clock_timestamp()`,
			tenant, req.DraftID, req.LabelCode, strings.ToUpper(strings.TrimSpace(req.EPCHex)))
	}
	for lbl, epc := range req.Mappings {
		if strings.TrimSpace(lbl) == "" || strings.TrimSpace(epc) == "" {
			continue
		}
		_, _ = tx.ExecContext(ctx, `
			INSERT INTO hid_bundle_mappings_v56 (tenant_id, draft_id, label_code, epc_hex, faulty, mapped_at)
			VALUES ($1,$2::uuid,$3,$4,false,clock_timestamp())
			ON CONFLICT (tenant_id, draft_id, label_code) DO UPDATE SET epc_hex=EXCLUDED.epc_hex, mapped_at=clock_timestamp()`,
			tenant, req.DraftID, lbl, strings.ToUpper(strings.TrimSpace(epc)))
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusOK, map[string]any{"status": "SAVED", "persisted": true})
}

func (s *EdgeServer) handleWorkbenchRFIDTagsV56(w http.ResponseWriter, r *http.Request) {
	tenant, ok := sop2Ready(s, w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if s.db == nil {
		docJSON(w, http.StatusOK, map[string]any{"tags": map[string]any{}, "persisted": false})
		return
	}
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()
	if !workbenchTableExists(ctx, tx, "rfid_tag_lifecycle_v56") {
		docJSON(w, http.StatusOK, map[string]any{"tags": map[string]any{}, "persisted": false})
		return
	}
	if r.Method == http.MethodGet {
		rows, err := tx.QueryContext(ctx, `
			SELECT epc_hex, tag_type, status, target_type, target_id, po_number, qty, zone, parents, cycles
			FROM rfid_tag_lifecycle_v56 WHERE tenant_id=$1 ORDER BY epc_hex ASC LIMIT 1000`, tenant)
		if err != nil {
			http.Error(w, "Query failed", http.StatusServiceUnavailable)
			return
		}
		defer rows.Close()
		out := map[string]any{}
		for rows.Next() {
			var epc, typ, st, tType, tID, po, zn string
			var qty sql.NullFloat64
			var rawParents []byte
			var cyc int
			if err = rows.Scan(&epc, &typ, &st, &tType, &tID, &po, &qty, &zn, &rawParents, &cyc); err != nil {
				http.Error(w, "Scan failed", http.StatusServiceUnavailable)
				return
			}
			var parents []string
			_ = json.Unmarshal(rawParents, &parents)
			var qVal any
			if qty.Valid {
				qVal = qty.Float64
			}
			out[epc] = map[string]any{
				"epc": epc, "tag_type": typ, "status": st, "target_type": tType,
				"target_id": tID, "po_number": po, "qty": qVal, "zone": zn,
				"parents": parents, "cycles": cyc,
			}
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"tags": out, "persisted": true})
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Tags map[string]struct {
			EPC        string   `json:"epc"`
			TagType    string   `json:"tag_type"`
			Status     string   `json:"status"`
			TargetType string   `json:"target_type"`
			TargetID   string   `json:"target_id"`
			PONumber   string   `json:"po_number"`
			Qty        *float64 `json:"qty"`
			Zone       string   `json:"zone"`
			Parents    []string `json:"parents"`
			Cycles     int      `json:"cycles"`
		} `json:"tags"`
	}
	if !candidateJSONBody(w, r, 262144, &req) {
		return
	}
	for epcKey, item := range req.Tags {
		epc := strings.ToUpper(strings.TrimSpace(nonEmptyOr(item.EPC, epcKey)))
		if epc == "" {
			continue
		}
		bPar, _ := json.Marshal(item.Parents)
		_, err = tx.ExecContext(ctx, `
			INSERT INTO rfid_tag_lifecycle_v56 (
				tenant_id, epc_hex, tag_type, status, target_type, target_id, po_number, qty, zone, parents, cycles, updated_at
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::jsonb,$11,clock_timestamp())
			ON CONFLICT (tenant_id, epc_hex) DO UPDATE SET
				tag_type=EXCLUDED.tag_type, status=EXCLUDED.status, target_type=EXCLUDED.target_type,
				target_id=EXCLUDED.target_id, po_number=EXCLUDED.po_number, qty=EXCLUDED.qty,
				zone=EXCLUDED.zone, parents=EXCLUDED.parents, cycles=EXCLUDED.cycles, updated_at=clock_timestamp()`,
			tenant, epc, nonEmptyOr(item.TagType, "UHF_BUNDLE"), nonEmptyOr(item.Status, "UNUSED"),
			item.TargetType, item.TargetID, item.PONumber, item.Qty, nonEmptyOr(item.Zone, "TAG_STORE"),
			string(bPar), item.Cycles)
		if err != nil {
			http.Error(w, "Failed to persist RFID tag: "+err.Error(), http.StatusUnprocessableEntity)
			return
		}
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusOK, map[string]any{"status": "SAVED", "count": len(req.Tags), "persisted": true})
}

func safeTenantTableCount(ctx context.Context, tx *sql.Tx, table, tenant string) *int {
	if !workbenchTableExists(ctx, tx, table) {
		return nil
	}
	_, _ = tx.ExecContext(ctx, "SAVEPOINT sp_cnt")
	var cnt int
	err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM public."+table+" WHERE tenant_id = $1", tenant).Scan(&cnt)
	if err != nil {
		_, _ = tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT sp_cnt")
		return nil
	}
	_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_cnt")
	return &cnt
}

func (s *EdgeServer) handleWorkbenchIntelligencePulseV56(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "GET required", http.StatusMethodNotAllowed)
		return
	}
	tenant, ok := sop2Ready(s, w)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if s.db == nil {
		docJSON(w, http.StatusOK, map[string]any{"persisted": false, "metrics": map[string]any{}})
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

	metrics := map[string]any{
		"setup_facts":     safeTenantTableCount(ctx, tx, "factory_fact_events_v65b", tenant),
		"buyer_orders":    safeTenantTableCount(ctx, tx, "buyer_order_handoffs_v65c1", tenant),
		"mill_rolls":      safeTenantTableCount(ctx, tx, "supplier_roll_sheet_v56", tenant),
		"cut_drafts":      safeTenantTableCount(ctx, tx, "cut_lay_drafts_v8", tenant),
		"hid_bundle_maps": safeTenantTableCount(ctx, tx, "hid_bundle_mappings_v56", tenant),
		"rfid_tags_total": safeTenantTableCount(ctx, tx, "rfid_tag_lifecycle_v56", tenant),
		"dpp_entries":     safeTenantTableCount(ctx, tx, "dpp_three_layer_v56", tenant),
	}
	_ = tx.Commit()
	docJSON(w, http.StatusOK, map[string]any{
		"persisted": true,
		"tenant_id": tenant,
		"metrics":   metrics,
	})
}
