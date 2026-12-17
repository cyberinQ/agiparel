// Author: Sunil Jain, CyberinQ LLC
package main

import (
	"database/sql"
	"encoding/json"
	"math"
	"testing"
	"time"
)

func TestOBSeparationOfDutiesV70(t *testing.T) {
	// Self-approval must always be blocked
	if err := checkOBSeparationOfDutiesV70("IE-01", "IE-01", "", "SUBMITTED"); err == nil {
		t.Fatalf("expected self-approval error when approver == preparedBy")
	}
	if err := checkOBSeparationOfDutiesV70("PM-01", "IE-01", "PM-01", "CHANGE_FOR_APPROVAL"); err == nil {
		t.Fatalf("expected self-approval error when approver == proposedBy")
	}
	// Distinct PM approving IE submission must succeed
	if err := checkOBSeparationOfDutiesV70("PM-01", "IE-01", "", "SUBMITTED"); err != nil {
		t.Fatalf("unexpected error for valid distinct approver: %v", err)
	}
}

func TestValidateIntraBulletinReaderUniquenessV70(t *testing.T) {
	// Same reader on two different workstations in one bulletin must fail
	dupOps := []operationBulletinOp{
		{OperationID: "OP-10", WorkstationID: "WS-01", OperatorID: "EMP-01", ReaderID: "RDR-01"},
		{OperationID: "OP-20", WorkstationID: "WS-02", OperatorID: "EMP-02", ReaderID: "RDR-01"},
	}
	if err := validateIntraBulletinReaderUniquenessV70(dupOps); err == nil {
		t.Fatalf("expected error when RDR-01 is assigned to two workstations in the same bulletin")
	}

	// Same operator sharing a reader across 1st and 2nd operation on the same workstation must succeed
	sharedOp := []operationBulletinOp{
		{OperationID: "OP-10", WorkstationID: "WS-01", OperatorID: "EMP-01", ReaderID: "RDR-01"},
		{OperationID: "OP-20", WorkstationID: "WS-01", OperatorID: "EMP-01", ReaderID: "RDR-01"},
	}
	if err := validateIntraBulletinReaderUniquenessV70(sharedOp); err != nil {
		t.Fatalf("unexpected error for same operator 1st/2nd op sharing reader: %v", err)
	}
}

func TestExtractBlocksForBulletinRowV70MultiLine(t *testing.T) {
	vf := time.Date(2027, 5, 10, 9, 0, 0, 0, time.UTC)
	vt := time.Date(2027, 5, 24, 17, 30, 0, 0, time.UTC)
	opsRaw, _ := json.Marshal([]operationBulletinOp{
		{OperationID: "OP-10", OperatorID: "EMP-01", MachineID: "MC-01", ReaderID: "RDR-01"},
	})
	lpRaw := []byte(`[
		{"line_id":"LINE-01","planned_start":"2027-05-10T09:00","planned_end":"2027-05-17T17:30"},
		{"line_id":"LINE-02","planned_start":"2027-05-11T09:00","planned_end":"2027-05-18T17:30"}
	]`)
	blocks := extractBlocksForBulletinRowV70("BUL-1", "ST-118", "PO-9", "APPROVED", "LINE-01", vf, vt, sql.NullTime{}, opsRaw, lpRaw)
	if len(blocks) != 2 {
		t.Fatalf("expected 2 multi-line resource blocks, got %d", len(blocks))
	}
	if blocks[0].LineID != "LINE-01" || blocks[1].LineID != "LINE-02" {
		t.Fatalf("unexpected line IDs: %+v", blocks)
	}
}

func TestXLSXRoundTripV70(t *testing.T) {
	xlsxBytes, err := buildMinimalXLSXV69("Lines", [][]string{
		{"line_id", "name", "workstation_count"},
		{"LINE-01", "Sewing Line 1", "36"},
	})
	if err != nil {
		t.Fatalf("buildMinimalXLSXV69 error: %v", err)
	}
	rows, err := parseXLSXRowsV70(xlsxBytes)
	if err != nil {
		t.Fatalf("parseXLSXRowsV70 error: %v", err)
	}
	if len(rows) != 2 || len(rows[1]) != 3 || rows[1][0] != "LINE-01" || rows[1][2] != "36" {
		t.Fatalf("unexpected parsed XLSX rows: %+v", rows)
	}
}

