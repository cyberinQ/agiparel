// Author: Sunil Jain, CyberinQ LLC
// Unit tests for Closed-Loop Lifecycle (v64) Blocks A, B, C & D.
package main

import (
	"testing"
)

func TestMachineClassMatchingAndSubstitutionV64(t *testing.T) {
	if !machineClassMatchesV64("SNLS", "SINGLE_NEEDLE_LOCKSTITCH") {
		t.Fatal("expected SNLS to match SINGLE_NEEDLE_LOCKSTITCH")
	}
	if !machineClassMatchesV64("APW", "AUTO_POCKET_WELT") {
		t.Fatal("expected APW to match AUTO_POCKET_WELT")
	}
	if !machineClassMatchesV64("5T O/L", "OVERLOCK_5_THREAD") {
		t.Fatal("expected 5T O/L to match OVERLOCK_5_THREAD")
	}
	if machineClassMatchesV64("APW", "OVERLOCK_5_THREAD") {
		t.Fatal("expected APW NOT to match OVERLOCK_5_THREAD")
	}

	altCls, altShort, extraSAM, note := machineSubstituteOptionV64("AUTO_POCKET_WELT")
	if altCls != "SINGLE_NEEDLE_LOCKSTITCH" || altShort != "SNLS" || extraSAM <= 0 || note == "" {
		t.Fatalf("unexpected APW substitute: %s %s %.2f %s", altCls, altShort, extraSAM, note)
	}
	cutCls, cutShort, _, _ := machineSubstituteOptionV64("AUTOMATIC_CNC_CUTTER")
	if cutCls != "STRAIGHT_KNIFE_CUTTER" || cutShort == "SNLS" {
		t.Fatalf("cutting machine must never substitute to sewing SNLS: got %s / %s", cutCls, cutShort)
	}
	prsCls, prsShort, _, _ := machineSubstituteOptionV64("SUCTION_IRONING_TABLE")
	if prsCls != "GRAVITY_STEAM_PRESS" || prsShort != "I-TABLE" {
		t.Fatalf("pressing machine must substitute to I-TABLE: got %s / %s", prsCls, prsShort)
	}
}

func TestNormalizeShiftDateV64(t *testing.T) {
	if got := normalizeShiftDateV64("2026-12-09"); got != "2026-12-09" {
		t.Fatalf("expected 2026-12-09, got %s", got)
	}
	if got := normalizeShiftDateV64("invalid-date"); len(got) != 10 {
		t.Fatalf("expected fallback YYYY-MM-DD, got %s", got)
	}
}

func TestFiveLevelDailyPlanMathV64(t *testing.T) {
	// Verify deterministic 5-level calculation with realistic trouser/garment OB ops & morning absenteeism
	ops := []operationBulletinOp{
		{Section: "Prep & Fusing", OperationID: "OP-01", Description: "Fuse waistband", MachineType: "HELPER", SkillGrade: "C", SAM: 0.35, NoOfWS: 1},
		{Section: "Back Section", OperationID: "OP-02", Description: "Auto welt pocket", MachineType: "APW", SkillGrade: "A", SAM: 0.85, NoOfWS: 2},
		{Section: "Front Section", OperationID: "OP-03", Description: "Zipper fly attach", MachineType: "SNLS", SkillGrade: "A", SAM: 0.72, NoOfWS: 1},
		{Section: "Assembly", OperationID: "OP-04", Description: "Side seam overlock", MachineType: "5T O/L", SkillGrade: "B", SAM: 0.65, NoOfWS: 1},
	}
	workers := []attendanceWorkerRowV64{
		{WorkerID: "W1", EmployeeCode: "E01", Name: "Asha", PrimarySkill: "AUTO_POCKET_WELT", SkillGrade: "A", Status: "PRESENT", AssignedLineID: "LINE-01"},
		{WorkerID: "W2", EmployeeCode: "E02", Name: "Meera", PrimarySkill: "SINGLE_NEEDLE_LOCKSTITCH", SkillGrade: "A", Status: "PRESENT", AssignedLineID: "LINE-01"},
		{WorkerID: "W3", EmployeeCode: "E03", Name: "Rina", PrimarySkill: "OVERLOCK_5_THREAD", SkillGrade: "B", Status: "LATE", AssignedLineID: "LINE-01"},
		{WorkerID: "W4", EmployeeCode: "E04", Name: "Kiran", PrimarySkill: "AUTO_POCKET_WELT", SkillGrade: "A", Status: "ABSENT", AssignedLineID: "LINE-01"},
	}
	attCounts := map[string]int{"total": 4, "present": 2, "late": 1, "absent": 1}

	plan, err := computeFiveLevelDailyPlanV64(
		nil, nil, "t1", "2026-12-09", "LINE-01", "ob-1", "SWBS9064", "PO-100",
		1, 480, 70.0, 500, operationBulletinSummary{AchievableTarget: 500},
		ops, workers, attCounts,
	)
	if err != nil {
		t.Fatalf("computeFiveLevelDailyPlanV64 failed: %v", err)
	}
	if plan.SituationalLineTargetDay <= 0 || plan.SituationalLineTargetHr <= 0 {
		t.Fatalf("expected positive daily/hourly line targets, got %+v", plan)
	}
	if plan.ReasonCode != "OPERATOR_ABSENCE" {
		t.Fatalf("expected reason OPERATOR_ABSENCE, got %s", plan.ReasonCode)
	}
	if len(plan.HourlyTargets) != 8 {
		t.Fatalf("expected 8 shift hour slots, got %d", len(plan.HourlyTargets))
	}
	sumHr := 0
	for _, h := range plan.HourlyTargets {
		sumHr += h.TargetPcs
	}
	if sumHr != plan.SituationalLineTargetDay {
		t.Fatalf("hourly sum %d != daily target %d", sumHr, plan.SituationalLineTargetDay)
	}
	if len(plan.StationWorkerTargets) != 4 {
		t.Fatalf("expected 4 station targets, got %d", len(plan.StationWorkerTargets))
	}
	hasClubbed := false
	hasBottleneck := false
	for _, s := range plan.StationWorkerTargets {
		if s.IsClubbed {
			hasClubbed = true
		}
		if s.IsBottleneck {
			hasBottleneck = true
		}
		if s.MachineTargetHr <= 0 || s.WorkerTargetHr <= 0 {
			t.Fatalf("expected positive machine/worker hourly targets on %s", s.OperationCode)
		}
	}
	if !hasClubbed {
		t.Fatal("expected at least one clubbed station when 3 present workers cover 4 ops")
	}
	if !hasBottleneck {
		t.Fatal("expected bottleneck station to be marked")
	}
}
