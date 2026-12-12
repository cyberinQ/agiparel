// Author: Sunil Jain, CyberinQ LLC
// Dynamic RFID Reader Service Registry & OB Scan-Mode Wiring API (v67):
// Tracks NFC/UHF readers dynamically going IN_SERVICE / OUT_OF_SERVICE / MAINTENANCE,
// and wires OB checkbox modes (SINGLE_BUNDLE, BUNDLE_WITH_BUNDLE, BUNDLE_TO_SINGLE, SINGLE_PC)
// directly to assigned physical RFID readers.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type rfidReaderRecordV67 struct {
	ID              string `json:"id,omitempty"`
	ReaderID        string `json:"reader_id"`
	ReaderType      string `json:"reader_type"` // NFC | UHF
	Status          string `json:"status"`      // IN_SERVICE | OUT_OF_SERVICE | MAINTENANCE
	StationID       string `json:"station_id,omitempty"`
	OperationID     string `json:"operation_id,omitempty"`
	BulletinID      string `json:"bulletin_id,omitempty"`
	ScanMode        string `json:"scan_mode"` // IDLE | SINGLE_BUNDLE | BUNDLE_WITH_BUNDLE | BUNDLE_TO_SINGLE | SINGLE_PC | VALIDATE
	Notes           string `json:"notes,omitempty"`
	LastHeartbeatAt string `json:"last_heartbeat_at,omitempty"`
	UpdatedAt       string `json:"updated_at,omitempty"`
}

func normalizeRFIDReaderTypeV67(raw, readerID string) string {
	u := strings.ToUpper(strings.TrimSpace(raw))
	if u == "UHF" || u == "NFC" {
		return u
	}
	if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(readerID)), "UHF") {
		return "UHF"
	}
	return "NFC"
}

func normalizeRFIDReaderStatusV67(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "OUT_OF_SERVICE", "OFFLINE", "DOWN":
		return "OUT_OF_SERVICE"
	case "MAINTENANCE", "PM":
		return "MAINTENANCE"
	default:
		return "IN_SERVICE"
	}
}

func normalizeRFIDReaderScanModeV67(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "SINGLE_BUNDLE", "BUNDLE_ALONE":
		return "SINGLE_BUNDLE"
	case "BUNDLE_WITH_BUNDLE", "BUNDLE_PLUS_BUNDLE":
		return "BUNDLE_WITH_BUNDLE"
	case "BUNDLE_TO_SINGLE":
		return "BUNDLE_TO_SINGLE"
	case "SINGLE_PC", "SINGLE_PIECE":
		return "SINGLE_PC"
	case "VALIDATE":
		return "VALIDATE"
	default:
		return "IDLE"
	}
}

func deriveOpRFIDScanModeV67(op operationBulletinOp) string {
	switch {
	case op.TrackBundleToSingle:
		return "BUNDLE_TO_SINGLE"
	case op.TrackBundleWithBundle:
		return "BUNDLE_WITH_BUNDLE"
	case op.TrackSinglePc:
		return "SINGLE_PC"
	case op.TrackBundleAlone:
		return "SINGLE_BUNDLE"
	case op.TrackValidate:
		return "VALIDATE"
	default:
		return "IDLE"
	}
}

