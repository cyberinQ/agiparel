// Author: Sunil Jain, CyberinQ LLC
// End-to-End Reusable Physical RFID Ledger & Movement API (v60).
// Supports reusable physical tags across Rolls, Trims, Bundles, Sub-Assemblies, Garments,
// Cartons, Trolleys, and Assets — with full in-place Edit/Reconfigure, one-step Reassign,
// Remap, Split (qty conservation), Combine (cross-PO guard), Bulletin Reader/Operation
// Physical Scan & Counting, Return to UNUSED Pool, Faulty Recovery, and Server Audit Trail.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"strings"
	"time"
)

var rfidLedgerEPCRe = regexp.MustCompile(`^[0-9A-F]{8,64}$`)

var validRFIDTargetTypes = map[string]bool{
	"ROLL":         true,
	"TRIM":         true,
	"BUNDLE":       true,
	"SUB_ASSEMBLY": true,
	"GARMENT":      true,
	"CARTON":       true,
	"TROLLEY":      true,
	"ASSET":        true,
	"STATION":      true,
}

var validRFIDTagTypes = map[string]bool{
	"UHF_BUNDLE":   true,
	"UHF_ROLL":     true,
	"UHF_TRIM":     true,
	"NFC_OPERATOR": true,
	"NFC_BUNDLE":   true,
	"UHF_GARMENT":  true,
	"UHF_CARTON":   true,
	"RTLS_TROLLEY": true,
}

var validRFIDTrackingModes = map[string]bool{
	"BUNDLE_ALONE":       true,
	"SINGLE_BUNDLE":      true,
	"BUNDLE_WITH_BUNDLE": true,
	"BUNDLE_TO_SINGLE":   true,
	"SINGLE_PC":          true,
	"VALIDATE":           true,
	"ROLL_STORAGE":       true,
	"TRIM_ISSUE":         true,
}

type rfidLedgerTag struct {
	EPC                string     `json:"epc"`
	TagType            string     `json:"tag_type"`
	Reusable           bool       `json:"reusable"`
	HumanCode          string     `json:"human_code,omitempty"`
	Status             string     `json:"status"`
	TargetType         string     `json:"target_type,omitempty"`
	TargetID           string     `json:"target_id,omitempty"`
	PONumber           string     `json:"po_number,omitempty"`
	StyleCode          string     `json:"style_code,omitempty"`
	ColorCode          string     `json:"color_code,omitempty"`
	SizeCode           string     `json:"size_code,omitempty"`
	Qty                *float64   `json:"qty"`
	UOM                string     `json:"uom"`
	Zone               string     `json:"zone"`
	BulletinID         string     `json:"bulletin_id,omitempty"`
	CurrentOperationID string     `json:"current_operation_id,omitempty"`
	CurrentReaderID    string     `json:"current_reader_id,omitempty"`
	CurrentStationID   string     `json:"current_station_id,omitempty"`
	TrackingMode       string     `json:"tracking_mode,omitempty"`
	Parents            []string   `json:"parents"`
	Cycles             int        `json:"cycles"`
	Notes              string     `json:"notes,omitempty"`
	LastSeenAt         *time.Time `json:"last_seen_at,omitempty"`
	UpdatedAt          *time.Time `json:"updated_at,omitempty"`
}

type rfidMovementEvent struct {
	ID           string    `json:"id"`
	EPC          string    `json:"epc"`
	EventType    string    `json:"event_type"`
	FromStatus   string    `json:"from_status,omitempty"`
	ToStatus     string    `json:"to_status,omitempty"`
	TargetType   string    `json:"target_type,omitempty"`
	TargetID     string    `json:"target_id,omitempty"`
	PONumber     string    `json:"po_number,omitempty"`
	StyleCode    string    `json:"style_code,omitempty"`
	BulletinID   string    `json:"bulletin_id,omitempty"`
	OperationID  string    `json:"operation_id,omitempty"`
	ReaderID     string    `json:"reader_id,omitempty"`
	StationID    string    `json:"station_id,omitempty"`
	Zone         string    `json:"zone,omitempty"`
	Qty          *float64  `json:"qty,omitempty"`
	UOM          string    `json:"uom,omitempty"`
	TrackingMode string    `json:"tracking_mode,omitempty"`
	RelatedEPCs  []string  `json:"related_epcs,omitempty"`
	ActorID      string    `json:"actor_id,omitempty"`
	Reason       string    `json:"reason,omitempty"`
	RecordedAt   time.Time `json:"recorded_at"`
}

type rfidOperationWIP struct {
	OperationID string  `json:"operation_id"`
	ReaderID    string  `json:"reader_id,omitempty"`
	StationID   string  `json:"station_id,omitempty"`
	ActiveTags  int     `json:"active_tags"`
	ActiveQty   float64 `json:"active_qty"`
	ScanEvents  int     `json:"scan_events"`
	ScannedQty  float64 `json:"scanned_qty"`
}

type rfidLedgerSummary struct {
	TotalTags       int                         `json:"total_tags"`
	UnusedTags      int                         `json:"unused_tags"`
	MappedTags      int                         `json:"mapped_tags"`
	FaultyTags      int                         `json:"faulty_tags"`
	RetiredTags     int                         `json:"retired_tags"`
	TotalCycles     int                         `json:"total_cycles"`
	ByTargetType    map[string]int              `json:"by_target_type"`
	QtyByTargetType map[string]float64          `json:"qty_by_target_type"`
	ByZone          map[string]int              `json:"by_zone"`
	OperationWIP    map[string]rfidOperationWIP `json:"operation_wip"`
}

type rfidLedgerActionReq struct {
	Action       string   `json:"action"`
	EPC          string   `json:"epc"`
	EPCs         []string `json:"epcs,omitempty"`
	OldEPC       string   `json:"old_epc,omitempty"`
	NewEPC       string   `json:"new_epc,omitempty"`
	ChildAEPC    string   `json:"child_a_epc,omitempty"`
	ChildBEPC    string   `json:"child_b_epc,omitempty"`
	ChildAQty    float64  `json:"child_a_qty,omitempty"`
	ChildBQty    float64  `json:"child_b_qty,omitempty"`
	SourceAEPC   string   `json:"source_a_epc,omitempty"`
	SourceBEPC   string   `json:"source_b_epc,omitempty"`
	DestEPC      string   `json:"dest_epc,omitempty"`
	Disposition  string   `json:"disposition,omitempty"`
	TagType      string   `json:"tag_type,omitempty"`
	Reusable     *bool    `json:"reusable,omitempty"`
	HumanCode    string   `json:"human_code,omitempty"`
	TargetType   string   `json:"target_type,omitempty"`
	TargetID     string   `json:"target_id,omitempty"`
	PONumber     string   `json:"po_number,omitempty"`
	StyleCode    string   `json:"style_code,omitempty"`
	ColorCode    string   `json:"color_code,omitempty"`
	SizeCode     string   `json:"size_code,omitempty"`
	Qty          *float64 `json:"qty,omitempty"`
	UOM          string   `json:"uom,omitempty"`
	Zone         string   `json:"zone,omitempty"`
	BulletinID   string   `json:"bulletin_id,omitempty"`
	OperationID  string   `json:"operation_id,omitempty"`
	ReaderID     string   `json:"reader_id,omitempty"`
	StationID    string   `json:"station_id,omitempty"`
	TrackingMode string   `json:"tracking_mode,omitempty"`
	Notes        string   `json:"notes,omitempty"`
	Reason       string   `json:"reason,omitempty"`
}

