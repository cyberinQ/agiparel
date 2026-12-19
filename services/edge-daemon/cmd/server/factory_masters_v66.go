// Author: Sunil Jain, CyberinQ LLC
// Module 01 Factory Masters & In-Line QC Escalation API (v66):
// - Operators & Checkers with multi-operation capabilities (Operation Name, Op ID, Eff %, DHU, Score, HRMS/availability)
// - Individual Machines with cumulative Machine Efficiency %, Shared Multi-Line capacity, Repair Crew/Helper flags & Availability
// - Machine Spare Parts Master (Spring, Balance Wheel, Shaft, Presser Foot, etc.) + Repair event stock deduction
// - In-Line Checker manual validation, defect-to-operator attribution & supervisor escalation log
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"
)

const machineEffPriorMinutesV66 = 2400.0 // 5 shifts @ 480 min: new machines begin at 100.0% and modulate smoothly on downtime

type unavailabilityWindowV66 struct {
	FromDate  string `json:"from_date,omitempty"`
	ToDate    string `json:"to_date,omitempty"`
	HoursNote string `json:"hours_note,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

type workerCapabilityV66 struct {
	ID               string  `json:"id,omitempty"`
	WorkerID         string  `json:"worker_id,omitempty"`
	OperationName    string  `json:"operation_name"`
	OperationID      string  `json:"operation_id,omitempty"`
	MachineType      string  `json:"machine_type,omitempty"`
	TimeSpentMinutes float64 `json:"time_spent_minutes"`
	EfficiencyPct    float64 `json:"efficiency_pct"`
	DHU              float64 `json:"dhu"`
	Score            float64 `json:"score"`
	UpdatedAt        string  `json:"updated_at,omitempty"`
}

type factoryOperatorRecordV66 struct {
	Status               string                    `json:"status"`
	ID                   string                    `json:"id"`
	EmployeeCode         string                    `json:"employee_code"`
	Name                 string                    `json:"name"`
	Role                 string                    `json:"role"`
	UnitCode             string                    `json:"unit_code,omitempty"`
	DateOfJoining        string                    `json:"date_of_joining,omitempty"`
	PrimarySkill         string                    `json:"primary_skill,omitempty"`
	SecondarySkill       string                    `json:"secondary_skill,omitempty"`
	DefaultEfficiencyPct float64                   `json:"default_efficiency_pct"`
	HourlyRateINR        float64                   `json:"hourly_rate_inr"`
	CLBalance            float64                   `json:"cl_balance"`
	PLBalance            float64                   `json:"pl_balance"`
	SLBalance            float64                   `json:"sl_balance"`
	AbsentDays           int                       `json:"absent_days"`
	OvertimeHours        float64                   `json:"overtime_hours"`
	UnavailableWindows   []unavailabilityWindowV66 `json:"unavailable_windows"`
	CheckZones           []string                  `json:"check_zones"`
	DHUAlertThreshold    float64                   `json:"dhu_alert_threshold"`
	EscalateTo           string                    `json:"escalate_to"`
	HowToCheckNotes      string                    `json:"how_to_check_notes,omitempty"`
	Capabilities         []workerCapabilityV66     `json:"capabilities"`
}

type factoryMachineRecordV66 struct {
	ID                   string                    `json:"id"`
	LineID               string                    `json:"line_id"`
	StationID            string                    `json:"station_id"`
	Name                 string                    `json:"name"`
	CanonicalClass       string                    `json:"canonical_class"`
	MachineType          string                    `json:"machine_type"`
	RatedCapacityUPH     int                       `json:"rated_capacity_uph"`
	Status               string                    `json:"status"`
	EfficiencyPct        float64                   `json:"efficiency_pct"`
	BreakdownMinutes     float64                   `json:"breakdown_minutes"`
	MinorRepairMinutes   float64                   `json:"minor_repair_minutes"`
	MaintenanceMinutes   float64                   `json:"maintenance_minutes"`
	IsSharedResource     bool                      `json:"is_shared_resource"`
	SharedHeads          int                       `json:"shared_heads"`
	SharedLinesServed    int                       `json:"shared_lines_served"`
	MechanicsRequired    int                       `json:"mechanics_required"`
	NeedsHelperForRepair bool                      `json:"needs_helper_for_repair"`
	RequiresSpareParts   bool                      `json:"requires_spare_parts"`
	RepairNotes          string                    `json:"repair_notes,omitempty"`
	UnavailableWindows   []unavailabilityWindowV66 `json:"unavailable_windows"`
	UpdatedAt            string                    `json:"updated_at,omitempty"`
}

type machineSparePartV66 struct {
	ID                     string   `json:"id,omitempty"`
	PartCode               string   `json:"part_code"`
	PartName               string   `json:"part_name"`
	CompatibleMachineTypes []string `json:"compatible_machine_types"`
	CompatibleMachineIDs   []string `json:"compatible_machine_ids"`
	OnHandQty              int      `json:"on_hand_qty"`
	ReorderPoint           int      `json:"reorder_point"`
	UnitCost               float64  `json:"unit_cost"`
	Notes                  string   `json:"notes,omitempty"`
	UpdatedAt              string   `json:"updated_at,omitempty"`
}

type qcEscalationRecordV66 struct {
	ID                   string `json:"id,omitempty"`
	BulletinID           string `json:"bulletin_id,omitempty"`
	StyleCode            string `json:"style_code,omitempty"`
	PONumber             string `json:"po_number,omitempty"`
	LineID               string `json:"line_id,omitempty"`
	CheckerWorkerID      string `json:"checker_worker_id,omitempty"`
	CheckerName          string `json:"checker_name,omitempty"`
	CheckpointOpID       string `json:"checkpoint_op_id,omitempty"`
	AttributedOpID       string `json:"attributed_op_id,omitempty"`
	AttributedOpName     string `json:"attributed_op_name,omitempty"`
	AttributedOperatorID string `json:"attributed_operator_id,omitempty"`
	AttributedMachineID  string `json:"attributed_machine_id,omitempty"`
	Status               string `json:"status"`
	DefectType           string `json:"defect_type,omitempty"`
	DefectCount          int    `json:"defect_count"`
	CheckedCount         int    `json:"checked_count"`
	EscalateTo           string `json:"escalate_to,omitempty"`
	Notes                string `json:"notes,omitempty"`
	CreatedBy            string `json:"created_by,omitempty"`
	CreatedAt            string `json:"created_at,omitempty"`
	ResolvedAt           string `json:"resolved_at,omitempty"`
}

func computeMachineEffPctV66(breakdownMin, minorMin, maintMin float64) float64 {
	downtime := math.Max(0, breakdownMin) + math.Max(0, minorMin) + math.Max(0, maintMin)*0.5
	if downtime <= 0 {
		return 100.0
	}
	eff := (machineEffPriorMinutesV66 / (machineEffPriorMinutesV66 + downtime)) * 100.0
	if eff < 20.0 {
		eff = 20.0
	}
	if eff > 100.0 {
		eff = 100.0
	}
	return math.Round(eff*10) / 10
}

func clampEffPctV66(v float64) float64 {
	if math.IsNaN(v) || v <= 0 {
		return 100.0
	}
	if v < 10 {
		return 10
	}
	if v > 200 {
		return 200
	}
	return math.Round(v*10) / 10
}

func loadFactoryOperatorsListV66(ctx context.Context, tx *sql.Tx, tenant string) ([]factoryOperatorRecordV66, error) {
	capsByWorker := map[string][]workerCapabilityV66{}
	if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_load_caps_v66`); spErr == nil {
		cRows, err := tx.QueryContext(ctx, `
			SELECT id::text, worker_id, operation_name, operation_id, machine_type,
			       time_spent_minutes, efficiency_pct, dhu, score, updated_at
			FROM public.worker_operation_capabilities_v66
			WHERE tenant_id=$1
			ORDER BY worker_id, operation_name`, tenant)
		if err == nil {
			for cRows.Next() {
				var c workerCapabilityV66
				var upd time.Time
				if cRows.Scan(&c.ID, &c.WorkerID, &c.OperationName, &c.OperationID, &c.MachineType,
					&c.TimeSpentMinutes, &c.EfficiencyPct, &c.DHU, &c.Score, &upd) == nil {
					c.UpdatedAt = upd.UTC().Format(time.RFC3339)
					capsByWorker[c.WorkerID] = append(capsByWorker[c.WorkerID], c)
				}
			}
			cRows.Close()
		} else {
			_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_load_caps_v66`)
		}
		_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_load_caps_v66`)
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT id, COALESCE(NULLIF(employee_code,''), id), name,
		       COALESCE(NULLIF(role,''), 'OPERATOR'), COALESCE(NULLIF(status,''), 'ACTIVE'), COALESCE(unit_code,''),
		       COALESCE(to_char(date_of_joining, 'YYYY-MM-DD'), ''),
		       COALESCE(primary_skill,''), COALESCE(secondary_skill,''),
		       COALESCE(default_efficiency_pct, 100.0), COALESCE(hourly_rate_inr, 0),
		       COALESCE(cl_balance, 0), COALESCE(pl_balance, 0), COALESCE(sl_balance, 0),
		       COALESCE(absent_days, 0), COALESCE(overtime_hours, 0),
		       COALESCE(unavailable_windows, '[]'::jsonb),
		       COALESCE(check_zones, '[]'::jsonb),
		       COALESCE(dhu_alert_threshold, 3.0),
		       COALESCE(NULLIF(escalate_to,''), 'Line Supervisor'),
		       COALESCE(how_to_check_notes, '')
		FROM public.workers
		WHERE tenant_id=$1
		ORDER BY role, employee_code, name`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []factoryOperatorRecordV66{}
	for rows.Next() {
		var w factoryOperatorRecordV66
		var unavailRaw, zonesRaw []byte
		if err := rows.Scan(
			&w.ID, &w.EmployeeCode, &w.Name,
			&w.Role, &w.Status, &w.UnitCode, &w.DateOfJoining,
			&w.PrimarySkill, &w.SecondarySkill,
			&w.DefaultEfficiencyPct, &w.HourlyRateINR,
			&w.CLBalance, &w.PLBalance, &w.SLBalance,
			&w.AbsentDays, &w.OvertimeHours,
			&unavailRaw, &zonesRaw,
			&w.DHUAlertThreshold, &w.EscalateTo, &w.HowToCheckNotes,
		); err != nil {
			continue
		}
		w.UnavailableWindows = []unavailabilityWindowV66{}
		_ = json.Unmarshal(unavailRaw, &w.UnavailableWindows)
		w.CheckZones = []string{}
		_ = json.Unmarshal(zonesRaw, &w.CheckZones)
		w.Capabilities = capsByWorker[w.ID]
		if w.Capabilities == nil {
			w.Capabilities = []workerCapabilityV66{}
		}
		out = append(out, w)
	}
	return out, nil
}

func loadFactoryMachinesListV66(ctx context.Context, tx *sql.Tx, tenant string) ([]factoryMachineRecordV66, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id, line_id, station_id, name, canonical_class, rated_capacity_uph, status,
		       COALESCE(efficiency_pct, 100.0),
		       COALESCE(breakdown_minutes, 0), COALESCE(minor_repair_minutes, 0), COALESCE(maintenance_minutes, 0),
		       COALESCE(is_shared_resource, false), COALESCE(shared_heads, 1), COALESCE(shared_lines_served, 1),
		       COALESCE(mechanics_required, 1), COALESCE(needs_helper_for_repair, false), COALESCE(requires_spare_parts, true),
		       COALESCE(repair_notes, ''), COALESCE(unavailable_windows, '[]'::jsonb), updated_at
		FROM public.machine_roster
		WHERE tenant_id=$1
		ORDER BY line_id, id`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []factoryMachineRecordV66{}
	for rows.Next() {
		var m factoryMachineRecordV66
		var unavailRaw []byte
		var upd time.Time
		if err := rows.Scan(
			&m.ID, &m.LineID, &m.StationID, &m.Name, &m.CanonicalClass, &m.RatedCapacityUPH, &m.Status,
			&m.EfficiencyPct, &m.BreakdownMinutes, &m.MinorRepairMinutes, &m.MaintenanceMinutes,
			&m.IsSharedResource, &m.SharedHeads, &m.SharedLinesServed,
			&m.MechanicsRequired, &m.NeedsHelperForRepair, &m.RequiresSpareParts,
			&m.RepairNotes, &unavailRaw, &upd,
		); err != nil {
			continue
		}
		m.MachineType = normalizeIEMachineType(m.CanonicalClass)
		m.UnavailableWindows = []unavailabilityWindowV66{}
		_ = json.Unmarshal(unavailRaw, &m.UnavailableWindows)
		m.UpdatedAt = upd.UTC().Format(time.RFC3339)
		out = append(out, m)
	}
	return out, nil
}

