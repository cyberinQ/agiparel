// Author: Sunil Jain, 2026-11-11 — Native SOP-2 cutting planning API and conservative source-backed gates.
// Preview operations cannot mint physical cutting, NFC, inventory or sewing release authority.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/cyberinq/agiparel/services/edge-daemon/internal/cutting"
	"github.com/cyberinq/agiparel/services/edge-daemon/internal/web"
	"github.com/cyberinq/agiparel/services/edge-daemon/pkg/cutting/sop2"
)

const sop2Advisory = "ADVISORY_ONLY_NO_PHYSICAL_OR_SIGNED_AUTHORITY"

func registerCuttingSOP2Routes(mux *http.ServeMux, s *EdgeServer) {
	mux.HandleFunc("/cutting/demo", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			http.Error(w, "GET required", http.StatusMethodNotAllowed)
			return
		}
		if os.Getenv("ENV") != "development" || os.Getenv("AGIPAREL_BIND_HOST") != "127.0.0.1" {
			http.NotFound(w, r)
			return
		}
		data, err := web.GetCutterDemoHTML()
		if err != nil {
			http.Error(w, "Cutter training page unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; connect-src 'self'; img-src 'self' data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		_, _ = w.Write(data)
	})
	mux.HandleFunc("/cutting/sop2", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "GET required", http.StatusMethodNotAllowed)
			return
		}
		data, err := web.GetCuttingSOP2HTML()
		if err != nil {
			http.Error(w, "SOP-2 view unavailable", 503)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(data)
	})
	mux.HandleFunc("/api/v1/cutting/sop2/solve", s.handleSOP2Solve)
	mux.HandleFunc("/api/v1/cutting/sop2/solve-pcs", s.handleSOP2SolvePcs)
	mux.HandleFunc("/api/v1/cutting/sop2/allocate-rolls", s.handleSOP2Rolls)
	mux.HandleFunc("/api/v1/cutting/sop2/allocate-rolls/commit", s.handleSOP2CommitRollAllocations)
	mux.HandleFunc("/api/v1/cutting/sop2/schedule", s.handleSOP2Schedule)
	mux.HandleFunc("/api/v1/cutting/sop2/family-audit", s.handleSOP2Family)
	mux.HandleFunc("/api/v1/cutting/sop2/reconcile", s.handleSOP2Reconcile)
	mux.HandleFunc("/api/v1/cutting/sop2/targets", s.handleSOP2Targets)
	mux.HandleFunc("/api/v1/cutting/sop2/control-tower", s.handleSOP2ControlTower)
	mux.HandleFunc("/api/v1/cutting/sop2/inspections", s.handleSOP2Inspections)
	mux.HandleFunc("/api/v1/cutting/sop2/roll-overrides", s.handleSOP2RollOverride)
	mux.HandleFunc("/api/v1/cutting/sop2/style-settings", s.handleSOP2StyleSettings)
	mux.HandleFunc("/api/v1/cutting/sop2/cut-plans", s.handleSOP2CutPlans)
	mux.HandleFunc("/api/v1/cutting/sop2/schedules", s.handleSOP2PersistSchedule)
	mux.HandleFunc("/api/v1/cutting/sop2/nfc-pool", s.handleSOP2NFCPool)
	mux.HandleFunc("/api/v1/cutting/sop2/nfc-handovers", s.handleSOP2NFCHandovers)
	mux.HandleFunc("/api/v1/cutting/sop2/marriages/confirm", s.handleSOP2ConfirmMarriages)
	mux.HandleFunc("/api/v1/cutting/sop2/sewing-join", s.handleSOP2SewingJoin)
	mux.HandleFunc("/api/v1/cutting/sop2/bundle-issues", s.handleSOP2BundleIssues)
	mux.HandleFunc("/api/v1/cutting/sop2/line-stock", s.handleSOP2LineStock)
	mux.HandleFunc("/api/v1/cutting/sop2/recuts", s.handleSOP2Recuts)
	mux.HandleFunc("/api/v1/cutting/sop2/reconciliations", s.handleSOP2PersistReconcile)
	mux.HandleFunc("/api/v1/cutting/sop2/change-requests", s.handleSOP2ChangeRequests)
	mux.HandleFunc("/api/v1/cutting/sop2/sewing-plan-changed", s.handleSOP2SewingPlanChanged)
}

