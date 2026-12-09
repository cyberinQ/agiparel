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

func TestOperatorEfficiencyModulationV65(t *testing.T) {
	// Every brand-new operator begins at 100.0%
	if eff := computeAccumulatedOperatorEffV65(0, 0); eff != 100.0 {
		t.Fatalf("expected new operator to start at 100.0%%, got %.1f%%", eff)
	}
	// After 1 shift (480 min) at 70% pace (336 earned min), efficiency modulates down smoothly from 100% -> 80%
	eff1 := computeAccumulatedOperatorEffV65(336, 480)
	if eff1 >= 100.0 || eff1 <= 70.0 {
		t.Fatalf("expected smooth modulation between 70%% and 100%%, got %.1f%%", eff1)
	}
	// After 10 shifts (4800 min) at 70% pace (3360 earned min), converges tightly near ~71.4%
	eff10 := computeAccumulatedOperatorEffV65(3360, 4800)
	if eff10 < 70.0 || eff10 > 73.0 {
		t.Fatalf("expected long-run convergence near 71.4%%, got %.1f%%", eff10)
	}
}

func TestOBOperatorEffAndManagerOverridesV65(t *testing.T) {
	hrOv := 95
	dayOv := 760
	ops := []operationBulletinOp{
		{Section: "Back Section", OperationID: "OP-1", Description: "Welt Pocket", MachineType: "APW", SAM: 1.0, NoOfWS: 1, OperatorEffPct: 75.0},
		{Section: "Front Section", OperationID: "OP-2", Description: "Zipper Fly", MachineType: "SNLS", SAM: 0.6, NoOfWS: 1, OperatorEffPct: 100.0, TargetPerHrOverride: &hrOv, TargetPerDayOverride: &dayOv},
		{Section: "Assembly", OperationID: "OP-3", Description: "Side Seam", MachineType: "5T O/L", SAM: 0.5, NoOfWS: 1},
		{Section: "Assembly", OperationID: "OP-4", Description: "Bottom Hem", MachineType: "BLIND STITCH", SAM: 0.4, NoOfWS: 1},
	}
	resOps, sum := computeOperationBulletin(ops, 480, 70, 0, nil)
	if resOps[0].TargetPerHr != 45 {
		t.Fatalf("expected OP-1 @ 75%% eff (SAM 1.0) to yield 45/hr, got %d", resOps[0].TargetPerHr)
	}
	if resOps[1].TargetPerHr != 95 || resOps[1].TargetPerDay != 760 {
		t.Fatalf("expected manager overrides (95/hr, 760/day) preserved, got %d/%d", resOps[1].TargetPerHr, resOps[1].TargetPerDay)
	}
	if resOps[2].OperatorEffPct != 100.0 {
		t.Fatalf("expected unset OperatorEffPct to default to 100.0%%, got %.1f%%", resOps[2].OperatorEffPct)
	}
	if len(sum.GovernanceWarnings) == 0 {
		t.Fatal("expected bottleneck/efficiency warning with suggested fix")
	}
	for _, w := range sum.GovernanceWarnings {
		if len(w) < 20 || !containsSubstr(w, "Suggested fix:") {
			t.Fatalf("every OB warning must include a Suggested fix, got: %q", w)
		}
	}
}

func TestFitFactoryMachinesEliminatesShortagesV65(t *testing.T) {
	// Factory only owns 5 SNLS and 2 4T O/L — zero APW, zero 3T O/L, zero BLIND STITCH
	owned := map[string]int{
		"SINGLE_NEEDLE_LOCKSTITCH": 5,
		"OVERLOCK_4_THREAD":        2,
	}
	ops := []operationBulletinOp{
		{Section: "Back", OperationID: "B1", Description: "Welt Pocket", MachineType: "APW", SAM: 1.2, NoOfWS: 2},
		{Section: "Front", OperationID: "F1", Description: "Serging", MachineType: "3T O/L", SAM: 0.6, NoOfWS: 2},
		{Section: "Assembly", OperationID: "A1", Description: "Side Join", MachineType: "SNLS", SAM: 1.5, NoOfWS: 4},
		{Section: "Assembly", OperationID: "A2", Description: "Bottom Hem", MachineType: "BLIND STITCH", SAM: 0.7, NoOfWS: 1},
	}
	rep := autoBalanceOperationBulletin(obBalanceRequest{
		Operations:          ops,
		ShiftMinutes:        480,
		TargetEfficiencyPct: 70,
		Mode:                "roster",
	}, owned)
	if rep.SubstitutedCount < 3 {
		t.Fatalf("expected >= 3 unowned specialty machine substitutions, got %d (%v)", rep.SubstitutedCount, rep.Substitutions)
	}
	if rep.Summary.MachineShortageCount != 0 {
		t.Fatalf("expected 0 machine shortages after Fit Factory Machines, got %d: %v", rep.Summary.MachineShortageCount, rep.Summary.MachineShortages)
	}
}

func TestExtractTechPackInquiryProfileV65(t *testing.T) {
	bom := buyerSource{
		ID:       "DOC-TP1",
		Filename: "SWBS9064 -Teckpack.pdf",
		Segments: []buyerEvidence{
			{Ordinal: 1, Kind: "PAGE", Content: "SAVANE SWBS9064 SPRING 2019 Summary [1050800] SUB - SUPREME INTERNATIONAL BOTTOMS Fab.Ref.#: WA16637-RISSONE Description: SLIM FF SOLID STRETCH TWILL PANT\nFabric: 100% POLYESTER 189 GSM\nColorways: 001 BLACK, 410 NAVY, 250 KHAKI"},
			{Ordinal: 2, Kind: "PAGE", Content: "SAVANE SWBS9064 GSpecs_27059_DNU [1049681] 26 28 30 DO NOT USE"},
			{Ordinal: 3, Kind: "PAGE", Content: "SAVANE SWBS9064 GSpecs_27059 [linked-1259050] POM TOL 28 30 32 34 36 38 40 42"},
		},
	}
	hints := []buyerBOMHint{
		{Component: "Shell Fabric", MaterialLabel: "Stretch Twill", Colorways: "001 BLACK, 410 NAVY, 250 KHAKI"},
	}
	prof := extractTechPackInquiryProfile(bom, hints, nil)
	if prof.StyleCode != "SWBS9064" {
		t.Fatalf("expected StyleCode SWBS9064, got %q", prof.StyleCode)
	}
	if !containsSubstr(prof.Buyer, "SUPREME INTERNATIONAL") || !containsSubstr(prof.Buyer, "SAVANE") {
		t.Fatalf("expected Buyer/Brand to include SUPREME INTERNATIONAL & SAVANE, got %q", prof.Buyer)
	}
	if prof.Season != "SPRING 2019" {
		t.Fatalf("expected Season SPRING 2019, got %q", prof.Season)
	}
	if prof.FabricRef != "WA16637-RISSONE" || prof.FabricGSM != "189 GSM" {
		t.Fatalf("unexpected fabric extraction: ref=%q gsm=%q content=%q", prof.FabricRef, prof.FabricGSM, prof.FabricContent)
	}
	if len(prof.Colors) < 3 {
		t.Fatalf("expected 3 extracted colors, got %v", prof.Colors)
	}
	if len(prof.Sizes) != 8 || prof.Sizes[0] != "28" || prof.Sizes[7] != "42" {
		t.Fatalf("expected graded sizes 28..42 (skipping DNU), got %v", prof.Sizes)
	}
}

func containsSubstr(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