func loadSparePartsListV66(ctx context.Context, tx *sql.Tx, tenant string) ([]machineSparePartV66, error) {
	out := []machineSparePartV66{}
	if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_load_spares_v66`); spErr != nil {
		return out, nil
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT id::text, part_code, part_name,
		       COALESCE(compatible_machine_types, '["ALL"]'::jsonb),
		       COALESCE(compatible_machine_ids, '[]'::jsonb),
		       on_hand_qty, reorder_point, unit_cost, COALESCE(notes,''), updated_at
		FROM public.machine_spare_parts_v66
		WHERE tenant_id=$1
		ORDER BY part_name, part_code`, tenant)
	if err != nil {
		_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_load_spares_v66`)
		_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_load_spares_v66`)
		return out, nil
	}
	defer rows.Close()
	for rows.Next() {
		var p machineSparePartV66
		var mtRaw, midRaw []byte
		var upd time.Time
		if rows.Scan(&p.ID, &p.PartCode, &p.PartName, &mtRaw, &midRaw, &p.OnHandQty, &p.ReorderPoint, &p.UnitCost, &p.Notes, &upd) == nil {
			p.CompatibleMachineTypes = []string{}
			p.CompatibleMachineIDs = []string{}
			_ = json.Unmarshal(mtRaw, &p.CompatibleMachineTypes)
			_ = json.Unmarshal(midRaw, &p.CompatibleMachineIDs)
			p.UpdatedAt = upd.UTC().Format(time.RFC3339)
			out = append(out, p)
		}
	}
	_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_load_spares_v66`)
	return out, nil
}

// GET / POST / DELETE /api/v1/factory/operators
func (s *EdgeServer) handleFactoryOperatorsV66(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost && r.Method != http.MethodDelete {
		w.Header().Set("Allow", "GET, POST, DELETE")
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

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT set_config('app.current_tenant_id', $1, true)`, tenant); err != nil {
		http.Error(w, "Failed to scope tenant", http.StatusInternalServerError)
		return
	}

	switch r.Method {
	case http.MethodGet:
		includeInactive := r.URL.Query().Get("include_inactive") == "1" || strings.EqualFold(r.URL.Query().Get("include_inactive"), "true")
		items, qErr := loadFactoryOperatorsListV66(ctx, tx, tenant)
		if qErr != nil {
			http.Error(w, "Failed to load operators: "+qErr.Error(), http.StatusInternalServerError)
			return
		}
		if !includeInactive {
			activeIDs := map[string]bool{}
			if aRows, aErr := tx.QueryContext(ctx, `SELECT id FROM public.workers WHERE tenant_id=$1 AND COALESCE(active, true) = true AND COALESCE(status, 'ACTIVE') <> 'INACTIVE'`, tenant); aErr == nil {
				for aRows.Next() {
					var aid string
					if aRows.Scan(&aid) == nil {
						activeIDs[aid] = true
					}
				}
				aRows.Close()
				filtered := make([]factoryOperatorRecordV66, 0, len(items))
				for _, it := range items {
					if activeIDs[it.ID] {
						filtered = append(filtered, it)
					}
				}
				items = filtered
			}
		}
		_ = tx.Commit()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tenant_id": tenant,
			"operators": items,
			"count":     len(items),
		})
		return

	case http.MethodDelete:
		wID := strings.TrimSpace(r.URL.Query().Get("worker_id"))
		capID := strings.TrimSpace(r.URL.Query().Get("capability_id"))
		if wID == "" && capID == "" {
			http.Error(w, "worker_id or capability_id is required", http.StatusBadRequest)
			return
		}
		if capID != "" {
			_, err = tx.ExecContext(ctx, `DELETE FROM public.worker_operation_capabilities_v66 WHERE tenant_id=$1 AND id=$2::uuid`, tenant, capID)
		} else {
			mode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("mode")))
			switch mode {
			case "hard":
				_, _ = tx.ExecContext(ctx, `SAVEPOINT sp_hard_del_worker`)
				_, _ = tx.ExecContext(ctx, `DELETE FROM public.worker_operation_capabilities_v66 WHERE tenant_id=$1 AND worker_id=$2`, tenant, wID)
				_, err = tx.ExecContext(ctx, `DELETE FROM public.workers WHERE tenant_id=$1 AND id=$2`, tenant, wID)
				if err != nil {
					_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_hard_del_worker`)
					http.Error(w, "Cannot permanently delete: operator has historical factory records. Use Deactivate instead.", http.StatusConflict)
					return
				}
				_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_hard_del_worker`)
			case "suspend":
				_, err = tx.ExecContext(ctx, `UPDATE public.workers SET active = true, status = 'ON_LEAVE' WHERE tenant_id=$1 AND id=$2`, tenant, wID)
			case "reactivate":
				_, err = tx.ExecContext(ctx, `UPDATE public.workers SET active = true, status = 'ACTIVE' WHERE tenant_id=$1 AND id=$2`, tenant, wID)
			default:
				err = execWithSavepointV70(ctx, tx, "sp_soft_deact_worker_v70", `
					UPDATE public.workers
					SET active = false, status = 'INACTIVE'
					WHERE tenant_id=$1 AND id=$2`, tenant, wID)
				if err != nil {
					_, err = tx.ExecContext(ctx, `UPDATE public.workers SET unit_code='INACTIVE' WHERE tenant_id=$1 AND id=$2`, tenant, wID)
				}
			}
		}
		if err != nil {
			http.Error(w, "Delete failed: "+err.Error(), http.StatusInternalServerError)
			return
		}
		if err = tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"deleted": true})
		return

	case http.MethodPost:
		var req factoryOperatorRecordV66
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
			http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
			return
		}
		empCode := strings.TrimSpace(req.EmployeeCode)
		workerID := strings.TrimSpace(req.ID)
		if workerID == "" {
			workerID = empCode
		}
		if empCode == "" {
			empCode = workerID
		}
		name := strings.TrimSpace(req.Name)
		if workerID == "" || name == "" {
			http.Error(w, "employee_code and name are required", http.StatusBadRequest)
			return
		}
		role := strings.ToUpper(strings.TrimSpace(req.Role))
		if role == "" {
			role = "OPERATOR"
		}
		primarySkill := strings.TrimSpace(req.PrimarySkill)
		if primarySkill == "" && len(req.Capabilities) > 0 {
			primarySkill = strings.TrimSpace(req.Capabilities[0].OperationName)
		}
		if primarySkill == "" {
			if role == "CHECKER" {
				primarySkill = "QC_CHECKER"
			} else {
				primarySkill = "GENERAL_SEWING"
			}
		}
		defEff := clampEffPctV66(req.DefaultEfficiencyPct)
		dhuThresh := req.DHUAlertThreshold
		if dhuThresh <= 0 {
			dhuThresh = 3.0
		}
		escalateTo := strings.TrimSpace(req.EscalateTo)
		if escalateTo == "" {
			escalateTo = "Line Supervisor"
		}
		unavailJSON, _ := json.Marshal(req.UnavailableWindows)
		if req.UnavailableWindows == nil {
			unavailJSON = []byte("[]")
		}
		zonesJSON, _ := json.Marshal(req.CheckZones)
		if req.CheckZones == nil {
			zonesJSON = []byte("[]")
		}
		var doj any
		if d := strings.TrimSpace(req.DateOfJoining); d != "" {
			doj = d
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO public.workers (
				id, tenant_id, name, employee_code, primary_skill, secondary_skill, skill_grade, hourly_rate_inr,
				role, unit_code, date_of_joining, default_efficiency_pct,
				cl_balance, pl_balance, sl_balance, absent_days, overtime_hours,
				unavailable_windows, check_zones, dhu_alert_threshold, escalate_to, how_to_check_notes
			) VALUES (
				$1,$2,$3,$4,$5,$6,'A',$7,
				$8,$9,$10::date,$11,
				$12,$13,$14,$15,$16,
				$17::jsonb,$18::jsonb,$19,$20,$21
			)
			ON CONFLICT (id) DO UPDATE SET
				name=EXCLUDED.name,
				employee_code=EXCLUDED.employee_code,
				primary_skill=EXCLUDED.primary_skill,
				secondary_skill=EXCLUDED.secondary_skill,
				hourly_rate_inr=EXCLUDED.hourly_rate_inr,
				role=EXCLUDED.role,
				unit_code=EXCLUDED.unit_code,
				date_of_joining=EXCLUDED.date_of_joining,
				default_efficiency_pct=EXCLUDED.default_efficiency_pct,
				cl_balance=EXCLUDED.cl_balance,
				pl_balance=EXCLUDED.pl_balance,
				sl_balance=EXCLUDED.sl_balance,
				absent_days=EXCLUDED.absent_days,
				overtime_hours=EXCLUDED.overtime_hours,
				unavailable_windows=EXCLUDED.unavailable_windows,
				check_zones=EXCLUDED.check_zones,
				dhu_alert_threshold=EXCLUDED.dhu_alert_threshold,
				escalate_to=EXCLUDED.escalate_to,
				how_to_check_notes=EXCLUDED.how_to_check_notes`,
			workerID, tenant, name, empCode, primarySkill, strings.TrimSpace(req.SecondarySkill), math.Max(0, req.HourlyRateINR),
			role, strings.TrimSpace(req.UnitCode), doj, defEff,
			math.Max(0, req.CLBalance), math.Max(0, req.PLBalance), math.Max(0, req.SLBalance), maxInt(0, req.AbsentDays), math.Max(0, req.OvertimeHours),
			string(unavailJSON), string(zonesJSON), dhuThresh, escalateTo, strings.TrimSpace(req.HowToCheckNotes))
		if err != nil {
			http.Error(w, "Failed to save operator: "+err.Error(), http.StatusInternalServerError)
			return
		}

		// Replace capabilities array if sent (non-nil slice)
		if req.Capabilities != nil {
			if _, err = tx.ExecContext(ctx, `DELETE FROM public.worker_operation_capabilities_v66 WHERE tenant_id=$1 AND worker_id=$2`, tenant, workerID); err != nil {
				http.Error(w, "Failed to reset operator capabilities: "+err.Error(), http.StatusInternalServerError)
				return
			}
			for _, c := range req.Capabilities {
				opName := strings.TrimSpace(c.OperationName)
				if opName == "" {
					continue
				}
				opID := strings.TrimSpace(c.OperationID)
				mt := normalizeIEMachineType(c.MachineType)
				if strings.TrimSpace(c.MachineType) == "" && role == "CHECKER" {
					mt = "CHECKER"
				}
				cEff := clampEffPctV66(c.EfficiencyPct)
				dhu := math.Max(0, math.Min(100, c.DHU))
				score := c.Score
				if score <= 0 {
					score = math.Round((cEff-dhu*3)*10) / 10
				}
				score = math.Max(0, math.Min(100, score))
				if _, err = tx.ExecContext(ctx, `
					INSERT INTO public.worker_operation_capabilities_v66 (
						tenant_id, worker_id, operation_name, operation_id, machine_type,
						time_spent_minutes, efficiency_pct, dhu, score, updated_at
					) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,clock_timestamp())
					ON CONFLICT (tenant_id, worker_id, operation_name) DO UPDATE SET
						operation_id=EXCLUDED.operation_id,
						machine_type=EXCLUDED.machine_type,
						time_spent_minutes=EXCLUDED.time_spent_minutes,
						efficiency_pct=EXCLUDED.efficiency_pct,
						dhu=EXCLUDED.dhu,
						score=EXCLUDED.score,
						updated_at=clock_timestamp()`,
					tenant, workerID, opName, opID, mt, math.Max(0, c.TimeSpentMinutes), cEff, dhu, score); err != nil {
					http.Error(w, "Failed to save capability "+opName+": "+err.Error(), http.StatusInternalServerError)
					return
				}
			}
		}

		items, _ := loadFactoryOperatorsListV66(ctx, tx, tenant)
		if err = tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"saved": true, "worker_id": workerID, "operators": items})
	}
}

// GET / POST / DELETE /api/v1/factory/machines
func (s *EdgeServer) handleFactoryMachinesV66(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost && r.Method != http.MethodDelete {
		w.Header().Set("Allow", "GET, POST, DELETE")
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

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT set_config('app.current_tenant_id', $1, true)`, tenant); err != nil {
		http.Error(w, "Failed to scope tenant", http.StatusInternalServerError)
		return
	}

	switch r.Method {
	case http.MethodGet:
		includeInactive := r.URL.Query().Get("include_inactive") == "1" || strings.EqualFold(r.URL.Query().Get("include_inactive"), "true")
		machines, mErr := loadFactoryMachinesListV66(ctx, tx, tenant)
		if mErr != nil {
			http.Error(w, "Failed to load machines: "+mErr.Error(), http.StatusInternalServerError)
			return
		}
		if !includeInactive {
			filtered := make([]factoryMachineRecordV66, 0, len(machines))
			for _, mc := range machines {
				if !strings.EqualFold(strings.TrimSpace(mc.Status), "INACTIVE") {
					filtered = append(filtered, mc)
				}
			}
			machines = filtered
		}
		spares, _ := loadSparePartsListV66(ctx, tx, tenant)
		_ = tx.Commit()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tenant_id":   tenant,
			"machines":    machines,
			"spare_parts": spares,
			"count":       len(machines),
		})
		return

	case http.MethodDelete:
		mID := strings.TrimSpace(r.URL.Query().Get("machine_id"))
		if mID == "" {
			http.Error(w, "machine_id is required", http.StatusBadRequest)
			return
		}
		mode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("mode")))
		switch mode {
		case "hard":
			_, _ = tx.ExecContext(ctx, `SAVEPOINT sp_hard_del_mc`)
			_, err = tx.ExecContext(ctx, `DELETE FROM public.machine_roster WHERE tenant_id=$1 AND id=$2`, tenant, mID)
			if err != nil {
				_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_hard_del_mc`)
				http.Error(w, "Cannot permanently delete: machine has historical factory records. Use Deactivate instead.", http.StatusConflict)
				return
			}
			_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_hard_del_mc`)
		case "suspend":
			_, err = tx.ExecContext(ctx, `UPDATE public.machine_roster SET active = true, status = 'MAINTENANCE', updated_at = clock_timestamp() WHERE tenant_id=$1 AND id=$2`, tenant, mID)
		case "reactivate":
			_, err = tx.ExecContext(ctx, `UPDATE public.machine_roster SET active = true, status = 'ACTIVE', updated_at = clock_timestamp() WHERE tenant_id=$1 AND id=$2`, tenant, mID)
		default:
			err = execWithSavepointV70(ctx, tx, "sp_soft_deact_mc_v70", `
				UPDATE public.machine_roster
				SET active = false, status = 'INACTIVE', updated_at = clock_timestamp()
				WHERE tenant_id=$1 AND id=$2`, tenant, mID)
			if err != nil {
				_, err = tx.ExecContext(ctx, `UPDATE public.machine_roster SET status='MAINTENANCE', updated_at=clock_timestamp() WHERE tenant_id=$1 AND id=$2`, tenant, mID)
			}
		}
		if err != nil {
			http.Error(w, "Deactivate failed: "+err.Error(), http.StatusInternalServerError)
			return
		}
		if err = tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"deleted": true})
		return

	case http.MethodPost:
		var req factoryMachineRecordV66
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
			http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
			return
		}
		mID := strings.TrimSpace(req.ID)
		if mID == "" {
			http.Error(w, "machine id is required", http.StatusBadRequest)
			return
		}
		lineID := strings.TrimSpace(req.LineID)
		if lineID == "" {
			if req.IsSharedResource {
				lineID = "SHARED"
			} else {
				lineID = "LINE_01"
			}
		}
		stationID := strings.TrimSpace(req.StationID)
		if stationID == "" {
			stationID = mID
		}
		name := strings.TrimSpace(req.Name)
		if name == "" {
			name = mID
		}
		mtRaw := strings.TrimSpace(req.MachineType)
		if mtRaw == "" {
			mtRaw = strings.TrimSpace(req.CanonicalClass)
		}
		canon := canonicalMachineClassForIECode(mtRaw)
		if canon == "" {
			canon = "SINGLE_NEEDLE_LOCKSTITCH"
		}
		uph := req.RatedCapacityUPH
		if uph <= 0 {
			uph = 100
		}
		status := strings.ToUpper(strings.TrimSpace(req.Status))
		if status != "ACTIVE" && status != "IDLE" && status != "BREAKDOWN" && status != "MAINTENANCE" {
			status = "ACTIVE"
		}
		eff := clampEffPctV66(req.EfficiencyPct)
		heads := maxInt(1, req.SharedHeads)
		linesServed := maxInt(1, req.SharedLinesServed)
		mechs := maxInt(1, req.MechanicsRequired)
		unavailJSON, _ := json.Marshal(req.UnavailableWindows)
		if req.UnavailableWindows == nil {
			unavailJSON = []byte("[]")
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO public.machine_roster (
				id, tenant_id, line_id, station_id, name, canonical_class, rated_capacity_uph, status,
				efficiency_pct, breakdown_minutes, minor_repair_minutes, maintenance_minutes,
				is_shared_resource, shared_heads, shared_lines_served,
				mechanics_required, needs_helper_for_repair, requires_spare_parts, repair_notes,
				unavailable_windows, updated_at
			) VALUES (
				$1,$2,$3,$4,$5,$6,$7,$8,
				$9,$10,$11,$12,
				$13,$14,$15,
				$16,$17,$18,$19,
				$20::jsonb, CURRENT_TIMESTAMP
			)
			ON CONFLICT (id) DO UPDATE SET
				line_id=EXCLUDED.line_id,
				station_id=EXCLUDED.station_id,
				name=EXCLUDED.name,
				canonical_class=EXCLUDED.canonical_class,
				rated_capacity_uph=EXCLUDED.rated_capacity_uph,
				status=EXCLUDED.status,
				efficiency_pct=EXCLUDED.efficiency_pct,
				breakdown_minutes=EXCLUDED.breakdown_minutes,
				minor_repair_minutes=EXCLUDED.minor_repair_minutes,
				maintenance_minutes=EXCLUDED.maintenance_minutes,
				is_shared_resource=EXCLUDED.is_shared_resource,
				shared_heads=EXCLUDED.shared_heads,
				shared_lines_served=EXCLUDED.shared_lines_served,
				mechanics_required=EXCLUDED.mechanics_required,
				needs_helper_for_repair=EXCLUDED.needs_helper_for_repair,
				requires_spare_parts=EXCLUDED.requires_spare_parts,
				repair_notes=EXCLUDED.repair_notes,
				unavailable_windows=EXCLUDED.unavailable_windows,
				updated_at=CURRENT_TIMESTAMP`,
			mID, tenant, lineID, stationID, name, canon, uph, status,
			eff, math.Max(0, req.BreakdownMinutes), math.Max(0, req.MinorRepairMinutes), math.Max(0, req.MaintenanceMinutes),
			req.IsSharedResource, heads, linesServed,
			mechs, req.NeedsHelperForRepair, req.RequiresSpareParts, strings.TrimSpace(req.RepairNotes),
			string(unavailJSON))
		if err != nil {
			http.Error(w, "Failed to save machine: "+err.Error(), http.StatusInternalServerError)
			return
		}
		machines, _ := loadFactoryMachinesListV66(ctx, tx, tenant)
		if err = tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"saved": true, "machine_id": mID, "machines": machines})
	}
}

// POST /api/v1/factory/machines/repair-event
func (s *EdgeServer) handleFactoryMachineRepairEventV66(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	var req struct {
		MachineID       string  `json:"machine_id"`
		EventType       string  `json:"event_type"` // BREAKDOWN | MINOR_REPAIR | MAINTENANCE
		DurationMinutes float64 `json:"duration_minutes"`
		NeedsHelper     bool    `json:"needs_helper"`
		Notes           string  `json:"notes"`
		SparePartsUsed  []struct {
			PartCode string `json:"part_code"`
			Qty      int    `json:"qty"`
		} `json:"spare_parts_used"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	mID := strings.TrimSpace(req.MachineID)
	if mID == "" || req.DurationMinutes < 0 {
		http.Error(w, "machine_id and non-negative duration_minutes are required", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT set_config('app.current_tenant_id', $1, true)`, tenant); err != nil {
		http.Error(w, "Failed to scope tenant", http.StatusInternalServerError)
		return
	}
	var bd, mr, pm float64
	err = tx.QueryRowContext(ctx, `
		SELECT COALESCE(breakdown_minutes,0), COALESCE(minor_repair_minutes,0), COALESCE(maintenance_minutes,0)
		FROM public.machine_roster WHERE tenant_id=$1 AND id=$2`, tenant, mID).Scan(&bd, &mr, &pm)
	if err != nil {
		http.Error(w, fmt.Sprintf("Machine %s not found", mID), http.StatusNotFound)
		return
	}
	switch strings.ToUpper(strings.TrimSpace(req.EventType)) {
	case "MINOR_REPAIR":
		mr += req.DurationMinutes
	case "MAINTENANCE":
		pm += req.DurationMinutes
	default:
		bd += req.DurationMinutes
	}
	newEff := computeMachineEffPctV66(bd, mr, pm)
	if _, err = tx.ExecContext(ctx, `
		UPDATE public.machine_roster
		SET breakdown_minutes=$3, minor_repair_minutes=$4, maintenance_minutes=$5,
		    efficiency_pct=$6,
		    needs_helper_for_repair=(needs_helper_for_repair OR $7),
		    repair_notes=CASE WHEN $8<>'' THEN $8 ELSE repair_notes END,
		    updated_at=CURRENT_TIMESTAMP
		WHERE tenant_id=$1 AND id=$2`,
		tenant, mID, bd, mr, pm, newEff, req.NeedsHelper, strings.TrimSpace(req.Notes)); err != nil {
		http.Error(w, "Failed to update machine efficiency: "+err.Error(), http.StatusInternalServerError)
		return
	}
	for _, sp := range req.SparePartsUsed {
		if sp.PartCode == "" || sp.Qty <= 0 {
			continue
		}
		_, _ = tx.ExecContext(ctx, `
			UPDATE public.machine_spare_parts_v66
			SET on_hand_qty=GREATEST(0, on_hand_qty - $3), updated_at=clock_timestamp()
			WHERE tenant_id=$1 AND part_code=$2`, tenant, strings.TrimSpace(sp.PartCode), sp.Qty)
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"saved":          true,
		"machine_id":     mID,
		"efficiency_pct": newEff,
		"breakdown_min":  bd,
		"minor_min":      mr,
		"maint_min":      pm,
	})
}

// GET / POST / DELETE /api/v1/factory/spare-parts
func (s *EdgeServer) handleFactorySparePartsV66(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost && r.Method != http.MethodDelete {
		w.Header().Set("Allow", "GET, POST, DELETE")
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
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT set_config('app.current_tenant_id', $1, true)`, tenant); err != nil {
		http.Error(w, "Failed to scope tenant", http.StatusInternalServerError)
		return
	}

	switch r.Method {
	case http.MethodGet:
		items, _ := loadSparePartsListV66(ctx, tx, tenant)
		_ = tx.Commit()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"spare_parts": items, "count": len(items)})
		return

	case http.MethodDelete:
		code := strings.TrimSpace(r.URL.Query().Get("part_code"))
		if code == "" {
			http.Error(w, "part_code is required", http.StatusBadRequest)
			return
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM public.machine_spare_parts_v66 WHERE tenant_id=$1 AND part_code=$2`, tenant, code); err != nil {
			http.Error(w, "Delete failed", http.StatusInternalServerError)
			return
		}
		_ = tx.Commit()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"deleted": true})
		return

	case http.MethodPost:
		var req struct {
			machineSparePartV66
			DeltaQty *int `json:"delta_qty,omitempty"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
			http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
			return
		}
		code := strings.ToUpper(strings.TrimSpace(req.PartCode))
		name := strings.TrimSpace(req.PartName)
		if code == "" && name != "" {
			code = "SP-" + strings.ToUpper(strings.ReplaceAll(name, " ", "-"))
			if len(code) > 48 {
				code = code[:48]
			}
		}
		if code == "" {
			http.Error(w, "part_code or part_name is required", http.StatusBadRequest)
			return
		}
		if req.DeltaQty != nil && name == "" {
			_, err = tx.ExecContext(ctx, `
				UPDATE public.machine_spare_parts_v66
				SET on_hand_qty=GREATEST(0, on_hand_qty + $3), updated_at=clock_timestamp()
				WHERE tenant_id=$1 AND part_code=$2`, tenant, code, *req.DeltaQty)
			if err != nil {
				http.Error(w, "Update qty failed: "+err.Error(), http.StatusInternalServerError)
				return
			}
		} else {
			if name == "" {
				name = code
			}
			types := req.CompatibleMachineTypes
			if len(types) == 0 {
				types = []string{"ALL"}
			}
			mids := req.CompatibleMachineIDs
			if mids == nil {
				mids = []string{}
			}
			mtJSON, _ := json.Marshal(types)
			midJSON, _ := json.Marshal(mids)
			_, err = tx.ExecContext(ctx, `
				INSERT INTO public.machine_spare_parts_v66 (
					tenant_id, part_code, part_name, compatible_machine_types, compatible_machine_ids,
					on_hand_qty, reorder_point, unit_cost, notes, updated_at
				) VALUES ($1,$2,$3,$4::jsonb,$5::jsonb,$6,$7,$8,$9,clock_timestamp())
				ON CONFLICT (tenant_id, part_code) DO UPDATE SET
					part_name=EXCLUDED.part_name,
					compatible_machine_types=EXCLUDED.compatible_machine_types,
					compatible_machine_ids=EXCLUDED.compatible_machine_ids,
					on_hand_qty=EXCLUDED.on_hand_qty,
					reorder_point=EXCLUDED.reorder_point,
					unit_cost=EXCLUDED.unit_cost,
					notes=EXCLUDED.notes,
					updated_at=clock_timestamp()`,
				tenant, code, name, string(mtJSON), string(midJSON),
				maxInt(0, req.OnHandQty), maxInt(0, req.ReorderPoint), math.Max(0, req.UnitCost), strings.TrimSpace(req.Notes))
			if err != nil {
				http.Error(w, "Save spare part failed: "+err.Error(), http.StatusInternalServerError)
				return
			}
		}
		items, _ := loadSparePartsListV66(ctx, tx, tenant)
		if err = tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"saved": true, "part_code": code, "spare_parts": items})
	}
}

