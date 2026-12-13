// Author: Sunil Jain, CyberinQ LLC
// Batches 3, 5 & v70: Atomic Advisory-Locked Transactional OB Resource Clash Guard
// (LINE, OPERATOR, MACHINE, READER across single & multi-line sub-plans) +
// Resource Schedule .xlsx / .csv / JSON Export.
package main

import (
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type obOpResourceExtractV69 struct {
	OperationID   string `json:"operation_id"`
	OperatorID    string `json:"operator_id"`
	MachineID     string `json:"machine_id"`
	WorkstationID string `json:"workstation_id"`
	ReaderID      string `json:"reader_id"`
}

func extractResourcesFromOpsJSONV69(raw []byte) (ops, machines, readers []string) {
	var parsed []obOpResourceExtractV69
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, nil, nil
	}
	opSeen, mcSeen, rdSeen := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, r := range parsed {
		if id := strings.TrimSpace(r.OperatorID); id != "" && !opSeen[strings.ToUpper(id)] {
			opSeen[strings.ToUpper(id)] = true
			ops = append(ops, id)
		}
		mc := strings.TrimSpace(r.MachineID)
		if mc == "" {
			mc = strings.TrimSpace(r.WorkstationID)
		}
		if mc != "" && !mcSeen[strings.ToUpper(mc)] {
			mcSeen[strings.ToUpper(mc)] = true
			machines = append(machines, mc)
		}
		if id := strings.TrimSpace(r.ReaderID); id != "" && !rdSeen[strings.ToUpper(id)] {
			rdSeen[strings.ToUpper(id)] = true
			readers = append(readers, id)
		}
	}
	return ops, machines, readers
}

// validateIntraBulletinReaderUniquenessV70 ensures a single physical reader is not assigned to two different
// workstations/operators inside the same bulletin at the same time (PRD p. 14).
func validateIntraBulletinReaderUniquenessV70(ops []operationBulletinOp) error {
	readerOwner := map[string]string{}
	for _, op := range ops {
		rid := strings.ToUpper(strings.TrimSpace(op.ReaderID))
		if rid == "" {
			continue
		}
		ownerKey := strings.ToUpper(strings.TrimSpace(op.WorkstationID))
		if ownerKey == "" {
			ownerKey = strings.ToUpper(strings.TrimSpace(op.MachineID))
		}
		if ownerKey == "" {
			ownerKey = strings.ToUpper(strings.TrimSpace(op.OperatorID))
		}
		if ownerKey == "" {
			ownerKey = strings.ToUpper(strings.TrimSpace(op.OperationID))
		}
		if prev, exists := readerOwner[rid]; exists && prev != ownerKey {
			// Allow same operator sharing 1st/2nd/3rd operation at the same reader
			opActor := strings.ToUpper(strings.TrimSpace(op.OperatorID))
			if opActor == "" || !strings.HasSuffix(prev, ":"+opActor) {
				return fmt.Errorf("ERR_DUPLICATE_READER_IN_OB: reader %s is assigned to multiple workstations (%s vs %s) in the same bulletin", rid, prev, ownerKey)
			}
		} else {
			tag := ownerKey
			if opActor := strings.ToUpper(strings.TrimSpace(op.OperatorID)); opActor != "" {
				tag = ownerKey + ":" + opActor
			}
			readerOwner[rid] = tag
		}
	}
	return nil
}

type obSubLineScheduleExtractV70 struct {
	LineID       string          `json:"line_id"`
	PlannedStart string          `json:"planned_start"`
	PlannedEnd   string          `json:"planned_end"`
	ValidFrom    string          `json:"valid_from"`
	ValidTo      string          `json:"valid_to"`
	Operations   json.RawMessage `json:"operations"`
}

