// Author: Sunil Jain, CyberinQ LLC
// Domain repository for Cut-SOP-2 (§3-§10) floor execution: roll overrides/allocations,
// style settings, frozen cut plans, daily schedules, NFC pool/handovers, marriages,
// bundle issues, line stock, recuts, 5-way reconciliations, and change control.
package cutting

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/cyberinq/agiparel/services/edge-daemon/pkg/cutting/sop2"
)

func LookupRollInspection(ctx context.Context, tx *sql.Tx, tenant, inspectionID string) (string, string, error) {
	var dbRoll, decision string
	err := tx.QueryRowContext(ctx, `
		SELECT roll_id, decision
		FROM cut_sop2_roll_inspections_v46
		WHERE tenant_id=$1 AND id=$2::uuid`, tenant, inspectionID).Scan(&dbRoll, &decision)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", ErrNotFound
	}
	return dbRoll, decision, err
}

func InsertRollOverride(ctx context.Context, tx *sql.Tx, tenant, inspectionID, rollID, acceptedBy, reason string) (string, error) {
	var id string
	err := tx.QueryRowContext(ctx, `
		INSERT INTO cut_sop2_roll_overrides_v54(tenant_id, inspection_id, roll_id, accepted_by, reason)
		VALUES($1, $2::uuid, $3, $4, $5)
		RETURNING id::text`, tenant, inspectionID, rollID, acceptedBy, reason).Scan(&id)
	return id, err
}

func IsRollApprovedForCut(ctx context.Context, tx *sql.Tx, tenant, rollID string) bool {
	var approved bool
	_ = tx.QueryRowContext(ctx, `
		SELECT (
			latest.decision IN ('PASS','ACCEPTED')
			OR EXISTS(
				SELECT 1 FROM cut_sop2_roll_overrides_v54 o
				WHERE o.tenant_id=latest.tenant_id AND o.inspection_id=latest.id
			)
		)
		FROM (
			SELECT id, tenant_id, decision
			FROM cut_sop2_roll_inspections_v46
			WHERE tenant_id=$1 AND roll_id=$2
			ORDER BY created_at DESC
			LIMIT 1
		) latest`, tenant, rollID).Scan(&approved)
	return approved
}

func IsChangeRequestApproved(ctx context.Context, tx *sql.Tx, tenant, changeRequestID string) bool {
	var ok bool
	_ = tx.QueryRowContext(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM cut_sop2_change_requests_v46
			WHERE tenant_id=$1 AND id=$2::uuid AND status='APPROVED'
		)`, tenant, changeRequestID).Scan(&ok)
	return ok
}

func InsertRollAllocation(ctx context.Context, tx *sql.Tx, tenant, intakeID string, cutSeq int, shade string, usableWidth int64, a sop2.RollAssignment, actor string) error {
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO cut_sop2_roll_allocations_v54(
			tenant_id, intake_id, cut_seq, roll_id, shade, usable_width_mm,
			allocated_plies, fabric_mm, reserve_mm, end_bit_mm, allocated_by
		) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		tenant, intakeID, cutSeq, a.RollID, shade, usableWidth,
		a.Plies, a.FabricMM, a.ReservedMM, a.EndBitMM, actor); err != nil {
		return err
	}
	totalRemnantMM := a.ReservedMM + a.EndBitMM
	if totalRemnantMM > 0 {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO cut_sop2_remnants_v54(
				tenant_id, roll_id, shade, remnant_kind, length_mm, disposition, target_cut_seq, recorded_by
			) VALUES($1,$2,$3,'RESERVE',$4,'HELD_FOR_RECUT',$5,$6)`,
			tenant, a.RollID, shade, totalRemnantMM, cutSeq, actor); err != nil {
			return err
		}
	}
	return nil
}

func MaxStyleSettingsVersion(ctx context.Context, tx *sql.Tx, tenant, styleCode string) int {
	var lastVer int
	_ = tx.QueryRowContext(ctx, `
		SELECT COALESCE(MAX(version), 0)
		FROM cut_sop2_style_settings_v54
		WHERE tenant_id=$1 AND style_code=$2`, tenant, styleCode).Scan(&lastVer)
	return lastVer
}

