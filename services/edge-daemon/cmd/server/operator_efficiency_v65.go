// Author: Sunil Jain, CyberinQ LLC
// Historical Operator Efficiency Engine (v65):
// Every new operator begins at 100.0% efficiency. As shift / batch output accumulates
// (earned SAM minutes vs. worked minutes), each operator's efficiency smoothly modulates
// both per-operation and overall.
package main

import (
	"context"
	"database/sql"
	"math"
	"net/http"
	"strings"
	"time"
)

const operatorEffPriorMinutesV65 = 240.0 // 0.5-shift 100% starting prior so new operators begin at 100% and modulate smoothly

type operatorEffSummaryV65 struct {
	WorkerID        string  `json:"worker_id"`
	EmployeeCode    string  `json:"employee_code"`
	OperatorName    string  `json:"operator_name"`
	OperationKey    string  `json:"operation_key"`
	MachineType     string  `json:"machine_type,omitempty"`
	SampleCount     int     `json:"sample_count"`
	TotalPieces     int64   `json:"total_pieces"`
	TotalEarnedMin  float64 `json:"total_earned_min"`
	TotalWorkedMin  float64 `json:"total_worked_min"`
	CurrentEffPct   float64 `json:"current_eff_pct"`
	LastShiftEffPct float64 `json:"last_shift_eff_pct"`
	UpdatedAt       string  `json:"updated_at,omitempty"`
}

// computeAccumulatedOperatorEffV65 starts every brand-new operator at 100.0% and smoothly
// modulates their efficiency as earned SAM minutes vs. worked minutes accumulate.
func computeAccumulatedOperatorEffV65(totalEarnedMin, totalWorkedMin float64) float64 {
	if totalWorkedMin <= 0 {
		return 100.0
	}
	eff := ((operatorEffPriorMinutesV65 + totalEarnedMin) / (operatorEffPriorMinutesV65 + totalWorkedMin)) * 100.0
	if eff < 20.0 {
		eff = 20.0
	}
	if eff > 160.0 {
		eff = 160.0
	}
	return math.Round(eff*10) / 10
}

