// Author: Sunil Jain, CyberinQ LLC
// Operation Bulletin PRD v70: Approval Inbox, Auto-Loaded Change Comparison,
// 24h Line Calendar with First-Free-Slot, Absent-Operator Ranked Replacement Assistant,
// SAM Sync/Freeze Lifecycle, and Live Forecast Overrun Detector + 3 PM-Approved Cascade Fixes.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"
)

func generateBulletinCodeTxV70(ctx context.Context, tx *sql.Tx, tenant, factoryID string) string {
	yr := time.Now().UTC().Year()
	seq := 1
	if tx != nil {
		if _, err := tx.ExecContext(ctx, "SAVEPOINT sp_gen_bul_code_v70"); err == nil {
			var cnt int
			if qErr := tx.QueryRowContext(ctx, `
				SELECT COUNT(*) + 1
				FROM public.operation_bulletins_v59
				WHERE tenant_id=$1 AND COALESCE(factory_id, 'FAC-01')=$2`,
				tenant, normalizeFactoryIDV70(factoryID)).Scan(&cnt); qErr == nil && cnt > 0 {
				seq = cnt
			} else {
				_, _ = tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT sp_gen_bul_code_v70")
			}
			_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_gen_bul_code_v70")
		}
	}
	return fmt.Sprintf("BUL-%d-%04d", yr, seq)
}

// syncBulletinSAMFromMasterTxV70 refreshes BestSAMAchieved & AverageSAM from ob_master_operations_v61
// ONLY when a bulletin is in DRAFT or resubmitting from RETURNED (PRD p. 16: SAM freezes on Submit/Approve).
func syncBulletinSAMFromMasterTxV70(ctx context.Context, tx *sql.Tx, tenant, factoryID string, ops []operationBulletinOp) []operationBulletinOp {
	if tx == nil || len(ops) == 0 {
		return ops
	}
	if _, err := tx.ExecContext(ctx, "SAVEPOINT sp_sync_sam_v70"); err != nil {
		return ops
	}
	type samSnap struct {
		des, best, avg float64
	}
	masterMap := map[string]samSnap{}
	rows, err := tx.QueryContext(ctx, `
		SELECT UPPER(op_code), COALESCE(desired_sam, base_sam)::double precision,
		       COALESCE(best_sam_achieved, 0)::double precision, COALESCE(average_sam, 0)::double precision
		FROM public.ob_master_operations_v61
		WHERE tenant_id=$1 AND COALESCE(factory_id, 'FAC-01')=$2 AND active=true`,
		tenant, normalizeFactoryIDV70(factoryID))
	if err != nil {
		_, _ = tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT sp_sync_sam_v70")
		_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_sync_sam_v70")
		return ops
	}
	for rows.Next() {
		var code string
		var des, best, avg float64
		if rows.Scan(&code, &des, &best, &avg) == nil {
			masterMap[code] = samSnap{des: roundTo2(des), best: roundTo2(best), avg: roundTo2(avg)}
		}
	}
	_ = rows.Close()
	_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_sync_sam_v70")

	out := make([]operationBulletinOp, len(ops))
	for i, op := range ops {
		c := op
		if snap, ok := masterMap[strings.ToUpper(strings.TrimSpace(c.OperationID))]; ok {
			// PRD p. 16: While DRAFT or resubmitting from RETURNED, follow the Operation Library's
			// IE-maintained Desired SAM as well as system Best SAM Achieved & Average SAM.
			if snap.des > 0 {
				c.DesiredSAM = snap.des
			} else if c.DesiredSAM <= 0 && c.SAM > 0 {
				c.DesiredSAM = roundTo2(c.SAM)
			}
			c.BestSAMAchieved = snap.best
			c.AverageSAM = snap.avg
			if snap.best > 0 {
				c.PlanningSAM = snap.best
				c.SAM = snap.best
			} else if c.DesiredSAM > 0 {
				c.PlanningSAM = roundTo2(c.DesiredSAM)
				c.SAM = roundTo2(c.DesiredSAM)
			}
		} else {
			if c.DesiredSAM <= 0 && c.SAM > 0 {
				c.DesiredSAM = roundTo2(c.SAM)
			}
			if c.BestSAMAchieved > 0 {
				c.PlanningSAM = roundTo2(c.BestSAMAchieved)
				c.SAM = c.PlanningSAM
			} else if c.PlanningSAM <= 0 {
				c.PlanningSAM = roundTo2(c.DesiredSAM)
				c.SAM = c.PlanningSAM
			}
		}
		out[i] = c
	}
	return out
}

