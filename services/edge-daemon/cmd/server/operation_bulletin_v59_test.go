// Author: Sunil Jain, CyberinQ LLC
package main

import (
	"math"
	"testing"
)

func TestComputeOperationBulletinMatchesCustomerPDFMetrics(t *testing.T) {
	// Representative cross-section mirroring the customer's SWBS-9064 PDF totals:
	// Machine SAM = 26.24 across 68.00 W/S, Helper SAM = 6.15 across 15.50 W/S,
	// I-TABLE SAM = 3.30 across 8.50 W/S, CHECKER SAM = 0.00 across 8.00 W/S.
	// Expected: Total SAM = 35.69, Direct Manpower = 92.00, Total Manpower = 100,
	// Basic Pitch Time = 0.39, Peak Target = 1237, Peak Pcs/Mc = 18.
	ops := []operationBulletinOp{
		{Section: "Back Section", OperationID: "PB199", Description: "Back Panel Serging", Frequency: 2, ReaderID: "NFC-1", MachineType: "3T O/L", SkillGrade: "B", SAM: 0.75, NoOfWS: 2.0, TrackBundleAlone: true},
		{Section: "Back Section", OperationID: "PB045", Description: "Back Welt Pocket Make", Frequency: 2, ReaderID: "NFC-5", MachineType: "APW", SkillGrade: "A", SAM: 6.49, NoOfWS: 16.0, TrackBundleAlone: true},
		{Section: "Back Section", OperationID: "PR-B1", Description: "Back Pocket Pressing", Frequency: 2, ReaderID: "NFC-8", MachineType: "I-TABLE", SkillGrade: "B", SAM: 1.30, NoOfWS: 3.5, TrackBundleAlone: true},
		{Section: "Back Section", OperationID: "CH1", Description: "Back Section Checking", Frequency: 1, ReaderID: "NFC-10", MachineType: "CHECKER", SkillGrade: "B", SAM: 0.00, NoOfWS: 2.0, TrackValidate: true},
		{Section: "Front Section", OperationID: "PF002", Description: "Front Pocket & Fly Stitch", Frequency: 2, ReaderID: "NFC-15", MachineType: "SNLS", SkillGrade: "A", SAM: 8.50, NoOfWS: 22.0, TrackBundleAlone: true},
		{Section: "Front Section", OperationID: "HF01", Description: "Front Pocket Turning & Clipping", Frequency: 2, ReaderID: "NFC-18", MachineType: "HELPER", SkillGrade: "C", SAM: 3.15, NoOfWS: 8.0, TrackBundleAlone: true},
		{Section: "Waist Band Section", OperationID: "PW01", Description: "Waistband Attach & Curtain", Frequency: 1, ReaderID: "NFC-32", MachineType: "DNCS", SkillGrade: "A", SAM: 4.50, NoOfWS: 12.0, TrackBundleAlone: true},
		{Section: "Assembly", OperationID: "PA005", Description: "Side Seam, Inseam & Rise Join", Frequency: 2, ReaderID: "UHF-1", MachineType: "5T O/L", SkillGrade: "B", SAM: 4.00, NoOfWS: 11.0, TrackBundleWithBundle: true},
		{Section: "Assembly", OperationID: "PA040", Description: "Bartack & Keyhole Buttonhole", Frequency: 7, ReaderID: "UHF-12", MachineType: "BARTACK", SkillGrade: "B", SAM: 2.00, NoOfWS: 5.0, TrackSinglePc: true},
		{Section: "Assembly", OperationID: "PA055", Description: "Thread Trim & Hand Work", Frequency: 1, ReaderID: "UHF-20", MachineType: "HELPER", SkillGrade: "C", SAM: 3.00, NoOfWS: 7.5, TrackSinglePc: true},
		{Section: "Assembly", OperationID: "PA060", Description: "Final Steam Pressing", Frequency: 1, ReaderID: "UHF-30", MachineType: "I-TABLE", SkillGrade: "B", SAM: 2.00, NoOfWS: 5.0, TrackSinglePc: true},
		{Section: "Assembly", OperationID: "CH4", Description: "Final Quality Inspection", Frequency: 1, ReaderID: "UHF-37", MachineType: "CHECKER", SkillGrade: "A", SAM: 0.00, NoOfWS: 6.0, TrackValidate: true},
	}

	owned := map[string]int{
		"SINGLE_NEEDLE_LOCKSTITCH": 30,
		"OVERLOCK_3_THREAD":        4,
		"OVERLOCK_5_THREAD":        10, // shortage of 1 vs 11 needed
		"BARTACK":                  6,
	}

	computedOps, sum := computeOperationBulletin(ops, 480, 100, 0, owned)

	if len(computedOps) != len(ops) {
		t.Fatalf("expected %d ops, got %d", len(ops), len(computedOps))
	}
	if math.Abs(sum.TotalSAM-35.69) > 0.001 {
		t.Fatalf("TotalSAM = %.2f, want 35.69", sum.TotalSAM)
	}
	if math.Abs(sum.MachineSAM-26.24) > 0.001 {
		t.Fatalf("MachineSAM = %.2f, want 26.24", sum.MachineSAM)
	}
	if math.Abs(sum.ManualSAM-9.45) > 0.001 {
		t.Fatalf("ManualSAM = %.2f, want 9.45", sum.ManualSAM)
	}
	if math.Abs(sum.BasicPitchTime-0.39) > 0.001 {
		t.Fatalf("BasicPitchTime = %.2f, want 0.39", sum.BasicPitchTime)
	}
	if sum.PeakTarget != 1237 {
		t.Fatalf("PeakTarget = %d, want 1237", sum.PeakTarget)
	}
	if sum.PeakPcsPerMc != 18 {
		t.Fatalf("PeakPcsPerMc = %d, want 18", sum.PeakPcsPerMc)
	}
	if sum.NoOfOperators != 68 || sum.NoOfHelpers != 16 || sum.NoOfPressMen != 9 || sum.NoOfCheckers != 8 || sum.TotalManpower != 100 {
		t.Fatalf("manpower mismatch: ops=%d helpers=%d press=%d checkers=%d total=%d",
			sum.NoOfOperators, sum.NoOfHelpers, sum.NoOfPressMen, sum.NoOfCheckers, sum.TotalManpower)
	}
	// Check per-section SlNo resets to 1 in each section
	if computedOps[0].SlNo != 1 || computedOps[3].SlNo != 4 || computedOps[4].SlNo != 1 {
		t.Fatalf("unexpected SlNo sequence: %d, %d, %d", computedOps[0].SlNo, computedOps[3].SlNo, computedOps[4].SlNo)
	}
	// Check CHECKER gets target_per_hr=0 and target_per_day=peakTarget
	if computedOps[3].TargetPerHr != 0 || computedOps[3].TargetPerDay != 1237 {
		t.Fatalf("CHECKER targets wrong: hr=%d day=%d", computedOps[3].TargetPerHr, computedOps[3].TargetPerDay)
	}
	// Check 21 standard machinery rows + 3 manual rows
	if len(sum.MachinerySummary) != len(standardIEMachineTypes) {
		t.Fatalf("expected %d machinery summary rows, got %d", len(standardIEMachineTypes), len(sum.MachinerySummary))
	}
	if len(sum.ManualSummary) != 3 {
		t.Fatalf("expected 3 manual summary rows, got %d", len(sum.ManualSummary))
	}
	// Verify roster gap detection for 5T O/L (need 11, owned 10 => gap -1)
	found5T := false
	for _, r := range sum.MachinerySummary {
		if r.MachineType == "5T O/L" {
			found5T = true
			if r.NoOfMachines != 11 || r.OwnedCount != 10 || r.Gap != -1 {
				t.Fatalf("5T O/L summary mismatch: %+v", r)
			}
		}
	}
	if !found5T {
		t.Fatalf("5T O/L missing from MachinerySummary")
	}
	// Verify bottleneck detected
	if sum.BottleneckOperationID == "" || sum.LineBalanceEffPct <= 0 {
		t.Fatalf("expected bottleneck and line balance efficiency, got op=%q eff=%.1f", sum.BottleneckOperationID, sum.LineBalanceEffPct)
	}
}

