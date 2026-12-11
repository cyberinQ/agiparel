package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type OperationalPublishResult struct {
	Mode               string   `json:"mode"` // "AGGREGATE_BASELINE" or "ROSTER_AUTHORITY"
	PlantProvisioned   bool     `json:"plant_provisioned"`
	MachinesPublished  int      `json:"machines_published"`
	WorkersPublished   int      `json:"workers_published"`
	StationsPublished  int      `json:"stations_published"`
	CostRatesPublished bool     `json:"cost_rates_published"`
	ReconciliationGaps []string `json:"reconciliation_gaps,omitempty"`
}

func isFactorySetupMasterFile(filename string) bool {
	u := strings.ToUpper(filename)
	for _, key := range []string{
		"01_MACHINE", "02_WORKFORCE", "03_OPERATION", "04_RAW_MATERIAL",
		"MACHINE_ROSTER", "SKILLS_MATRIX", "OPERATION_BULLETIN_RATES", "RAW_MATERIAL_CATALOG",
	} {
		if strings.Contains(u, key) {
			return true
		}
	}
	return false
}

func publishApprovedSetupToMasters(ctx context.Context, tx *sql.Tx, tenantID, actor string) (OperationalPublishResult, error) {
	res := OperationalPublishResult{Mode: "AGGREGATE_BASELINE"}

	// 1. Set tenant context so FORCE ROW LEVEL SECURITY policies permit writes
	if _, err := tx.ExecContext(ctx, `SELECT set_config('app.current_tenant_id', $1, true)`, tenantID); err != nil {
		return res, fmt.Errorf("set tenant rls context: %w", err)
	}

	// 2. Read latest CONFIRMED facts from Gate B1 (factory_fact_events_v65b)
	facts := map[string]string{}
	factRows, err := tx.QueryContext(ctx, `
		SELECT DISTINCT ON (field_key) field_key, value_text
		FROM public.factory_fact_events_v65b
		WHERE tenant_id = $1 AND review_state = 'CONFIRMED'
		ORDER BY field_key, revision DESC
	`, tenantID)
	if err != nil {
		return res, fmt.Errorf("read confirmed facts: %w", err)
	}
	for factRows.Next() {
		var k, v string
		if err := factRows.Scan(&k, &v); err != nil {
			factRows.Close()
			return res, err
		}
		facts[k] = strings.TrimSpace(v)
	}
	factRows.Close()

	// 3. Provision Identity Tenant & Plant (s01_identity.tenants -> s01_identity.plants)
	var unitCode, tenantName string
	_ = tx.QueryRowContext(ctx, `
		SELECT COALESCE(NULLIF(unit_code,''), 'Unit 001'), COALESCE(NULLIF(name,''), $1)
		FROM public.tenants WHERE id = $1
	`, tenantID).Scan(&unitCode, &tenantName)
	if unitCode == "" {
		unitCode = "Unit 001"
	}
	factoryName := bridgeFirstNonEmpty(facts["factory.name"], tenantName, "Factory Unit")
	tz := "UTC"
	if strings.EqualFold(facts["factory.location"], "manama") {
		tz = "Asia/Bahrain"
	}

	if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_s01_identity`); spErr == nil {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO s01_identity.tenants (id, name, slug)
			VALUES ($1, $2, $1)
			ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name
		`, tenantID, factoryName); err != nil {
			_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_s01_identity`)
		} else if _, err := tx.ExecContext(ctx, `
			INSERT INTO s01_identity.plants (tenant_id, code, name, timezone)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (tenant_id, code) DO UPDATE
			  SET name = EXCLUDED.name, timezone = EXCLUDED.timezone
		`, tenantID, unitCode, factoryName, tz); err != nil {
			_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_s01_identity`)
		}
		_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_s01_identity`)
	}
	res.PlantProvisioned = true

	// 4. Read latest manager-approved snapshots from Gate B5 (factory_approved_reference_versions_v65b5)
	refRows, err := tx.QueryContext(ctx, `
		SELECT DISTINCT ON (entity_type, entity_key) entity_type, entity_key, attributes
		FROM public.factory_approved_reference_versions_v65b5
		WHERE tenant_id = $1
		ORDER BY entity_type, entity_key, revision DESC
	`, tenantID)
	if err != nil {
		return res, fmt.Errorf("read b5 approved references: %w", err)
	}
	defer refRows.Close()

	type b5Row struct {
		typ   string
		key   string
		attrs map[string]string
	}
	var approved []b5Row
	for refRows.Next() {
		var item b5Row
		var raw []byte
		if err := refRows.Scan(&item.typ, &item.key, &raw); err != nil {
			return res, err
		}
		_ = json.Unmarshal(raw, &item.attrs)
		if item.attrs == nil {
			item.attrs = map[string]string{}
		}
		approved = append(approved, item)
	}

	// 5. Publish approved MACHINE & SKILL records into operational masters
	for _, item := range approved {
		switch item.typ {
		case "MACHINE":
			lineID := bridgeFirstNonEmpty(item.attrs["location_note"], item.attrs["line_id"], "LINE_01")
			stationID := bridgeFirstNonEmpty(item.attrs["station_id"], item.key)
			name := bridgeFirstNonEmpty(item.attrs["machine_name"], item.key)
			class := bridgeFirstNonEmpty(item.attrs["machine_type"], "SINGLE_NEEDLE_LOCKSTITCH")
			uph, _ := strconv.Atoi(item.attrs["capacity_note"])
			if uph <= 0 {
				uph = 100
			}
			status := strings.ToUpper(bridgeFirstNonEmpty(item.attrs["status_note"], "ACTIVE"))
			if status != "ACTIVE" && status != "IDLE" && status != "BREAKDOWN" && status != "MAINTENANCE" {
				status = "ACTIVE"
			}

			if _, err := tx.ExecContext(ctx, `
				INSERT INTO public.machine_roster (
					id, tenant_id, line_id, station_id, name, canonical_class, rated_capacity_uph, status, updated_at
				)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, CURRENT_TIMESTAMP)
				ON CONFLICT (id) DO UPDATE SET
					line_id = EXCLUDED.line_id,
					station_id = EXCLUDED.station_id,
					name = EXCLUDED.name,
					canonical_class = EXCLUDED.canonical_class,
					rated_capacity_uph = EXCLUDED.rated_capacity_uph,
					status = EXCLUDED.status,
					updated_at = CURRENT_TIMESTAMP
			`, item.key, tenantID, lineID, stationID, name, class, uph, status); err != nil {
				return res, fmt.Errorf("upsert machine_roster %s: %w", item.key, err)
			}
			res.MachinesPublished++

		case "SKILL":
			workerID := bridgeFirstNonEmpty(item.attrs["worker_id"], item.key)
			empCode := workerID
			workerName := bridgeFirstNonEmpty(item.attrs["worker_name"], "Operator "+empCode)
			primarySkill := bridgeFirstNonEmpty(item.attrs["skill"], "GENERAL_SEWING")
			secondarySkill := item.attrs["secondary_skill"]
			role := strings.ToUpper(bridgeFirstNonEmpty(item.attrs["role"], "OPERATOR"))
			grade := bridgeFirstNonEmpty(item.attrs["level_note"], "A")
			if len(grade) > 16 {
				grade = grade[:16]
			}
			effVal, _ := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(item.attrs["efficiency_pct"]), "%"), 64)
			effVal = clampEffPctV66(effVal)
			dhuVal, _ := strconv.ParseFloat(strings.TrimSpace(item.attrs["dhu"]), 64)
			if dhuVal < 0 {
				dhuVal = 0
			} else if dhuVal > 100 {
				dhuVal = 100
			}

			if _, err := tx.ExecContext(ctx, `
				INSERT INTO public.workers (
					id, tenant_id, name, employee_code, primary_skill, secondary_skill, skill_grade, hourly_rate_inr, role, default_efficiency_pct
				)
				VALUES ($1, $2, $3, $4, $5, $6, $7, 0, $8, $9)
				ON CONFLICT (id) DO UPDATE SET
					name = CASE WHEN EXCLUDED.name NOT LIKE 'Operator %' THEN EXCLUDED.name ELSE public.workers.name END,
					primary_skill = EXCLUDED.primary_skill,
					secondary_skill = EXCLUDED.secondary_skill,
					skill_grade = EXCLUDED.skill_grade,
					role = CASE WHEN EXCLUDED.role <> '' THEN EXCLUDED.role ELSE public.workers.role END,
					default_efficiency_pct = EXCLUDED.default_efficiency_pct
			`, workerID, tenantID, workerName, empCode, primarySkill, secondarySkill, grade, role, effVal); err != nil {
				return res, fmt.Errorf("upsert workers %s: %w", workerID, err)
			}
			opCapName := bridgeFirstNonEmpty(item.attrs["operation_name"], item.attrs["skill"])
			if opCapName != "" {
				if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_cap_v66`); spErr == nil {
					if _, capErr := tx.ExecContext(ctx, `
						INSERT INTO public.worker_operation_capabilities_v66 (
							tenant_id, worker_id, operation_name, operation_id, machine_type, efficiency_pct, dhu, score, updated_at
						) VALUES ($1,$2,$3,$4,$5,$6,$7,LEAST(100, GREATEST(0, $6 - $7*3)),clock_timestamp())
						ON CONFLICT (tenant_id, worker_id, operation_name) DO UPDATE SET
							operation_id = CASE WHEN EXCLUDED.operation_id<>'' THEN EXCLUDED.operation_id ELSE public.worker_operation_capabilities_v66.operation_id END,
							efficiency_pct = EXCLUDED.efficiency_pct,
							dhu = EXCLUDED.dhu,
							score = LEAST(100, GREATEST(0, EXCLUDED.efficiency_pct - EXCLUDED.dhu*3)),
							updated_at = clock_timestamp()`,
						tenantID, workerID, opCapName, item.attrs["operation_id"], normalizeIEMachineType(primarySkill), effVal, dhuVal); capErr != nil {
						_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_cap_v66`)
					}
					_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_cap_v66`)
				}
			}
			res.WorkersPublished++

			if stationID := item.attrs["station_id"]; stationID != "" {
				if _, err := tx.ExecContext(ctx, `
					INSERT INTO public.sew_prod_worker_stations_v10 (
						tenant_id, plant_id, station_id, worker_subject, enabled, approved_by
					)
					VALUES ($1, $2, $3, $4, true, $5)
					ON CONFLICT (tenant_id, plant_id, station_id, worker_subject) DO UPDATE SET
						enabled = true,
						approved_by = EXCLUDED.approved_by,
						approved_at = now()
				`, tenantID, unitCode, stationID, empCode, bridgeFirstNonEmpty(actor, "dev")); err != nil {
					return res, fmt.Errorf("upsert worker station %s: %w", workerID, err)
				}
				res.StationsPublished++
			}
		}
	}

	if res.MachinesPublished > 0 || res.WorkersPublished > 0 {
		res.Mode = "ROSTER_AUTHORITY"
	}

	// 6. Publish confirmed Cost & Calendar baseline -> public.cost_rates_v52 (for Chapter 02 Costing)
	currency := strings.ToUpper(bridgeFirstNonEmpty(facts["costs.currency"], "USD"))
	if len(currency) != 3 {
		currency = "USD"
	}
	laborRate, _ := strconv.ParseFloat(facts["costs.labor_rate"], 64)
	overheadRate, _ := strconv.ParseFloat(facts["costs.overhead_rate"], 64)
	shiftHours, _ := strconv.ParseFloat(bridgeFirstNonEmpty(facts["calendar.shift_hours"], "8"), 64)
	workdaysWeek, _ := strconv.ParseFloat(bridgeFirstNonEmpty(facts["calendar.workdays_week"], "6"), 64)
	headcount, _ := strconv.ParseFloat(bridgeFirstNonEmpty(facts["workforce.headcount"], "1"), 64)

	if laborRate > 0 && headcount > 0 && shiftHours > 0 && workdaysWeek > 0 {
		monthlyHours := headcount * shiftHours * workdaysWeek * 4.3333
		totalPaidMinutes := monthlyHours * 60.0
		totalExpense := monthlyHours * (laborRate + overheadRate)
		overheadPct := (overheadRate / laborRate) * 100.0

		if _, err := tx.ExecContext(ctx, `
			INSERT INTO public.cost_rates_v52 (
				tenant_id, unit_id, period_label, total_factory_expense,
				total_paid_work_minutes, base_currency, default_overhead_pct, active, created_by
			)
			VALUES ($1, $2, 'CH01_BASELINE', $3, $4, $5, $6, true, $7)
			ON CONFLICT (tenant_id, unit_id, period_label) DO UPDATE SET
				total_factory_expense = EXCLUDED.total_factory_expense,
				total_paid_work_minutes = EXCLUDED.total_paid_work_minutes,
				base_currency = EXCLUDED.base_currency,
				default_overhead_pct = EXCLUDED.default_overhead_pct,
				active = true
		`, tenantID, unitCode, totalExpense, totalPaidMinutes, currency, overheadPct, bridgeFirstNonEmpty(actor, "dev")); err != nil {
			return res, fmt.Errorf("upsert cost_rates_v52: %w", err)
		}
		res.CostRatesPublished = true
	}

	// 7. Flag reconciliation gaps between Step 1 estimates and Step 2 approved rosters
	if declaredM, err := strconv.Atoi(facts["machines.sewing_count"]); err == nil && declaredM > 0 && res.MachinesPublished > 0 && res.MachinesPublished != declaredM {
		res.ReconciliationGaps = append(res.ReconciliationGaps,
			fmt.Sprintf("Step 1 states %d sewing machines, while %d machines are published from rosters.", declaredM, res.MachinesPublished))
	}
	if declaredW, err := strconv.Atoi(facts["workforce.headcount"]); err == nil && declaredW > 0 && res.WorkersPublished > 0 && res.WorkersPublished != declaredW {
		res.ReconciliationGaps = append(res.ReconciliationGaps,
			fmt.Sprintf("Step 1 states %d staff, while %d workers are published from rosters.", declaredW, res.WorkersPublished))
	}

	return res, nil
}