func loadActiveFactoryHolidaysTxV70(ctx context.Context, tx *sql.Tx, tenant, factoryID string) []string {
	out := []string{}
	if tx == nil {
		return out
	}
	if _, err := tx.ExecContext(ctx, "SAVEPOINT sp_hol_load_v70"); err != nil {
		return out
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT holiday_date
		FROM public.ob_holiday_calendar_v70
		WHERE tenant_id=$1 AND factory_id=$2 AND active=true
		ORDER BY holiday_date ASC`, tenant, normalizeFactoryIDV70(factoryID))
	if err != nil {
		_, _ = tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT sp_hol_load_v70")
		_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_hol_load_v70")
		return out
	}
	for rows.Next() {
		var dt time.Time
		if rows.Scan(&dt) == nil {
			out = append(out, dt.UTC().Format("2006-01-02"))
		}
	}
	_ = rows.Close()
	_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_hol_load_v70")
	return out
}

// GET /api/v1/ob/approval-inbox (Screen 5: Production Manager Approval Inbox)
func (s *EdgeServer) handleOBApprovalInboxV70(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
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

	caller := resolveOBUserPrincipalV70(ctx, tx, r, tenant, "")
	if caller.IsViewerRestricted() {
		http.Error(w, "ERR_RBAC_FORBIDDEN: Viewer accounts cannot access the Production Manager Approval Inbox.", http.StatusForbidden)
		return
	}
	factoryID := resolveRequestedFactoryIDV70(r, "")
	if !caller.HasFactoryAccess(factoryID) {
		http.Error(w, "ERR_FACTORY_FORBIDDEN: caller does not have access to factory "+factoryID, http.StatusForbidden)
		return
	}

	// Strictly query pending items awaiting PM action (NEVER include RETURNED, DRAFT, APPROVED, COMPLETED, CANCELLED, WITHDRAWN)
	rows, qErr := tx.QueryContext(ctx, `
		SELECT id::text, COALESCE(bulletin_code, ''), style_code, po_number, version_no, status,
		       COALESCE(line_id, 'LINE-01'), COALESCE(product_type_id, ''), buyer,
		       COALESCE(order_qty, 0), COALESCE(planned_cut_qty, 0), planned_target_per_day,
		       prepared_by, COALESCE(proposed_by, ''), COALESCE(parent_approved_id::text, ''),
		       valid_from, valid_to, updated_at
		FROM public.operation_bulletins_v59
		WHERE tenant_id=$1
		  AND COALESCE(factory_id, 'FAC-01')=$2
		  AND status IN ('SUBMITTED', 'MANAGER_REVIEWED', 'CHANGE_FOR_APPROVAL')
		ORDER BY updated_at DESC`, tenant, factoryID)
	if qErr != nil {
		http.Error(w, "Failed to load approval inbox", http.StatusServiceUnavailable)
		return
	}
	defer rows.Close()

	items := make([]map[string]any, 0)
	for rows.Next() {
		var id, bCode, st, po, status, lid, pt, buyer, prepBy, propBy, parentID string
		var ver, ordQty, cutQty, tgtDay int
		var vf, vt sql.NullTime
		var upd time.Time
		if rows.Scan(&id, &bCode, &st, &po, &ver, &status, &lid, &pt, &buyer, &ordQty, &cutQty, &tgtDay, &prepBy, &propBy, &parentID, &vf, &vt, &upd) == nil {
			var vfPtr, vtPtr *time.Time
			if vf.Valid {
				t := vf.Time
				vfPtr = &t
			}
			if vt.Valid {
				t := vt.Time
				vtPtr = &t
			}
			sodErr := checkOBSeparationOfDutiesV70(caller.UserID, prepBy, propBy, status)
			canApproveItem := caller.CanApproveBulletin(r) && sodErr == nil
			sodReason := ""
			if sodErr != nil {
				sodReason = sodErr.Error()
			}
			kind := "NEW_BULLETIN"
			if status == "CHANGE_FOR_APPROVAL" {
				kind = "PROPOSED_CHANGE"
			}
			items = append(items, map[string]any{
				"id":                 id,
				"bulletin_code":      bCode,
				"kind":               kind,
				"style_code":         st,
				"po_number":          po,
				"version_no":         ver,
				"status":             status,
				"line_id":            lid,
				"product_type_id":    pt,
				"buyer":              buyer,
				"order_qty":          ordQty,
				"planned_cut_qty":    cutQty,
				"target_per_day":     tgtDay,
				"prepared_by":        prepBy,
				"proposed_by":        propBy,
				"parent_approved_id": parentID,
				"valid_from_display": formatOBDateDDMMYYYYV69(vfPtr),
				"valid_to_display":   formatOBDateDDMMYYYYV69(vtPtr),
				"updated_at_display": formatOBDateDDMMYYYYV69(&upd),
				"can_caller_approve": canApproveItem,
				"sod_block_reason":   sodReason,
			})
		}
	}
	_ = tx.Commit()
	docJSON(w, http.StatusOK, map[string]any{
		"factory_id":   factoryID,
		"caller":       caller.UserID,
		"caller_roles": caller.Roles,
		"count":        len(items),
		"items":        items,
	})
}

// GET /api/v1/ob/change-comparison?bulletin_id=<proposed_id>&approved_id=<optional> (Screen 6)
func (s *EdgeServer) handleOBChangeComparisonV70(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	propID := strings.TrimSpace(r.URL.Query().Get("bulletin_id"))
	if propID == "" {
		http.Error(w, "bulletin_id query parameter is required", http.StatusBadRequest)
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

	type snap struct {
		ID           string
		BulletinCode string
		StyleCode    string
		PONumber     string
		VersionNo    int
		Status       string
		LineID       string
		TargetDay    int
		ValidFrom    *time.Time
		ValidTo      *time.Time
		Operations   []operationBulletinOp
	}

	loadSnap := func(id string) (*snap, string, error) {
		var sn snap
		var parentID string
		var vf, vt sql.NullTime
		var opsRaw []byte
		err := tx.QueryRowContext(ctx, `
			SELECT id::text, COALESCE(bulletin_code, ''), style_code, po_number, version_no, status,
			       COALESCE(line_id, 'LINE-01'), planned_target_per_day,
			       valid_from, valid_to, COALESCE(parent_approved_id::text, ''), operations
			FROM public.operation_bulletins_v59
			WHERE tenant_id=$1 AND id=$2::uuid`, tenant, id).Scan(
			&sn.ID, &sn.BulletinCode, &sn.StyleCode, &sn.PONumber, &sn.VersionNo, &sn.Status,
			&sn.LineID, &sn.TargetDay, &vf, &vt, &parentID, &opsRaw,
		)
		if err != nil {
			return nil, "", err
		}
		if vf.Valid {
			t := vf.Time
			sn.ValidFrom = &t
		}
		if vt.Valid {
			t := vt.Time
			sn.ValidTo = &t
		}
		_ = json.Unmarshal(opsRaw, &sn.Operations)
		return &sn, parentID, nil
	}

	propSnap, parentID, pErr := loadSnap(propID)
	if pErr != nil {
		http.Error(w, "Proposed bulletin not found", http.StatusNotFound)
		return
	}

	appID := strings.TrimSpace(r.URL.Query().Get("approved_id"))
	if appID == "" {
		appID = parentID
	}
	if appID == "" {
		_ = tx.QueryRowContext(ctx, `
			SELECT id::text
			FROM public.operation_bulletins_v59
			WHERE tenant_id=$1 AND style_code=$2 AND po_number=$3
			  AND status IN ('APPROVED', 'IN_PRODUCTION') AND id <> $4::uuid
			ORDER BY version_no DESC LIMIT 1`,
			tenant, propSnap.StyleCode, propSnap.PONumber, propID).Scan(&appID)
	}

	var appSnap *snap
	if appID != "" {
		appSnap, _, _ = loadSnap(appID)
	}
	_ = tx.Commit()

	if appSnap == nil {
		docJSON(w, http.StatusOK, map[string]any{
			"has_baseline": false,
			"proposed":     propSnap,
			"message":      "No prior APPROVED revision exists yet for this style/PO; this is an initial bulletin submission.",
		})
		return
	}

	toBlock := func(sn *snap) obResourceBlockV69 {
		raw, _ := json.Marshal(sn.Operations)
		ops, mcs, rdrs := extractResourcesFromOpsJSONV69(raw)
		sStr, eStr := "", ""
		if sn.ValidFrom != nil {
			sStr = formatOBDateDDMMYYYYV69(sn.ValidFrom)
		}
		if sn.ValidTo != nil {
			eStr = formatOBDateDDMMYYYYV69(sn.ValidTo)
		}
		return obResourceBlockV69{
			BulletinID: sn.ID, StyleCode: sn.StyleCode, Status: sn.Status, LineID: sn.LineID,
			Start: sStr, End: eStr, OperatorIDs: ops, MachineIDs: mcs, ReaderIDs: rdrs,
		}
	}

	resDiff := computeOBChangeDiffV69(toBlock(appSnap), toBlock(propSnap))

	// Operation-level side-by-side comparison (added, removed, modified SAM/operator/machine/reader)
	appOpMap := map[string]operationBulletinOp{}
	for _, op := range appSnap.Operations {
		appOpMap[strings.ToUpper(strings.TrimSpace(op.OperationID))] = op
	}
	propOpMap := map[string]operationBulletinOp{}
	for _, op := range propSnap.Operations {
		propOpMap[strings.ToUpper(strings.TrimSpace(op.OperationID))] = op
	}

	opDiffs := make([]map[string]any, 0)
	for _, pOp := range propSnap.Operations {
		key := strings.ToUpper(strings.TrimSpace(pOp.OperationID))
		aOp, existed := appOpMap[key]
		if !existed {
			opDiffs = append(opDiffs, map[string]any{
				"change_type":  "ADDED",
				"operation_id": pOp.OperationID, "description": pOp.Description,
				"old": nil,
				"new": map[string]any{"sam": roundTo2(pOp.SAM), "operator_id": pOp.OperatorID, "machine_id": nonEmptyOr(pOp.MachineID, pOp.WorkstationID), "reader_id": pOp.ReaderID},
			})
			continue
		}
		aMc := nonEmptyOr(aOp.MachineID, aOp.WorkstationID)
		pMc := nonEmptyOr(pOp.MachineID, pOp.WorkstationID)
		if math.Abs(aOp.SAM-pOp.SAM) >= 0.01 || aOp.OperatorID != pOp.OperatorID || aMc != pMc || aOp.ReaderID != pOp.ReaderID {
			opDiffs = append(opDiffs, map[string]any{
				"change_type":  "MODIFIED",
				"operation_id": pOp.OperationID, "description": pOp.Description,
				"old": map[string]any{"sam": roundTo2(aOp.SAM), "operator_id": aOp.OperatorID, "machine_id": aMc, "reader_id": aOp.ReaderID},
				"new": map[string]any{"sam": roundTo2(pOp.SAM), "operator_id": pOp.OperatorID, "machine_id": pMc, "reader_id": pOp.ReaderID},
			})
		}
	}
	for _, aOp := range appSnap.Operations {
		key := strings.ToUpper(strings.TrimSpace(aOp.OperationID))
		if _, stillThere := propOpMap[key]; !stillThere {
			opDiffs = append(opDiffs, map[string]any{
				"change_type":  "REMOVED",
				"operation_id": aOp.OperationID, "description": aOp.Description,
				"old": map[string]any{"sam": roundTo2(aOp.SAM), "operator_id": aOp.OperatorID, "machine_id": nonEmptyOr(aOp.MachineID, aOp.WorkstationID), "reader_id": aOp.ReaderID},
				"new": nil,
			})
		}
	}

	docJSON(w, http.StatusOK, map[string]any{
		"has_baseline":      true,
		"approved_bulletin": appSnap,
		"proposed_bulletin": propSnap,
		"resource_diff":     resDiff,
		"operation_diffs":   opDiffs,
		"target_changed":    appSnap.TargetDay != propSnap.TargetDay,
		"old_target_day":    appSnap.TargetDay,
		"new_target_day":    propSnap.TargetDay,
		"line_changed":      !strings.EqualFold(appSnap.LineID, propSnap.LineID),
	})
}

// GET /api/v1/ob/line-calendar?factory_id=FAC-01&line_id=...&from=...&to=... (Screen 7)
func (s *EdgeServer) handleOBLineCalendarV70(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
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

	caller := resolveOBUserPrincipalV70(ctx, tx, r, tenant, "")
	if caller.IsViewerRestricted() {
		http.Error(w, "ERR_RBAC_FORBIDDEN: Viewer accounts cannot access the Production Manager Approval Inbox.", http.StatusForbidden)
		return
	}
	factoryID := resolveRequestedFactoryIDV70(r, "")
	if !caller.HasFactoryAccess(factoryID) {
		http.Error(w, "ERR_FACTORY_FORBIDDEN: caller does not have access to factory "+factoryID, http.StatusForbidden)
		return
	}

	lineFilter := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("line_id")))
	qFrom := parseOBValidityTimeV67(r.URL.Query().Get("from"))
	qTo := parseOBValidityTimeV67(r.URL.Query().Get("to"))

	// 1. Load active lines in factory
	lines := []map[string]any{}
	lineIDs := []string{}
	lRows, lErr := tx.QueryContext(ctx, `
		SELECT line_id, name, workstation_count, default_working_hours::double precision
		FROM public.ob_lines_v70
		WHERE tenant_id=$1 AND factory_id=$2 AND active=true AND ($3='' OR UPPER(line_id)=$3)
		ORDER BY line_id ASC`, tenant, factoryID, lineFilter)
	if lErr == nil {
		for lRows.Next() {
			var lid, nm string
			var ws int
			var hrs float64
			if lRows.Scan(&lid, &nm, &ws, &hrs) == nil {
				lineIDs = append(lineIDs, lid)
				lines = append(lines, map[string]any{"line_id": lid, "name": nm, "workstation_count": ws, "default_working_hours": hrs})
			}
		}
		_ = lRows.Close()
	}

	// 2. Load blocking bulletins
	nowUTC := time.Now().UTC().Truncate(time.Minute)
	defaultNextStart := time.Date(nowUTC.Year(), nowUTC.Month(), nowUTC.Day(), 9, 0, 0, 0, time.UTC)
	if nowUTC.After(defaultNextStart) {
		defaultNextStart = nowUTC
	}
	latestEndByLine := map[string]time.Time{}
	bookings := []map[string]any{}

	bRows, bErr := tx.QueryContext(ctx, `
		SELECT id::text, COALESCE(bulletin_code, ''), style_code, po_number, status, COALESCE(line_id, 'LINE-01'),
		       planned_target_per_day, COALESCE(planned_cut_qty, order_qty, 0),
		       valid_from, valid_to, released_at, operations, COALESCE(line_plans, '[]'::jsonb)
		FROM public.operation_bulletins_v59
		WHERE tenant_id=$1
		  AND COALESCE(factory_id, 'FAC-01')=$2
		  AND status IN ('SUBMITTED', 'MANAGER_REVIEWED', 'RETURNED', 'CHANGE_FOR_APPROVAL', 'APPROVED', 'IN_PRODUCTION')
		  AND valid_from IS NOT NULL
		  AND valid_to IS NOT NULL
		ORDER BY valid_from ASC`, tenant, factoryID)
	if bErr == nil {
		for bRows.Next() {
			var id, bCode, st, po, status, lid string
			var tgtDay, cutQty int
			var vf, vt time.Time
			var relAt sql.NullTime
			var opsB, lpB []byte
			if bRows.Scan(&id, &bCode, &st, &po, &status, &lid, &tgtDay, &cutQty, &vf, &vt, &relAt, &opsB, &lpB) == nil {
				blocks := extractBlocksForBulletinRowV70(id, st, po, status, lid, vf, vt, relAt, opsB, lpB)
				lvl := blockLevelForStatusV69(status)
				for _, b := range blocks {
					if lineFilter != "" && !strings.EqualFold(b.LineID, lineFilter) {
						continue
					}
					btFrom := parseOBValidityTimeV67(b.Start)
					btTo := parseOBValidityTimeV67(b.End)
					if btFrom == nil || btTo == nil {
						continue
					}
					if btTo.After(latestEndByLine[b.LineID]) {
						latestEndByLine[b.LineID] = *btTo
					}
					if qFrom != nil && btTo.Before(*qFrom) {
						continue
					}
					if qTo != nil && btFrom.After(*qTo) {
						continue
					}
					bookings = append(bookings, map[string]any{
						"bulletin_id":     id,
						"bulletin_code":   bCode,
						"line_id":         b.LineID,
						"style_code":      st,
						"po_number":       po,
						"status":          status,
						"block_level":     lvl,
						"target_per_day":  tgtDay,
						"planned_cut_qty": cutQty,
						"start_iso":       b.Start,
						"end_iso":         b.End,
						"start_display":   formatOBDateDDMMYYYYV69(btFrom),
						"end_display":     formatOBDateDDMMYYYYV69(btTo),
						"operator_count":  len(b.OperatorIDs),
						"machine_count":   len(b.MachineIDs),
						"reader_count":    len(b.ReaderIDs),
					})
				}
			}
		}
		_ = bRows.Close()
	}

	firstFreeByLine := map[string]map[string]string{}
	for _, lid := range lineIDs {
		slot := defaultNextStart
		if latest, ok := latestEndByLine[lid]; ok && latest.After(slot) {
			slot = latest
		}
		firstFreeByLine[lid] = map[string]string{
			"iso":     slot.UTC().Format("2006-01-02T15:04"),
			"display": formatOBDateDDMMYYYYV69(&slot),
		}
	}

	holidays := loadActiveFactoryHolidaysTxV70(ctx, tx, tenant, factoryID)
	_ = tx.Commit()

	docJSON(w, http.StatusOK, map[string]any{
		"factory_id":         factoryID,
		"lines":              lines,
		"bookings":           bookings,
		"first_free_by_line": firstFreeByLine,
		"holidays":           holidays,
	})
}

// GET /api/v1/ob/absent-operator-suggestions?bulletin_id=...&operation_id=...&absent_operator_id=...
func (s *EdgeServer) handleOBAbsentOperatorSuggestionsV70(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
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

	caller := resolveOBUserPrincipalV70(ctx, tx, r, tenant, "")
	if caller.IsViewerRestricted() {
		http.Error(w, "ERR_RBAC_FORBIDDEN: Viewer accounts cannot access the Production Manager Approval Inbox.", http.StatusForbidden)
		return
	}
	factoryID := resolveRequestedFactoryIDV70(r, "")
	if !caller.HasFactoryAccess(factoryID) {
		http.Error(w, "ERR_FACTORY_FORBIDDEN: caller does not have access to factory "+factoryID, http.StatusForbidden)
		return
	}

	bulID := strings.TrimSpace(r.URL.Query().Get("bulletin_id"))
	opID := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("operation_id")))
	absentID := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("absent_operator_id")))
	vf := parseOBValidityTimeV67(r.URL.Query().Get("valid_from"))
	vt := parseOBValidityTimeV67(r.URL.Query().Get("valid_to"))

	busyOperators := map[string]string{} // operatorID -> blocking style
	if cutDraftUUID.MatchString(bulID) {
		var bFrom, bTo sql.NullTime
		var opsB []byte
		if tx.QueryRowContext(ctx, `SELECT valid_from, valid_to, operations FROM public.operation_bulletins_v59 WHERE tenant_id=$1 AND id=$2::uuid`, tenant, bulID).Scan(&bFrom, &bTo, &opsB) == nil {
			if vf == nil && bFrom.Valid {
				t := bFrom.Time
				vf = &t
			}
			if vt == nil && bTo.Valid {
				t := bTo.Time
				vt = &t
			}
			inOps, _, _ := extractResourcesFromOpsJSONV69(opsB)
			for _, id := range inOps {
				busyOperators[strings.ToUpper(id)] = "THIS_BULLETIN"
			}
		}
	}
	if absentID != "" {
		busyOperators[absentID] = "ABSENT"
	}

	if vf != nil && vt != nil {
		bRows, bErr := tx.QueryContext(ctx, `
			SELECT id::text, style_code, valid_from, valid_to, released_at, operations
			FROM public.operation_bulletins_v59
			WHERE tenant_id=$1
			  AND COALESCE(factory_id, 'FAC-01')=$2
			  AND status IN ('SUBMITTED', 'MANAGER_REVIEWED', 'RETURNED', 'CHANGE_FOR_APPROVAL', 'APPROVED', 'IN_PRODUCTION')
			  AND valid_from IS NOT NULL AND valid_to IS NOT NULL`, tenant, factoryID)
		if bErr == nil {
			for bRows.Next() {
				var id, st string
				var eFrom, eTo time.Time
				var relAt sql.NullTime
				var opsB []byte
				if bRows.Scan(&id, &st, &eFrom, &eTo, &relAt, &opsB) == nil {
					if bulID != "" && strings.EqualFold(id, bulID) {
						continue
					}
					effEnd := eTo
					if relAt.Valid && relAt.Time.Before(effEnd) {
						effEnd = relAt.Time
					}
					if vf.Before(effEnd) && eFrom.Before(*vt) {
						ops, _, _ := extractResourcesFromOpsJSONV69(opsB)
						for _, oid := range ops {
							busyOperators[strings.ToUpper(oid)] = st
						}
					}
				}
			}
			_ = bRows.Close()
		}
	}

	ieCfg := loadOBIESettingsTxV70(ctx, tx, tenant, factoryID)

	// Load recorded efficiencies on operation_id
	effByOp := map[string]float64{}
	if opID != "" {
		eRows, eErr := tx.QueryContext(ctx, `
			SELECT UPPER(worker_id), current_eff_pct::double precision
			FROM public.operator_efficiency_summary_v65
			WHERE tenant_id=$1 AND UPPER(operation_key)=$2 AND COALESCE(active, true)=true`, tenant, opID)
		if eErr == nil {
			for eRows.Next() {
				var wid string
				var eff float64
				if eRows.Scan(&wid, &eff) == nil {
					effByOp[wid] = roundTo1(eff)
				}
			}
			_ = eRows.Close()
		}
	}

	type suggestion struct {
		OperatorID          string  `json:"operator_id"`
		EmployeeCode        string  `json:"employee_code"`
		Name                string  `json:"name"`
		OperatorType        string  `json:"operator_type"`
		PrimarySkill        string  `json:"primary_skill"`
		EfficiencyPct       float64 `json:"efficiency_pct"`
		IsDefaultEfficiency bool    `json:"is_default_efficiency"`
	}
	candidates := make([]suggestion, 0)
	wRows, wErr := tx.QueryContext(ctx, `
		SELECT id, employee_code, name, COALESCE(operator_type, 'MACHINE_OPERATOR'), primary_skill
		FROM public.workers
		WHERE tenant_id=$1
		  AND COALESCE(factory_id, 'FAC-01')=$2
		  AND COALESCE(active, true)=true
		  AND COALESCE(status, 'ACTIVE')='ACTIVE'`, tenant, factoryID)
	if wErr == nil {
		for wRows.Next() {
			var id, emp, nm, opType, skill string
			if wRows.Scan(&id, &emp, &nm, &opType, &skill) == nil {
				uID := strings.ToUpper(strings.TrimSpace(id))
				if busyOperators[uID] != "" {
					continue
				}
				eff, hasRec := effByOp[uID]
				if !hasRec {
					eff = roundTo1(ieCfg.DefaultEffPct)
				}
				candidates = append(candidates, suggestion{
					OperatorID: id, EmployeeCode: emp, Name: nm,
					OperatorType: opType, PrimarySkill: skill,
					EfficiencyPct: eff, IsDefaultEfficiency: !hasRec,
				})
			}
		}
		_ = wRows.Close()
	}
	_ = tx.Commit()

	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].EfficiencyPct != candidates[j].EfficiencyPct {
			return candidates[i].EfficiencyPct > candidates[j].EfficiencyPct
		}
		if candidates[i].IsDefaultEfficiency != candidates[j].IsDefaultEfficiency {
			return !candidates[i].IsDefaultEfficiency
		}
		return candidates[i].OperatorID < candidates[j].OperatorID
	})

	docJSON(w, http.StatusOK, map[string]any{
		"factory_id":         factoryID,
		"bulletin_id":        bulID,
		"operation_id":       opID,
		"absent_operator_id": absentID,
		"default_eff_pct":    roundTo1(ieCfg.DefaultEffPct),
		"count":              len(candidates),
		"suggestions":        candidates,
	})
}

// GET (analyze overrun & 3 fixes) & POST (propose or PM-approve overrun fix + line cascade) /api/v1/ob/overrun
func (s *EdgeServer) handleOBOverrunV70(w http.ResponseWriter, r *http.Request) {
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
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

	caller := resolveOBUserPrincipalV70(ctx, tx, r, tenant, "")
	if caller.IsViewerRestricted() {
		http.Error(w, "ERR_RBAC_FORBIDDEN: Viewer accounts cannot access the Production Manager Approval Inbox.", http.StatusForbidden)
		return
	}
	factoryID := resolveRequestedFactoryIDV70(r, "")
	if !caller.HasFactoryAccess(factoryID) {
		http.Error(w, "ERR_FACTORY_FORBIDDEN: caller does not have access to factory "+factoryID, http.StatusForbidden)
		return
	}

	analyzeBulletinOverrun := func(bulID string, overrideProduced int, overrideRateHr float64) (map[string]any, error) {
		var bCode, st, po, status, lid, prepBy, propBy string
		var ordQty, cutQty, tgtDay, shiftMin int
		var workHrsDay, tgtHr float64
		var vf, vt, deliv sql.NullTime
		var opsRaw []byte
		err := tx.QueryRowContext(ctx, `
			SELECT COALESCE(bulletin_code, ''), style_code, po_number, status, COALESCE(line_id, 'LINE-01'),
			       COALESCE(order_qty, 0), COALESCE(planned_cut_qty, 0), planned_target_per_day, shift_minutes,
			       COALESCE(working_hours_per_day, 8.0)::double precision, COALESCE(target_per_hour, 0)::double precision,
			       valid_from, valid_to, delivery_date, prepared_by, COALESCE(proposed_by, ''), operations
			FROM public.operation_bulletins_v59
			WHERE tenant_id=$1 AND id=$2::uuid`, tenant, bulID).Scan(
			&bCode, &st, &po, &status, &lid, &ordQty, &cutQty, &tgtDay, &shiftMin,
			&workHrsDay, &tgtHr, &vf, &vt, &deliv, &prepBy, &propBy, &opsRaw,
		)
		if err != nil {
			return nil, err
		}
		if cutQty <= 0 {
			cutQty = ordQty
		}
		if workHrsDay <= 0 {
			workHrsDay = float64(shiftMin) / 60.0
			if workHrsDay <= 0 {
				workHrsDay = 8.0
			}
		}
		if tgtHr <= 0 && tgtDay > 0 {
			tgtHr = roundTo2(float64(tgtDay) / workHrsDay)
		}

		var ops []operationBulletinOp
		_ = json.Unmarshal(opsRaw, &ops)
		lastOpID := ""
		bottleneckOpID := ""
		maxCycle := 0.0
		for _, op := range ops {
			if op.OperationID != "" {
				lastOpID = op.OperationID
			}
			if op.CycleTimePerWS > maxCycle {
				maxCycle = op.CycleTimePerWS
				bottleneckOpID = op.OperationID
			}
		}

		produced := overrideProduced
		actualRateHr := overrideRateHr
		if produced <= 0 && lastOpID != "" {
			_ = tx.QueryRowContext(ctx, `
				SELECT COALESCE(SUM(quantity), 0)
				FROM public.ob_reader_events_v70
				WHERE tenant_id=$1 AND bulletin_id=$2::uuid AND UPPER(operation_id)=UPPER($3)
				  AND event_kind IN ('PIECE_SCAN', 'JOIN_SCAN')`,
				tenant, bulID, lastOpID).Scan(&produced)
		}
		if actualRateHr <= 0 {
			var lastHrQty int
			if lastOpID != "" {
				_ = tx.QueryRowContext(ctx, `
					SELECT COALESCE(SUM(quantity), 0)
					FROM public.ob_reader_events_v70
					WHERE tenant_id=$1 AND bulletin_id=$2::uuid AND UPPER(operation_id)=UPPER($3)
					  AND event_kind IN ('PIECE_SCAN', 'JOIN_SCAN')
					  AND server_timestamp >= clock_timestamp() - interval '60 minutes'`,
					tenant, bulID, lastOpID).Scan(&lastHrQty)
			}
			if lastHrQty > 0 {
				actualRateHr = float64(lastHrQty)
			} else if tgtHr > 0 {
				actualRateHr = tgtHr
			} else {
				actualRateHr = 100.0
			}
		}

		remQty := cutQty - produced
		if remQty < 0 {
			remQty = 0
		}
		remWorkHrs := 0.0
		if remQty > 0 && actualRateHr > 0 {
			remWorkHrs = math.Ceil(float64(remQty) / actualRateHr)
		}

		refStart := time.Now().UTC()
		if vf.Valid && vf.Time.After(refStart) {
			refStart = vf.Time
		}
		plannedEnd := refStart.Add(time.Duration(remWorkHrs) * time.Hour)
		if vt.Valid {
			plannedEnd = vt.Time
		}

		// Project forecast end walking factory calendar from refStart
		forecastEnd := plannedEnd
		if remQty > 0 {
			lpRes, lpErr := computeLinePlanV69(obLinePlanInputV69{
				LineID:            lid,
				OrderQty:          remQty,
				TargetPerDay:      maxIntV70(1, int(math.Round(actualRateHr*workHrsDay))),
				LineAvailableFrom: refStart.UTC().Format("2006-01-02T15:04"),
				WeeklyOffDays:     []string{"Sunday"},
				Holidays:          loadActiveFactoryHolidaysTxV70(ctx, tx, tenant, factoryID),
			})
			if lpErr == nil {
				if parsedEnd := parseOBValidityTimeV67(lpRes.PlannedEnd); parsedEnd != nil {
					forecastEnd = *parsedEnd
				}
			}
		} else {
			forecastEnd = refStart
		}

		overrunDetected := vt.Valid && forecastEnd.After(vt.Time.Add(15*time.Minute))
		overrunHours := 0.0
		if overrunDetected {
			overrunHours = roundTo1(forecastEnd.Sub(vt.Time).Hours())
		}

		// Analyze downstream cascade on the same line if Option 1 (Shift End Date) is chosen
		cascadeImpacts := []map[string]any{}
		hasDeliveryBreach := false
		if overrunDetected && vt.Valid {
			shiftDelta := forecastEnd.Sub(vt.Time)
			dRows, dErr := tx.QueryContext(ctx, `
				SELECT id::text, COALESCE(bulletin_code, ''), style_code, po_number, status, valid_from, valid_to, delivery_date
				FROM public.operation_bulletins_v59
				WHERE tenant_id=$1
				  AND COALESCE(factory_id, 'FAC-01')=$2
				  AND UPPER(COALESCE(line_id, 'LINE-01'))=UPPER($3)
				  AND id <> $4::uuid
				  AND status IN ('SUBMITTED', 'MANAGER_REVIEWED', 'RETURNED', 'CHANGE_FOR_APPROVAL', 'APPROVED', 'IN_PRODUCTION')
				  AND valid_from >= $5
				ORDER BY valid_from ASC`, tenant, factoryID, lid, bulID, vt.Time.Add(-1*time.Hour))
			if dErr == nil {
				for dRows.Next() {
					var dID, dCode, dStyle, dPO, dSt string
					var dFrom, dTo time.Time
					var dDeliv sql.NullTime
					if dRows.Scan(&dID, &dCode, &dStyle, &dPO, &dSt, &dFrom, &dTo, &dDeliv) == nil {
						newFrom := dFrom.Add(shiftDelta)
						newTo := dTo.Add(shiftDelta)
						breach := false
						delivStr := ""
						if dDeliv.Valid {
							delivStr = dDeliv.Time.UTC().Format("02-01-2006")
							if newTo.After(dDeliv.Time.Add(24 * time.Hour)) {
								breach = true
								hasDeliveryBreach = true
							}
						}
						cascadeImpacts = append(cascadeImpacts, map[string]any{
							"bulletin_id":       dID,
							"bulletin_code":     dCode,
							"style_code":        dStyle,
							"po_number":         dPO,
							"status":            dSt,
							"old_start_display": formatOBDateDDMMYYYYV69(&dFrom),
							"old_end_display":   formatOBDateDDMMYYYYV69(&dTo),
							"new_start_iso":     newFrom.UTC().Format("2006-01-02T15:04"),
							"new_end_iso":       newTo.UTC().Format("2006-01-02T15:04"),
							"new_start_display": formatOBDateDDMMYYYYV69(&newFrom),
							"new_end_display":   formatOBDateDDMMYYYYV69(&newTo),
							"delivery_date":     delivStr,
							"delivery_breached": breach,
						})
					}
				}
				_ = dRows.Close()
			}
		}

		// Compute Option 2 required overtime mins/day
		reqOTMinsPerDay := 0
		if overrunDetected && vt.Valid {
			remCalDays := math.Max(1.0, math.Ceil(vt.Time.Sub(refStart).Hours()/24.0))
			extraWorkHrsNeeded := math.Max(1.0, remWorkHrs-(remCalDays*workHrsDay))
			reqOTMinsPerDay = int(math.Ceil((extraWorkHrsNeeded / remCalDays) * 60.0))
		}

		var vtPtr *time.Time
		if vt.Valid {
			t := vt.Time
			vtPtr = &t
		}

		return map[string]any{
			"bulletin_id":             bulID,
			"bulletin_code":           bCode,
			"style_code":              st,
			"po_number":               po,
			"line_id":                 lid,
			"status":                  status,
			"prepared_by":             prepBy,
			"proposed_by":             propBy,
			"planned_cut_qty":         cutQty,
			"produced_qty":            produced,
			"remaining_qty":           remQty,
			"completion_ready":        cutQty > 0 && produced >= cutQty,
			"target_per_hour":         roundTo2(tgtHr),
			"actual_rate_per_hour":    roundTo2(actualRateHr),
			"planned_end_display":     formatOBDateDDMMYYYYV69(vtPtr),
			"forecast_end_iso":        forecastEnd.UTC().Format("2006-01-02T15:04"),
			"forecast_end_display":    formatOBDateDDMMYYYYV69(&forecastEnd),
			"overrun_detected":        overrunDetected,
			"overrun_hours":           overrunHours,
			"bottleneck_operation_id": bottleneckOpID,
			"fix_options": []map[string]any{
				{
					"option_code":                "SHIFT_END_DATE_AND_CASCADE",
					"title":                      "1. Shift End Date & Cascade Next Style on Line",
					"proposed_new_end_iso":       forecastEnd.UTC().Format("2006-01-02T15:04"),
					"proposed_new_end_display":   formatOBDateDDMMYYYYV69(&forecastEnd),
					"downstream_cascades":        cascadeImpacts,
					"downstream_delivery_breach": hasDeliveryBreach,
				},
				{
					"option_code":                "EXTEND_WORKING_HOURS",
					"title":                      "2. Change Working Hours (Add Overtime)",
					"required_overtime_mins_day": reqOTMinsPerDay,
				},
				{
					"option_code":             "ADD_BOTTLENECK_OPERATORS",
					"title":                   "3. Add Operators to Bottleneck Operation",
					"bottleneck_operation_id": bottleneckOpID,
				},
			},
		}, nil
	}

	switch r.Method {
	case http.MethodGet:
		bulID := strings.TrimSpace(r.URL.Query().Get("bulletin_id"))
		if !cutDraftUUID.MatchString(bulID) {
			http.Error(w, "valid bulletin_id UUID is required", http.StatusBadRequest)
			return
		}
		var ovProd int
		var ovRate float64
		_, _ = fmt.Sscanf(r.URL.Query().Get("produced_qty"), "%d", &ovProd)
		_, _ = fmt.Sscanf(r.URL.Query().Get("rate_per_hour"), "%f", &ovRate)
		rep, aErr := analyzeBulletinOverrun(bulID, ovProd, ovRate)
		if aErr != nil {
			http.Error(w, "Bulletin not found", http.StatusNotFound)
			return
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, rep)

	case http.MethodPost:
		var req struct {
			BulletinID         string  `json:"bulletin_id"`
			Action             string  `json:"action"` // propose_fix | approve_fix
			OptionCode         string  `json:"option_code"`
			ProducedQty        int     `json:"produced_qty"`
			RatePerHour        float64 `json:"rate_per_hour"`
			AddOperatorID      string  `json:"add_operator_id"`
			OvertimeMinsPerDay int     `json:"overtime_mins_per_day"`
			Comment            string  `json:"comment"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !cutDraftUUID.MatchString(strings.TrimSpace(req.BulletinID)) {
			http.Error(w, "valid bulletin_id is required", http.StatusBadRequest)
			return
		}
		rep, aErr := analyzeBulletinOverrun(strings.TrimSpace(req.BulletinID), req.ProducedQty, req.RatePerHour)
		if aErr != nil {
			http.Error(w, "Bulletin not found", http.StatusNotFound)
			return
		}
		act := strings.ToLower(strings.TrimSpace(req.Action))
		if act == "" {
			act = "propose_fix"
		}
		opt := strings.ToUpper(strings.TrimSpace(req.OptionCode))
		if opt == "" {
			opt = "SHIFT_END_DATE_AND_CASCADE"
		}

		if act == "propose_fix" {
			if !caller.CanEditBulletin() {
				http.Error(w, "ERR_RBAC_FORBIDDEN: Only IE can propose an overrun fix.", http.StatusForbidden)
				return
			}
			newEndISO, _ := rep["forecast_end_iso"].(string)
			newEndTime := parseOBValidityTimeV67(newEndISO)
			st, _ := rep["style_code"].(string)
			po, _ := rep["po_number"].(string)
			var nextVer int
			_ = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(version_no), 0) + 1 FROM public.operation_bulletins_v59 WHERE tenant_id=$1 AND style_code=$2 AND po_number=$3`, tenant, st, po).Scan(&nextVer)
			var revID string
			if err := tx.QueryRowContext(ctx, `
				INSERT INTO public.operation_bulletins_v59 (
					tenant_id, bulletin_code, factory_id, line_id, product_type_id,
					style_code, po_number, version_no, status,
					buyer, ref_no, size_range, description, fabric,
					shift_minutes, target_efficiency_pct, planned_target_per_day,
					operations, summary, prepared_by,
					valid_from, valid_to, allowed_duration_minutes, order_qty,
					cutting_allowance_pct, planned_cut_qty, target_per_hour, startup_hours, working_hours_per_day, total_planned_hours,
					delivery_date, working_calendar, line_plans,
					parent_approved_id, proposed_by, proposed_at, approval_note, updated_at
				)
				SELECT
					tenant_id, bulletin_code, COALESCE(factory_id, 'FAC-01'), COALESCE(line_id, 'LINE-01'), COALESCE(product_type_id, ''),
					style_code, po_number, $3, 'CHANGE_FOR_APPROVAL',
					buyer, ref_no, size_range, description, fabric,
					shift_minutes, target_efficiency_pct, planned_target_per_day,
					operations, summary, prepared_by,
					valid_from, COALESCE($4, valid_to), allowed_duration_minutes, order_qty,
					COALESCE(cutting_allowance_pct, 0), COALESCE(planned_cut_qty, 0), COALESCE(target_per_hour, 0), COALESCE(startup_hours, 0), COALESCE(working_hours_per_day, 8), COALESCE(total_planned_hours, 0),
					delivery_date, COALESCE(working_calendar, '{}'::jsonb), COALESCE(line_plans, '[]'::jsonb),
					id, $5, clock_timestamp(), $6, clock_timestamp()
				FROM public.operation_bulletins_v59
				WHERE tenant_id=$1 AND id=$2::uuid
				RETURNING id::text`,
				tenant, req.BulletinID, nextVer, newEndTime, caller.UserID, "OVERRUN_FIX:"+opt+" "+strings.TrimSpace(req.Comment)).Scan(&revID); err != nil {
				http.Error(w, "Failed to create overrun proposal revision: "+err.Error(), http.StatusServiceUnavailable)
				return
			}
			appendOBAuditTrailTxV70(ctx, tx, tenant, factoryID, revID, "BULLETIN", revID, "PROPOSE_CHANGE", caller.UserID, caller.Roles,
				map[string]any{"parent_approved_id": req.BulletinID}, map[string]any{"overrun_fix": opt, "forecast_end": newEndISO}, req.Comment)
			createOBNotificationTxV70(ctx, tx, tenant, factoryID, OBRoleProductionManager, "", "OVERRUN_DETECTED", "CRITICAL", revID,
				fmt.Sprintf("Overrun Fix Proposed (%s): %s", opt, st),
				fmt.Sprintf("IE %s proposed overrun fix %s (forecast end %s). Awaits Production Manager approval.", caller.UserID, opt, newEndISO))
			_ = tx.Commit()
			docJSON(w, http.StatusOK, map[string]any{
				"status":               "proposed",
				"proposed_revision_id": revID,
				"option_code":          opt,
				"analysis":             rep,
			})
			return
		}

		if act == "approve_fix" {
			if !caller.CanApproveBulletin(r) {
				http.Error(w, "ERR_RBAC_FORBIDDEN: Only PRODUCTION_MANAGER can approve an overrun fix and line cascade.", http.StatusForbidden)
				return
			}
			prepBy, _ := rep["prepared_by"].(string)
			propBy, _ := rep["proposed_by"].(string)
			curSt, _ := rep["status"].(string)
			if sodErr := checkOBSeparationOfDutiesV70(caller.UserID, prepBy, propBy, curSt); sodErr != nil {
				http.Error(w, sodErr.Error(), http.StatusForbidden)
				return
			}
			newEndISO, _ := rep["forecast_end_iso"].(string)
			newEndTime := parseOBValidityTimeV67(newEndISO)
			cascadedCount := 0
			if opt == "SHIFT_END_DATE_AND_CASCADE" && newEndTime != nil {
				_, _ = tx.ExecContext(ctx, `
					UPDATE public.operation_bulletins_v59
					SET valid_to=$3, status='APPROVED', approved_by=$4, approved_at=clock_timestamp(), updated_at=clock_timestamp()
					WHERE tenant_id=$1 AND id=$2::uuid`, tenant, req.BulletinID, newEndTime, caller.UserID)
				if opts, ok := rep["fix_options"].([]map[string]any); ok && len(opts) > 0 {
					if cascades, ok := opts[0]["downstream_cascades"].([]map[string]any); ok {
						for _, c := range cascades {
							dID, _ := c["bulletin_id"].(string)
							ns, _ := c["new_start_iso"].(string)
							ne, _ := c["new_end_iso"].(string)
							ts := parseOBValidityTimeV67(ns)
							te := parseOBValidityTimeV67(ne)
							if cutDraftUUID.MatchString(dID) && ts != nil && te != nil {
								if _, uErr := tx.ExecContext(ctx, `
									UPDATE public.operation_bulletins_v59
									SET valid_from=$3, valid_to=$4, updated_at=clock_timestamp()
									WHERE tenant_id=$1 AND id=$2::uuid`, tenant, dID, ts, te); uErr == nil {
									cascadedCount++
									appendOBAuditTrailTxV70(ctx, tx, tenant, factoryID, dID, "BULLETIN", dID, "EDIT", caller.UserID, caller.Roles,
										map[string]any{"old_start": c["old_start_display"], "old_end": c["old_end_display"]},
										map[string]any{"new_start": ns, "new_end": ne}, "Cascaded line schedule shift approved by PM")
								}
							}
						}
					}
				}
			} else if opt == "EXTEND_WORKING_HOURS" && req.OvertimeMinsPerDay > 0 {
				// PRD p. 11: Option 2 — change that line's working hours (add approved daily overtime minutes)
				_, _ = tx.ExecContext(ctx, `
					UPDATE public.operation_bulletins_v59
					SET shift_minutes = COALESCE(shift_minutes, 480) + $3,
					    working_hours_per_day = ROUND(((COALESCE(shift_minutes, 480) + $3)::numeric / 60.0), 2),
					    status='APPROVED', approved_by=$4, approved_at=clock_timestamp(), updated_at=clock_timestamp()
					WHERE tenant_id=$1 AND id=$2::uuid`, tenant, req.BulletinID, req.OvertimeMinsPerDay, caller.UserID)
			} else if opt == "ADD_BOTTLENECK_OPERATORS" && strings.TrimSpace(req.AddOperatorID) != "" {
				// PRD p. 11: Option 3 — add operator to the bottleneck operation
				var rawOps []byte
				if tx.QueryRowContext(ctx, `SELECT COALESCE(operations, '[]'::jsonb) FROM public.operation_bulletins_v59 WHERE tenant_id=$1 AND id=$2::uuid`, tenant, req.BulletinID).Scan(&rawOps) == nil {
					var opsList []operationBulletinOp
					if json.Unmarshal(rawOps, &opsList) == nil && len(opsList) > 0 {
						bnIdx := 0
						for i := range opsList {
							if opsList[i].SAM > opsList[bnIdx].SAM {
								bnIdx = i
							}
						}
						cloneOp := opsList[bnIdx]
						cloneOp.OperatorID = strings.TrimSpace(req.AddOperatorID)
						cloneOp.OperationOrder = 1
						opsList = append(opsList, cloneOp)
						if newOpsJSON, mErr := json.Marshal(opsList); mErr == nil {
							_, _ = tx.ExecContext(ctx, `
								UPDATE public.operation_bulletins_v59
								SET operations=$3::jsonb, status='APPROVED', approved_by=$4, approved_at=clock_timestamp(), updated_at=clock_timestamp()
								WHERE tenant_id=$1 AND id=$2::uuid`, tenant, req.BulletinID, string(newOpsJSON), caller.UserID)
						}
					}
				}
			}
			appendOBAuditTrailTxV70(ctx, tx, tenant, factoryID, req.BulletinID, "BULLETIN", req.BulletinID, "APPROVE", caller.UserID, caller.Roles,
				nil, map[string]any{"overrun_fix": opt, "cascaded_downstream_bulletins": cascadedCount}, req.Comment)
			_ = tx.Commit()
			docJSON(w, http.StatusOK, map[string]any{
				"status":                        "approved_and_applied",
				"option_code":                   opt,
				"cascaded_downstream_bulletins": cascadedCount,
			})
			return
		}

		http.Error(w, "Unsupported action: "+act, http.StatusBadRequest)

	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func maxIntV70(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func enrichBulletinV70ColsTx(ctx context.Context, tx *sql.Tx, tenant string, rec *operationBulletinRecord) {
	if tx == nil || rec == nil || rec.ID == "" {
		return
	}
	if _, err := tx.ExecContext(ctx, "SAVEPOINT sp_enrich_ob_v70"); err != nil {
		return
	}
	var deliv sql.NullTime
	var propAt, relAt, cancAt sql.NullTime
	var calRaw, lpRaw []byte
	err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(bulletin_code, ''), COALESCE(factory_id, 'FAC-01'), COALESCE(line_id, 'LINE-01'), COALESCE(product_type_id, ''),
		       COALESCE(cutting_allowance_pct, 0)::double precision, COALESCE(planned_cut_qty, 0),
		       COALESCE(target_per_hour, 0)::double precision, COALESCE(startup_hours, 0)::double precision,
		       COALESCE(working_hours_per_day, 8.0)::double precision, COALESCE(total_planned_hours, 0),
		       delivery_date, COALESCE(working_calendar, '{}'::jsonb), COALESCE(line_plans, '[]'::jsonb),
		       COALESCE(rejection_comment, ''), COALESCE(parent_approved_id::text, ''),
		       COALESCE(proposed_by, ''), proposed_at, released_at,
		       COALESCE(cancel_reason, ''), COALESCE(cancelled_by, ''), cancelled_at
		FROM public.operation_bulletins_v59
		WHERE tenant_id=$1 AND id=$2::uuid`, tenant, rec.ID).Scan(
		&rec.BulletinCode, &rec.FactoryID, &rec.LineID, &rec.ProductTypeID,
		&rec.CuttingAllowancePct, &rec.PlannedCutQty, &rec.TargetPerHour, &rec.StartupHours,
		&rec.WorkingHoursPerDay, &rec.TotalPlannedHours, &deliv, &calRaw, &lpRaw,
		&rec.RejectionComment, &rec.ParentApprovedID,
		&rec.ProposedBy, &propAt, &relAt, &rec.CancelReason, &rec.CancelledBy, &cancAt,
	)
	if err != nil {
		_, _ = tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT sp_enrich_ob_v70")
		_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_enrich_ob_v70")
		return
	}
	_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_enrich_ob_v70")
	if deliv.Valid {
		rec.DeliveryDate = deliv.Time.UTC().Format("2006-01-02")
	}
	if len(calRaw) > 0 {
		rec.WorkingCalendar = json.RawMessage(calRaw)
	}
	if len(lpRaw) > 0 {
		rec.LinePlans = json.RawMessage(lpRaw)
	}
	if propAt.Valid {
		t := propAt.Time
		rec.ProposedAt = &t
	}
	if relAt.Valid {
		t := relAt.Time
		rec.ReleasedAt = &t
	}
	if cancAt.Valid {
		t := cancAt.Time
		rec.CancelledAt = &t
	}
}