// GET / POST /api/v1/qc/escalations (Sharmila Shah manual validation, defect attribution & supervisor escalation)
func (s *EdgeServer) handleQCEscalationsV66(w http.ResponseWriter, r *http.Request) {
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
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT set_config('app.current_tenant_id', $1, true)`, tenant); err != nil {
		http.Error(w, "Failed to scope tenant", http.StatusInternalServerError)
		return
	}

	if r.Method == http.MethodGet {
		style := strings.TrimSpace(r.URL.Query().Get("style_code"))
		po := strings.TrimSpace(r.URL.Query().Get("po_number"))
		rows, qErr := tx.QueryContext(ctx, `
			SELECT id::text, COALESCE(bulletin_id::text,''), style_code, po_number, line_id,
			       checker_worker_id, checker_name, checkpoint_op_id,
			       attributed_op_id, attributed_op_name, attributed_operator_id, attributed_machine_id,
			       status, defect_type, defect_count, checked_count, escalate_to, notes, created_by,
			       created_at, resolved_at
			FROM public.qc_escalations_v66
			WHERE tenant_id=$1
			  AND ($2='' OR UPPER(style_code)=UPPER($2))
			  AND ($3='' OR UPPER(po_number)=UPPER($3))
			ORDER BY created_at DESC LIMIT 100`, tenant, style, po)
		if qErr != nil {
			http.Error(w, "Failed to load QC escalations: "+qErr.Error(), http.StatusInternalServerError)
			return
		}
		defer rows.Close()
		items := []qcEscalationRecordV66{}
		for rows.Next() {
			var it qcEscalationRecordV66
			var created time.Time
			var resolved sql.NullTime
			if rows.Scan(&it.ID, &it.BulletinID, &it.StyleCode, &it.PONumber, &it.LineID,
				&it.CheckerWorkerID, &it.CheckerName, &it.CheckpointOpID,
				&it.AttributedOpID, &it.AttributedOpName, &it.AttributedOperatorID, &it.AttributedMachineID,
				&it.Status, &it.DefectType, &it.DefectCount, &it.CheckedCount, &it.EscalateTo, &it.Notes, &it.CreatedBy,
				&created, &resolved) == nil {
				it.CreatedAt = created.UTC().Format(time.RFC3339)
				if resolved.Valid {
					it.ResolvedAt = resolved.Time.UTC().Format(time.RFC3339)
				}
				items = append(items, it)
			}
		}
		_ = tx.Commit()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"escalations": items, "count": len(items)})
		return
	}

	var req struct {
		qcEscalationRecordV66
		Action string `json:"action,omitempty"` // create | attend | resolve | escalate
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	actor := "checker"
	if user, _, ok := r.BasicAuth(); ok && strings.TrimSpace(user) != "" {
		actor = strings.TrimSpace(user)
	}
	act := strings.ToLower(strings.TrimSpace(req.Action))
	if req.ID != "" && (act == "attend" || act == "resolve" || act == "escalate") {
		newSt := "ATTENDED"
		if act == "resolve" {
			newSt = "RESOLVED"
		} else if act == "escalate" {
			newSt = "ESCALATED"
		}
		_, err = tx.ExecContext(ctx, `
			UPDATE public.qc_escalations_v66
			SET status=$3,
			    notes=CASE WHEN $4<>'' THEN $4 ELSE notes END,
			    resolved_at=CASE WHEN $3='RESOLVED' THEN clock_timestamp() ELSE resolved_at END
			WHERE tenant_id=$1 AND id=$2::uuid`,
			tenant, req.ID, newSt, strings.TrimSpace(req.Notes))
		if err != nil {
			http.Error(w, "Update failed: "+err.Error(), http.StatusInternalServerError)
			return
		}
		_ = tx.Commit()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"updated": true, "id": req.ID, "status": newSt})
		return
	}

	status := strings.ToUpper(strings.TrimSpace(req.Status))
	if status != "OPEN" && status != "ESCALATED" && status != "ATTENDED" && status != "RESOLVED" {
		if req.DefectCount > 0 {
			status = "ESCALATED"
		} else {
			status = "OPEN"
		}
	}
	checked := maxInt(1, req.CheckedCount)
	defects := maxInt(0, req.DefectCount)
	escTo := strings.TrimSpace(req.EscalateTo)
	if escTo == "" {
		escTo = "Line Supervisor"
	}
	var bulID any
	if strings.TrimSpace(req.BulletinID) != "" {
		bulID = strings.TrimSpace(req.BulletinID)
	}
	var newID string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO public.qc_escalations_v66 (
			tenant_id, bulletin_id, style_code, po_number, line_id,
			checker_worker_id, checker_name, checkpoint_op_id,
			attributed_op_id, attributed_op_name, attributed_operator_id, attributed_machine_id,
			status, defect_type, defect_count, checked_count, escalate_to, notes, created_by
		) VALUES (
			$1,$2::uuid,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19
		) RETURNING id::text`,
		tenant, bulID, strings.TrimSpace(req.StyleCode), strings.TrimSpace(req.PONumber), strings.TrimSpace(req.LineID),
		strings.TrimSpace(req.CheckerWorkerID), strings.TrimSpace(req.CheckerName), strings.TrimSpace(req.CheckpointOpID),
		strings.TrimSpace(req.AttributedOpID), strings.TrimSpace(req.AttributedOpName),
		strings.TrimSpace(req.AttributedOperatorID), strings.TrimSpace(req.AttributedMachineID),
		status, strings.TrimSpace(req.DefectType), defects, checked, escTo, strings.TrimSpace(req.Notes), actor,
	).Scan(&newID)
	if err != nil {
		http.Error(w, "Failed to log QC escalation: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Update attributed operator's cumulative DHU on that operation if operator + operation specified
	if opW := strings.TrimSpace(req.AttributedOperatorID); opW != "" && defects > 0 {
		opName := strings.TrimSpace(req.AttributedOpName)
		if opName == "" {
			opName = strings.TrimSpace(req.AttributedOpID)
		}
		if opName != "" {
			sampleDHU := math.Min(100, (float64(defects)/float64(checked))*100.0)
			_, _ = tx.ExecContext(ctx, `
				INSERT INTO public.worker_operation_capabilities_v66 (
					tenant_id, worker_id, operation_name, operation_id, efficiency_pct, dhu, score, updated_at
				) VALUES ($1,$2,$3,$4,100.0,$5,GREATEST(0, 100.0 - $5*3),clock_timestamp())
				ON CONFLICT (tenant_id, worker_id, operation_name) DO UPDATE SET
					dhu=ROUND(((public.worker_operation_capabilities_v66.dhu * 4 + $5) / 5.0)::numeric, 2),
					score=LEAST(100, GREATEST(0, ROUND((public.worker_operation_capabilities_v66.efficiency_pct - ((public.worker_operation_capabilities_v66.dhu * 4 + $5) / 5.0)*3)::numeric, 1))),
					updated_at=clock_timestamp()`,
				tenant, opW, opName, strings.TrimSpace(req.AttributedOpID), math.Round(sampleDHU*100)/100)
		}
	}

	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"saved": true, "id": newID, "status": status})
}
