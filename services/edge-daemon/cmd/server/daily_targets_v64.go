// Author: Sunil Jain, CyberinQ LLC
// Blocks B & C (v64): Morning Roll-Call Attendance, Dynamic 5-Level Situational Target Engine
// (Line/Day, Line/Hour, Shift Hourly Curve, Machine/Op Target, Worker Target),
// and Live Machine Breakdown & Maintenance Cascade.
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

type attendanceWorkerRowV64 struct {
	WorkerID          string  `json:"worker_id"`
	EmployeeCode      string  `json:"employee_code"`
	Name              string  `json:"name"`
	PrimarySkill      string  `json:"primary_skill"`
	SecondarySkill    string  `json:"secondary_skill"`
	SkillGrade        string  `json:"skill_grade"`
	HistoricalEffPct  float64 `json:"historical_eff_pct"`
	SampleCount       int     `json:"sample_count"`
	HourlyRateINR     float64 `json:"hourly_rate_inr"`
	Status            string  `json:"status"` // PRESENT | LATE | ABSENT | ON_LEAVE | UNMARKED
	AssignedLineID    string  `json:"assigned_line_id"`
	AssignedStationID string  `json:"assigned_station_id"`
	ClockInTime       string  `json:"clock_in_time,omitempty"`
}

type hourlyTargetSlotV64 struct {
	HourNo        int     `json:"hour_no"`
	Label         string  `json:"label"`
	WeightPct     float64 `json:"weight_pct"`
	TargetPcs     int     `json:"target_pcs"`
	CumulativePcs int     `json:"cumulative_pcs"`
}

type stationWorkerTargetV64 struct {
	SlNo             int     `json:"sl_no"`
	Section          string  `json:"section"`
	OperationCode    string  `json:"operation_code"`
	OperationDesc    string  `json:"operation_desc"`
	MachineType      string  `json:"machine_type"`
	CanonicalClass   string  `json:"canonical_class"`
	MachineID        string  `json:"machine_id"`
	MachineStatus    string  `json:"machine_status"`
	SAM              float64 `json:"sam"`
	PlannedWS        float64 `json:"planned_ws"`
	AssignedWorkers  int     `json:"assigned_workers"`
	OperatorID       string  `json:"operator_id"`
	OperatorName     string  `json:"operator_name"`
	SkillGrade       string  `json:"skill_grade"`
	AttendanceStatus string  `json:"attendance_status"`
	ProficiencyPct   int     `json:"proficiency_pct"`
	MachineTargetHr  int     `json:"machine_target_hr"`
	MachineTargetDay int     `json:"machine_target_day"`
	WorkerTargetHr   int     `json:"worker_target_hr"`
	WorkerTargetDay  int     `json:"worker_target_day"`
	LoadPct          float64 `json:"load_pct"`
	IsClubbed        bool    `json:"is_clubbed"`
	IsBottleneck     bool    `json:"is_bottleneck"`
	AlertNote        string  `json:"alert_note,omitempty"`
	SuggestedFix     string  `json:"suggested_fix,omitempty"`
}

type dailyShiftPlanDocV64 struct {
	ID                       string                   `json:"id,omitempty"`
	ShiftDate                string                   `json:"shift_date"`
	LineID                   string                   `json:"line_id"`
	PONumber                 string                   `json:"po_number"`
	StyleCode                string                   `json:"style_code"`
	OBID                     string                   `json:"ob_id"`
	OBVersion                int                      `json:"ob_version"`
	ShiftMinutes             int                      `json:"shift_minutes"`
	PlannedEfficiencyPct     float64                  `json:"planned_efficiency_pct"`
	PresentCount             int                      `json:"present_count"`
	LateCount                int                      `json:"late_count"`
	AbsentCount              int                      `json:"absent_count"`
	FloaterCount             int                      `json:"floater_count"`
	ActiveMachinesCount      int                      `json:"active_machines_count"`
	DownMachinesCount        int                      `json:"down_machines_count"`
	IELineTargetDay          int                      `json:"ie_line_target_day"`
	SituationalLineTargetDay int                      `json:"situational_line_target_day"`
	SituationalLineTargetHr  float64                  `json:"situational_line_target_hour"`
	AttainmentVsIEPct        float64                  `json:"attainment_vs_ie_pct"`
	BottleneckOpCode         string                   `json:"bottleneck_op_code"`
	BottleneckSAM            float64                  `json:"bottleneck_sam"`
	HourlyTargets            []hourlyTargetSlotV64    `json:"hourly_targets"`
	StationWorkerTargets     []stationWorkerTargetV64 `json:"station_worker_targets"`
	Status                   string                   `json:"status"`
	ReasonCode               string                   `json:"reason_code"`
	Notes                    string                   `json:"notes"`
	UpdatedAt                string                   `json:"updated_at,omitempty"`
}

func normalizeShiftDateV64(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) >= 10 {
		if _, err := time.Parse("2006-01-02", s[:10]); err == nil {
			return s[:10]
		}
	}
	return time.Now().Format("2006-01-02")
}

func normalizeSkillGradeV64(raw string) string {
	u := strings.ToUpper(strings.TrimSpace(raw))
	u = strings.TrimPrefix(u, "GRADE_")
	u = strings.TrimPrefix(u, "SKILL_")
	switch u {
	case "A", "B", "C":
		return u
	default:
		return u
	}
}

func loadAttendanceSnapshotV64(ctx context.Context, tx *sql.Tx, tenant, shiftDate string) ([]attendanceWorkerRowV64, map[string]int, error) {
	effMap := loadOperatorEfficiencyMapV65(ctx, tx, tenant)
	rows, err := tx.QueryContext(ctx, `
		SELECT w.id, w.employee_code, w.name, w.primary_skill, w.secondary_skill, w.skill_grade,
		       w.hourly_rate_inr, COALESCE(a.status, 'UNMARKED'),
		       COALESCE(a.assigned_line_id, ''), COALESCE(a.assigned_station_id, ''),
		       COALESCE(to_char(a.clock_in_time AT TIME ZONE 'UTC', 'HH24:MI'), '')
		FROM public.workers w
		LEFT JOIN public.attendance_register a
		       ON a.tenant_id = w.tenant_id AND a.worker_id = w.id AND a.shift_date = $2::date
		WHERE w.tenant_id = $1
		ORDER BY w.employee_code ASC, w.name ASC`, tenant, shiftDate)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	out := []attendanceWorkerRowV64{}
	counts := map[string]int{
		"total": 0, "present": 0, "late": 0, "absent": 0, "on_leave": 0, "unmarked": 0,
		"present_A": 0, "present_B": 0, "present_C": 0, "present_MANUAL": 0,
	}
	for rows.Next() {
		var r attendanceWorkerRowV64
		if err := rows.Scan(
			&r.WorkerID, &r.EmployeeCode, &r.Name, &r.PrimarySkill, &r.SecondarySkill,
			&r.SkillGrade, &r.HourlyRateINR, &r.Status, &r.AssignedLineID, &r.AssignedStationID, &r.ClockInTime,
		); err != nil {
			continue
		}
		r.HistoricalEffPct = lookupOperatorEffPctV65(effMap, nonEmptyOr(r.WorkerID, r.EmployeeCode), "ALL")
		counts["total"]++
		switch strings.ToUpper(r.Status) {
		case "PRESENT":
			counts["present"]++
		case "LATE":
			counts["late"]++
		case "ABSENT":
			counts["absent"]++
		case "ON_LEAVE":
			counts["on_leave"]++
		default:
			counts["unmarked"]++
		}
		if r.Status == "PRESENT" || r.Status == "LATE" {
			g := normalizeSkillGradeV64(r.SkillGrade)
			switch g {
			case "A":
				counts["present_A"]++
			case "B":
				counts["present_B"]++
			case "C":
				counts["present_C"]++
			default:
				counts["present_MANUAL"]++
			}
		}
		out = append(out, r)
	}
	return out, counts, nil
}

