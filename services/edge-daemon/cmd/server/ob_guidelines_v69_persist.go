// Author: Sunil Jain, CyberinQ LLC
// Batches 3 & 5: Transactional OB resource clash guard + Line Calendar / Resource Schedule CSV export.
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
		if id := strings.TrimSpace(r.OperatorID); id != "" && !opSeen[id] {
			opSeen[id] = true
			ops = append(ops, id)
		}
		mc := strings.TrimSpace(r.MachineID)
		if mc == "" {
			mc = strings.TrimSpace(r.WorkstationID)
		}
		if mc != "" && !mcSeen[mc] {
			mcSeen[mc] = true
			machines = append(machines, mc)
		}
		if id := strings.TrimSpace(r.ReaderID); id != "" && !rdSeen[id] {
			rdSeen[id] = true
			readers = append(readers, id)
		}
	}
	return ops, machines, readers
}

func checkTransactionalOBClashesV69(
	ctx context.Context,
	tx *sql.Tx,
	tenant, targetID, styleCode, validFromRaw, validToRaw string,
	operations any,
) error {
	vf := parseOBValidityTimeV67(validFromRaw)
	vt := parseOBValidityTimeV67(validToRaw)
	if vf == nil || vt == nil || !vt.After(*vf) {
		return nil
	}
	rawOps, err := json.Marshal(operations)
	if err != nil {
		return nil
	}
	cOps, cMcs, cRdrs := extractResourcesFromOpsJSONV69(rawOps)
	if len(cOps) == 0 && len(cMcs) == 0 && len(cRdrs) == 0 {
		return nil
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT id::text, style_code, status, valid_from, valid_to, operations
		FROM operation_bulletins_v59
		WHERE tenant_id=$1
		  AND status IN ('SUBMITTED', 'MANAGER_REVIEWED', 'RETURNED', 'APPROVED', 'IN_PRODUCTION')
		  AND valid_from IS NOT NULL
		  AND valid_to IS NOT NULL`, tenant)
	if err != nil {
		return nil
	}
	defer rows.Close()

	existing := make([]obResourceBlockV69, 0)
	for rows.Next() {
		var id, stCode, status string
		var eFrom, eTo time.Time
		var opsRaw []byte
		if scanErr := rows.Scan(&id, &stCode, &status, &eFrom, &eTo, &opsRaw); scanErr != nil {
			continue
		}
		if targetID != "" && strings.EqualFold(id, targetID) {
			continue
		}
		eOps, eMcs, eRdrs := extractResourcesFromOpsJSONV69(opsRaw)
		existing = append(existing, obResourceBlockV69{
			BulletinID:  id,
			StyleCode:   stCode,
			Status:      status,
			Start:       eFrom.UTC().Format("2006-01-02T15:04"),
			End:         eTo.UTC().Format("2006-01-02T15:04"),
			OperatorIDs: eOps,
			MachineIDs:  eMcs,
			ReaderIDs:   eRdrs,
		})
	}

	candidate := obResourceBlockV69{
		BulletinID:  targetID,
		StyleCode:   styleCode,
		Start:       vf.UTC().Format("2006-01-02T15:04"),
		End:         vt.UTC().Format("2006-01-02T15:04"),
		OperatorIDs: cOps,
		MachineIDs:  cMcs,
		ReaderIDs:   cRdrs,
	}
	clashes, _, err := checkResourceClashesV69(candidate, existing)
	if err != nil || len(clashes) == 0 {
		return nil
	}
	first := clashes[0]
	return fmt.Errorf(
		"ERR_RESOURCE_CLASH: %s %s clashes with %s (%s: %s to %s); %d total clash(es)",
		first.ResourceType, first.ResourceID, first.ClashStyleCode,
		first.ClashBlockLevel, first.ClashWindowStart, first.ClashWindowEnd, len(clashes),
	)
}

type obResourceScheduleRowV69 struct {
	BulletinID   string `json:"bulletin_id"`
	StyleCode    string `json:"style_code"`
	PONumber     string `json:"po_number"`
	Status       string `json:"status"`
	BlockLevel   string `json:"block_level"`
	ValidFrom    string `json:"valid_from"`
	ValidTo      string `json:"valid_to"`
	ResourceType string `json:"resource_type"`
	ResourceID   string `json:"resource_id"`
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

	qFrom := parseOBValidityTimeV67(r.URL.Query().Get("from"))
	qTo := parseOBValidityTimeV67(r.URL.Query().Get("to"))

	rows, err := tx.QueryContext(ctx, `
		SELECT id::text, style_code, po_number, status, valid_from, valid_to, operations
		FROM operation_bulletins_v59
		WHERE tenant_id=$1
		  AND valid_from IS NOT NULL
		  AND valid_to IS NOT NULL
		ORDER BY valid_from ASC`, tenant)
	if err != nil {
		http.Error(w, "Failed to query resource schedule", http.StatusServiceUnavailable)
		return
	}
	defer rows.Close()

	out := make([]obResourceScheduleRowV69, 0)
	for rows.Next() {
		var id, styleCode, poNumber, status string
		var vf, vt time.Time
		var opsRaw []byte
		if scanErr := rows.Scan(&id, &styleCode, &poNumber, &status, &vf, &vt, &opsRaw); scanErr != nil {
			continue
		}
		if qFrom != nil && vt.Before(*qFrom) {
			continue
		}
		if qTo != nil && vf.After(*qTo) {
			continue
		}
		lvl := blockLevelForStatusV69(status)
		ops, mcs, rdrs := extractResourcesFromOpsJSONV69(opsRaw)
		vfStr := vf.UTC().Format("2006-01-02T15:04")
		vtStr := vt.UTC().Format("2006-01-02T15:04")
		appendRows := func(rType string, ids []string) {
			for _, rid := range ids {
				out = append(out, obResourceScheduleRowV69{
					BulletinID: id, StyleCode: styleCode, PONumber: poNumber,
					Status: status, BlockLevel: lvl, ValidFrom: vfStr, ValidTo: vtStr,
					ResourceType: rType, ResourceID: rid,
				})
			}
		}
		appendRows("OPERATOR", ops)
		appendRows("MACHINE", mcs)
		appendRows("READER", rdrs)
	}
	_ = tx.Commit()

	if strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("format")), "csv") {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="ob_resource_schedule.csv"`)
		cw := csv.NewWriter(w)
		_ = cw.Write([]string{"BulletinID", "Style", "PO", "Status", "BlockLevel", "ValidFrom", "ValidTo", "ResourceType", "ResourceID"})
		for _, row := range out {
			_ = cw.Write([]string{row.BulletinID, row.StyleCode, row.PONumber, row.Status, row.BlockLevel, row.ValidFrom, row.ValidTo, row.ResourceType, row.ResourceID})
		}
		cw.Flush()
		return
	}
	docJSON(w, http.StatusOK, map[string]any{"count": len(out), "schedule": out})
}
