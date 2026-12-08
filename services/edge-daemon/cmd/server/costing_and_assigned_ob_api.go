package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/cyberinq/agiparel/services/edge-daemon/internal/commercial"
	"github.com/cyberinq/agiparel/services/edge-daemon/pkg/costing"
)

func registerCostingAndShopfloorRoutesV52(mux *http.ServeMux, s *EdgeServer) {
	mux.HandleFunc("/api/v1/costing/rates", requireCEOOrApprover(s.handleCostingRatesV52))
	mux.HandleFunc("/api/v1/costing/sheets", requireCEOOrApprover(s.handleCostingSheetsV52))
	mux.HandleFunc("/api/v1/costing/preview", requireCEOOrApprover(s.handleCostingPreviewV52))
	mux.HandleFunc("/api/v1/costing/replan", requireCEOOrApprover(s.handleCostingReplanV52))
	mux.HandleFunc("/api/v1/costing/submit", requireCEOOrApprover(s.handleCostingSubmitV52))
	mux.HandleFunc("/api/v1/costing/decide", requireCEOOrApprover(s.handleCostingDecideV52))
	mux.HandleFunc("/api/v1/costing/confirm", requireCEOOrApprover(s.handleCostingConfirmV52))

	mux.HandleFunc("/api/v1/planning/assigned-ob", s.handleAssignedOBV52)
	mux.HandleFunc("/api/v1/planning/assigned-ob/piece-scanout", s.handleAssignedOBPieceScanoutV52)

	mux.HandleFunc("/api/v1/shopfloor/checker-pass", s.handleCheckerStagePassV52)
	mux.HandleFunc("/api/v1/shopfloor/stoppages", s.handleWorkstationStoppageV52)
	mux.HandleFunc("/api/v1/shopfloor/skill-matrix", s.handleOperatorSkillMatrixV52)
	mux.HandleFunc("/api/v1/jobwork/challans", s.handleOutsideProcessChallanV52)
	mux.HandleFunc("/api/v1/stores/reusable-roll-tag", s.handleReusableRollTagIntervalV52)
}