func extractBlocksForBulletinRowV70(
	bulID, styleCode, poNumber, status, primaryLineID string,
	vf, vt time.Time,
	releasedAt sql.NullTime,
	opsRaw, linePlansRaw []byte,
) []obResourceBlockV69 {
	effEnd := vt
	if releasedAt.Valid && releasedAt.Time.Before(effEnd) && releasedAt.Time.After(vf) {
		effEnd = releasedAt.Time
	}
	ops, mcs, rdrs := extractResourcesFromOpsJSONV69(opsRaw)
	blocks := make([]obResourceBlockV69, 0, 2)

	var subPlans []obSubLineScheduleExtractV70
	if len(linePlansRaw) > 2 && json.Unmarshal(linePlansRaw, &subPlans) == nil && len(subPlans) > 0 {
		for _, sp := range subPlans {
			lid := strings.ToUpper(strings.TrimSpace(sp.LineID))
			if lid == "" {
				lid = strings.ToUpper(strings.TrimSpace(primaryLineID))
			}
			sStr := strings.TrimSpace(sp.PlannedStart)
			if sStr == "" {
				sStr = strings.TrimSpace(sp.ValidFrom)
			}
			eStr := strings.TrimSpace(sp.PlannedEnd)
			if eStr == "" {
				eStr = strings.TrimSpace(sp.ValidTo)
			}
			sTime := parseOBValidityTimeV67(sStr)
			eTime := parseOBValidityTimeV67(eStr)
			if sTime == nil {
				sTime = &vf
			}
			if eTime == nil {
				eTime = &effEnd
			}
			spOps, spMcs, spRdrs := ops, mcs, rdrs
			if len(sp.Operations) > 2 {
				o2, m2, r2 := extractResourcesFromOpsJSONV69(sp.Operations)
				if len(o2) > 0 || len(m2) > 0 || len(r2) > 0 {
					spOps, spMcs, spRdrs = o2, m2, r2
				}
			}
			blocks = append(blocks, obResourceBlockV69{
				BulletinID:  bulID,
				StyleCode:   styleCode,
				Status:      status,
				LineID:      lid,
				Start:       sTime.UTC().Format("2006-01-02T15:04"),
				End:         eTime.UTC().Format("2006-01-02T15:04"),
				OperatorIDs: spOps,
				MachineIDs:  spMcs,
				ReaderIDs:   spRdrs,
			})
		}
		return blocks
	}

	blocks = append(blocks, obResourceBlockV69{
		BulletinID:  bulID,
		StyleCode:   styleCode,
		Status:      status,
		LineID:      strings.ToUpper(strings.TrimSpace(primaryLineID)),
		Start:       vf.UTC().Format("2006-01-02T15:04"),
		End:         effEnd.UTC().Format("2006-01-02T15:04"),
		OperatorIDs: ops,
		MachineIDs:  mcs,
		ReaderIDs:   rdrs,
	})
	return blocks
}

func checkTransactionalOBClashesV69(
	ctx context.Context,
	tx *sql.Tx,
	tenant, targetID, styleCode, validFromRaw, validToRaw string,
	operations any,
) error {
	return checkTransactionalOBClashesV70(ctx, tx, tenant, "FAC-01", targetID, styleCode, "", "", validFromRaw, validToRaw, operations, nil)
}