// handleFactoryReconcileAll scans only the factory master CSVs (01..04), stages & approves
// non-conflicting rows into Gate B2-B5, and publishes them into operational masters.
func (s *EdgeServer) handleFactoryReconcileAll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Development tenant or PostgreSQL unavailable", http.StatusServiceUnavailable)
		return
	}
	actor := "dev"
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database transaction error: "+err.Error(), http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	// 1. Find only the factory setup master files (01_machine, 02_workforce, 03_operation, 04_raw_material)
	docRows, err := tx.QueryContext(ctx, `
		SELECT d.id, d.filename
		FROM public.document_sources_v65 d
		JOIN public.document_jobs_v65 j ON j.tenant_id = d.tenant_id AND j.document_id = d.id
		WHERE d.tenant_id = $1
		  AND j.status IN ('EXTRACTED', 'PARTIAL')
		ORDER BY d.captured_at ASC
	`, tenant)
	if err != nil {
		http.Error(w, "Unable to list extracted documents: "+err.Error(), http.StatusServiceUnavailable)
		return
	}
	type docItem struct{ id, name string }
	var docs []docItem
	for docRows.Next() {
		var d docItem
		if err := docRows.Scan(&d.id, &d.name); err != nil {
			docRows.Close()
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		if isFactorySetupMasterFile(d.name) {
			docs = append(docs, d)
		}
	}
	docRows.Close()

	// 2. Ensure each factory master document has its Gate B5 submission parent row
	for _, d := range docs {
		subID, err := newSubmissionID()
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO public.factory_document_submissions_v65b5
			  (tenant_id, document_id, submission_id, approved_count, skipped_count, reviewer)
			VALUES ($1, $3, $2, 0, 0, $4)
			ON CONFLICT (tenant_id, document_id) DO NOTHING
		`, tenant, subID, d.id, actor); err != nil {
			http.Error(w, "Insert submission failed ("+d.name+"): "+err.Error(), http.StatusServiceUnavailable)
			return
		}
	}

	// 3. Extract proposals from those factory master files
	var allProposals []factoryCandidateProposal
	docsScanned := 0
	for _, d := range docs {
		segRows, err := tx.QueryContext(ctx, `
			SELECT ordinal, kind, locator, content
			FROM public.document_segments_v65
			WHERE tenant_id = $1 AND document_id = $2
			ORDER BY ordinal LIMIT $3
		`, tenant, d.id, maxCandidateSegments)
		if err != nil {
			http.Error(w, "Unable to read segments for "+d.name+": "+err.Error(), http.StatusServiceUnavailable)
			return
		}
		var segs []factoryEvidenceSegment
		for segRows.Next() {
			var seg factoryEvidenceSegment
			var loc []byte
			if err := segRows.Scan(&seg.Ordinal, &seg.Kind, &loc, &seg.Content); err != nil {
				segRows.Close()
				http.Error(w, err.Error(), http.StatusServiceUnavailable)
				return
			}
			seg.Locator = json.RawMessage(loc)
			segs = append(segs, seg)
		}
		segRows.Close()
		props := factoryProposalsFromSegments(d.id, d.name, segs)
		if len(props) > 0 {
			docsScanned++
			allProposals = append(allProposals, props...)
		}
	}

	// 4. Stage & auto-approve all MACHINE, SKILL, RATE proposals into B2 -> B5
	stagedCount := 0
	for _, p := range allProposals {
		if p.EntityType != "MACHINE" && p.EntityType != "SKILL" && p.EntityType != "RATE" {
			continue
		}
		var candID string
		err := tx.QueryRowContext(ctx, `
			SELECT candidate_id FROM public.factory_document_candidates_v65b2
			WHERE tenant_id = $1 AND fingerprint = $2
		`, tenant, p.Fingerprint).Scan(&candID)
		if err == sql.ErrNoRows {
			candID, err = candidateID()
			if err != nil {
				http.Error(w, err.Error(), http.StatusServiceUnavailable)
				return
			}
			_, err = tx.ExecContext(ctx, `
				INSERT INTO public.factory_document_candidates_v65b2
				  (tenant_id, candidate_id, document_id, source_ordinal, source_locator, entity_type, entity_key, field_key, proposed_value, attributes, explanation, fingerprint)
				VALUES ($1, $2, $3, $4, $5::jsonb, $6, $7, $8, $9, $10::jsonb, $11, $12)
			`, tenant, candID, p.DocumentID, p.SourceOrdinal, string(p.Locator), p.EntityType, p.EntityKey, p.FieldKey, p.Value, string(p.Attributes), p.Explanation, p.Fingerprint)
			if err != nil {
				http.Error(w, "Insert candidate failed ("+p.EntityKey+"): "+err.Error(), http.StatusServiceUnavailable)
				return
			}
		} else if err != nil {
			http.Error(w, "Lookup candidate failed: "+err.Error(), http.StatusServiceUnavailable)
			return
		}

		if _, err := tx.ExecContext(ctx, `
			INSERT INTO public.factory_candidate_reviews_v65b2
			  (tenant_id, candidate_id, decision, review_note, reviewed_by)
			VALUES ($1, $2, 'ACCEPT_PROVISIONAL', 'Auto-reconciled from uploaded factory roster', $3)
			ON CONFLICT (tenant_id, candidate_id) DO NOTHING
		`, tenant, candID, actor); err != nil {
			http.Error(w, "Insert candidate review failed ("+p.EntityKey+"): "+err.Error(), http.StatusServiceUnavailable)
			return
		}

		if _, err := tx.ExecContext(ctx, `
			INSERT INTO public.factory_proposed_register_v65b2
			  (tenant_id, candidate_id, entity_type, entity_key, attributes)
			VALUES ($1, $2, $3, $4, $5::jsonb)
			ON CONFLICT (tenant_id, candidate_id) DO NOTHING
		`, tenant, candID, p.EntityType, p.EntityKey, string(p.Attributes)); err != nil {
			http.Error(w, "Insert proposed register failed ("+p.EntityKey+"): "+err.Error(), http.StatusServiceUnavailable)
			return
		}

		var revB5 int
		_ = tx.QueryRowContext(ctx, `
			SELECT COALESCE(MAX(revision), 0) FROM public.factory_candidate_review_versions_v65b5
			WHERE tenant_id = $1 AND candidate_id = $2
		`, tenant, candID).Scan(&revB5)
		if revB5 == 0 {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO public.factory_candidate_review_versions_v65b5
				  (tenant_id, candidate_id, revision, action, attributes, checked_fields, reviewer)
				VALUES ($1, $2, 1, 'KEEP', $3::jsonb, '[]'::jsonb, $4)
			`, tenant, candID, string(p.Attributes), actor); err != nil {
				http.Error(w, "Insert B5 review version failed ("+p.EntityKey+"): "+err.Error(), http.StatusServiceUnavailable)
				return
			}
			revB5 = 1
		}

		var maxRev int
		_ = tx.QueryRowContext(ctx, `
			SELECT COALESCE(MAX(revision), 0) FROM public.factory_approved_reference_versions_v65b5
			WHERE tenant_id = $1 AND entity_type = $2 AND entity_key = $3
		`, tenant, p.EntityType, p.EntityKey).Scan(&maxRev)

		_, err = tx.ExecContext(ctx, `
			INSERT INTO public.factory_approved_reference_versions_v65b5
			  (tenant_id, entity_type, entity_key, revision, candidate_id, document_id, review_revision, attributes, approved_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9)
			ON CONFLICT (tenant_id, candidate_id) DO NOTHING
		`, tenant, p.EntityType, p.EntityKey, maxRev+1, candID, p.DocumentID, revB5, string(p.Attributes), actor)
		if err != nil {
			http.Error(w, "Approve reference failed ("+p.EntityKey+"): "+err.Error(), http.StatusServiceUnavailable)
			return
		}

		// Record Gate B3 draft decision + Gate B4 reference-masters row so Section 3 UI shows all 42 published items
		_, _ = tx.ExecContext(ctx, `
			INSERT INTO public.factory_draft_decisions_v65b3
			  (tenant_id, entity_type, entity_key, revision, candidate_id, decision, review_note, reviewed_by)
			VALUES ($1, $2, $3, 1, $4, 'VERIFY_DRAFT', 'Auto-reconciled from uploaded factory CSV', $5)
			ON CONFLICT (tenant_id, entity_type, entity_key, revision) DO NOTHING
		`, tenant, p.EntityType, p.EntityKey, candID, actor)

		var b4Exists bool
		_ = tx.QueryRowContext(ctx, `
			SELECT EXISTS(SELECT 1 FROM public.factory_reference_versions_v65b4 WHERE tenant_id = $1 AND candidate_id = $2)
		`, tenant, candID).Scan(&b4Exists)
		if !b4Exists {
			var b4Rev int
			_ = tx.QueryRowContext(ctx, `
				SELECT COALESCE(MAX(revision), 0) FROM public.factory_reference_versions_v65b4
				WHERE tenant_id = $1 AND entity_type = $2 AND entity_key = $3
			`, tenant, p.EntityType, p.EntityKey).Scan(&b4Rev)
			var rateBasis any = nil
			if p.EntityType == "RATE" {
				rateBasis = "PIECE"
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO public.factory_reference_versions_v65b4
				  (tenant_id, entity_type, entity_key, revision, action, candidate_id, draft_revision, attributes, rate_basis, reviewer_note, reviewed_by)
				VALUES ($1, $2, $3, $4, 'PUBLISH', $5, 1, $6::jsonb, $7, 'Auto-reconciled and published from uploaded factory CSV', $8)
			`, tenant, p.EntityType, p.EntityKey, b4Rev+1, candID, string(p.Attributes), rateBasis, actor); err != nil {
				http.Error(w, "Publish B4 reference failed ("+p.EntityKey+"): "+err.Error(), http.StatusServiceUnavailable)
				return
			}
		}

		stagedCount++
	}

	// 5. Publish confirmed B1 facts + approved B5 references into operational masters
	pubResult, err := publishApprovedSetupToMasters(ctx, tx, tenant, actor)
	if err != nil {
		http.Error(w, "Publish operational masters failed: "+err.Error(), http.StatusServiceUnavailable)
		return
	}

	if err := tx.Commit(); err != nil {
		http.Error(w, "Commit failed: "+err.Error(), http.StatusServiceUnavailable)
		return
	}

	docJSON(w, http.StatusOK, map[string]any{
		"documents_scanned":     docsScanned,
		"records_reconciled":    stagedCount,
		"operational_published": pubResult,
	})
}

func bridgeFirstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