type StyleSettingsInsert struct {
	StyleCode           string
	Version             int
	LeadDays            int
	LeadBreakdown       any
	MarriageTemplate    any
	UncardedSmallParts  any
	OutsideProcessParts any
	ChangeRequestID     any
	SetBy               string
}

func InsertStyleSettings(ctx context.Context, tx *sql.Tx, tenant string, in StyleSettingsInsert) (string, error) {
	bd, _ := json.Marshal(in.LeadBreakdown)
	mt, _ := json.Marshal(in.MarriageTemplate)
	uc, _ := json.Marshal(in.UncardedSmallParts)
	op, _ := json.Marshal(in.OutsideProcessParts)
	var id string
	err := tx.QueryRowContext(ctx, `
		INSERT INTO cut_sop2_style_settings_v54(
			tenant_id, style_code, version, lead_days, lead_breakdown,
			marriage_template, uncarded_small_parts, outside_process_parts, change_request_id, set_by
		) VALUES($1, $2, $3, $4, $5::jsonb, $6::jsonb, $7::jsonb, $8::jsonb, $9::uuid, $10)
		RETURNING id::text`,
		tenant, in.StyleCode, in.Version, in.LeadDays, string(bd), string(mt), string(uc), string(op), in.ChangeRequestID, in.SetBy).Scan(&id)
	return id, err
}

func LatestTargetVersion(ctx context.Context, tx *sql.Tx, tenant, intakeID string) (string, int, error) {
	var targetID string
	var targetVer int
	err := tx.QueryRowContext(ctx, `
		SELECT id::text, version
		FROM cut_sop2_target_versions_v46
		WHERE tenant_id=$1 AND intake_id=$2
		ORDER BY version DESC LIMIT 1`, tenant, intakeID).Scan(&targetID, &targetVer)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, ErrNotFound
	}
	return targetID, targetVer, err
}

func MaxCutPlanVersion(ctx context.Context, tx *sql.Tx, tenant, intakeID string) int {
	var lastPlanVer int
	_ = tx.QueryRowContext(ctx, `
		SELECT COALESCE(MAX(plan_version), 0)
		FROM cut_sop2_plan_cuts_v54
		WHERE tenant_id=$1 AND intake_id=$2`, tenant, intakeID).Scan(&lastPlanVer)
	return lastPlanVer
}

func LoadFrozenTargetSKUs(ctx context.Context, tx *sql.Tx, tenant, targetID string) (map[string]int64, map[string]bool, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT color_code, size_code, frozen_target
		FROM cut_sop2_target_skus_v46
		WHERE tenant_id=$1 AND target_id=$2::uuid`, tenant, targetID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	targets := map[string]int64{}
	colours := map[string]bool{}
	for rows.Next() {
		var c, z string
		var qty int64
		if err = rows.Scan(&c, &z, &qty); err != nil {
			return nil, nil, err
		}
		targets[c+"\x00"+z] = qty
		colours[c] = true
	}
	return targets, colours, rows.Err()
}

type PlanCutRow struct {
	IntakeID        string
	TargetVersion   int
	PlanVersion     int
	ColourCode      string
	CutSeq          int
	MarkerID        string
	MarkerLengthMM  int64
	UsableWidthMM   int64
	OrderedSizesL2R []string
	Plies           int
	BundleMinPcs    int
	BundleMaxPcs    int
	ReserveLengthMM int64
	GarmentStart    int64
	GarmentEnd      int64
	BundleStart     int
	BundleEnd       int
	ChangeRequestID any
	FrozenBy        string
}

type BundleAllocationRow struct {
	IntakeID       string
	PlanVersion    int
	CutSeq         int
	ColourCode     string
	MarkerPosition int
	SizeCode       string
	BundleNo       int
	PlyStart       int
	PlyEnd         int
	GarmentStart   int64
	GarmentEnd     int64
	QuantityPcs    int
}

func InsertCutPlanAndBundles(ctx context.Context, tx *sql.Tx, tenant string, cuts []PlanCutRow, bundles []BundleAllocationRow) error {
	for _, c := range cuts {
		posJSON, _ := json.Marshal(c.OrderedSizesL2R)
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO cut_sop2_plan_cuts_v54(
				tenant_id, intake_id, target_version, plan_version, colour_code, cut_seq,
				marker_id, marker_length_mm, usable_width_mm, marker_positions, planned_plies,
				bundle_min_pcs, bundle_max_pcs, reserve_length_mm,
				garment_no_start, garment_no_end, bundle_no_start, bundle_no_end,
				change_request_id, frozen_by
			) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::jsonb,$11,$12,$13,$14,$15,$16,$17,$18,$19::uuid,$20)`,
			tenant, c.IntakeID, c.TargetVersion, c.PlanVersion, c.ColourCode, c.CutSeq,
			c.MarkerID, c.MarkerLengthMM, c.UsableWidthMM, string(posJSON), c.Plies,
			c.BundleMinPcs, c.BundleMaxPcs, c.ReserveLengthMM,
			c.GarmentStart, c.GarmentEnd, c.BundleStart, c.BundleEnd, c.ChangeRequestID, c.FrozenBy); err != nil {
			return err
		}
	}
	for _, a := range bundles {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO cut_sop2_bundle_allocations_v54(
				tenant_id, intake_id, plan_version, cut_seq, colour_code, marker_position,
				size_code, bundle_no, ply_start, ply_end, garment_no_start, garment_no_end, quantity_pcs
			) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
			tenant, a.IntakeID, a.PlanVersion, a.CutSeq, a.ColourCode, a.MarkerPosition,
			a.SizeCode, a.BundleNo, a.PlyStart, a.PlyEnd, a.GarmentStart, a.GarmentEnd, a.QuantityPcs); err != nil {
			return err
		}
	}
	return nil
}

