// Author: Sunil Jain, CyberinQ LLC
// Cut-SOP-2 §7.6 / §10.3: Line-Level NFC/UHF Tag Issued vs. Returned Tally
// + Operation Bulletin unique operation_id collision guard.
package main

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
)

// validateUniqueOBOperationIDs rejects distinct operations that reuse the same operation_id
// (e.g. OP-WE used for both Waistband Attach and Back Welt Pocket), while allowing
// multi-operator sub-row splits that share both operation_id and description.
func validateUniqueOBOperationIDs(ops []operationBulletinOp) error {
	seen := make(map[string]string, len(ops))
	for _, op := range ops {
		id := strings.ToUpper(strings.TrimSpace(op.OperationID))
		if id == "" {
			continue
		}
		desc := strings.ToLower(strings.TrimSpace(op.Description))
		if prev, exists := seen[id]; exists && prev != desc {
			return fmt.Errorf("ERR_DUPLICATE_OPERATION_ID: %s is assigned to both %q and %q — give each distinct operation a unique Op ID", id, prev, desc)
		}
		seen[id] = desc
	}
	return nil
}

type lineRFIDTallyRowV68 struct {
	Zone             string `json:"zone"`
	IssuedCount      int    `json:"issued_count"`
	ReturnedCount    int    `json:"returned_count"`
	OutstandingCount int    `json:"outstanding_count"`
	Discrepancy      int    `json:"discrepancy"`
	Alert            bool   `json:"alert"`
}

func computeLineRFIDTallyV68(issuedByZone, returnedByZone, outstandingByZone map[string]int) []lineRFIDTallyRowV68 {
	zones := map[string]bool{}
	for z := range issuedByZone {
		zones[z] = true
	}
	for z := range returnedByZone {
		zones[z] = true
	}
	for z := range outstandingByZone {
		zones[z] = true
	}
	sorted := make([]string, 0, len(zones))
	for z := range zones {
		sorted = append(sorted, z)
	}
	sort.Strings(sorted)

	out := make([]lineRFIDTallyRowV68, 0, len(sorted))
	for _, z := range sorted {
		iss := issuedByZone[z]
		ret := returnedByZone[z]
		outst := outstandingByZone[z]
		disc := iss - (ret + outst)
		out = append(out, lineRFIDTallyRowV68{
			Zone:             z,
			IssuedCount:      iss,
			ReturnedCount:    ret,
			OutstandingCount: outst,
			Discrepancy:      disc,
			Alert:            disc != 0,
		})
	}
	return out
}

func (s *EdgeServer) handleRFIDLineTallyV68(w http.ResponseWriter, r *http.Request) {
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

	issued := map[string]int{}
	returned := map[string]int{}
	outstanding := map[string]int{}

	evRows, err := tx.QueryContext(ctx, `
		SELECT COALESCE(NULLIF(TRIM(zone), ''), 'UNASSIGNED') AS z,
		       COUNT(*) FILTER (WHERE event_type IN ('MAP', 'REASSIGN', 'SCAN_MOVE'))::int AS issued_cnt,
		       COUNT(*) FILTER (WHERE event_type IN ('RETURN_UNUSED', 'RECOVER', 'RETIRE'))::int AS returned_cnt
		FROM rfid_movement_events_v60
		WHERE tenant_id=$1
		GROUP BY 1`, tenant)
	if err == nil {
		for evRows.Next() {
			var z string
			var iss, ret int
			if evRows.Scan(&z, &iss, &ret) == nil {
				issued[z] = iss
				returned[z] = ret
			}
		}
		evRows.Close()
	}

	tagRows, err := tx.QueryContext(ctx, `
		SELECT COALESCE(NULLIF(TRIM(zone), ''), 'UNASSIGNED') AS z, COUNT(*)::int
		FROM rfid_tag_lifecycle_v56
		WHERE tenant_id=$1 AND status='MAPPED'
		GROUP BY 1`, tenant)
	if err == nil {
		for tagRows.Next() {
			var z string
			var cnt int
			if tagRows.Scan(&z, &cnt) == nil {
				outstanding[z] = cnt
			}
		}
		tagRows.Close()
	}

	_ = tx.Commit()
	rows := computeLineRFIDTallyV68(issued, returned, outstanding)
	alertCount := 0
	for _, row := range rows {
		if row.Alert {
			alertCount++
		}
	}
	docJSON(w, http.StatusOK, map[string]any{
		"zones":       rows,
		"alert_count": alertCount,
	})
}