func (s *EdgeServer) appendCostingAudit(ctx context.Context, tx *sql.Tx, tenant, entity, entityID, actor, role, action string, beforeObj, afterObj any, reason string) error {
	return commercial.AppendAudit(ctx, tx, tenant, entity, entityID, actor, role, action, beforeObj, afterObj, reason)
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
			detail, err := commercial.LoadSheet(ctx, tx, tenant, sheetID)
			if errors.Is(err, commercial.ErrNotFound) {
				http.Error(w, "Costing sheet not found", http.StatusNotFound)
				return
			}
			if err != nil {
				http.Error(w, "Failed to load costing sheet", http.StatusServiceUnavailable)
				return
			}
			if err = tx.Commit(); err != nil {
				http.Error(w, "Commit failed", http.StatusServiceUnavailable)
				return
			}
			docJSON(w, http.StatusOK, detail)
			return
		}
		items, err := commercial.ListRegister(ctx, tx, tenant)
		if err != nil {
			http.Error(w, "Failed to query costing register", http.StatusServiceUnavailable)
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

	openUPCs, err := commercial.LoadOpenUPCs(ctx, tx, tenant, req.BuyerID)
	if err != nil {
		http.Error(w, "Failed to query open UPCs", http.StatusServiceUnavailable)
		return
	}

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

	cpm, cpmPeriod, err := commercial.LoadActiveCPM(ctx, tx, tenant, req.UnitID)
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

	saved, err := commercial.PersistDraft(ctx, tx, tenant, commercial.DraftPersistInput{
		UnitID:                    req.UnitID,
		BuyerID:                   req.BuyerID,
		StyleID:                   req.StyleID,
		PORef:                     req.PORef,
		Currency:                  req.Currency,
		OrderDate:                 ordDate,
		RequestedShipDate:         shipDate,
		TentativeConfirmationDate: tentDate,
		QuoteValidUntil:           validDate,
		Actor:                     actor,
		Lines:                     req.Lines,
		ComputedBOM:               computedBOM,
		CostLines:                 req.CostLines,
		OBID:                      req.OBID,
		OBVersion:                 req.OBVersion,
		TotalSAM:                  totalSAM,
		CPM:                       cpm,
		CPMPeriod:                 cpmPeriod,
		PriceSummary:              priceSummary,
		FXRateRef:                 req.FXRateRef,
	})
	if err != nil {
		if errors.Is(err, commercial.ErrMatrixLineConflict) || strings.Contains(err.Error(), "save BOM line") || strings.Contains(err.Error(), "pin OB version") {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		http.Error(w, "Failed to save costing draft: "+err.Error(), http.StatusServiceUnavailable)
		return
	}

	if err = s.appendCostingAudit(ctx, tx, tenant, "COSTING_VERSION", saved.VersionID, actor, "MERCHANDISER", "SAVE_DRAFT", nil, priceSummary, "Saved costing draft"); err != nil {
		http.Error(w, "Failed to write audit log", http.StatusServiceUnavailable)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusCreated, map[string]any{
		"sheet_id":      saved.SheetID,
		"version_id":    saved.VersionID,
		"version_no":    saved.VersionNo,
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

	pCtx, err := commercial.LoadPreviewContext(ctx, tx, tenant, req.VersionID, req.OBOperations, req.OwnedMachinesByType)
	if errors.Is(err, commercial.ErrNotFound) {
		http.Error(w, "Costing version or price summary not found", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "Failed to load preview context", http.StatusServiceUnavailable)
		return
	}

	poolOps := req.PoolOperatorsByGrade
	if len(pCtx.PoolOperators) > 0 {
		poolOps = pCtx.PoolOperators
	}
	dailyAvail := req.DailyAvailableMinutes
	if pCtx.DailyAvailableMinutes > 0 {
		dailyAvail = pCtx.DailyAvailableMinutes
	}
	dailyCommitted := req.DailyCommittedMinutes
	if pCtx.DailyCommittedMinutes > dailyCommitted {
		dailyCommitted = pCtx.DailyCommittedMinutes
	}
	prevIn := costing.PreviewInput{
		OrderDate:                pCtx.OrderDate,
		RequestedShipDate:        pCtx.ShipDate,
		TransitHandoverDays:      2,
		AuditLoadBufferDays:      2,
		FinishingLagDays:         1,
		MaterialBufferDays:       3,
		AmberSlackThresholdDays:  7,
		MinutesPerOperatorPerDay: nonZeroInt(req.MinutesPerOperatorPerDay, 480),
		PeakTargetPcsPerDay:      nonZeroInt(req.PeakTargetPcsPerDay, 1000),
		MachineSparePct:          0.05,
		OrderQty:                 pCtx.TotalQty,
		BOMLines:                 pCtx.BOMLines,
		OBOperations:             req.OBOperations,
		OwnedMachinesByType:      pCtx.OwnedMachines,
		BlockedMachinesByType:    pCtx.BlockedMachines,
		PoolOperatorsByGrade:     poolOps,
		BlockedOperatorsByGrade:  pCtx.BlockedOps,
		DailyRampPcs:             req.DailyRampPcs,
		DailyAvailableMinutes:    dailyAvail,
		DailyCommittedMinutes:    dailyCommitted,
		DailyHeldMinutes:         pCtx.HeldMinutes,
	}
	prevRes, err := costing.RunPlanningPreview(prevIn)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}

	runID, err := commercial.SavePreviewRun(ctx, tx, tenant, pCtx.SheetID, req.VersionID, prevIn, prevRes)
	if err != nil {
		http.Error(w, "Failed to persist preview run: "+err.Error(), http.StatusServiceUnavailable)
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

	id, err := commercial.InsertReplan(ctx, tx, tenant, req.SheetID, req.TriggerKind, req.Participants, req.Changes, req.Reason)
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

	subCtx, err := commercial.LoadSubmitContext(ctx, tx, tenant, req.VersionID)
	if errors.Is(err, commercial.ErrNotFound) {
		http.Error(w, "ERR_V7_PREVIEW_OR_OB_PIN_MISSING", http.StatusUnprocessableEntity)
		return
	}
	if err != nil {
		http.Error(w, "Failed to load submission context", http.StatusServiceUnavailable)
		return
	}

	if err := costing.ValidateSubmitAndConfirmGate(subCtx.IsStale, subCtx.OBState, costing.Verdict(subCtx.Verdict), subCtx.ReplanReason != "", subCtx.ReplanReason); err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}

	if err = commercial.FreezeAndSubmit(ctx, tx, tenant, subCtx.SheetID, req.VersionID); err != nil {
		http.Error(w, "Failed to freeze and submit version", http.StatusServiceUnavailable)
		return
	}
	if err = s.appendCostingAudit(ctx, tx, tenant, "COSTING_VERSION", req.VersionID, req.ActorID, "MERCHANDISER", "SUBMIT_FOR_APPROVAL", nil, map[string]any{"verdict": subCtx.Verdict}, "Submitted with fresh preview"); err != nil {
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
	if editorUser := strings.TrimSpace(os.Getenv("AGIPAREL_EDITOR_USER")); editorUser != "" && strings.EqualFold(resolveOperatorID(r, ""), editorUser) {
		http.Error(w, "ERR_ROLE_APPROVAL_FORBIDDEN: editor account cannot approve; approver (dev) review required", http.StatusForbidden)
		return
	}
	approver, authCode, authErr := s.authorizeV55Write(ctx, tx, r, tenant, "orders.manage", "factory_head", "COSTING_DECIDE_V1", req.ApproverID)
	if authErr != nil {
		docJSON(w, authCode, map[string]string{"error": authErr.Error()})
		return
	}
	req.ApproverID = approver

	newState, err := commercial.RecordDecision(ctx, tx, tenant, req.VersionID, req.ApproverID, decision, req.Reason, req.Device)
	if errors.Is(err, commercial.ErrNotFound) {
		http.Error(w, "Submitted costing version not found", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "Failed to record approval decision", http.StatusServiceUnavailable)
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

	confirmed, err := commercial.ConfirmVersion(ctx, tx, tenant, req.VersionID)
	if errors.Is(err, commercial.ErrNotFound) {
		http.Error(w, "Quoted costing version not found", http.StatusNotFound)
		return
	}
	if errors.Is(err, commercial.ErrPreviewStale) {
		http.Error(w, commercial.ErrPreviewStale.Error(), http.StatusConflict)
		return
	}
	if err != nil {
		http.Error(w, "Failed to confirm costing sheet: "+err.Error(), http.StatusConflict)
		return
	}
	if err = s.appendCostingAudit(ctx, tx, tenant, "PLANNING_BASELINE", confirmed.BaselineID, req.ActorID, "MERCHANDISER", "CONFIRM_ORDER_HANDOFF", nil, json.RawMessage(confirmed.Payload), "Confirmed order and froze baseline"); err != nil {
		http.Error(w, "Failed to write confirmation audit event", http.StatusServiceUnavailable)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusOK, map[string]any{"baseline_id": confirmed.BaselineID, "po_id": confirmed.PORef, "state": "CONFIRMED"})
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
		out, err := commercial.ListAssignedOB(ctx, tx, tenant, poID)
		if err != nil {
			http.Error(w, "Failed to query assigned OB", http.StatusServiceUnavailable)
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

	ops := make([]commercial.AssignedOBOpInput, 0, len(req.Operations))
	for _, op := range req.Operations {
		if !validCanonicalID(op.OperatorID) || !validCanonicalID(op.MachineID) {
			http.Error(w, "ERR_INVALID_OPERATOR_OR_MACHINE_ID", http.StatusUnprocessableEntity)
			return
		}
		ops = append(ops, commercial.AssignedOBOpInput{
			OperationID: op.OperationID, OperationSeq: op.OperationSeq, SAM: op.SAM, TargetQty: op.TargetQty,
			OperatorID: op.OperatorID, OperatorName: op.OperatorName, MachineID: op.MachineID,
			MachineNo: op.MachineNo, MachineName: op.MachineName, BlockFrom: op.BlockFrom, BlockTo: op.BlockTo,
		})
	}
	nextPlanVer, err := commercial.PublishAssignedOB(ctx, tx, tenant, commercial.PublishAssignedOBInput{
		UnitID: req.UnitID, POID: req.POID, OBID: req.OBID, OBVersion: req.OBVersion,
		ChangedBy: req.ChangedBy, ChangerRole: role, ChangeReason: req.ChangeReason, Operations: ops,
	})
	if err != nil {
		http.Error(w, "Failed to save assigned OB operation: "+err.Error(), http.StatusUnprocessableEntity)
		return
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

	status, comp, tgt, err := commercial.RecordAssignedOBScanout(ctx, tx, tenant, req.POID, req.OperationID, req.PiecesDelta)
	if errors.Is(err, commercial.ErrNotFound) {
		http.Error(w, "Active OB assignment not found", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "Failed to record piece scanout", http.StatusServiceUnavailable)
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

	id, err := commercial.LogWorkstationStoppage(ctx, tx, tenant, req.PlantID, req.LineID, req.StationID, req.OperatorID, req.OperationID, req.Category)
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

	matrix, err := commercial.LoadOperatorSkillMatrix(ctx, tx, tenant)
	if err != nil {
		http.Error(w, "Failed to query skill matrix", http.StatusServiceUnavailable)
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

	id, err := commercial.CreateOutsideProcessChallan(ctx, tx, tenant, commercial.ChallanInput{
		PlantID: req.PlantID, LotNumber: req.LotNumber, Barcode: barcode, VendorID: req.VendorID,
		ProcessCode: req.ProcessCode, POID: req.POID, StyleID: req.StyleID, ColorCode: req.ColorCode,
		SentQty: req.SentQty, TagsSent: req.TagsSent, SLAHours: req.SLAHours,
	})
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
		if err = commercial.ReleaseRollTag(ctx, tx, tenant, epc, req.ReleaseReason); err != nil {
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

	id, err := commercial.MapRollTag(ctx, tx, tenant, req.PlantID, epc, req.TagType, req.TargetType, req.TargetID, req.ActorID)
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
		items, err := commercial.ListRates(ctx, tx, tenant)
		if err != nil {
			http.Error(w, "Failed to query cost rates", http.StatusServiceUnavailable)
			return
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
	cpm, err := commercial.UpsertRate(ctx, tx, tenant, commercial.CostRate{
		UnitID:               unitID,
		PeriodLabel:          period,
		TotalFactoryExpense:  req.TotalFactoryExpense,
		TotalPaidWorkMinutes: req.TotalPaidWorkMinutes,
		BaseCurrency:         curr,
		DefaultOverheadPct:   req.DefaultOverheadPct,
		MinMarginFloorPct:    floor,
	}, actor)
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