// GET/POST /api/v1/floor/attendance
func (s *EdgeServer) handleFloorAttendanceV64(w http.ResponseWriter, r *http.Request) {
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
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	if r.Method == http.MethodGet {
		shiftDate := normalizeShiftDateV64(r.URL.Query().Get("shift_date"))
		workers, counts, err := loadAttendanceSnapshotV64(ctx, tx, tenant, shiftDate)
		if err != nil {
			http.Error(w, "Failed to read attendance: "+err.Error(), http.StatusInternalServerError)
			return
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{
			"shift_date": shiftDate,
			"counts":     counts,
			"workers":    workers,
		})
		return
	}

	var req struct {
		Action         string `json:"action"` // record | mark_all_present | add_worker
		ShiftDate      string `json:"shift_date"`
		LineID         string `json:"line_id"`
		Entries        []struct {
			WorkerID          string `json:"worker_id"`
			Status            string `json:"status"`
			AssignedLineID    string `json:"assigned_line_id"`
			AssignedStationID string `json:"assigned_station_id"`
		} `json:"entries"`
		Worker *struct {
			Name           string  `json:"name"`
			EmployeeCode   string  `json:"employee_code"`
			PrimarySkill   string  `json:"primary_skill"`
			SecondarySkill string  `json:"secondary_skill"`
			SkillGrade     string  `json:"skill_grade"`
			HourlyRateINR  float64 `json:"hourly_rate_inr"`
			LineID         string  `json:"line_id"`
			MarkPresent    bool    `json:"mark_present"`
		} `json:"worker"`
	}
	if !candidateJSONBody(w, r, 131072, &req) {
		return
	}
	shiftDate := normalizeShiftDateV64(req.ShiftDate)
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action == "" {
		action = "record"
	}

	updated := 0
	switch action {
	case "mark_all_present":
		line := strings.TrimSpace(req.LineID)
		if line == "" {
			line = "LINE-01"
		}
		res, err := tx.ExecContext(ctx, `
			INSERT INTO public.attendance_register (tenant_id, worker_id, shift_date, clock_in_time, status, assigned_line_id, assigned_station_id)
			SELECT tenant_id, id, $2::date, clock_timestamp(), 'PRESENT', $3, ''
			FROM public.workers
			WHERE tenant_id=$1
			ON CONFLICT (tenant_id, worker_id, shift_date)
			DO UPDATE SET status='PRESENT', clock_in_time=COALESCE(public.attendance_register.clock_in_time, clock_timestamp()),
			              assigned_line_id=CASE WHEN public.attendance_register.assigned_line_id='' THEN EXCLUDED.assigned_line_id ELSE public.attendance_register.assigned_line_id END`,
			tenant, shiftDate, line)
		if err != nil {
			http.Error(w, "Failed to mark attendance: "+err.Error(), http.StatusInternalServerError)
			return
		}
		if n, err := res.RowsAffected(); err == nil {
			updated = int(n)
		}

	case "add_worker":
		if req.Worker == nil || strings.TrimSpace(req.Worker.Name) == "" {
			http.Error(w, "worker.name required", http.StatusBadRequest)
			return
		}
		empCode := strings.ToUpper(strings.TrimSpace(req.Worker.EmployeeCode))
		if empCode == "" {
			empCode = fmt.Sprintf("OP-%d", time.Now().Unix()%100000)
		}
		wID := "W-" + empCode
		grade := strings.ToUpper(strings.TrimSpace(req.Worker.SkillGrade))
		if grade == "" {
			grade = "B"
		}
		primary := strings.ToUpper(strings.TrimSpace(req.Worker.PrimarySkill))
		if primary == "" {
			primary = "SNLS"
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO public.workers (id, tenant_id, name, employee_code, primary_skill, secondary_skill, skill_grade, hourly_rate_inr)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
			ON CONFLICT (id) DO UPDATE SET name=EXCLUDED.name, primary_skill=EXCLUDED.primary_skill,
			  secondary_skill=EXCLUDED.secondary_skill, skill_grade=EXCLUDED.skill_grade`,
			wID, tenant, strings.TrimSpace(req.Worker.Name), empCode, primary,
			strings.ToUpper(strings.TrimSpace(req.Worker.SecondarySkill)), grade, math.Max(0, req.Worker.HourlyRateINR))
		if err != nil {
			http.Error(w, "Failed to add worker: "+err.Error(), http.StatusInternalServerError)
			return
		}
		if req.Worker.MarkPresent {
			_, _ = tx.ExecContext(ctx, `
				INSERT INTO public.attendance_register (tenant_id, worker_id, shift_date, clock_in_time, status, assigned_line_id, assigned_station_id)
				VALUES ($1,$2,$3::date,clock_timestamp(),'PRESENT',$4,'')
				ON CONFLICT (tenant_id, worker_id, shift_date) DO UPDATE SET status='PRESENT', assigned_line_id=EXCLUDED.assigned_line_id`,
				tenant, wID, shiftDate, nonEmptyOr(strings.TrimSpace(req.Worker.LineID), "LINE-01"))
		}
		updated = 1

	default:
		for _, e := range req.Entries {
			wID := strings.TrimSpace(e.WorkerID)
			st := strings.ToUpper(strings.TrimSpace(e.Status))
			if wID == "" {
				continue
			}
			switch st {
			case "PRESENT", "LATE", "ABSENT", "ON_LEAVE":
			default:
				continue
			}
			var clockIn any
			if st == "PRESENT" || st == "LATE" {
				clockIn = time.Now().UTC()
			}
			_, err := tx.ExecContext(ctx, `
				INSERT INTO public.attendance_register (tenant_id, worker_id, shift_date, clock_in_time, status, assigned_line_id, assigned_station_id)
				VALUES ($1,$2,$3::date,$4,$5,$6,$7)
				ON CONFLICT (tenant_id, worker_id, shift_date)
				DO UPDATE SET status=EXCLUDED.status, clock_in_time=COALESCE(EXCLUDED.clock_in_time, public.attendance_register.clock_in_time),
				              assigned_line_id=EXCLUDED.assigned_line_id, assigned_station_id=EXCLUDED.assigned_station_id`,
				tenant, wID, shiftDate, clockIn, st, strings.TrimSpace(e.AssignedLineID), strings.TrimSpace(e.AssignedStationID))
			if err != nil {
				http.Error(w, "Failed to record attendance: "+err.Error(), http.StatusInternalServerError)
				return
			}
			updated++
		}
	}

	workers, counts, _ := loadAttendanceSnapshotV64(ctx, tx, tenant, shiftDate)
	// If absenteeism is detected, refresh real-time plan tweak recommendations automatically
	if counts["absent"] > 0 || counts["late"] > 0 {
		_, _ = generatePlanTweaksForTenantV64(ctx, tx, tenant)
	}
	if err := tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusOK, map[string]any{
		"shift_date": shiftDate,
		"updated":    updated,
		"counts":     counts,
		"workers":    workers,
	})
}

// Block C: GET/POST /api/v1/floor/machines/status
func (s *EdgeServer) handleFloorMachinesStatusV64(w http.ResponseWriter, r *http.Request) {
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
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	if r.Method == http.MethodGet {
		data, err := buildMachineHealthSnapshotV64(ctx, tx, tenant)
		if err != nil {
			http.Error(w, "Failed to load machine roster: "+err.Error(), http.StatusInternalServerError)
			return
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, data)
		return
	}

	var req struct {
		Action           string `json:"action"` // set_status | add_machine
		MachineID        string `json:"machine_id"`
		NewStatus        string `json:"new_status"`
		FaultCategory    string `json:"fault_category"`
		Severity         string `json:"severity"`
		EstRepairMinutes int    `json:"est_repair_minutes"`
		Notes            string `json:"notes"`
		// For add_machine
		LineID           string `json:"line_id"`
		StationID        string `json:"station_id"`
		Name             string `json:"name"`
		CanonicalClass   string `json:"canonical_class"`
		RatedCapacityUPH int    `json:"rated_capacity_uph"`
	}
	if !candidateJSONBody(w, r, 32768, &req) {
		return
	}
	actor := resolveOperatorID(r, "supervisor")
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action == "add_machine" {
		mID := strings.ToUpper(strings.TrimSpace(req.MachineID))
		if mID == "" {
			mID = fmt.Sprintf("MC-%d", time.Now().Unix()%100000)
		}
		cls := strings.ToUpper(strings.TrimSpace(req.CanonicalClass))
		if cls == "" {
			cls = "SINGLE_NEEDLE_LOCKSTITCH"
		}
		uph := req.RatedCapacityUPH
		if uph <= 0 {
			uph = 100
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO public.machine_roster (id, tenant_id, line_id, station_id, name, canonical_class, rated_capacity_uph, status, updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,'ACTIVE',clock_timestamp())
			ON CONFLICT (id) DO UPDATE SET line_id=EXCLUDED.line_id, station_id=EXCLUDED.station_id,
			  name=EXCLUDED.name, canonical_class=EXCLUDED.canonical_class, status='ACTIVE', updated_at=clock_timestamp()`,
			mID, tenant, nonEmptyOr(strings.TrimSpace(req.LineID), "LINE-01"),
			nonEmptyOr(strings.TrimSpace(req.StationID), "ST-01"),
			nonEmptyOr(strings.TrimSpace(req.Name), cls+" "+mID), cls, uph)
		if err != nil {
			http.Error(w, "Failed to add machine: "+err.Error(), http.StatusInternalServerError)
			return
		}
		snap, _ := buildMachineHealthSnapshotV64(ctx, tx, tenant)
		if err := tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusServiceUnavailable)
			return
		}
		docJSON(w, http.StatusCreated, snap)
		return
	}

	mID := strings.TrimSpace(req.MachineID)
	newStatus := strings.ToUpper(strings.TrimSpace(req.NewStatus))
	if mID == "" {
		http.Error(w, "machine_id required", http.StatusBadRequest)
		return
	}
	switch newStatus {
	case "ACTIVE", "IDLE", "BREAKDOWN", "MAINTENANCE":
	default:
		http.Error(w, "new_status must be ACTIVE, IDLE, BREAKDOWN, or MAINTENANCE", http.StatusBadRequest)
		return
	}
	severity := strings.ToUpper(strings.TrimSpace(req.Severity))
	switch severity {
	case "CRITICAL", "HIGH", "MEDIUM", "LOW":
	default:
		if newStatus == "BREAKDOWN" {
			severity = "HIGH"
		} else {
			severity = "MEDIUM"
		}
	}
	faultCat := strings.ToUpper(strings.TrimSpace(req.FaultCategory))
	if faultCat == "" {
		if newStatus == "ACTIVE" {
			faultCat = "REPAIRED"
		} else {
			faultCat = "OTHER"
		}
	}

	var prevStatus, mName, canonicalClass, lineID, stationID string
	err = tx.QueryRowContext(ctx, `
		SELECT status, name, canonical_class, line_id, station_id
		FROM public.machine_roster
		WHERE tenant_id=$1 AND id=$2`, tenant, mID,
	).Scan(&prevStatus, &mName, &canonicalClass, &lineID, &stationID)
	if err == sql.ErrNoRows {
		http.Error(w, "Machine not found in machine_roster", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "Failed to load machine: "+err.Error(), http.StatusInternalServerError)
		return
	}

	_, err = tx.ExecContext(ctx, `
		UPDATE public.machine_roster
		SET status=$3, updated_at=clock_timestamp()
		WHERE tenant_id=$1 AND id=$2`, tenant, mID, newStatus)
	if err != nil {
		http.Error(w, "Failed to update machine status: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Find active OBs locked to this machine class (exact or mapped IE alias)
	affectedPOs := []string{}
	poSeen := map[string]bool{}
	lRows, err := tx.QueryContext(ctx, `
		SELECT DISTINCT po_number, style_code, resource_key
		FROM public.ob_resource_locks_v62
		WHERE tenant_id=$1 AND resource_type='MACHINE' AND status='ACTIVE'`, tenant)
	if err == nil {
		for lRows.Next() {
			var po, st, rk string
			if lRows.Scan(&po, &st, &rk) == nil {
				if machineClassMatchesV64(rk, canonicalClass) {
					lbl := nonEmptyOr(po, st)
					if lbl != "" && !poSeen[lbl] {
						poSeen[lbl] = true
						affectedPOs = append(affectedPOs, lbl)
					}
				}
			}
		}
		lRows.Close()
	}
	affBytes, _ := json.Marshal(affectedPOs)

	var evtID string
	_ = tx.QueryRowContext(ctx, `
		INSERT INTO public.machine_status_events_v64 (
			tenant_id, machine_id, machine_name, canonical_class, line_id, station_id,
			prev_status, new_status, fault_category, severity, est_repair_minutes,
			affected_po_numbers, notes, reported_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12::jsonb,$13,$14)
		RETURNING id::text`,
		tenant, mID, mName, canonicalClass, lineID, stationID,
		prevStatus, newStatus, faultCat, severity, maxInt(0, req.EstRepairMinutes),
		string(affBytes), strings.TrimSpace(req.Notes), actor,
	).Scan(&evtID)

	appendInventoryLedgerEventV62(
		ctx, tx, tenant, "MACHINE_"+newStatus, canonicalClass, mID, "", "", strings.Join(affectedPOs, ","),
		0, "MC", "FACTORY_OWNED", "MANUAL_COUNT", "", actor,
		fmt.Sprintf("Machine %s (%s on %s) transitioned %s → %s [%s]: %s", mID, mName, lineID, prevStatus, newStatus, faultCat, strings.TrimSpace(req.Notes)),
		map[string]any{"machine_id": mID, "line_id": lineID, "canonical_class": canonicalClass, "est_repair_minutes": req.EstRepairMinutes, "affected_pos": affectedPOs},
	)

	// Automatically generate real-time Plan-Tweak recovery recommendations on Breakdown/Maintenance
	generatedTweaks := 0
	if newStatus == "BREAKDOWN" || newStatus == "MAINTENANCE" {
		generatedTweaks, _ = generatePlanTweaksForTenantV64(ctx, tx, tenant)
	}

	snap, _ := buildMachineHealthSnapshotV64(ctx, tx, tenant)
	if err := tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	snap["event_id"] = evtID
	snap["affected_pos"] = affectedPOs
	snap["generated_tweaks"] = generatedTweaks
	docJSON(w, http.StatusOK, snap)
}

func buildMachineHealthSnapshotV64(ctx context.Context, tx *sql.Tx, tenant string) (map[string]any, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id, line_id, station_id, name, canonical_class, rated_capacity_uph, status, updated_at
		FROM public.machine_roster
		WHERE tenant_id=$1
		ORDER BY (CASE WHEN status='BREAKDOWN' THEN 0 WHEN status='MAINTENANCE' THEN 1 ELSE 2 END), line_id, station_id, id`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	machines := []map[string]any{}
	counts := map[string]int{"total": 0, "active": 0, "idle": 0, "breakdown": 0, "maintenance": 0}
	for rows.Next() {
		var id, lineID, stID, name, cls, status string
		var uph int
		var upd time.Time
		if rows.Scan(&id, &lineID, &stID, &name, &cls, &uph, &status, &upd) != nil {
			continue
		}
		counts["total"]++
		switch strings.ToUpper(status) {
		case "ACTIVE":
			counts["active"]++
		case "IDLE":
			counts["idle"]++
		case "BREAKDOWN":
			counts["breakdown"]++
		case "MAINTENANCE":
			counts["maintenance"]++
		}
		machines = append(machines, map[string]any{
			"id":                 id,
			"line_id":            lineID,
			"station_id":         stID,
			"name":               name,
			"canonical_class":    cls,
			"rated_capacity_uph": uph,
			"status":             status,
			"updated_at":         upd.UTC().Format(time.RFC3339),
		})
	}

	events := []map[string]any{}
	eRows, err := tx.QueryContext(ctx, `
		SELECT id::text, machine_id, machine_name, canonical_class, line_id, prev_status, new_status,
		       fault_category, severity, est_repair_minutes, affected_po_numbers, notes, reported_by, created_at
		FROM public.machine_status_events_v64
		WHERE tenant_id=$1
		ORDER BY created_at DESC LIMIT 25`, tenant)
	if err == nil {
		for eRows.Next() {
			var id, mID, mName, cls, lineID, prevS, newS, fault, sev, notes, rep string
			var est int
			var aff []byte
			var created time.Time
			if eRows.Scan(&id, &mID, &mName, &cls, &lineID, &prevS, &newS, &fault, &sev, &est, &aff, &notes, &rep, &created) == nil {
				var affArr []string
				_ = json.Unmarshal(aff, &affArr)
				events = append(events, map[string]any{
					"id":                 id,
					"machine_id":         mID,
					"machine_name":       mName,
					"canonical_class":    cls,
					"line_id":            lineID,
					"prev_status":        prevS,
					"new_status":         newS,
					"fault_category":     fault,
					"severity":           sev,
					"est_repair_minutes": est,
					"affected_pos":       affArr,
					"notes":              notes,
					"reported_by":        rep,
					"created_at":         created.UTC().Format(time.RFC3339),
				})
			}
		}
		eRows.Close()
	}

	return map[string]any{
		"counts":   counts,
		"machines": machines,
		"events":   events,
	}, nil
}

func machineClassMatchesV64(obMachineType, rosterCanonical string) bool {
	a := strings.ToUpper(strings.TrimSpace(obMachineType))
	b := strings.ToUpper(strings.TrimSpace(rosterCanonical))
	if a == "" || b == "" {
		return false
	}
	if a == b || strings.Contains(b, a) || strings.Contains(a, b) {
		return true
	}
	mapped := strings.ToUpper(canonicalizeOBMachineToRosterClassV64(a))
	return mapped == b || strings.Contains(b, mapped) || strings.Contains(mapped, b)
}

func canonicalizeOBMachineToRosterClassV64(obMachineType string) string {
	u := strings.ToUpper(strings.TrimSpace(obMachineType))
	switch {
	case u == "SNLS" || u == "SNCS" || u == "SNEC" || strings.Contains(u, "SINGLE_NEEDLE"):
		return "SINGLE_NEEDLE_LOCKSTITCH"
	case u == "DNLS" || u == "DNCS" || strings.Contains(u, "DOUBLE_NEEDLE"):
		return "DOUBLE_NEEDLE_LOCKSTITCH"
	case strings.Contains(u, "5T O/L") || strings.Contains(u, "5-THREAD"):
		return "OVERLOCK_5_THREAD"
	case strings.Contains(u, "4T O/L") || strings.Contains(u, "4-THREAD"):
		return "OVERLOCK_4_THREAD"
	case strings.Contains(u, "3T O/L") || strings.Contains(u, "3-THREAD"):
		return "OVERLOCK_3_THREAD"
	case strings.Contains(u, "F/L") || strings.Contains(u, "FLATLOCK"):
		return "FLATLOCK"
	case strings.Contains(u, "BARTACK"):
		return "BARTACK"
	case strings.Contains(u, "APW") || strings.Contains(u, "WELT"):
		return "AUTO_POCKET_WELT"
	case strings.Contains(u, "BUTTON HOLE") || strings.Contains(u, "KEY HOLE"):
		return "BUTTONHOLE"
	case strings.Contains(u, "BUTTON STITCH"):
		return "BUTTON_SEW"
	case strings.Contains(u, "BLIND STITCH"):
		return "BLIND_STITCH"
	case strings.Contains(u, "KANSAI"):
		return "WAISTBAND_KANSAI"
	case strings.Contains(u, "FUSING"):
		return "FUSING_PRESS"
	case u == "HELPER" || u == "I-TABLE" || u == "CHECKER" || u == "MANUAL":
		return "MANUAL"
	default:
		return u
	}
}

// Block B: GET/POST /api/v1/floor/daily-plan
func (s *EdgeServer) handleFloorDailyPlanV64(w http.ResponseWriter, r *http.Request) {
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
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	if r.Method == http.MethodGet {
		shiftDate := normalizeShiftDateV64(r.URL.Query().Get("shift_date"))
		// Return available OBs + saved shift plans for date
		obs := []map[string]any{}
		obRows, err := tx.QueryContext(ctx, `
			SELECT DISTINCT ON (style_code, po_number)
			       id::text, style_code, po_number, version_no, status, buyer, shift_minutes, target_efficiency_pct, planned_target_per_day
			FROM public.operation_bulletins_v59
			WHERE tenant_id=$1
			ORDER BY style_code, po_number, version_no DESC`, tenant)
		if err == nil {
			for obRows.Next() {
				var id, style, po, status, buyer string
				var ver, shiftMin, plannedTarget int
				var eff float64
				if obRows.Scan(&id, &style, &po, &ver, &status, &buyer, &shiftMin, &eff, &plannedTarget) == nil {
					obs = append(obs, map[string]any{
						"id": id, "style_code": style, "po_number": po, "version_no": ver,
						"status": status, "buyer": buyer, "shift_minutes": shiftMin,
						"target_efficiency_pct": eff, "planned_target_per_day": plannedTarget,
					})
				}
			}
			obRows.Close()
		}

		plans := []dailyShiftPlanDocV64{}
		pRows, err := tx.QueryContext(ctx, `
			SELECT id::text, shift_date::text, line_id, po_number, style_code, ob_id, ob_version,
			       shift_minutes, planned_efficiency_pct, present_count, late_count, absent_count, floater_count,
			       active_machines_count, down_machines_count, ie_line_target_day, situational_line_target_day,
			       situational_line_target_hour, bottleneck_op_code, bottleneck_sam,
			       hourly_targets_json, station_worker_targets_json, status, reason_code, notes, updated_at
			FROM public.daily_shift_plans_v64
			WHERE tenant_id=$1
			ORDER BY shift_date DESC, updated_at DESC LIMIT 20`, tenant)
		if err == nil {
			for pRows.Next() {
				var p dailyShiftPlanDocV64
				var hBytes, sBytes []byte
				var upd time.Time
				if pRows.Scan(
					&p.ID, &p.ShiftDate, &p.LineID, &p.PONumber, &p.StyleCode, &p.OBID, &p.OBVersion,
					&p.ShiftMinutes, &p.PlannedEfficiencyPct, &p.PresentCount, &p.LateCount, &p.AbsentCount, &p.FloaterCount,
					&p.ActiveMachinesCount, &p.DownMachinesCount, &p.IELineTargetDay, &p.SituationalLineTargetDay,
					&p.SituationalLineTargetHr, &p.BottleneckOpCode, &p.BottleneckSAM,
					&hBytes, &sBytes, &p.Status, &p.ReasonCode, &p.Notes, &upd,
				) == nil {
					_ = json.Unmarshal(hBytes, &p.HourlyTargets)
					_ = json.Unmarshal(sBytes, &p.StationWorkerTargets)
					if p.IELineTargetDay > 0 {
						p.AttainmentVsIEPct = math.Round((float64(p.SituationalLineTargetDay)/float64(p.IELineTargetDay))*1000) / 10
					}
					p.UpdatedAt = upd.UTC().Format(time.RFC3339)
					plans = append(plans, p)
				}
			}
			pRows.Close()
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{
			"shift_date": shiftDate,
			"bulletins":  obs,
			"plans":      plans,
		})
		return
	}

	var req struct {
		ShiftDate           string  `json:"shift_date"`
		LineID              string  `json:"line_id"`
		OBID                string  `json:"ob_id"`
		StyleCode           string  `json:"style_code"`
		PONumber            string  `json:"po_number"`
		ShiftMinutes           int     `json:"shift_minutes"`
		TargetEfficiencyPct    float64 `json:"target_efficiency_pct"`
		ManagerTargetDay       int     `json:"manager_target_day"`
		Deploy                 bool    `json:"deploy"`
		Notes                  string  `json:"notes"`
	}
	if !candidateJSONBody(w, r, 32768, &req) {
		return
	}
	shiftDate := normalizeShiftDateV64(req.ShiftDate)
	lineID := strings.ToUpper(strings.TrimSpace(req.LineID))
	if lineID == "" {
		lineID = "LINE-01"
	}
	actor := resolveOperatorID(r, "supervisor")

	// 1. Load target OB
	var obID, styleCode, poNumber string
	var obVer, obShiftMin, obPlannedTarget int
	var obEff float64
	var opsBytes, sumBytes []byte
	if cutDraftUUID.MatchString(strings.TrimSpace(req.OBID)) {
		err = tx.QueryRowContext(ctx, `
			SELECT id::text, style_code, po_number, version_no, shift_minutes, target_efficiency_pct,
			       planned_target_per_day, operations, summary
			FROM public.operation_bulletins_v59
			WHERE tenant_id=$1 AND id=$2::uuid`, tenant, strings.TrimSpace(req.OBID),
		).Scan(&obID, &styleCode, &poNumber, &obVer, &obShiftMin, &obEff, &obPlannedTarget, &opsBytes, &sumBytes)
	} else {
		err = tx.QueryRowContext(ctx, `
			SELECT id::text, style_code, po_number, version_no, shift_minutes, target_efficiency_pct,
			       planned_target_per_day, operations, summary
			FROM public.operation_bulletins_v59
			WHERE tenant_id=$1
			  AND ($2 = '' OR UPPER(style_code)=UPPER($2))
			  AND ($3 = '' OR UPPER(po_number)=UPPER($3))
			ORDER BY updated_at DESC, version_no DESC LIMIT 1`,
			tenant, strings.TrimSpace(req.StyleCode), strings.TrimSpace(req.PONumber),
		).Scan(&obID, &styleCode, &poNumber, &obVer, &obShiftMin, &obEff, &obPlannedTarget, &opsBytes, &sumBytes)
	}
	if err == sql.ErrNoRows {
		http.Error(w, "No Operation Bulletin found. Save an OB in Module 02 / Operation Bulletin first.", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "Failed to load Operation Bulletin: "+err.Error(), http.StatusInternalServerError)
		return
	}
	var ops []operationBulletinOp
	var obSummary operationBulletinSummary
	_ = json.Unmarshal(opsBytes, &ops)
	_ = json.Unmarshal(sumBytes, &obSummary)

	shiftMin := req.ShiftMinutes
	if shiftMin <= 0 {
		shiftMin = obShiftMin
	}
	if shiftMin <= 0 {
		shiftMin = 480
	}
	effPct := req.TargetEfficiencyPct
	if effPct <= 0 {
		effPct = obEff
	}
	if effPct <= 0 {
		effPct = 70.0
	}

	// 2. Load today's attendance & live machines
	workers, attCounts, err := loadAttendanceSnapshotV64(ctx, tx, tenant, shiftDate)
	if err != nil {
		http.Error(w, "Failed to load attendance: "+err.Error(), http.StatusInternalServerError)
		return
	}
	plan, err := computeFiveLevelDailyPlanV64(ctx, tx, tenant, shiftDate, lineID, obID, styleCode, poNumber, obVer, shiftMin, effPct, obPlannedTarget, obSummary, ops, workers, attCounts)
	if err != nil {
		http.Error(w, "Failed to compute daily plan: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if req.ManagerTargetDay > 0 {
		// Manager explicitly overrode today's daily line target — honor it and re-normalize hourly slots to match!
		plan.SituationalLineTargetDay = req.ManagerTargetDay
		shiftHrs := float64(plan.ShiftMinutes) / 60.0
		if shiftHrs <= 0 {
			shiftHrs = 8.0
		}
		plan.SituationalLineTargetHr = math.Round((float64(req.ManagerTargetDay)/shiftHrs)*10) / 10
		if plan.IELineTargetDay > 0 {
			plan.AttainmentVsIEPct = math.Round((float64(req.ManagerTargetDay)/float64(plan.IELineTargetDay))*1000) / 10
		}
		cum := 0
		for i := range plan.HourlyTargets {
			if i == len(plan.HourlyTargets)-1 {
				plan.HourlyTargets[i].TargetPcs = maxInt(0, req.ManagerTargetDay-cum)
			} else {
				plan.HourlyTargets[i].TargetPcs = int(math.Round(float64(req.ManagerTargetDay) * (plan.HourlyTargets[i].WeightPct / 100.0)))
			}
			cum += plan.HourlyTargets[i].TargetPcs
			plan.HourlyTargets[i].CumulativePcs = cum
		}
	}
	if strings.TrimSpace(req.Notes) != "" {
		plan.Notes = strings.TrimSpace(req.Notes)
	}
	if req.Deploy {
		plan.Status = "DEPLOYED"
	} else {
		plan.Status = "DRAFT"
	}

	hBytes, _ := json.Marshal(plan.HourlyTargets)
	sBytes, _ := json.Marshal(plan.StationWorkerTargets)
	err = tx.QueryRowContext(ctx, `
		INSERT INTO public.daily_shift_plans_v64 (
			tenant_id, shift_date, line_id, po_number, style_code, ob_id, ob_version,
			shift_minutes, planned_efficiency_pct, present_count, late_count, absent_count, floater_count,
			active_machines_count, down_machines_count, ie_line_target_day, situational_line_target_day,
			situational_line_target_hour, bottleneck_op_code, bottleneck_sam,
			hourly_targets_json, station_worker_targets_json, status, reason_code, notes, created_by, updated_at
		) VALUES ($1,$2::date,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21::jsonb,$22::jsonb,$23,$24,$25,$26,clock_timestamp())
		ON CONFLICT (tenant_id, shift_date, line_id, po_number, style_code)
		DO UPDATE SET
			ob_id=EXCLUDED.ob_id, ob_version=EXCLUDED.ob_version, shift_minutes=EXCLUDED.shift_minutes,
			planned_efficiency_pct=EXCLUDED.planned_efficiency_pct, present_count=EXCLUDED.present_count,
			late_count=EXCLUDED.late_count, absent_count=EXCLUDED.absent_count, floater_count=EXCLUDED.floater_count,
			active_machines_count=EXCLUDED.active_machines_count, down_machines_count=EXCLUDED.down_machines_count,
			ie_line_target_day=EXCLUDED.ie_line_target_day, situational_line_target_day=EXCLUDED.situational_line_target_day,
			situational_line_target_hour=EXCLUDED.situational_line_target_hour, bottleneck_op_code=EXCLUDED.bottleneck_op_code,
			bottleneck_sam=EXCLUDED.bottleneck_sam, hourly_targets_json=EXCLUDED.hourly_targets_json,
			station_worker_targets_json=EXCLUDED.station_worker_targets_json, status=EXCLUDED.status,
			reason_code=EXCLUDED.reason_code, notes=EXCLUDED.notes, created_by=EXCLUDED.created_by, updated_at=clock_timestamp()
		RETURNING id::text`,
		tenant, shiftDate, lineID, poNumber, styleCode, obID, obVer,
		plan.ShiftMinutes, plan.PlannedEfficiencyPct, plan.PresentCount, plan.LateCount, plan.AbsentCount, plan.FloaterCount,
		plan.ActiveMachinesCount, plan.DownMachinesCount, plan.IELineTargetDay, plan.SituationalLineTargetDay,
		plan.SituationalLineTargetHr, plan.BottleneckOpCode, plan.BottleneckSAM,
		string(hBytes), string(sBytes), plan.Status, plan.ReasonCode, plan.Notes, actor,
	).Scan(&plan.ID)
	if err != nil {
		http.Error(w, "Failed to save daily shift plan: "+err.Error(), http.StatusInternalServerError)
		return
	}

	deployedFloorRows := 0
	if req.Deploy {
		// 1. Push Line/Day into 3-Layer DPP (CEO Command Tower) inside a savepoint
		entryKey := fmt.Sprintf("%s|%s|%s|SEWING", shiftDate, lineID, nonEmptyOr(poNumber, styleCode))
		if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_dpp_v64`); spErr == nil {
			if _, dppErr := tx.ExecContext(ctx, `
				INSERT INTO public.dpp_three_layer_v56 (
					tenant_id, entry_key, plan_date, line_id, po_id, stage,
					ie_default, fh_adjusted, actual_qty, reason_code, note, mid_day_override, updated_at
				) VALUES ($1,$2,$3::date,$4,$5,'SEWING',$6,$7,0,$8,$9,false,clock_timestamp())
				ON CONFLICT (tenant_id, entry_key)
				DO UPDATE SET ie_default=EXCLUDED.ie_default, fh_adjusted=EXCLUDED.fh_adjusted,
				              reason_code=EXCLUDED.reason_code, note=EXCLUDED.note, updated_at=clock_timestamp()`,
				tenant, entryKey, shiftDate, lineID, nonEmptyOr(poNumber, styleCode),
				maxInt(1, plan.IELineTargetDay), maxInt(0, plan.SituationalLineTargetDay),
				plan.ReasonCode, nonEmptyOr(plan.Notes, fmt.Sprintf("Morning Roll-Call (%d present, %d absent, %d MC down) · Bottleneck %s", plan.PresentCount+plan.LateCount, plan.AbsentCount, plan.DownMachinesCount, plan.BottleneckOpCode))); dppErr != nil {
				_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_dpp_v64`)
			}
			_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_dpp_v64`)
		}

		// 2. Push per-operation/machine/worker targets into ob_assignments_v52 for Operator Stations & RFID tracking
		if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_ob_assign_v64`); spErr == nil {
			var nextPlanVer int
			_ = tx.QueryRowContext(ctx, `
				SELECT COALESCE(MAX(plan_version), 0) + 1
				FROM public.ob_assignments_v52
				WHERE tenant_id=$1 AND po_id=$2`, tenant, nonEmptyOr(poNumber, styleCode),
			).Scan(&nextPlanVer)
			if nextPlanVer < 1 {
				nextPlanVer = 1
			}
			_, _ = tx.ExecContext(ctx, `
				UPDATE public.ob_assignments_v52
				SET status='SUPERSEDED'
				WHERE tenant_id=$1 AND po_id=$2 AND status='ASSIGNED'`,
				tenant, nonEmptyOr(poNumber, styleCode))

			for idx, st := range plan.StationWorkerTargets {
				if st.SAM <= 0 || st.WorkerTargetDay <= 0 {
					continue
				}
				_, _ = tx.ExecContext(ctx, `SAVEPOINT sp_ob_row_v64`)
				_, insErr := tx.ExecContext(ctx, `
					INSERT INTO public.ob_assignments_v52 (
						tenant_id, unit_id, po_id, ob_id, ob_version, plan_version,
						operation_id, operation_seq, sam, target_qty, completed_qty,
						operator_id, operator_name, machine_id, machine_no, machine_name,
						block_from, block_to, status, changed_by, changer_role, change_reason
					) VALUES ($1,'UNIT-01',$2,$3,$4,$5,$6,$7,$8,$9,0,$10,$11,$12,$13,$14,$15::date,$15::date,'ASSIGNED',$16,'SUPERVISOR',$17)`,
					tenant, nonEmptyOr(poNumber, styleCode), obID, obVer, nextPlanVer,
					nonEmptyOr(st.OperationCode, fmt.Sprintf("OP-%02d", idx+1)), (idx+1)*10,
					st.SAM, maxInt(1, st.WorkerTargetDay),
					nonEmptyOr(st.OperatorID, "UNASSIGNED"), nonEmptyOr(st.OperatorName, "Pool Operator"),
					nonEmptyOr(st.MachineID, "MC-POOL"), nonEmptyOr(st.MachineID, "MC-POOL"), st.MachineType,
					shiftDate, actor, fmt.Sprintf("Morning shift deploy (%s · %d pcs/hr)", plan.ReasonCode, st.WorkerTargetHr))
				if insErr == nil {
					deployedFloorRows++
				} else {
					_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_ob_row_v64`)
				}
				_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_ob_row_v64`)
			}
			_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_ob_assign_v64`)
		}

		appendInventoryLedgerEventV62(
			ctx, tx, tenant, "DAILY_SHIFT_DEPLOY", styleCode, lineID, obID, styleCode, poNumber,
			float64(plan.SituationalLineTargetDay), "PCS", "FACTORY_OWNED", "MANUAL_COUNT", "", actor,
			fmt.Sprintf("Deployed 5-level morning targets on %s (%s): Line %d/day (%.1f/hr) vs IE %d/day · %d stations updated.",
				lineID, shiftDate, plan.SituationalLineTargetDay, plan.SituationalLineTargetHr, plan.IELineTargetDay, deployedFloorRows),
			map[string]any{"line_id": lineID, "shift_date": shiftDate, "ie_target": plan.IELineTargetDay, "situational_target": plan.SituationalLineTargetDay, "bottleneck": plan.BottleneckOpCode},
		)
	}

	// Auto-generate recommendations if attainment dropped below 92% or machines are down
	tweaksGenerated := 0
	if plan.AttainmentVsIEPct < 92.0 || plan.DownMachinesCount > 0 || plan.AbsentCount > 0 {
		tweaksGenerated, _ = generatePlanTweaksForTenantV64(ctx, tx, tenant)
	}

	if err := tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusOK, map[string]any{
		"plan":                plan,
		"deployed_floor_rows": deployedFloorRows,
		"tweaks_generated":    tweaksGenerated,
	})
}