func persistBulletinV70ColsTx(
	ctx context.Context,
	tx *sql.Tx,
	tenant, factoryID, lineID, targetID, parentApprovedID string,
	req operationBulletinSaveRequest,
	action, nextStatus, actor string,
) {
	if tx == nil || targetID == "" {
		return
	}
	var existingCode string
	if _, spE := tx.ExecContext(ctx, "SAVEPOINT sp_chk_bcode_v70"); spE == nil {
		_ = tx.QueryRowContext(ctx, `SELECT COALESCE(bulletin_code, '') FROM public.operation_bulletins_v59 WHERE tenant_id=$1 AND id=$2::uuid`, tenant, targetID).Scan(&existingCode)
		_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_chk_bcode_v70")
	}
	bCode := strings.TrimSpace(req.BulletinCode)
	if bCode == "" {
		bCode = existingCode
	}
	if bCode == "" {
		bCode = generateBulletinCodeTxV70(ctx, tx, tenant, factoryID)
	}

	cutQty := req.PlannedCutQty
	if cutQty <= 0 && req.OrderQty > 0 {
		cutQty = int(math.Ceil(float64(req.OrderQty)*(1.0+math.Max(0, req.CuttingAllowancePct)/100.0) - 1e-9))
	}
	workHrs := req.WorkingHoursPerDay
	if workHrs <= 0 {
		workHrs = roundTo2(float64(req.ShiftMinutes) / 60.0)
		if workHrs <= 0 {
			workHrs = 8.0
		}
	}
	tgtHr := req.TargetPerHour
	if tgtHr <= 0 && req.PlannedTargetPerDay > 0 {
		tgtHr = roundTo2(float64(req.PlannedTargetPerDay) / workHrs)
	}
	totHrs := req.TotalPlannedHours
	if totHrs <= 0 && cutQty > 0 && req.PlannedTargetPerDay > 0 {
		prodHrs := (float64(cutQty) / float64(req.PlannedTargetPerDay)) * workHrs
		totHrs = int(math.Ceil(prodHrs + math.Max(0, req.StartupHours) - 1e-9))
	}

	calRaw := req.WorkingCalendar
	if len(calRaw) == 0 {
		calRaw = req.CalendarPlan
	}
	var autoValidTo *time.Time
	if req.OrderQty > 0 && req.PlannedTargetPerDay > 0 && strings.TrimSpace(req.ValidFrom) != "" {
		planIn := obLinePlanInputV69{
			LineID:            lineID,
			OrderQty:          req.OrderQty,
			CutAllowancePct:   req.CuttingAllowancePct,
			TargetPerDay:      req.PlannedTargetPerDay,
			StartupHours:      req.StartupHours,
			LineAvailableFrom: strings.TrimSpace(req.ValidFrom),
			DeliveryDate:      strings.TrimSpace(req.DeliveryDate),
		}
		if len(calRaw) > 0 && json.Valid(calRaw) {
			_ = json.Unmarshal(calRaw, &planIn)
			planIn.LineID = lineID
			planIn.OrderQty = req.OrderQty
			planIn.CutAllowancePct = req.CuttingAllowancePct
			planIn.TargetPerDay = req.PlannedTargetPerDay
			planIn.StartupHours = req.StartupHours
			planIn.LineAvailableFrom = strings.TrimSpace(req.ValidFrom)
		}
		if len(planIn.Shifts) == 0 {
			shiftMins := req.ShiftMinutes
			if shiftMins <= 0 {
				shiftMins = 480
			}
			startMin := 9 * 60
			if shiftMins >= 300 {
				endMin := startMin + shiftMins + 30
				if endMin > 23*60+59 {
					endMin = 23*60 + 59
				}
				planIn.Shifts = []obTimeWindowV69{{Start: "09:00", End: fmt.Sprintf("%02d:%02d", endMin/60, endMin%60)}}
				planIn.Breaks = []obTimeWindowV69{{Start: "13:00", End: "13:30"}}
			} else {
				endMin := startMin + shiftMins
				if endMin > 23*60+59 {
					endMin = 23*60 + 59
				}
				planIn.Shifts = []obTimeWindowV69{{Start: "09:00", End: fmt.Sprintf("%02d:%02d", endMin/60, endMin%60)}}
				planIn.Breaks = nil
			}
		}
		if len(planIn.WeeklyOffDays) == 0 && !planIn.WeeklyOffConfigured {
			planIn.WeeklyOffDays = []string{"Sunday"}
		}
		if len(planIn.Holidays) == 0 && !planIn.WeeklyOffConfigured {
			planIn.Holidays = loadActiveFactoryHolidaysTxV70(ctx, tx, tenant, factoryID)
		}
		if planRes, pErr := computeLinePlanV69(planIn); pErr == nil {
			cutQty = planRes.PlannedCutQty
			workHrs = planRes.WorkingHoursPerDay
			tgtHr = planRes.TargetPerHour
			totHrs = planRes.TotalPlannedHours
			if planRes.PlannedEnd != "" {
				autoValidTo = parseOBValidityTimeV67(planRes.PlannedEnd)
			}
		}
	}

	var delivDate any
	if dStr := strings.TrimSpace(req.DeliveryDate); dStr != "" {
		if dt, err := time.Parse("2006-01-02", dStr); err == nil {
			delivDate = dt.Format("2006-01-02")
		} else if dt2, err2 := time.Parse("02-01-2006", dStr); err2 == nil {
			delivDate = dt2.Format("2006-01-02")
		} else if dt3, err3 := time.Parse("01/02/2006", dStr); err3 == nil {
			delivDate = dt3.Format("2006-01-02")
		}
	}

	calStr := "{}"
	if len(calRaw) > 0 && json.Valid(calRaw) {
		calStr = string(calRaw)
	}
	lpStr := "[]"
	if len(req.LinePlans) > 0 && json.Valid(req.LinePlans) {
		lpStr = string(req.LinePlans)
	}

	var parentUUID any
	if cutDraftUUID.MatchString(strings.TrimSpace(parentApprovedID)) {
		parentUUID = strings.TrimSpace(parentApprovedID)
	}

	propBy := ""
	setProposedNow := false
	if nextStatus == "CHANGE_FOR_APPROVAL" {
		propBy = actor
		setProposedNow = true
	}
	setReleasedNow := nextStatus == "COMPLETED" || nextStatus == "CANCELLED" || nextStatus == "WITHDRAWN"
	setCancelledNow := nextStatus == "CANCELLED"

	_ = execWithSavepointV70(ctx, tx, "sp_persist_ob_v70", `
		UPDATE public.operation_bulletins_v59
		SET bulletin_code = CASE WHEN bulletin_code = '' THEN $3 ELSE bulletin_code END,
		    factory_id = $4,
		    line_id = $5,
		    product_type_id = CASE WHEN $6 <> '' THEN $6 ELSE product_type_id END,
		    cutting_allowance_pct = $7,
		    planned_cut_qty = CASE WHEN $8 > 0 THEN $8 ELSE planned_cut_qty END,
		    target_per_hour = CASE WHEN $9 > 0 THEN $9 ELSE target_per_hour END,
		    startup_hours = $10,
		    working_hours_per_day = $11,
		    total_planned_hours = CASE WHEN $12 > 0 THEN $12 ELSE total_planned_hours END,
		    delivery_date = COALESCE($13::date, delivery_date),
		    working_calendar = CASE WHEN $14::jsonb <> '{}'::jsonb THEN $14::jsonb ELSE working_calendar END,
		    line_plans = CASE WHEN $15::jsonb <> '[]'::jsonb THEN $15::jsonb ELSE line_plans END,
		    rejection_comment = CASE WHEN $16 <> '' THEN $16 ELSE rejection_comment END,
		    parent_approved_id = COALESCE($17::uuid, parent_approved_id),
		    proposed_by = CASE WHEN $18 <> '' THEN $18 ELSE proposed_by END,
		    proposed_at = CASE WHEN $19 THEN clock_timestamp() ELSE proposed_at END,
		    released_at = CASE WHEN $20 THEN clock_timestamp() ELSE released_at END,
		    cancel_reason = CASE WHEN $21 <> '' THEN $21 ELSE cancel_reason END,
		    cancelled_by = CASE WHEN $22 THEN $23 ELSE cancelled_by END,
		    cancelled_at = CASE WHEN $22 THEN clock_timestamp() ELSE cancelled_at END,
		    valid_to = COALESCE($24::timestamptz, valid_to)
		WHERE tenant_id = $1 AND id = $2::uuid`,
		tenant, targetID, bCode, factoryID, lineID, strings.ToUpper(strings.TrimSpace(req.ProductTypeID)),
		roundTo2(req.CuttingAllowancePct), cutQty, tgtHr, roundTo2(req.StartupHours), workHrs, totHrs,
		delivDate, calStr, lpStr, strings.TrimSpace(req.ReviewComment), parentUUID,
		propBy, setProposedNow, setReleasedNow, strings.TrimSpace(req.CancelReason), setCancelledNow, actor, autoValidTo,
	)
}