func TestNormalizeIEMachineTypeAndCanonicalMapping(t *testing.T) {
	cases := []struct {
		in    string
		ie    string
		canon string
	}{
		{"SINGLE_NEEDLE_LOCKSTITCH", "SNLS", "SINGLE_NEEDLE_LOCKSTITCH"},
		{"OVERLOCK_4_THREAD", "4T O/L", "OVERLOCK_4_THREAD"},
		{"3T O/L", "3T O/L", "OVERLOCK_3_THREAD"},
		{"GRAVITY_STEAM_PRESS", "I-TABLE", "GRAVITY_STEAM_PRESS"},
		{"BUTTONHOLE_INDEXER", "KEY HOLE", "BUTTONHOLE_INDEXER"},
		{"BUTTON_SEWER", "BUTTON STITCH", "BUTTON_SEWER"},
		{"CHECKER", "CHECKER", "QC_CHECKER"},
		{"HELPER", "HELPER", "MANUAL_HELPER"},
	}
	for _, tc := range cases {
		if got := normalizeIEMachineType(tc.in); got != tc.ie {
			t.Errorf("normalizeIEMachineType(%q) = %q, want %q", tc.in, got, tc.ie)
		}
		if got := canonicalMachineClassForIECode(tc.in); got != tc.canon {
			t.Errorf("canonicalMachineClassForIECode(%q) = %q, want %q", tc.in, got, tc.canon)
		}
	}
}

func TestBulletinApprovalDigestDeterministic(t *testing.T) {
	rec := operationBulletinRecord{
		StyleCode: "SWBS9064", PONumber: "02-BC-3853", VersionNo: 1,
		Buyer: "Perry Ellis", ShiftMinutes: 480, TargetEfficiencyPct: 100,
		Operations: []operationBulletinOp{{Section: "Back Section", OperationID: "PB199", Description: "Back Panel Serging", MachineType: "3T O/L", SAM: 0.75, NoOfWS: 2}},
	}
	d1 := computeBulletinApprovalDigest(rec)
	d2 := computeBulletinApprovalDigest(rec)
	if len(d1) != 64 || d1 != d2 {
		t.Fatalf("digest not deterministic: %q vs %q", d1, d2)
	}
	rec.Operations[0].SAM = 0.80
	d3 := computeBulletinApprovalDigest(rec)
	if d3 == d1 {
		t.Fatalf("digest did not change after SAM edit")
	}
}