func TestSAMConsistencyAndMultiOpDedupV71(t *testing.T) {
	// 1. PlanningSAM prefers BestSAMAchieved when > 0, else DesiredSAM; SAM tracks PlanningSAM.
	// 2. Multi-operator assignment (3 operators sharing same OperationID) counts SAM once (0.80)
	//    while counting all 3 workstations (3.00 W/S).
	ops := []operationBulletinOp{
		{
			Section:         "Front Section",
			OperationID:     "FR-OP-10",
			Description:     "Attach Pocket",
			MachineType:     "SNLS",
			DesiredSAM:      1.00,
			BestSAMAchieved: 0.80,
			AverageSAM:      0.92,
			OperatorID:      "EMP-01",
			NoOfWS:          1.0,
		},
		{
			Section:         "Front Section",
			OperationID:     "FR-OP-10",
			Description:     "Attach Pocket",
			MachineType:     "SNLS",
			DesiredSAM:      1.00,
			BestSAMAchieved: 0.80,
			AverageSAM:      0.92,
			OperatorID:      "EMP-02",
			NoOfWS:          1.0,
		},
		{
			Section:         "Front Section",
			OperationID:     "FR-OP-10",
			Description:     "Attach Pocket",
			MachineType:     "SNLS",
			DesiredSAM:      1.00,
			BestSAMAchieved: 0.80,
			AverageSAM:      0.92,
			OperatorID:      "EMP-03",
			NoOfWS:          1.0,
		},
	}
	computed, sum := computeOperationBulletin(ops, 480, 100, 0, nil)
	if len(computed) != 3 {
		t.Fatalf("expected 3 operation rows, got %d", len(computed))
	}
	for i, c := range computed {
		if math.Abs(c.PlanningSAM-0.80) > 0.001 || math.Abs(c.SAM-0.80) > 0.001 {
			t.Fatalf("row %d PlanningSAM=%.2f SAM=%.2f, want 0.80", i, c.PlanningSAM, c.SAM)
		}
	}
	if math.Abs(sum.TotalSAM-0.80) > 0.001 {
		t.Fatalf("TotalSAM = %.2f, want 0.80 (multi-operator split must not triple-count SAM)", sum.TotalSAM)
	}
	if math.Abs(sum.TotalWSTotal-3.00) > 0.001 {
		t.Fatalf("TotalWSTotal = %.2f, want 3.00", sum.TotalWSTotal)
	}
}

func TestEnrichOBBalanceMetricsWorkedExampleV71(t *testing.T) {
	// PRD p. 9 worked example:
	// PlanningSAM = 0.80, Target/Day = 1200, WorkingHrs = 8.0 -> TargetHr = 150.0, TheoreticalOps = 2.0
	// Op-A: Primary (100% share, 85% eff) -> 63.75 pcs/hr
	// Op-B: Primary (100% share, 80% eff) -> 60.00 pcs/hr
	// Op-C: 2nd op (90% decay * 90% avg = 81% eff, 40% share) -> 24.30 pcs/hr
	// Total = 148.05 pcs/hr -> Balance = 98.7% (AMBER)
	// Also test unassigned row (OperatorID == "") -> AssignedCapHr = 0, BalancePct = 0.0, RED.
	ops := []operationBulletinOp{
		{OperationID: "OP-C-PRIMARY", PlanningSAM: 0.80, SAM: 0.80, OperatorID: "OP-C", OperatorEffPct: 90, OperatorAlloc: 0.60, MachineType: "SNLS"},
		{OperationID: "OP-10", PlanningSAM: 0.80, SAM: 0.80, OperatorID: "OP-A", OperatorEffPct: 85, OperatorAlloc: 1.00, MachineType: "SNLS"},
		{OperationID: "OP-10", PlanningSAM: 0.80, SAM: 0.80, OperatorID: "OP-B", OperatorEffPct: 80, OperatorAlloc: 1.00, MachineType: "SNLS"},
		{OperationID: "OP-10", PlanningSAM: 0.80, SAM: 0.80, OperatorID: "OP-C", OperatorEffPct: 90, OperatorAlloc: 0.40, MachineType: "SNLS"},
		{OperationID: "OP-UNASSIGNED", PlanningSAM: 0.80, SAM: 0.80, OperatorID: "", MachineType: "SNLS"},
	}
	res := enrichOBBalanceMetricsV71(ops, 1200, 8.0, 90.0, 80.0, 100.0, 90.0, 75.0)
	if math.Abs(res[1].TargetHr-150.0) > 0.01 {
		t.Fatalf("TargetHr = %.2f, want 150.00", res[1].TargetHr)
	}
	if math.Abs(res[1].TheoreticalOps-2.0) > 0.01 {
		t.Fatalf("TheoreticalOps = %.2f, want 2.00", res[1].TheoreticalOps)
	}
	if math.Abs(res[1].AssignedCapHr-148.05) > 0.01 {
		t.Fatalf("AssignedCapHr = %.2f, want 148.05", res[1].AssignedCapHr)
	}
	if math.Abs(res[1].BalancePct-98.7) > 0.1 || res[1].BalanceColor != "AMBER" {
		t.Fatalf("Balance = %.1f%% (%s), want 98.7%% (AMBER)", res[1].BalancePct, res[1].BalanceColor)
	}
	if res[3].OperationOrder != 2 {
		t.Fatalf("OP-C OperationOrder = %d, want 2", res[3].OperationOrder)
	}
	if res[4].AssignedCapHr != 0 || res[4].BalancePct != 0 || res[4].BalanceColor != "RED" {
		t.Fatalf("unassigned row must yield 0 cap / 0%% / RED, got %+v", res[4])
	}
}

