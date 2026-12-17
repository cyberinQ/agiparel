// Author: Sunil Jain, CyberinQ LLC
// Operation Bulletin PRD v70: All 13 Soft-Deactivate Master Data APIs, Multi-Factory Scoping,
// Cutting Allowed Part-Join Registry, DB-Persisted IE Settings, and Pure-Go .xlsx Bulk Importer/Template Generator.
package main

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// parseXLSXColIndexV70 converts an Excel cell reference like "C12" or "AB4" into 0-based column index.
func parseXLSXColIndexV70(cellRef string) int {
	col := 0
	found := false
	for i := 0; i < len(cellRef); i++ {
		ch := cellRef[i]
		if ch >= 'A' && ch <= 'Z' {
			col = col*26 + int(ch-'A'+1)
			found = true
		} else if ch >= 'a' && ch <= 'z' {
			col = col*26 + int(ch-'a'+1)
			found = true
		} else {
			break
		}
	}
	if !found || col <= 0 {
		return -1
	}
	return col - 1
}

// parseXLSXRowsV70 parses the first worksheet of any standard OOXML .xlsx file (supporting sharedStrings,
// inlineStr, boolean, and raw numeric/string <v> cells, plus sparse cell column positioning).
func parseXLSXRowsV70(data []byte) ([][]string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("invalid .xlsx zip archive: %w", err)
	}

	var sharedBytes, sheetBytes []byte
	for _, f := range zr.File {
		switch {
		case strings.EqualFold(f.Name, "xl/sharedStrings.xml"):
			rc, oErr := f.Open()
			if oErr == nil {
				sharedBytes, _ = io.ReadAll(io.LimitReader(rc, 16<<20))
				_ = rc.Close()
			}
		case strings.EqualFold(f.Name, "xl/worksheets/sheet1.xml") || (sheetBytes == nil && strings.HasPrefix(strings.ToLower(f.Name), "xl/worksheets/sheet") && strings.HasSuffix(strings.ToLower(f.Name), ".xml")):
			rc, oErr := f.Open()
			if oErr == nil {
				sheetBytes, _ = io.ReadAll(io.LimitReader(rc, 16<<20))
				_ = rc.Close()
			}
		}
	}
	if len(sheetBytes) == 0 {
		return nil, fmt.Errorf("no worksheet xml found in .xlsx")
	}

	sharedStrings := make([]string, 0)
	if len(sharedBytes) > 0 {
		type xmlSI struct {
			T []string `xml:"t"`
			R []struct {
				T string `xml:"t"`
			} `xml:"r"`
		}
		var sst struct {
			SI []xmlSI `xml:"si"`
		}
		if xml.Unmarshal(sharedBytes, &sst) == nil {
			for _, item := range sst.SI {
				if len(item.R) > 0 {
					var sb strings.Builder
					for _, r := range item.R {
						sb.WriteString(r.T)
					}
					sharedStrings = append(sharedStrings, sb.String())
				} else {
					sharedStrings = append(sharedStrings, strings.Join(item.T, ""))
				}
			}
		}
	}

	type xmlCell struct {
		Ref  string `xml:"r,attr"`
		Type string `xml:"t,attr"`
		V    string `xml:"v"`
		IS   struct {
			T []string `xml:"t"`
			R []struct {
				T string `xml:"t"`
			} `xml:"r"`
		} `xml:"is"`
	}
	type xmlRow struct {
		Cells []xmlCell `xml:"c"`
	}
	var ws struct {
		Rows []xmlRow `xml:"sheetData>row"`
	}
	if err := xml.Unmarshal(sheetBytes, &ws); err != nil {
		return nil, fmt.Errorf("failed to parse worksheet xml: %w", err)
	}

	rows := make([][]string, 0, len(ws.Rows))
	for _, r := range ws.Rows {
		if len(r.Cells) == 0 {
			continue
		}
		maxCol := 0
		valsByCol := map[int]string{}
		nextCol := 0
		for _, c := range r.Cells {
			colIdx := parseXLSXColIndexV70(c.Ref)
			if colIdx < 0 {
				colIdx = nextCol
			}
			nextCol = colIdx + 1
			if colIdx > maxCol {
				maxCol = colIdx
			}
			val := ""
			switch c.Type {
			case "s":
				if idx, pErr := strconv.Atoi(strings.TrimSpace(c.V)); pErr == nil && idx >= 0 && idx < len(sharedStrings) {
					val = sharedStrings[idx]
				}
			case "inlineStr":
				if len(c.IS.R) > 0 {
					var sb strings.Builder
					for _, rt := range c.IS.R {
						sb.WriteString(rt.T)
					}
					val = sb.String()
				} else {
					val = strings.Join(c.IS.T, "")
				}
			case "b":
				if strings.TrimSpace(c.V) == "1" {
					val = "true"
				} else {
					val = "false"
				}
			default:
				val = c.V
			}
			valsByCol[colIdx] = strings.TrimSpace(val)
		}
		rowSlice := make([]string, maxCol+1)
		nonEmpty := false
		for i := 0; i <= maxCol; i++ {
			rowSlice[i] = valsByCol[i]
			if rowSlice[i] != "" {
				nonEmpty = true
			}
		}
		if nonEmpty {
			rows = append(rows, rowSlice)
		}
	}
	return rows, nil
}

// isMasterRecordUsedInAnyBulletinV70 checks whether a resource/master identifier is referenced by any bulletin.
func isMasterRecordUsedInAnyBulletinV70(ctx context.Context, tx *sql.Tx, tenant, kind, recordID string) bool {
	id := strings.TrimSpace(recordID)
	if id == "" || tx == nil {
		return false
	}
	var cnt int
	switch kind {
	case "lines":
		_ = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM public.operation_bulletins_v59 WHERE tenant_id=$1 AND (UPPER(line_id)=UPPER($2) OR line_plans::text ILIKE '%' || $2 || '%')`, tenant, id).Scan(&cnt)
	case "product-types":
		_ = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM public.operation_bulletins_v59 WHERE tenant_id=$1 AND UPPER(product_type_id)=UPPER($2)`, tenant, id).Scan(&cnt)
	default:
		_ = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM public.operation_bulletins_v59 WHERE tenant_id=$1 AND operations::text ILIKE '%' || $2 || '%'`, tenant, id).Scan(&cnt)
	}
	return cnt > 0
}

// handleOBMastersRouterV70 routes /api/v1/ob/masters/{kind}
// Supported kinds:
//
//	factories, lines, product-types, sections, operations, machine-types,
//	machines, operators, operator-efficiency, readers, holidays, tags,
//	fault-types, settings, allowed-joins, import-xlsx
func (s *EdgeServer) handleOBMastersRouterV70(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/ob/masters")
	kind := strings.ToLower(strings.Trim(path, "/"))
	if kind == "" {
		kind = strings.ToLower(strings.TrimSpace(r.URL.Query().Get("kind")))
	}
	if kind == "import-xlsx" {
		s.handleOBMasterImportXLSXV70(w, r)
		return
	}
	if r.Method == http.MethodDelete {
		http.Error(w, "ERR_HARD_DELETE_FORBIDDEN: No master record can be deleted once created or used in any bulletin. Use PATCH with {\"active\": false} to deactivate.", http.StatusMethodNotAllowed)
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

	caller := resolveOBUserPrincipalV70(ctx, tx, r, tenant, "")
	if !caller.Active {
		http.Error(w, "ERR_USER_INACTIVE: caller account is inactive", http.StatusForbidden)
		return
	}
	factoryID := resolveRequestedFactoryIDV70(r, "")
	if kind != "factories" && !caller.HasFactoryAccess(factoryID) {
		http.Error(w, "ERR_FACTORY_FORBIDDEN: caller does not have access to factory "+factoryID, http.StatusForbidden)
		return
	}

	// Enforce strict PRD Role-Based Write Permissions on POST / PATCH
	if r.Method == http.MethodPost || r.Method == http.MethodPatch {
		switch kind {
		case "factories":
			if !caller.CanManageUsersAndFactories() {
				http.Error(w, "ERR_RBAC_FORBIDDEN: Only SYSTEM_ADMIN can add or edit factories.", http.StatusForbidden)
				return
			}
		case "tags", "allowed-joins":
			if !caller.CanMapCuttingTags() {
				http.Error(w, "ERR_RBAC_FORBIDDEN: Only CUTTING (or IE) role can map tags and allowed part joins.", http.StatusForbidden)
				return
			}
		default:
			if !caller.CanManageIEMasters() {
				http.Error(w, "ERR_RBAC_FORBIDDEN: Only Industrial Engineer (IE) can add, edit, or deactivate master data.", http.StatusForbidden)
				return
			}
		}
	}

	search := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	includeInactive := strings.EqualFold(r.URL.Query().Get("include_inactive"), "true")

	switch kind {
	case "", "summary":
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		counts := map[string]int{}
		countQueries := map[string]string{
			"factories":           `SELECT COUNT(*) FROM public.ob_factories_v70 WHERE tenant_id=$1 AND active=true`,
			"lines":               `SELECT COUNT(*) FROM public.ob_lines_v70 WHERE tenant_id=$1 AND factory_id=$2 AND active=true`,
			"product_types":       `SELECT COUNT(*) FROM public.ob_product_types_v70 WHERE tenant_id=$1 AND factory_id=$2 AND active=true`,
			"sections":            `SELECT COUNT(*) FROM public.ob_sections_v70 WHERE tenant_id=$1 AND factory_id=$2 AND active=true`,
			"operations":          `SELECT COUNT(*) FROM public.ob_master_operations_v61 WHERE tenant_id=$1 AND active=true`,
			"machine_types":       `SELECT COUNT(*) FROM public.ob_machine_types_v70 WHERE tenant_id=$1 AND factory_id=$2 AND active=true`,
			"machines":            `SELECT COUNT(*) FROM public.machine_roster WHERE tenant_id=$1 AND COALESCE(active, true)=true`,
			"operators":           `SELECT COUNT(*) FROM public.workers WHERE tenant_id=$1 AND COALESCE(active, true)=true`,
			"operator_efficiency": `SELECT COUNT(*) FROM public.operator_efficiency_summary_v65 WHERE tenant_id=$1 AND COALESCE(active, true)=true`,
			"readers":             `SELECT COUNT(*) FROM public.rfid_readers_v67 WHERE tenant_id=$1 AND COALESCE(active, true)=true`,
			"holidays":            `SELECT COUNT(*) FROM public.ob_holiday_calendar_v70 WHERE tenant_id=$1 AND factory_id=$2 AND active=true`,
			"tags":                `SELECT COUNT(*) FROM public.rfid_tag_lifecycle_v56 WHERE tenant_id=$1 AND COALESCE(active, true)=true`,
			"fault_types":         `SELECT COUNT(*) FROM public.ob_fault_types_v70 WHERE tenant_id=$1 AND factory_id=$2 AND active=true`,
			"allowed_joins":       `SELECT COUNT(*) FROM public.ob_allowed_joins_v70 WHERE tenant_id=$1 AND factory_id=$2 AND active=true`,
		}
		for k, sqlQ := range countQueries {
			var c int
			if strings.Contains(sqlQ, "$2") {
				_ = tx.QueryRowContext(ctx, sqlQ, tenant, factoryID).Scan(&c)
			} else {
				_ = tx.QueryRowContext(ctx, sqlQ, tenant).Scan(&c)
			}
			counts[k] = c
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"factory_id": factoryID, "counts": counts})

	case "factories":
		s.handleOBFactoriesMasterV70(ctx, tx, w, r, tenant, caller, search, includeInactive)
	case "lines":
		s.handleOBLinesMasterV70(ctx, tx, w, r, tenant, factoryID, caller, search, includeInactive)
	case "product-types":
		s.handleOBProductTypesMasterV70(ctx, tx, w, r, tenant, factoryID, caller, search, includeInactive)
	case "sections":
		s.handleOBSectionsMasterV70(ctx, tx, w, r, tenant, factoryID, caller, search, includeInactive)
	case "operations":
		s.handleOBOperationsMasterV70(ctx, tx, w, r, tenant, factoryID, caller, search, includeInactive)
	case "machine-types":
		s.handleOBMachineTypesMasterV70(ctx, tx, w, r, tenant, factoryID, caller, search, includeInactive)
	case "machines":
		s.handleOBMachinesMasterV70(ctx, tx, w, r, tenant, factoryID, caller, search, includeInactive)
	case "operators":
		s.handleOBOperatorsMasterV70(ctx, tx, w, r, tenant, factoryID, caller, search, includeInactive)
	case "operator-efficiency":
		s.handleOBOperatorEfficiencyMasterV70(ctx, tx, w, r, tenant, factoryID, caller, search, includeInactive)
	case "readers":
		s.handleOBReadersMasterV70(ctx, tx, w, r, tenant, factoryID, caller, search, includeInactive)
	case "holidays":
		s.handleOBHolidaysMasterV70(ctx, tx, w, r, tenant, factoryID, caller, search, includeInactive)
	case "tags":
		s.handleOBTagsMasterV70(ctx, tx, w, r, tenant, factoryID, caller, search, includeInactive)
	case "fault-types":
		s.handleOBFaultTypesMasterV70(ctx, tx, w, r, tenant, factoryID, caller, search, includeInactive)
	case "settings":
		s.handleOBIESettingsMasterV70(ctx, tx, w, r, tenant, factoryID, caller)
	case "allowed-joins":
		s.handleOBAllowedJoinsMasterV70(ctx, tx, w, r, tenant, factoryID, caller, search, includeInactive)
	default:
		http.Error(w, "Unknown OB master list: "+kind, http.StatusNotFound)
	}
}

func matchesSearchV70(search string, fields ...string) bool {
	if search == "" {
		return true
	}
	for _, f := range fields {
		if strings.Contains(strings.ToLower(f), search) {
			return true
		}
	}
	return false
}

func (s *EdgeServer) handleOBFactoriesMasterV70(ctx context.Context, tx *sql.Tx, w http.ResponseWriter, r *http.Request, tenant string, caller obUserPrincipalV70, search string, includeInactive bool) {
	switch r.Method {
	case http.MethodGet:
		rows, err := tx.QueryContext(ctx, `
			SELECT factory_id, name, address, timezone, active
			FROM public.ob_factories_v70
			WHERE tenant_id=$1 AND ($2 OR active=true)
			ORDER BY factory_id ASC`, tenant, includeInactive)
		if err != nil {
			http.Error(w, "Failed to query factories", http.StatusServiceUnavailable)
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var fid, name, addr, tz string
			var active bool
			if rows.Scan(&fid, &name, &addr, &tz, &active) == nil {
				if !caller.HasRole(OBRoleSystemAdmin) && !caller.HasFactoryAccess(fid) {
					continue
				}
				if !matchesSearchV70(search, fid, name, addr) {
					continue
				}
				items = append(items, map[string]any{"factory_id": fid, "name": name, "address": addr, "timezone": tz, "active": active})
			}
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"count": len(items), "items": items})

	case http.MethodPost, http.MethodPatch:
		var req struct {
			FactoryID string `json:"factory_id"`
			Name      string `json:"name"`
			Address   string `json:"address"`
			Timezone  string `json:"timezone"`
			Active    *bool  `json:"active"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.FactoryID) == "" {
			http.Error(w, "factory_id is required", http.StatusBadRequest)
			return
		}
		fid := normalizeFactoryIDV70(req.FactoryID)
		active := true
		if req.Active != nil {
			active = *req.Active
		}
		if r.Method == http.MethodPatch && strings.TrimSpace(req.Name) == "" {
			_, _ = tx.ExecContext(ctx, `UPDATE public.ob_factories_v70 SET active=$3, updated_at=clock_timestamp() WHERE tenant_id=$1 AND factory_id=$2`, tenant, fid, active)
		} else {
			tz := strings.TrimSpace(req.Timezone)
			if tz == "" {
				tz = "Asia/Kolkata"
			}
			nm := strings.TrimSpace(req.Name)
			if nm == "" {
				nm = fid
			}
			_, _ = tx.ExecContext(ctx, `
				INSERT INTO public.ob_factories_v70 (tenant_id, factory_id, name, address, timezone, active, updated_at)
				VALUES ($1, $2, $3, $4, $5, $6, clock_timestamp())
				ON CONFLICT (tenant_id, factory_id) DO UPDATE SET
					name=EXCLUDED.name, address=EXCLUDED.address, timezone=EXCLUDED.timezone, active=EXCLUDED.active, updated_at=clock_timestamp()`,
				tenant, fid, nm, strings.TrimSpace(req.Address), tz, active)
		}
		appendOBAuditTrailTxV70(ctx, tx, tenant, fid, "", "FACTORY", fid, "EDIT", caller.UserID, caller.Roles, nil, req, "")
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"status": "saved", "factory_id": fid, "active": active})
	}
}