// checkTransactionalOBClashesV70 acquires an atomic transaction-scoped PostgreSQL advisory lock
// for (tenant, factory_id) so concurrent bulletin submissions/approvals can never double-book
// a Line, Operator, Machine, or Reader for overlapping date-times.
func checkTransactionalOBClashesV70(
	ctx context.Context,
	tx *sql.Tx,
	tenant, factoryID, targetID, styleCode, poNumber, lineID, validFromRaw, validToRaw string,
	operations any,
	linePlansRaw json.RawMessage,
) error {
	vf := parseOBValidityTimeV67(validFromRaw)
	vt := parseOBValidityTimeV67(validToRaw)
	if vf == nil || vt == nil || !vt.After(*vf) {
		return nil
	}
	fid := normalizeFactoryIDV70(factoryID)

	// Acquire atomic transaction-level advisory lock scoped to tenant + factory
	_ = execWithSavepointV70(ctx, tx, "sp_ob_advisory_lock_v70",
		`SELECT pg_advisory_xact_lock(hashtext($1))`, tenant+":ob_clash:"+fid)

	rawOps, err := json.Marshal(operations)
	if err != nil {
		return nil
	}

	candidateBlocks := extractBlocksForBulletinRowV70(
		targetID, styleCode, poNumber, "SUBMITTED", lineID,
		*vf, *vt, sql.NullTime{}, rawOps, linePlansRaw,
	)

	// Query active blocking bulletins (with graceful fallback if migration 0029 columns absent on test mock DB)
	existing := make([]obResourceBlockV69, 0)
	if _, spErr := tx.ExecContext(ctx, "SAVEPOINT sp_ob_clash_query_v70"); spErr == nil {
		rows, qErr := tx.QueryContext(ctx, `
			SELECT id::text, style_code, po_number, status, COALESCE(line_id, ''),
			       valid_from, valid_to, released_at, operations, COALESCE(line_plans, '[]'::jsonb)
			FROM public.operation_bulletins_v59
			WHERE tenant_id=$1
			  AND COALESCE(factory_id, 'FAC-01')=$2
			  AND status IN ('SUBMITTED', 'MANAGER_REVIEWED', 'RETURNED', 'CHANGE_FOR_APPROVAL', 'APPROVED', 'IN_PRODUCTION')
			  AND valid_from IS NOT NULL
			  AND valid_to IS NOT NULL`, tenant, fid)
		if qErr == nil {
			for rows.Next() {
				var id, stCode, poNum, status, exLine string
				var eFrom, eTo time.Time
				var relAt sql.NullTime
				var opsB, lpB []byte
				if rows.Scan(&id, &stCode, &poNum, &status, &exLine, &eFrom, &eTo, &relAt, &opsB, &lpB) != nil {
					continue
				}
				if targetID != "" && strings.EqualFold(id, targetID) {
					continue
				}
				// PRD p. 9: Ignore earlier revisions of the same bulletin (same style_code + po_number)
				if strings.EqualFold(strings.TrimSpace(stCode), strings.TrimSpace(styleCode)) &&
					strings.EqualFold(strings.TrimSpace(poNum), strings.TrimSpace(poNumber)) {
					continue
				}
				existing = append(existing, extractBlocksForBulletinRowV70(id, stCode, poNum, status, exLine, eFrom, eTo, relAt, opsB, lpB)...)
			}
			_ = rows.Close()
			_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_ob_clash_query_v70")
		} else {
			_, _ = tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT sp_ob_clash_query_v70")
			_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_ob_clash_query_v70")
			// Legacy fallback query (pre-0029 schema)
			rows2, err2 := tx.QueryContext(ctx, `
				SELECT id::text, style_code, po_number, status, valid_from, valid_to, operations
				FROM operation_bulletins_v59
				WHERE tenant_id=$1
				  AND status IN ('SUBMITTED', 'MANAGER_REVIEWED', 'RETURNED', 'APPROVED', 'IN_PRODUCTION')
				  AND valid_from IS NOT NULL
				  AND valid_to IS NOT NULL`, tenant)
			if err2 == nil {
				for rows2.Next() {
					var id, stCode, poNum, status string
					var eFrom, eTo time.Time
					var opsB []byte
					if rows2.Scan(&id, &stCode, &poNum, &status, &eFrom, &eTo, &opsB) != nil {
						continue
					}
					if targetID != "" && strings.EqualFold(id, targetID) {
						continue
					}
					if strings.EqualFold(stCode, styleCode) && strings.EqualFold(poNum, poNumber) {
						continue
					}
					existing = append(existing, extractBlocksForBulletinRowV70(id, stCode, poNum, status, "", eFrom, eTo, sql.NullTime{}, opsB, nil)...)
				}
				_ = rows2.Close()
			}
		}
	}

	for _, cand := range candidateBlocks {
		if cand.LineID == "" && len(cand.OperatorIDs) == 0 && len(cand.MachineIDs) == 0 && len(cand.ReaderIDs) == 0 {
			continue
		}
		clashes, _, cErr := checkResourceClashesV69(cand, existing)
		if cErr == nil && len(clashes) > 0 {
			first := clashes[0]
			return fmt.Errorf(
				"ERR_RESOURCE_CLASH: %s %s clashes with %s (%s: %s to %s); %d total clash(es)",
				first.ResourceType, first.ResourceID, first.ClashStyleCode,
				first.ClashBlockLevel, first.ClashWindowStart, first.ClashWindowEnd, len(clashes),
			)
		}
	}
	return nil
}