type ScheduleInsert struct {
	PlanDate          string
	SewingPlanVersion string
	StyleLeadVersion  string
	DailyCapacityPcs  int64
	Items             any
	Hash              string
	RequestKey        string
	ActorNote         string
}

func InsertFrozenSchedule(ctx context.Context, tx *sql.Tx, tenant string, in ScheduleInsert) (string, int, error) {
	var ver int
	_ = tx.QueryRowContext(ctx, `
		SELECT COALESCE(MAX(version), 0)
		FROM cut_sop2_schedule_versions_v46
		WHERE tenant_id=$1 AND COALESCE(plan_date, factory_date)=$2::date`, tenant, in.PlanDate).Scan(&ver)
	itemsRaw, _ := json.Marshal(in.Items)
	var id string
	err := tx.QueryRowContext(ctx, `
		INSERT INTO cut_sop2_schedule_versions_v46(
			tenant_id, factory_date, plan_date, version, sewing_plan_version, source_sewing_plan_sha256,
			style_lead_version, daily_capacity_minutes, capacity_snapshot_sha256, accepted_plan, items,
			status, request_key, request_sha256, actor_note, created_by
		) VALUES($1, $2::date, $2::date, $3, $4, $8, $5, $6, $8, $7::jsonb, $7::jsonb, 'FROZEN', $9, $8, $10, $10)
		RETURNING id::text`,
		tenant, in.PlanDate, ver+1, in.SewingPlanVersion, in.StyleLeadVersion,
		in.DailyCapacityPcs, string(itemsRaw), in.Hash, in.RequestKey, in.ActorNote).Scan(&id)
	return id, ver + 1, err
}

func LatestNFCCardStatus(ctx context.Context, tx *sql.Tx, tenant, nfcUID string) (string, bool) {
	var status string
	err := tx.QueryRowContext(ctx, `
		SELECT status FROM cut_sop2_nfc_pool_events_v54
		WHERE tenant_id=$1 AND nfc_uid=$2
		ORDER BY created_at DESC LIMIT 1`, tenant, nfcUID).Scan(&status)
	if err != nil {
		return "", false
	}
	return status, true
}