func (s *EdgeServer) handleOBLinesMasterV70(ctx context.Context, tx *sql.Tx, w http.ResponseWriter, r *http.Request, tenant, factoryID string, caller obUserPrincipalV70, search string, includeInactive bool) {
	switch r.Method {
	case http.MethodGet:
		rows, err := tx.QueryContext(ctx, `
			SELECT line_id, name, workstation_count, default_working_hours::double precision, notes, active
			FROM public.ob_lines_v70
			WHERE tenant_id=$1 AND factory_id=$2 AND ($3 OR active=true)
			ORDER BY line_id ASC`, tenant, factoryID, includeInactive)
		if err != nil {
			http.Error(w, "Failed to query lines", http.StatusServiceUnavailable)
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var lid, name, notes string
			var ws int
			var hrs float64
			var active bool
			if rows.Scan(&lid, &name, &ws, &hrs, &notes, &active) == nil {
				if !matchesSearchV70(search, lid, name, notes) {
					continue
				}
				items = append(items, map[string]any{
					"line_id": lid, "name": name, "workstation_count": ws,
					"default_working_hours": hrs, "notes": notes, "active": active,
					"used_in_bulletin": isMasterRecordUsedInAnyBulletinV70(ctx, tx, tenant, "lines", lid),
				})
			}
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"count": len(items), "factory_id": factoryID, "items": items})

	case http.MethodPost, http.MethodPatch:
		var req struct {
			LineID              string  `json:"line_id"`
			Name                string  `json:"name"`
			WorkstationCount    int     `json:"workstation_count"`
			DefaultWorkingHours float64 `json:"default_working_hours"`
			Notes               string  `json:"notes"`
			Active              *bool   `json:"active"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.LineID) == "" {
			http.Error(w, "line_id is required", http.StatusBadRequest)
			return
		}
		lid := strings.ToUpper(strings.TrimSpace(req.LineID))
		active := true
		if req.Active != nil {
			active = *req.Active
		}
		if r.Method == http.MethodPatch && strings.TrimSpace(req.Name) == "" {
			_, _ = tx.ExecContext(ctx, `UPDATE public.ob_lines_v70 SET active=$4, updated_by=$5, updated_at=clock_timestamp() WHERE tenant_id=$1 AND factory_id=$2 AND line_id=$3`, tenant, factoryID, lid, active, caller.UserID)
		} else {
			ws := req.WorkstationCount
			if ws <= 0 {
				ws = 36
			}
			hrs := req.DefaultWorkingHours
			if hrs <= 0 || hrs > 24 {
				hrs = 8.0
			}
			nm := strings.TrimSpace(req.Name)
			if nm == "" {
				nm = lid
			}
			_, _ = tx.ExecContext(ctx, `
				INSERT INTO public.ob_lines_v70 (tenant_id, factory_id, line_id, name, workstation_count, default_working_hours, notes, active, updated_by, updated_at)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, clock_timestamp())
				ON CONFLICT (tenant_id, factory_id, line_id) DO UPDATE SET
					name=EXCLUDED.name, workstation_count=EXCLUDED.workstation_count,
					default_working_hours=EXCLUDED.default_working_hours, notes=EXCLUDED.notes,
					active=EXCLUDED.active, updated_by=EXCLUDED.updated_by, updated_at=clock_timestamp()`,
				tenant, factoryID, lid, nm, ws, hrs, strings.TrimSpace(req.Notes), active, caller.UserID)
		}
		act := "EDIT"
		if !active {
			act = "DEACTIVATE"
		}
		appendOBAuditTrailTxV70(ctx, tx, tenant, factoryID, "", "LINE", lid, act, caller.UserID, caller.Roles, nil, req, "")
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"status": "saved", "line_id": lid, "active": active})
	}
}

func (s *EdgeServer) handleOBProductTypesMasterV70(ctx context.Context, tx *sql.Tx, w http.ResponseWriter, r *http.Request, tenant, factoryID string, caller obUserPrincipalV70, search string, includeInactive bool) {
	switch r.Method {
	case http.MethodGet:
		rows, err := tx.QueryContext(ctx, `
			SELECT product_type_id, name, description, active
			FROM public.ob_product_types_v70
			WHERE tenant_id=$1 AND factory_id=$2 AND ($3 OR active=true)
			ORDER BY product_type_id ASC`, tenant, factoryID, includeInactive)
		if err != nil {
			http.Error(w, "Failed to query product types", http.StatusServiceUnavailable)
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var pid, name, desc string
			var active bool
			if rows.Scan(&pid, &name, &desc, &active) == nil && matchesSearchV70(search, pid, name, desc) {
				items = append(items, map[string]any{"product_type_id": pid, "name": name, "description": desc, "active": active})
			}
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"count": len(items), "factory_id": factoryID, "items": items})

	case http.MethodPost, http.MethodPatch:
		var req struct {
			ProductTypeID string `json:"product_type_id"`
			Name          string `json:"name"`
			Description   string `json:"description"`
			Active        *bool  `json:"active"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.ProductTypeID) == "" {
			http.Error(w, "product_type_id is required", http.StatusBadRequest)
			return
		}
		pid := strings.ToUpper(strings.TrimSpace(req.ProductTypeID))
		active := true
		if req.Active != nil {
			active = *req.Active
		}
		if r.Method == http.MethodPatch && strings.TrimSpace(req.Name) == "" {
			_, _ = tx.ExecContext(ctx, `UPDATE public.ob_product_types_v70 SET active=$4, updated_by=$5, updated_at=clock_timestamp() WHERE tenant_id=$1 AND factory_id=$2 AND product_type_id=$3`, tenant, factoryID, pid, active, caller.UserID)
		} else {
			nm := strings.TrimSpace(req.Name)
			if nm == "" {
				nm = pid
			}
			_, _ = tx.ExecContext(ctx, `
				INSERT INTO public.ob_product_types_v70 (tenant_id, factory_id, product_type_id, name, description, active, updated_by, updated_at)
				VALUES ($1, $2, $3, $4, $5, $6, $7, clock_timestamp())
				ON CONFLICT (tenant_id, factory_id, product_type_id) DO UPDATE SET
					name=EXCLUDED.name, description=EXCLUDED.description, active=EXCLUDED.active, updated_by=EXCLUDED.updated_by, updated_at=clock_timestamp()`,
				tenant, factoryID, pid, nm, strings.TrimSpace(req.Description), active, caller.UserID)
		}
		appendOBAuditTrailTxV70(ctx, tx, tenant, factoryID, "", "PRODUCT_TYPE", pid, "EDIT", caller.UserID, caller.Roles, nil, req, "")
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"status": "saved", "product_type_id": pid, "active": active})
	}
}

