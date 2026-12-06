// Independently signed release from Cutting to Sewing. The development operator
// may inspect evidence but cannot release bundles.
// Underlying evidence tables (cut_reader_events_v8, cut_bundle_scan_witnesses_v8, cut_sewing_releases_v8)
// are queried via internal/cutting under tenant-scoped *sql.Tx RLS.
package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/cyberinq/agiparel/services/edge-daemon/internal/cutting"
	"github.com/cyberinq/agiparel/services/edge-daemon/pkg/attestation"
)

type cutReleaseIssue = cutting.ReleaseIssueRow
type cutReleaseEntry = cutting.ReleaseEntryRow

type cutReleaseEvidence struct {
	Version       string            `json:"version"`
	TenantID      string            `json:"tenant_id"`
	PlantID       string            `json:"plant_id"`
	SpreadID      string            `json:"spread_id"`
	DraftID       string            `json:"draft_id"`
	SnapshotSHA   string            `json:"snapshot_sha256"`
	ConsumptionMM int64             `json:"consumption_mm"`
	BundleCount   int               `json:"bundle_count"`
	Entries       []cutReleaseEntry `json:"entries"`
	Issues        []cutReleaseIssue `json:"issues"`
}

type cutReleaseState struct {
	SpreadID        string   `json:"spread_id"`
	DraftID         string   `json:"draft_id"`
	Expected        int      `json:"expected_bundles"`
	HumanWitnessed  int      `json:"human_witnessed_bundles"`
	GatewayReported int      `json:"gateway_reported_bundles"`
	Matched         int      `json:"matched_bundles"`
	PlantMatched    bool     `json:"plant_matched"`
	IssuanceBacked  bool     `json:"issuance_backed"`
	Released        bool     `json:"released"`
	Ready           bool     `json:"ready_for_signed_release"`
	Reasons         []string `json:"reasons"`
	EvidenceSHA     string   `json:"evidence_sha256,omitempty"`
}