func loadRFIDReadersListV67(ctx context.Context, tx *sql.Tx, tenant string) ([]rfidReaderRecordV67, error) {
	if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_rfid_readers_v67`); spErr != nil {
		return []rfidReaderRecordV67{}, nil
	}
	queryAll := func() ([]rfidReaderRecordV67, error) {
		rows, err := tx.QueryContext(ctx, `
			SELECT id::text, reader_id, reader_type, status, station_id, operation_id,
			       COALESCE(bulletin_id::text, ''), scan_mode, notes, last_heartbeat_at, updated_at
			FROM public.rfid_readers_v67
			WHERE tenant_id=$1
			ORDER BY reader_type ASC, length(reader_id) ASC, reader_id ASC`, tenant)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []rfidReaderRecordV67{}
		for rows.Next() {
			var r rfidReaderRecordV67
			var hb, upd time.Time
			if rows.Scan(&r.ID, &r.ReaderID, &r.ReaderType, &r.Status, &r.StationID, &r.OperationID,
				&r.BulletinID, &r.ScanMode, &r.Notes, &hb, &upd) == nil {
				r.LastHeartbeatAt = hb.UTC().Format(time.RFC3339)
				r.UpdatedAt = upd.UTC().Format(time.RFC3339)
				out = append(out, r)
			}
		}
		return out, nil
	}

	items, err := queryAll()
	if err != nil {
		_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_rfid_readers_v67`)
		_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_rfid_readers_v67`)
		return []rfidReaderRecordV67{}, nil
	}
	if len(items) == 0 {
		// Seed starter in-service NFC & UHF floor readers for this tenant on first access
		for i := 1; i <= 12; i++ {
			_, _ = tx.ExecContext(ctx, `
				INSERT INTO public.rfid_readers_v67 (tenant_id, reader_id, reader_type, status, scan_mode, notes)
				VALUES ($1, $2, 'NFC', 'IN_SERVICE', 'SINGLE_BUNDLE', 'Prep / Sub-Assembly NFC Reader')
				ON CONFLICT (tenant_id, reader_id) DO NOTHING`, tenant, fmt.Sprintf("NFC-%d", i))
		}
		for i := 1; i <= 12; i++ {
			_, _ = tx.ExecContext(ctx, `
				INSERT INTO public.rfid_readers_v67 (tenant_id, reader_id, reader_type, status, scan_mode, notes)
				VALUES ($1, $2, 'UHF', 'IN_SERVICE', 'SINGLE_PC', 'Assembly / Finishing UHF Reader')
				ON CONFLICT (tenant_id, reader_id) DO NOTHING`, tenant, fmt.Sprintf("UHF-%d", i))
		}
		if seeded, sErr := queryAll(); sErr == nil {
			items = seeded
		}
	}
	_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_rfid_readers_v67`)
	return items, nil
}

