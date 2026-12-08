package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cyberinq/agiparel/services/edge-daemon/internal/commercial"
	"github.com/cyberinq/agiparel/services/edge-daemon/pkg/costing"
)

func registerCostingP1P2AndCEOSyncRoutesV53(mux *http.ServeMux, s *EdgeServer) {
	mux.HandleFunc("/api/v1/costing/cut-tag-preview", requireCEOOrApprover(s.handleCostingCutTagPreviewV53))
	mux.HandleFunc("/api/v1/costing/carton-preview", requireCEOOrApprover(s.handleCostingCartonPreviewV53))
	mux.HandleFunc("/api/v1/costing/scenarios", requireCEOOrApprover(s.handleCostingScenariosV53))
	mux.HandleFunc("/api/v1/costing/sampling-tna", requireCEOOrApprover(s.handleCostingSamplingTNAV53))
	mux.HandleFunc("/api/v1/costing/ocr-variance", requireCEOOrApprover(s.handleCostingOCRVarianceV53))

	mux.HandleFunc("/api/v1/sync/factory-push", s.handleFactoryToCloudSyncV53)
	mux.HandleFunc("/api/v1/ceo/six-stage-board", s.handleCEOSixStageDashboardV53)
	mux.HandleFunc("/api/v1/ceo/shortfall-reason", s.handleCEOSixStageDashboardV53)
}

func (s *EdgeServer) handleCostingCutTagPreviewV53(w http.ResponseWriter, r *http.Request) {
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
		VersionID          string  `json:"version_id"`
		AllowancePct       float64 `json:"allowance_pct"`
		MinExtraPcs        int     `json:"min_extra_pcs"`
		MaxExtraPcs        int     `json:"max_extra_pcs"`
		MaxPlies           int     `json:"max_plies"`
		BundleSize         int     `json:"bundle_size"`
		CutPartsPerGarment int     `json:"cut_parts_per_garment"`
		MinEconomicCutPcs  int     `json:"min_economic_cut_pcs"`
		RFIDTagUnitCost    float64 `json:"rfid_tag_unit_cost"`
	}
	if !candidateJSONBody(w, r, 32768, &req) || strings.TrimSpace(req.VersionID) == "" {
		http.Error(w, "version_id required", http.StatusBadRequest)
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
	if _, authCode, authErr := s.authorizeV55Write(ctx, tx, r, tenant, "orders.manage", "merchandiser", "COSTING_CUTTAG_PREVIEW_V1", ""); authErr != nil {
		docJSON(w, authCode, map[string]string{"error": authErr.Error()})
		return
	}

	matrix, err := commercial.LoadOrderMatrix(ctx, tx, tenant, req.VersionID)
	if err != nil {
		http.Error(w, "Failed to load order matrix", http.StatusServiceUnavailable)
		return
	}
	rule := costing.CutPreviewRule{
		AllowancePct:       nonZeroFloat(req.AllowancePct, 0.02),
		MinExtraPcs:        nonZeroInt(req.MinExtraPcs, 1),
		MaxExtraPcs:        nonZeroInt(req.MaxExtraPcs, 15),
		MaxPlies:           nonZeroInt(req.MaxPlies, 210),
		BundleSize:         nonZeroInt(req.BundleSize, 20),
		CutPartsPerGarment: nonZeroInt(req.CutPartsPerGarment, 16),
		MinEconomicCutPcs:  nonZeroInt(req.MinEconomicCutPcs, 10),
		RFIDTagUnitCost:    req.RFIDTagUnitCost,
	}
	res, err := costing.ComputeCutAndTagPreview(matrix, rule)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	if err = commercial.SaveCutTagPreview(ctx, tx, tenant, req.VersionID, rule, res); err != nil {
		http.Error(w, "Failed to save cut/tag preview: "+err.Error(), http.StatusServiceUnavailable)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusOK, res)
}

func (s *EdgeServer) handleCostingCartonPreviewV53(w http.ResponseWriter, r *http.Request) {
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
		VersionID       string                   `json:"version_id"`
		DeclaredCartons int                      `json:"declared_cartons"`
		Plans           []costing.CartonPlanLine `json:"plans"`
	}
	if !candidateJSONBody(w, r, 131072, &req) || strings.TrimSpace(req.VersionID) == "" {
		http.Error(w, "version_id and plans required", http.StatusBadRequest)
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
	if _, authCode, authErr := s.authorizeV55Write(ctx, tx, r, tenant, "orders.manage", "merchandiser", "COSTING_CARTON_PREVIEW_V1", ""); authErr != nil {
		docJSON(w, authCode, map[string]string{"error": authErr.Error()})
		return
	}

	matrix, err := commercial.LoadOrderMatrix(ctx, tx, tenant, req.VersionID)
	if err != nil {
		http.Error(w, "Failed to load order matrix", http.StatusServiceUnavailable)
		return
	}
	res, err := costing.ComputeCartonPlanPreview(matrix, req.DeclaredCartons, req.Plans)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	if err = commercial.SaveCartonPlan(ctx, tx, tenant, req.VersionID, res); err != nil {
		http.Error(w, "Failed to save carton plan: "+err.Error(), http.StatusServiceUnavailable)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusOK, res)
}