func computeFiveLevelDailyPlanV64(
	ctx context.Context,
	tx *sql.Tx,
	tenant, shiftDate, lineID, obID, styleCode, poNumber string,
	obVer, shiftMin int,
	effPct float64,
	obPlannedTarget int,
	obSummary operationBulletinSummary,
	ops []operationBulletinOp,
	workers []attendanceWorkerRowV64,
	attCounts map[string]int,
) (dailyShiftPlanDocV64, error) {
	// Load live machines grouped by canonical class
	type rosterMc struct {
		ID     string
		Name   string
		LineID string
		Class  string
		Status string
		UPH    int
	}
	activeByClass := map[string][]rosterMc{}
	downCount := 0
	activeCount := 0
	if tx != nil {
		mRows, err := tx.QueryContext(ctx, `
			SELECT id, name, line_id, canonical_class, status, rated_capacity_uph
			FROM public.machine_roster
			WHERE tenant_id=$1
			ORDER BY (CASE WHEN UPPER(line_id)=UPPER($2) THEN 0 ELSE 1 END), id`, tenant, lineID)
		if err == nil {
			for mRows.Next() {
				var mc rosterMc
				if mRows.Scan(&mc.ID, &mc.Name, &mc.LineID, &mc.Class, &mc.Status, &mc.UPH) == nil {
					st := strings.ToUpper(mc.Status)
					if st == "BREAKDOWN" || st == "MAINTENANCE" {
						downCount++
					} else {
						activeCount++
						k := strings.ToUpper(strings.TrimSpace(mc.Class))
						activeByClass[k] = append(activeByClass[k], mc)
					}
				}
			}
			mRows.Close()
		}
	}

	// Build available worker pool (PRESENT + LATE; if zero attendance marked yet, fall back to full roster as provisional)
	available := []attendanceWorkerRowV64{}
	unmarkedFallback := (attCounts["present"]+attCounts["late"] == 0) && len(workers) > 0
	for _, w := range workers {
		st := strings.ToUpper(w.Status)
		if st == "PRESENT" || st == "LATE" || (unmarkedFallback && st == "UNMARKED") {
			available = append(available, w)
		}
	}
	// Prioritize workers already assigned to this line, then higher skill grade
	sort.SliceStable(available, func(i, j int) bool {
		li := strings.EqualFold(available[i].AssignedLineID, lineID)
		lj := strings.EqualFold(available[j].AssignedLineID, lineID)
		if li != lj {
			return li
		}
		return available[i].SkillGrade < available[j].SkillGrade
	})

	ieTarget := obSummary.AchievableTarget
	if ieTarget <= 0 {
		ieTarget = obSummary.PeakTarget
	}
	if ieTarget <= 0 {
		ieTarget = obPlannedTarget
	}
	if ieTarget <= 0 {
		ieTarget = 600
	}

	effFactor := effPct / 100.0
	shiftHours := float64(shiftMin) / 60.0
	if shiftHours <= 0 {
		shiftHours = 8.0
	}

	// Assign workers & machines to each OB operation
	workerLoadMin := map[string]float64{}
	usedMachineIdx := map[string]int{}
	stations := make([]stationWorkerTargetV64, 0, len(ops))

	maxEffectiveCycle := 0.0
	bottleneckOp := ""
	bottleneckSAM := 0.0
	hasMachineDown := false
	hasStaffShortage := false

	for idx, op := range ops {
		sam := op.SAM
		if sam <= 0 {
			continue
		}
		plannedWS := op.NoOfWS
		if plannedWS <= 0 {
			plannedWS = op.NoOfOperators
		}
		if plannedWS <= 0 {
			plannedWS = 1
		}
		reqSeats := int(math.Ceil(plannedWS))
		if reqSeats < 1 {
			reqSeats = 1
		}
		cls := canonicalizeOBMachineToRosterClassV64(op.MachineType)
		isManual := cls == "MANUAL"

		// Assign machine(s)
		assignedMcID := "MANUAL-TABLE"
		mcStatus := "ACTIVE"
		activeClassPool := activeByClass[cls]
		if !isManual {
			if len(activeClassPool) > 0 {
				cursor := usedMachineIdx[cls]
				mc := activeClassPool[cursor%len(activeClassPool)]
				usedMachineIdx[cls] = cursor + 1
				assignedMcID = mc.ID
				mcStatus = mc.Status
			} else if activeCount > 0 || downCount > 0 {
				assignedMcID = "NO-ACTIVE-" + op.MachineType
				mcStatus = "BREAKDOWN"
				hasMachineDown = true
			} else {
				assignedMcID = fmt.Sprintf("%s-%02d", nonEmptyOr(op.MachineType, "MC"), idx+1)
				mcStatus = "ACTIVE"
			}
		}

		// Pick best available operator(s) matching skill grade & lowest current clubbed load
		chosenIdx := -1
		bestScore := -1e9
		for wi, w := range available {
			score := 0.0
			wg := normalizeSkillGradeV64(w.SkillGrade)
			og := normalizeSkillGradeV64(op.SkillGrade)
			if wg == og {
				score += 40
			} else if wg == "A" {
				score += 30
			} else if wg == "B" && og == "C" {
				score += 20
			}
			if machineClassMatchesV64(op.MachineType, w.PrimarySkill) {
				score += 50
			} else if machineClassMatchesV64(op.MachineType, w.SecondarySkill) {
				score += 25
			}
			// Strongly prefer workers who haven't been assigned yet (avoid clubbing unless needed)
			load := workerLoadMin[w.WorkerID]
			if load == 0 {
				score += 100
			} else {
				score -= load * 12
			}
			if strings.EqualFold(w.Status, "LATE") {
				score -= 10
			}
			if score > bestScore {
				bestScore = score
				chosenIdx = wi
			}
		}

		opID := nonEmptyOr(op.OperationID, fmt.Sprintf("OP-%02d", idx+1))
		st := stationWorkerTargetV64{
			SlNo:           idx + 1,
			Section:        nonEmptyOr(op.Section, "Assembly"),
			OperationCode:  opID,
			OperationDesc:  op.Description,
			MachineType:    nonEmptyOr(op.MachineType, "SNLS"),
			CanonicalClass: cls,
			MachineID:      assignedMcID,
			MachineStatus:  mcStatus,
			SAM:            sam,
			PlannedWS:      plannedWS,
		}

		profFactor := 1.0
		availShiftMin := float64(shiftMin)
		effectiveSeats := float64(reqSeats)

		if chosenIdx >= 0 {
			w := available[chosenIdx]
			alreadyLoaded := workerLoadMin[w.WorkerID] > 0
			st.OperatorID = w.WorkerID
			st.OperatorName = w.Name
			st.SkillGrade = w.SkillGrade
			st.AttendanceStatus = w.Status
			st.AssignedWorkers = 1
			histEff := w.HistoricalEffPct
			if histEff <= 0 {
				histEff = 100.0
			}
			profFactor = histEff / 100.0
			if alreadyLoaded {
				st.IsClubbed = true
				hasStaffShortage = true
				effectiveSeats = math.Min(effectiveSeats, 0.55)
				st.AlertNote = "Operator covering 2 stations today due to morning absence"
				st.SuggestedFix = "Pull a spare operator from another line or shift prep work to a helper."
			} else if reqSeats > 1 && len(available) < len(ops)+reqSeats-1 {
				effectiveSeats = math.Max(1.0, float64(reqSeats)*float64(len(available))/math.Max(1, float64(len(ops))))
				if effectiveSeats < float64(reqSeats)-0.15 {
					hasStaffShortage = true
					st.AlertNote = fmt.Sprintf("Short-staffed multi-machine step (%.1f vs %.1f planned seats)", effectiveSeats, plannedWS)
					st.SuggestedFix = "Assign a floater or add 30–45 min overtime on this operation to protect line pace."
				}
			}
			if !isManual && !machineClassMatchesV64(op.MachineType, w.PrimarySkill) {
				if machineClassMatchesV64(op.MachineType, w.SecondarySkill) {
					profFactor *= 0.90
				} else {
					profFactor *= 0.82
				}
			}
			if strings.EqualFold(w.Status, "LATE") {
				availShiftMin = math.Max(180, float64(shiftMin)-45)
				st.AlertNote = "Late arrival (-45m shift window)"
				st.SuggestedFix = "Have a floater cover the first hour or add 45m make-up time."
			}
			workerLoadMin[w.WorkerID] += sam
		} else {
			st.OperatorID = fmt.Sprintf("SEAT-%02d", idx+1)
			st.OperatorName = "Open Seat (100% Base)"
			st.SkillGrade = ""
			st.AttendanceStatus = "UNMARKED"
			st.AssignedWorkers = reqSeats
			if len(workers) > 0 {
				hasStaffShortage = true
				effectiveSeats = 0.5
				st.AlertNote = "No present operator assigned to this step"
				st.SuggestedFix = "Assign a present floater or combine this step with an adjacent same-machine operation."
			}
		}

		if mcStatus == "BREAKDOWN" {
			profFactor *= 0.50
			st.AlertNote = "Machine down (BREAKDOWN)"
			st.SuggestedFix = "Borrow a spare machine from another line or approve the standby method in Suggested Floor Fixes."
		}

		st.ProficiencyPct = int(math.Round(profFactor * 100))
		// Effective cycle time per piece at this station
		effCycle := sam / math.Max(0.25, effectiveSeats*profFactor)
		if effCycle > maxEffectiveCycle {
			maxEffectiveCycle = effCycle
			bottleneckOp = opID
			bottleneckSAM = math.Round(effCycle*100) / 100
		}

		// Per-machine and per-worker theoretical capacity at planned efficiency
		mcCapHr := int(math.Floor((60.0 / math.Max(0.05, sam)) * effFactor))
		mcCapDay := int(math.Floor((float64(shiftMin) / math.Max(0.05, sam)) * effFactor))
		wkCapHr := int(math.Floor((60.0 / math.Max(0.05, effCycle)) * effFactor))
		wkCapDay := int(math.Floor((availShiftMin / math.Max(0.05, effCycle)) * effFactor))

		st.MachineTargetHr = maxInt(1, mcCapHr)
		st.MachineTargetDay = maxInt(1, mcCapDay)
		st.WorkerTargetHr = maxInt(1, wkCapHr)
		st.WorkerTargetDay = maxInt(1, wkCapDay)
		stations = append(stations, st)
	}

	// Situational Line Target / Day = governed by the live bottleneck station
	situationalDay := ieTarget
	if maxEffectiveCycle > 0 {
		calcDay := int(math.Floor((float64(shiftMin) * effFactor) / maxEffectiveCycle))
		if calcDay > 0 {
			situationalDay = calcDay
		}
	}
	// If there's real attendance recorded and zero absentees/breakdowns, cap situational at realistic IE ceiling + 5%
	if attCounts["absent"] > 0 && situationalDay >= ieTarget && len(workers) > 0 {
		presentRatio := float64(attCounts["present"]+attCounts["late"]) / math.Max(1, float64(attCounts["total"]))
		situationalDay = int(math.Round(float64(ieTarget) * math.Min(1.0, presentRatio*1.04)))
	}
	if situationalDay < 1 {
		situationalDay = 1
	}
	situationalHr := math.Round((float64(situationalDay)/shiftHours)*10) / 10

	// Mark bottleneck and compute each station's load % against the live line pace
	for i := range stations {
		if stations[i].OperationCode == bottleneckOp {
			stations[i].IsBottleneck = true
			if stations[i].SuggestedFix == "" {
				stations[i].SuggestedFix = "Slowest step on line: put your fastest operator here, add a helper for prep/trim, or add +1 machine."
			}
		}
		if stations[i].WorkerTargetDay > 0 {
			stations[i].LoadPct = math.Round((float64(situationalDay)/float64(stations[i].WorkerTargetDay))*1000) / 10
		}
	}

	// Build realistic Hourly Shift Curve (warmup → peak → lunch dip → steady → finish) summing exactly to situationalDay
	numHours := int(math.Ceil(shiftHours))
	if numHours < 1 {
		numHours = 8
	}
	baseWeights := []float64{0.88, 1.04, 1.06, 1.02, 0.96, 1.04, 1.02, 0.98, 0.94, 0.90}
	weights := make([]float64, numHours)
	wSum := 0.0
	for h := 0; h < numHours; h++ {
		if h < len(baseWeights) {
			weights[h] = baseWeights[h]
		} else {
			weights[h] = 0.92
		}
		wSum += weights[h]
	}
	hourly := make([]hourlyTargetSlotV64, 0, numHours)
	cum := 0
	for h := 0; h < numHours; h++ {
		pcs := int(math.Round(float64(situationalDay) * (weights[h] / wSum)))
		if h == numHours-1 {
			pcs = maxInt(0, situationalDay-cum)
		}
		cum += pcs
		hourly = append(hourly, hourlyTargetSlotV64{
			HourNo:        h + 1,
			Label:         fmt.Sprintf("Hour %d", h+1),
			WeightPct:     math.Round((weights[h]/wSum)*1000) / 10,
			TargetPcs:     pcs,
			CumulativePcs: cum,
		})
	}

	reasonCode := "NONE"
	if hasMachineDown || downCount > 0 {
		reasonCode = "MACHINE_BREAKDOWN"
	} else if attCounts["absent"] > 0 || hasStaffShortage {
		reasonCode = "OPERATOR_ABSENCE"
	}

	floaterCount := 0
	for _, w := range available {
		if workerLoadMin[w.WorkerID] == 0 {
			floaterCount++
		}
	}

	attainmentPct := 100.0
	if ieTarget > 0 {
		attainmentPct = math.Round((float64(situationalDay)/float64(ieTarget))*1000) / 10
	}

	return dailyShiftPlanDocV64{
		ShiftDate:                shiftDate,
		LineID:                   lineID,
		PONumber:                 poNumber,
		StyleCode:                styleCode,
		OBID:                     obID,
		OBVersion:                obVer,
		ShiftMinutes:             shiftMin,
		PlannedEfficiencyPct:     effPct,
		PresentCount:             attCounts["present"],
		LateCount:                attCounts["late"],
		AbsentCount:              attCounts["absent"],
		FloaterCount:             floaterCount,
		ActiveMachinesCount:      activeCount,
		DownMachinesCount:        downCount,
		IELineTargetDay:          ieTarget,
		SituationalLineTargetDay: situationalDay,
		SituationalLineTargetHr:  situationalHr,
		AttainmentVsIEPct:        attainmentPct,
		BottleneckOpCode:         bottleneckOp,
		BottleneckSAM:            bottleneckSAM,
		HourlyTargets:            hourly,
		StationWorkerTargets:     stations,
		ReasonCode:               reasonCode,
	}, nil
}