func sop2Decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "POST required", 405)
		return false
	}
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		http.Error(w, "JSON required", 415)
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if decoder.Decode(v) != nil {
		docJSON(w, 400, map[string]string{"error": "INVALID_SOP2_JSON"})
		return false
	}
	var rest any
	if decoder.Decode(&rest) != io.EOF {
		docJSON(w, 400, map[string]string{"error": "JSON_MUST_CONTAIN_ONE_OBJECT"})
		return false
	}
	return true
}

func sop2Ready(s *EdgeServer, w http.ResponseWriter) (string, bool) {
	tenant, err := intakeTenant()
	if err != nil && v55SignedActorRequired() {
		cand := strings.TrimSpace(os.Getenv("AGIPAREL_OPERATOR_TENANT"))
		if checkCode("AGIPAREL_OPERATOR_TENANT", cand, 64) == nil {
			tenant, err = cand, nil
		}
	}
	if err != nil || s.db == nil {
		docJSON(w, 503, map[string]string{"error": "SOP2_REQUIRES_DEVELOPMENT_TENANT_AND_DATABASE"})
		return "", false
	}
	return tenant, true
}

func sop2WriteEnabled(w http.ResponseWriter) bool {
	if os.Getenv("AGIPAREL_CUT_SOP2_WRITES_ENABLED") != "true" {
		docJSON(w, 403, map[string]string{"error": "SOP2_WRITES_DISABLED_PENDING_PRODUCTION_IDENTITY"})
		return false
	}
	if os.Getenv("ENV") != "development" && !v55SignedActorRequired() {
		docJSON(w, 403, map[string]string{"error": "SOP2_WRITES_DISABLED_PENDING_PRODUCTION_IDENTITY"})
		return false
	}
	return true
}

func (s *EdgeServer) handleSOP2Solve(w http.ResponseWriter, r *http.Request) {
	var input sop2.TargetRequest
	if !sop2Decode(w, r, &input) {
		return
	}
	out, err := sop2.SolveTargets(input)
	if err != nil {
		docJSON(w, 422, map[string]string{"error": err.Error()})
		return
	}
	docJSON(w, 200, map[string]any{"result": out, "authority": sop2Advisory, "warning": "Unverified marker templates, rolls and cutter capacities require independent admission before freezing or execution"})
}

func (s *EdgeServer) handleSOP2SolvePcs(w http.ResponseWriter, r *http.Request) {
	var input sop2.TargetPieceRequest
	if !sop2Decode(w, r, &input) {
		return
	}
	out, err := sop2.SolveTargetsPcs(input)
	if err != nil {
		docJSON(w, 422, map[string]string{"error": err.Error()})
		return
	}
	docJSON(w, 200, map[string]any{"result": out, "authority": sop2Advisory})
}

func (s *EdgeServer) handleSOP2Rolls(w http.ResponseWriter, r *http.Request) {
	var input sop2.RollAllocationRequest
	if !sop2Decode(w, r, &input) {
		return
	}
	out, err := sop2.AllocateRolls(input)
	if err != nil {
		docJSON(w, 422, map[string]string{"error": err.Error()})
		return
	}
	docJSON(w, 200, map[string]any{"result": out, "authority": sop2Advisory})
}

func (s *EdgeServer) handleSOP2Schedule(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Needs    []sop2.SewingNeed  `json:"needs"`
		Capacity []sop2.CapacityDay `json:"capacity"`
	}
	if !sop2Decode(w, r, &input) {
		return
	}
	out, err := sop2.SuggestDailyCut(input.Needs, input.Capacity)
	if err != nil {
		docJSON(w, 422, map[string]string{"error": err.Error()})
		return
	}
	docJSON(w, 200, map[string]any{"result": out, "authority": sop2Advisory, "warning": "Caller-supplied sewing frozen flags are not authenticated; this is NOT a frozen production daily cut plan"})
}

func (s *EdgeServer) handleSOP2Family(w http.ResponseWriter, r *http.Request) {
	var input struct {
		SubBundles []sop2.SubBundle    `json:"sub_bundles"`
		Marriage   []sop2.MarriagePair `json:"marriage"`
		Scanned    []string            `json:"scanned"`
	}
	if !sop2Decode(w, r, &input) {
		return
	}
	out, err := sop2.VerifyFamily(input.SubBundles, input.Marriage, input.Scanned)
	if err != nil {
		docJSON(w, 422, map[string]string{"error": err.Error()})
		return
	}
	docJSON(w, 200, map[string]any{"result": out, "authority": sop2Advisory, "warning": "Scans in this endpoint are simulations; only the signed EPC release workflow can issue to sewing"})
}