// syncOBReadersV67 wires each OB operation's assigned Reader ID and RFID checkbox mode
// directly into public.rfid_readers_v67 (preserving OUT_OF_SERVICE / MAINTENANCE flags).
func syncOBReadersV67(ctx context.Context, tx *sql.Tx, tenant, bulletinID string, ops []operationBulletinOp) {
	if tx == nil || len(ops) == 0 {
		return
	}
	if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_sync_ob_readers_v67`); spErr != nil {
		return
	}
	var bulParam any
	if strings.TrimSpace(bulletinID) != "" {
		bulParam = strings.TrimSpace(bulletinID)
	}
	for _, op := range ops {
		rid := strings.ToUpper(strings.TrimSpace(op.ReaderID))
		if rid == "" {
			continue
		}
		rType := normalizeRFIDReaderTypeV67("", rid)
		mode := deriveOpRFIDScanModeV67(op)
		station := strings.TrimSpace(op.WorkstationID)
		if station == "" {
			station = strings.TrimSpace(op.MachineID)
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO public.rfid_readers_v67 (
				tenant_id, reader_id, reader_type, status, station_id, operation_id, bulletin_id, scan_mode, updated_at
			) VALUES ($1, $2, $3, 'IN_SERVICE', $4, $5, $6::uuid, $7, clock_timestamp())
			ON CONFLICT (tenant_id, reader_id) DO UPDATE SET
				station_id = EXCLUDED.station_id,
				operation_id = EXCLUDED.operation_id,
				bulletin_id = COALESCE(EXCLUDED.bulletin_id, public.rfid_readers_v67.bulletin_id),
				scan_mode = EXCLUDED.scan_mode,
				updated_at = clock_timestamp()`,
			tenant, rid, rType, station, strings.TrimSpace(op.OperationID), bulParam, mode); err != nil {
			_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_sync_ob_readers_v67`)
			_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_sync_ob_readers_v67`)
			return
		}
	}
	_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_sync_ob_readers_v67`)
}

// GET / POST /api/v1/rfid/readers
func (s *EdgeServer) handleRFIDReadersV67(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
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

	countStatuses := func(list []rfidReaderRecordV67) (int, int, int) {
		var inSvc, outSvc, maint int
		for _, it := range list {
			switch it.Status {
			case "IN_SERVICE":
				inSvc++
			case "MAINTENANCE":
				maint++
			default:
				outSvc++
			}
		}
		return inSvc, outSvc, maint
	}

	if r.Method == http.MethodGet {
		all, _ := loadRFIDReadersListV67(ctx, tx, tenant)
		statusFilter := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("status")))
		typeFilter := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("type")))
		filtered := make([]rfidReaderRecordV67, 0, len(all))
		for _, it := range all {
			if statusFilter != "" && it.Status != statusFilter {
				continue
			}
			if typeFilter != "" && it.ReaderType != typeFilter {
				continue
			}
			filtered = append(filtered, it)
		}
		inSvc, outSvc, maint := countStatuses(all)
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{
			"readers":              filtered,
			"count":                len(filtered),
			"in_service_count":     inSvc,
			"out_of_service_count": outSvc,
			"maintenance_count":    maint,
		})
		return
	}

	var req struct {
		Action      string                `json:"action,omitempty"` // upsert | set_status | wire_mode
		ReaderID    string                `json:"reader_id,omitempty"`
		ReaderType  string                `json:"reader_type,omitempty"`
		Status      string                `json:"status,omitempty"`
		StationID   string                `json:"station_id,omitempty"`
		OperationID string                `json:"operation_id,omitempty"`
		BulletinID  string                `json:"bulletin_id,omitempty"`
		ScanMode    string                `json:"scan_mode,omitempty"`
		Notes       string                `json:"notes,omitempty"`
		Bindings    []rfidReaderRecordV67 `json:"bindings,omitempty"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}

	act := strings.ToLower(strings.TrimSpace(req.Action))
	if act == "wire_mode" && len(req.Bindings) > 0 {
		for _, b := range req.Bindings {
			rid := strings.ToUpper(strings.TrimSpace(b.ReaderID))
			if rid == "" {
				continue
			}
			rType := normalizeRFIDReaderTypeV67(b.ReaderType, rid)
			mode := normalizeRFIDReaderScanModeV67(b.ScanMode)
			var bul any
			if strings.TrimSpace(b.BulletinID) != "" {
				bul = strings.TrimSpace(b.BulletinID)
			}
			if _, err = tx.ExecContext(ctx, `
				INSERT INTO public.rfid_readers_v67 (
					tenant_id, reader_id, reader_type, status, station_id, operation_id, bulletin_id, scan_mode, updated_at
				) VALUES ($1,$2,$3,'IN_SERVICE',$4,$5,$6::uuid,$7,clock_timestamp())
				ON CONFLICT (tenant_id, reader_id) DO UPDATE SET
					station_id=EXCLUDED.station_id,
					operation_id=EXCLUDED.operation_id,
					bulletin_id=COALESCE(EXCLUDED.bulletin_id, public.rfid_readers_v67.bulletin_id),
					scan_mode=EXCLUDED.scan_mode,
					updated_at=clock_timestamp()`,
				tenant, rid, rType, strings.TrimSpace(b.StationID), strings.TrimSpace(b.OperationID), bul, mode); err != nil {
				http.Error(w, "Failed to wire reader "+rid+": "+err.Error(), http.StatusInternalServerError)
				return
			}
		}
	} else {
		rid := strings.ToUpper(strings.TrimSpace(req.ReaderID))
		if rid == "" {
			http.Error(w, "reader_id is required", http.StatusBadRequest)
			return
		}
		rType := normalizeRFIDReaderTypeV67(req.ReaderType, rid)
		status := normalizeRFIDReaderStatusV67(req.Status)
		mode := normalizeRFIDReaderScanModeV67(req.ScanMode)
		var bul any
		if strings.TrimSpace(req.BulletinID) != "" {
			bul = strings.TrimSpace(req.BulletinID)
		}
		if act == "wire_mode" {
			_, err = tx.ExecContext(ctx, `
				INSERT INTO public.rfid_readers_v67 (
					tenant_id, reader_id, reader_type, status, station_id, operation_id, bulletin_id, scan_mode, notes, updated_at
				) VALUES ($1,$2,$3,'IN_SERVICE',$4,$5,$6::uuid,$7,$8,clock_timestamp())
				ON CONFLICT (tenant_id, reader_id) DO UPDATE SET
					station_id=CASE WHEN EXCLUDED.station_id<>'' THEN EXCLUDED.station_id ELSE public.rfid_readers_v67.station_id END,
					operation_id=CASE WHEN EXCLUDED.operation_id<>'' THEN EXCLUDED.operation_id ELSE public.rfid_readers_v67.operation_id END,
					bulletin_id=COALESCE(EXCLUDED.bulletin_id, public.rfid_readers_v67.bulletin_id),
					scan_mode=EXCLUDED.scan_mode,
					notes=CASE WHEN EXCLUDED.notes<>'' THEN EXCLUDED.notes ELSE public.rfid_readers_v67.notes END,
					updated_at=clock_timestamp()`,
				tenant, rid, rType, strings.TrimSpace(req.StationID), strings.TrimSpace(req.OperationID), bul, mode, strings.TrimSpace(req.Notes))
		} else if act == "set_status" {
			_, err = tx.ExecContext(ctx, `
				INSERT INTO public.rfid_readers_v67 (
					tenant_id, reader_id, reader_type, status, notes, last_heartbeat_at, updated_at
				) VALUES ($1,$2,$3,$4,$5,clock_timestamp(),clock_timestamp())
				ON CONFLICT (tenant_id, reader_id) DO UPDATE SET
					status=EXCLUDED.status,
					notes=CASE WHEN EXCLUDED.notes<>'' THEN EXCLUDED.notes ELSE public.rfid_readers_v67.notes END,
					last_heartbeat_at=CASE WHEN EXCLUDED.status='IN_SERVICE' THEN clock_timestamp() ELSE public.rfid_readers_v67.last_heartbeat_at END,
					updated_at=clock_timestamp()`,
				tenant, rid, rType, status, strings.TrimSpace(req.Notes))
		} else {
			_, err = tx.ExecContext(ctx, `
				INSERT INTO public.rfid_readers_v67 (
					tenant_id, reader_id, reader_type, status, station_id, operation_id, bulletin_id, scan_mode, notes, last_heartbeat_at, updated_at
				) VALUES ($1,$2,$3,$4,$5,$6,$7::uuid,$8,$9,clock_timestamp(),clock_timestamp())
				ON CONFLICT (tenant_id, reader_id) DO UPDATE SET
					reader_type=EXCLUDED.reader_type,
					status=EXCLUDED.status,
					station_id=CASE WHEN EXCLUDED.station_id<>'' THEN EXCLUDED.station_id ELSE public.rfid_readers_v67.station_id END,
					operation_id=CASE WHEN EXCLUDED.operation_id<>'' THEN EXCLUDED.operation_id ELSE public.rfid_readers_v67.operation_id END,
					bulletin_id=COALESCE(EXCLUDED.bulletin_id, public.rfid_readers_v67.bulletin_id),
					scan_mode=CASE WHEN EXCLUDED.scan_mode<>'IDLE' THEN EXCLUDED.scan_mode ELSE public.rfid_readers_v67.scan_mode END,
					notes=CASE WHEN EXCLUDED.notes<>'' THEN EXCLUDED.notes ELSE public.rfid_readers_v67.notes END,
					last_heartbeat_at=CASE WHEN EXCLUDED.status='IN_SERVICE' THEN clock_timestamp() ELSE public.rfid_readers_v67.last_heartbeat_at END,
					updated_at=clock_timestamp()`,
				tenant, rid, rType, status, strings.TrimSpace(req.StationID), strings.TrimSpace(req.OperationID), bul, mode, strings.TrimSpace(req.Notes))
		}
		if err != nil {
			http.Error(w, "Failed to update RFID reader: "+err.Error(), http.StatusInternalServerError)
			return
		}
	}

	all, _ := loadRFIDReadersListV67(ctx, tx, tenant)
	inSvc, outSvc, maint := countStatuses(all)
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusInternalServerError)
		return
	}
	docJSON(w, http.StatusOK, map[string]any{
		"saved":                true,
		"readers":              all,
		"in_service_count":     inSvc,
		"out_of_service_count": outSvc,
		"maintenance_count":    maint,
	})
}
