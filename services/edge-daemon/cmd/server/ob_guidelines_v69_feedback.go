// Author: Sunil Jain, CyberinQ LLC
// Batches 7 & 8: Reader SAM/efficiency feedback, Checker DHU loop, and OOXML Excel (.xlsx) OB export.
package main

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"
)

type obSAMFeedbackReqV69 struct {
	OperationID       string  `json:"operation_id"`
	OperatorID        string  `json:"operator_id"`
	PiecesCompleted   int     `json:"pieces_completed"`
	MinutesWorked     float64 `json:"minutes_worked"`
	DowntimeMinutes   float64 `json:"downtime_minutes"`
	FrozenBulletinSAM float64 `json:"frozen_bulletin_sam"`
	CurrentBestSAM    float64 `json:"current_best_sam"`
	CurrentAvgSAM     float64 `json:"current_avg_sam"`
	PriorSampleCount  int     `json:"prior_sample_count"`
	MinSteadyMinutes  float64 `json:"min_steady_minutes"`
}

type obSAMFeedbackRespV69 struct {
	OperationID           string  `json:"operation_id"`
	OperatorID            string  `json:"operator_id"`
	EffectiveMinutes      float64 `json:"effective_minutes"`
	ActualSAM             float64 `json:"actual_sam"`
	UpdatedAverageSAM     float64 `json:"updated_average_sam"`
	UpdatedBestSAM        float64 `json:"updated_best_sam"`
	BestSAMUpdated        bool    `json:"best_sam_updated"`
	OperatorEfficiencyPct float64 `json:"operator_efficiency_pct"`
}

func computeSAMFeedbackV69(req obSAMFeedbackReqV69) (obSAMFeedbackRespV69, error) {
	if req.PiecesCompleted <= 0 {
		return obSAMFeedbackRespV69{}, fmt.Errorf("pieces_completed must be > 0")
	}
	effMin := req.MinutesWorked - req.DowntimeMinutes
	if effMin <= 0 {
		return obSAMFeedbackRespV69{}, fmt.Errorf("effective worked minutes (minutes_worked - downtime_minutes) must be > 0")
	}
	minSteady := req.MinSteadyMinutes
	if minSteady <= 0 {
		minSteady = 60.0 // PRD p. 16: at least one full hour of steady output for Best SAM
	}

	actualSAM := math.Round((effMin/float64(req.PiecesCompleted))*100) / 100
	priorN := req.PriorSampleCount
	if priorN < 0 {
		priorN = 0
	}
	avgSAM := actualSAM
	if priorN > 0 && req.CurrentAvgSAM > 0 {
		avgSAM = math.Round(((req.CurrentAvgSAM*float64(priorN)+actualSAM)/float64(priorN+1))*100) / 100
	}

	bestSAM := req.CurrentBestSAM
	bestUpdated := false
	if effMin >= minSteady && (bestSAM <= 0 || actualSAM < bestSAM) {
		bestSAM = actualSAM
		bestUpdated = true
	}

	effPct := 0.0
	if req.FrozenBulletinSAM > 0 {
		effPct = math.Round(((req.FrozenBulletinSAM*float64(req.PiecesCompleted))/effMin)*1000) / 10
	}

	return obSAMFeedbackRespV69{
		OperationID:           strings.TrimSpace(req.OperationID),
		OperatorID:            strings.TrimSpace(req.OperatorID),
		EffectiveMinutes:      math.Round(effMin*100) / 100,
		ActualSAM:             actualSAM,
		UpdatedAverageSAM:     avgSAM,
		UpdatedBestSAM:        bestSAM,
		BestSAMUpdated:        bestUpdated,
		OperatorEfficiencyPct: effPct,
	}, nil
}