func (s *EdgeServer) handleOBSectionsMasterV70(ctx context.Context, tx *sql.Tx, w http.ResponseWriter, r *http.Request, tenant, factoryID string, caller obUserPrincipalV70, search string, includeInactive bool) {
	switch r.Method {
	case http.MethodGet:
		rows, err := tx.QueryContext(ctx, `
			SELECT section_id, name, stage_order, active
			FROM public.ob_sections_v70
			WHERE tenant_id=$1 AND factory_id=$2 AND ($3 OR active=true)
			ORDER BY stage_order ASC, section_id ASC`, tenant, factoryID, includeInactive)
		if err != nil {
			http.Error(w, "Failed to query sections", http.StatusServiceUnavailable)
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var sid, name string
			var ord int
			var active bool
			if rows.Scan(&sid, &name, &ord, &active) == nil && matchesSearchV70(search, sid, name) {
				items = append(items, map[string]any{"section_id": sid, "name": name, "stage_order": ord, "active": active})
			}
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"count": len(items), "factory_id": factoryID, "items": items})

	case http.MethodPost, http.MethodPatch:
		var req struct {
			SectionID  string `json:"section_id"`
			Name       string `json:"name"`
			StageOrder int    `json:"stage_order"`
			Active     *bool  `json:"active"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.SectionID) == "" {
			http.Error(w, "section_id is required", http.StatusBadRequest)
			return
		}
		sid := strings.ToUpper(strings.TrimSpace(req.SectionID))
		active := true
		if req.Active != nil {
			active = *req.Active
		}
		if r.Method == http.MethodPatch && strings.TrimSpace(req.Name) == "" {
			_, _ = tx.ExecContext(ctx, `UPDATE public.ob_sections_v70 SET active=$4, updated_by=$5, updated_at=clock_timestamp() WHERE tenant_id=$1 AND factory_id=$2 AND section_id=$3`, tenant, factoryID, sid, active, caller.UserID)
		} else {
			nm := strings.TrimSpace(req.Name)
			if nm == "" {
				nm = sid
			}
			ord := req.StageOrder
			if ord <= 0 {
				ord = sectionStageRank(nm)
			}
			_, _ = tx.ExecContext(ctx, `
				INSERT INTO public.ob_sections_v70 (tenant_id, factory_id, section_id, name, stage_order, active, updated_by, updated_at)
				VALUES ($1, $2, $3, $4, $5, $6, $7, clock_timestamp())
				ON CONFLICT (tenant_id, factory_id, section_id) DO UPDATE SET
					name=EXCLUDED.name, stage_order=EXCLUDED.stage_order, active=EXCLUDED.active, updated_by=EXCLUDED.updated_by, updated_at=clock_timestamp()`,
				tenant, factoryID, sid, nm, ord, active, caller.UserID)
		}
		appendOBAuditTrailTxV70(ctx, tx, tenant, factoryID, "", "SECTION", sid, "EDIT", caller.UserID, caller.Roles, nil, req, "")
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"status": "saved", "section_id": sid, "active": active})
	}
}

func (s *EdgeServer) handleOBOperationsMasterV70(ctx context.Context, tx *sql.Tx, w http.ResponseWriter, r *http.Request, tenant, factoryID string, caller obUserPrincipalV70, search string, includeInactive bool) {
	// Ensure starter operations catalog is seeded
	_ = loadTenantMasterOperations(ctx, tx, tenant)

	switch r.Method {
	case http.MethodGet:
		rows, err := tx.QueryContext(ctx, `
			SELECT op_code, op_name, COALESCE(product_type_id, ''), array_to_string(garment_families, ','),
			       section_name, section_stage, machine_type, array_to_string(COALESCE(capable_machine_types, ARRAY[]::text[]), ','),
			       base_sam::double precision, COALESCE(desired_sam, base_sam)::double precision,
			       COALESCE(best_sam_achieved, 0)::double precision, COALESCE(average_sam, 0)::double precision,
			       COALESCE(sam_sample_count, 0), COALESCE(tracking_mode, 'NFC_BUNDLE'),
			       COALESCE(join_input_part_a, ''), COALESCE(join_input_part_b, ''), active
			FROM public.ob_master_operations_v61
			WHERE tenant_id=$1 AND COALESCE(factory_id, 'FAC-01')=$2 AND ($3 OR active=true)
			ORDER BY section_stage ASC, op_code ASC`, tenant, factoryID, includeInactive)
		if err != nil {
			http.Error(w, "Failed to query operation master", http.StatusServiceUnavailable)
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var code, name, ptID, famsCSV, sec, mt, capCSV, tMode, partA, partB string
			var stg, samples int
			var baseSAM, desSAM, bestSAM, avgSAM float64
			var active bool
			if rows.Scan(&code, &name, &ptID, &famsCSV, &sec, &stg, &mt, &capCSV, &baseSAM, &desSAM, &bestSAM, &avgSAM, &samples, &tMode, &partA, &partB, &active) == nil {
				if !matchesSearchV70(search, code, name, sec, mt, ptID) {
					continue
				}
				caps := parseOBMasterTextArray(capCSV)
				if len(caps) == 0 && mt != "" {
					caps = []string{mt}
				}
				planSAM := desSAM
				if bestSAM > 0 {
					planSAM = bestSAM
				}
				items = append(items, map[string]any{
					"op_code":               code,
					"op_name":               name,
					"product_type_id":       ptID,
					"garment_families":      parseOBMasterTextArray(famsCSV),
					"section_name":          sec,
					"section_stage":         stg,
					"machine_type":          mt,
					"capable_machine_types": caps,
					"desired_sam":           roundTo2(desSAM),
					"best_sam_achieved":     roundTo2(bestSAM),
					"average_sam":           roundTo2(avgSAM),
					"planning_sam":          roundTo2(planSAM),
					"sam_sample_count":      samples,
					"tracking_mode":         tMode,
					"join_input_part_a":     partA,
					"join_input_part_b":     partB,
					"active":                active,
				})
			}
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"count": len(items), "factory_id": factoryID, "items": items})

	case http.MethodPost, http.MethodPatch:
		// PRD p. 11 & 16: Desired SAM is optional IE input; Best SAM achieved and Average SAM are system-calculated ONLY (never overwritten manually here).
		var req struct {
			OpCode              string   `json:"op_code"`
			OpName              string   `json:"op_name"`
			ProductTypeID       string   `json:"product_type_id"`
			GarmentFamilies     []string `json:"garment_families"`
			SectionName         string   `json:"section_name"`
			MachineType         string   `json:"machine_type"`
			CapableMachineTypes []string `json:"capable_machine_types"`
			DesiredSAM          *float64 `json:"desired_sam"`
			BaseSAM             *float64 `json:"base_sam"`
			TrackingMode        string   `json:"tracking_mode"`
			JoinInputPartA      string   `json:"join_input_part_a"`
			JoinInputPartB      string   `json:"join_input_part_b"`
			Active              *bool    `json:"active"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.OpCode) == "" {
			http.Error(w, "op_code is required", http.StatusBadRequest)
			return
		}
		code := strings.ToUpper(strings.TrimSpace(req.OpCode))
		active := true
		if req.Active != nil {
			active = *req.Active
		}
		if r.Method == http.MethodPatch && strings.TrimSpace(req.OpName) == "" {
			var desPatchPtr *float64
			if req.DesiredSAM != nil && *req.DesiredSAM >= 0 {
				v := roundTo2(*req.DesiredSAM)
				desPatchPtr = &v
			} else if req.BaseSAM != nil && *req.BaseSAM >= 0 {
				v := roundTo2(*req.BaseSAM)
				desPatchPtr = &v
			}
			if desPatchPtr != nil {
				if req.Active != nil {
					_, _ = tx.ExecContext(ctx, `
						UPDATE public.ob_master_operations_v61
						SET base_sam=$3, desired_sam=$3, active=$4, updated_by=$5, updated_at=clock_timestamp()
						WHERE tenant_id=$1 AND op_code=$2`, tenant, code, *desPatchPtr, *req.Active, caller.UserID)
				} else {
					_, _ = tx.ExecContext(ctx, `
						UPDATE public.ob_master_operations_v61
						SET base_sam=$3, desired_sam=$3, updated_by=$4, updated_at=clock_timestamp()
						WHERE tenant_id=$1 AND op_code=$2`, tenant, code, *desPatchPtr, caller.UserID)
				}
			} else {
				_, _ = tx.ExecContext(ctx, `UPDATE public.ob_master_operations_v61 SET active=$3, updated_by=$4, updated_at=clock_timestamp() WHERE tenant_id=$1 AND op_code=$2`, tenant, code, active, caller.UserID)
			}
		} else {
			nm := strings.TrimSpace(req.OpName)
			if nm == "" {
				nm = code
			}
			sec := normalizeOBSection(req.SectionName)
			stg := sectionStageRank(sec)
			mt := normalizeIEMachineType(req.MachineType)
			caps := make([]string, 0, len(req.CapableMachineTypes))
			for _, c := range req.CapableMachineTypes {
				if nc := normalizeIEMachineType(c); nc != "" {
					caps = append(caps, nc)
				}
			}
			if len(caps) == 0 {
				caps = []string{mt}
			}
			fams := req.GarmentFamilies
			if len(fams) == 0 {
				if strings.TrimSpace(req.ProductTypeID) != "" {
					fams = []string{strings.ToUpper(strings.TrimSpace(req.ProductTypeID))}
				} else {
					fams = []string{"ALL"}
				}
			}
			hasExplicitSAM := (req.DesiredSAM != nil && *req.DesiredSAM >= 0) || (req.BaseSAM != nil && *req.BaseSAM >= 0)
			des := 0.0
			if req.DesiredSAM != nil && *req.DesiredSAM >= 0 {
				des = roundTo2(*req.DesiredSAM)
			} else if req.BaseSAM != nil && *req.BaseSAM >= 0 {
				des = roundTo2(*req.BaseSAM)
			}
			tMode := strings.ToUpper(strings.TrimSpace(req.TrackingMode))
			switch tMode {
			case "NFC_BUNDLE", "NFC_JOIN", "UHF_SINGLE_PIECE", "INLINE_CHECK", "ENDLINE_CHECK":
			default:
				if mt == "CHECKER" {
					tMode = "INLINE_CHECK"
				} else {
					tMode = "NFC_BUNDLE"
				}
			}
			if tMode == "NFC_JOIN" && (strings.TrimSpace(req.JoinInputPartA) == "" || strings.TrimSpace(req.JoinInputPartB) == "") {
				http.Error(w, "ERR_JOIN_PARTS_REQUIRED: NFC_JOIN operations must declare join_input_part_a and join_input_part_b", http.StatusBadRequest)
				return
			}
			rfidRole := "BUNDLE"
			switch tMode {
			case "NFC_JOIN":
				rfidRole = "MERGE"
			case "UHF_SINGLE_PIECE":
				rfidRole = "SINGLE_PC"
			case "INLINE_CHECK", "ENDLINE_CHECK":
				rfidRole = "QC_GATE"
			}
			_, err := tx.ExecContext(ctx, `
				INSERT INTO public.ob_master_operations_v61 (
					tenant_id, factory_id, op_code, op_name, product_type_id, garment_families,
					section_name, section_stage, machine_type, capable_machine_types,
					base_sam, desired_sam, tracking_mode, rfid_role,
					join_input_part_a, join_input_part_b, active, updated_by, updated_at
				) VALUES (
					$1, $2, $3, $4, $5, $6::text[],
					$7, $8, $9, $10::text[],
					$11, $11, $12, $13,
					$14, $15, $16, $17, clock_timestamp()
				)
				ON CONFLICT (tenant_id, op_code) DO UPDATE SET
					factory_id = EXCLUDED.factory_id,
					op_name = EXCLUDED.op_name,
					product_type_id = EXCLUDED.product_type_id,
					garment_families = EXCLUDED.garment_families,
					section_name = EXCLUDED.section_name,
					section_stage = EXCLUDED.section_stage,
					machine_type = EXCLUDED.machine_type,
					capable_machine_types = EXCLUDED.capable_machine_types,
					base_sam = CASE WHEN $18 THEN EXCLUDED.base_sam ELSE ob_master_operations_v61.base_sam END,
					desired_sam = CASE WHEN $18 THEN EXCLUDED.desired_sam ELSE ob_master_operations_v61.desired_sam END,
					tracking_mode = EXCLUDED.tracking_mode,
					rfid_role = EXCLUDED.rfid_role,
					join_input_part_a = EXCLUDED.join_input_part_a,
					join_input_part_b = EXCLUDED.join_input_part_b,
					active = EXCLUDED.active,
					updated_by = EXCLUDED.updated_by,
					updated_at = clock_timestamp()`,
				tenant, factoryID, code, nm, strings.ToUpper(strings.TrimSpace(req.ProductTypeID)),
				pgTextArrayLiteral(fams), sec, stg, mt, pgTextArrayLiteral(caps),
				des, tMode, rfidRole, strings.TrimSpace(req.JoinInputPartA), strings.TrimSpace(req.JoinInputPartB),
				active, caller.UserID, hasExplicitSAM)
			if err != nil {
				http.Error(w, "Failed to save operation master: "+err.Error(), http.StatusServiceUnavailable)
				return
			}
		}
		appendOBAuditTrailTxV70(ctx, tx, tenant, factoryID, "", "OPERATION", code, "EDIT", caller.UserID, caller.Roles, nil, req, "")
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"status": "saved", "op_code": code, "active": active})
	}
}