func (s *EdgeServer) handleSOP2Reconcile(w http.ResponseWriter, r *http.Request) {
	var input sop2.FabricBalance
	if !sop2Decode(w, r, &input) {
		return
	}
	out, err := sop2.ReconcileFabric(input)
	if err != nil {
		docJSON(w, 422, map[string]string{"error": err.Error()})
		return
	}
	docJSON(w, 200, map[string]any{"result": out, "authority": sop2Advisory, "warning": "Caller inputs not reconciled against signed warehouse issues"})
}

type sop2TargetLine struct {
	Color       string `json:"color_code"`
	Size        string `json:"size_code"`
	MinExtraPcs int64  `json:"min_extra_pcs"`
	MaxExtraPcs int64  `json:"max_extra_pcs"`
	MinExtraBP  int64  `json:"min_extra_bp,omitempty"`
	MaxExtraBP  int64  `json:"max_extra_bp,omitempty"`
	Target      int64  `json:"target"`
}

type sop2FreezeRequest struct {
	IntakeID      string           `json:"intake_id"`
	RequestKey    string           `json:"request_key"`
	POMinExtraPcs int64            `json:"po_min_extra_pcs"`
	POMaxExtraPcs int64            `json:"po_max_extra_pcs"`
	POMinExtraBP  int64            `json:"po_min_extra_bp,omitempty"`
	POMaxExtraBP  int64            `json:"po_max_extra_bp,omitempty"`
	GroupByShade  bool             `json:"group_by_shade"`
	ColourOrder   []string         `json:"colour_order"`
	Lines         []sop2TargetLine `json:"lines"`
	Reason        string           `json:"reason"`
	ActorNote     string           `json:"actor_note"`
}

