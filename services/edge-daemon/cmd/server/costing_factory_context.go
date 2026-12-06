// Author: Sunil Jain, CyberinQ LLC
// Read-only Ch 01 factory capacity context (machine_roster + workers) for Costing Planning Preview.
package main

import (
	"context"
	"net/http"
	"strings"
	"time"
)

func normalizeSkillGrade(raw string) string {
	g := strings.ToUpper(strings.TrimSpace(raw))
	g = strings.TrimPrefix(g, "GRADE_")
	g = strings.TrimPrefix(g, "GRADE ")
	switch g {
	case "A", "B", "C":
		return g
	default:
		if g == "" {
			return "B"
		}
		return g
	}
}

func (s *EdgeServer) handleCostingFactoryContext(w http.ResponseWriter, r *http.Request) {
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

	ownedMachines := map[string]int{}
	totalMachines := 0
	if mRows, mErr := tx.QueryContext(ctx, `
		SELECT canonical_class, COUNT(*)::int
		FROM machine_roster
		WHERE tenant_id=$1 AND status IN ('ACTIVE','IDLE')
		GROUP BY canonical_class
		ORDER BY canonical_class`, tenant); mErr == nil {
		for mRows.Next() {
			var cls string
			var cnt int
			if mRows.Scan(&cls, &cnt) == nil && cls != "" && cnt > 0 {
				ownedMachines[cls] = cnt
				totalMachines += cnt
			}
		}
		mRows.Close()
	}

	poolOperators := map[string]int{}
	skills := map[string]int{}
	totalWorkers := 0
	if wRows, wErr := tx.QueryContext(ctx, `
		SELECT skill_grade, primary_skill
		FROM workers
		WHERE tenant_id=$1`, tenant); wErr == nil {
		for wRows.Next() {
			var grade, skill string
			if wRows.Scan(&grade, &skill) == nil {
				g := normalizeSkillGrade(grade)
				poolOperators[g]++
				totalWorkers++
				if sk := strings.TrimSpace(skill); sk != "" {
					skills[sk]++
				}
			}
		}
		wRows.Close()
	}

	_ = tx.Commit()
	dailyAvailMin := totalWorkers * 480
	if dailyAvailMin <= 0 {
		dailyAvailMin = 15000
	}
	docJSON(w, http.StatusOK, map[string]any{
		"owned_machines_by_type":  ownedMachines,
		"pool_operators_by_grade": poolOperators,
		"skills_by_primary":       skills,
		"total_machines":          totalMachines,
		"total_workers":           totalWorkers,
		"daily_available_minutes": dailyAvailMin,
	})
}