func (s *EdgeServer) handleOBMachineTypesMasterV70(ctx context.Context, tx *sql.Tx, w http.ResponseWriter, r *http.Request, tenant, factoryID string, caller obUserPrincipalV70, search string, includeInactive bool) {
	switch r.Method {
	case http.MethodGet:
		rows, err := tx.QueryContext(ctx, `
			SELECT machine_type_id, name, canonical_class, is_manual, active
			FROM public.ob_machine_types_v70
			WHERE tenant_id=$1 AND factory_id=$2 AND ($3 OR active=true)
			ORDER BY is_manual ASC, machine_type_id ASC`, tenant, factoryID, includeInactive)
		if err != nil {
			http.Error(w, "Failed to query machine types", http.StatusServiceUnavailable)
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, name, canon string
			var isMan, active bool
			if rows.Scan(&id, &name, &canon, &isMan, &active) == nil && matchesSearchV70(search, id, name, canon) {
				items = append(items, map[string]any{"machine_type_id": id, "name": name, "canonical_class": canon, "is_manual": isMan, "active": active})
			}
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"count": len(items), "factory_id": factoryID, "items": items})

	case http.MethodPost, http.MethodPatch:
		var req struct {
			MachineTypeID  string `json:"machine_type_id"`
			Name           string `json:"name"`
			CanonicalClass string `json:"canonical_class"`
			IsManual       bool   `json:"is_manual"`
			Active         *bool  `json:"active"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.MachineTypeID) == "" {
			http.Error(w, "machine_type_id is required", http.StatusBadRequest)
			return
		}
		mtID := strings.ToUpper(strings.TrimSpace(req.MachineTypeID))
		active := true
		if req.Active != nil {
			active = *req.Active
		}
		if r.Method == http.MethodPatch && strings.TrimSpace(req.Name) == "" {
			_, _ = tx.ExecContext(ctx, `UPDATE public.ob_machine_types_v70 SET active=$4, updated_by=$5, updated_at=clock_timestamp() WHERE tenant_id=$1 AND factory_id=$2 AND machine_type_id=$3`, tenant, factoryID, mtID, active, caller.UserID)
		} else {
			nm := strings.TrimSpace(req.Name)
			if nm == "" {
				nm = mtID
			}
			canon := strings.TrimSpace(req.CanonicalClass)
			if canon == "" {
				canon = canonicalMachineClassForIECode(mtID)
			}
			_, _ = tx.ExecContext(ctx, `
				INSERT INTO public.ob_machine_types_v70 (tenant_id, factory_id, machine_type_id, name, canonical_class, is_manual, active, updated_by, updated_at)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, clock_timestamp())
				ON CONFLICT (tenant_id, factory_id, machine_type_id) DO UPDATE SET
					name=EXCLUDED.name, canonical_class=EXCLUDED.canonical_class, is_manual=EXCLUDED.is_manual, active=EXCLUDED.active, updated_by=EXCLUDED.updated_by, updated_at=clock_timestamp()`,
				tenant, factoryID, mtID, nm, canon, req.IsManual, active, caller.UserID)
		}
		appendOBAuditTrailTxV70(ctx, tx, tenant, factoryID, "", "MACHINE_TYPE", mtID, "EDIT", caller.UserID, caller.Roles, nil, req, "")
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"status": "saved", "machine_type_id": mtID, "active": active})
	}
}

func (s *EdgeServer) handleOBMachinesMasterV70(ctx context.Context, tx *sql.Tx, w http.ResponseWriter, r *http.Request, tenant, factoryID string, caller obUserPrincipalV70, search string, includeInactive bool) {
	switch r.Method {
	case http.MethodGet:
		rows, err := tx.QueryContext(ctx, `
			SELECT id, line_id, station_id, name, canonical_class, COALESCE(NULLIF(machine_type_id, ''), canonical_class),
			       status, COALESCE(efficiency_pct, 100)::double precision, COALESCE(active, true)
			FROM public.machine_roster
			WHERE tenant_id=$1 AND COALESCE(factory_id, 'FAC-01')=$2 AND ($3 OR COALESCE(active, true)=true)
			ORDER BY line_id ASC, id ASC`, tenant, factoryID, includeInactive)
		if err != nil {
			http.Error(w, "Failed to query machines", http.StatusServiceUnavailable)
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, lid, stn, name, canon, mtID, status string
			var eff float64
			var active bool
			if rows.Scan(&id, &lid, &stn, &name, &canon, &mtID, &status, &eff, &active) == nil && matchesSearchV70(search, id, name, mtID, canon, lid, status) {
				items = append(items, map[string]any{
					"machine_id": id, "line_id": lid, "station_id": stn, "name": name,
					"machine_type": normalizeIEMachineType(mtID), "canonical_class": canon,
					"status": status, "efficiency_pct": roundTo1(eff), "active": active,
				})
			}
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"count": len(items), "factory_id": factoryID, "items": items})

	case http.MethodPost, http.MethodPatch:
		var req struct {
			MachineID     string  `json:"machine_id"`
			Name          string  `json:"name"`
			MachineType   string  `json:"machine_type"`
			LineID        string  `json:"line_id"`
			StationID     string  `json:"station_id"`
			Status        string  `json:"status"`
			EfficiencyPct float64 `json:"efficiency_pct"`
			Active        *bool   `json:"active"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.MachineID) == "" {
			http.Error(w, "machine_id is required", http.StatusBadRequest)
			return
		}
		mid := strings.ToUpper(strings.TrimSpace(req.MachineID))
		active := true
		if req.Active != nil {
			active = *req.Active
		}
		if r.Method == http.MethodPatch && strings.TrimSpace(req.MachineType) == "" && strings.TrimSpace(req.Status) == "" {
			st := "ACTIVE"
			if !active {
				st = "INACTIVE"
			}
			_, _ = tx.ExecContext(ctx, `UPDATE public.machine_roster SET active=$3, status=$4, updated_at=clock_timestamp() WHERE tenant_id=$1 AND id=$2`, tenant, mid, active, st)
		} else {
			mt := normalizeIEMachineType(req.MachineType)
			canon := canonicalMachineClassForIECode(mt)
			lid := strings.ToUpper(strings.TrimSpace(req.LineID))
			if lid == "" {
				lid = "LINE-01"
			}
			stn := strings.ToUpper(strings.TrimSpace(req.StationID))
			if stn == "" {
				stn = "WS-01"
			}
			nm := strings.TrimSpace(req.Name)
			if nm == "" {
				nm = mt + " (" + mid + ")"
			}
			st := strings.ToUpper(strings.TrimSpace(req.Status))
			switch st {
			case "ACTIVE", "WORKING", "IDLE", "BREAKDOWN", "UNDER_REPAIR", "MAINTENANCE", "INACTIVE":
			default:
				st = "WORKING"
			}
			if !active {
				st = "INACTIVE"
			}
			eff := req.EfficiencyPct
			if eff <= 0 {
				eff = 100.0
			}
			_, err := tx.ExecContext(ctx, `
				INSERT INTO public.machine_roster (
					id, tenant_id, factory_id, line_id, station_id, name, canonical_class, machine_type_id, rated_capacity_uph, status, efficiency_pct, active, updated_at
				) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 100, $9, $10, $11, clock_timestamp())
				ON CONFLICT (tenant_id, id) DO UPDATE SET
					factory_id=EXCLUDED.factory_id, line_id=EXCLUDED.line_id, station_id=EXCLUDED.station_id,
					name=EXCLUDED.name, canonical_class=EXCLUDED.canonical_class, machine_type_id=EXCLUDED.machine_type_id,
					status=EXCLUDED.status, efficiency_pct=EXCLUDED.efficiency_pct, active=EXCLUDED.active, updated_at=clock_timestamp()`,
				mid, tenant, factoryID, lid, stn, nm, canon, mt, st, eff, active)
			if err != nil {
				http.Error(w, "Failed to save machine: "+err.Error(), http.StatusServiceUnavailable)
				return
			}
		}
		appendOBAuditTrailTxV70(ctx, tx, tenant, factoryID, "", "MACHINE", mid, "EDIT", caller.UserID, caller.Roles, nil, req, "")
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"status": "saved", "machine_id": mid, "active": active})
	}
}