func (s *EdgeServer) handleCostingScenariosV53(w http.ResponseWriter, r *http.Request) {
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

	if r.Method == http.MethodGet {
		sheetID := strings.TrimSpace(r.URL.Query().Get("sheet_id"))
		if !cutDraftUUID.MatchString(sheetID) {
			http.Error(w, "Valid sheet_id required", http.StatusBadRequest)
			return
		}
		out, err := commercial.ListScenarios(ctx, tx, tenant, sheetID)
		if err != nil {
			http.Error(w, "Failed to query scenarios", http.StatusServiceUnavailable)
			return
		}
		if err = tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusServiceUnavailable)
			return
		}
		docJSON(w, http.StatusOK, map[string]any{"scenarios": out})
		return
	}

	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	actor, authCode, authErr := s.authorizeV55Write(ctx, tx, r, tenant, "planning.approve", "merchandiser", "COSTING_SCENARIO_V1", "")
	if authErr != nil {
		docJSON(w, authCode, map[string]string{"error": authErr.Error()})
		return
	}
	var req struct {
		SheetID      string `json:"sheet_id"`
		VersionNo    int    `json:"version_no"`
		ScenarioSlot int    `json:"scenario_slot"`
		Name         string `json:"name"`
		Parameters   any    `json:"parameters"`
		IsQuoted     bool   `json:"is_quoted"`
		ActorID      string `json:"actor_id"`
	}
	if !candidateJSONBody(w, r, 65536, &req) {
		return
	}
	if !cutDraftUUID.MatchString(req.SheetID) {
		http.Error(w, "Valid sheet_id required", http.StatusBadRequest)
		return
	}
	if req.ScenarioSlot < 1 || req.ScenarioSlot > 3 {
		http.Error(w, "ERR_FR11_MAX_THREE_SCENARIOS_PER_SHEET", http.StatusUnprocessableEntity)
		return
	}
	id, err := commercial.UpsertScenario(ctx, tx, tenant, commercial.ScenarioUpsertInput{
		SheetID: req.SheetID, VersionNo: req.VersionNo, ScenarioSlot: req.ScenarioSlot,
		Name: req.Name, Parameters: req.Parameters, IsQuoted: req.IsQuoted,
		Actor: nonEmptyOr(req.ActorID, actor),
	})
	if err != nil {
		http.Error(w, "Failed to save scenario: "+err.Error(), http.StatusUnprocessableEntity)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusCreated, map[string]any{"scenario_id": id, "scenario_slot": req.ScenarioSlot, "is_quoted": req.IsQuoted})
}

func (s *EdgeServer) handleCostingSamplingTNAV53(w http.ResponseWriter, r *http.Request) {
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
		VersionID   string         `json:"version_id"`
		OffsetsDays map[string]int `json:"offsets_days,omitempty"`
	}
	if !candidateJSONBody(w, r, 16384, &req) || strings.TrimSpace(req.VersionID) == "" {
		http.Error(w, "version_id required", http.StatusBadRequest)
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
	if _, authCode, authErr := s.authorizeV55Write(ctx, tx, r, tenant, "planning.approve", "merchandiser", "COSTING_SAMPLING_TNA_V1", ""); authErr != nil {
		docJSON(w, authCode, map[string]string{"error": authErr.Error()})
		return
	}

	ordDate, cutDate, err := commercial.LoadSamplingTNADates(ctx, tx, tenant, req.VersionID)
	if errors.Is(err, commercial.ErrNotFound) {
		http.Error(w, "Run planning preview before generating sampling TNA", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "Failed to load TNA dates", http.StatusServiceUnavailable)
		return
	}

	tna := costing.ComputeSamplingTNA(ordDate, cutDate, time.Now().UTC(), req.OffsetsDays)
	if err = commercial.SaveSamplingTNA(ctx, tx, tenant, req.VersionID, ordDate, cutDate, tna); err != nil {
		http.Error(w, "Failed to store sampling TNA: "+err.Error(), http.StatusServiceUnavailable)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusOK, tna)
}

