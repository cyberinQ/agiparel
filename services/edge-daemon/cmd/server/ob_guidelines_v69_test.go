// Author: Sunil Jain, CyberinQ LLC
package main

import "testing"

func TestOBGuidelinesWorkedExampleV69(t *testing.T) {
	// Exact worked example from Operation bulletin: developer guidelines (pp. 8-9)
	res, err := computeLinePlanV69(obLinePlanInputV69{
		LineID:            "LINE-03",
		OrderQty:          16800,
		CutAllowancePct:   2.0,
		TargetPerDay:      1200,
		StartupHours:      17,
		LineAvailableFrom: "2027-05-05T10:00",
		DeliveryDate:      "2027-06-10",
		Shifts:            []obTimeWindowV69{{Start: "09:00", End: "17:30"}},
		Breaks:            []obTimeWindowV69{{Start: "13:00", End: "13:30"}},
		WeeklyOffDays:     []string{"Sunday"},
		Operations: []obOpBalanceInputV69{{
			OperationID: "OP-01",
			DesiredSAM:  0.80,
			Assignments: []obOpAssignInputV69{
				{OperatorID: "OP-A", OperationOrder: 1, EfficiencyPct: 85, TimeSharePct: 100},
				{OperatorID: "OP-B", OperationOrder: 1, EfficiencyPct: 80, TimeSharePct: 100},
				{OperatorID: "OP-C", OperationOrder: 2, EfficiencyPct: 90, TimeSharePct: 40},
			},
		}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.PlannedCutQty != 17136 || res.WorkingHoursPerDay != 8.0 || res.TargetPerHour != 150.0 || res.TotalPlannedHours != 132 {
		t.Fatalf("worked example header mismatch: %+v", res)
	}
	if res.PlannedEnd != "2027-05-24T14:30" {
		t.Fatalf("expected planned_end 2027-05-24T14:30, got %s", res.PlannedEnd)
	}
	op := res.Operations[0]
	if op.TheoreticalOps != 2.0 || op.AssignedCapPerHour != 148.05 || op.BalancePct != 98.7 || op.BalanceColor != "AMBER" {
		t.Fatalf("worked example op balance mismatch: %+v", op)
	}
}

func TestOBClashDetectionAndChangeDiffV69(t *testing.T) {
	clashes, nextFree, err := checkResourceClashesV69(
		obResourceBlockV69{
			BulletinID: "BUL-2", LineID: "LINE-03", Start: "2027-05-10T09:00", End: "2027-05-20T17:30",
			OperatorIDs: []string{"OP-A"}, MachineIDs: []string{"MC-1"}, ReaderIDs: []string{"R-1"},
		},
		[]obResourceBlockV69{
			{BulletinID: "BUL-1", StyleCode: "ST-118", Status: "SUBMITTED", LineID: "LINE-03", Start: "2027-05-05T10:00", End: "2027-05-24T14:30", OperatorIDs: []string{"OP-A"}, MachineIDs: []string{"MC-1"}, ReaderIDs: []string{"R-1"}},
			{BulletinID: "BUL-2", StyleCode: "ST-200", Status: "APPROVED", LineID: "LINE-03", Start: "2027-05-05T10:00", End: "2027-05-24T14:30", OperatorIDs: []string{"OP-A"}}, // own prior rev ignored
		},
	)
	if err != nil || len(clashes) != 4 || nextFree != "2027-05-24T14:30" {
		t.Fatalf("expected 4 clashes and next_free 2027-05-24T14:30, got %d clashes, nextFree=%s, err=%v", len(clashes), nextFree, err)
	}

	diff := computeOBChangeDiffV69(
		obResourceBlockV69{Start: "2027-05-05T10:00", End: "2027-05-24T14:30", OperatorIDs: []string{"OP-A", "OP-B"}},
		obResourceBlockV69{Start: "2027-05-05T10:00", End: "2027-05-26T14:30", OperatorIDs: []string{"OP-A", "OP-C"}},
	)
	if !diff.DateChanged || len(diff.AddedOperators) != 1 || diff.AddedOperators[0] != "OP-C" || len(diff.RemovedOperators) != 1 || diff.RemovedOperators[0] != "OP-B" {
		t.Fatalf("unexpected change diff: %+v", diff)
	}
}