func (s *EdgeServer) handleOBOperatorsMasterV70(ctx context.Context, tx *sql.Tx, w http.ResponseWriter, r *http.Request, tenant, factoryID string, caller obUserPrincipalV70, search string, includeInactive bool) {
	switch r.Method {
	case http.MethodGet:
		rows, err := tx.QueryContext(ctx, `
			SELECT id, employee_code, name, COALESCE(operator_type, 'MACHINE_OPERATOR'),
			       primary_skill, COALESCE(status, 'ACTIVE'), COALESCE(rfid_card_id, ''),
			       COALESCE(default_efficiency_pct, 100)::double precision, COALESCE(active, true)
			FROM public.workers
			WHERE tenant_id=$1 AND COALESCE(factory_id, 'FAC-01')=$2 AND ($3 OR COALESCE(active, true)=true)
			ORDER BY employee_code ASC, id ASC`, tenant, factoryID, includeInactive)
		if err != nil {
			http.Error(w, "Failed to query operators", http.StatusServiceUnavailable)
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, empCode, name, opType, skill, status, cardID string
			var eff float64
			var active bool
			if rows.Scan(&id, &empCode, &name, &opType, &skill, &status, &cardID, &eff, &active) == nil &&
				matchesSearchV70(search, id, empCode, name, opType, skill, status, cardID) {
				items = append(items, map[string]any{
					"operator_id": id, "employee_code": empCode, "name": name,
					"operator_type": opType, "primary_skill": skill, "status": status,
					"rfid_card_id": cardID, "default_efficiency_pct": roundTo1(eff), "active": active,
				})
			}
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"count": len(items), "factory_id": factoryID, "items": items})

	case http.MethodPost, http.MethodPatch:
		var req struct {
			OperatorID           string  `json:"operator_id"`
			EmployeeCode         string  `json:"employee_code"`
			Name                 string  `json:"name"`
			OperatorType         string  `json:"operator_type"`
			PrimarySkill         string  `json:"primary_skill"`
			Status               string  `json:"status"`
			RFIDCardID           string  `json:"rfid_card_id"`
			DefaultEfficiencyPct float64 `json:"default_efficiency_pct"`
			Active               *bool   `json:"active"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
			return
		}
		oid := strings.ToUpper(strings.TrimSpace(req.OperatorID))
		if oid == "" {
			oid = strings.ToUpper(strings.TrimSpace(req.EmployeeCode))
		}
		if oid == "" {
			http.Error(w, "operator_id is required", http.StatusBadRequest)
			return
		}
		active := true
		if req.Active != nil {
			active = *req.Active
		}
		if r.Method == http.MethodPatch && strings.TrimSpace(req.Name) == "" && strings.TrimSpace(req.Status) == "" {
			st := "ACTIVE"
			if !active {
				st = "INACTIVE"
			}
			_, _ = tx.ExecContext(ctx, `UPDATE public.workers SET active=$3, status=$4 WHERE tenant_id=$1 AND id=$2`, tenant, oid, active, st)
		} else {
			emp := strings.TrimSpace(req.EmployeeCode)
			if emp == "" {
				emp = oid
			}
			nm := strings.TrimSpace(req.Name)
			if nm == "" {
				nm = emp
			}
			opType := strings.ToUpper(strings.TrimSpace(req.OperatorType))
			switch opType {
			case "MACHINE_OPERATOR", "HAND_OPERATOR", "IRON_OPERATOR", "INLINE_CHECKER", "ENDLINE_CHECKER":
			default:
				opType = "MACHINE_OPERATOR"
			}
			role := "OPERATOR"
			if strings.Contains(opType, "CHECKER") {
				role = "CHECKER"
			}
			st := strings.ToUpper(strings.TrimSpace(req.Status))
			switch st {
			case "ACTIVE", "ON_LEAVE", "LEFT", "INACTIVE":
			default:
				st = "ACTIVE"
			}
			if !active || st == "LEFT" {
				active = st != "INACTIVE" && active
			}
			skill := strings.TrimSpace(req.PrimarySkill)
			if skill == "" {
				skill = "SNLS"
			}
			eff := req.DefaultEfficiencyPct
			if eff <= 0 {
				eff = 75.0
			}
			_, err := tx.ExecContext(ctx, `
				INSERT INTO public.workers (
					id, tenant_id, factory_id, name, employee_code, role, operator_type,
					primary_skill, status, rfid_card_id, default_efficiency_pct, active
				) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
				ON CONFLICT (tenant_id, id) DO UPDATE SET
					factory_id=EXCLUDED.factory_id, name=EXCLUDED.name, employee_code=EXCLUDED.employee_code,
					role=EXCLUDED.role, operator_type=EXCLUDED.operator_type, primary_skill=EXCLUDED.primary_skill,
					status=EXCLUDED.status, rfid_card_id=EXCLUDED.rfid_card_id,
					default_efficiency_pct=EXCLUDED.default_efficiency_pct, active=EXCLUDED.active`,
				oid, tenant, factoryID, nm, emp, role, opType, skill, st, strings.TrimSpace(req.RFIDCardID), eff, active)
			if err != nil {
				http.Error(w, "Failed to save operator: "+err.Error(), http.StatusServiceUnavailable)
				return
			}
		}
		appendOBAuditTrailTxV70(ctx, tx, tenant, factoryID, "", "OPERATOR", oid, "EDIT", caller.UserID, caller.Roles, nil, req, "")
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"status": "saved", "operator_id": oid, "active": active})
	}
}

func (s *EdgeServer) handleOBOperatorEfficiencyMasterV70(ctx context.Context, tx *sql.Tx, w http.ResponseWriter, r *http.Request, tenant, factoryID string, caller obUserPrincipalV70, search string, includeInactive bool) {
	switch r.Method {
	case http.MethodGet:
		rows, err := tx.QueryContext(ctx, `
			SELECT worker_id, employee_code, operator_name, operation_key, machine_type,
			       sample_count, total_pieces, current_eff_pct::double precision, last_shift_eff_pct::double precision, COALESCE(active, true)
			FROM public.operator_efficiency_summary_v65
			WHERE tenant_id=$1 AND COALESCE(factory_id, 'FAC-01')=$2 AND ($3 OR COALESCE(active, true)=true)
			ORDER BY worker_id ASC, operation_key ASC`, tenant, factoryID, includeInactive)
		if err != nil {
			http.Error(w, "Failed to query operator efficiency master", http.StatusServiceUnavailable)
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var wid, emp, name, opKey, mt string
			var samples int
			var pcs int64
			var curEff, lastEff float64
			var active bool
			if rows.Scan(&wid, &emp, &name, &opKey, &mt, &samples, &pcs, &curEff, &lastEff, &active) == nil &&
				matchesSearchV70(search, wid, emp, name, opKey, mt) {
				items = append(items, map[string]any{
					"operator_id": wid, "employee_code": emp, "operator_name": name,
					"operation_id": opKey, "machine_type": mt, "sample_count": samples,
					"total_pieces": pcs, "efficiency_pct": roundTo1(curEff),
					"last_shift_eff_pct": roundTo1(lastEff), "active": active,
				})
			}
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"count": len(items), "factory_id": factoryID, "items": items})

	case http.MethodPost, http.MethodPatch:
		var req struct {
			OperatorID    string  `json:"operator_id"`
			OperatorName  string  `json:"operator_name"`
			OperationID   string  `json:"operation_id"`
			MachineType   string  `json:"machine_type"`
			EfficiencyPct float64 `json:"efficiency_pct"`
			Active        *bool   `json:"active"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.OperatorID) == "" || strings.TrimSpace(req.OperationID) == "" {
			http.Error(w, "operator_id and operation_id are required", http.StatusBadRequest)
			return
		}
		oid := strings.ToUpper(strings.TrimSpace(req.OperatorID))
		opID := strings.ToUpper(strings.TrimSpace(req.OperationID))
		active := true
		if req.Active != nil {
			active = *req.Active
		}
		eff := req.EfficiencyPct
		if eff < 10 {
			eff = 75.0
		}
		if eff > 200 {
			eff = 200.0
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO public.operator_efficiency_summary_v65 (
				tenant_id, factory_id, worker_id, employee_code, operator_name, operation_key, machine_type,
				sample_count, current_eff_pct, last_shift_eff_pct, active, updated_at
			) VALUES ($1, $2, $3, $3, $4, $5, $6, 1, $7, $7, $8, clock_timestamp())
			ON CONFLICT (tenant_id, worker_id, operation_key) DO UPDATE SET
				factory_id=EXCLUDED.factory_id,
				operator_name=CASE WHEN EXCLUDED.operator_name<>'' THEN EXCLUDED.operator_name ELSE operator_efficiency_summary_v65.operator_name END,
				machine_type=CASE WHEN EXCLUDED.machine_type<>'' THEN EXCLUDED.machine_type ELSE operator_efficiency_summary_v65.machine_type END,
				current_eff_pct=EXCLUDED.current_eff_pct,
				active=EXCLUDED.active,
				updated_at=clock_timestamp()`,
			tenant, factoryID, oid, strings.TrimSpace(req.OperatorName), opID, normalizeIEMachineType(req.MachineType), roundTo1(eff), active)
		if err != nil {
			http.Error(w, "Failed to save operator efficiency: "+err.Error(), http.StatusServiceUnavailable)
			return
		}
		appendOBAuditTrailTxV70(ctx, tx, tenant, factoryID, "", "OPERATOR_EFFICIENCY", oid+":"+opID, "EDIT", caller.UserID, caller.Roles, nil, req, "")
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"status": "saved", "operator_id": oid, "operation_id": opID, "efficiency_pct": roundTo1(eff), "active": active})
	}
}

func (s *EdgeServer) handleOBReadersMasterV70(ctx context.Context, tx *sql.Tx, w http.ResponseWriter, r *http.Request, tenant, factoryID string, caller obUserPrincipalV70, search string, includeInactive bool) {
	switch r.Method {
	case http.MethodGet:
		rows, err := tx.QueryContext(ctx, `
			SELECT reader_id, reader_type, status, station_id, COALESCE(operator_id, ''), operation_id, scan_mode, notes, COALESCE(active, true)
			FROM public.rfid_readers_v67
			WHERE tenant_id=$1 AND COALESCE(factory_id, 'FAC-01')=$2 AND ($3 OR COALESCE(active, true)=true)
			ORDER BY reader_type ASC, reader_id ASC`, tenant, factoryID, includeInactive)
		if err != nil {
			http.Error(w, "Failed to query readers", http.StatusServiceUnavailable)
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var rid, rType, st, stn, opID, opnID, sMode, notes string
			var active bool
			if rows.Scan(&rid, &rType, &st, &stn, &opID, &opnID, &sMode, &notes, &active) == nil &&
				matchesSearchV70(search, rid, rType, st, stn, opID, opnID, notes) {
				items = append(items, map[string]any{
					"reader_id": rid, "reader_type": rType, "status": st,
					"station_id": stn, "operator_id": opID, "operation_id": opnID,
					"scan_mode": sMode, "notes": notes, "active": active,
				})
			}
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"count": len(items), "factory_id": factoryID, "items": items})

	case http.MethodPost, http.MethodPatch:
		var req struct {
			ReaderID    string `json:"reader_id"`
			ReaderType  string `json:"reader_type"`
			Status      string `json:"status"`
			StationID   string `json:"station_id"`
			OperatorID  string `json:"operator_id"`
			OperationID string `json:"operation_id"`
			Notes       string `json:"notes"`
			Active      *bool  `json:"active"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.ReaderID) == "" {
			http.Error(w, "reader_id is required", http.StatusBadRequest)
			return
		}
		rid := strings.ToUpper(strings.TrimSpace(req.ReaderID))
		active := true
		if req.Active != nil {
			active = *req.Active
		}
		rType := strings.ToUpper(strings.TrimSpace(req.ReaderType))
		if rType != "UHF" {
			rType = "NFC"
		}
		st := strings.ToUpper(strings.TrimSpace(req.Status))
		switch st {
		case "IN_SERVICE", "WORKING", "OUT_OF_SERVICE", "FAULTY", "MAINTENANCE", "INACTIVE":
		default:
			st = "IN_SERVICE"
		}
		if !active {
			st = "INACTIVE"
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO public.rfid_readers_v67 (
				tenant_id, factory_id, reader_id, reader_type, status, station_id, operator_id, operation_id, notes, active, updated_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, clock_timestamp())
			ON CONFLICT (tenant_id, reader_id) DO UPDATE SET
				factory_id=EXCLUDED.factory_id, reader_type=EXCLUDED.reader_type, status=EXCLUDED.status,
				station_id=EXCLUDED.station_id, operator_id=EXCLUDED.operator_id, operation_id=EXCLUDED.operation_id,
				notes=EXCLUDED.notes, active=EXCLUDED.active, updated_at=clock_timestamp()`,
			tenant, factoryID, rid, rType, st, strings.TrimSpace(req.StationID), strings.TrimSpace(req.OperatorID),
			strings.TrimSpace(req.OperationID), strings.TrimSpace(req.Notes), active)
		if err != nil {
			http.Error(w, "Failed to save reader: "+err.Error(), http.StatusServiceUnavailable)
			return
		}
		appendOBAuditTrailTxV70(ctx, tx, tenant, factoryID, "", "READER", rid, "EDIT", caller.UserID, caller.Roles, nil, req, "")
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"status": "saved", "reader_id": rid, "active": active})
	}
}

func (s *EdgeServer) handleOBHolidaysMasterV70(ctx context.Context, tx *sql.Tx, w http.ResponseWriter, r *http.Request, tenant, factoryID string, caller obUserPrincipalV70, search string, includeInactive bool) {
	switch r.Method {
	case http.MethodGet:
		rows, err := tx.QueryContext(ctx, `
			SELECT holiday_date, description, is_weekly_off, active
			FROM public.ob_holiday_calendar_v70
			WHERE tenant_id=$1 AND factory_id=$2 AND ($3 OR active=true)
			ORDER BY holiday_date ASC`, tenant, factoryID, includeInactive)
		if err != nil {
			http.Error(w, "Failed to query holiday calendar", http.StatusServiceUnavailable)
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var dt time.Time
			var desc string
			var wkOff, active bool
			if rows.Scan(&dt, &desc, &wkOff, &active) == nil {
				iso := dt.UTC().Format("2006-01-02")
				disp := dt.UTC().Format("02-01-2006")
				if !matchesSearchV70(search, iso, disp, desc) {
					continue
				}
				items = append(items, map[string]any{
					"holiday_date": iso, "holiday_date_display": disp,
					"description": desc, "is_weekly_off": wkOff, "active": active,
				})
			}
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"count": len(items), "factory_id": factoryID, "items": items})

	case http.MethodPost, http.MethodPatch:
		var req struct {
			HolidayDate string `json:"holiday_date"`
			Description string `json:"description"`
			IsWeeklyOff bool   `json:"is_weekly_off"`
			Active      *bool  `json:"active"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.HolidayDate) == "" {
			http.Error(w, "holiday_date is required (YYYY-MM-DD or DD-MM-YYYY)", http.StatusBadRequest)
			return
		}
		dtStr := strings.TrimSpace(req.HolidayDate)
		parsed, pErr := time.Parse("2006-01-02", dtStr)
		if pErr != nil {
			parsed, pErr = time.Parse("02-01-2006", dtStr)
		}
		if pErr != nil {
			http.Error(w, "Invalid holiday_date format; expected YYYY-MM-DD or DD-MM-YYYY", http.StatusBadRequest)
			return
		}
		iso := parsed.Format("2006-01-02")
		active := true
		if req.Active != nil {
			active = *req.Active
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO public.ob_holiday_calendar_v70 (tenant_id, factory_id, holiday_date, description, is_weekly_off, active, updated_by, updated_at)
			VALUES ($1, $2, $3::date, $4, $5, $6, $7, clock_timestamp())
			ON CONFLICT (tenant_id, factory_id, holiday_date) DO UPDATE SET
				description=CASE WHEN EXCLUDED.description<>'' THEN EXCLUDED.description ELSE ob_holiday_calendar_v70.description END,
				is_weekly_off=EXCLUDED.is_weekly_off, active=EXCLUDED.active, updated_by=EXCLUDED.updated_by, updated_at=clock_timestamp()`,
			tenant, factoryID, iso, strings.TrimSpace(req.Description), req.IsWeeklyOff, active, caller.UserID)
		if err != nil {
			http.Error(w, "Failed to save holiday: "+err.Error(), http.StatusServiceUnavailable)
			return
		}
		appendOBAuditTrailTxV70(ctx, tx, tenant, factoryID, "", "HOLIDAY", iso, "EDIT", caller.UserID, caller.Roles, nil, req, "")
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"status": "saved", "holiday_date": iso, "active": active})
	}
}

func (s *EdgeServer) handleOBTagsMasterV70(ctx context.Context, tx *sql.Tx, w http.ResponseWriter, r *http.Request, tenant, factoryID string, caller obUserPrincipalV70, search string, includeInactive bool) {
	switch r.Method {
	case http.MethodGet:
		styleFilter := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("style_code")))
		stateFilter := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("lifecycle_state")))
		rows, err := tx.QueryContext(ctx, `
			SELECT epc_hex, tag_type, COALESCE(style_code, ''), COALESCE(po_number, ''),
			       COALESCE(bundle_number, ''), COALESCE(part_code, ''), COALESCE(part_side, ''),
			       COALESCE(bundle_family_id, ''), COALESCE(qty, 0)::double precision,
			       COALESCE(line_id, ''), COALESCE(current_operation_id, ''),
			       COALESCE(completed_operations, '[]'::jsonb),
			       COALESCE(tag_lifecycle_state, 'REUSABLE'), COALESCE(active, true)
			FROM public.rfid_tag_lifecycle_v56
			WHERE tenant_id=$1
			  AND COALESCE(factory_id, 'FAC-01')=$2
			  AND ($3 OR COALESCE(active, true)=true)
			  AND ($4='' OR UPPER(style_code)=$4)
			  AND ($5='' OR UPPER(tag_lifecycle_state)=$5)
			ORDER BY updated_at DESC, epc_hex ASC
			LIMIT 500`, tenant, factoryID, includeInactive, styleFilter, stateFilter)
		if err != nil {
			http.Error(w, "Failed to query tags", http.StatusServiceUnavailable)
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var epc, tType, style, po, bNum, pCode, pSide, famID, lid, curOp, lState string
			var qty float64
			var compRaw []byte
			var active bool
			if rows.Scan(&epc, &tType, &style, &po, &bNum, &pCode, &pSide, &famID, &qty, &lid, &curOp, &compRaw, &lState, &active) == nil &&
				matchesSearchV70(search, epc, tType, style, po, bNum, pCode, pSide, famID, lState) {
				items = append(items, map[string]any{
					"tag_id": epc, "tag_type": tType, "style_code": style, "po_number": po,
					"bundle_number": bNum, "part_code": pCode, "part_side": pSide,
					"bundle_family_id": famID, "quantity": int(qty), "line_id": lid,
					"last_operation_id": curOp, "completed_operations": json.RawMessage(compRaw),
					"lifecycle_state": lState, "active": active,
				})
			}
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"count": len(items), "factory_id": factoryID, "items": items})

	case http.MethodPost, http.MethodPatch:
		// Supports single tag or batch tag mapping for Cutting Dept (Screen 9)
		type tagInput struct {
			TagID          string `json:"tag_id"`
			TagType        string `json:"tag_type"` // NFC or UHF
			StyleCode      string `json:"style_code"`
			PONumber       string `json:"po_number"`
			BundleNumber   string `json:"bundle_number"`
			PartCode       string `json:"part_code"`
			PartSide       string `json:"part_side"` // NONE, LEFT, RIGHT
			BundleFamilyID string `json:"bundle_family_id"`
			Quantity       int    `json:"quantity"`
			LineID         string `json:"line_id"`
			LifecycleState string `json:"lifecycle_state"` // ACTIVE, FINISHED, REUSABLE, INACTIVE
			Active         *bool  `json:"active"`
		}
		var batchReq struct {
			Tags []tagInput `json:"tags"`
			tagInput
		}
		if err := json.NewDecoder(r.Body).Decode(&batchReq); err != nil {
			http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
			return
		}
		list := batchReq.Tags
		if len(list) == 0 && strings.TrimSpace(batchReq.TagID) != "" {
			list = []tagInput{batchReq.tagInput}
		}
		if len(list) == 0 {
			http.Error(w, "tag_id (or tags array) is required", http.StatusBadRequest)
			return
		}
		savedCount := 0
		for _, t := range list {
			tid := strings.ToUpper(strings.TrimSpace(t.TagID))
			if tid == "" {
				continue
			}
			tType := strings.ToUpper(strings.TrimSpace(t.TagType))
			if tType != "UHF" {
				tType = "NFC"
			}
			pSide := strings.ToUpper(strings.TrimSpace(t.PartSide))
			if pSide != "LEFT" && pSide != "RIGHT" {
				pSide = "NONE"
			}
			active := true
			if t.Active != nil {
				active = *t.Active
			}
			lState := strings.ToUpper(strings.TrimSpace(t.LifecycleState))
			switch lState {
			case "ACTIVE", "FINISHED", "REUSABLE", "INACTIVE":
			default:
				if strings.TrimSpace(t.StyleCode) != "" {
					lState = "ACTIVE"
				} else {
					lState = "REUSABLE"
				}
			}
			if !active {
				lState = "INACTIVE"
			}
			qty := t.Quantity
			if qty <= 0 {
				if tType == "UHF" {
					qty = 1
				} else {
					qty = 20
				}
			}
			// PRD p. 15: Preserve earlier NFC tag mappings in history before reissuing/remapping
			var prevPO, prevStyle, prevBundle, prevPart, prevLine string
			if tx.QueryRowContext(ctx, `
				SELECT COALESCE(po_number,''), COALESCE(style_code,''), COALESCE(bundle_number,''), COALESCE(part_code,''), COALESCE(line_id,'')
				FROM public.rfid_tag_lifecycle_v56
				WHERE tenant_id=$1 AND epc_hex=$2`, tenant, tid).Scan(&prevPO, &prevStyle, &prevBundle, &prevPart, &prevLine) == nil {
				if prevPO != "" || prevStyle != "" || prevBundle != "" {
					_, _ = tx.ExecContext(ctx, `
						INSERT INTO public.rfid_movement_events_v60 (
							tenant_id, epc_hex, event_type, zone, note, actor_id
						) VALUES ($1, $2, 'REASSIGN', $3, $4, $5)`,
						tenant, tid, prevLine,
						fmt.Sprintf("Prior mapping archived before reissue: PO=%s Style=%s Bundle=%s Part=%s", prevPO, prevStyle, prevBundle, prevPart),
						caller.UserID)
				}
			}
			// If reissuing a REUSABLE NFC tag to a new bundle, reset completed_operations=[]
			_, err := tx.ExecContext(ctx, `
				INSERT INTO public.rfid_tag_lifecycle_v56 (
					tenant_id, factory_id, epc_hex, tag_type, status, style_code, po_number,
					bundle_number, part_code, part_side, bundle_family_id, qty, line_id,
					completed_operations, tag_lifecycle_state, reusable, active, updated_at
				) VALUES (
					$1, $2, $3, $4, $13, $5, $6,
					$7, $8, $9, $10, $11, $12,
					'[]'::jsonb, $13, $14, $15, clock_timestamp()
				)
				ON CONFLICT (tenant_id, epc_hex) DO UPDATE SET
					factory_id=EXCLUDED.factory_id, tag_type=EXCLUDED.tag_type, status=EXCLUDED.status,
					style_code=EXCLUDED.style_code, po_number=EXCLUDED.po_number,
					bundle_number=EXCLUDED.bundle_number, part_code=EXCLUDED.part_code, part_side=EXCLUDED.part_side,
					bundle_family_id=EXCLUDED.bundle_family_id, qty=EXCLUDED.qty, line_id=EXCLUDED.line_id,
					completed_operations=CASE WHEN EXCLUDED.tag_lifecycle_state IN ('ACTIVE','REUSABLE') THEN '[]'::jsonb ELSE rfid_tag_lifecycle_v56.completed_operations END,
					current_operation_id=CASE WHEN EXCLUDED.tag_lifecycle_state='REUSABLE' THEN '' ELSE rfid_tag_lifecycle_v56.current_operation_id END,
					tag_lifecycle_state=EXCLUDED.tag_lifecycle_state, active=EXCLUDED.active, updated_at=clock_timestamp()`,
				tenant, factoryID, tid, tType, strings.ToUpper(strings.TrimSpace(t.StyleCode)), strings.TrimSpace(t.PONumber),
				strings.TrimSpace(t.BundleNumber), strings.ToUpper(strings.TrimSpace(t.PartCode)), pSide,
				strings.ToUpper(strings.TrimSpace(t.BundleFamilyID)), qty, strings.ToUpper(strings.TrimSpace(t.LineID)),
				lState, tType == "NFC", active)
			if err == nil {
				savedCount++
			}
		}
		appendOBAuditTrailTxV70(ctx, tx, tenant, factoryID, "", "TAG_BATCH", fmt.Sprintf("%d_tags", savedCount), "EDIT", caller.UserID, caller.Roles, nil, map[string]any{"saved_count": savedCount}, "Cutting tag mapping")
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"status": "saved", "saved_count": savedCount})
	}
}

func (s *EdgeServer) handleOBFaultTypesMasterV70(ctx context.Context, tx *sql.Tx, w http.ResponseWriter, r *http.Request, tenant, factoryID string, caller obUserPrincipalV70, search string, includeInactive bool) {
	switch r.Method {
	case http.MethodGet:
		opFilter := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("operation_id")))
		rows, err := tx.QueryContext(ctx, `
			SELECT fault_type_id, code, description, severity, array_to_string(applicable_operations, ','), active
			FROM public.ob_fault_types_v70
			WHERE tenant_id=$1 AND factory_id=$2 AND ($3 OR active=true)
			ORDER BY fault_type_id ASC`, tenant, factoryID, includeInactive)
		if err != nil {
			http.Error(w, "Failed to query fault types", http.StatusServiceUnavailable)
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var fid, code, desc, sev, opsCSV string
			var active bool
			if rows.Scan(&fid, &code, &desc, &sev, &opsCSV, &active) == nil && matchesSearchV70(search, fid, code, desc, sev, opsCSV) {
				appOps := parseOBMasterTextArray(opsCSV)
				if opFilter != "" {
					allowed := false
					for _, ao := range appOps {
						if strings.EqualFold(ao, "ALL") || strings.EqualFold(ao, opFilter) {
							allowed = true
							break
						}
					}
					if !allowed {
						continue
					}
				}
				items = append(items, map[string]any{
					"fault_type_id": fid, "code": code, "description": desc,
					"severity": sev, "applicable_operations": appOps, "active": active,
				})
			}
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"count": len(items), "factory_id": factoryID, "items": items})

	case http.MethodPost, http.MethodPatch:
		var req struct {
			FaultTypeID          string   `json:"fault_type_id"`
			Code                 string   `json:"code"`
			Description          string   `json:"description"`
			Severity             string   `json:"severity"`
			ApplicableOperations []string `json:"applicable_operations"`
			Active               *bool    `json:"active"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.FaultTypeID) == "" {
			http.Error(w, "fault_type_id is required", http.StatusBadRequest)
			return
		}
		fid := strings.ToUpper(strings.TrimSpace(req.FaultTypeID))
		active := true
		if req.Active != nil {
			active = *req.Active
		}
		if r.Method == http.MethodPatch && strings.TrimSpace(req.Description) == "" {
			_, _ = tx.ExecContext(ctx, `UPDATE public.ob_fault_types_v70 SET active=$4, updated_by=$5, updated_at=clock_timestamp() WHERE tenant_id=$1 AND factory_id=$2 AND fault_type_id=$3`, tenant, factoryID, fid, active, caller.UserID)
		} else {
			sev := strings.ToUpper(strings.TrimSpace(req.Severity))
			if sev != "MINOR" && sev != "CRITICAL" {
				sev = "MAJOR"
			}
			appOps := req.ApplicableOperations
			if len(appOps) == 0 {
				appOps = []string{"ALL"}
			}
			desc := strings.TrimSpace(req.Description)
			if desc == "" {
				desc = fid
			}
			_, _ = tx.ExecContext(ctx, `
				INSERT INTO public.ob_fault_types_v70 (tenant_id, factory_id, fault_type_id, code, description, severity, applicable_operations, active, updated_by, updated_at)
				VALUES ($1, $2, $3, $4, $5, $6, $7::text[], $8, $9, clock_timestamp())
				ON CONFLICT (tenant_id, factory_id, fault_type_id) DO UPDATE SET
					code=EXCLUDED.code, description=EXCLUDED.description, severity=EXCLUDED.severity,
					applicable_operations=EXCLUDED.applicable_operations, active=EXCLUDED.active,
					updated_by=EXCLUDED.updated_by, updated_at=clock_timestamp()`,
				tenant, factoryID, fid, strings.TrimSpace(req.Code), desc, sev, pgTextArrayLiteral(appOps), active, caller.UserID)
		}
		appendOBAuditTrailTxV70(ctx, tx, tenant, factoryID, "", "FAULT_TYPE", fid, "EDIT", caller.UserID, caller.Roles, nil, req, "")
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"status": "saved", "fault_type_id": fid, "active": active})
	}
}