func TestComputeBreakOverlapMinsV71(t *testing.T) {
	breaks := []obTimeWindowV69{{Start: "13:00", End: "13:30"}}
	s1 := time.Date(2027, 5, 5, 9, 0, 0, 0, time.UTC)
	e1 := time.Date(2027, 5, 5, 17, 30, 0, 0, time.UTC)
	if got := computeScheduledBreakOverlapMinsV71(breaks, s1, e1); math.Abs(got-30.0) > 0.01 {
		t.Fatalf("full-day shift break overlap = %.2f, want 30.00", got)
	}
	s2 := time.Date(2027, 5, 5, 9, 0, 0, 0, time.UTC)
	e2 := time.Date(2027, 5, 5, 12, 0, 0, 0, time.UTC)
	if got := computeScheduledBreakOverlapMinsV71(breaks, s2, e2); got != 0 {
		t.Fatalf("morning-only session break overlap = %.2f, want 0", got)
	}
}

func TestMultiShiftPlannedEndV71(t *testing.T) {
	base := obLinePlanInputV69{
		LineID:            "LINE-A",
		OrderQty:          16800,
		CutAllowancePct:   2,
		TargetPerDay:      1200,
		StartupHours:      17,
		LineAvailableFrom: "2027-05-05T10:00",
		Shifts:            []obTimeWindowV69{{Start: "09:00", End: "17:30"}},
		Breaks:            []obTimeWindowV69{{Start: "13:00", End: "13:30"}},
		WeeklyOffDays:     []string{"Sunday"},
	}
	res1, err := computeLinePlanV69(base)
	if err != nil {
		t.Fatalf("single shift plan failed: %v", err)
	}
	if res1.TotalPlannedHours != 132 || res1.PlannedEnd != "2027-05-24T14:30" {
		t.Fatalf("unexpected single shift baseline: hrs=%d end=%s", res1.TotalPlannedHours, res1.PlannedEnd)
	}

	dbl := base
	dbl.ShiftsPerDay = 2
	res2, err := computeLinePlanV69(dbl)
	if err != nil {
		t.Fatalf("double shift plan failed: %v", err)
	}
	if res2.TotalPlannedHours != 132 {
		t.Fatalf("TotalPlannedHours changed under 2x shift: got %d, want 132", res2.TotalPlannedHours)
	}
	if res2.PlannedEnd >= res1.PlannedEnd {
		t.Fatalf("expected 2x shift PlannedEnd (%s) earlier than 1x (%s)", res2.PlannedEnd, res1.PlannedEnd)
	}

	rng := base
	rng.ShiftOverrides = []obShiftRangeOverrideV71{{FromDate: "2027-05-10", ToDate: "2027-05-15", ShiftsPerDay: 3}}
	res3, err := computeLinePlanV69(rng)
	if err != nil {
		t.Fatalf("range override plan failed: %v", err)
	}
	if res3.TotalPlannedHours != 132 {
		t.Fatalf("TotalPlannedHours changed under range override: got %d, want 132", res3.TotalPlannedHours)
	}
	if res3.PlannedEnd >= res1.PlannedEnd {
		t.Fatalf("expected range override PlannedEnd (%s) earlier than 1x (%s)", res3.PlannedEnd, res1.PlannedEnd)
	}
}

