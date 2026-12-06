// Author: Sunil Jain, 2026-10-28.
// F3.2: append-only, independently signed material and cut-part reconciliation.
// No device measurement, garment completion, QC release or shipping credit implied.
package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/cyberinq/agiparel/services/edge-daemon/internal/cutting"
	"github.com/cyberinq/agiparel/services/edge-daemon/pkg/attestation"
)

const f32ChallengePrefix = "CUT_F32_V1:"
const f32ReadChallenge = "CUT_F32_READ_V1"
const f32HumanEvidence = "DUAL_HUMAN_ATTESTATION_NOT_SENSOR_PROOF"

type f32Command struct {
	CommandID         string `json:"command_id"`
	PlantID           string `json:"plant_id"`
	Action            string `json:"action"`
	ReleaseID         string `json:"release_id"`
	SpreadID          string `json:"spread_id"`
	PartID            string `json:"part_id"`
	ReplacementPartID string `json:"replacement_part_id"`
	UsedPartMM        int64  `json:"used_part_mm"`
	TrimWasteMM       int64  `json:"trim_waste_mm"`
	DamagedMM         int64  `json:"damaged_mm"`
	DefectCode        string `json:"defect_code"`
	Note              string `json:"note"`
}
type f32Request struct {
	Command          f32Command `json:"command"`
	QualityAssertion string     `json:"quality_assertion"`
}
type f32API struct {
	gen     *genProductionAPI
	enabled bool
	reason  string
}