type obIESettingsV69 struct {
	SecondOpPct   float64 `json:"second_op_pct"`
	ThirdOpPct    float64 `json:"third_op_pct"`
	GreenMinPct   float64 `json:"green_min_pct"`
	AmberMinPct   float64 `json:"amber_min_pct"`
	DefaultEffPct float64 `json:"default_eff_pct"`
}

func defaultOBIESettingsV69() obIESettingsV69 {
	return obIESettingsV69{
		SecondOpPct:   90.0,
		ThirdOpPct:    80.0,
		GreenMinPct:   100.0,
		AmberMinPct:   90.0,
		DefaultEffPct: 75.0,
	}
}

func normalizeOBIESettingsV69(in obIESettingsV69) obIESettingsV69 {
	def := defaultOBIESettingsV69()
	if in.SecondOpPct <= 0 || in.SecondOpPct > 100 {
		in.SecondOpPct = def.SecondOpPct
	}
	if in.ThirdOpPct <= 0 || in.ThirdOpPct > 100 {
		in.ThirdOpPct = def.ThirdOpPct
	}
	if in.GreenMinPct <= 0 || in.GreenMinPct > 200 {
		in.GreenMinPct = def.GreenMinPct
	}
	if in.AmberMinPct <= 0 || in.AmberMinPct > in.GreenMinPct {
		in.AmberMinPct = math.Min(def.AmberMinPct, in.GreenMinPct)
	}
	if in.DefaultEffPct <= 0 || in.DefaultEffPct > 200 {
		in.DefaultEffPct = def.DefaultEffPct
	}
	return in
}

func loadOBIESettingsTxV70(ctx context.Context, tx *sql.Tx, tenant, factoryID string) obIESettingsV69 {
	cfg := defaultOBIESettingsV69()
	if tx == nil {
		return cfg
	}
	if _, err := tx.ExecContext(ctx, "SAVEPOINT sp_load_ie_set_v70"); err != nil {
		return cfg
	}
	err := tx.QueryRowContext(ctx, `
		SELECT second_op_pct::double precision, third_op_pct::double precision,
		       green_min_pct::double precision, amber_min_pct::double precision, default_eff_pct::double precision
		FROM public.ob_ie_settings_v70
		WHERE tenant_id=$1 AND factory_id=$2`, tenant, normalizeFactoryIDV70(factoryID)).Scan(
		&cfg.SecondOpPct, &cfg.ThirdOpPct, &cfg.GreenMinPct, &cfg.AmberMinPct, &cfg.DefaultEffPct,
	)
	if err != nil {
		_, _ = tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT sp_load_ie_set_v70")
	}
	_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_load_ie_set_v70")
	return normalizeOBIESettingsV69(cfg)
}

func (s *EdgeServer) handleOBIESettingsMasterV70(ctx context.Context, tx *sql.Tx, w http.ResponseWriter, r *http.Request, tenant, factoryID string, caller obUserPrincipalV70) {
	switch r.Method {
	case http.MethodGet:
		var secondPct, thirdPct, greenMin, amberMin, defEff, minSteady float64
		err := tx.QueryRowContext(ctx, `
			SELECT second_op_pct::double precision, third_op_pct::double precision,
			       green_min_pct::double precision, amber_min_pct::double precision,
			       default_eff_pct::double precision, min_steady_sam_minutes::double precision
			FROM public.ob_ie_settings_v70
			WHERE tenant_id=$1 AND factory_id=$2`, tenant, factoryID).Scan(
			&secondPct, &thirdPct, &greenMin, &amberMin, &defEff, &minSteady,
		)
		if err != nil {
			def := defaultOBIESettingsV69()
			secondPct, thirdPct, greenMin, amberMin, defEff, minSteady = def.SecondOpPct, def.ThirdOpPct, def.GreenMinPct, def.AmberMinPct, def.DefaultEffPct, 60.0
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{
			"factory_id":             factoryID,
			"second_op_pct":          roundTo1(secondPct),
			"third_op_pct":           roundTo1(thirdPct),
			"green_min_pct":          roundTo1(greenMin),
			"amber_min_pct":          roundTo1(amberMin),
			"default_eff_pct":        roundTo1(defEff),
			"min_steady_sam_minutes": roundTo1(minSteady),
		})

	case http.MethodPost, http.MethodPatch:
		var req struct {
			SecondOpPct         float64 `json:"second_op_pct"`
			ThirdOpPct          float64 `json:"third_op_pct"`
			GreenMinPct         float64 `json:"green_min_pct"`
			AmberMinPct         float64 `json:"amber_min_pct"`
			DefaultEffPct       float64 `json:"default_eff_pct"`
			MinSteadySAMMinutes float64 `json:"min_steady_sam_minutes"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
			return
		}
		norm := normalizeOBIESettingsV69(obIESettingsV69{
			SecondOpPct:   req.SecondOpPct,
			ThirdOpPct:    req.ThirdOpPct,
			GreenMinPct:   req.GreenMinPct,
			AmberMinPct:   req.AmberMinPct,
			DefaultEffPct: req.DefaultEffPct,
		})
		minSteady := req.MinSteadySAMMinutes
		if minSteady <= 0 {
			minSteady = 60.0
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO public.ob_ie_settings_v70 (
				tenant_id, factory_id, second_op_pct, third_op_pct, green_min_pct, amber_min_pct, default_eff_pct, min_steady_sam_minutes, updated_by, updated_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, clock_timestamp())
			ON CONFLICT (tenant_id, factory_id) DO UPDATE SET
				second_op_pct=EXCLUDED.second_op_pct, third_op_pct=EXCLUDED.third_op_pct,
				green_min_pct=EXCLUDED.green_min_pct, amber_min_pct=EXCLUDED.amber_min_pct,
				default_eff_pct=EXCLUDED.default_eff_pct, min_steady_sam_minutes=EXCLUDED.min_steady_sam_minutes,
				updated_by=EXCLUDED.updated_by, updated_at=clock_timestamp()`,
			tenant, factoryID, norm.SecondOpPct, norm.ThirdOpPct, norm.GreenMinPct, norm.AmberMinPct, norm.DefaultEffPct, minSteady, caller.UserID)
		if err != nil {
			http.Error(w, "Failed to save IE settings: "+err.Error(), http.StatusServiceUnavailable)
			return
		}
		appendOBAuditTrailTxV70(ctx, tx, tenant, factoryID, "", "IE_SETTINGS", factoryID, "EDIT", caller.UserID, caller.Roles, nil, norm, "")
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"status": "saved", "factory_id": factoryID, "settings": norm, "min_steady_sam_minutes": minSteady})
	}
}

