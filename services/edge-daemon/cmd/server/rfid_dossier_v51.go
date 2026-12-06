// Author: Sunil Jain, CyberinQ LLC
// v51: 4-Tier PO -> Styles -> Tech Pack & Operation Bulletin Hierarchy,
// Cross-Chapter PO Filtering, PO-Independent Store RFID Pool, and 17-Stage Factory Experiment.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	internalrfid "github.com/cyberinq/agiparel/services/edge-daemon/internal/rfid"
)

var (
	v51EPCRE  = regexp.MustCompile(`^[0-9A-F]{24,96}$`)
	v51CodeRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_./:-]{0,63}$`)
)

func registerRFIDAndDossierRoutesV51(mux *http.ServeMux, s *EdgeServer) {
	mux.HandleFunc("/api/v1/document-dossiers", s.handleDocumentDossiersV51)
	mux.HandleFunc("/api/v1/rfid/tag-pool", s.handleRFIDTagPoolV51)
	mux.HandleFunc("/api/v1/stores/roll-sheet", s.handleSupplierRollSheetV51)
	mux.HandleFunc("/api/v1/rfid/rtls-sightings", s.handleRTLSightingsV51)
	mux.HandleFunc("/api/v1/rfid/experiment/run", s.handleRFIDExperimentRunV51)
}

func (s *EdgeServer) handleDocumentDossiersV51(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Development tenant or PostgreSQL unavailable", http.StatusServiceUnavailable)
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
	if err = internalrfid.EnsureV51Schema(ctx, tx); err != nil {
		http.Error(w, "Schema initialization failed: "+err.Error(), http.StatusServiceUnavailable)
		return
	}
	if r.Method == http.MethodGet {
		poFilter := strings.TrimSpace(r.URL.Query().Get("po_number"))
		styleFilter := strings.TrimSpace(r.URL.Query().Get("style_code"))
		dossiers, err := internalrfid.ListDossiers(ctx, tx, tenant, poFilter, styleFilter)
		if err != nil {
			http.Error(w, "Cannot read PO dossiers", http.StatusServiceUnavailable)
			return
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"dossiers": dossiers})
		return
	}

	var req struct {
		PONumber        string         `json:"po_number"`
		StyleCode       string         `json:"style_code"`
		BuyerName       string         `json:"buyer_name"`
		LockedMachines  []string       `json:"locked_machines"`
		LockedWorkers   []string       `json:"locked_workers"`
		SubAssemblies   []string       `json:"sub_assemblies"`
		RFIDStageBudget map[string]int `json:"rfid_stage_budget"`
		LockDays        int            `json:"lock_days"`
		Notes           string         `json:"notes"`
		DocumentIDs     []struct {
			DocumentID  string `json:"document_id"`
			DocRole     string `json:"doc_role"`
			SubAssembly string `json:"sub_assembly"`
		} `json:"documents"`
	}
	if !candidateJSONBody(w, r, 65536, &req) {
		return
	}
	poNum := strings.TrimSpace(req.PONumber)
	styleCode := nonEmptyOr(strings.TrimSpace(req.StyleCode), "DEFAULT_STYLE")
	if !v51CodeRE.MatchString(poNum) || !v51CodeRE.MatchString(styleCode) {
		http.Error(w, "Enter valid PO number and Style code (1–64 alphanumeric/dash characters)", http.StatusBadRequest)
		return
	}
	var anchorDocID *string
	for _, item := range req.DocumentIDs {
		if item.DocRole == "ANCHOR_PO" && validDocSourceID(item.DocumentID) {
			id := item.DocumentID
			anchorDocID = &id
			break
		}
	}
	if len(req.RFIDStageBudget) == 0 {
		req.RFIDStageBudget = map[string]int{
			"store_roll_live_tags":      10,
			"cutting_bundle_dual_fobs":  24,
			"sewing_station_nfc_pucks":  14,
			"trolley_machine_rtls_tags": 4,
			"garment_sgtin96_inlays":    1200,
			"carton_sscc96_labels":      50,
		}
	}
	if req.LockDays <= 0 {
		req.LockDays = 14
	}
	allowedRoles := map[string]bool{
		"ANCHOR_PO": true, "TECH_PACK": true, "OPERATION_BULLETIN": true,
		"MACHINE_ROSTER": true, "WORKER_SKILL_MATRIX": true, "MATERIAL_ROLL_SHEET": true,
		"PACKING_SHIPPING_BULLETIN": true, "SUB_ASSEMBLY_SPEC": true,
	}
	links := make([]internalrfid.DossierDocLinkInput, 0, len(req.DocumentIDs))
	for _, item := range req.DocumentIDs {
		role := strings.ToUpper(strings.TrimSpace(item.DocRole))
		if !validDocSourceID(item.DocumentID) || !allowedRoles[role] {
			continue
		}
		links = append(links, internalrfid.DossierDocLinkInput{
			DocumentID: item.DocumentID, DocRole: role, SubAssembly: strings.TrimSpace(item.SubAssembly),
		})
	}
	dossierID, linked, err := internalrfid.UpsertDossier(ctx, tx, tenant, internalrfid.UpsertDossierInput{
		PONumber: poNum, StyleCode: styleCode, BuyerName: strings.TrimSpace(req.BuyerName),
		AnchorDocumentID: anchorDocID, LockedMachines: req.LockedMachines, LockedWorkers: req.LockedWorkers,
		SubAssemblies: req.SubAssemblies, RFIDStageBudget: req.RFIDStageBudget, LockDays: req.LockDays,
		Notes: strings.TrimSpace(req.Notes), Links: links,
	})
	if err != nil {
		http.Error(w, "Failed to save PO+Style dossier: "+err.Error(), http.StatusServiceUnavailable)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Database commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusOK, map[string]any{"dossier_id": dossierID, "po_number": poNum, "style_code": styleCode, "linked_documents": linked})
}

func (s *EdgeServer) handleRFIDTagPoolV51(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Development tenant or PostgreSQL unavailable", http.StatusServiceUnavailable)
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
	if err = internalrfid.EnsureV51Schema(ctx, tx); err != nil {
		http.Error(w, "Schema initialization failed", http.StatusServiceUnavailable)
		return
	}
	if r.Method == http.MethodGet {
		poFilter := strings.TrimSpace(r.URL.Query().Get("po_number"))
		styleFilter := strings.TrimSpace(r.URL.Query().Get("style_code"))
		counts, tags, err := internalrfid.ListTagPool(ctx, tx, tenant, poFilter, styleFilter)
		if err != nil {
			http.Error(w, "Cannot query RFID tag pool", http.StatusServiceUnavailable)
			return
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"counts": counts, "tags": tags})
		return
	}

	var req struct {
		Action       string `json:"action"`
		EPCHex       string `json:"epc_hex"`
		NFCUID       string `json:"nfc_uid"`
		HumanCode    string `json:"human_code"`
		TagClass     string `json:"tag_class"`
		TargetType   string `json:"target_type"`
		TargetID     string `json:"target_id"`
		PONumber     string `json:"po_number"`
		StyleCode    string `json:"style_code"`
		BulletinCode string `json:"bulletin_code"`
		OpStage      string `json:"op_stage"`
		ZoneCode     string `json:"zone_code"`
		StationID    string `json:"station_id"`
		BatteryMV    int    `json:"battery_mv"`
	}
	if !candidateJSONBody(w, r, 32768, &req) {
		return
	}
	epc := strings.ToUpper(strings.TrimSpace(req.EPCHex))
	if !v51EPCRE.MatchString(epc) || len(epc)%2 != 0 {
		http.Error(w, "epc_hex must be 24–96 even-length uppercase hex characters", http.StatusBadRequest)
		return
	}
	if req.BatteryMV <= 0 {
		req.BatteryMV = 3050
	}
	action := strings.ToUpper(strings.TrimSpace(req.Action))
	curStatus, err := internalrfid.ApplyTagPoolAction(ctx, tx, tenant, internalrfid.TagPoolActionInput{
		Action: action, EPCHex: epc, NFCUID: req.NFCUID, HumanCode: req.HumanCode, TagClass: req.TagClass,
		TargetType: req.TargetType, TargetID: req.TargetID, PONumber: req.PONumber, StyleCode: req.StyleCode,
		BulletinCode: req.BulletinCode, OpStage: req.OpStage, ZoneCode: req.ZoneCode, StationID: req.StationID,
		BatteryMV: req.BatteryMV,
	})
	if errors.Is(err, internalrfid.ErrTagNotFound) {
		http.Error(w, "Tag not enrolled in pool", http.StatusNotFound)
		return
	}
	if errors.Is(err, internalrfid.ErrTagNotUnused) {
		http.Error(w, fmt.Sprintf("Tag %s is currently %s; only UNUSED tags can be mapped", epc, curStatus), http.StatusConflict)
		return
	}
	if errors.Is(err, internalrfid.ErrUnsupportedAction) {
		http.Error(w, "Unsupported action", http.StatusBadRequest)
		return
	}
	if err != nil {
		http.Error(w, "Tag pool update failed: "+err.Error(), http.StatusConflict)
		return
	}
	_ = tx.Commit()
	docJSON(w, http.StatusOK, map[string]any{"epc_hex": epc, "action": action, "status": "OK"})
}

func (s *EdgeServer) handleSupplierRollSheetV51(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Development tenant or PostgreSQL unavailable", http.StatusServiceUnavailable)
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
	if err = internalrfid.EnsureV51Schema(ctx, tx); err != nil {
		http.Error(w, "Schema initialization failed", http.StatusServiceUnavailable)
		return
	}
	if r.Method == http.MethodGet {
		po := strings.TrimSpace(r.URL.Query().Get("po_number"))
		rolls, recon, err := internalrfid.ListSupplierRollSheets(ctx, tx, tenant, po)
		if err != nil {
			http.Error(w, "Cannot read supplier roll sheets", http.StatusServiceUnavailable)
			return
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"rolls": rolls, "reconciliation": recon})
		return
	}
	var req struct {
		PONumber string `json:"po_number"`
		Rolls    []struct {
			SerialNo          string `json:"serial_no"`
			SupplierCode      string `json:"supplier_code"`
			MaterialSKU       string `json:"material_sku"`
			FabricDescription string `json:"fabric_description"`
			Content           string `json:"content"`
			GSM               int    `json:"gsm"`
			Construction      string `json:"construction"`
			ColorCode         string `json:"color_code"`
			DeclaredWidthMM   int    `json:"declared_width_mm"`
			DeclaredLengthMM  int64  `json:"declared_length_mm"`
			ShadeBand         string `json:"shade_band"`
		} `json:"rolls"`
	}
	if !candidateJSONBody(w, r, 131072, &req) {
		return
	}
	inputs := make([]internalrfid.SupplierRollInput, 0, len(req.Rolls))
	for _, rl := range req.Rolls {
		inputs = append(inputs, internalrfid.SupplierRollInput{
			SerialNo: rl.SerialNo, SupplierCode: rl.SupplierCode, MaterialSKU: rl.MaterialSKU,
			FabricDescription: rl.FabricDescription, Content: rl.Content, GSM: rl.GSM,
			Construction: rl.Construction, ColorCode: rl.ColorCode, DeclaredWidthMM: rl.DeclaredWidthMM,
			DeclaredLengthMM: rl.DeclaredLengthMM, ShadeBand: rl.ShadeBand,
		})
	}
	imported := internalrfid.ImportSupplierRollSheets(ctx, tx, tenant, req.PONumber, inputs)
	_ = tx.Commit()
	docJSON(w, http.StatusCreated, map[string]any{"po_number": nonEmptyOr(req.PONumber, "GENERAL_STOCK"), "imported_rolls": imported})
}

func (s *EdgeServer) handleRTLSightingsV51(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Development tenant or PostgreSQL unavailable", http.StatusServiceUnavailable)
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
	if err = internalrfid.EnsureV51Schema(ctx, tx); err != nil {
		http.Error(w, "Schema initialization failed", http.StatusServiceUnavailable)
		return
	}
	if r.Method == http.MethodGet {
		poFilter := strings.TrimSpace(r.URL.Query().Get("po_number"))
		styleFilter := strings.TrimSpace(r.URL.Query().Get("style_code"))
		events, err := internalrfid.ListRTLSEvents(ctx, tx, tenant, poFilter, styleFilter)
		if err != nil {
			http.Error(w, "Cannot read RTLS telemetry", http.StatusServiceUnavailable)
			return
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"events": events})
		return
	}
	var req struct {
		GatewayID  string `json:"gateway_id"`
		ReaderMode string `json:"reader_mode"`
		EPCHex     string `json:"epc_hex"`
		ZoneCode   string `json:"zone_code"`
		RackBin    string `json:"rack_bin"`
		StationID  string `json:"station_id"`
		RSSIDBm    int    `json:"rssi_dbm"`
		BatteryMV  int    `json:"battery_mv"`
	}
	if !candidateJSONBody(w, r, 16384, &req) {
		return
	}
	epc := strings.ToUpper(strings.TrimSpace(req.EPCHex))
	if !v51EPCRE.MatchString(epc) {
		http.Error(w, "Invalid epc_hex", http.StatusBadRequest)
		return
	}
	internalrfid.RecordRTLSSighting(ctx, tx, tenant, internalrfid.RTLSSightingInput{
		GatewayID: req.GatewayID, ReaderMode: req.ReaderMode, EPCHex: epc,
		ZoneCode: req.ZoneCode, RackBin: req.RackBin, StationID: req.StationID,
		RSSIDBm: req.RSSIDBm, BatteryMV: req.BatteryMV,
	})
	_ = tx.Commit()
	docJSON(w, http.StatusCreated, map[string]any{"status": "RECORDED", "epc_hex": epc, "zone": req.ZoneCode, "rack_bin": req.RackBin})
}

func (s *EdgeServer) handleRFIDExperimentRunV51(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Development tenant or PostgreSQL unavailable", http.StatusServiceUnavailable)
		return
	}
	var req struct {
		PONumber     string `json:"po_number"`
		StyleCode    string `json:"style_code"`
		BulletinCode string `json:"bulletin_code"`
		ColorCode    string `json:"color_code"`
		RollCount    int    `json:"roll_count"`
		BundleCount  int    `json:"bundle_count"`
		CartonCount  int    `json:"carton_count"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768)).Decode(&req)
	poNum := nonEmptyOr(strings.TrimSpace(req.PONumber), "REP3")
	styleCode := nonEmptyOr(strings.TrimSpace(req.StyleCode), "GM09Y094")
	bulletinCode := nonEmptyOr(strings.TrimSpace(req.BulletinCode), "OB-"+styleCode+"-L14")
	colorCode := nonEmptyOr(strings.TrimSpace(req.ColorCode), "SOFT_SILVER")
	rollCount := clampInt(req.RollCount, 6, 20, 10)
	bundleCount := clampInt(req.BundleCount, 8, 40, 14)
	cartonCount := clampInt(req.CartonCount, 2, 12, 4)

	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()
	if err = internalrfid.EnsureV51Schema(ctx, tx); err != nil {
		http.Error(w, "Schema initialization failed", http.StatusServiceUnavailable)
		return
	}

	res := internalrfid.RunRFIDExperiment(ctx, tx, tenant, internalrfid.ExperimentInput{
		PONumber: poNum, StyleCode: styleCode, BulletinCode: bulletinCode, ColorCode: colorCode,
		RollCount: rollCount, BundleCount: bundleCount, CartonCount: cartonCount,
	})
	if err = tx.Commit(); err != nil {
		http.Error(w, "Experiment commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusOK, map[string]any{
		"status":                "COMPLETED_17_STAGES",
		"po_number":             poNum,
		"style_code":            styleCode,
		"bulletin_code":         bulletinCode,
		"supplier_sheet_rolls":  res.SupplierSheetRolls,
		"mapped_live_roll_tags": res.MappedLiveRollTags,
		"short_unmapped_rolls":  1,
		"claim_variance_rolls":  1,
		"rolls_recycled_unused": res.RollsRecycledUnused,
		"endbit_rolls_retained": res.EndbitRollsRetained,
		"bundles_cycled":        res.BundlesCycled,
		"rtls_movable_assets":   res.RTLSMovableAssets,
		"garments_sgtin96":      res.GarmentsSGTIN96,
		"cartons_dispatched":    res.CartonsDispatched,
		"sample_sgtin96_epcs":   res.SampleSGTIN96EPCs,
	})
}

func nonEmptyOr(val, fallback string) string {
	if strings.TrimSpace(val) != "" {
		return strings.TrimSpace(val)
	}
	return fallback
}

func clampInt(val, minVal, maxVal, defVal int) int {
	if val <= 0 {
		return defVal
	}
	if val < minVal {
		return minVal
	}
	if val > maxVal {
		return maxVal
	}
	return val
}