// validateOBResourcesTxV71 validates Q1 (Operation Library rule) and Q3 (only active/working
// operators, capable working machines, and IN_SERVICE readers) before submit/propose_change/approve.
func validateOBResourcesTxV71(ctx context.Context, tx *sql.Tx, tenant, factoryID string, ops []operationBulletinOp) error {
	if tx == nil || len(ops) == 0 {
		return nil
	}
	fid := normalizeFactoryIDV70(factoryID)
	if _, spErr := tx.ExecContext(ctx, "SAVEPOINT sp_val_ob_res_v71"); spErr != nil {
		return nil
	}
	rollbackSavepoint := func() {
		_, _ = tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT sp_val_ob_res_v71")
		_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_val_ob_res_v71")
	}

	// Q1: Operation Library check (enforced when this factory/tenant has active library operations)
	libActive := map[string]bool{}
	libCaps := map[string][]string{}
	libRows, libErr := tx.QueryContext(ctx, `
		SELECT UPPER(op_code), array_to_string(COALESCE(capable_machine_types, ARRAY[machine_type]::text[]), ',')
		FROM public.ob_master_operations_v61
		WHERE tenant_id=$1 AND COALESCE(factory_id, 'FAC-01')=$2 AND active=true`, tenant, fid)
	if libErr != nil {
		rollbackSavepoint()
		return nil
	}
	for libRows.Next() {
		var code, capsRaw string
		if libRows.Scan(&code, &capsRaw) == nil && code != "" {
			libActive[code] = true
			for _, part := range strings.Split(capsRaw, ",") {
				if p := strings.TrimSpace(part); p != "" {
					libCaps[code] = append(libCaps[code], canonicalMachineClassForIECode(p))
				}
			}
		}
	}
	_ = libRows.Close()

	if len(libActive) > 0 {
		for _, op := range ops {
			code := strings.ToUpper(strings.TrimSpace(op.OperationID))
			if code != "" && !libActive[code] {
				_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_val_ob_res_v71")
				return fmt.Errorf("ERR_OP_NOT_IN_LIBRARY: %s must be added to the Operation Library first", code)
			}
		}
	}

	// Q3: Active operator, working & capable machine, and IN_SERVICE reader checks
	for _, op := range ops {
		optrID := strings.ToUpper(strings.TrimSpace(op.OperatorID))
		if optrID != "" {
			var active bool
			var st string
			if err := tx.QueryRowContext(ctx, `
				SELECT active, UPPER(COALESCE(status, 'ACTIVE'))
				FROM public.workers
				WHERE tenant_id=$1 AND UPPER(id)=$2`, tenant, optrID).Scan(&active, &st); err != nil && err != sql.ErrNoRows {
				_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_val_ob_res_v71`)
			} else if err == nil {
				if !active || st != "ACTIVE" {
					_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_val_ob_res_v71")
					return fmt.Errorf("ERR_RESOURCE_INACTIVE: operator %s is %s (active=%v) and cannot be assigned", optrID, st, active)
				}
			}
		}

		mcID := strings.ToUpper(strings.TrimSpace(op.MachineID))
		if mcID == "" {
			mcID = strings.ToUpper(strings.TrimSpace(op.WorkstationID))
		}
		if mcID != "" {
			var active bool
			var st, mcType string
			if err := tx.QueryRowContext(ctx, `
				SELECT active, UPPER(COALESCE(status, 'WORKING')), COALESCE(machine_type, '')
				FROM public.machine_roster
				WHERE tenant_id=$1 AND UPPER(id)=$2`, tenant, mcID).Scan(&active, &st, &mcType); err != nil && err != sql.ErrNoRows {
				_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_val_ob_res_v71`)
			} else if err == nil {
				if !active || (st != "WORKING" && st != "ACTIVE" && st != "OPERATIONAL") {
					_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_val_ob_res_v71")
					return fmt.Errorf("ERR_MACHINE_UNAVAILABLE: machine %s is %s (active=%v) and cannot be assigned", mcID, st, active)
				}
				mcCanon := canonicalMachineClassForIECode(mcType)
				opCode := strings.ToUpper(strings.TrimSpace(op.OperationID))
				if mcCanon != "" {
					allowed := false
					if caps := libCaps[opCode]; len(caps) > 0 {
						for _, c := range caps {
							if c == mcCanon {
								allowed = true
								break
							}
						}
					} else if op.MachineType != "" {
						allowed = canonicalMachineClassForIECode(op.MachineType) == mcCanon
					} else {
						allowed = true
					}
					if !allowed {
						_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_val_ob_res_v71")
						return fmt.Errorf("ERR_MACHINE_TYPE_MISMATCH: machine %s (%s) cannot perform operation %s (%s)", mcID, mcType, opCode, op.MachineType)
					}
				}
			}
		}

		rdrID := strings.ToUpper(strings.TrimSpace(op.ReaderID))
		if rdrID != "" {
			var st string
			if err := tx.QueryRowContext(ctx, `
				SELECT UPPER(COALESCE(status, 'IN_SERVICE'))
				FROM public.rfid_readers_v67
				WHERE tenant_id=$1 AND UPPER(reader_id)=$2`, tenant, rdrID).Scan(&st); err != nil && err != sql.ErrNoRows {
				_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_val_ob_res_v71`)
			} else if err == nil {
				if st != "IN_SERVICE" {
					_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_val_ob_res_v71")
					return fmt.Errorf("ERR_READER_OUT_OF_SERVICE: reader %s is %s and cannot be assigned", rdrID, st)
				}
			}
		}
	}

	_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_val_ob_res_v71")
	return nil
}

func listAllOBVersionsFilteredV70(
	ctx context.Context,
	tx *sql.Tx,
	tenant, factoryID, statusFilter, lineFilter, fromRaw, toRaw string,
	viewerRestricted bool,
) []operationBulletinVersionMeta {
	st := strings.ToUpper(strings.TrimSpace(statusFilter))
	ln := strings.ToUpper(strings.TrimSpace(lineFilter))
	qFrom := parseOBValidityTimeV67(fromRaw)
	qTo := parseOBValidityTimeV67(toRaw)

	if _, spErr := tx.ExecContext(ctx, "SAVEPOINT sp_list_ob_v70"); spErr == nil {
		rows, err := tx.QueryContext(ctx, `
			SELECT id::text, COALESCE(bulletin_code, ''), COALESCE(factory_id, 'FAC-01'), COALESCE(line_id, 'LINE-01'), COALESCE(product_type_id, ''),
			       style_code, po_number, version_no, status, buyer, ref_no,
			       COALESCE((summary->>'total_sam')::double precision, 0),
			       COALESCE((summary->>'total_manpower')::int, 0),
			       COALESCE((summary->>'peak_target')::int, 0),
			       COALESCE(jsonb_array_length(operations), 0),
			       valid_from, valid_to,
			       prepared_by, reviewed_by, approved_by, approved_at, updated_at
			FROM public.operation_bulletins_v59
			WHERE tenant_id=$1
			  AND COALESCE(factory_id, 'FAC-01')=$2
			  AND ($3='' OR UPPER(status)=$3)
			  AND ($4='' OR UPPER(COALESCE(line_id, 'LINE-01'))=$4)
			  AND ($5=false OR status IN ('APPROVED', 'IN_PRODUCTION', 'COMPLETED'))
			ORDER BY updated_at DESC LIMIT 100`,
			tenant, normalizeFactoryIDV70(factoryID), st, ln, viewerRestricted)
		if err == nil {
			out := []operationBulletinVersionMeta{}
			for rows.Next() {
				var m operationBulletinVersionMeta
				var vf, vt, appAt sql.NullTime
				if rows.Scan(&m.ID, &m.BulletinCode, &m.FactoryID, &m.LineID, &m.ProductTypeID,
					&m.StyleCode, &m.PONumber, &m.VersionNo, &m.Status, &m.Buyer, &m.RefNo,
					&m.TotalSAM, &m.TotalManpower, &m.PeakTarget, &m.OpCount,
					&vf, &vt, &m.PreparedBy, &m.ReviewedBy, &m.ApprovedBy, &appAt, &m.UpdatedAt) == nil {
					if qFrom != nil && vt.Valid && vt.Time.Before(*qFrom) {
						continue
					}
					if qTo != nil && vf.Valid && vf.Time.After(*qTo) {
						continue
					}
					if vf.Valid {
						t := vf.Time
						m.ValidFromDisplay = formatOBDateDDMMYYYYV69(&t)
					}
					if vt.Valid {
						t := vt.Time
						m.ValidToDisplay = formatOBDateDDMMYYYYV69(&t)
					}
					if appAt.Valid {
						t := appAt.Time
						m.ApprovedAt = &t
					}
					out = append(out, m)
				}
			}
			_ = rows.Close()
			_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_list_ob_v70")
			return out
		}
		_, _ = tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT sp_list_ob_v70")
		_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_list_ob_v70")
	}
	return listAllOBVersions(ctx, tx, tenant)
}