// loadOperatorEfficiencyMapV65 returns map[UPPER(workerID or empCode)] -> map[UPPER(opKey)] -> currentEffPct.
func loadOperatorEfficiencyMapV65(ctx context.Context, tx *sql.Tx, tenant string) map[string]map[string]float64 {
	out := map[string]map[string]float64{}
	if tx == nil {
		return out
	}
	if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_load_opeff_v65`); spErr != nil {
		return out
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT worker_id, employee_code, operation_key, current_eff_pct
		FROM public.operator_efficiency_summary_v65
		WHERE tenant_id=$1`, tenant)
	if err != nil {
		_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_load_opeff_v65`)
		_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_load_opeff_v65`)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var wID, empCode, opKey string
		var eff float64
		if rows.Scan(&wID, &empCode, &opKey, &eff) == nil {
			opK := strings.ToUpper(strings.TrimSpace(opKey))
			if opK == "" {
				opK = "ALL"
			}
			for _, idKey := range []string{strings.ToUpper(strings.TrimSpace(wID)), strings.ToUpper(strings.TrimSpace(empCode))} {
				if idKey == "" {
					continue
				}
				if out[idKey] == nil {
					out[idKey] = map[string]float64{}
				}
				out[idKey][opK] = eff
			}
		}
	}
	_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_load_opeff_v65`)
	return out
}

func lookupOperatorEffPctV65(effMap map[string]map[string]float64, workerKey, operationID string) float64 {
	wk := strings.ToUpper(strings.TrimSpace(workerKey))
	if wk == "" || len(effMap) == 0 {
		return 100.0
	}
	byOp := effMap[wk]
	if len(byOp) == 0 {
		return 100.0
	}
	if opK := strings.ToUpper(strings.TrimSpace(operationID)); opK != "" {
		if v, ok := byOp[opK]; ok && v > 0 {
			return v
		}
	}
	if v, ok := byOp["ALL"]; ok && v > 0 {
		return v
	}
	return 100.0
}

func recordOperatorPerformanceV65(
	ctx context.Context,
	tx *sql.Tx,
	tenant, workerID, empCode, opName, operationID, machineType, shiftDate, source, notes, actor string,
	samMin float64,
	pieces int,
	workedMin float64,
) (float64, float64, error) {
	if workedMin <= 0 {
		workedMin = 480
	}
	if samMin <= 0 {
		samMin = 0.50
	}
	earned := float64(maxInt(0, pieces)) * samMin
	shiftEff := math.Round((earned/workedMin)*1000) / 10
	if shiftEff < 10 {
		shiftEff = 10
	}
	if shiftEff > 200 {
		shiftEff = 200
	}
	opKey := strings.ToUpper(strings.TrimSpace(operationID))
	if opKey == "" {
		opKey = "ALL"
	}
	if source == "" {
		source = "SHIFT_LOG"
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO public.operator_efficiency_history_v65 (
			tenant_id, worker_id, employee_code, operator_name, operation_id, machine_type,
			shift_date, sam_minutes, pieces_completed, minutes_worked, earned_minutes,
			shift_eff_pct, source, notes, recorded_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7::date,$8,$9,$10,$11,$12,$13,$14,$15)`,
		tenant, workerID, empCode, opName, opKey, strings.ToUpper(strings.TrimSpace(machineType)),
		normalizeShiftDateV64(shiftDate), samMin, maxInt(0, pieces), workedMin, earned,
		shiftEff, source, strings.TrimSpace(notes), actor)
	if err != nil {
		return 100.0, shiftEff, err
	}

	// Recompute running accumulated summary for BOTH the specific operation and 'ALL' overall
	keysToUpdate := []string{"ALL"}
	if opKey != "ALL" {
		keysToUpdate = append(keysToUpdate, opKey)
	}
	latestEff := 100.0
	for _, key := range keysToUpdate {
		var cnt int
		var totPcs int64
		var totEarned, totWorked float64
		if key == "ALL" {
			_ = tx.QueryRowContext(ctx, `
				SELECT COUNT(*), COALESCE(SUM(pieces_completed),0), COALESCE(SUM(earned_minutes),0), COALESCE(SUM(minutes_worked),0)
				FROM public.operator_efficiency_history_v65
				WHERE tenant_id=$1 AND worker_id=$2`, tenant, workerID,
			).Scan(&cnt, &totPcs, &totEarned, &totWorked)
		} else {
			_ = tx.QueryRowContext(ctx, `
				SELECT COUNT(*), COALESCE(SUM(pieces_completed),0), COALESCE(SUM(earned_minutes),0), COALESCE(SUM(minutes_worked),0)
				FROM public.operator_efficiency_history_v65
				WHERE tenant_id=$1 AND worker_id=$2 AND UPPER(operation_id)=UPPER($3)`, tenant, workerID, key,
			).Scan(&cnt, &totPcs, &totEarned, &totWorked)
		}
		accEff := computeAccumulatedOperatorEffV65(totEarned, totWorked)
		if key == opKey || opKey == "ALL" {
			latestEff = accEff
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO public.operator_efficiency_summary_v65 (
				tenant_id, worker_id, employee_code, operator_name, operation_key, machine_type,
				sample_count, total_pieces, total_earned_min, total_worked_min,
				current_eff_pct, last_shift_eff_pct, updated_at
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,clock_timestamp())
			ON CONFLICT (tenant_id, worker_id, operation_key)
			DO UPDATE SET
				employee_code=EXCLUDED.employee_code,
				operator_name=EXCLUDED.operator_name,
				machine_type=CASE WHEN EXCLUDED.machine_type<>'' THEN EXCLUDED.machine_type ELSE public.operator_efficiency_summary_v65.machine_type END,
				sample_count=EXCLUDED.sample_count,
				total_pieces=EXCLUDED.total_pieces,
				total_earned_min=EXCLUDED.total_earned_min,
				total_worked_min=EXCLUDED.total_worked_min,
				current_eff_pct=EXCLUDED.current_eff_pct,
				last_shift_eff_pct=EXCLUDED.last_shift_eff_pct,
				updated_at=clock_timestamp()`,
			tenant, workerID, empCode, opName, key, strings.ToUpper(strings.TrimSpace(machineType)),
			cnt, totPcs, totEarned, totWorked, accEff, shiftEff)
		if err != nil {
			return latestEff, shiftEff, err
		}
	}
	return latestEff, shiftEff, nil
}

// GET/POST /api/v1/operators/efficiency
func (s *EdgeServer) handleOperatorsEfficiencyV65(w http.ResponseWriter, r *http.Request) {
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
		// Return every registered worker with their accumulated efficiency (default 100.0% for new operators)
		// plus per-operation accumulated breakdown.
		effMap := loadOperatorEfficiencyMapV65(ctx, tx, tenant)
		summaries := []operatorEffSummaryV65{}
		rows, err := tx.QueryContext(ctx, `
			SELECT w.id, w.employee_code, w.name, w.primary_skill,
			       COALESCE(s.sample_count, 0), COALESCE(s.total_pieces, 0),
			       COALESCE(s.total_earned_min, 0), COALESCE(s.total_worked_min, 0),
			       COALESCE(s.current_eff_pct, 100.0), COALESCE(s.last_shift_eff_pct, 100.0)
			FROM public.workers w
			LEFT JOIN public.operator_efficiency_summary_v65 s
			       ON s.tenant_id = w.tenant_id AND s.worker_id = w.id AND s.operation_key = 'ALL'
			WHERE w.tenant_id = $1
			ORDER BY w.employee_code ASC, w.name ASC`, tenant)
		if err == nil {
			for rows.Next() {
				var rec operatorEffSummaryV65
				rec.OperationKey = "ALL"
				if rows.Scan(
					&rec.WorkerID, &rec.EmployeeCode, &rec.OperatorName, &rec.MachineType,
					&rec.SampleCount, &rec.TotalPieces, &rec.TotalEarnedMin, &rec.TotalWorkedMin,
					&rec.CurrentEffPct, &rec.LastShiftEffPct,
				) == nil {
					summaries = append(summaries, rec)
				}
			}
			rows.Close()
		}

		// Also load per-operation records
		opRows := []operatorEffSummaryV65{}
		r2, err2 := tx.QueryContext(ctx, `
			SELECT worker_id, employee_code, operator_name, operation_key, machine_type,
			       sample_count, total_pieces, total_earned_min, total_worked_min,
			       current_eff_pct, last_shift_eff_pct, updated_at
			FROM public.operator_efficiency_summary_v65
			WHERE tenant_id=$1 AND operation_key <> 'ALL'
			ORDER BY updated_at DESC LIMIT 200`, tenant)
		if err2 == nil {
			for r2.Next() {
				var rec operatorEffSummaryV65
				var upd time.Time
				if r2.Scan(
					&rec.WorkerID, &rec.EmployeeCode, &rec.OperatorName, &rec.OperationKey, &rec.MachineType,
					&rec.SampleCount, &rec.TotalPieces, &rec.TotalEarnedMin, &rec.TotalWorkedMin,
					&rec.CurrentEffPct, &rec.LastShiftEffPct, &upd,
				) == nil {
					rec.UpdatedAt = upd.UTC().Format(time.RFC3339)
					opRows = append(opRows, rec)
				}
			}
			r2.Close()
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{
			"default_new_operator_eff_pct": 100.0,
			"operators":                    summaries,
			"by_operation":                 opRows,
			"lookup_map":                   effMap,
		})
		return
	}

	var req struct {
		WorkerID        string  `json:"worker_id"`
		EmployeeCode    string  `json:"employee_code"`
		OperatorName    string  `json:"operator_name"`
		OperationID     string  `json:"operation_id"`
		MachineType     string  `json:"machine_type"`
		ShiftDate       string  `json:"shift_date"`
		SAMMinutes      float64 `json:"sam_minutes"`
		PiecesCompleted int     `json:"pieces_completed"`
		MinutesWorked   float64 `json:"minutes_worked"`
		Source          string  `json:"source"`
		Notes           string  `json:"notes"`
	}
	if !candidateJSONBody(w, r, 32768, &req) {
		return
	}
	wID := strings.TrimSpace(req.WorkerID)
	if wID == "" {
		wID = strings.TrimSpace(req.EmployeeCode)
	}
	if wID == "" {
		http.Error(w, "worker_id or employee_code required", http.StatusBadRequest)
		return
	}
	empCode := strings.TrimSpace(req.EmployeeCode)
	opName := strings.TrimSpace(req.OperatorName)
	if empCode == "" || opName == "" {
		var dbID, dbCode, dbName string
		if tx.QueryRowContext(ctx, `
			SELECT id, employee_code, name FROM public.workers
			WHERE tenant_id=$1 AND (UPPER(id)=UPPER($2) OR UPPER(employee_code)=UPPER($2))
			LIMIT 1`, tenant, wID).Scan(&dbID, &dbCode, &dbName) == nil {
			wID = dbID
			empCode = dbCode
			opName = dbName
		}
	}
	if empCode == "" {
		empCode = wID
	}
	if opName == "" {
		opName = wID
	}
	actor := resolveOperatorID(r, "supervisor")
	accEff, shiftEff, err := recordOperatorPerformanceV65(
		ctx, tx, tenant, wID, empCode, opName, req.OperationID, req.MachineType,
		req.ShiftDate, req.Source, req.Notes, actor,
		req.SAMMinutes, req.PiecesCompleted, req.MinutesWorked,
	)
	if err != nil {
		http.Error(w, "Failed to record operator efficiency: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if err := tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusOK, map[string]any{
		"worker_id":           wID,
		"operation_id":        nonEmptyOr(strings.ToUpper(strings.TrimSpace(req.OperationID)), "ALL"),
		"shift_eff_pct":       shiftEff,
		"accumulated_eff_pct": accEff,
	})
}