func sop2Hash(v any) string {
	b, _ := json.Marshal(v)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func (s *EdgeServer) handleSOP2Targets(w http.ResponseWriter, r *http.Request) {
	tenant, ok := sop2Ready(s, w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	switch r.Method {
	case http.MethodGet:
		id := r.URL.Query().Get("intake_id")
		if !passportID.MatchString(id) {
			docJSON(w, 400, map[string]string{"error": "INVALID_INTAKE_ID"})
			return
		}
		result, err := s.loadSOP2Board(ctx, tenant, id)
		if err != nil {
			http.Error(w, "SOP2 target register unavailable; apply migrations 0005-0010", 503)
			return
		}
		docJSON(w, 200, result)
	case http.MethodPost:
		if !sop2WriteEnabled(w) {
			return
		}
		var input sop2FreezeRequest
		if !sop2Decode(w, r, &input) {
			return
		}
		result, status, err := s.saveSOP2Targets(ctx, tenant, input)
		if err != nil {
			docJSON(w, status, map[string]string{"error": err.Error()})
			return
		}
		docJSON(w, status, map[string]any{"target": result, "authority": "DEVELOPMENT_FROZEN_POLICY_SNAPSHOT_NOT_PRODUCTION_APPROVAL"})
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "Method not allowed", 405)
	}
}

func (s *EdgeServer) saveSOP2Targets(ctx context.Context, tenant string, v sop2FreezeRequest) (map[string]any, int, error) {
	if !passportID.MatchString(v.IntakeID) || !storesRequestKey.MatchString(v.RequestKey) || len(v.Lines) == 0 || len(v.Lines) > 500 || len(strings.TrimSpace(v.Reason)) < 12 || len(v.Reason) > 1000 || len(strings.TrimSpace(v.ActorNote)) < 3 || len(v.ActorNote) > 128 {
		return nil, 400, errors.New("SOP2_TARGET_REQUEST_INVALID")
	}
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		return nil, 503, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1),hashtext($2))`, tenant, "CUT08A:"+v.IntakeID); err != nil {
		return nil, 503, err
	}
	h := sop2Hash(v)
	replayID, oldHash, found, err := cutting.FindTargetReplay(ctx, tx, tenant, v.RequestKey)
	if err != nil {
		return nil, 503, err
	}
	if found {
		if oldHash != h {
			return nil, 409, errors.New("REQUEST_KEY_REUSED_DIFFERENT_PAYLOAD")
		}
		if err = tx.Commit(); err != nil {
			return nil, 503, err
		}
		return map[string]any{"id": replayID, "version": 1, "replayed": true}, 200, nil
	}
	versions, err := cutting.CountTargetVersions(ctx, tx, tenant, v.IntakeID)
	if err != nil {
		return nil, 503, err
	}
	if versions > 0 {
		return nil, 409, errors.New("FROZEN_TARGET_CHANGE_REQUIRES_STAKEHOLDER_APPROVALS")
	}
	sourceHash, status, ordered, err := cutting.LoadOrderForTargets(ctx, tx, tenant, v.IntakeID)
	if errors.Is(err, cutting.ErrNotFound) {
		return nil, 404, errors.New("BUYER_ORDER_NOT_FOUND")
	}
	if err != nil {
		return nil, 503, err
	}
	if status != "PROPOSED" {
		return nil, 409, errors.New("BUYER_ORDER_STATUS_NOT_SUPPORTED")
	}
	if len(ordered) != len(v.Lines) {
		return nil, 422, errors.New("TARGET_SKU_MATRIX_DOES_NOT_MATCH_BUYER_ORDER")
	}
	skuBands := make([]sop2.SKUPieceBand, 0, len(v.Lines))
	targets := map[string]int64{}
	lineInputs := make([]cutting.TargetLineInput, 0, len(v.Lines))
	for _, line := range v.Lines {
		key := line.Color + "\x00" + line.Size
		o, ok := ordered[key]
		if !ok || o <= 0 {
			return nil, 422, errors.New("UNKNOWN_TARGET_SKU")
		}
		if _, exists := targets[key]; exists {
			return nil, 422, errors.New("DUPLICATE_TARGET_SKU")
		}
		targets[key] = line.Target
		skuBands = append(skuBands, sop2.SKUPieceBand{
			Key:         key,
			Ordered:     o,
			MinExtraPcs: line.MinExtraPcs,
			MaxExtraPcs: line.MaxExtraPcs,
		})
		lineInputs = append(lineInputs, cutting.TargetLineInput{
			Color: line.Color, Size: line.Size, OrderedQty: o,
			MinExtraBP: line.MinExtraBP, MaxExtraBP: line.MaxExtraBP,
			MinExtraPcs: line.MinExtraPcs, MaxExtraPcs: line.MaxExtraPcs,
			Target: line.Target,
		})
	}
	if err = sop2.ValidateFrozenTargetsPcs(skuBands, targets, v.POMinExtraPcs, v.POMaxExtraPcs); err != nil {
		return nil, 422, err
	}
	plannedBySKU, err := cutting.LoadDraftPlannedBySKU(ctx, tx, tenant, v.IntakeID)
	if err != nil {
		return nil, 503, err
	}
	for k, n := range plannedBySKU {
		if n > targets[k] {
			return nil, 409, errors.New("EXISTING_DRAFTS_EXCEED_FROZEN_TARGET")
		}
	}
	id, err := cutting.InsertTargetVersion(ctx, tx, tenant, cutting.InsertTargetVersionInput{
		IntakeID: v.IntakeID, POMinExtraBP: v.POMinExtraBP, POMaxExtraBP: v.POMaxExtraBP,
		POMinExtraPcs: v.POMinExtraPcs, POMaxExtraPcs: v.POMaxExtraPcs,
		GroupByShade: v.GroupByShade, ColourOrder: v.ColourOrder,
		SourceHash: sourceHash, RequestKey: v.RequestKey, RequestHash: h,
		ActorNote: v.ActorNote, Reason: v.Reason, Lines: lineInputs,
	})
	if err != nil {
		return nil, 503, err
	}
	if err = tx.Commit(); err != nil {
		return nil, 503, err
	}
	return map[string]any{"id": id, "version": 1, "replayed": false}, 201, nil
}

func (s *EdgeServer) loadSOP2Board(ctx context.Context, tenant, id string) (map[string]any, error) {
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	board, err := cutting.LoadControlTowerBoard(ctx, tx, tenant, id)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return map[string]any{
		"intake_id": board.IntakeID, "po_number": board.PONumber, "style": board.Style,
		"target_version": board.TargetVersion, "target_id": board.TargetID,
		"lines": board.Lines, "alerts": board.Alerts,
		"authority": "SIGNED_RELEASE_DISTINGUISHED_FROM_DRAFT_AND_REPORTED",
		"warning":   "Signed release is not final QC acceptance; frozen target is a development policy snapshot",
	}, nil
}

func (s *EdgeServer) handleSOP2ControlTower(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET required", 405)
		return
	}
	tenant, ok := sop2Ready(s, w)
	if !ok {
		return
	}
	id := r.URL.Query().Get("intake_id")
	if !passportID.MatchString(id) {
		docJSON(w, 400, map[string]string{"error": "INVALID_INTAKE_ID"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	out, err := s.loadSOP2Board(ctx, tenant, id)
	if err != nil {
		http.Error(w, "SOP2 control tower unavailable", 503)
		return
	}
	docJSON(w, 200, out)
}

func (s *EdgeServer) handleSOP2Inspections(w http.ResponseWriter, r *http.Request) {
	tenant, ok := sop2Ready(s, w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	if r.Method == http.MethodGet {
		roll := r.URL.Query().Get("roll_id")
		if !passportID.MatchString(roll) {
			docJSON(w, 400, map[string]string{"error": "INVALID_ROLL_ID"})
			return
		}
		tx, err := s.docTransaction(ctx, tenant)
		if err != nil {
			http.Error(w, "DB unavailable", 503)
			return
		}
		defer tx.Rollback()
		entries, err := cutting.ListRollInspections(ctx, tx, tenant, roll)
		if err != nil {
			http.Error(w, "SOP2 inspection register unavailable", 503)
			return
		}
		if err = tx.Commit(); err != nil {
			http.Error(w, "Inspection transaction failure", 503)
			return
		}
		docJSON(w, 200, map[string]any{"items": entries, "authority": "INSPECTION_EVIDENCE_ONLY_NOT_WAREHOUSE_ADMISSION"})
		return
	}
	if !sop2WriteEnabled(w) {
		return
	}
	var input struct {
		Inspection sop2.Inspection `json:"inspection"`
		ActorNote  string          `json:"actor_note"`
	}
	if !sop2Decode(w, r, &input) {
		return
	}
	if !passportID.MatchString(input.Inspection.RollID) || len(strings.TrimSpace(input.ActorNote)) < 3 || len(input.ActorNote) > 128 {
		docJSON(w, 400, map[string]string{"error": "INSPECTION_IDENTITY_INVALID"})
		return
	}
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "DB unavailable", 503)
		return
	}
	defer tx.Rollback()
	roll, err := cutting.LoadRollPassport(ctx, tx, tenant, input.Inspection.RollID)
	if errors.Is(err, cutting.ErrNotFound) {
		docJSON(w, 404, map[string]string{"error": "SOURCE_ROLL_NOT_FOUND"})
		return
	}
	if err != nil {
		http.Error(w, "DB unavailable", 503)
		return
	}
	if input.Inspection.Shade != roll.ShadeBand || input.Inspection.TicketLengthMM != roll.TicketLengthMM {
		docJSON(w, 422, map[string]string{"error": "INSPECTION_DOES_NOT_MATCH_ROLL_PASSPORT"})
		return
	}
	revision, policy, err := cutting.LoadInspectionPolicy(ctx, tx, tenant, roll.FabricSKU)
	if errors.Is(err, cutting.ErrNotFound) {
		docJSON(w, 409, map[string]string{"error": "ACCEPTANCE_POLICY_REQUIRED_NO_UNVERIFIED_DEFAULT"})
		return
	}
	if err != nil {
		http.Error(w, "DB unavailable", 503)
		return
	}
	decision, err := sop2.InspectRoll4Point(input.Inspection, policy)
	if err != nil {
		docJSON(w, 422, map[string]string{"error": err.Error()})
		return
	}
	id, err := cutting.InsertRollInspection(ctx, tx, tenant, cutting.InsertInspectionInput{
		RollID: input.Inspection.RollID, PolicySKU: roll.FabricSKU, PolicyRevision: revision,
		TicketLengthMM: roll.TicketLengthMM, ActualLengthMM: input.Inspection.ActualLengthMM,
		UsableWidthMM: decision.UsableWidthMM, Shade: roll.ShadeBand,
		WidthSamplesMM: input.Inspection.WidthSamplesMM, Defects: input.Inspection.Defects,
		DefectPoints: decision.DefectPoints, Decision: decision.Status,
		Reasons: decision.Reasons, InspectedBy: input.ActorNote,
	})
	if err != nil {
		http.Error(w, "SOP2 inspection save failed", 503)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "SOP2 inspection commit failed", 503)
		return
	}
	docJSON(w, 201, map[string]any{"id": id, "decision": decision, "authority": "INSPECTION_EVIDENCE_NOT_WAREHOUSE_ADMISSION"})
}