func (s *EdgeServer) handleOBAllowedJoinsMasterV70(ctx context.Context, tx *sql.Tx, w http.ResponseWriter, r *http.Request, tenant, factoryID string, caller obUserPrincipalV70, search string, includeInactive bool) {
	switch r.Method {
	case http.MethodGet:
		styleFilter := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("style_code")))
		rows, err := tx.QueryContext(ctx, `
			SELECT id::text, style_code, po_number, operation_id,
			       larger_part_code, larger_part_side, smaller_part_code, smaller_part_side,
			       output_assembly_code, active
			FROM public.ob_allowed_joins_v70
			WHERE tenant_id=$1 AND factory_id=$2 AND ($3 OR active=true) AND ($4='' OR UPPER(style_code)=$4)
			ORDER BY style_code ASC, operation_id ASC`, tenant, factoryID, includeInactive, styleFilter)
		if err != nil {
			http.Error(w, "Failed to query allowed joins", http.StatusServiceUnavailable)
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, st, po, opID, lp, lSide, sp, sSide, outCode string
			var active bool
			if rows.Scan(&id, &st, &po, &opID, &lp, &lSide, &sp, &sSide, &outCode, &active) == nil &&
				matchesSearchV70(search, st, po, opID, lp, lSide, sp, sSide, outCode) {
				items = append(items, map[string]any{
					"id": id, "style_code": st, "po_number": po, "operation_id": opID,
					"larger_part_code": lp, "larger_part_side": lSide,
					"smaller_part_code": sp, "smaller_part_side": sSide,
					"output_assembly_code": outCode, "active": active,
				})
			}
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"count": len(items), "factory_id": factoryID, "items": items})

	case http.MethodPost, http.MethodPatch:
		var req struct {
			ID                 string `json:"id"`
			StyleCode          string `json:"style_code"`
			PONumber           string `json:"po_number"`
			OperationID        string `json:"operation_id"`
			LargerPartCode     string `json:"larger_part_code"`
			LargerPartSide     string `json:"larger_part_side"`
			SmallerPartCode    string `json:"smaller_part_code"`
			SmallerPartSide    string `json:"smaller_part_side"`
			OutputAssemblyCode string `json:"output_assembly_code"`
			Active             *bool  `json:"active"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
			return
		}
		active := true
		if req.Active != nil {
			active = *req.Active
		}
		if r.Method == http.MethodPatch && cutDraftUUID.MatchString(strings.TrimSpace(req.ID)) {
			_, _ = tx.ExecContext(ctx, `UPDATE public.ob_allowed_joins_v70 SET active=$3, updated_at=clock_timestamp() WHERE tenant_id=$1 AND id=$2::uuid`, tenant, strings.TrimSpace(req.ID), active)
			_ = tx.Commit()
			docJSON(w, http.StatusOK, map[string]any{"status": "updated", "id": req.ID, "active": active})
			return
		}
		st := strings.ToUpper(strings.TrimSpace(req.StyleCode))
		opID := strings.ToUpper(strings.TrimSpace(req.OperationID))
		lp := strings.ToUpper(strings.TrimSpace(req.LargerPartCode))
		sp := strings.ToUpper(strings.TrimSpace(req.SmallerPartCode))
		if st == "" || opID == "" || lp == "" || sp == "" {
			http.Error(w, "style_code, operation_id, larger_part_code, and smaller_part_code are required", http.StatusBadRequest)
			return
		}
		normSide := func(raw string) string {
			u := strings.ToUpper(strings.TrimSpace(raw))
			if u == "LEFT" || u == "RIGHT" {
				return u
			}
			return "NONE"
		}
		lSide := normSide(req.LargerPartSide)
		sSide := normSide(req.SmallerPartSide)
		if (lSide == "LEFT" && sSide == "RIGHT") || (lSide == "RIGHT" && sSide == "LEFT") {
			http.Error(w, "ERR_LEFT_RIGHT_MISMATCH: cannot configure an allowed join pairing a LEFT part with a RIGHT part", http.StatusBadRequest)
			return
		}
		outCode := strings.ToUpper(strings.TrimSpace(req.OutputAssemblyCode))
		if outCode == "" {
			outCode = lp + "+" + sp
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO public.ob_allowed_joins_v70 (
				tenant_id, factory_id, style_code, po_number, operation_id,
				larger_part_code, larger_part_side, smaller_part_code, smaller_part_side,
				output_assembly_code, active, created_by, updated_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, clock_timestamp())
			ON CONFLICT (tenant_id, factory_id, style_code, po_number, operation_id, larger_part_code, larger_part_side, smaller_part_code, smaller_part_side)
			DO UPDATE SET output_assembly_code=EXCLUDED.output_assembly_code, active=EXCLUDED.active, updated_at=clock_timestamp()`,
			tenant, factoryID, st, strings.TrimSpace(req.PONumber), opID, lp, lSide, sp, sSide, outCode, active, caller.UserID)
		if err != nil {
			http.Error(w, "Failed to save allowed join: "+err.Error(), http.StatusServiceUnavailable)
			return
		}
		appendOBAuditTrailTxV70(ctx, tx, tenant, factoryID, "", "ALLOWED_JOIN", st+":"+opID, "EDIT", caller.UserID, caller.Roles, nil, req, "")
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"status": "saved", "style_code": st, "operation_id": opID, "active": active})
	}
}