func normalizeRFIDEPC(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(strings.TrimSpace(raw)) {
		if (r >= '0' && r <= '9') || (r >= 'A' && r <= 'F') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func normalizeRFIDTagType(raw string) string {
	u := strings.ToUpper(strings.TrimSpace(raw))
	if validRFIDTagTypes[u] {
		return u
	}
	return "UHF_BUNDLE"
}

func normalizeRFIDTargetType(raw string) string {
	u := strings.ToUpper(strings.TrimSpace(raw))
	if validRFIDTargetTypes[u] {
		return u
	}
	return "BUNDLE"
}

func normalizeRFIDUOM(raw, targetType string) string {
	u := strings.ToUpper(strings.TrimSpace(raw))
	if u != "" {
		return u
	}
	switch normalizeRFIDTargetType(targetType) {
	case "ROLL":
		return "M"
	case "CARTON":
		return "BOX"
	default:
		return "PCS"
	}
}

func normalizeRFIDTrackingMode(raw, targetType string) string {
	u := strings.ToUpper(strings.TrimSpace(raw))
	if validRFIDTrackingModes[u] {
		return u
	}
	switch normalizeRFIDTargetType(targetType) {
	case "ROLL":
		return "ROLL_STORAGE"
	case "TRIM":
		return "TRIM_ISSUE"
	case "GARMENT":
		return "SINGLE_PC"
	default:
		return "BUNDLE_ALONE"
	}
}

func defaultReusableForTagType(tagType string) bool {
	switch normalizeRFIDTagType(tagType) {
	case "UHF_GARMENT", "UHF_CARTON":
		return false
	default:
		return true
	}
}

func nullableUUIDParam(raw string) any {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	return s
}

// validateBulletinScanMode checks whether a physical RFID scan at a bulletin operation
// matches the operation's configured RFID tracking flags (soft warning + exact mode match).
func validateBulletinScanMode(op operationBulletinOp, trackingMode string) (matched bool, warning string) {
	mode := strings.ToUpper(strings.TrimSpace(trackingMode))
	hasAny := op.TrackBundleAlone || op.TrackBundleWithBundle || op.TrackBundleToSingle || op.TrackSinglePc || op.TrackValidate
	if !hasAny {
		return true, ""
	}
	switch mode {
	case "BUNDLE_ALONE", "SINGLE_BUNDLE":
		if op.TrackBundleAlone {
			return true, ""
		}
	case "BUNDLE_WITH_BUNDLE":
		if op.TrackBundleWithBundle {
			return true, ""
		}
	case "BUNDLE_TO_SINGLE":
		if op.TrackBundleToSingle {
			return true, ""
		}
	case "SINGLE_PC":
		if op.TrackSinglePc {
			return true, ""
		}
	case "VALIDATE":
		if op.TrackValidate {
			return true, ""
		}
	}
	expected := []string{}
	if op.TrackBundleAlone {
		expected = append(expected, "BUNDLE_ALONE")
	}
	if op.TrackBundleWithBundle {
		expected = append(expected, "BUNDLE_WITH_BUNDLE")
	}
	if op.TrackSinglePc {
		expected = append(expected, "SINGLE_PC")
	}
	if op.TrackValidate {
		expected = append(expected, "VALIDATE")
	}
	return false, fmt.Sprintf("Tracking mode %s differs from bulletin op %s expected [%s]", mode, op.OperationID, strings.Join(expected, ", "))
}

func computeRFIDLedgerSummary(tags []rfidLedgerTag, events []rfidMovementEvent) rfidLedgerSummary {
	sum := rfidLedgerSummary{
		ByTargetType:    map[string]int{},
		QtyByTargetType: map[string]float64{},
		ByZone:          map[string]int{},
		OperationWIP:    map[string]rfidOperationWIP{},
	}
	for _, t := range tags {
		sum.TotalTags++
		sum.TotalCycles += t.Cycles
		switch t.Status {
		case "UNUSED":
			sum.UnusedTags++
		case "MAPPED":
			sum.MappedTags++
			if t.TargetType != "" {
				sum.ByTargetType[t.TargetType]++
				if t.Qty != nil {
					sum.QtyByTargetType[t.TargetType] = roundTo2(sum.QtyByTargetType[t.TargetType] + *t.Qty)
				}
			}
			if t.Zone != "" {
				sum.ByZone[t.Zone]++
			}
			if t.CurrentOperationID != "" {
				w := sum.OperationWIP[t.CurrentOperationID]
				w.OperationID = t.CurrentOperationID
				if w.ReaderID == "" {
					w.ReaderID = t.CurrentReaderID
				}
				if w.StationID == "" {
					w.StationID = t.CurrentStationID
				}
				w.ActiveTags++
				if t.Qty != nil {
					w.ActiveQty = roundTo2(w.ActiveQty + *t.Qty)
				}
				sum.OperationWIP[t.CurrentOperationID] = w
			}
		case "FAULTY":
			sum.FaultyTags++
		case "RETIRED":
			sum.RetiredTags++
		}
	}
	for _, ev := range events {
		if (ev.EventType == "SCAN_MOVE" || ev.EventType == "COUNT_VERIFY") && ev.OperationID != "" {
			w := sum.OperationWIP[ev.OperationID]
			w.OperationID = ev.OperationID
			if w.ReaderID == "" {
				w.ReaderID = ev.ReaderID
			}
			if w.StationID == "" {
				w.StationID = ev.StationID
			}
			w.ScanEvents++
			if ev.Qty != nil {
				w.ScannedQty = roundTo2(w.ScannedQty + *ev.Qty)
			}
			sum.OperationWIP[ev.OperationID] = w
		}
	}
	return sum
}

func loadRFIDTagByEPC(ctx context.Context, tx *sql.Tx, tenant, epc string) (rfidLedgerTag, error) {
	var t rfidLedgerTag
	var qty sql.NullFloat64
	var bulID sql.NullString
	var lastSeen, updated sql.NullTime
	var rawParents []byte
	err := tx.QueryRowContext(ctx, `
		SELECT epc_hex, tag_type, reusable, human_code, status, target_type, target_id,
		       po_number, style_code, color_code, size_code, qty, uom, zone,
		       COALESCE(bulletin_id::text, ''), current_operation_id, current_reader_id, current_station_id,
		       tracking_mode, parents, cycles, notes, last_seen_at, updated_at
		FROM rfid_tag_lifecycle_v56
		WHERE tenant_id=$1 AND epc_hex=$2`, tenant, epc).Scan(
		&t.EPC, &t.TagType, &t.Reusable, &t.HumanCode, &t.Status, &t.TargetType, &t.TargetID,
		&t.PONumber, &t.StyleCode, &t.ColorCode, &t.SizeCode, &qty, &t.UOM, &t.Zone,
		&bulID, &t.CurrentOperationID, &t.CurrentReaderID, &t.CurrentStationID,
		&t.TrackingMode, &rawParents, &t.Cycles, &t.Notes, &lastSeen, &updated,
	)
	if err != nil {
		return t, err
	}
	if qty.Valid {
		q := qty.Float64
		t.Qty = &q
	}
	if bulID.Valid {
		t.BulletinID = bulID.String
	}
	if lastSeen.Valid {
		ls := lastSeen.Time
		t.LastSeenAt = &ls
	}
	if updated.Valid {
		up := updated.Time
		t.UpdatedAt = &up
	}
	_ = json.Unmarshal(rawParents, &t.Parents)
	if t.Parents == nil {
		t.Parents = []string{}
	}
	return t, nil
}

func upsertRFIDLedgerTag(ctx context.Context, tx *sql.Tx, tenant string, t rfidLedgerTag) error {
	if t.Parents == nil {
		t.Parents = []string{}
	}
	bPar, _ := json.Marshal(t.Parents)
	_, err := tx.ExecContext(ctx, `
		INSERT INTO rfid_tag_lifecycle_v56 (
			tenant_id, epc_hex, tag_type, reusable, human_code, status,
			target_type, target_id, po_number, style_code, color_code, size_code,
			qty, uom, zone, bulletin_id, current_operation_id, current_reader_id, current_station_id,
			tracking_mode, parents, cycles, notes, last_seen_at, updated_at
		) VALUES (
			$1,$2,$3,$4,$5,$6,
			$7,$8,$9,$10,$11,$12,
			$13,$14,$15,$16::uuid,$17,$18,$19,
			$20,$21::jsonb,$22,$23,$24,clock_timestamp()
		)
		ON CONFLICT (tenant_id, epc_hex) DO UPDATE SET
			tag_type=EXCLUDED.tag_type, reusable=EXCLUDED.reusable, human_code=EXCLUDED.human_code,
			status=EXCLUDED.status, target_type=EXCLUDED.target_type, target_id=EXCLUDED.target_id,
			po_number=EXCLUDED.po_number, style_code=EXCLUDED.style_code, color_code=EXCLUDED.color_code,
			size_code=EXCLUDED.size_code, qty=EXCLUDED.qty, uom=EXCLUDED.uom, zone=EXCLUDED.zone,
			bulletin_id=EXCLUDED.bulletin_id, current_operation_id=EXCLUDED.current_operation_id,
			current_reader_id=EXCLUDED.current_reader_id, current_station_id=EXCLUDED.current_station_id,
			tracking_mode=EXCLUDED.tracking_mode, parents=EXCLUDED.parents, cycles=EXCLUDED.cycles,
			notes=EXCLUDED.notes, last_seen_at=EXCLUDED.last_seen_at, updated_at=clock_timestamp()`,
		tenant, t.EPC, t.TagType, t.Reusable, t.HumanCode, t.Status,
		t.TargetType, t.TargetID, t.PONumber, t.StyleCode, t.ColorCode, t.SizeCode,
		t.Qty, nonEmptyOr(t.UOM, "PCS"), nonEmptyOr(t.Zone, "TAG_STORE"), nullableUUIDParam(t.BulletinID),
		t.CurrentOperationID, t.CurrentReaderID, t.CurrentStationID,
		t.TrackingMode, string(bPar), t.Cycles, t.Notes, t.LastSeenAt)
	return err
}

func appendRFIDMovementEvent(ctx context.Context, tx *sql.Tx, tenant string, ev rfidMovementEvent) error {
	if ev.RelatedEPCs == nil {
		ev.RelatedEPCs = []string{}
	}
	bRel, _ := json.Marshal(ev.RelatedEPCs)
	_, err := tx.ExecContext(ctx, `
		INSERT INTO rfid_movement_events_v60 (
			tenant_id, epc_hex, event_type, from_status, to_status,
			target_type, target_id, po_number, style_code, bulletin_id,
			operation_id, reader_id, station_id, zone, qty, uom,
			tracking_mode, related_epcs, actor_id, reason
		) VALUES (
			$1,$2,$3,$4,$5,
			$6,$7,$8,$9,$10::uuid,
			$11,$12,$13,$14,$15,$16,
			$17,$18::jsonb,$19,$20
		)`,
		tenant, ev.EPC, ev.EventType, ev.FromStatus, ev.ToStatus,
		ev.TargetType, ev.TargetID, ev.PONumber, ev.StyleCode, nullableUUIDParam(ev.BulletinID),
		ev.OperationID, ev.ReaderID, ev.StationID, ev.Zone, ev.Qty, nonEmptyOr(ev.UOM, "PCS"),
		ev.TrackingMode, string(bRel), ev.ActorID, ev.Reason)
	return err
}

func loadActiveBulletinsForRFID(ctx context.Context, tx *sql.Tx, tenant string) []map[string]any {
	out := []map[string]any{}
	if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_rfid_bulletins`); spErr != nil {
		return out
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT id::text, style_code, po_number, version_no, status, operations
		FROM operation_bulletins_v59
		WHERE tenant_id=$1
		ORDER BY (CASE WHEN status='APPROVED' THEN 0 WHEN status='MANAGER_REVIEWED' THEN 1 ELSE 2 END) ASC,
		         updated_at DESC
		LIMIT 30`, tenant)
	if err == nil {
		for rows.Next() {
			var id, style, po, status string
			var ver int
			var opsRaw []byte
			if rows.Scan(&id, &style, &po, &ver, &status, &opsRaw) == nil {
				var ops []operationBulletinOp
				_ = json.Unmarshal(opsRaw, &ops)
				compactOps := make([]map[string]any, 0, len(ops))
				for _, op := range ops {
					compactOps = append(compactOps, map[string]any{
						"section":                  op.Section,
						"operation_id":             op.OperationID,
						"description":              op.Description,
						"reader_id":                op.ReaderID,
						"workstation_id":           op.WorkstationID,
						"machine_type":             op.MachineType,
						"track_bundle_alone":       op.TrackBundleAlone,
						"track_bundle_with_bundle": op.TrackBundleWithBundle,
						"track_bundle_to_single":   op.TrackBundleToSingle,
						"track_single_pc":          op.TrackSinglePc,
						"track_validate":           op.TrackValidate,
						"validator_instruction":    op.ValidatorInstruction,
					})
				}
				out = append(out, map[string]any{
					"id": id, "style_code": style, "po_number": po,
					"version_no": ver, "status": status, "operations": compactOps,
				})
			}
		}
		rows.Close()
	} else {
		_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_rfid_bulletins`)
	}
	_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_rfid_bulletins`)
	return out
}

func (s *EdgeServer) handleRFIDLedgerV60(w http.ResponseWriter, r *http.Request) {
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

	actor := resolveOperatorID(r, "dev1")

	if r.Method == http.MethodGet {
		poFilter := strings.TrimSpace(r.URL.Query().Get("po"))
		styleFilter := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("style")))
		bulFilter := strings.TrimSpace(r.URL.Query().Get("bulletin_id"))
		targetFilter := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("target_type")))
		statusFilter := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("status")))

		rows, qErr := tx.QueryContext(ctx, `
			SELECT epc_hex, tag_type, reusable, human_code, status, target_type, target_id,
			       po_number, style_code, color_code, size_code, qty, uom, zone,
			       COALESCE(bulletin_id::text, ''), current_operation_id, current_reader_id, current_station_id,
			       tracking_mode, parents, cycles, notes, last_seen_at, updated_at
			FROM rfid_tag_lifecycle_v56
			WHERE tenant_id=$1
			  AND ($2='' OR po_number=$2)
			  AND ($3='' OR UPPER(style_code)=$3)
			  AND ($4='' OR COALESCE(bulletin_id::text,'')=$4)
			  AND ($5='' OR UPPER(target_type)=$5)
			  AND ($6='' OR UPPER(status)=$6)
			ORDER BY updated_at DESC, epc_hex ASC
			LIMIT 1000`, tenant, poFilter, styleFilter, bulFilter, targetFilter, statusFilter)
		if qErr != nil {
			http.Error(w, "Failed to query RFID ledger (apply migration 0022)", http.StatusServiceUnavailable)
			return
		}
		tags := []rfidLedgerTag{}
		for rows.Next() {
			var t rfidLedgerTag
			var qty sql.NullFloat64
			var bulID sql.NullString
			var lastSeen, updated sql.NullTime
			var rawParents []byte
			if err = rows.Scan(
				&t.EPC, &t.TagType, &t.Reusable, &t.HumanCode, &t.Status, &t.TargetType, &t.TargetID,
				&t.PONumber, &t.StyleCode, &t.ColorCode, &t.SizeCode, &qty, &t.UOM, &t.Zone,
				&bulID, &t.CurrentOperationID, &t.CurrentReaderID, &t.CurrentStationID,
				&t.TrackingMode, &rawParents, &t.Cycles, &t.Notes, &lastSeen, &updated,
			); err != nil {
				rows.Close()
				http.Error(w, "Scan failed", http.StatusServiceUnavailable)
				return
			}
			if qty.Valid {
				q := qty.Float64
				t.Qty = &q
			}
			if bulID.Valid {
				t.BulletinID = bulID.String
			}
			if lastSeen.Valid {
				ls := lastSeen.Time
				t.LastSeenAt = &ls
			}
			if updated.Valid {
				up := updated.Time
				t.UpdatedAt = &up
			}
			_ = json.Unmarshal(rawParents, &t.Parents)
			if t.Parents == nil {
				t.Parents = []string{}
			}
			tags = append(tags, t)
		}
		rows.Close()

		evRows, eErr := tx.QueryContext(ctx, `
			SELECT id::text, epc_hex, event_type, from_status, to_status,
			       target_type, target_id, po_number, style_code, COALESCE(bulletin_id::text, ''),
			       operation_id, reader_id, station_id, zone, qty, uom,
			       tracking_mode, related_epcs, actor_id, reason, recorded_at
			FROM rfid_movement_events_v60
			WHERE tenant_id=$1
			  AND ($2='' OR po_number=$2)
			  AND ($3='' OR UPPER(style_code)=$3)
			  AND ($4='' OR COALESCE(bulletin_id::text,'')=$4)
			ORDER BY recorded_at DESC
			LIMIT 200`, tenant, poFilter, styleFilter, bulFilter)
		events := []rfidMovementEvent{}
		if eErr == nil {
			for evRows.Next() {
				var ev rfidMovementEvent
				var qty sql.NullFloat64
				var bulID sql.NullString
				var rawRel []byte
				if evRows.Scan(
					&ev.ID, &ev.EPC, &ev.EventType, &ev.FromStatus, &ev.ToStatus,
					&ev.TargetType, &ev.TargetID, &ev.PONumber, &ev.StyleCode, &bulID,
					&ev.OperationID, &ev.ReaderID, &ev.StationID, &ev.Zone, &qty, &ev.UOM,
					&ev.TrackingMode, &rawRel, &ev.ActorID, &ev.Reason, &ev.RecordedAt,
				) == nil {
					if qty.Valid {
						q := qty.Float64
						ev.Qty = &q
					}
					if bulID.Valid {
						ev.BulletinID = bulID.String
					}
					_ = json.Unmarshal(rawRel, &ev.RelatedEPCs)
					events = append(events, ev)
				}
			}
			evRows.Close()
		}

		bulletins := loadActiveBulletinsForRFID(ctx, tx, tenant)
		summary := computeRFIDLedgerSummary(tags, events)
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{
			"tags":      tags,
			"events":    events,
			"summary":   summary,
			"bulletins": bulletins,
		})
		return
	}

	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req rfidLedgerActionReq
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err = dec.Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}

	action := strings.ToLower(strings.TrimSpace(req.Action))
	now := time.Now().UTC()
	var warning string
	var affected []rfidLedgerTag

	switch action {
	case "commission":
		epcList := []string{}
		if len(req.EPCs) > 0 {
			for _, raw := range req.EPCs {
				e := normalizeRFIDEPC(raw)
				if e != "" {
					epcList = append(epcList, e)
				}
			}
		} else if e := normalizeRFIDEPC(req.EPC); e != "" {
			epcList = append(epcList, e)
		}
		if len(epcList) == 0 {
			http.Error(w, "At least one valid 8–64 hex EPC is required", http.StatusBadRequest)
			return
		}
		tagType := normalizeRFIDTagType(req.TagType)
		reusable := defaultReusableForTagType(tagType)
		if req.Reusable != nil {
			reusable = *req.Reusable
		}
		seen := map[string]bool{}
		for idx, epc := range epcList {
			if !rfidLedgerEPCRe.MatchString(epc) {
				http.Error(w, fmt.Sprintf("Invalid EPC %q: expected 8–64 hex chars", epc), http.StatusBadRequest)
				return
			}
			if seen[epc] {
				continue
			}
			seen[epc] = true
			if existing, gErr := loadRFIDTagByEPC(ctx, tx, tenant, epc); gErr == nil {
				http.Error(w, fmt.Sprintf("Tag %s is already commissioned (status: %s)", epc, existing.Status), http.StatusConflict)
				return
			}
			hc := strings.TrimSpace(req.HumanCode)
			if hc != "" && len(epcList) > 1 {
				hc = fmt.Sprintf("%s-%03d", hc, idx+1)
			}
			tag := rfidLedgerTag{
				EPC: epc, TagType: tagType, Reusable: reusable, HumanCode: hc,
				Status: "UNUSED", UOM: "PCS", Zone: nonEmptyOr(strings.TrimSpace(req.Zone), "TAG_STORE"),
				TrackingMode: "BUNDLE_ALONE", Parents: []string{}, Cycles: 0,
				Notes: strings.TrimSpace(req.Notes),
			}
			if err = upsertRFIDLedgerTag(ctx, tx, tenant, tag); err != nil {
				http.Error(w, "Commission failed: "+err.Error(), http.StatusUnprocessableEntity)
				return
			}
			if err = appendRFIDMovementEvent(ctx, tx, tenant, rfidMovementEvent{
				EPC: epc, EventType: "COMMISSION", ToStatus: "UNUSED", Zone: tag.Zone,
				ActorID: actor, Reason: nonEmptyOr(strings.TrimSpace(req.Reason), fmt.Sprintf("Commissioned %s (reusable=%v)", tagType, reusable)),
			}); err != nil {
				http.Error(w, "Failed to log commission event", http.StatusServiceUnavailable)
				return
			}
			affected = append(affected, tag)
		}

	case "map":
		epc := normalizeRFIDEPC(req.EPC)
		if !rfidLedgerEPCRe.MatchString(epc) {
			http.Error(w, "Invalid EPC format", http.StatusBadRequest)
			return
		}
		tag, gErr := loadRFIDTagByEPC(ctx, tx, tenant, epc)
		if errors.Is(gErr, sql.ErrNoRows) {
			http.Error(w, fmt.Sprintf("Tag %s is not commissioned. Commission it first.", epc), http.StatusNotFound)
			return
		}
		if gErr != nil {
			http.Error(w, "Lookup failed", http.StatusServiceUnavailable)
			return
		}
		if tag.Status != "UNUSED" {
			http.Error(w, fmt.Sprintf("Tag %s is currently %s (use Reassign or Return to UNUSED first)", epc, tag.Status), http.StatusConflict)
			return
		}
		tID := strings.TrimSpace(req.TargetID)
		if tID == "" || req.Qty == nil || *req.Qty <= 0 {
			http.Error(w, "target_id and positive qty are required", http.StatusBadRequest)
			return
		}
		tType := normalizeRFIDTargetType(req.TargetType)
		q := *req.Qty
		tag.Status = "MAPPED"
		tag.TargetType = tType
		tag.TargetID = tID
		tag.PONumber = strings.TrimSpace(req.PONumber)
		tag.StyleCode = strings.ToUpper(strings.TrimSpace(req.StyleCode))
		tag.ColorCode = strings.ToUpper(strings.TrimSpace(req.ColorCode))
		tag.SizeCode = strings.ToUpper(strings.TrimSpace(req.SizeCode))
		tag.Qty = &q
		tag.UOM = normalizeRFIDUOM(req.UOM, tType)
		tag.Zone = nonEmptyOr(strings.TrimSpace(req.Zone), "FLOOR")
		tag.BulletinID = strings.TrimSpace(req.BulletinID)
		tag.CurrentOperationID = strings.TrimSpace(req.OperationID)
		tag.CurrentReaderID = strings.TrimSpace(req.ReaderID)
		tag.CurrentStationID = strings.TrimSpace(req.StationID)
		tag.TrackingMode = normalizeRFIDTrackingMode(req.TrackingMode, tType)
		if strings.TrimSpace(req.HumanCode) != "" {
			tag.HumanCode = strings.TrimSpace(req.HumanCode)
		}
		if strings.TrimSpace(req.Notes) != "" {
			tag.Notes = strings.TrimSpace(req.Notes)
		}
		tag.Parents = []string{}
		tag.Cycles++
		tag.LastSeenAt = &now
		if err = upsertRFIDLedgerTag(ctx, tx, tenant, tag); err != nil {
			http.Error(w, "Map failed: "+err.Error(), http.StatusUnprocessableEntity)
			return
		}
		_ = appendRFIDMovementEvent(ctx, tx, tenant, rfidMovementEvent{
			EPC: epc, EventType: "MAP", FromStatus: "UNUSED", ToStatus: "MAPPED",
			TargetType: tag.TargetType, TargetID: tag.TargetID, PONumber: tag.PONumber, StyleCode: tag.StyleCode,
			BulletinID: tag.BulletinID, OperationID: tag.CurrentOperationID, ReaderID: tag.CurrentReaderID,
			StationID: tag.CurrentStationID, Zone: tag.Zone, Qty: tag.Qty, UOM: tag.UOM,
			TrackingMode: tag.TrackingMode, ActorID: actor,
			Reason: nonEmptyOr(strings.TrimSpace(req.Reason), fmt.Sprintf("Mapped to %s %s (%g %s)", tag.TargetType, tag.TargetID, q, tag.UOM)),
		})
		affected = append(affected, tag)

	case "edit":
		epc := normalizeRFIDEPC(req.EPC)
		tag, gErr := loadRFIDTagByEPC(ctx, tx, tenant, epc)
		if gErr != nil {
			http.Error(w, "Tag not found", http.StatusNotFound)
			return
		}
		changes := []string{}
		if req.TagType != "" {
			nt := normalizeRFIDTagType(req.TagType)
			if nt != tag.TagType {
				changes = append(changes, fmt.Sprintf("type:%s->%s", tag.TagType, nt))
				tag.TagType = nt
			}
		}
		if req.Reusable != nil && *req.Reusable != tag.Reusable {
			changes = append(changes, fmt.Sprintf("reusable:%v->%v", tag.Reusable, *req.Reusable))
			tag.Reusable = *req.Reusable
		}
		if strings.TrimSpace(req.HumanCode) != "" && strings.TrimSpace(req.HumanCode) != tag.HumanCode {
			changes = append(changes, fmt.Sprintf("label:%s->%s", tag.HumanCode, strings.TrimSpace(req.HumanCode)))
			tag.HumanCode = strings.TrimSpace(req.HumanCode)
		}
		if req.TargetType != "" {
			nt := normalizeRFIDTargetType(req.TargetType)
			if nt != tag.TargetType {
				changes = append(changes, fmt.Sprintf("target_type:%s->%s", tag.TargetType, nt))
				tag.TargetType = nt
			}
		}
		if strings.TrimSpace(req.TargetID) != "" && strings.TrimSpace(req.TargetID) != tag.TargetID {
			changes = append(changes, fmt.Sprintf("target:%s->%s", tag.TargetID, strings.TrimSpace(req.TargetID)))
			tag.TargetID = strings.TrimSpace(req.TargetID)
		}
		if req.PONumber != "" && strings.TrimSpace(req.PONumber) != tag.PONumber {
			changes = append(changes, fmt.Sprintf("po:%s->%s", tag.PONumber, strings.TrimSpace(req.PONumber)))
			tag.PONumber = strings.TrimSpace(req.PONumber)
		}
		if req.StyleCode != "" {
			sc := strings.ToUpper(strings.TrimSpace(req.StyleCode))
			if sc != tag.StyleCode {
				changes = append(changes, fmt.Sprintf("style:%s->%s", tag.StyleCode, sc))
				tag.StyleCode = sc
			}
		}
		if req.ColorCode != "" {
			tag.ColorCode = strings.ToUpper(strings.TrimSpace(req.ColorCode))
		}
		if req.SizeCode != "" {
			tag.SizeCode = strings.ToUpper(strings.TrimSpace(req.SizeCode))
		}
		if req.Qty != nil && *req.Qty >= 0 {
			q := *req.Qty
			oldQ := 0.0
			if tag.Qty != nil {
				oldQ = *tag.Qty
			}
			if math.Abs(q-oldQ) > 0.0001 {
				changes = append(changes, fmt.Sprintf("qty:%g->%g", oldQ, q))
			}
			tag.Qty = &q
		}
		if strings.TrimSpace(req.UOM) != "" {
			tag.UOM = strings.ToUpper(strings.TrimSpace(req.UOM))
		}
		if strings.TrimSpace(req.Zone) != "" && strings.TrimSpace(req.Zone) != tag.Zone {
			changes = append(changes, fmt.Sprintf("zone:%s->%s", tag.Zone, strings.TrimSpace(req.Zone)))
			tag.Zone = strings.TrimSpace(req.Zone)
		}
		if req.BulletinID != "" {
			tag.BulletinID = strings.TrimSpace(req.BulletinID)
		}
		if req.TrackingMode != "" {
			tag.TrackingMode = normalizeRFIDTrackingMode(req.TrackingMode, tag.TargetType)
		}
		if req.Notes != "" {
			tag.Notes = strings.TrimSpace(req.Notes)
		}
		if err = upsertRFIDLedgerTag(ctx, tx, tenant, tag); err != nil {
			http.Error(w, "Edit failed: "+err.Error(), http.StatusUnprocessableEntity)
			return
		}
		detail := strings.Join(changes, ", ")
		if detail == "" {
			detail = "Metadata updated"
		}
		if rsn := strings.TrimSpace(req.Reason); rsn != "" {
			detail += " (" + rsn + ")"
		}
		_ = appendRFIDMovementEvent(ctx, tx, tenant, rfidMovementEvent{
			EPC: epc, EventType: "EDIT_CONFIG", FromStatus: tag.Status, ToStatus: tag.Status,
			TargetType: tag.TargetType, TargetID: tag.TargetID, PONumber: tag.PONumber, StyleCode: tag.StyleCode,
			BulletinID: tag.BulletinID, OperationID: tag.CurrentOperationID, ReaderID: tag.CurrentReaderID,
			StationID: tag.CurrentStationID, Zone: tag.Zone, Qty: tag.Qty, UOM: tag.UOM,
			TrackingMode: tag.TrackingMode, ActorID: actor, Reason: detail,
		})
		affected = append(affected, tag)

	case "reassign":
		// One-step physical reuse of a reusable tag onto a new Roll/Trim/Bundle/Garment/Carton
		epc := normalizeRFIDEPC(req.EPC)
		tag, gErr := loadRFIDTagByEPC(ctx, tx, tenant, epc)
		if gErr != nil {
			http.Error(w, "Tag not found", http.StatusNotFound)
			return
		}
		if tag.Status == "RETIRED" {
			http.Error(w, "Cannot reassign a permanently RETIRED tag", http.StatusConflict)
			return
		}
		if !tag.Reusable && tag.Status == "MAPPED" {
			http.Error(w, "Tag is configured as non-reusable; enable Reusable in Edit Config or use a new tag", http.StatusConflict)
			return
		}
		tID := strings.TrimSpace(req.TargetID)
		if tID == "" || req.Qty == nil || *req.Qty <= 0 {
			http.Error(w, "New target_id and positive qty are required for reassignment", http.StatusBadRequest)
			return
		}
		prevDesc := fmt.Sprintf("%s %s (PO %s)", nonEmptyOr(tag.TargetType, "NONE"), nonEmptyOr(tag.TargetID, "—"), nonEmptyOr(tag.PONumber, "—"))
		prevStatus := tag.Status
		tType := normalizeRFIDTargetType(req.TargetType)
		q := *req.Qty
		tag.Status = "MAPPED"
		tag.TargetType = tType
		tag.TargetID = tID
		tag.PONumber = strings.TrimSpace(req.PONumber)
		tag.StyleCode = strings.ToUpper(strings.TrimSpace(req.StyleCode))
		tag.ColorCode = strings.ToUpper(strings.TrimSpace(req.ColorCode))
		tag.SizeCode = strings.ToUpper(strings.TrimSpace(req.SizeCode))
		tag.Qty = &q
		tag.UOM = normalizeRFIDUOM(req.UOM, tType)
		tag.Zone = nonEmptyOr(strings.TrimSpace(req.Zone), "FLOOR")
		tag.BulletinID = strings.TrimSpace(req.BulletinID)
		tag.CurrentOperationID = strings.TrimSpace(req.OperationID)
		tag.CurrentReaderID = strings.TrimSpace(req.ReaderID)
		tag.CurrentStationID = strings.TrimSpace(req.StationID)
		tag.TrackingMode = normalizeRFIDTrackingMode(req.TrackingMode, tType)
		tag.Cycles++
		tag.LastSeenAt = &now
		if err = upsertRFIDLedgerTag(ctx, tx, tenant, tag); err != nil {
			http.Error(w, "Reassign failed: "+err.Error(), http.StatusUnprocessableEntity)
			return
		}
		_ = appendRFIDMovementEvent(ctx, tx, tenant, rfidMovementEvent{
			EPC: epc, EventType: "REASSIGN", FromStatus: prevStatus, ToStatus: "MAPPED",
			TargetType: tag.TargetType, TargetID: tag.TargetID, PONumber: tag.PONumber, StyleCode: tag.StyleCode,
			BulletinID: tag.BulletinID, OperationID: tag.CurrentOperationID, ReaderID: tag.CurrentReaderID,
			StationID: tag.CurrentStationID, Zone: tag.Zone, Qty: tag.Qty, UOM: tag.UOM,
			TrackingMode: tag.TrackingMode, ActorID: actor,
			Reason: fmt.Sprintf("Reassigned from %s -> %s %s (cycle #%d)%s", prevDesc, tag.TargetType, tag.TargetID, tag.Cycles,
				func() string {
					if r := strings.TrimSpace(req.Reason); r != "" {
						return " · " + r
					}
					return ""
				}()),
		})
		affected = append(affected, tag)

	case "remap":
		oldEPC := normalizeRFIDEPC(req.OldEPC)
		newEPC := normalizeRFIDEPC(req.NewEPC)
		oldTag, gErr := loadRFIDTagByEPC(ctx, tx, tenant, oldEPC)
		if gErr != nil || oldTag.Status != "MAPPED" {
			http.Error(w, "Old tag must be currently MAPPED", http.StatusConflict)
			return
		}
		newTag, nErr := loadRFIDTagByEPC(ctx, tx, tenant, newEPC)
		if nErr != nil || newTag.Status != "UNUSED" {
			http.Error(w, "Replacement tag must be UNUSED in pool", http.StatusConflict)
			return
		}
		disp := strings.ToUpper(strings.TrimSpace(req.Disposition))
		if disp != "FAULTY" && disp != "RETIRED" {
			disp = "FAULTY"
		}
		newTag.Status = "MAPPED"
		newTag.TargetType = oldTag.TargetType
		newTag.TargetID = oldTag.TargetID
		newTag.PONumber = oldTag.PONumber
		newTag.StyleCode = oldTag.StyleCode
		newTag.ColorCode = oldTag.ColorCode
		newTag.SizeCode = oldTag.SizeCode
		newTag.Qty = oldTag.Qty
		newTag.UOM = oldTag.UOM
		newTag.Zone = oldTag.Zone
		newTag.BulletinID = oldTag.BulletinID
		newTag.CurrentOperationID = oldTag.CurrentOperationID
		newTag.CurrentReaderID = oldTag.CurrentReaderID
		newTag.CurrentStationID = oldTag.CurrentStationID
		newTag.TrackingMode = oldTag.TrackingMode
		newTag.Parents = []string{oldEPC}
		newTag.Cycles++
		newTag.LastSeenAt = &now

		oldTag.Status = disp
		oldTag.Zone = "QUARANTINE"
		if err = upsertRFIDLedgerTag(ctx, tx, tenant, newTag); err != nil {
			http.Error(w, "Remap failed (new tag)", http.StatusUnprocessableEntity)
			return
		}
		if err = upsertRFIDLedgerTag(ctx, tx, tenant, oldTag); err != nil {
			http.Error(w, "Remap failed (old tag)", http.StatusUnprocessableEntity)
			return
		}
		_ = appendRFIDMovementEvent(ctx, tx, tenant, rfidMovementEvent{
			EPC: newEPC, EventType: "REMAP", FromStatus: "MAPPED", ToStatus: "MAPPED",
			TargetType: newTag.TargetType, TargetID: newTag.TargetID, PONumber: newTag.PONumber, StyleCode: newTag.StyleCode,
			BulletinID: newTag.BulletinID, Zone: newTag.Zone, Qty: newTag.Qty, UOM: newTag.UOM,
			RelatedEPCs: []string{oldEPC, newEPC}, ActorID: actor,
			Reason: fmt.Sprintf("Transferred from %s (marked %s): %s", oldEPC, disp, nonEmptyOr(strings.TrimSpace(req.Reason), "Tag replaced")),
		})
		affected = append(affected, newTag, oldTag)

	case "split":
		parentEPC := normalizeRFIDEPC(req.EPC)
		epcA := normalizeRFIDEPC(req.ChildAEPC)
		epcB := normalizeRFIDEPC(req.ChildBEPC)
		parent, gErr := loadRFIDTagByEPC(ctx, tx, tenant, parentEPC)
		if gErr != nil || parent.Status != "MAPPED" || parent.Qty == nil {
			http.Error(w, "Parent tag must be MAPPED with a quantity", http.StatusConflict)
			return
		}
		childA, aErr := loadRFIDTagByEPC(ctx, tx, tenant, epcA)
		childB, bErr := loadRFIDTagByEPC(ctx, tx, tenant, epcB)
		if aErr != nil || childA.Status != "UNUSED" || bErr != nil || childB.Status != "UNUSED" || epcA == epcB {
			http.Error(w, "Both child tags must be distinct UNUSED tags", http.StatusConflict)
			return
		}
		if req.ChildAQty <= 0 || req.ChildBQty <= 0 {
			http.Error(w, "Both child quantities must be positive", http.StatusBadRequest)
			return
		}
		if math.Abs((req.ChildAQty+req.ChildBQty)-*parent.Qty) > 0.001 {
			http.Error(w, fmt.Sprintf("Conservation error: %.2f + %.2f != parent qty %.2f", req.ChildAQty, req.ChildBQty, *parent.Qty), http.StatusUnprocessableEntity)
			return
		}
		qA, qB := req.ChildAQty, req.ChildBQty
		for _, pair := range []struct {
			c      *rfidLedgerTag
			suffix string
			q      float64
		}{
			{&childA, "-A", qA},
			{&childB, "-B", qB},
		} {
			qCopy := pair.q
			pair.c.Status = "MAPPED"
			pair.c.TargetType = parent.TargetType
			pair.c.TargetID = parent.TargetID + pair.suffix
			pair.c.PONumber = parent.PONumber
			pair.c.StyleCode = parent.StyleCode
			pair.c.ColorCode = parent.ColorCode
			pair.c.SizeCode = parent.SizeCode
			pair.c.Qty = &qCopy
			pair.c.UOM = parent.UOM
			pair.c.Zone = parent.Zone
			pair.c.BulletinID = parent.BulletinID
			pair.c.CurrentOperationID = parent.CurrentOperationID
			pair.c.CurrentReaderID = parent.CurrentReaderID
			pair.c.CurrentStationID = parent.CurrentStationID
			pair.c.TrackingMode = parent.TrackingMode
			pair.c.Parents = []string{parentEPC}
			pair.c.Cycles++
			pair.c.LastSeenAt = &now
		}
		parent.Status = "UNUSED"
		parent.TargetID = ""
		parent.Qty = nil
		parent.Zone = "TAG_STORE"
		parent.CurrentOperationID = ""
		parent.CurrentReaderID = ""
		parent.CurrentStationID = ""
		if err = upsertRFIDLedgerTag(ctx, tx, tenant, childA); err != nil {
			http.Error(w, "Split failed (child A)", http.StatusUnprocessableEntity)
			return
		}
		if err = upsertRFIDLedgerTag(ctx, tx, tenant, childB); err != nil {
			http.Error(w, "Split failed (child B)", http.StatusUnprocessableEntity)
			return
		}
		if err = upsertRFIDLedgerTag(ctx, tx, tenant, parent); err != nil {
			http.Error(w, "Split failed (parent)", http.StatusUnprocessableEntity)
			return
		}
		_ = appendRFIDMovementEvent(ctx, tx, tenant, rfidMovementEvent{
			EPC: parentEPC, EventType: "SPLIT", FromStatus: "MAPPED", ToStatus: "UNUSED",
			TargetType: childA.TargetType, TargetID: childA.TargetID + " / " + childB.TargetID,
			PONumber: childA.PONumber, StyleCode: childA.StyleCode, BulletinID: childA.BulletinID,
			Zone: childA.Zone, UOM: childA.UOM, RelatedEPCs: []string{parentEPC, epcA, epcB}, ActorID: actor,
			Reason: fmt.Sprintf("Split into %s (%g) + %s (%g); parent recycled (%s)", epcA, qA, epcB, qB, nonEmptyOr(strings.TrimSpace(req.Reason), "Bundle/roll split")),
		})
		affected = append(affected, childA, childB, parent)

	case "combine":
		epcA := normalizeRFIDEPC(req.SourceAEPC)
		epcB := normalizeRFIDEPC(req.SourceBEPC)
		destEPC := normalizeRFIDEPC(req.DestEPC)
		srcA, aErr := loadRFIDTagByEPC(ctx, tx, tenant, epcA)
		srcB, bErr := loadRFIDTagByEPC(ctx, tx, tenant, epcB)
		dest, dErr := loadRFIDTagByEPC(ctx, tx, tenant, destEPC)
		if aErr != nil || srcA.Status != "MAPPED" || bErr != nil || srcB.Status != "MAPPED" || epcA == epcB {
			http.Error(w, "Both source tags must be distinct MAPPED tags", http.StatusConflict)
			return
		}
		if srcA.PONumber != srcB.PONumber {
			http.Error(w, fmt.Sprintf("Cross-PO merge blocked: %s != %s", srcA.PONumber, srcB.PONumber), http.StatusUnprocessableEntity)
			return
		}
		if dErr != nil || dest.Status != "UNUSED" {
			http.Error(w, "Destination tag must be UNUSED", http.StatusConflict)
			return
		}
		destTarget := strings.TrimSpace(req.TargetID)
		if destTarget == "" {
			http.Error(w, "Combined target_id is required", http.StatusBadRequest)
			return
		}
		tot := 0.0
		if srcA.Qty != nil {
			tot += *srcA.Qty
		}
		if srcB.Qty != nil {
			tot += *srcB.Qty
		}
		dest.Status = "MAPPED"
		dest.TargetType = nonEmptyOr(strings.ToUpper(strings.TrimSpace(req.TargetType)), srcA.TargetType)
		dest.TargetID = destTarget
		dest.PONumber = srcA.PONumber
		dest.StyleCode = srcA.StyleCode
		dest.ColorCode = srcA.ColorCode
		dest.SizeCode = srcA.SizeCode
		dest.Qty = &tot
		dest.UOM = srcA.UOM
		dest.Zone = nonEmptyOr(strings.TrimSpace(req.Zone), srcA.Zone)
		dest.BulletinID = nonEmptyOr(strings.TrimSpace(req.BulletinID), srcA.BulletinID)
		dest.TrackingMode = srcA.TrackingMode
		dest.Parents = []string{epcA, epcB}
		dest.Cycles++
		dest.LastSeenAt = &now

		for _, sTag := range []*rfidLedgerTag{&srcA, &srcB} {
			sTag.Status = "UNUSED"
			sTag.TargetID = ""
			sTag.Qty = nil
			sTag.Zone = "TAG_STORE"
			sTag.CurrentOperationID = ""
			sTag.CurrentReaderID = ""
			sTag.CurrentStationID = ""
		}
		if err = upsertRFIDLedgerTag(ctx, tx, tenant, dest); err != nil {
			http.Error(w, "Combine failed (dest)", http.StatusUnprocessableEntity)
			return
		}
		_ = upsertRFIDLedgerTag(ctx, tx, tenant, srcA)
		_ = upsertRFIDLedgerTag(ctx, tx, tenant, srcB)
		_ = appendRFIDMovementEvent(ctx, tx, tenant, rfidMovementEvent{
			EPC: destEPC, EventType: "COMBINE", FromStatus: "UNUSED", ToStatus: "MAPPED",
			TargetType: dest.TargetType, TargetID: dest.TargetID, PONumber: dest.PONumber, StyleCode: dest.StyleCode,
			BulletinID: dest.BulletinID, Zone: dest.Zone, Qty: &tot, UOM: dest.UOM,
			RelatedEPCs: []string{epcA, epcB, destEPC}, ActorID: actor,
			Reason: fmt.Sprintf("Merged %s + %s -> %s (%g %s); sources recycled (%s)", epcA, epcB, destTarget, tot, dest.UOM, nonEmptyOr(strings.TrimSpace(req.Reason), "Merged items")),
		})
		affected = append(affected, dest, srcA, srcB)

	case "scan_move", "count_verify":
		epc := normalizeRFIDEPC(req.EPC)
		tag, gErr := loadRFIDTagByEPC(ctx, tx, tenant, epc)
		if gErr != nil {
			http.Error(w, fmt.Sprintf("Tag %s not found in RFID pool", epc), http.StatusNotFound)
			return
		}
		if tag.Status != "MAPPED" {
			http.Error(w, fmt.Sprintf("Tag %s is %s (must be MAPPED to record physical movement)", epc, tag.Status), http.StatusConflict)
			return
		}
		bulID := nonEmptyOr(strings.TrimSpace(req.BulletinID), tag.BulletinID)
		opID := strings.TrimSpace(req.OperationID)
		readerID := strings.TrimSpace(req.ReaderID)
		stationID := strings.TrimSpace(req.StationID)
		zone := nonEmptyOr(strings.TrimSpace(req.Zone), tag.Zone)
		mode := nonEmptyOr(strings.ToUpper(strings.TrimSpace(req.TrackingMode)), tag.TrackingMode)

		// If linked to a bulletin, resolve matching operation by OperationID or ReaderID & validate tracking mode
		if bulID != "" && (opID != "" || readerID != "") {
			if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_scan_bul`); spErr == nil {
				var opsRaw []byte
				if bErr := tx.QueryRowContext(ctx, `SELECT operations FROM operation_bulletins_v59 WHERE tenant_id=$1 AND id=$2::uuid`, tenant, bulID).Scan(&opsRaw); bErr == nil {
					var ops []operationBulletinOp
					if json.Unmarshal(opsRaw, &ops) == nil {
						for _, op := range ops {
							if (opID != "" && strings.EqualFold(op.OperationID, opID)) || (opID == "" && readerID != "" && strings.EqualFold(op.ReaderID, readerID)) {
								opID = op.OperationID
								if readerID == "" {
									readerID = op.ReaderID
								}
								if stationID == "" {
									stationID = op.WorkstationID
								}
								if zone == "" || zone == "FLOOR" {
									zone = strings.ToUpper(strings.ReplaceAll(op.Section, " ", "_"))
								}
								_, warning = validateBulletinScanMode(op, mode)
								break
							}
						}
					}
				} else {
					_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_scan_bul`)
				}
				_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_scan_bul`)
			}
		}

		scanQty := tag.Qty
		if req.Qty != nil && *req.Qty > 0 {
			q := *req.Qty
			scanQty = &q
			tag.Qty = &q
		}
		tag.BulletinID = bulID
		if opID != "" {
			tag.CurrentOperationID = opID
		}
		if readerID != "" {
			tag.CurrentReaderID = readerID
		}
		if stationID != "" {
			tag.CurrentStationID = stationID
		}
		tag.Zone = nonEmptyOr(zone, tag.Zone)
		tag.TrackingMode = normalizeRFIDTrackingMode(mode, tag.TargetType)
		tag.LastSeenAt = &now
		if err = upsertRFIDLedgerTag(ctx, tx, tenant, tag); err != nil {
			http.Error(w, "Scan update failed: "+err.Error(), http.StatusUnprocessableEntity)
			return
		}

		// Sync piece count into active Assigned OB (ob_assignments_v52) when PO + Operation match
		if tag.PONumber != "" && tag.CurrentOperationID != "" && scanQty != nil && *scanQty > 0 {
			if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_sync_assigned_ob`); spErr == nil {
				delta := int(math.Round(*scanQty))
				if _, uErr := tx.ExecContext(ctx, `
					UPDATE ob_assignments_v52
					SET completed_qty = completed_qty + $4
					WHERE tenant_id=$1 AND po_id=$2 AND operation_id=$3 AND status='ASSIGNED'`,
					tenant, tag.PONumber, tag.CurrentOperationID, delta); uErr != nil {
					_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_sync_assigned_ob`)
				}
				_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_sync_assigned_ob`)
			}
		}

		evType := "SCAN_MOVE"
		if action == "count_verify" {
			evType = "COUNT_VERIFY"
		}
		rsn := strings.TrimSpace(req.Reason)
		if rsn == "" {
			rsn = fmt.Sprintf("Scanned %s %s at %s (op %s, zone %s)", tag.TargetType, tag.TargetID, nonEmptyOr(tag.CurrentReaderID, "HANDHELD"), nonEmptyOr(tag.CurrentOperationID, "—"), tag.Zone)
		}
		if warning != "" {
			rsn += " [WARN: " + warning + "]"
		}
		_ = appendRFIDMovementEvent(ctx, tx, tenant, rfidMovementEvent{
			EPC: epc, EventType: evType, FromStatus: "MAPPED", ToStatus: "MAPPED",
			TargetType: tag.TargetType, TargetID: tag.TargetID, PONumber: tag.PONumber, StyleCode: tag.StyleCode,
			BulletinID: tag.BulletinID, OperationID: tag.CurrentOperationID, ReaderID: tag.CurrentReaderID,
			StationID: tag.CurrentStationID, Zone: tag.Zone, Qty: scanQty, UOM: tag.UOM,
			TrackingMode: tag.TrackingMode, ActorID: actor, Reason: rsn,
		})
		affected = append(affected, tag)

	case "return_unused", "recover", "retire":
		epc := normalizeRFIDEPC(req.EPC)
		tag, gErr := loadRFIDTagByEPC(ctx, tx, tenant, epc)
		if gErr != nil {
			http.Error(w, "Tag not found", http.StatusNotFound)
			return
		}
		prevStatus := tag.Status
		prevTarget := nonEmptyOr(tag.TargetID, "none")
		evType := "RETURN_UNUSED"
		switch action {
		case "return_unused":
			if !tag.Reusable && prevStatus == "MAPPED" {
				warning = "Tag was marked non-reusable; released to UNUSED pool by operator override"
			}
			tag.Status = "UNUSED"
			tag.Zone = "TAG_STORE"
			evType = "RETURN_UNUSED"
		case "recover":
			if prevStatus != "FAULTY" {
				http.Error(w, fmt.Sprintf("Recover applies to FAULTY tags (current status: %s)", prevStatus), http.StatusConflict)
				return
			}
			tag.Status = "UNUSED"
			tag.Zone = "TAG_STORE"
			evType = "RECOVER"
		case "retire":
			tag.Status = "RETIRED"
			tag.Zone = "SCRAP"
			evType = "RETIRE"
		}
		tag.TargetID = ""
		tag.Qty = nil
		tag.BulletinID = ""
		tag.CurrentOperationID = ""
		tag.CurrentReaderID = ""
		tag.CurrentStationID = ""
		if err = upsertRFIDLedgerTag(ctx, tx, tenant, tag); err != nil {
			http.Error(w, "Status update failed", http.StatusUnprocessableEntity)
			return
		}
		_ = appendRFIDMovementEvent(ctx, tx, tenant, rfidMovementEvent{
			EPC: epc, EventType: evType, FromStatus: prevStatus, ToStatus: tag.Status,
			Zone: tag.Zone, ActorID: actor,
			Reason: fmt.Sprintf("Previous target: %s (%s)", prevTarget, nonEmptyOr(strings.TrimSpace(req.Reason), action)),
		})
		affected = append(affected, tag)

	default:
		http.Error(w, "Unsupported action (use commission, map, edit, reassign, remap, split, combine, scan_move, count_verify, return_unused, recover, retire)", http.StatusBadRequest)
		return
	}

	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusOK, map[string]any{
		"status":   "OK",
		"action":   action,
		"affected": affected,
		"warning":  warning,
	})
}