func newF32API(s *EdgeServer) *f32API {
	p := &f32API{reason: "ERR_F32_DISABLED"}
	if os.Getenv("AGIPAREL_CUTTING_RECONCILIATION_ENABLED") != "true" {
		return p
	}
	p.gen = newGenProductionAPI(s)
	if !p.gen.enabled {
		p.reason = "ERR_F32_GENEALOGY_PREREQUISITE"
		return p
	}
	p.enabled = true
	return p
}
func (p *f32API) ready(w http.ResponseWriter) bool {
	if p == nil || !p.enabled {
		reason := "ERR_F32_DISABLED"
		if p != nil {
			reason = p.reason
		}
		docJSON(w, 503, map[string]string{"error": reason})
		return false
	}
	return true
}
func f32Valid(c f32Command) bool {
	if !sewCommandID.MatchString(c.CommandID) || !sewFields(c.PlantID) || !sewUUID(c.ReleaseID) || len(strings.TrimSpace(c.Note)) < 12 || len(c.Note) > 1000 || strings.ContainsRune(c.Note, 0) {
		return false
	}
	switch c.Action {
	case "RECONCILE":
		if !sewUUID(c.SpreadID) || c.PartID != "" || c.ReplacementPartID != "" || c.DefectCode != "" || c.UsedPartMM < 0 || c.TrimWasteMM < 0 || c.DamagedMM < 0 {
			return false
		}
		// No overflow: positive classified terms must fit an ordinary signed bigint.
		if c.UsedPartMM > 0 && c.TrimWasteMM > 9223372036854775807-c.UsedPartMM {
			return false
		}
		return c.DamagedMM <= 9223372036854775807-c.UsedPartMM-c.TrimWasteMM && c.UsedPartMM+c.TrimWasteMM+c.DamagedMM > 0
	case "ACCEPT_PART":
		return sewUUID(c.PartID) && c.SpreadID == "" && c.ReplacementPartID == "" && c.DefectCode == "" && c.UsedPartMM == 0 && c.TrimWasteMM == 0 && c.DamagedMM == 0
	case "REJECT_PART":
		return sewUUID(c.PartID) && c.SpreadID == "" && c.ReplacementPartID == "" && sewFields(c.DefectCode) && len(c.DefectCode) <= 64 && c.UsedPartMM == 0 && c.TrimWasteMM == 0 && c.DamagedMM == 0
	case "LINK_RECUT":
		return sewUUID(c.PartID) && sewUUID(c.ReplacementPartID) && c.PartID != c.ReplacementPartID && c.SpreadID == "" && c.DefectCode == "" && c.UsedPartMM == 0 && c.TrimWasteMM == 0 && c.DamagedMM == 0
	}
	return false
}
func f32Challenge(c f32Command) string { return f32ChallengePrefix + sewDigest(c) }
func (p *f32API) challenge(w http.ResponseWriter, r *http.Request) {
	if !requirePOST(w, r) || !p.ready(w) {
		return
	}
	var v f32Request
	if !sewProdStrictJSON(w, r, &v) {
		return
	}
	if !f32Valid(v.Command) {
		docJSON(w, 422, map[string]string{"error": "ERR_F32_FIELDS"})
		return
	}
	docJSON(w, 200, map[string]any{"challenge": f32Challenge(v.Command), "supervisor_action": "cutting.release", "quality_action": "quality.inspect", "roles": []string{"cutting_supervisor", "quality_inspector"}, "dual_approval": true, "physical_sensor_verified": false, "production_credit": false})
}
func (p *f32API) claims(w http.ResponseWriter, r *http.Request, cmd f32Command, qa string) (attestation.Claims, attestation.Claims, string, bool) {
	raw, err := bearer(r)
	if err != nil {
		docJSON(w, 401, map[string]string{"error": "ERR_F32_SUPERVISOR_BEARER"})
		return attestation.Claims{}, attestation.Claims{}, "", false
	}
	challenge := f32Challenge(cmd)
	sup, e1 := p.gen.sewing.verifier.Verify(raw, "cutting.release", challenge, "cutting_supervisor", true)
	qual, e2 := p.gen.sewing.verifier.Verify(qa, "quality.inspect", challenge, "quality_inspector", true)
	if e1 != nil || e2 != nil || !sewFields(sup.TenantID, sup.PlantID, qual.TenantID, qual.PlantID) || strings.TrimSpace(sup.Subject) == "" || strings.TrimSpace(qual.Subject) == "" ||
		len(sup.Subject) > 128 || len(qual.Subject) > 128 || len(sup.JWTID) > 255 || len(qual.JWTID) > 255 ||
		sup.TenantID != qual.TenantID || sup.PlantID != qual.PlantID || sup.PlantID != cmd.PlantID || sup.Subject == qual.Subject || sup.JWTID == qual.JWTID || sup.Issuer != qual.Issuer {
		docJSON(w, 401, map[string]string{"error": "ERR_F32_INDEPENDENT_ASSERTIONS_REQUIRED"})
		return attestation.Claims{}, attestation.Claims{}, "", false
	}
	return sup, qual, raw, true
}
func (p *f32API) write(w http.ResponseWriter, r *http.Request) {
	if !requirePOST(w, r) || !p.ready(w) {
		return
	}
	var v f32Request
	if !sewProdStrictJSON(w, r, &v) {
		return
	}
	c := v.Command
	if !f32Valid(c) {
		docJSON(w, 422, map[string]string{"error": "ERR_F32_FIELDS"})
		return
	}
	sup, qual, supRaw, ok := p.claims(w, r, c, v.QualityAssertion)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	id, replay, err := p.writeTxn(ctx, c, sup, qual, supRaw, v.QualityAssertion)
	if err != nil {
		sewProdReply(w, err)
		return
	}
	status := 201
	if replay {
		status = 200
	}
	docJSON(w, status, map[string]any{"event_id": id, "action": c.Action, "replayed": replay, "evidence": f32HumanEvidence, "sensor_verified": false, "finished_inventory": false, "shipping_release": false, "payroll_credit": false})
}
func (p *f32API) writeTxn(ctx context.Context, c f32Command, sup, qual attestation.Claims, supRaw, qualRaw string) (string, bool, error) {
	tx, err := p.gen.sewing.server.docTransaction(ctx, sup.TenantID)
	if err != nil {
		return "", false, err
	}
	defer tx.Rollback()
	if err = workforceChapterRequire(ctx, tx, sup, "cutting.release"); err != nil {
		return "", false, err
	}
	if err = workforceChapterRequire(ctx, tx, qual, "quality.inspect"); err != nil {
		return "", false, err
	}
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1),hashtext($2))`, sup.TenantID, "F32:"+c.CommandID); err != nil {
		return "", false, err
	}
	hash := sewDigest(c)
	replay, found, err := cutting.FindF32CommandReplay(ctx, tx, sup.TenantID, c.Action, c.CommandID)
	if err != nil {
		return "", false, err
	}
	if found {
		if replay.Hash != hash || replay.SupSubj != sup.Subject || replay.QualSub != qual.Subject {
			return "", false, sewFail(409, "ERR_F32_COMMAND_REUSE")
		}
		return replay.ID, true, tx.Commit()
	}
	id, err := cutting.InsertF32Event(ctx, tx, sup.TenantID, cutting.F32EventInsert{
		PlantID: c.PlantID, Action: c.Action, ReleaseID: c.ReleaseID, SpreadID: c.SpreadID,
		PartID: c.PartID, ReplacementPartID: c.ReplacementPartID,
		UsedPartMM: c.UsedPartMM, TrimWasteMM: c.TrimWasteMM, DamagedMM: c.DamagedMM,
		DefectCode: c.DefectCode, CommandID: c.CommandID, CommandHash: hash,
		SupSubject: sup.Subject, QualSubject: qual.Subject,
		SupProofID: sup.JWTID, QualProofID: qual.JWTID,
		SupAssertSHA: sewProdHashString(supRaw), QualAssertSHA: sewProdHashString(qualRaw),
		Note: c.Note,
	})
	if err != nil {
		return "", false, sewFail(409, "ERR_F32_SOURCE_OR_DUPLICATE_CONFLICT")
	}
	entityType := map[string]string{"RECONCILE": "CONSUMPTION", "ACCEPT_PART": "PART", "REJECT_PART": "PART", "LINK_RECUT": "RECUT"}[c.Action]
	for _, proof := range []struct{ id, actor string }{{sup.JWTID, sup.Subject}, {qual.JWTID, qual.Subject}} {
		if err = cutting.InsertF32ProofConsumption(ctx, tx, sup.TenantID, proof.id, entityType, id, proof.actor); err != nil {
			return "", false, sewFail(409, "ERR_F32_ASSERTION_ALREADY_USED")
		}
	}
	if err = tx.Commit(); err != nil {
		return "", false, sewFail(409, "ERR_F32_COMMIT_CONFLICT")
	}
	return id, false, nil
}

func (p *f32API) balance(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET required", 405)
		return
	}
	if !p.ready(w) {
		return
	}
	q := r.URL.Query()
	if len(q["release_id"]) != 1 || !sewUUID(q.Get("release_id")) || len(q) > 1 {
		docJSON(w, 422, map[string]string{"error": "ERR_F32_BALANCE_QUERY"})
		return
	}
	a, _, ok := p.gen.actor(w, r, "cutting.read", f32ReadChallenge)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	tx, err := p.gen.sewing.server.docTransaction(ctx, a.TenantID)
	if err != nil {
		sewProdReply(w, err)
		return
	}
	defer tx.Rollback()
	if err = workforceChapterRequire(ctx, tx, a, "cutting.read"); err != nil {
		sewProdReply(w, err)
		return
	}
	b, err := cutting.LoadF32Balance(ctx, tx, a.TenantID, a.PlantID, q.Get("release_id"))
	if errors.Is(err, cutting.ErrNotFound) {
		docJSON(w, 404, map[string]string{"error": "ERR_F32_RELEASE_NOT_FOUND"})
		return
	}
	if err != nil {
		sewProdReply(w, err)
		return
	}
	if err = tx.Commit(); err != nil {
		sewProdReply(w, err)
		return
	}
	var classified any
	if b.HasClassification {
		classified = map[string]int64{"used_part_mm": b.UsedPartMM, "trim_waste_mm": b.TrimWasteMM, "damaged_mm": b.DamagedMM}
	}
	docJSON(w, 200, map[string]any{
		"release_id": b.ReleaseID, "spread_id": b.SpreadID, "plant_id": a.PlantID,
		"signed_issued_consumption_mm": b.ConsumptionMM, "human_classification": classified,
		"expected_part_slots_from_released_lay": b.ExpectedPartSlots,
		"reserved_part_identities":              b.Reserved, "unreserved_part_slots": b.ExpectedPartSlots - b.Reserved,
		"attested_accepted_parts": b.Accepted, "attested_rejected_parts": b.Rejected,
		"undecided_reserved_parts":      b.Reserved - b.Accepted - b.Rejected,
		"rejected_parts_without_recuts": b.Unresolved, "linked_recut_parts": b.Recuts,
		"linked_recuts_attested_accepted": b.ReplacementAccepted,
		"authority":                       "INDEPENDENTLY_SIGNED_HUMAN_RECONCILIATION_NOT_MACHINE_VERIFIED",
		"finished_garments":               nil, "sewing_output_credit": false, "inventory_credit": false, "shipment_release": false,
	})
}

func (p *f32API) defects(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET required", 405)
		return
	}
	if !p.ready(w) {
		return
	}
	q := r.URL.Query()
	for key := range q {
		if key != "cursor" && key != "limit" {
			docJSON(w, 422, map[string]string{"error": "ERR_F32_DEFECT_QUERY"})
			return
		}
	}
	if len(q["cursor"]) > 1 || len(q["limit"]) > 1 || len(q) > 2 || (q.Get("cursor") != "" && (!sewFields(q.Get("cursor")) || len(q.Get("cursor")) > 64)) {
		docJSON(w, 422, map[string]string{"error": "ERR_F32_DEFECT_QUERY"})
		return
	}
	limit, err := genPageLimit(q.Get("limit"))
	if err != nil {
		sewProdReply(w, err)
		return
	}
	a, _, ok := p.gen.actor(w, r, "cutting.read", f32ReadChallenge)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := p.gen.sewing.server.docTransaction(ctx, a.TenantID)
	if err != nil {
		sewProdReply(w, err)
		return
	}
	defer tx.Rollback()
	if err = workforceChapterRequire(ctx, tx, a, "cutting.read"); err != nil {
		sewProdReply(w, err)
		return
	}
	items, err := cutting.ListF32Defects(ctx, tx, a.TenantID, a.PlantID, q.Get("cursor"), limit)
	if err != nil {
		sewProdReply(w, err)
		return
	}
	more := len(items) > limit
	if more {
		items = items[:limit]
	}
	next := ""
	if more {
		next = items[len(items)-1].Code
	}
	if err = tx.Commit(); err != nil {
		sewProdReply(w, err)
		return
	}
	docJSON(w, 200, map[string]any{"plant_id": a.PlantID, "defects": items, "has_more": more, "next_cursor": next, "catalog_authority": "PROVISIONER_CONTROLLED"})
}

func registerF32Routes(mux *http.ServeMux, s *EdgeServer) {
	p := newF32API(s)
	mux.HandleFunc("/api/v1/cutting/production/reconciliation/challenge", p.challenge)
	mux.HandleFunc("/api/v1/cutting/production/reconciliation/events", p.write)
	mux.HandleFunc("/api/v1/cutting/production/reconciliation/balance", p.balance)
	mux.HandleFunc("/api/v1/cutting/production/reconciliation/defects", p.defects)
}
