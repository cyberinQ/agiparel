// Author: Sunil Jain, CyberinQ LLC, 2026-11-28 — End-to-end Cut-SOP-2 (§3-§10) handlers.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/cyberinq/agiparel/services/edge-daemon/pkg/cutting/sop2"
)

func sop2RequirePOST(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return false
	}
	return sop2WriteEnabled(w)
}

func (s *EdgeServer) sop2AuthorizeTx(
	ctx context.Context,
	tx *sql.Tx,
	w http.ResponseWriter,
	r *http.Request,
	tenant string,
	permission string,
	role string,
	challenge string,
	fallbackActor string,
) (string, bool) {
	actor, code, err := s.authorizeV55Write(ctx, tx, r, tenant, permission, role, challenge, fallbackActor)
	if err != nil {
		docJSON(w, code, map[string]string{"error": err.Error()})
		return "", false
	}
	return actor, true
}

func (s *EdgeServer) handleSOP2RollOverride(w http.ResponseWriter, r *http.Request) {
	if !sop2RequirePOST(w, r) {
		return
	}
	tenant, ok := sop2Ready(s, w)
	if !ok {
		return
	}
	var in struct {
		InspectionID string `json:"inspection_id"`
		RollID       string `json:"roll_id"`
		Reason       string `json:"reason"`
		ActorNote    string `json:"actor_note"`
	}
	if !sop2Decode(w, r, &in) {
		return
	}
	if !cutDraftUUID.MatchString(in.InspectionID) || !passportID.MatchString(in.RollID) ||
		len(strings.TrimSpace(in.Reason)) < 12 || len(in.Reason) > 1000 ||
		len(strings.TrimSpace(in.ActorNote)) < 3 || len(in.ActorNote) > 128 {
		docJSON(w, 400, map[string]string{"error": "ROLL_OVERRIDE_INVALID"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "DB unavailable", 503)
		return
	}
	defer tx.Rollback()
	actor, authOK := s.sop2AuthorizeTx(ctx, tx, w, r, tenant, "stores.move", "store_incharge", "SOP2_ROLL_OVERRIDE_V1", in.ActorNote)
	if !authOK {
		return
	}
	in.ActorNote = actor

	var dbRoll, decision string
	err = tx.QueryRowContext(ctx, `
		SELECT roll_id, decision
		FROM cut_sop2_roll_inspections_v46
		WHERE tenant_id=$1 AND id=$2::uuid`, tenant, in.InspectionID).Scan(&dbRoll, &decision)
	if errors.Is(err, sql.ErrNoRows) || dbRoll != in.RollID {
		docJSON(w, 404, map[string]string{"error": "ROLL_INSPECTION_NOT_FOUND"})
		return
	}
	if err != nil {
		http.Error(w, "Inspection lookup failed", 503)
		return
	}
	if decision != "REJECTED" && decision != "HOLD" {
		docJSON(w, 409, map[string]string{"error": "ONLY_REJECTED_ROLLS_REQUIRE_OVERRIDE"})
		return
	}
	var id string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO cut_sop2_roll_overrides_v54(tenant_id, inspection_id, roll_id, accepted_by, reason)
		VALUES($1, $2::uuid, $3, $4, $5)
		RETURNING id::text`, tenant, in.InspectionID, in.RollID, in.ActorNote, in.Reason).Scan(&id)
	if err != nil {
		docJSON(w, 409, map[string]string{"error": "ROLL_OVERRIDE_ALREADY_RECORDED_OR_DB_ERROR"})
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", 503)
		return
	}
	docJSON(w, 201, map[string]any{
		"id":                          id,
		"roll_id":                     in.RollID,
		"keep_supplier_rejected_flag": true,
		"authority":                   "STORE_INCHARGE_MANUAL_OVERRIDE",
	})
}

func (s *EdgeServer) handleSOP2CommitRollAllocations(w http.ResponseWriter, r *http.Request) {
	if !sop2RequirePOST(w, r) {
		return
	}
	tenant, ok := sop2Ready(s, w)
	if !ok {
		return
	}
	var in struct {
		IntakeID    string                `json:"intake_id"`
		CutSeq      int                   `json:"cut_seq"`
		Shade       string                `json:"shade"`
		UsableWidth int64                 `json:"usable_width_mm"`
		Allocations []sop2.RollAssignment `json:"allocations"`
		ActorNote   string                `json:"actor_note"`
	}
	if !sop2Decode(w, r, &in) {
		return
	}
	if !passportID.MatchString(in.IntakeID) || in.CutSeq < 1 || len(in.Allocations) == 0 || len(strings.TrimSpace(in.ActorNote)) < 3 {
		docJSON(w, 400, map[string]string{"error": "ROLL_ALLOCATION_COMMIT_INVALID"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "DB unavailable", 503)
		return
	}
	defer tx.Rollback()
	actor, authOK := s.sop2AuthorizeTx(ctx, tx, w, r, tenant, "cutting.release", "cutting_master", "SOP2_COMMIT_ROLLS_V1", in.ActorNote)
	if !authOK {
		return
	}
	in.ActorNote = actor

	for _, a := range in.Allocations {
		// §3: Verify mandatory inspection (ACCEPTED/PASS or manual override) for shell fabric
		var approved bool
		_ = tx.QueryRowContext(ctx, `
			SELECT EXISTS(
				SELECT 1 FROM cut_sop2_roll_inspections_v46 i
				WHERE i.tenant_id=$1 AND i.roll_id=$2
				  AND (i.decision IN ('PASS','ACCEPTED')
				       OR EXISTS(SELECT 1 FROM cut_sop2_roll_overrides_v54 o WHERE o.tenant_id=i.tenant_id AND o.inspection_id=i.id))
			)`, tenant, a.RollID).Scan(&approved)
		if !approved {
			docJSON(w, 409, map[string]string{"error": "UNINSPECTED_OR_REJECTED_SHELL_ROLL:" + a.RollID})
			return
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO cut_sop2_roll_allocations_v54(
				tenant_id, intake_id, cut_seq, roll_id, shade, usable_width_mm,
				allocated_plies, fabric_mm, reserve_mm, end_bit_mm, allocated_by
			) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
			tenant, in.IntakeID, in.CutSeq, a.RollID, in.Shade, in.UsableWidth,
			a.Plies, a.FabricMM, a.ReservedMM, a.EndBitMM, in.ActorNote)
		if err != nil {
			docJSON(w, 409, map[string]string{"error": "ROLL_ALLOCATION_DB_CONFLICT"})
			return
		}
		if a.EndBitMM > 0 {
			_, _ = tx.ExecContext(ctx, `
				INSERT INTO cut_sop2_remnants_v54(
					tenant_id, roll_id, shade, remnant_kind, length_mm, disposition, target_cut_seq, recorded_by
				) VALUES($1,$2,$3,'RESERVE',$4,'HELD_FOR_RECUT',$5,$6)`,
				tenant, a.RollID, in.Shade, a.EndBitMM, in.CutSeq, in.ActorNote)
		}
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", 503)
		return
	}
	docJSON(w, 201, map[string]any{"intake_id": in.IntakeID, "cut_seq": in.CutSeq, "allocated_rolls": len(in.Allocations)})
}

func (s *EdgeServer) handleSOP2StyleSettings(w http.ResponseWriter, r *http.Request) {
	if !sop2RequirePOST(w, r) {
		return
	}
	tenant, ok := sop2Ready(s, w)
	if !ok {
		return
	}
	var in struct {
		StyleCode           string              `json:"style_code"`
		LeadDays            int                 `json:"lead_days"`
		LeadBreakdown       []map[string]any    `json:"lead_breakdown"`
		MarriageTemplate    []sop2.MarriagePair `json:"marriage_template"`
		UncardedSmallParts  []string            `json:"uncarded_small_parts"`
		OutsideProcessParts []string            `json:"outside_process_parts"`
		ChangeRequestID     string              `json:"change_request_id,omitempty"`
		ActorNote           string              `json:"actor_note"`
	}
	if !sop2Decode(w, r, &in) {
		return
	}
	if !passportCode.MatchString(in.StyleCode) || in.LeadDays < 0 || in.LeadDays > 365 ||
		len(strings.TrimSpace(in.ActorNote)) < 3 || len(in.ActorNote) > 128 {
		docJSON(w, 400, map[string]string{"error": "STYLE_SETTINGS_INVALID"})
		return
	}
	outsideSet := map[string]bool{}
	for _, p := range in.OutsideProcessParts {
		outsideSet[p] = true
	}
	for _, p := range in.UncardedSmallParts {
		if outsideSet[p] {
			docJSON(w, 422, map[string]string{"error": "OUTSIDE_PROCESS_PART_MUST_BE_CARDED:" + p})
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "DB unavailable", 503)
		return
	}
	defer tx.Rollback()
	actor, authOK := s.sop2AuthorizeTx(ctx, tx, w, r, tenant, "cutting.release", "cutting_master", "SOP2_STYLE_SETTINGS_V1", in.ActorNote)
	if !authOK {
		return
	}
	in.ActorNote = actor

	var lastVer int
	_ = tx.QueryRowContext(ctx, `
		SELECT COALESCE(MAX(version), 0)
		FROM cut_sop2_style_settings_v54
		WHERE tenant_id=$1 AND style_code=$2`, tenant, in.StyleCode).Scan(&lastVer)
	if lastVer > 0 && !cutDraftUUID.MatchString(in.ChangeRequestID) {
		docJSON(w, 409, map[string]string{"error": "FROZEN_STYLE_LEAD_TIME_REQUIRES_APPROVED_CHANGE_REQUEST"})
		return
	}
	var crPtr any
	if in.ChangeRequestID != "" {
		crPtr = in.ChangeRequestID
	}
	bd, _ := json.Marshal(in.LeadBreakdown)
	mt, _ := json.Marshal(in.MarriageTemplate)
	uc, _ := json.Marshal(in.UncardedSmallParts)
	op, _ := json.Marshal(in.OutsideProcessParts)

	var id string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO cut_sop2_style_settings_v54(
			tenant_id, style_code, version, lead_days, lead_breakdown,
			marriage_template, uncarded_small_parts, outside_process_parts, change_request_id, set_by
		) VALUES($1, $2, $3, $4, $5::jsonb, $6::jsonb, $7::jsonb, $8::jsonb, $9::uuid, $10)
		RETURNING id::text`,
		tenant, in.StyleCode, lastVer+1, in.LeadDays, string(bd), string(mt), string(uc), string(op), crPtr, in.ActorNote).Scan(&id)
	if err != nil {
		http.Error(w, "Style settings save failed", 503)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", 503)
		return
	}
	docJSON(w, 201, map[string]any{"id": id, "version": lastVer + 1, "style_code": in.StyleCode, "frozen": true})
}