func (s *EdgeServer) handleCostingOCRVarianceV53(w http.ResponseWriter, r *http.Request) {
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

	if r.Method == http.MethodGet {
		items, err := commercial.ListOCRVariances(ctx, tx, tenant)
		if err != nil {
			http.Error(w, "Failed to query OCR variances", http.StatusServiceUnavailable)
			return
		}
		if err = tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusServiceUnavailable)
			return
		}
		docJSON(w, http.StatusOK, map[string]any{"ocr_variances": items})
		return
	}

	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if _, authCode, authErr := s.authorizeV55Write(ctx, tx, r, tenant, "orders.manage", "merchandiser", "COSTING_OCR_VARIANCE_V1", ""); authErr != nil {
		docJSON(w, authCode, map[string]string{"error": authErr.Error()})
		return
	}
	var req struct {
		POID                string  `json:"po_id"`
		ActualShippedQty    int     `json:"actual_shipped_qty"`
		ActualAvgSAM        float64 `json:"actual_avg_sam"`
		ActualCMTotal       float64 `json:"actual_cm_total"`
		ActualMaterialTotal float64 `json:"actual_material_total"`
		ActualExFactory     string  `json:"actual_ex_factory"`
	}
	if !candidateJSONBody(w, r, 32768, &req) {
		return
	}
	actExf, err := time.Parse("2006-01-02", req.ActualExFactory)
	if err != nil {
		http.Error(w, "Invalid actual_ex_factory ISO date", http.StatusBadRequest)
		return
	}

	base, err := commercial.LoadOCRBaseline(ctx, tx, tenant, req.POID)
	if errors.Is(err, commercial.ErrNotFound) {
		http.Error(w, "Confirmed PlanningBaseline not found for PO", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "Failed to load PlanningBaseline", http.StatusServiceUnavailable)
		return
	}

	v, err := costing.ComputeOCRCostedVsActual(costing.OCRActualInput{
		POID: req.POID, CostedQty: base.CostedQty, ActualShippedQty: req.ActualShippedQty,
		CostedSAM: base.CostedSAM, ActualAvgSAM: req.ActualAvgSAM,
		CostedCMTotal: base.CostedCMPc * float64(base.CostedQty), ActualCMTotal: req.ActualCMTotal,
		CostedMaterialTotal: base.CostedMatPc * float64(base.CostedQty), ActualMaterialTotal: req.ActualMaterialTotal,
		QuotedExFactory: base.QuotedShip.AddDate(0, 0, -2), ActualExFactory: actExf,
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	if err = commercial.UpsertOCRActual(ctx, tx, tenant, req.POID, base.BaselineID, v); err != nil {
		http.Error(w, "Failed to record OCR variance: "+err.Error(), http.StatusServiceUnavailable)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusOK, v)
}

func (s *EdgeServer) handleFactoryToCloudSyncV53(w http.ResponseWriter, r *http.Request) {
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
		FactoryID   string `json:"factory_id"`
		FactoryName string `json:"factory_name"`
		Events      []struct {
			EventID     string `json:"event_id"`
			StreamName  string `json:"stream_name"`
			AggregateID string `json:"aggregate_id"`
			Payload     any    `json:"payload"`
			OccurredAt  string `json:"occurred_at"`
		} `json:"events"`
	}
	if !candidateJSONBody(w, r, 524288, &req) || strings.TrimSpace(req.FactoryID) == "" {
		http.Error(w, "factory_id required", http.StatusBadRequest)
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
	if _, authCode, authErr := s.authorizeV55Write(ctx, tx, r, tenant, "factory.manage", "edge_sync_agent", "FACTORY_CLOUD_SYNC_V1", req.FactoryID); authErr != nil {
		docJSON(w, authCode, map[string]string{"error": authErr.Error()})
		return
	}

	accepted := 0
	duplicates := 0
	for i, ev := range req.Events {
		if !cutDraftUUID.MatchString(strings.TrimSpace(ev.EventID)) {
			http.Error(w, "Invalid event_id UUID at index "+strconv.Itoa(i), http.StatusBadRequest)
			return
		}
		occ, err := time.Parse(time.RFC3339, ev.OccurredAt)
		if err != nil {
			occ = time.Now().UTC()
		}
		bPay, err := json.Marshal(ev.Payload)
		if err != nil {
			http.Error(w, "Invalid event payload JSON", http.StatusBadRequest)
			return
		}
		inserted, err := commercial.RecordFactorySyncEvent(ctx, tx, tenant, req.FactoryID, ev.EventID, ev.StreamName, ev.AggregateID, string(bPay), occ)
		if err != nil {
			http.Error(w, "Failed to persist sync event: "+err.Error(), http.StatusServiceUnavailable)
			return
		}
		if inserted {
			accepted++
		} else {
			duplicates++
		}
	}

	if err = commercial.UpsertFactorySyncStatus(ctx, tx, tenant, req.FactoryID, req.FactoryName, accepted); err != nil {
		http.Error(w, "Failed to update factory sync status: "+err.Error(), http.StatusServiceUnavailable)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusOK, map[string]any{
		"factory_id":         req.FactoryID,
		"accepted_events":    accepted,
		"deduplicated_count": duplicates,
		"sync_cadence_min":   10,
		"synced_at":          time.Now().UTC().Format(time.RFC3339),
	})
}

func (s *EdgeServer) handleCEOSixStageDashboardV53(w http.ResponseWriter, r *http.Request) {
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

	if r.Method == http.MethodPost {
		actor, authCode, authErr := s.authorizeV55Write(ctx, tx, r, tenant, "planning.approve", "factory_planner", "CEO_STAGE_PLAN_V1", "")
		if authErr != nil {
			docJSON(w, authCode, map[string]string{"error": authErr.Error()})
			return
		}
		var req struct {
			FactoryID           string `json:"factory_id"`
			FactoryName         string `json:"factory_name"`
			POID                string `json:"po_id"`
			BuyerID             string `json:"buyer_id"`
			StyleID             string `json:"style_id"`
			PlanDate            string `json:"plan_date"`
			Stage               string `json:"stage"`
			PlannedQty          *int   `json:"planned_qty"`
			ActualQty           *int   `json:"actual_qty"`
			ShortfallReasonCode string `json:"shortfall_reason_code"`
			ShortfallNote       string `json:"shortfall_note"`
			RecordedBy          string `json:"recorded_by"`
		}
		if !candidateJSONBody(w, r, 32768, &req) {
			return
		}
		if req.PlannedQty == nil && req.ActualQty == nil {
			if strings.TrimSpace(req.ShortfallReasonCode) == "" {
				http.Error(w, "ERR_CEO_BOARD_SHORTFALL_REASON_REQUIRED", http.StatusUnprocessableEntity)
				return
			}
			n, uErr := commercial.UpdateStageShortfallReason(ctx, tx, tenant, req.FactoryID, req.POID, req.PlanDate,
				strings.ToUpper(req.Stage), strings.ToUpper(req.ShortfallReasonCode), req.ShortfallNote, nonEmptyOr(req.RecordedBy, actor))
			if uErr != nil {
				http.Error(w, "Failed to update shortfall reason: "+uErr.Error(), http.StatusUnprocessableEntity)
				return
			}
			if n == 0 {
				http.Error(w, "Stage plan row not found", http.StatusNotFound)
				return
			}
			if err = tx.Commit(); err != nil {
				http.Error(w, "Commit failed", http.StatusServiceUnavailable)
				return
			}
			docJSON(w, http.StatusOK, map[string]any{"status": "RECORDED"})
			return
		}
		plannedQty, actualQty := 0, 0
		if req.PlannedQty != nil {
			plannedQty = *req.PlannedQty
		}
		if req.ActualQty != nil {
			actualQty = *req.ActualQty
		}
		if actualQty < plannedQty && strings.TrimSpace(req.ShortfallReasonCode) == "" {
			http.Error(w, "ERR_CEO_BOARD_SHORTFALL_REASON_REQUIRED_WHEN_ACTUAL_BELOW_PLAN", http.StatusUnprocessableEntity)
			return
		}
		if err = commercial.UpsertStageDailyPlan(ctx, tx, tenant, commercial.StageDailyPlanInput{
			FactoryID: req.FactoryID, FactoryName: req.FactoryName, POID: req.POID, BuyerID: req.BuyerID,
			StyleID: req.StyleID, PlanDate: req.PlanDate, Stage: strings.ToUpper(req.Stage),
			PlannedQty: plannedQty, ActualQty: actualQty, ShortfallReasonCode: strings.ToUpper(req.ShortfallReasonCode),
			ShortfallNote: req.ShortfallNote, RecordedBy: nonEmptyOr(req.RecordedBy, actor),
		}); err != nil {
			http.Error(w, "Failed to upsert 6-stage plan/actual row: "+err.Error(), http.StatusUnprocessableEntity)
			return
		}
		if err = tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusServiceUnavailable)
			return
		}
		docJSON(w, http.StatusOK, map[string]any{"status": "RECORDED"})
		return
	}

	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	freshness, stages, err := commercial.LoadCEOSixStageBoard(ctx, tx, tenant)
	if err != nil {
		http.Error(w, "Failed to query CEO 6-stage board", http.StatusServiceUnavailable)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusOK, map[string]any{
		"sync_interval_minutes": 10,
		"factory_freshness":     freshness,
		"six_stage_board":       stages,
	})
}