// GET (template) & POST (bulk upload) /api/v1/ob/masters/import-xlsx
func (s *EdgeServer) handleOBMasterImportXLSXV70(w http.ResponseWriter, r *http.Request) {
	kind := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("kind")))
	if kind == "" {
		kind = "operations"
	}
	if r.Method == http.MethodGet {
		headersByKind := map[string][][]string{
			"lines":               {{"LineID", "Name", "WorkstationCount", "DefaultWorkingHours"}, {"LINE-05", "Sewing Line 05", "40", "8.0"}},
			"product-types":       {{"ProductTypeID", "Name", "Description"}, {"POLO_SHIRT", "Knit Polo Shirt", "Pique Knit Polo"}},
			"sections":            {{"SectionID", "Name", "StageOrder"}, {"POCKET_SEC", "Pocket Section", "25"}},
			"operations":          {{"OpCode", "OpName", "ProductTypeID", "SectionName", "MachineType", "DesiredSAM", "TrackingMode"}, {"OP-101", "Attach Chest Pocket", "WOVEN_SHIRT", "Front Section", "SNLS", "0.85", "NFC_BUNDLE"}},
			"machine-types":       {{"MachineTypeID", "Name", "CanonicalClass", "IsManual"}, {"SNLS", "Single Needle Lockstitch", "SINGLE_NEEDLE_LOCKSTITCH", "false"}},
			"machines":            {{"MachineID", "Name", "MachineType", "LineID", "StationID", "Status"}, {"MC-101", "Juki DDL-9000C", "SNLS", "LINE-01", "WS-01", "WORKING"}},
			"operators":           {{"OperatorID", "EmployeeCode", "Name", "OperatorType", "PrimarySkill", "Status", "RFIDCardID"}, {"OP-501", "EMP-501", "Asha Devi", "MACHINE_OPERATOR", "SNLS", "ACTIVE", "CARD-501"}},
			"operator-efficiency": {{"OperatorID", "OperatorName", "OperationID", "MachineType", "EfficiencyPct"}, {"OP-501", "Asha Devi", "OP-101", "SNLS", "88.5"}},
			"readers":             {{"ReaderID", "ReaderType", "Status", "StationID", "OperatorID"}, {"NFC-101", "NFC", "IN_SERVICE", "WS-01", "OP-501"}},
			"holidays":            {{"HolidayDate", "Description", "IsWeeklyOff"}, {"26-01-2027", "Republic Day", "false"}},
			"tags":                {{"TagID", "TagType", "StyleCode", "PONumber", "BundleNumber", "PartCode", "PartSide", "BundleFamilyID", "Quantity"}, {"NFC-TAG-001", "NFC", "ST-100", "PO-1", "B-01", "FRONT_PANEL", "LEFT", "FAM-01", "25"}},
			"fault-types":         {{"FaultTypeID", "Code", "Description", "Severity", "ApplicableOperations"}, {"FLT-SKIP", "SK-01", "Skipped Stitch", "MAJOR", "ALL"}},
		}
		tplRows, ok := headersByKind[kind]
		if !ok {
			http.Error(w, "Unsupported template kind: "+kind, http.StatusBadRequest)
			return
		}
		xlsxBytes, err := buildMinimalXLSXV69("Template_"+kind, tplRows)
		if err != nil {
			http.Error(w, "Failed to generate template", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="ob_master_template_%s.xlsx"`, kind))
		_, _ = w.Write(xlsxBytes)
		return
	}

	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	caller := resolveOBUserPrincipalV70(ctx, tx, r, tenant, "")
	factoryID := resolveRequestedFactoryIDV70(r, "")
	if !caller.HasFactoryAccess(factoryID) {
		http.Error(w, "ERR_FACTORY_FORBIDDEN: caller does not have access to factory "+factoryID, http.StatusForbidden)
		return
	}

	var rawXLSX []byte
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.Contains(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(16 << 20); err != nil {
			http.Error(w, "Invalid multipart upload", http.StatusBadRequest)
			return
		}
		if fk := strings.TrimSpace(r.FormValue("kind")); fk != "" {
			kind = strings.ToLower(fk)
		}
		f, _, fErr := r.FormFile("file")
		if fErr != nil {
			http.Error(w, "file field is required", http.StatusBadRequest)
			return
		}
		rawXLSX, _ = io.ReadAll(io.LimitReader(f, 16<<20))
		_ = f.Close()
	} else if strings.Contains(ct, "application/json") {
		var jReq struct {
			Kind       string `json:"kind"`
			FactoryID  string `json:"factory_id"`
			XLSXBase64 string `json:"xlsx_base64"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20)).Decode(&jReq); err != nil {
			http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
			return
		}
		if jReq.Kind != "" {
			kind = strings.ToLower(strings.TrimSpace(jReq.Kind))
		}
		if jReq.FactoryID != "" {
			factoryID = normalizeFactoryIDV70(jReq.FactoryID)
		}
		rawXLSX, err = base64.StdEncoding.DecodeString(strings.TrimSpace(jReq.XLSXBase64))
		if err != nil {
			http.Error(w, "Invalid base64 .xlsx payload", http.StatusBadRequest)
			return
		}
	} else {
		rawXLSX, _ = io.ReadAll(io.LimitReader(r.Body, 16<<20))
	}

	if kind == "tags" {
		if !caller.CanMapCuttingTags() {
			http.Error(w, "ERR_RBAC_FORBIDDEN: Only CUTTING (or IE) role can import tags.", http.StatusForbidden)
			return
		}
	} else if !caller.CanManageIEMasters() {
		http.Error(w, "ERR_RBAC_FORBIDDEN: Only Industrial Engineer (IE) can import master data.", http.StatusForbidden)
		return
	}

	rows, err := parseXLSXRowsV70(rawXLSX)
	if err != nil {
		http.Error(w, "ERR_XLSX_PARSE: "+err.Error(), http.StatusBadRequest)
		return
	}
	if len(rows) < 2 {
		http.Error(w, "Workbook must contain a header row and at least one data row", http.StatusBadRequest)
		return
	}

	cell := func(row []string, idx int) string {
		if idx < 0 || idx >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[idx])
	}

	imported := 0
	for rIdx := 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		c0 := cell(row, 0)
		if c0 == "" {
			continue
		}
		switch kind {
		case "lines":
			ws, _ := strconv.Atoi(cell(row, 2))
			if ws <= 0 {
				ws = 36
			}
			hrs, _ := strconv.ParseFloat(cell(row, 3), 64)
			if hrs <= 0 || hrs > 24 {
				hrs = 8.0
			}
			nm := cell(row, 1)
			if nm == "" {
				nm = c0
			}
			if _, e := tx.ExecContext(ctx, `
				INSERT INTO public.ob_lines_v70 (tenant_id, factory_id, line_id, name, workstation_count, default_working_hours, active, updated_by, updated_at)
				VALUES ($1, $2, $3, $4, $5, $6, true, $7, clock_timestamp())
				ON CONFLICT (tenant_id, factory_id, line_id) DO UPDATE SET name=EXCLUDED.name, workstation_count=EXCLUDED.workstation_count, default_working_hours=EXCLUDED.default_working_hours, active=true, updated_at=clock_timestamp()`,
				tenant, factoryID, strings.ToUpper(c0), nm, ws, hrs, caller.UserID); e == nil {
				imported++
			}
		case "product-types":
			nm := cell(row, 1)
			if nm == "" {
				nm = c0
			}
			if _, e := tx.ExecContext(ctx, `
				INSERT INTO public.ob_product_types_v70 (tenant_id, factory_id, product_type_id, name, description, active, updated_by, updated_at)
				VALUES ($1, $2, $3, $4, $5, true, $6, clock_timestamp())
				ON CONFLICT (tenant_id, factory_id, product_type_id) DO UPDATE SET name=EXCLUDED.name, description=EXCLUDED.description, active=true, updated_at=clock_timestamp()`,
				tenant, factoryID, strings.ToUpper(c0), nm, cell(row, 2), caller.UserID); e == nil {
				imported++
			}
		case "sections":
			nm := cell(row, 1)
			if nm == "" {
				nm = c0
			}
			ord, _ := strconv.Atoi(cell(row, 2))
			if ord <= 0 {
				ord = sectionStageRank(nm)
			}
			if _, e := tx.ExecContext(ctx, `
				INSERT INTO public.ob_sections_v70 (tenant_id, factory_id, section_id, name, stage_order, active, updated_by, updated_at)
				VALUES ($1, $2, $3, $4, $5, true, $6, clock_timestamp())
				ON CONFLICT (tenant_id, factory_id, section_id) DO UPDATE SET name=EXCLUDED.name, stage_order=EXCLUDED.stage_order, active=true, updated_at=clock_timestamp()`,
				tenant, factoryID, strings.ToUpper(c0), nm, ord, caller.UserID); e == nil {
				imported++
			}
		case "operations":
			nm := cell(row, 1)
			if nm == "" {
				nm = c0
			}
			pt := strings.ToUpper(cell(row, 2))
			sec := normalizeOBSection(cell(row, 3))
			mt := normalizeIEMachineType(cell(row, 4))
			des, _ := strconv.ParseFloat(cell(row, 5), 64)
			if des < 0 {
				des = 0.5
			}
			tMode := strings.ToUpper(cell(row, 6))
			if tMode == "" {
				tMode = "NFC_BUNDLE"
			}
			fams := []string{"ALL"}
			if pt != "" {
				fams = []string{pt}
			}
			if _, e := tx.ExecContext(ctx, `
				INSERT INTO public.ob_master_operations_v61 (
					tenant_id, factory_id, op_code, op_name, product_type_id, garment_families,
					section_name, section_stage, machine_type, capable_machine_types,
					base_sam, desired_sam, tracking_mode, active, updated_by, updated_at
				) VALUES ($1, $2, $3, $4, $5, $6::text[], $7, $8, $9, $10::text[], $11, $11, $12, true, $13, clock_timestamp())
				ON CONFLICT (tenant_id, op_code) DO UPDATE SET
					factory_id=EXCLUDED.factory_id, op_name=EXCLUDED.op_name, product_type_id=EXCLUDED.product_type_id,
					section_name=EXCLUDED.section_name, machine_type=EXCLUDED.machine_type, capable_machine_types=EXCLUDED.capable_machine_types,
					base_sam=EXCLUDED.base_sam, desired_sam=EXCLUDED.desired_sam, tracking_mode=EXCLUDED.tracking_mode, active=true, updated_at=clock_timestamp()`,
				tenant, factoryID, strings.ToUpper(c0), nm, pt, pgTextArrayLiteral(fams), sec, sectionStageRank(sec),
				mt, pgTextArrayLiteral([]string{mt}), roundTo2(des), tMode, caller.UserID); e == nil {
				imported++
			}
		case "machine-types":
			nm := cell(row, 1)
			if nm == "" {
				nm = c0
			}
			canon := cell(row, 2)
			if canon == "" {
				canon = canonicalMachineClassForIECode(c0)
			}
			isMan := strings.EqualFold(cell(row, 3), "true") || cell(row, 3) == "1"
			if _, e := tx.ExecContext(ctx, `
				INSERT INTO public.ob_machine_types_v70 (tenant_id, factory_id, machine_type_id, name, canonical_class, is_manual, active, updated_by, updated_at)
				VALUES ($1, $2, $3, $4, $5, $6, true, $7, clock_timestamp())
				ON CONFLICT (tenant_id, factory_id, machine_type_id) DO UPDATE SET name=EXCLUDED.name, canonical_class=EXCLUDED.canonical_class, is_manual=EXCLUDED.is_manual, active=true, updated_at=clock_timestamp()`,
				tenant, factoryID, strings.ToUpper(c0), nm, canon, isMan, caller.UserID); e == nil {
				imported++
			}
		case "machines":
			nm := cell(row, 1)
			mt := normalizeIEMachineType(cell(row, 2))
			if nm == "" {
				nm = mt + " " + c0
			}
			lid := strings.ToUpper(cell(row, 3))
			if lid == "" {
				lid = "LINE-01"
			}
			stn := strings.ToUpper(cell(row, 4))
			if stn == "" {
				stn = "WS-01"
			}
			if _, e := tx.ExecContext(ctx, `
				INSERT INTO public.machine_roster (id, tenant_id, factory_id, line_id, station_id, name, canonical_class, machine_type_id, rated_capacity_uph, status, active, updated_at)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 100, 'WORKING', true, clock_timestamp())
				ON CONFLICT (tenant_id, id) DO UPDATE SET factory_id=EXCLUDED.factory_id, line_id=EXCLUDED.line_id, station_id=EXCLUDED.station_id, name=EXCLUDED.name, canonical_class=EXCLUDED.canonical_class, machine_type_id=EXCLUDED.machine_type_id, status='WORKING', active=true, updated_at=clock_timestamp()`,
				strings.ToUpper(c0), tenant, factoryID, lid, stn, nm, canonicalMachineClassForIECode(mt), mt); e == nil {
				imported++
			}
		case "operators":
			emp := cell(row, 1)
			if emp == "" {
				emp = c0
			}
			nm := cell(row, 2)
			if nm == "" {
				nm = emp
			}
			opType := strings.ToUpper(cell(row, 3))
			if opType == "" {
				opType = "MACHINE_OPERATOR"
			}
			skill := cell(row, 4)
			if skill == "" {
				skill = "SNLS"
			}
			card := cell(row, 6)
			if _, e := tx.ExecContext(ctx, `
				INSERT INTO public.workers (id, tenant_id, factory_id, name, employee_code, role, operator_type, primary_skill, status, rfid_card_id, active)
				VALUES ($1, $2, $3, $4, $5, 'OPERATOR', $6, $7, 'ACTIVE', $8, true)
				ON CONFLICT (tenant_id, id) DO UPDATE SET factory_id=EXCLUDED.factory_id, name=EXCLUDED.name, employee_code=EXCLUDED.employee_code, operator_type=EXCLUDED.operator_type, primary_skill=EXCLUDED.primary_skill, rfid_card_id=EXCLUDED.rfid_card_id, status='ACTIVE', active=true`,
				strings.ToUpper(c0), tenant, factoryID, nm, emp, opType, skill, card); e == nil {
				imported++
			}
		case "operator-efficiency":
			nm := cell(row, 1)
			opID := strings.ToUpper(cell(row, 2))
			mt := normalizeIEMachineType(cell(row, 3))
			eff, _ := strconv.ParseFloat(cell(row, 4), 64)
			if eff <= 0 {
				eff = 75.0
			}
			if opID != "" {
				if _, e := tx.ExecContext(ctx, `
					INSERT INTO public.operator_efficiency_summary_v65 (tenant_id, factory_id, worker_id, employee_code, operator_name, operation_key, machine_type, sample_count, current_eff_pct, last_shift_eff_pct, active, updated_at)
					VALUES ($1, $2, $3, $3, $4, $5, $6, 1, $7, $7, true, clock_timestamp())
					ON CONFLICT (tenant_id, worker_id, operation_key) DO UPDATE SET current_eff_pct=EXCLUDED.current_eff_pct, active=true, updated_at=clock_timestamp()`,
					tenant, factoryID, strings.ToUpper(c0), nm, opID, mt, roundTo1(eff)); e == nil {
					imported++
				}
			}
		case "readers":
			rType := strings.ToUpper(cell(row, 1))
			if rType != "UHF" {
				rType = "NFC"
			}
			if _, e := tx.ExecContext(ctx, `
				INSERT INTO public.rfid_readers_v67 (tenant_id, factory_id, reader_id, reader_type, status, station_id, operator_id, active, updated_at)
				VALUES ($1, $2, $3, $4, 'IN_SERVICE', $5, $6, true, clock_timestamp())
				ON CONFLICT (tenant_id, reader_id) DO UPDATE SET factory_id=EXCLUDED.factory_id, reader_type=EXCLUDED.reader_type, station_id=EXCLUDED.station_id, operator_id=EXCLUDED.operator_id, status='IN_SERVICE', active=true, updated_at=clock_timestamp()`,
				tenant, factoryID, strings.ToUpper(c0), rType, cell(row, 3), cell(row, 4)); e == nil {
				imported++
			}
		case "holidays":
			parsed, pErr := time.Parse("2006-01-02", c0)
			if pErr != nil {
				parsed, pErr = time.Parse("02-01-2006", c0)
			}
			if pErr == nil {
				wk := strings.EqualFold(cell(row, 2), "true") || cell(row, 2) == "1"
				if _, e := tx.ExecContext(ctx, `
					INSERT INTO public.ob_holiday_calendar_v70 (tenant_id, factory_id, holiday_date, description, is_weekly_off, active, updated_by, updated_at)
					VALUES ($1, $2, $3::date, $4, $5, true, $6, clock_timestamp())
					ON CONFLICT (tenant_id, factory_id, holiday_date) DO UPDATE SET description=EXCLUDED.description, is_weekly_off=EXCLUDED.is_weekly_off, active=true, updated_at=clock_timestamp()`,
					tenant, factoryID, parsed.Format("2006-01-02"), cell(row, 1), wk, caller.UserID); e == nil {
					imported++
				}
			}
		case "tags":
			tType := strings.ToUpper(cell(row, 1))
			if tType != "UHF" {
				tType = "NFC"
			}
			pSide := strings.ToUpper(cell(row, 6))
			if pSide != "LEFT" && pSide != "RIGHT" {
				pSide = "NONE"
			}
			qty, _ := strconv.Atoi(cell(row, 8))
			if qty <= 0 {
				qty = 1
			}
			if _, e := tx.ExecContext(ctx, `
				INSERT INTO public.rfid_tag_lifecycle_v56 (tenant_id, factory_id, epc_hex, tag_type, status, style_code, po_number, bundle_number, part_code, part_side, bundle_family_id, qty, tag_lifecycle_state, reusable, active, updated_at)
				VALUES ($1, $2, $3, $4, 'ACTIVE', $5, $6, $7, $8, $9, $10, $11, 'ACTIVE', $12, true, clock_timestamp())
				ON CONFLICT (tenant_id, epc_hex) DO UPDATE SET factory_id=EXCLUDED.factory_id, tag_type=EXCLUDED.tag_type, style_code=EXCLUDED.style_code, po_number=EXCLUDED.po_number, bundle_number=EXCLUDED.bundle_number, part_code=EXCLUDED.part_code, part_side=EXCLUDED.part_side, bundle_family_id=EXCLUDED.bundle_family_id, qty=EXCLUDED.qty, tag_lifecycle_state='ACTIVE', active=true, updated_at=clock_timestamp()`,
				tenant, factoryID, strings.ToUpper(c0), tType, strings.ToUpper(cell(row, 2)), cell(row, 3), cell(row, 4), strings.ToUpper(cell(row, 5)), pSide, strings.ToUpper(cell(row, 7)), qty, tType == "NFC"); e == nil {
				imported++
			}
		case "fault-types":
			sev := strings.ToUpper(cell(row, 3))
			if sev != "MINOR" && sev != "CRITICAL" {
				sev = "MAJOR"
			}
			appOps := parseOBMasterTextArray(cell(row, 4))
			if len(appOps) == 0 {
				appOps = []string{"ALL"}
			}
			if _, e := tx.ExecContext(ctx, `
				INSERT INTO public.ob_fault_types_v70 (tenant_id, factory_id, fault_type_id, code, description, severity, applicable_operations, active, updated_by, updated_at)
				VALUES ($1, $2, $3, $4, $5, $6, $7::text[], true, $8, clock_timestamp())
				ON CONFLICT (tenant_id, factory_id, fault_type_id) DO UPDATE SET code=EXCLUDED.code, description=EXCLUDED.description, severity=EXCLUDED.severity, applicable_operations=EXCLUDED.applicable_operations, active=true, updated_at=clock_timestamp()`,
				tenant, factoryID, strings.ToUpper(c0), cell(row, 1), cell(row, 2), sev, pgTextArrayLiteral(appOps), caller.UserID); e == nil {
				imported++
			}
		default:
			http.Error(w, "Unsupported import kind: "+kind, http.StatusBadRequest)
			return
		}
	}

	appendOBAuditTrailTxV70(ctx, tx, tenant, factoryID, "", "MASTER_IMPORT", kind, "IMPORT", caller.UserID, caller.Roles, nil, map[string]any{"kind": kind, "imported_rows": imported}, "Bulk .xlsx master upload")
	if err := tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusOK, map[string]any{"status": "imported", "kind": kind, "factory_id": factoryID, "imported_rows": imported, "total_sheet_rows": len(rows) - 1})
}