func MarkNFCCardFaulty(ctx context.Context, tx *sql.Tx, tenant, replacedUID, subBundleCode, actor string) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO cut_sop2_nfc_pool_events_v54(tenant_id, nfc_uid, status, sub_bundle_code, actor_id, note)
		VALUES($1, $2, 'FAULTY', $3, $4, 'Marked faulty during card replacement')`,
		tenant, replacedUID, subBundleCode, actor)
	return err
}

func InsertNFCPoolEvent(ctx context.Context, tx *sql.Tx, tenant, nfcUID, status, subBundleCode, replacedUID, lineID, challanNo, actor string) (string, error) {
	var id string
	err := tx.QueryRowContext(ctx, `
		INSERT INTO cut_sop2_nfc_pool_events_v54(
			tenant_id, nfc_uid, status, sub_bundle_code, replaced_uid, line_id, challan_no, actor_id
		) VALUES($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id::text`,
		tenant, nfcUID, status, subBundleCode, replacedUID, lineID, challanNo, actor).Scan(&id)
	return id, err
}

func InsertNFCHandover(ctx context.Context, tx *sql.Tx, tenant, lineID string, issuedCards, returnedCards, issuedUHF, returnedUHF int, lineHandoverBy, cuttingReceiverBy string) (string, int, int, error) {
	var id string
	var deltaCards, deltaUHF int
	err := tx.QueryRowContext(ctx, `
		INSERT INTO cut_sop2_nfc_handovers_v55(
			tenant_id, line_id, issued_cards, returned_cards, issued_uhf, returned_uhf, line_handover_by, cutting_receiver_by
		) VALUES($1,$2,$3,$4,$5,$6,$7,$8)
		RETURNING id::text, delta_cards, delta_uhf`,
		tenant, lineID, issuedCards, returnedCards, issuedUHF, returnedUHF, lineHandoverBy, cuttingReceiverBy).Scan(&id, &deltaCards, &deltaUHF)
	return id, deltaCards, deltaUHF, err
}

func InsertMarriageEdge(ctx context.Context, tx *sql.Tx, tenant, draftID, left, right, familyKey string) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO cut_sop2_marriage_edges_v46(tenant_id, draft_id, label_left, label_right, family_key)
		VALUES($1,$2::uuid,$3,$4,$5) ON CONFLICT DO NOTHING`,
		tenant, draftID, left, right, familyKey)
	return err
}

func FindBoundSubBundle(ctx context.Context, tx *sql.Tx, tenant, nfcUID string) (string, error) {
	var label, status string
	err := tx.QueryRowContext(ctx, `
		SELECT sub_bundle_code, status FROM cut_sop2_nfc_pool_events_v54
		WHERE tenant_id=$1 AND nfc_uid=$2
		ORDER BY created_at DESC LIMIT 1`, tenant, nfcUID).Scan(&label, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if status != "BOUND" {
		return "", ErrNotFound
	}
	return label, nil
}

func IsMarriageEdgeConfirmed(ctx context.Context, tx *sql.Tx, tenant, draftID, left, right string) bool {
	var married bool
	_ = tx.QueryRowContext(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM cut_sop2_marriage_edges_v46
			WHERE tenant_id=$1 AND draft_id=$2::uuid AND label_left=$3 AND label_right=$4
		)`, tenant, draftID, left, right).Scan(&married)
	return married
}

func ReleaseNFCCardToBox(ctx context.Context, tx *sql.Tx, tenant, nfcUID, label, actor string) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO cut_sop2_nfc_pool_events_v54(tenant_id, nfc_uid, status, sub_bundle_code, actor_id, note)
		VALUES($1,$2,'RELEASED_TO_BOX',$3,$4,'Released after verified sewing marriage join')`,
		tenant, nfcUID, label, actor)
	return err
}