func TestNormalizeOBV69MetaJSON(t *testing.T) {
	cases := []struct {
		name     string
		raw      json.RawMessage
		prefix   byte
		fallback string
		want     string
	}{
		{"empty_obj", nil, '{', "{}", "{}"},
		{"whitespace_obj", json.RawMessage("   \n\t "), '{', "{}", "{}"},
		{"null_obj", json.RawMessage("null"), '{', "{}", "{}"},
		{"invalid_json_obj", json.RawMessage("{bad"), '{', "{}", "{}"},
		{"wrong_type_arr_for_obj", json.RawMessage(`["a"]`), '{', "{}", "{}"},
		{"valid_obj", json.RawMessage(`  {"shifts_per_day":2} `), '{', "{}", `{"shifts_per_day":2}`},
		{"empty_arr", json.RawMessage(""), '[', "[]", "[]"},
		{"null_arr", json.RawMessage("null"), '[', "[]", "[]"},
		{"invalid_json_arr", json.RawMessage("[bad"), '[', "[]", "[]"},
		{"wrong_type_obj_for_arr", json.RawMessage(`{"a":1}`), '[', "[]", "[]"},
		{"valid_arr", json.RawMessage(` [{"line_id":"LINE-01"}] `), '[', "[]", `[{"line_id":"LINE-01"}]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := normalizeOBV69MetaJSON(tc.raw, tc.prefix, tc.fallback); got != tc.want {
				t.Fatalf("normalizeOBV69MetaJSON(%q, %q) = %q, want %q", string(tc.raw), tc.prefix, got, tc.want)
			}
		})
	}
}

func TestCustomShiftBreaksAndOffDaysPlannedEndV71(t *testing.T) {
	// 08:30 start + 8h work (480 min) + 15m break (11:00-11:15) + 30m break (13:00-13:30) = 17:15 end.
	// 2400 pcs @ 1200/day = 16h total (2 working days).
	base := obLinePlanInputV69{
		LineID:            "LINE-A",
		OrderQty:          2400,
		TargetPerDay:      1200,
		LineAvailableFrom: "2027-05-05T08:30",
		Shifts:            []obTimeWindowV69{{Start: "08:30", End: "17:15"}},
		Breaks: []obTimeWindowV69{
			{Start: "11:00", End: "11:15"},
			{Start: "13:00", End: "13:30"},
		},
		WeeklyOffDays:       []string{"Sunday"},
		WeeklyOffConfigured: true,
	}
	res, err := computeLinePlanV69(base)
	if err != nil {
		t.Fatalf("custom shift plan failed: %v", err)
	}
	if math.Abs(res.WorkingHoursPerDay-8.0) > 1e-6 {
		t.Fatalf("WorkingHoursPerDay = %.2f, want 8.00", res.WorkingHoursPerDay)
	}
	if res.PlannedEnd != "2027-05-06T17:15" {
		t.Fatalf("PlannedEnd = %s, want 2027-05-06T17:15", res.PlannedEnd)
	}

	// Marking 2027-05-06 as an off day pushes PlannedEnd out by 1 day to 2027-05-07T17:15.
	withOff := base
	withOff.Holidays = []string{"2027-05-06"}
	resOff, err := computeLinePlanV69(withOff)
	if err != nil {
		t.Fatalf("withOff plan failed: %v", err)
	}
	if resOff.PlannedEnd != "2027-05-07T17:15" {
		t.Fatalf("withOff PlannedEnd = %s, want 2027-05-07T17:15", resOff.PlannedEnd)
	}

	// Starting Saturday 2027-05-08 with Sunday weekly off normally ends Monday 2027-05-10T17:15;
	// overriding Sunday 2027-05-09 to working pulls PlannedEnd earlier to Sunday 2027-05-09T17:15.
	wknd := base
	wknd.LineAvailableFrom = "2027-05-08T08:30"
	resWkndOff, err := computeLinePlanV69(wknd)
	if err != nil || resWkndOff.PlannedEnd != "2027-05-10T17:15" {
		t.Fatalf("weekend with Sunday off: err=%v PlannedEnd=%s, want 2027-05-10T17:15", err, resWkndOff.PlannedEnd)
	}
	wknd.DayOverrides = []obDayOverrideV69{{Date: "2027-05-09", IsOff: false}}
	resWkndWork, err := computeLinePlanV69(wknd)
	if err != nil || resWkndWork.PlannedEnd != "2027-05-09T17:15" {
		t.Fatalf("weekend with Sunday work override: err=%v PlannedEnd=%s, want 2027-05-09T17:15", err, resWkndWork.PlannedEnd)
	}
}