func (s *EdgeServer) handleOBSAMFeedbackV69(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req obSAMFeedbackReqV69
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	resp, err := computeSAMFeedbackV69(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if s.db != nil {
		if tenant, tErr := intakeTenant(); tErr == nil {
			ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			if tx, txErr := s.docTransaction(ctx, tenant); txErr == nil {
				fid := resolveRequestedFactoryIDV70(r, "")
				effMin := req.MinutesWorked - req.DowntimeMinutes
				if dbResp, dbErr := updatePersistentSAMAndEfficiencyTxV70(ctx, tx, tenant, fid, "", req.OperationID, req.OperatorID, req.PiecesCompleted, effMin, req.FrozenBulletinSAM); dbErr == nil {
					if req.PriorSampleCount == 0 && req.CurrentAvgSAM == 0 && req.CurrentBestSAM == 0 {
						resp = dbResp
					}
					_ = tx.Commit()
				} else {
					_ = tx.Rollback()
				}
			}
			cancel()
		}
	}
	docJSON(w, http.StatusOK, resp)
}

type obCheckerDHUReqV69 struct {
	BulletinID    string `json:"bulletin_id"`
	OperationID   string `json:"operation_id"`
	OperatorID    string `json:"operator_id"`
	CheckerID     string `json:"checker_id"`
	CheckerType   string `json:"checker_type"` // INLINE or ENDLINE
	ManualPassTap bool   `json:"manual_pass_tap"`
	PiecesChecked int    `json:"pieces_checked"`
	TagPieceCount int    `json:"tag_piece_count"`
	DefectsFound  int    `json:"defects_found"`
	FaultType     string `json:"fault_type"`
}

type obCheckerDHURespV69 struct {
	BulletinID               string  `json:"bulletin_id"`
	OperationID              string  `json:"operation_id"`
	OperatorID               string  `json:"operator_id"`
	DHUPct                   float64 `json:"dhu_pct"`
	CountMismatch            bool    `json:"count_mismatch"`
	CountDelta               int     `json:"count_delta"`
	AlterationOpened         bool    `json:"alteration_opened"`
	ProductionCreditDeducted bool    `json:"production_credit_deducted"`
	AlertMessage             string  `json:"alert_message,omitempty"`
}

func evaluateCheckerDHUV69(req obCheckerDHUReqV69) (obCheckerDHURespV69, error) {
	if !req.ManualPassTap {
		return obCheckerDHURespV69{}, fmt.Errorf("ERR_MANUAL_TAP_REQUIRED: proximity scan alone never counts as a check; checker must confirm with a manual Pass tap")
	}
	if req.PiecesChecked <= 0 {
		return obCheckerDHURespV69{}, fmt.Errorf("pieces_checked must be > 0")
	}
	if req.DefectsFound < 0 {
		return obCheckerDHURespV69{}, fmt.Errorf("defects_found cannot be negative")
	}
	dhu := math.Round((float64(req.DefectsFound)/float64(req.PiecesChecked))*10000) / 100
	delta := 0
	mismatch := false
	alert := ""
	if req.TagPieceCount > 0 && req.PiecesChecked != req.TagPieceCount {
		mismatch = true
		delta = req.PiecesChecked - req.TagPieceCount
		alert = fmt.Sprintf("COUNT_MISMATCH: checked %d pcs vs tag %d pcs (delta %+d); flagged to IE and Line Supervisor", req.PiecesChecked, req.TagPieceCount, delta)
	}
	return obCheckerDHURespV69{
		BulletinID:               strings.TrimSpace(req.BulletinID),
		OperationID:              strings.TrimSpace(req.OperationID),
		OperatorID:               strings.TrimSpace(req.OperatorID),
		DHUPct:                   dhu,
		CountMismatch:            mismatch,
		CountDelta:               delta,
		AlterationOpened:         req.DefectsFound > 0,
		ProductionCreditDeducted: false, // PRD p. 15: returns never reduce operator or line production credit
		AlertMessage:             alert,
	}, nil
}

func (s *EdgeServer) handleOBCheckerDHUV69(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req obCheckerDHUReqV69
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	resp, err := evaluateCheckerDHUV69(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	docJSON(w, http.StatusOK, resp)
}

func formatOBDateDDMMYYYYV69(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format("02-01-2006 15:04")
}

func xmlEscV69(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func colLetterV69(idx int) string {
	res := ""
	for n := idx + 1; n > 0; {
		n--
		res = string(rune('A'+(n%26))) + res
		n /= 26
	}
	return res
}

func buildMinimalXLSXV69(sheetName string, rows [][]string) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	addFile := func(name, content string) error {
		f, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = f.Write([]byte(content))
		return err
	}

	if err := addFile("[Content_Types].xml",
		`<?xml version="1.0" encoding="UTF-8"?>`+
			`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">`+
			`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>`+
			`<Default Extension="xml" ContentType="application/xml"/>`+
			`<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>`+
			`<Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`+
			`</Types>`); err != nil {
		return nil, err
	}

	if err := addFile("_rels/.rels",
		`<?xml version="1.0" encoding="UTF-8"?>`+
			`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`+
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>`+
			`</Relationships>`); err != nil {
		return nil, err
	}

	if err := addFile("xl/workbook.xml",
		`<?xml version="1.0" encoding="UTF-8"?>`+
			`<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">`+
			`<sheets><sheet name="`+xmlEscV69(sheetName)+`" sheetId="1" r:id="rId1"/></sheets>`+
			`</workbook>`); err != nil {
		return nil, err
	}

	if err := addFile("xl/_rels/workbook.xml.rels",
		`<?xml version="1.0" encoding="UTF-8"?>`+
			`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`+
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>`+
			`</Relationships>`); err != nil {
		return nil, err
	}

	var sheet strings.Builder
	sheet.WriteString(`<?xml version="1.0" encoding="UTF-8"?>`)
	sheet.WriteString(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	for rIdx, row := range rows {
		sheet.WriteString(fmt.Sprintf(`<row r="%d">`, rIdx+1))
		for cIdx, val := range row {
			ref := fmt.Sprintf("%s%d", colLetterV69(cIdx), rIdx+1)
			sheet.WriteString(`<c r="` + ref + `" t="inlineStr"><is><t>` + xmlEscV69(val) + `</t></is></c>`)
		}
		sheet.WriteString(`</row>`)
	}
	sheet.WriteString(`</sheetData></worksheet>`)

	if err := addFile("xl/worksheets/sheet1.xml", sheet.String()); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (s *EdgeServer) handleOBExportXLSXV69(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		http.Error(w, "id query parameter is required", http.StatusBadRequest)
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

	caller := resolveOBUserPrincipalV70(ctx, tx, r, tenant, "")

	var styleCode, poNumber, status, buyer string
	var versionNo, shiftMin, plannedTarget, orderQty int
	var targetEff float64
	var vf, vt *time.Time
	var opsRaw []byte
	err = tx.QueryRowContext(ctx, `
		SELECT style_code, po_number, version_no, status, buyer,
		       shift_minutes, target_efficiency_pct, planned_target_per_day,
		       valid_from, valid_to, COALESCE(order_qty, 0), operations
		FROM operation_bulletins_v59
		WHERE tenant_id=$1 AND id=$2::uuid`, tenant, id).Scan(
		&styleCode, &poNumber, &versionNo, &status, &buyer,
		&shiftMin, &targetEff, &plannedTarget, &vf, &vt, &orderQty, &opsRaw,
	)
	if err != nil {
		http.Error(w, "Operation bulletin not found", http.StatusNotFound)
		return
	}
	v70Rec := operationBulletinRecord{ID: id}
	enrichBulletinV70ColsTx(ctx, tx, tenant, &v70Rec)
	if !caller.HasFactoryAccess(v70Rec.FactoryID) {
		http.Error(w, "ERR_FACTORY_FORBIDDEN: caller does not have access to this bulletin's factory.", http.StatusForbidden)
		return
	}
	if caller.IsViewerRestricted() && status != "APPROVED" && status != "IN_PRODUCTION" && status != "COMPLETED" {
		http.Error(w, "ERR_VIEWER_APPROVED_ONLY: Viewers can only export approved or active bulletins.", http.StatusForbidden)
		return
	}
	var prepBy, appBy string
	var appAt sql.NullTime
	_ = tx.QueryRowContext(ctx, `SELECT prepared_by, approved_by, approved_at FROM operation_bulletins_v59 WHERE tenant_id=$1 AND id=$2::uuid`, tenant, id).Scan(&prepBy, &appBy, &appAt)
	_ = tx.Commit()

	var ops []operationBulletinOp
	_ = json.Unmarshal(opsRaw, &ops)

	var appAtPtr *time.Time
	if appAt.Valid {
		t := appAt.Time
		appAtPtr = &t
	}
	delivDisp := v70Rec.DeliveryDate
	if dt, dErr := time.Parse("2006-01-02", v70Rec.DeliveryDate); dErr == nil {
		delivDisp = dt.Format("02-01-2006")
	}

	rows := [][]string{
		{"Operation Bulletin Export", fmt.Sprintf("%s (PO %s) v%d", styleCode, poNumber, versionNo), "Bulletin Code", v70Rec.BulletinCode, "Status", status, "Factory", nonEmptyOr(v70Rec.FactoryID, "FAC-01"), "Line", nonEmptyOr(v70Rec.LineID, "LINE-01"), "Product Type", v70Rec.ProductTypeID},
		{"Buyer", buyer, "Order Qty", fmt.Sprintf("%d", orderQty), "Cut Allowance %", fmt.Sprintf("%.1f", v70Rec.CuttingAllowancePct), "Planned Cut Qty", fmt.Sprintf("%d", v70Rec.PlannedCutQty), "Target/Day", fmt.Sprintf("%d", plannedTarget), "Target/Hr", fmt.Sprintf("%.2f", v70Rec.TargetPerHour)},
		{"Valid From (DD-MM-YYYY HH:MM)", formatOBDateDDMMYYYYV69(vf), "Valid To (DD-MM-YYYY HH:MM)", formatOBDateDDMMYYYYV69(vt), "Start-up Hrs", fmt.Sprintf("%.1f", v70Rec.StartupHours), "Work Hrs/Day", fmt.Sprintf("%.2f", v70Rec.WorkingHoursPerDay), "Total Planned Hrs", fmt.Sprintf("%d", v70Rec.TotalPlannedHours), "Delivery Date", delivDisp},
		{"Prepared By", prepBy, "Approved By", appBy, "Approved At", formatOBDateDDMMYYYYV69(appAtPtr), "Target Eff %", fmt.Sprintf("%.1f", targetEff), "Working Calendar", string(v70Rec.WorkingCalendar), "Multi-Line Sub-Plans", string(v70Rec.LinePlans)},
		{},
		{"S.No", "Section", "Operation ID", "Description", "Machine Type", "Desired SAM", "Best SAM", "Avg SAM", "Planning SAM", "Theo Ops", "Target/Hr", "Operator ID", "Op Order", "Time Share %", "Operator Eff %", "Assigned Cap/Hr", "Workstation/Machine", "Reader ID", "Balance %", "Balance Tier", "Gap Reason"},
	}
	for _, op := range ops {
		des := op.DesiredSAM
		if des <= 0 {
			des = op.SAM
		}
		plan := op.PlanningSAM
		if plan <= 0 {
			if op.BestSAMAchieved > 0 {
				plan = op.BestSAMAchieved
			} else {
				plan = des
			}
		}
		mc := op.MachineID
		if mc == "" {
			mc = op.WorkstationID
		}
		sharePct := op.OperatorAlloc * 100.0
		if sharePct <= 0 || sharePct > 100.0 {
			if op.OperatorID != "" {
				sharePct = 100.0
			} else {
				sharePct = 0.0
			}
		}
		rows = append(rows, []string{
			fmt.Sprintf("%d", op.SlNo),
			op.Section,
			op.OperationID,
			op.Description,
			op.MachineType,
			fmt.Sprintf("%.2f", des),
			fmt.Sprintf("%.2f", op.BestSAMAchieved),
			fmt.Sprintf("%.2f", op.AverageSAM),
			fmt.Sprintf("%.2f", plan),
			fmt.Sprintf("%.2f", op.TheoreticalOps),
			fmt.Sprintf("%.2f", op.TargetHr),
			op.OperatorID,
			fmt.Sprintf("%d", op.OperationOrder),
			fmt.Sprintf("%.1f", sharePct),
			fmt.Sprintf("%.1f", op.OperatorEffPct),
			fmt.Sprintf("%.2f", op.AssignedCapHr),
			mc,
			op.ReaderID,
			fmt.Sprintf("%.1f", op.BalancePct),
			op.BalanceColor,
			op.GapReason,
		})
	}

	xlsxBytes, err := buildMinimalXLSXV69("OperationBulletin", rows)
	if err != nil {
		http.Error(w, "Failed to generate Excel workbook", http.StatusInternalServerError)
		return
	}
	fname := fmt.Sprintf("OB_%s_%s_v%d.xlsx", styleCode, poNumber, versionNo)
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fname))
	_, _ = w.Write(xlsxBytes)
}