func (s *EdgeServer) handleSOP2CutPlans(w http.ResponseWriter, r *http.Request) {
	if !sop2RequirePOST(w, r) {
		return
	}
	tenant, ok := sop2Ready(s, w)
	if !ok {
		return
	}
	var in struct {
		IntakeID        string   `json:"intake_id"`
		ColourOrder     []string `json:"colour_order"`
		GroupByShade    bool     `json:"group_by_shade"`
		ChangeRequestID string   `json:"change_request_id,omitempty"`
		ActorNote       string   `json:"actor_note"`
		Cuts            []struct {
			ColourCode      string   `json:"colour_code"`
			CutSeq          int      `json:"cut_seq"`
			MarkerID        string   `json:"marker_id"`
			MarkerLengthMM  int64    `json:"marker_length_mm"`
			UsableWidthMM   int64    `json:"usable_width_mm"`
			OrderedSizesL2R []string `json:"ordered_sizes_l2r"`
			Plies           int      `json:"plies"`
			BundleMinPcs    int      `json:"bundle_min_pcs"`
			BundleMaxPcs    int      `json:"bundle_max_pcs"`
			ReserveLengthMM int64    `json:"reserve_length_mm"`
		} `json:"cuts"`
	}
	if !sop2Decode(w, r, &in) {
		return
	}
	if !passportID.MatchString(in.IntakeID) || len(in.Cuts) == 0 ||
		len(strings.TrimSpace(in.ActorNote)) < 3 || len(in.ActorNote) > 128 {
		docJSON(w, 400, map[string]string{"error": "CUT_PLAN_FREEZE_INVALID"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "DB unavailable", 503)
		return
	}
	defer tx.Rollback()
	actor, authOK := s.sop2AuthorizeTx(ctx, tx, w, r, tenant, "cutting.release", "cutting_master", "SOP2_CUT_PLANS_V1", in.ActorNote)
	if !authOK {
		return
	}
	in.ActorNote = actor

	var targetID string
	var targetVer int
	err = tx.QueryRowContext(ctx, `
		SELECT id::text, version
		FROM cut_sop2_target_versions_v46
		WHERE tenant_id=$1 AND intake_id=$2
		ORDER BY version DESC LIMIT 1`, tenant, in.IntakeID).Scan(&targetID, &targetVer)
	if errors.Is(err, sql.ErrNoRows) {
		docJSON(w, 409, map[string]string{"error": "PO_TARGETS_MUST_BE_FROZEN_FIRST"})
		return
	}
	if err != nil {
		http.Error(w, "Target lookup failed", 503)
		return
	}
	var lastPlanVer int
	_ = tx.QueryRowContext(ctx, `
		SELECT COALESCE(MAX(plan_version), 0)
		FROM cut_sop2_plan_cuts_v54
		WHERE tenant_id=$1 AND intake_id=$2`, tenant, in.IntakeID).Scan(&lastPlanVer)
	if lastPlanVer > 0 && !cutDraftUUID.MatchString(in.ChangeRequestID) {
		docJSON(w, 409, map[string]string{"error": "FROZEN_CUT_PLAN_CHANGE_REQUIRES_APPROVED_CHANGE_REQUEST"})
		return
	}

	frozenTargets := map[string]int64{}
	requiredColours := map[string]bool{}
	tRows, err := tx.QueryContext(ctx, `
		SELECT color_code, size_code, frozen_target
		FROM cut_sop2_target_skus_v46
		WHERE tenant_id=$1 AND target_id=$2::uuid`, tenant, targetID)
	if err != nil {
		http.Error(w, "Target SKU query failed", 503)
		return
	}
	for tRows.Next() {
		var c, z string
		var qty int64
		if err = tRows.Scan(&c, &z, &qty); err != nil {
			tRows.Close()
			http.Error(w, "Scan error", 503)
			return
		}
		frozenTargets[c+"\x00"+z] = qty
		requiredColours[c] = true
	}
	tRows.Close()

	plannedTotals := map[string]int64{}
	coveredColours := map[string]bool{}
	seenCutSeq := map[int]bool{}
	planInputs := make([]sop2.PlannedCutInput, 0, len(in.Cuts))
	for _, c := range in.Cuts {
		if len(c.OrderedSizesL2R) == 0 || c.Plies < 1 || c.MarkerLengthMM <= 0 || c.UsableWidthMM <= 0 || seenCutSeq[c.CutSeq] {
			docJSON(w, 422, map[string]string{"error": "CUT_PLAN_ENTRY_INVALID_OR_DUPLICATE_SEQ"})
			return
		}
		seenCutSeq[c.CutSeq] = true
		coveredColours[c.ColourCode] = true
		for _, sz := range c.OrderedSizesL2R {
			plannedTotals[c.ColourCode+"\x00"+sz] += int64(c.Plies)
		}
		planInputs = append(planInputs, sop2.PlannedCutInput{
			ColourCode:      c.ColourCode,
			CutSeq:          c.CutSeq,
			Plies:           c.Plies,
			BundleMinPcs:    c.BundleMinPcs,
			BundleMaxPcs:    c.BundleMaxPcs,
			OrderedSizesL2R: c.OrderedSizesL2R,
		})
	}
	if len(coveredColours) != len(requiredColours) {
		docJSON(w, 422, map[string]string{"error": "ALL_PO_COLOURS_MUST_BE_PLANNED_BEFORE_FREEZE"})
		return
	}
	for k, want := range frozenTargets {
		if plannedTotals[k] != want {
			docJSON(w, 422, map[string]string{"error": fmt.Sprintf("CUT_PLAN_DOES_NOT_EQUAL_FROZEN_TARGET:%s:%d!=%d", strings.ReplaceAll(k, "\x00", "|"), plannedTotals[k], want)})
			return
		}
	}

	allocs, err := sop2.AllocatePOBundlesAndNumbers(planInputs)
	if err != nil {
		docJSON(w, 422, map[string]string{"error": err.Error()})
		return
	}
	nextPlanVer := lastPlanVer + 1
	var crPtr any
	if in.ChangeRequestID != "" {
		crPtr = in.ChangeRequestID
	}

	type cutSpan struct {
		gStart, gEnd int64
		bStart, bEnd int
	}
	spans := map[int]*cutSpan{}
	for _, a := range allocs {
		sp, ok := spans[a.CutSeq]
		if !ok {
			sp = &cutSpan{gStart: a.GarmentStart, gEnd: a.GarmentEnd, bStart: a.BundleNo, bEnd: a.BundleNo}
			spans[a.CutSeq] = sp
		} else {
			if a.GarmentStart < sp.gStart {
				sp.gStart = a.GarmentStart
			}
			if a.GarmentEnd > sp.gEnd {
				sp.gEnd = a.GarmentEnd
			}
			if a.BundleNo < sp.bStart {
				sp.bStart = a.BundleNo
			}
			if a.BundleNo > sp.bEnd {
				sp.bEnd = a.BundleNo
			}
		}
	}

	for _, c := range in.Cuts {
		posJSON, _ := json.Marshal(c.OrderedSizesL2R)
		sp := spans[c.CutSeq]
		_, err = tx.ExecContext(ctx, `
			INSERT INTO cut_sop2_plan_cuts_v54(
				tenant_id, intake_id, target_version, plan_version, colour_code, cut_seq,
				marker_id, marker_length_mm, usable_width_mm, marker_positions, planned_plies,
				bundle_min_pcs, bundle_max_pcs, reserve_length_mm,
				garment_no_start, garment_no_end, bundle_no_start, bundle_no_end,
				change_request_id, frozen_by
			) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::jsonb,$11,$12,$13,$14,$15,$16,$17,$18,$19::uuid,$20)`,
			tenant, in.IntakeID, targetVer, nextPlanVer, c.ColourCode, c.CutSeq,
			c.MarkerID, c.MarkerLengthMM, c.UsableWidthMM, string(posJSON), c.Plies,
			c.BundleMinPcs, c.BundleMaxPcs, c.ReserveLengthMM,
			sp.gStart, sp.gEnd, sp.bStart, sp.bEnd, crPtr, in.ActorNote)
		if err != nil {
			http.Error(w, "Cut plan insert failed", 503)
			return
		}
	}
	for _, a := range allocs {
		_, err = tx.ExecContext(ctx, `
			INSERT INTO cut_sop2_bundle_allocations_v54(
				tenant_id, intake_id, plan_version, cut_seq, colour_code, marker_position,
				size_code, bundle_no, ply_start, ply_end, garment_no_start, garment_no_end, quantity_pcs
			) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
			tenant, in.IntakeID, nextPlanVer, a.CutSeq, a.ColourCode, a.MarkerPosition,
			a.SizeCode, a.BundleNo, a.PlyStart, a.PlyEnd, a.GarmentStart, a.GarmentEnd, a.Quantity)
		if err != nil {
			http.Error(w, "Bundle allocation insert failed", 503)
			return
		}
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", 503)
		return
	}
	docJSON(w, 201, map[string]any{
		"intake_id":       in.IntakeID,
		"plan_version":    nextPlanVer,
		"total_cuts":      len(in.Cuts),
		"total_bundles":   len(allocs),
		"garment_numbers": fmt.Sprintf("1..%d", allocs[len(allocs)-1].GarmentEnd),
		"frozen":          true,
	})
}

func (s *EdgeServer) handleSOP2PersistSchedule(w http.ResponseWriter, r *http.Request) {
	if !sop2RequirePOST(w, r) {
		return
	}
	tenant, ok := sop2Ready(s, w)
	if !ok {
		return
	}
	var in struct {
		PlanDate          string `json:"plan_date"`
		RequestKey        string `json:"request_key"`
		SewingPlanVersion string `json:"sewing_plan_version"`
		StyleLeadVersion  string `json:"style_lead_version"`
		DailyCapacityPcs  int64  `json:"daily_capacity_pcs"`
		Items             []any  `json:"items"`
		ActorNote         string `json:"actor_note"`
	}
	if !sop2Decode(w, r, &in) {
		return
	}
	if !storesRequestKey.MatchString(in.RequestKey) || in.DailyCapacityPcs <= 0 || len(in.Items) == 0 ||
		len(strings.TrimSpace(in.ActorNote)) < 3 {
		docJSON(w, 400, map[string]string{"error": "DAILY_SCHEDULE_INVALID"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "DB unavailable", 503)
		return
	}
	defer tx.Rollback()
	actor, authOK := s.sop2AuthorizeTx(ctx, tx, w, r, tenant, "cutting.release", "cutting_master", "SOP2_SCHEDULE_V1", in.ActorNote)
	if !authOK {
		return
	}
	in.ActorNote = actor

	var ver int
	_ = tx.QueryRowContext(ctx, `
		SELECT COALESCE(MAX(version), 0)
		FROM cut_sop2_schedule_versions_v46
		WHERE tenant_id=$1 AND COALESCE(plan_date, factory_date)=$2::date`, tenant, in.PlanDate).Scan(&ver)
	itemsRaw, _ := json.Marshal(in.Items)
	h := sop2Hash(in)
	var id string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO cut_sop2_schedule_versions_v46(
			tenant_id, factory_date, plan_date, version, sewing_plan_version, source_sewing_plan_sha256,
			style_lead_version, daily_capacity_minutes, capacity_snapshot_sha256, accepted_plan, items,
			status, request_key, request_sha256, actor_note, created_by
		) VALUES($1, $2::date, $2::date, $3, $4, $8, $5, $6, $8, $7::jsonb, $7::jsonb, 'FROZEN', $9, $8, $10, $10)
		RETURNING id::text`,
		tenant, in.PlanDate, ver+1, in.SewingPlanVersion, in.StyleLeadVersion,
		in.DailyCapacityPcs, string(itemsRaw), h, in.RequestKey, in.ActorNote).Scan(&id)
	if err != nil {
		http.Error(w, "Daily schedule freeze failed", 503)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", 503)
		return
	}
	docJSON(w, 201, map[string]any{"id": id, "plan_date": in.PlanDate, "version": ver + 1, "frozen": true})
}

func (s *EdgeServer) handleSOP2NFCPool(w http.ResponseWriter, r *http.Request) {
	if !sop2RequirePOST(w, r) {
		return
	}
	tenant, ok := sop2Ready(s, w)
	if !ok {
		return
	}
	var in struct {
		Action        string `json:"action"`
		NFCUID        string `json:"nfc_uid"`
		ReplacedUID   string `json:"replaced_uid,omitempty"`
		SubBundleCode string `json:"sub_bundle_code,omitempty"`
		LineID        string `json:"line_id,omitempty"`
		ChallanNo     string `json:"challan_no,omitempty"`
		ActorNote     string `json:"actor_note"`
	}
	if !sop2Decode(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.NFCUID) == "" || len(strings.TrimSpace(in.ActorNote)) < 3 {
		docJSON(w, 400, map[string]string{"error": "NFC_EVENT_INVALID"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "DB unavailable", 503)
		return
	}
	defer tx.Rollback()
	actor, authOK := s.sop2AuthorizeTx(ctx, tx, w, r, tenant, "cutting.release", "cutting_master", "SOP2_NFC_POOL_V1", in.ActorNote)
	if !authOK {
		return
	}
	in.ActorNote = actor

	var latestStatus string
	err = tx.QueryRowContext(ctx, `
		SELECT status FROM cut_sop2_nfc_pool_events_v54
		WHERE tenant_id=$1 AND nfc_uid=$2
		ORDER BY created_at DESC LIMIT 1`, tenant, in.NFCUID).Scan(&latestStatus)
	if err == nil && (latestStatus == "FAULTY" || (in.Action == "LINK" && latestStatus != "AVAILABLE" && latestStatus != "RETURNED_TO_CUTTING")) {
		docJSON(w, 409, map[string]string{"error": "NFC_CARD_NOT_AVAILABLE_OR_FAULTY:" + latestStatus})
		return
	}

	nextStatus := map[string]string{
		"LINK":            "BOUND",
		"REPLACE_FAULTY":  "BOUND",
		"OUTSIDE_CHALLAN": "OUTSIDE_VENDOR",
		"RETURN_TALLY":    "RETURNED_TO_CUTTING",
	}[in.Action]
	if nextStatus == "" {
		docJSON(w, 400, map[string]string{"error": "UNKNOWN_NFC_ACTION"})
		return
	}
	if in.Action == "REPLACE_FAULTY" {
		if strings.TrimSpace(in.ReplacedUID) == "" {
			docJSON(w, 400, map[string]string{"error": "REPLACED_UID_REQUIRED"})
			return
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO cut_sop2_nfc_pool_events_v54(tenant_id, nfc_uid, status, sub_bundle_code, actor_id, note)
			VALUES($1, $2, 'FAULTY', $3, $4, 'Marked faulty during card replacement')`,
			tenant, in.ReplacedUID, in.SubBundleCode, in.ActorNote)
		if err != nil {
			http.Error(w, "Faulty card log failed", 503)
			return
		}
	}
	var id string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO cut_sop2_nfc_pool_events_v54(
			tenant_id, nfc_uid, status, sub_bundle_code, replaced_uid, line_id, challan_no, actor_id
		) VALUES($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id::text`,
		tenant, in.NFCUID, nextStatus, in.SubBundleCode, in.ReplacedUID, in.LineID, in.ChallanNo, in.ActorNote).Scan(&id)
	if err != nil {
		http.Error(w, "NFC event save failed", 503)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", 503)
		return
	}
	docJSON(w, 201, map[string]any{"id": id, "nfc_uid": in.NFCUID, "status": nextStatus})
}

func (s *EdgeServer) handleSOP2NFCHandovers(w http.ResponseWriter, r *http.Request) {
	if !sop2RequirePOST(w, r) {
		return
	}
	tenant, ok := sop2Ready(s, w)
	if !ok {
		return
	}
	var in struct {
		LineID            string `json:"line_id"`
		IssuedCards       int    `json:"issued_cards"`
		ReturnedCards     int    `json:"returned_cards"`
		IssuedUHF         int    `json:"issued_uhf"`
		ReturnedUHF       int    `json:"returned_uhf"`
		LineHandoverBy    string `json:"line_handover_by"`
		CuttingReceiverBy string `json:"cutting_receiver_by"`
	}
	if !sop2Decode(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.LineID) == "" || in.IssuedCards < 0 || in.ReturnedCards < 0 ||
		strings.TrimSpace(in.LineHandoverBy) == "" || strings.TrimSpace(in.CuttingReceiverBy) == "" {
		docJSON(w, 400, map[string]string{"error": "NFC_HANDOVER_INVALID"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "DB unavailable", 503)
		return
	}
	defer tx.Rollback()
	actor, authOK := s.sop2AuthorizeTx(ctx, tx, w, r, tenant, "cutting.release", "cutting_master", "SOP2_NFC_HANDOVER_V1", in.CuttingReceiverBy)
	if !authOK {
		return
	}
	in.CuttingReceiverBy = actor

	var id string
	var deltaCards, deltaUHF int
	err = tx.QueryRowContext(ctx, `
		INSERT INTO cut_sop2_nfc_handovers_v55(
			tenant_id, line_id, issued_cards, returned_cards, issued_uhf, returned_uhf, line_handover_by, cutting_receiver_by
		) VALUES($1,$2,$3,$4,$5,$6,$7,$8)
		RETURNING id::text, delta_cards, delta_uhf`,
		tenant, in.LineID, in.IssuedCards, in.ReturnedCards, in.IssuedUHF, in.ReturnedUHF, in.LineHandoverBy, in.CuttingReceiverBy).Scan(&id, &deltaCards, &deltaUHF)
	if err != nil {
		http.Error(w, "NFC handover record failed", 503)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", 503)
		return
	}
	docJSON(w, 201, map[string]any{"id": id, "delta_cards": deltaCards, "delta_uhf": deltaUHF, "balanced": deltaCards == 0 && deltaUHF == 0})
}

func (s *EdgeServer) handleSOP2ConfirmMarriages(w http.ResponseWriter, r *http.Request) {
	if !sop2RequirePOST(w, r) {
		return
	}
	tenant, ok := sop2Ready(s, w)
	if !ok {
		return
	}
	var in struct {
		DraftID   string              `json:"draft_id"`
		FamilyKey string              `json:"family_key"`
		Pairs     []sop2.MarriagePair `json:"pairs"`
	}
	if !sop2Decode(w, r, &in) {
		return
	}
	if !cutDraftUUID.MatchString(in.DraftID) || strings.TrimSpace(in.FamilyKey) == "" || len(in.Pairs) == 0 {
		docJSON(w, 400, map[string]string{"error": "MARRIAGE_CONFIRM_INVALID"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "DB unavailable", 503)
		return
	}
	defer tx.Rollback()
	if _, authOK := s.sop2AuthorizeTx(ctx, tx, w, r, tenant, "cutting.release", "cutting_master", "SOP2_CONFIRM_MARRIAGES_V1", ""); !authOK {
		return
	}

	for _, pair := range in.Pairs {
		a, b := pair.Left, pair.Right
		if a == "" || b == "" || a == b {
			docJSON(w, 422, map[string]string{"error": "MARRIAGE_PAIR_INVALID"})
			return
		}
		if a > b {
			a, b = b, a
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO cut_sop2_marriage_edges_v46(tenant_id, draft_id, label_left, label_right, family_key)
			VALUES($1,$2::uuid,$3,$4,$5) ON CONFLICT DO NOTHING`,
			tenant, in.DraftID, a, b, in.FamilyKey)
		if err != nil {
			http.Error(w, "Marriage insert failed", 503)
			return
		}
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", 503)
		return
	}
	docJSON(w, 201, map[string]any{"draft_id": in.DraftID, "family_key": in.FamilyKey, "confirmed_edges": len(in.Pairs)})
}

func (s *EdgeServer) handleSOP2SewingJoin(w http.ResponseWriter, r *http.Request) {
	if !sop2RequirePOST(w, r) {
		return
	}
	tenant, ok := sop2Ready(s, w)
	if !ok {
		return
	}
	var in struct {
		DraftID      string `json:"draft_id"`
		FirstNFCUID  string `json:"first_nfc_uid"`
		SecondNFCUID string `json:"second_nfc_uid"`
		ActorNote    string `json:"actor_note"`
	}
	if !sop2Decode(w, r, &in) {
		return
	}
	if !cutDraftUUID.MatchString(in.DraftID) || in.FirstNFCUID == "" || in.SecondNFCUID == "" || in.FirstNFCUID == in.SecondNFCUID {
		docJSON(w, 400, map[string]string{"error": "SEWING_JOIN_TAP_INVALID"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "DB unavailable", 503)
		return
	}
	defer tx.Rollback()
	if _, authOK := s.sop2AuthorizeTx(ctx, tx, w, r, tenant, "cutting.release", "cutting_master", "SOP2_SEWING_JOIN_V1", ""); !authOK {
		return
	}

	var label1, label2 string
	if err = tx.QueryRowContext(ctx, `SELECT sub_bundle_code FROM cut_sop2_nfc_pool_events_v54 WHERE tenant_id=$1 AND nfc_uid=$2 AND status='BOUND' ORDER BY created_at DESC LIMIT 1`, tenant, in.FirstNFCUID).Scan(&label1); err != nil {
		docJSON(w, 409, map[string]string{"error": "FIRST_CARD_NOT_BOUND"})
		return
	}
	if err = tx.QueryRowContext(ctx, `SELECT sub_bundle_code FROM cut_sop2_nfc_pool_events_v54 WHERE tenant_id=$1 AND nfc_uid=$2 AND status='BOUND' ORDER BY created_at DESC LIMIT 1`, tenant, in.SecondNFCUID).Scan(&label2); err != nil {
		docJSON(w, 409, map[string]string{"error": "SECOND_CARD_NOT_BOUND"})
		return
	}
	a, b := label1, label2
	if a > b {
		a, b = b, a
	}
	var married bool
	_ = tx.QueryRowContext(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM cut_sop2_marriage_edges_v46
			WHERE tenant_id=$1 AND draft_id=$2::uuid AND label_left=$3 AND label_right=$4
		)`, tenant, in.DraftID, a, b).Scan(&married)
	if !married {
		docJSON(w, 409, map[string]string{"error": "MARRIAGE_NOT_CONFIRMED_OR_WRONG_FAMILY"})
		return
	}
	// §7.6: Second card tapped is released to the collection box; first card continues for joined sub-bundle.
	_, err = tx.ExecContext(ctx, `
		INSERT INTO cut_sop2_nfc_pool_events_v54(tenant_id, nfc_uid, status, sub_bundle_code, actor_id, note)
		VALUES($1,$2,'RELEASED_TO_BOX',$3,$4,'Released after verified sewing marriage join')`,
		tenant, in.SecondNFCUID, label2, in.ActorNote)
	if err != nil {
		http.Error(w, "Card release failed", 503)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", 503)
		return
	}
	docJSON(w, 200, map[string]any{"joined": true, "continuing_card": in.FirstNFCUID, "released_card": in.SecondNFCUID})
}

func (s *EdgeServer) handleSOP2LineStock(w http.ResponseWriter, r *http.Request) {
	if !sop2RequirePOST(w, r) {
		return
	}
	tenant, ok := sop2Ready(s, w)
	if !ok {
		return
	}
	var in struct {
		LineID      string `json:"line_id"`
		IntakeID    string `json:"intake_id"`
		ColourCode  string `json:"colour_code"`
		MinStockPcs int64  `json:"min_stock_pcs"`
		ActorNote   string `json:"actor_note"`
	}
	if !sop2Decode(w, r, &in) {
		return
	}
	if in.LineID == "" || !passportID.MatchString(in.IntakeID) || in.MinStockPcs < 0 {
		docJSON(w, 400, map[string]string{"error": "LINE_STOCK_SETTING_INVALID"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "DB unavailable", 503)
		return
	}
	defer tx.Rollback()
	actor, authOK := s.sop2AuthorizeTx(ctx, tx, w, r, tenant, "cutting.release", "cutting_master", "SOP2_LINE_STOCK_V1", in.ActorNote)
	if !authOK {
		return
	}
	in.ActorNote = actor

	colour := nonEmptyOr(in.ColourCode, "ALL")
	_, err = tx.ExecContext(ctx, `
		INSERT INTO cut_sop2_line_stock_v55(tenant_id, line_id, intake_id, colour_code, min_stock_pcs, available_pcs, updated_by)
		VALUES($1,$2,$3,$4,$5,0,$6)
		ON CONFLICT (tenant_id, line_id, intake_id, colour_code) DO UPDATE SET
			min_stock_pcs=EXCLUDED.min_stock_pcs, updated_by=EXCLUDED.updated_by, updated_at=now()`,
		tenant, in.LineID, in.IntakeID, colour, in.MinStockPcs, in.ActorNote)
	if err != nil {
		http.Error(w, "Line stock save failed", 503)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", 503)
		return
	}
	docJSON(w, 200, map[string]any{"line_id": in.LineID, "intake_id": in.IntakeID, "min_stock_pcs": in.MinStockPcs})
}

func (s *EdgeServer) handleSOP2BundleIssues(w http.ResponseWriter, r *http.Request) {
	if !sop2RequirePOST(w, r) {
		return
	}
	tenant, ok := sop2Ready(s, w)
	if !ok {
		return
	}
	var in struct {
		Action       string              `json:"action"`
		DraftID      string              `json:"draft_id,omitempty"`
		IntakeID     string              `json:"intake_id"`
		FamilyID     string              `json:"family_id"`
		ColourCode   string              `json:"colour_code,omitempty"`
		BundleNo     int                 `json:"bundle_no"`
		SewingLineID string              `json:"sewing_line_id"`
		PiecesIssued int                 `json:"pieces_issued"`
		SubBundles   []sop2.SubBundle    `json:"sub_bundles"`
		Marriage     []sop2.MarriagePair `json:"marriage"`
		Scanned      []string            `json:"scanned"`
		Reason       string              `json:"reason"`
		ActorNote    string              `json:"actor_note"`
	}
	if !sop2Decode(w, r, &in) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "DB unavailable", 503)
		return
	}
	defer tx.Rollback()
	actor, authOK := s.sop2AuthorizeTx(ctx, tx, w, r, tenant, "cutting.release", "cutting_master", "SOP2_BUNDLE_ISSUES_V1", in.ActorNote)
	if !authOK {
		return
	}
	in.ActorNote = actor

	if in.Action == "ISSUE" {
		audit, err := sop2.VerifyFamily(in.SubBundles, in.Marriage, in.Scanned)
		marriageConfirmed := true
		if cutDraftUUID.MatchString(in.DraftID) && len(in.Marriage) > 0 {
			var confirmedEdges int
			_ = tx.QueryRowContext(ctx, `
				SELECT COUNT(*)::int FROM cut_sop2_marriage_edges_v46
				WHERE tenant_id=$1 AND draft_id=$2::uuid AND family_key=$3`,
				tenant, in.DraftID, in.FamilyID).Scan(&confirmedEdges)
			marriageConfirmed = confirmedEdges >= len(in.Marriage)
		}
		if err != nil || !audit.Complete || !audit.ValidMarriage || !marriageConfirmed {
			reason := "INCOMPLETE_BUNDLE_OR_UNCONFIRMED_MARRIAGE"
			if err != nil {
				reason = err.Error()
			} else if len(audit.Problems) > 0 {
				reason = strings.Join(audit.Problems, ",")
			} else if !marriageConfirmed {
				reason = "MARRIAGE_NOT_CONFIRMED_AT_BUNDLING_DESK"
			}
			_, _ = tx.ExecContext(ctx, `
				INSERT INTO cut_sop2_bundle_issues_v54(
					tenant_id, intake_id, family_id, bundle_no, sewing_line_id, pieces_issued, event_kind, reason, actor_id
				) VALUES($1,$2,$3,$4,$5,$6,'BLOCKED',$7,$8)`,
				tenant, in.IntakeID, in.FamilyID, in.BundleNo, in.SewingLineID, maxInt(in.PiecesIssued, 1), reason, in.ActorNote)
			_ = tx.Commit()
			docJSON(w, 409, map[string]any{"error": "BUNDLE_ISSUE_BLOCKED", "reason": reason, "audit": audit})
			return
		}
	}

	kind := map[string]string{"ISSUE": "ISSUED", "DISPUTE": "DISPUTED", "RECTIFY": "RECTIFIED"}[in.Action]
	if kind == "" {
		docJSON(w, 400, map[string]string{"error": "INVALID_BUNDLE_ISSUE_ACTION"})
		return
	}
	var id string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO cut_sop2_bundle_issues_v54(
			tenant_id, intake_id, family_id, bundle_no, sewing_line_id, pieces_issued, event_kind, reason, actor_id
		) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)
		RETURNING id::text`,
		tenant, in.IntakeID, in.FamilyID, in.BundleNo, in.SewingLineID, in.PiecesIssued, kind, in.Reason, in.ActorNote).Scan(&id)
	if err != nil {
		http.Error(w, "Bundle issue event failed", 503)
		return
	}

	// §8: Automatically update sewing line's cut stock on ISSUED, and reverse on DISPUTED
	colour := nonEmptyOr(in.ColourCode, "ALL")
	if kind == "ISSUED" {
		_, _ = tx.ExecContext(ctx, `
			INSERT INTO cut_sop2_line_stock_v55(tenant_id, line_id, intake_id, colour_code, available_pcs, updated_by)
			VALUES($1,$2,$3,$4,$5,$6)
			ON CONFLICT (tenant_id, line_id, intake_id, colour_code) DO UPDATE SET
				available_pcs = cut_sop2_line_stock_v55.available_pcs + EXCLUDED.available_pcs,
				updated_by = EXCLUDED.updated_by, updated_at = now()`,
			tenant, in.SewingLineID, in.IntakeID, colour, in.PiecesIssued, in.ActorNote)
	} else if kind == "DISPUTED" {
		_, _ = tx.ExecContext(ctx, `
			UPDATE cut_sop2_line_stock_v55
			SET available_pcs = GREATEST(0, available_pcs - $5), updated_by = $6, updated_at = now()
			WHERE tenant_id=$1 AND line_id=$2 AND intake_id=$3 AND colour_code=$4`,
			tenant, in.SewingLineID, in.IntakeID, colour, in.PiecesIssued, in.ActorNote)
	}

	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", 503)
		return
	}
	docJSON(w, 201, map[string]any{"id": id, "event_kind": kind, "bundle_no": in.BundleNo})
}

func (s *EdgeServer) handleSOP2Recuts(w http.ResponseWriter, r *http.Request) {
	if !sop2RequirePOST(w, r) {
		return
	}
	tenant, ok := sop2Ready(s, w)
	if !ok {
		return
	}
	var in struct {
		IntakeID      string            `json:"intake_id"`
		SubBundleCode string            `json:"sub_bundle_code"`
		GarmentNo     int64             `json:"garment_no"`
		PartCode      string            `json:"part_code"`
		Recut         sop2.RecutRequest `json:"recut"`
		ActorNote     string            `json:"actor_note"`
	}
	if !sop2Decode(w, r, &in) {
		return
	}
	if err := sop2.ValidateRecut(in.Recut); err != nil {
		docJSON(w, 422, map[string]string{"error": err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "DB unavailable", 503)
		return
	}
	defer tx.Rollback()
	actor, authOK := s.sop2AuthorizeTx(ctx, tx, w, r, tenant, "cutting.release", "cutting_master", "SOP2_RECUTS_V1", in.ActorNote)
	if !authOK {
		return
	}
	in.ActorNote = actor

	var id string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO cut_sop2_recuts_v54(
			tenant_id, intake_id, sub_bundle_code, garment_no, part_code,
			original_roll_id, reserve_roll_id, shade, used_mm, approved_by
		) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		RETURNING id::text`,
		tenant, in.IntakeID, in.SubBundleCode, in.GarmentNo, in.PartCode,
		in.Recut.OriginalRollID, in.Recut.ReserveRollID, in.Recut.OriginalShade, in.Recut.NeededMM, in.ActorNote).Scan(&id)
	if err != nil {
		http.Error(w, "Recut approval save failed", 503)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", 503)
		return
	}
	docJSON(w, 201, map[string]any{"id": id, "garment_no": in.GarmentNo, "same_roll_verified": true})
}

func (s *EdgeServer) handleSOP2PersistReconcile(w http.ResponseWriter, r *http.Request) {
	if !sop2RequirePOST(w, r) {
		return
	}
	tenant, ok := sop2Ready(s, w)
	if !ok {
		return
	}
	var in struct {
		IntakeID   string             `json:"intake_id"`
		CutNo      int                `json:"cut_no"`
		SpreadID   string             `json:"spread_id,omitempty"`
		RequestKey string             `json:"request_key"`
		Balance    sop2.FabricBalance `json:"balance"`
		ActorNote  string             `json:"actor_note"`
	}
	if !sop2Decode(w, r, &in) {
		return
	}
	rec, err := sop2.ReconcileFabric(in.Balance)
	if err != nil {
		docJSON(w, 422, map[string]string{"error": err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "DB unavailable", 503)
		return
	}
	defer tx.Rollback()
	actor, authOK := s.sop2AuthorizeTx(ctx, tx, w, r, tenant, "cutting.release", "cutting_master", "SOP2_RECONCILE_V1", in.ActorNote)
	if !authOK {
		return
	}
	in.ActorNote = actor

	var spreadPtr any
	if cutDraftUUID.MatchString(in.SpreadID) {
		spreadPtr = in.SpreadID
	}
	var id string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO cut_sop2_material_reconciliations_v46(
			tenant_id, spread_id, intake_id, cut_no, issued_mm, plies_mm, reserve_used_mm,
			short_lays_mm, reserve_returned_mm, endbits_mm, defects_mm,
			request_key, actor_note, recorded_by
		) VALUES($1,$2::uuid,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$13)
		RETURNING id::text`,
		tenant, spreadPtr, in.IntakeID, in.CutNo, in.Balance.IssuedMM, in.Balance.PliesMM,
		in.Balance.ReserveUsedMM, in.Balance.ShortLaysMM, in.Balance.ReserveReturnedMM,
		in.Balance.EndBitsMM, in.Balance.DefectCutoutsMM, in.RequestKey, in.ActorNote).Scan(&id)
	if err != nil {
		http.Error(w, "Reconciliation persist failed", 503)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", 503)
		return
	}
	docJSON(w, 201, map[string]any{"id": id, "reconciliation": rec})
}

func (s *EdgeServer) handleSOP2ChangeRequests(w http.ResponseWriter, r *http.Request) {
	if !sop2RequirePOST(w, r) {
		return
	}
	tenant, ok := sop2Ready(s, w)
	if !ok {
		return
	}
	var in struct {
		Action          string   `json:"action"`
		ChangeRequestID string   `json:"change_request_id,omitempty"`
		IntakeID        string   `json:"intake_id"`
		PlanKind        string   `json:"plan_kind"`
		TargetRef       string   `json:"target_ref"`
		Reason          string   `json:"reason"`
		Impact          any      `json:"impact"`
		AffectedRoles   []string `json:"affected_roles"`
		ProposedPayload any      `json:"proposed_payload"`
		ApproverRole    string   `json:"approver_role,omitempty"`
		Decision        string   `json:"decision,omitempty"`
		RequestKey      string   `json:"request_key"`
		ActorNote       string   `json:"actor_note"`
	}
	if !sop2Decode(w, r, &in) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "DB unavailable", 503)
		return
	}
	defer tx.Rollback()
	actor, authOK := s.sop2AuthorizeTx(ctx, tx, w, r, tenant, "cutting.release", in.ApproverRole, "SOP2_CHANGE_REQUEST_V1", in.ActorNote)
	if !authOK {
		return
	}
	in.ActorNote = actor

	if in.Action == "RAISE" {
		if len(in.AffectedRoles) == 0 || len(strings.TrimSpace(in.Reason)) < 12 {
			docJSON(w, 400, map[string]string{"error": "CHANGE_REQUEST_REQUIRES_AFFECTED_ROLES_AND_REASON"})
			return
		}
		imp, _ := json.Marshal(in.Impact)
		roles, _ := json.Marshal(in.AffectedRoles)
		prop, _ := json.Marshal(in.ProposedPayload)
		h := sop2Hash(in.ProposedPayload)
		var id string
		err = tx.QueryRowContext(ctx, `
			INSERT INTO cut_sop2_change_requests_v46(
				tenant_id, intake_id, plan_kind, resource_type, target_ref, resource_id,
				reason, reason_code, impact, affected_roles, required_roles,
				proposed_payload, proposed_payload_sha256, status, request_key, requested_by
			) VALUES($1,$2,$3,$3,$4,$4,$5,$5,$6::jsonb,$7::jsonb,$7::jsonb,$8::jsonb,$9,'PENDING',$10,$11)
			RETURNING id::text`,
			tenant, in.IntakeID, in.PlanKind, in.TargetRef, in.Reason,
			string(imp), string(roles), string(prop), h, in.RequestKey, in.ActorNote).Scan(&id)
		if err != nil {
			http.Error(w, "Change request insert failed", 503)
			return
		}
		if err = tx.Commit(); err != nil {
			http.Error(w, "Commit failed", 503)
			return
		}
		docJSON(w, 201, map[string]any{"id": id, "status": "PENDING", "affected_roles": in.AffectedRoles})
		return
	}

	if in.Action == "APPROVE" {
		if !cutDraftUUID.MatchString(in.ChangeRequestID) || (in.Decision != "APPROVED" && in.Decision != "REJECTED") {
			docJSON(w, 400, map[string]string{"error": "CHANGE_APPROVAL_INVALID"})
			return
		}
		var rolesRaw []byte
		err = tx.QueryRowContext(ctx, `
			SELECT affected_roles FROM cut_sop2_change_requests_v46
			WHERE tenant_id=$1 AND id=$2::uuid`, tenant, in.ChangeRequestID).Scan(&rolesRaw)
		if err != nil {
			docJSON(w, 404, map[string]string{"error": "CHANGE_REQUEST_NOT_FOUND"})
			return
		}
		proofID := sop2Hash(map[string]any{"cr": in.ChangeRequestID, "role": in.ApproverRole, "actor": in.ActorNote})
		_, err = tx.ExecContext(ctx, `
			INSERT INTO cut_sop2_change_approvals_v46(
				tenant_id, change_id, change_request_id, role, role_code,
				decision, note, actor_subject, approved_by, proof_id
			) VALUES($1, $2::uuid, $2::uuid, $3, $3, $4, $5, $6, $6, $7)`,
			tenant, in.ChangeRequestID, in.ApproverRole, in.Decision, in.Reason, in.ActorNote, proofID)
		if err != nil {
			docJSON(w, 409, map[string]string{"error": "DUPLICATE_ROLE_APPROVAL_OR_DB_ERROR"})
			return
		}
		var required []string
		_ = json.Unmarshal(rolesRaw, &required)
		var approvedCount int
		_ = tx.QueryRowContext(ctx, `
			SELECT COUNT(DISTINCT role_code)::int
			FROM cut_sop2_change_approvals_v46
			WHERE tenant_id=$1 AND change_request_id=$2::uuid AND decision='APPROVED'`,
			tenant, in.ChangeRequestID).Scan(&approvedCount)
		allApproved := in.Decision == "APPROVED" && approvedCount >= len(required)
		newStatus := "PENDING"
		if in.Decision == "REJECTED" {
			newStatus = "REJECTED"
		} else if allApproved {
			newStatus = "APPROVED"
		}
		_, _ = tx.ExecContext(ctx, `
			UPDATE cut_sop2_change_requests_v46 SET status=$3
			WHERE tenant_id=$1 AND id=$2::uuid`, tenant, in.ChangeRequestID, newStatus)
		if err = tx.Commit(); err != nil {
			http.Error(w, "Commit failed", 503)
			return
		}
		docJSON(w, 200, map[string]any{
			"change_request_id": in.ChangeRequestID,
			"status":            newStatus,
			"approved_roles":    approvedCount,
			"required_roles":    len(required),
			"all_approved":      allApproved,
		})
		return
	}
	docJSON(w, 400, map[string]string{"error": "INVALID_CHANGE_REQUEST_ACTION"})
}

// handleSOP2SewingPlanChanged implements §9.3: auto-flags affected cut plans and opens change control.
func (s *EdgeServer) handleSOP2SewingPlanChanged(w http.ResponseWriter, r *http.Request) {
	if !sop2RequirePOST(w, r) {
		return
	}
	tenant, ok := sop2Ready(s, w)
	if !ok {
		return
	}
	var in struct {
		IntakeID      string   `json:"intake_id"`
		RequestKey    string   `json:"request_key"`
		Reason        string   `json:"reason"`
		AffectedRoles []string `json:"affected_roles"`
		ActorNote     string   `json:"actor_note"`
	}
	if !sop2Decode(w, r, &in) {
		return
	}
	if !passportID.MatchString(in.IntakeID) || !storesRequestKey.MatchString(in.RequestKey) || len(strings.TrimSpace(in.Reason)) < 12 {
		docJSON(w, 400, map[string]string{"error": "SEWING_CHANGE_CASCADE_INVALID"})
		return
	}
	roles := in.AffectedRoles
	if len(roles) == 0 {
		roles = []string{"cutting", "planning", "sewing", "finishing", "packing"}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "DB unavailable", 503)
		return
	}
	defer tx.Rollback()
	actor, authOK := s.sop2AuthorizeTx(ctx, tx, w, r, tenant, "planning.approve", "planning_lead", "SOP2_SEWING_PLAN_CHANGED_V1", in.ActorNote)
	if !authOK {
		return
	}
	in.ActorNote = actor

	rolesJSON, _ := json.Marshal(roles)
	h := sop2Hash(in)
	var id string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO cut_sop2_change_requests_v46(
			tenant_id, intake_id, plan_kind, resource_type, target_ref, resource_id,
			reason, reason_code, affected_roles, required_roles,
			proposed_payload_sha256, status, request_key, requested_by
		) VALUES($1,$2,'SEWING_PLAN','SEWING_PLAN',$2,$2,$3,'SEWING_PLAN_CHANGED',$4::jsonb,$4::jsonb,$5,'PENDING',$6,$7)
		RETURNING id::text`,
		tenant, in.IntakeID, in.Reason, string(rolesJSON), h, in.RequestKey, nonEmptyOr(in.ActorNote, "planning_system")).Scan(&id)
	if err != nil {
		http.Error(w, "Sewing change cascade insert failed", 503)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", 503)
		return
	}
	docJSON(w, 201, map[string]any{"change_request_id": id, "intake_id": in.IntakeID, "status": "PENDING", "affected_roles": roles})
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