func cutEvidenceHash(v cutReleaseEvidence) string {
	b, _ := json.Marshal(v)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func loadCutReleaseEvidence(ctx context.Context, tx *sql.Tx, tenant, plant, spreadID string) (cutReleaseEvidence, cutReleaseState, error) {
	var ev cutReleaseEvidence
	var st cutReleaseState
	ev.Version = "CUT_SEWING_RELEASE_V1"
	ev.TenantID = tenant
	ev.PlantID = plant
	ev.SpreadID = spreadID
	st.SpreadID = spreadID
	st.Reasons = []string{}

	data, e := cutting.LoadReleaseEvidenceData(ctx, tx, tenant, plant, spreadID)
	if e != nil {
		return ev, st, e
	}
	ev.DraftID = data.DraftID
	ev.SnapshotSHA = data.SnapshotSHA
	ev.ConsumptionMM = data.ConsumptionMM
	ev.BundleCount = data.BundleCount
	ev.Entries = data.Entries
	ev.Issues = data.Issues

	st.DraftID = data.DraftID
	st.Expected = data.BundleCount
	st.Released = data.Released
	st.HumanWitnessed = data.HumanWitnessed
	st.GatewayReported = data.GatewayReported
	st.Matched = len(data.Entries)
	st.IssuanceBacked = data.IssueCount > 0 && data.AttributedMM == ev.ConsumptionMM
	st.PlantMatched = data.ForeignPlant == 0

	if !st.IssuanceBacked {
		st.Reasons = append(st.Reasons, "SIGNED_ISSUANCE_COVERAGE_INCOMPLETE")
	}
	if !st.PlantMatched {
		st.Reasons = append(st.Reasons, "PLANT_SCOPE_MISMATCH")
	}
	if st.Expected == 0 || st.HumanWitnessed != st.Expected {
		st.Reasons = append(st.Reasons, "HUMAN_EPC_WITNESSES_INCOMPLETE")
	}
	if st.Expected == 0 || st.GatewayReported != st.Expected {
		st.Reasons = append(st.Reasons, "ENROLLED_READER_EVENTS_INCOMPLETE")
	}
	if st.Expected == 0 || st.Matched != st.Expected {
		st.Reasons = append(st.Reasons, "HUMAN_AND_READER_EPCS_DISAGREE")
	}
	if st.Released {
		st.Reasons = append(st.Reasons, "ALREADY_RELEASED")
	}
	st.Ready = len(st.Reasons) == 0
	if st.Ready {
		st.EvidenceSHA = cutEvidenceHash(ev)
	}
	return ev, st, nil
}

func (s *EdgeServer) handleCuttingReleaseStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "Method not allowed", 405)
		return
	}
	tenant, e := intakeTenant()
	if e != nil || s.db == nil {
		docJSON(w, 503, map[string]string{"error": "ERR_CUT_RELEASE_DB"})
		return
	}
	draft := r.URL.Query().Get("draft_id")
	if !cutDraftUUID.MatchString(draft) {
		docJSON(w, 400, map[string]string{"error": "ERR_CUT_DRAFT_ID"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	tx, e := s.docTransaction(ctx, tenant)
	if e != nil {
		http.Error(w, "Unable to read release", 503)
		return
	}
	defer tx.Rollback()
	counts, e := cutting.LoadReleaseStatusByDraft(ctx, tx, tenant, draft)
	if errors.Is(e, cutting.ErrNotFound) {
		docJSON(w, 200, map[string]any{"state": "NO_SPREAD_EVIDENCE", "released": false, "ready_for_signed_release": false, "identity_enabled": false})
		return
	}
	if e != nil {
		http.Error(w, "Unable to read release", 503)
		return
	}
	if e = tx.Commit(); e != nil {
		http.Error(w, "Unable to read release", 503)
		return
	}
	docJSON(w, 200, map[string]any{
		"spread_id": counts.SpreadID, "draft_id": draft,
		"expected_bundles": counts.Expected, "human_witnessed_bundles": counts.HumanWitnessed,
		"gateway_reported_bundles": counts.GatewayReported, "matched_bundles": counts.Matched,
		"released": counts.Released > 0, "ready_for_signed_release": false,
		"read_only": "Plant-scoped readiness and two-person approval require external identity",
	})
}

type cutReleaseInput struct {
	SpreadID              string `json:"spread_id"`
	SupervisorAttestation string `json:"supervisor_attestation"`
	QualityAttestation    string `json:"quality_attestation"`
}

func (a *materialAPI) cutReleaseChallengeRoute(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "Method not allowed", 405)
		return
	}
	if !a.ready(w) {
		return
	}
	actor, e := a.authorize(r, "cut.release.prepare", "cutting_supervisor", true)
	if e != nil {
		materialError(w, e)
		return
	}
	id := r.URL.Query().Get("spread_id")
	if !cutDraftUUID.MatchString(id) {
		materialScanError(w, errors.New("ERR_CUT_RELEASE_ID"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	tx, e := a.repository.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		materialError(w, e)
		return
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, `SELECT set_config('app.current_tenant_id',$1,true)`, actor.TenantID); e != nil {
		materialError(w, e)
		return
	}
	_, status, e := loadCutReleaseEvidence(ctx, tx, actor.TenantID, actor.PlantID, id)
	if errors.Is(e, sql.ErrNoRows) {
		materialScanError(w, errors.New("ERR_CUT_RELEASE_SPREAD_MISSING"))
		return
	}
	if e != nil {
		materialError(w, e)
		return
	}
	if !status.Ready {
		respondMaterial(w, 409, map[string]any{"error": "ERR_CUT_RELEASE_NOT_READY", "status": status})
		return
	}
	if e = tx.Commit(); e != nil {
		materialError(w, e)
		return
	}
	respondMaterial(w, 200, map[string]any{"challenge": status.EvidenceSHA, "spread_id": id, "bundle_count": status.Expected, "action": "cut.release.witness", "supervisor_role": "cutting_supervisor", "quality_role": "quality_inspector", "proof": "Strong external EdDSA assertion (FIDO2/WebAuthn)", "note": "Gateway provenance is not independent RF-physics certification"})
}

func (a *materialAPI) cutReleaseRoute(w http.ResponseWriter, r *http.Request) {
	if !requirePOST(w, r) || !a.ready(w) {
		return
	}
	actor, e := a.authorize(r, "cut.release.submit", "cutting_supervisor", true)
	if e != nil {
		materialError(w, e)
		return
	}
	var input cutReleaseInput
	if e = decodeMaterialJSON(w, r, &input); e != nil {
		http.Error(w, "Bad JSON", 400)
		return
	}
	if !cutDraftUUID.MatchString(input.SpreadID) || input.SupervisorAttestation == "" || input.QualityAttestation == "" {
		materialScanError(w, errors.New("ERR_CUT_RELEASE_INPUT"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 18*time.Second)
	defer cancel()
	receipt, e := a.saveCutRelease(ctx, actor, input)
	if e != nil {
		materialScanError(w, e)
		return
	}
	respondMaterial(w, 201, receipt)
}

func (a *materialAPI) saveCutRelease(ctx context.Context, actor attestation.Claims, v cutReleaseInput) (map[string]any, error) {
	tx, e := a.repository.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, `SELECT set_config('app.current_tenant_id',$1,true)`, actor.TenantID); e != nil {
		return nil, e
	}
	if _, e = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1),hashtext($2))`, actor.TenantID, "CUT08C:READER_EVENTS"); e != nil {
		return nil, e
	}
	_, st, e := loadCutReleaseEvidence(ctx, tx, actor.TenantID, actor.PlantID, v.SpreadID)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, errors.New("ERR_CUT_RELEASE_SPREAD_MISSING")
	}
	if e != nil {
		return nil, e
	}
	if !st.Ready {
		return nil, errors.New("ERR_CUT_RELEASE_NOT_READY")
	}
	sup, e := a.verifier.Verify(v.SupervisorAttestation, "cut.release.witness", st.EvidenceSHA, "cutting_supervisor", true)
	if e != nil {
		return nil, e
	}
	qc, e := a.verifier.Verify(v.QualityAttestation, "cut.release.witness", st.EvidenceSHA, "quality_inspector", true)
	if e != nil {
		return nil, e
	}
	if sup.TenantID != actor.TenantID || qc.TenantID != actor.TenantID || sup.PlantID != actor.PlantID || qc.PlantID != actor.PlantID || sup.Subject != actor.Subject || qc.Subject == sup.Subject || sup.JWTID == qc.JWTID {
		return nil, errors.New("ERR_CUT_RELEASE_INDEPENDENT_WITNESSES_REQUIRED")
	}
	sHash := sha256.Sum256([]byte(v.SupervisorAttestation))
	qHash := sha256.Sum256([]byte(v.QualityAttestation))
	id, created, e := cutting.InsertSewingRelease(ctx, tx, actor.TenantID, cutting.ReleaseInsert{
		PlantID: actor.PlantID, SpreadID: v.SpreadID, DraftID: st.DraftID, EvidenceSHA: st.EvidenceSHA,
		SupSubject: sup.Subject, QualSubject: qc.Subject, SupProofID: sup.JWTID, QualProofID: qc.JWTID,
		SupAssertSHA: hex.EncodeToString(sHash[:]), QualAssertSHA: hex.EncodeToString(qHash[:]), BundleCount: st.Expected,
	})
	if e != nil {
		return nil, e
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	return map[string]any{"id": id, "spread_id": v.SpreadID, "draft_id": st.DraftID, "bundle_count": st.Expected, "released_at": created.UTC().Format(time.RFC3339Nano), "state": "RELEASED_TO_SEWING_SIGNED", "evidence_sha256": st.EvidenceSHA}, nil
}
