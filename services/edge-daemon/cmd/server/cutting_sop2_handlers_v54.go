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
	planInputs := make([]sop2.PlannedCutInput, 0, len(in.Cuts))
	for _, c := range in.Cuts {
		if len(c.OrderedSizesL2R) == 0 || c.Plies < 1 || c.MarkerLengthMM <= 0 || c.UsableWidthMM <= 0 {
			docJSON(w, 422, map[string]string{"error": "CUT_PLAN_ENTRY_INVALID"})
			return
		}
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

	var ver int
	_ = tx.QueryRowContext(ctx, `
		SELECT COALESCE(MAX(version), 0)
		FROM cut_sop2_schedule_versions_v46
		WHERE tenant_id=$1 AND plan_date=$2::date`, tenant, in.PlanDate).Scan(&ver)
	itemsRaw, _ := json.Marshal(in.Items)
	h := sop2Hash(in)
	var id string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO cut_sop2_schedule_versions_v46(
			tenant_id, plan_date, version, sewing_plan_version, style_lead_version,
			daily_capacity_minutes, items, request_key, request_sha256, actor_note
		) VALUES($1, $2::date, $3, $4, $5, $6, $7::jsonb, $8, $9, $10)
		RETURNING id::text`,
		tenant, in.PlanDate, ver+1, in.SewingPlanVersion, in.StyleLeadVersion,
		in.DailyCapacityPcs, string(itemsRaw), in.RequestKey, h, in.ActorNote).Scan(&id)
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
		IntakeID     string              `json:"intake_id"`
		FamilyID     string              `json:"family_id"`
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

	if in.Action == "ISSUE" {
		audit, err := sop2.VerifyFamily(in.SubBundles, in.Marriage, in.Scanned)
		if err != nil || !audit.Complete || !audit.ValidMarriage {
			reason := "INCOMPLETE_BUNDLE_OR_UNCONFIRMED_MARRIAGE"
			if err != nil {
				reason = err.Error()
			} else if len(audit.Problems) > 0 {
				reason = strings.Join(audit.Problems, ",")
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

	var id string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO cut_sop2_material_reconciliations_v46(
			tenant_id, intake_id, cut_no, issued_mm, plies_mm, reserve_used_mm,
			reserve_returned_mm, end_bits_mm, defect_cutouts_mm, difference_mm, balanced,
			request_key, actor_note
		) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
		RETURNING id::text`,
		tenant, in.IntakeID, in.CutNo, in.Balance.IssuedMM, in.Balance.PliesMM, in.Balance.ReserveUsedMM,
		in.Balance.ReserveReturnedMM, in.Balance.EndBitsMM, in.Balance.DefectCutoutsMM,
		rec.DifferenceMM, rec.Balanced, in.RequestKey, in.ActorNote).Scan(&id)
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

	if in.Action == "RAISE" {
		if len(in.AffectedRoles) == 0 || len(strings.TrimSpace(in.Reason)) < 12 {
			docJSON(w, 400, map[string]string{"error": "CHANGE_REQUEST_REQUIRES_AFFECTED_ROLES_AND_REASON"})
			return
		}
		imp, _ := json.Marshal(in.Impact)
		roles, _ := json.Marshal(in.AffectedRoles)
		prop, _ := json.Marshal(in.ProposedPayload)
		var id string
		err = tx.QueryRowContext(ctx, `
			INSERT INTO cut_sop2_change_requests_v46(
				tenant_id, intake_id, plan_kind, target_ref, reason, impact,
				affected_roles, proposed_payload, status, request_key, requested_by
			) VALUES($1,$2,$3,$4,$5,$6::jsonb,$7::jsonb,$8::jsonb,'PENDING',$9,$10)
			RETURNING id::text`,
			tenant, in.IntakeID, in.PlanKind, in.TargetRef, in.Reason,
			string(imp), string(roles), string(prop), in.RequestKey, in.ActorNote).Scan(&id)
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
		_, err = tx.ExecContext(ctx, `
			INSERT INTO cut_sop2_change_approvals_v46(
				tenant_id, change_request_id, role_code, decision, note, approved_by
			) VALUES($1, $2::uuid, $3, $4, $5, $6)`,
			tenant, in.ChangeRequestID, in.ApproverRole, in.Decision, in.Reason, in.ActorNote)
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
		if err = tx.Commit(); err != nil {
			http.Error(w, "Commit failed", 503)
			return
		}
		docJSON(w, 200, map[string]any{
			"change_request_id": in.ChangeRequestID,
			"approved_roles":    approvedCount,
			"required_roles":    len(required),
			"all_approved":      allApproved,
		})
		return
	}
	docJSON(w, 400, map[string]string{"error": "INVALID_CHANGE_REQUEST_ACTION"})
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