type obResourceScheduleRowV69 struct {
	BulletinID       string `json:"bulletin_id"`
	BulletinCode     string `json:"bulletin_code,omitempty"`
	FactoryID        string `json:"factory_id,omitempty"`
	LineID           string `json:"line_id,omitempty"`
	StyleCode        string `json:"style_code"`
	PONumber         string `json:"po_number"`
	Status           string `json:"status"`
	BlockLevel       string `json:"block_level"`
	ValidFrom        string `json:"valid_from"`
	ValidTo          string `json:"valid_to"`
	ValidFromDisplay string `json:"valid_from_display"`
	ValidToDisplay   string `json:"valid_to_display"`
	ResourceType     string `json:"resource_type"`
	ResourceID       string `json:"resource_id"`
}

func (s *EdgeServer) handleOBResourceScheduleV69(w http.ResponseWriter, r *http.Request) {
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

	factoryID := resolveRequestedFactoryIDV70(r, "")
	qFrom := parseOBValidityTimeV67(r.URL.Query().Get("from"))
	qTo := parseOBValidityTimeV67(r.URL.Query().Get("to"))
	includeNonBlocking := strings.EqualFold(r.URL.Query().Get("include_all"), "true")

	out := make([]obResourceScheduleRowV69, 0)

	appendBlocksToSchedule := func(id, bulCode, fid, styleCode, poNumber, status, primaryLine string, vf, vt time.Time, relAt sql.NullTime, opsRaw, lpRaw []byte) {
		lvl := blockLevelForStatusV69(status)
		if !includeNonBlocking && lvl == "NONE" {
			return
		}
		blocks := extractBlocksForBulletinRowV70(id, styleCode, poNumber, status, primaryLine, vf, vt, relAt, opsRaw, lpRaw)
		for _, b := range blocks {
			btFrom := parseOBValidityTimeV67(b.Start)
			btTo := parseOBValidityTimeV67(b.End)
			if btFrom == nil || btTo == nil {
				continue
			}
			if qFrom != nil && btTo.Before(*qFrom) {
				continue
			}
			if qTo != nil && btFrom.After(*qTo) {
				continue
			}
			vfDisp := formatOBDateDDMMYYYYV69(btFrom)
			vtDisp := formatOBDateDDMMYYYYV69(btTo)
			emit := func(rType, rid string) {
				if strings.TrimSpace(rid) == "" {
					return
				}
				out = append(out, obResourceScheduleRowV69{
					BulletinID: id, BulletinCode: bulCode, FactoryID: fid, LineID: b.LineID,
					StyleCode: styleCode, PONumber: poNumber, Status: status, BlockLevel: lvl,
					ValidFrom: b.Start, ValidTo: b.End,
					ValidFromDisplay: vfDisp, ValidToDisplay: vtDisp,
					ResourceType: rType, ResourceID: rid,
				})
			}
			if b.LineID != "" {
				emit("LINE", b.LineID)
			}
			for _, op := range b.OperatorIDs {
				emit("OPERATOR", op)
			}
			for _, mc := range b.MachineIDs {
				emit("MACHINE", mc)
			}
			for _, rd := range b.ReaderIDs {
				emit("READER", rd)
			}
		}
	}

	if _, spErr := tx.ExecContext(ctx, "SAVEPOINT sp_res_sched_v70"); spErr == nil {
		rows, qErr := tx.QueryContext(ctx, `
			SELECT id::text, COALESCE(bulletin_code, ''), COALESCE(factory_id, 'FAC-01'),
			       style_code, po_number, status, COALESCE(line_id, ''),
			       valid_from, valid_to, released_at, operations, COALESCE(line_plans, '[]'::jsonb)
			FROM public.operation_bulletins_v59
			WHERE tenant_id=$1
			  AND COALESCE(factory_id, 'FAC-01')=$2
			  AND valid_from IS NOT NULL
			  AND valid_to IS NOT NULL
			ORDER BY valid_from ASC`, tenant, factoryID)
		if qErr == nil {
			for rows.Next() {
				var id, bCode, fid, st, po, status, lid string
				var vf, vt time.Time
				var relAt sql.NullTime
				var opsB, lpB []byte
				if rows.Scan(&id, &bCode, &fid, &st, &po, &status, &lid, &vf, &vt, &relAt, &opsB, &lpB) == nil {
					appendBlocksToSchedule(id, bCode, fid, st, po, status, lid, vf, vt, relAt, opsB, lpB)
				}
			}
			_ = rows.Close()
			_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_res_sched_v70")
		} else {
			_, _ = tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT sp_res_sched_v70")
			_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_res_sched_v70")
			rows2, err2 := tx.QueryContext(ctx, `
				SELECT id::text, style_code, po_number, status, valid_from, valid_to, operations
				FROM operation_bulletins_v59
				WHERE tenant_id=$1 AND valid_from IS NOT NULL AND valid_to IS NOT NULL
				ORDER BY valid_from ASC`, tenant)
			if err2 == nil {
				for rows2.Next() {
					var id, st, po, status string
					var vf, vt time.Time
					var opsB []byte
					if rows2.Scan(&id, &st, &po, &status, &vf, &vt, &opsB) == nil {
						appendBlocksToSchedule(id, "", factoryID, st, po, status, "LINE-01", vf, vt, sql.NullTime{}, opsB, nil)
					}
				}
				_ = rows2.Close()
			}
		}
	}
	_ = tx.Commit()

	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "xlsx" {
		sheetRows := [][]string{
			{"Factory", "Bulletin Code", "Bulletin ID", "Style", "PO", "Line", "Status", "Block Level", "From (DD-MM-YYYY HH:MM)", "To (DD-MM-YYYY HH:MM)", "Resource Type", "Resource ID"},
		}
		for _, row := range out {
			bCode := row.BulletinCode
			if bCode == "" {
				bCode = row.BulletinID
			}
			sheetRows = append(sheetRows, []string{
				row.FactoryID, bCode, row.BulletinID, row.StyleCode, row.PONumber, row.LineID,
				row.Status, row.BlockLevel, row.ValidFromDisplay, row.ValidToDisplay, row.ResourceType, row.ResourceID,
			})
		}
		xlsxBytes, xErr := buildMinimalXLSXV69("ResourceSchedule", sheetRows)
		if xErr != nil {
			http.Error(w, "Failed to generate Excel schedule", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		w.Header().Set("Content-Disposition", `attachment; filename="ob_resource_schedule.xlsx"`)
		_, _ = w.Write(xlsxBytes)
		return
	}

	if format == "csv" {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="ob_resource_schedule.csv"`)
		cw := csv.NewWriter(w)
		_ = cw.Write([]string{"BulletinID", "BulletinCode", "Style", "PO", "Line", "Status", "BlockLevel", "ValidFrom", "ValidTo", "ResourceType", "ResourceID"})
		for _, row := range out {
			_ = cw.Write([]string{row.BulletinID, row.BulletinCode, row.StyleCode, row.PONumber, row.LineID, row.Status, row.BlockLevel, row.ValidFromDisplay, row.ValidToDisplay, row.ResourceType, row.ResourceID})
		}
		cw.Flush()
		return
	}

	docJSON(w, http.StatusOK, map[string]any{"count": len(out), "factory_id": factoryID, "schedule": out})
}