func UpsertLineStockMin(ctx context.Context, tx *sql.Tx, tenant, lineID, intakeID, colour string, minStockPcs int64, actor string) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO cut_sop2_line_stock_v55(tenant_id, line_id, intake_id, colour_code, min_stock_pcs, available_pcs, updated_by)
		VALUES($1,$2,$3,$4,$5,0,$6)
		ON CONFLICT (tenant_id, line_id, intake_id, colour_code) DO UPDATE SET
			min_stock_pcs=EXCLUDED.min_stock_pcs, updated_by=EXCLUDED.updated_by, updated_at=now()`,
		tenant, lineID, intakeID, colour, minStockPcs, actor)
	return err
}

func CountConfirmedMarriageEdges(ctx context.Context, tx *sql.Tx, tenant, draftID, familyID string) int {
	var confirmedEdges int
	_ = tx.QueryRowContext(ctx, `
		SELECT COUNT(*)::int FROM cut_sop2_marriage_edges_v46
		WHERE tenant_id=$1 AND draft_id=$2::uuid AND family_key=$3`,
		tenant, draftID, familyID).Scan(&confirmedEdges)
	return confirmedEdges
}

func InsertBundleIssueEvent(ctx context.Context, tx *sql.Tx, tenant, intakeID, familyID string, bundleNo int, sewingLineID string, piecesIssued int, eventKind, reason, actor string) (string, error) {
	var id string
	err := tx.QueryRowContext(ctx, `
		INSERT INTO cut_sop2_bundle_issues_v54(
			tenant_id, intake_id, family_id, bundle_no, sewing_line_id, pieces_issued, event_kind, reason, actor_id
		) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)
		RETURNING id::text`,
		tenant, intakeID, familyID, bundleNo, sewingLineID, piecesIssued, eventKind, reason, actor).Scan(&id)
	return id, err
}

func AdjustLineStockOnBundleEvent(ctx context.Context, tx *sql.Tx, tenant, lineID, intakeID, colour string, pieces int, kind, actor string) {
	if kind == "ISSUED" {
		_, _ = tx.ExecContext(ctx, `
			INSERT INTO cut_sop2_line_stock_v55(tenant_id, line_id, intake_id, colour_code, available_pcs, updated_by)
			VALUES($1,$2,$3,$4,$5,$6)
			ON CONFLICT (tenant_id, line_id, intake_id, colour_code) DO UPDATE SET
				available_pcs = cut_sop2_line_stock_v55.available_pcs + EXCLUDED.available_pcs,
				updated_by = EXCLUDED.updated_by, updated_at = now()`,
			tenant, lineID, intakeID, colour, pieces, actor)
	} else if kind == "DISPUTED" {
		_, _ = tx.ExecContext(ctx, `
			UPDATE cut_sop2_line_stock_v55
			SET available_pcs = GREATEST(0, available_pcs - $5), updated_by = $6, updated_at = now()
			WHERE tenant_id=$1 AND line_id=$2 AND intake_id=$3 AND colour_code=$4`,
			tenant, lineID, intakeID, colour, pieces, actor)
	}
}

func InsertRecutApproval(ctx context.Context, tx *sql.Tx, tenant, intakeID, subBundleCode string, garmentNo int64, partCode string, recut sop2.RecutRequest, actor string) (string, error) {
	var id string
	err := tx.QueryRowContext(ctx, `
		INSERT INTO cut_sop2_recuts_v54(
			tenant_id, intake_id, sub_bundle_code, garment_no, part_code,
			original_roll_id, reserve_roll_id, shade, used_mm, approved_by
		) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		RETURNING id::text`,
		tenant, intakeID, subBundleCode, garmentNo, partCode,
		recut.OriginalRollID, recut.ReserveRollID, recut.OriginalShade, recut.NeededMM, actor).Scan(&id)
	return id, err
}

func InsertMaterialReconciliation(ctx context.Context, tx *sql.Tx, tenant string, spreadPtr any, intakeID string, cutNo int, bal sop2.FabricBalance, requestKey, actor string) (string, error) {
	var id string
	err := tx.QueryRowContext(ctx, `
		INSERT INTO cut_sop2_material_reconciliations_v46(
			tenant_id, spread_id, intake_id, cut_no, issued_mm, plies_mm, reserve_used_mm,
			short_lays_mm, reserve_returned_mm, endbits_mm, defects_mm,
			request_key, actor_note, recorded_by
		) VALUES($1,$2::uuid,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$13)
		RETURNING id::text`,
		tenant, spreadPtr, intakeID, cutNo, bal.IssuedMM, bal.PliesMM,
		bal.ReserveUsedMM, bal.ShortLaysMM, bal.ReserveReturnedMM,
		bal.EndBitsMM, bal.DefectCutoutsMM, requestKey, actor).Scan(&id)
	return id, err
}

type ChangeRequestInsert struct {
	IntakeID        string
	PlanKind        string
	TargetRef       string
	Reason          string
	Impact          any
	AffectedRoles   []string
	ProposedPayload any
	PayloadHash     string
	RequestKey      string
	RequestedBy     string
}

func InsertChangeRequest(ctx context.Context, tx *sql.Tx, tenant string, in ChangeRequestInsert) (string, error) {
	imp, _ := json.Marshal(in.Impact)
	roles, _ := json.Marshal(in.AffectedRoles)
	prop, _ := json.Marshal(in.ProposedPayload)
	var id string
	err := tx.QueryRowContext(ctx, `
		INSERT INTO cut_sop2_change_requests_v46(
			tenant_id, intake_id, plan_kind, resource_type, target_ref, resource_id,
			reason, reason_code, impact, affected_roles, required_roles,
			proposed_payload, proposed_payload_sha256, status, request_key, requested_by
		) VALUES($1,$2,$3,$3,$4,$4,$5,$5,$6::jsonb,$7::jsonb,$7::jsonb,$8::jsonb,$9,'PENDING',$10,$11)
		RETURNING id::text`,
		tenant, in.IntakeID, in.PlanKind, in.TargetRef, in.Reason,
		string(imp), string(roles), string(prop), in.PayloadHash, in.RequestKey, in.RequestedBy).Scan(&id)
	return id, err
}

func LoadChangeRequestRoles(ctx context.Context, tx *sql.Tx, tenant, crID string) ([]string, error) {
	var rolesRaw []byte
	err := tx.QueryRowContext(ctx, `
		SELECT affected_roles FROM cut_sop2_change_requests_v46
		WHERE tenant_id=$1 AND id=$2::uuid`, tenant, crID).Scan(&rolesRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var required []string
	_ = json.Unmarshal(rolesRaw, &required)
	return required, nil
}

func RecordChangeApproval(ctx context.Context, tx *sql.Tx, tenant, crID, role, decision, reason, actor, proofID string) (int, error) {
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO cut_sop2_change_approvals_v46(
			tenant_id, change_id, change_request_id, role, role_code,
			decision, note, actor_subject, approved_by, proof_id
		) VALUES($1, $2::uuid, $2::uuid, $3, $3, $4, $5, $6, $6, $7)`,
		tenant, crID, role, decision, reason, actor, proofID); err != nil {
		return 0, err
	}
	var approvedCount int
	_ = tx.QueryRowContext(ctx, `
		SELECT COUNT(DISTINCT role_code)::int
		FROM cut_sop2_change_approvals_v46
		WHERE tenant_id=$1 AND change_request_id=$2::uuid AND decision='APPROVED'`,
		tenant, crID).Scan(&approvedCount)
	return approvedCount, nil
}

func UpdateChangeRequestStatus(ctx context.Context, tx *sql.Tx, tenant, crID, status string) {
	_, _ = tx.ExecContext(ctx, `
		UPDATE cut_sop2_change_requests_v46 SET status=$3
		WHERE tenant_id=$1 AND id=$2::uuid`, tenant, crID, status)
}

func InsertSewingPlanChangeCascade(ctx context.Context, tx *sql.Tx, tenant, intakeID, reason string, roles []string, hash, requestKey, actor string) (string, error) {
	rolesJSON, _ := json.Marshal(roles)
	var id string
	err := tx.QueryRowContext(ctx, `
		INSERT INTO cut_sop2_change_requests_v46(
			tenant_id, intake_id, plan_kind, resource_type, target_ref, resource_id,
			reason, reason_code, affected_roles, required_roles,
			proposed_payload_sha256, status, request_key, requested_by
		) VALUES($1,$2,'SEWING_PLAN','SEWING_PLAN',$2,$2,$3,'SEWING_PLAN_CHANGED',$4::jsonb,$4::jsonb,$5,'PENDING',$6,$7)
		RETURNING id::text`,
		tenant, intakeID, reason, string(rolesJSON), hash, requestKey, actor).Scan(&id)
	return id, err
}
