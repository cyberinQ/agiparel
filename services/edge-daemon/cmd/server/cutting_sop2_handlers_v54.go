// Author: Sunil Jain, CyberinQ LLC, 2026-11-28 — End-to-end Cut-SOP-2 (§3-§10) handlers.
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/cyberinq/agiparel/services/edge-daemon/internal/cutting"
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

	dbRoll, decision, err := cutting.LookupRollInspection(ctx, tx, tenant, in.InspectionID)
	if errors.Is(err, cutting.ErrNotFound) || dbRoll != in.RollID {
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
	id, err := cutting.InsertRollOverride(ctx, tx, tenant, in.InspectionID, in.RollID, in.ActorNote, in.Reason)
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
		if !cutting.IsRollApprovedForCut(ctx, tx, tenant, a.RollID) {
			docJSON(w, 409, map[string]string{"error": "UNINSPECTED_OR_REJECTED_SHELL_ROLL:" + a.RollID})
			return
		}
		if err = cutting.InsertRollAllocation(ctx, tx, tenant, in.IntakeID, in.CutSeq, in.Shade, in.UsableWidth, a, in.ActorNote); err != nil {
			docJSON(w, 409, map[string]string{"error": "ROLL_ALLOCATION_DB_CONFLICT"})
			return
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

	lastVer := cutting.MaxStyleSettingsVersion(ctx, tx, tenant, in.StyleCode)
	if lastVer > 0 && (!cutDraftUUID.MatchString(in.ChangeRequestID) || !cutting.IsChangeRequestApproved(ctx, tx, tenant, in.ChangeRequestID)) {
		docJSON(w, 409, map[string]string{"error": "FROZEN_STYLE_LEAD_TIME_REQUIRES_APPROVED_CHANGE_REQUEST"})
		return
	}
	var crPtr any
	if in.ChangeRequestID != "" {
		crPtr = in.ChangeRequestID
	}
	id, err := cutting.InsertStyleSettings(ctx, tx, tenant, cutting.StyleSettingsInsert{
		StyleCode: in.StyleCode, Version: lastVer + 1, LeadDays: in.LeadDays,
		LeadBreakdown: in.LeadBreakdown, MarriageTemplate: in.MarriageTemplate,
		UncardedSmallParts: in.UncardedSmallParts, OutsideProcessParts: in.OutsideProcessParts,
		ChangeRequestID: crPtr, SetBy: in.ActorNote,
	})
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

	targetID, targetVer, err := cutting.LatestTargetVersion(ctx, tx, tenant, in.IntakeID)
	if errors.Is(err, cutting.ErrNotFound) {
		docJSON(w, 409, map[string]string{"error": "PO_TARGETS_MUST_BE_FROZEN_FIRST"})
		return
	}
	if err != nil {
		http.Error(w, "Target lookup failed", 503)
		return
	}
	lastPlanVer := cutting.MaxCutPlanVersion(ctx, tx, tenant, in.IntakeID)
	if lastPlanVer > 0 && (!cutDraftUUID.MatchString(in.ChangeRequestID) || !cutting.IsChangeRequestApproved(ctx, tx, tenant, in.ChangeRequestID)) {
		docJSON(w, 409, map[string]string{"error": "FROZEN_CUT_PLAN_CHANGE_REQUIRES_APPROVED_CHANGE_REQUEST"})
		return
	}

	frozenTargets, requiredColours, err := cutting.LoadFrozenTargetSKUs(ctx, tx, tenant, targetID)
	if err != nil {
		http.Error(w, "Target SKU query failed", 503)
		return
	}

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
			ColourCode: c.ColourCode, CutSeq: c.CutSeq, Plies: c.Plies,
			BundleMinPcs: c.BundleMinPcs, BundleMaxPcs: c.BundleMaxPcs, OrderedSizesL2R: c.OrderedSizesL2R,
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
	bundleRows := make([]cutting.BundleAllocationRow, 0, len(allocs))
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
		bundleRows = append(bundleRows, cutting.BundleAllocationRow{
			IntakeID: in.IntakeID, PlanVersion: nextPlanVer, CutSeq: a.CutSeq,
			ColourCode: a.ColourCode, MarkerPosition: a.MarkerPosition, SizeCode: a.SizeCode,
			BundleNo: a.BundleNo, PlyStart: a.PlyStart, PlyEnd: a.PlyEnd,
			GarmentStart: a.GarmentStart, GarmentEnd: a.GarmentEnd, QuantityPcs: a.Quantity,
		})
	}

	cutRows := make([]cutting.PlanCutRow, 0, len(in.Cuts))
	for _, c := range in.Cuts {
		sp := spans[c.CutSeq]
		cutRows = append(cutRows, cutting.PlanCutRow{
			IntakeID: in.IntakeID, TargetVersion: targetVer, PlanVersion: nextPlanVer,
			ColourCode: c.ColourCode, CutSeq: c.CutSeq, MarkerID: c.MarkerID,
			MarkerLengthMM: c.MarkerLengthMM, UsableWidthMM: c.UsableWidthMM,
			OrderedSizesL2R: c.OrderedSizesL2R, Plies: c.Plies,
			BundleMinPcs: c.BundleMinPcs, BundleMaxPcs: c.BundleMaxPcs,
			ReserveLengthMM: c.ReserveLengthMM, GarmentStart: sp.gStart, GarmentEnd: sp.gEnd,
			BundleStart: sp.bStart, BundleEnd: sp.bEnd, ChangeRequestID: crPtr, FrozenBy: in.ActorNote,
		})
	}
	if err = cutting.InsertCutPlanAndBundles(ctx, tx, tenant, cutRows, bundleRows); err != nil {
		http.Error(w, "Cut plan insert failed", 503)
		return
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

	id, ver, err := cutting.InsertFrozenSchedule(ctx, tx, tenant, cutting.ScheduleInsert{
		PlanDate: in.PlanDate, SewingPlanVersion: in.SewingPlanVersion, StyleLeadVersion: in.StyleLeadVersion,
		DailyCapacityPcs: in.DailyCapacityPcs, Items: in.Items, Hash: sop2Hash(in),
		RequestKey: in.RequestKey, ActorNote: in.ActorNote,
	})
	if err != nil {
		http.Error(w, "Daily schedule freeze failed", 503)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", 503)
		return
	}
	docJSON(w, 201, map[string]any{"id": id, "plan_date": in.PlanDate, "version": ver, "frozen": true})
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

	if latestStatus, found := cutting.LatestNFCCardStatus(ctx, tx, tenant, in.NFCUID); found &&
		(latestStatus == "FAULTY" || ((in.Action == "LINK" || in.Action == "REPLACE_FAULTY") && latestStatus != "AVAILABLE" && latestStatus != "RETURNED_TO_CUTTING")) {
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
		if err = cutting.MarkNFCCardFaulty(ctx, tx, tenant, in.ReplacedUID, in.SubBundleCode, in.ActorNote); err != nil {
			http.Error(w, "Faulty card log failed", 503)
			return
		}
	}
	id, err := cutting.InsertNFCPoolEvent(ctx, tx, tenant, in.NFCUID, nextStatus, in.SubBundleCode, in.ReplacedUID, in.LineID, in.ChallanNo, in.ActorNote)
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

	id, deltaCards, deltaUHF, err := cutting.InsertNFCHandover(ctx, tx, tenant, in.LineID, in.IssuedCards, in.ReturnedCards, in.IssuedUHF, in.ReturnedUHF, in.LineHandoverBy, in.CuttingReceiverBy)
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
		if err = cutting.InsertMarriageEdge(ctx, tx, tenant, in.DraftID, a, b, in.FamilyKey); err != nil {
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

	label1, err := cutting.FindBoundSubBundle(ctx, tx, tenant, in.FirstNFCUID)
	if err != nil {
		docJSON(w, 409, map[string]string{"error": "FIRST_CARD_NOT_BOUND"})
		return
	}
	label2, err := cutting.FindBoundSubBundle(ctx, tx, tenant, in.SecondNFCUID)
	if err != nil {
		docJSON(w, 409, map[string]string{"error": "SECOND_CARD_NOT_BOUND"})
		return
	}
	a, b := label1, label2
	if a > b {
		a, b = b, a
	}
	if !cutting.IsMarriageEdgeConfirmed(ctx, tx, tenant, in.DraftID, a, b) {
		docJSON(w, 409, map[string]string{"error": "MARRIAGE_NOT_CONFIRMED_OR_WRONG_FAMILY"})
		return
	}
	if err = cutting.ReleaseNFCCardToBox(ctx, tx, tenant, in.SecondNFCUID, label2, in.ActorNote); err != nil {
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

	if err = cutting.UpsertLineStockMin(ctx, tx, tenant, in.LineID, in.IntakeID, nonEmptyOr(in.ColourCode, "ALL"), in.MinStockPcs, in.ActorNote); err != nil {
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
			marriageConfirmed = cutting.CountConfirmedMarriageEdges(ctx, tx, tenant, in.DraftID, in.FamilyID) >= len(in.Marriage)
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
			_, _ = cutting.InsertBundleIssueEvent(ctx, tx, tenant, in.IntakeID, in.FamilyID, in.BundleNo, in.SewingLineID, maxInt(in.PiecesIssued, 1), "BLOCKED", reason, in.ActorNote)
			_ = tx.Commit()
			docJSON(w, 409, map[string]any{"error": "BUNDLE_ISSUE_BLOCKED", "reason": reason, "audit": audit})
			return
		}
	}

	if in.Action == "DISPUTE" && strings.TrimSpace(in.Reason) == "" {
		docJSON(w, 400, map[string]string{"error": "DISPUTE_REASON_REQUIRED"})
		return
	}
	kind := map[string]string{"ISSUE": "ISSUED", "DISPUTE": "DISPUTED", "RECTIFY": "RECTIFIED"}[in.Action]
	if kind == "" {
		docJSON(w, 400, map[string]string{"error": "INVALID_BUNDLE_ISSUE_ACTION"})
		return
	}
	id, err := cutting.InsertBundleIssueEvent(ctx, tx, tenant, in.IntakeID, in.FamilyID, in.BundleNo, in.SewingLineID, in.PiecesIssued, kind, in.Reason, in.ActorNote)
	if err != nil {
		http.Error(w, "Bundle issue event failed", 503)
		return
	}
	cutting.AdjustLineStockOnBundleEvent(ctx, tx, tenant, in.SewingLineID, in.IntakeID, nonEmptyOr(in.ColourCode, "ALL"), in.PiecesIssued, kind, in.ActorNote)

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

	id, err := cutting.InsertRecutApproval(ctx, tx, tenant, in.IntakeID, in.SubBundleCode, in.GarmentNo, in.PartCode, in.Recut, in.ActorNote)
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
	id, err := cutting.InsertMaterialReconciliation(ctx, tx, tenant, spreadPtr, in.IntakeID, in.CutNo, in.Balance, in.RequestKey, in.ActorNote)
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
		id, err := cutting.InsertChangeRequest(ctx, tx, tenant, cutting.ChangeRequestInsert{
			IntakeID: in.IntakeID, PlanKind: in.PlanKind, TargetRef: in.TargetRef, Reason: in.Reason,
			Impact: in.Impact, AffectedRoles: in.AffectedRoles, ProposedPayload: in.ProposedPayload,
			PayloadHash: sop2Hash(in.ProposedPayload), RequestKey: in.RequestKey, RequestedBy: in.ActorNote,
		})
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
		required, err := cutting.LoadChangeRequestRoles(ctx, tx, tenant, in.ChangeRequestID)
		if err != nil {
			docJSON(w, 404, map[string]string{"error": "CHANGE_REQUEST_NOT_FOUND"})
			return
		}
		roleAllowed := false
		for _, rRole := range required {
			if strings.EqualFold(strings.TrimSpace(rRole), strings.TrimSpace(in.ApproverRole)) {
				roleAllowed = true
				break
			}
		}
		if !roleAllowed {
			docJSON(w, 403, map[string]string{"error": "APPROVER_ROLE_NOT_IN_AFFECTED_DEPARTMENTS"})
			return
		}
		proofID := sop2Hash(map[string]any{"cr": in.ChangeRequestID, "role": in.ApproverRole, "actor": in.ActorNote})
		approvedCount, err := cutting.RecordChangeApproval(ctx, tx, tenant, in.ChangeRequestID, in.ApproverRole, in.Decision, in.Reason, in.ActorNote, proofID)
		if err != nil {
			docJSON(w, 409, map[string]string{"error": "DUPLICATE_ROLE_APPROVAL_OR_DB_ERROR"})
			return
		}
		allApproved := in.Decision == "APPROVED" && approvedCount >= len(required)
		newStatus := "PENDING"
		if in.Decision == "REJECTED" {
			newStatus = "REJECTED"
		} else if allApproved {
			newStatus = "APPROVED"
		}
		cutting.UpdateChangeRequestStatus(ctx, tx, tenant, in.ChangeRequestID, newStatus)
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

	id, err := cutting.InsertSewingPlanChangeCascade(ctx, tx, tenant, in.IntakeID, in.Reason, roles, sop2Hash(in), in.RequestKey, nonEmptyOr(in.ActorNote, "planning_system"))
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
