// Author: Sunil Jain, CyberinQ LLC
package main

import (
	"fmt"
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

func TestExactMachineRosterNoDoubleCountingAndCanonicalFlow(t *testing.T) {
	// Intentionally supply inverted sections (Assembly first, Prep last) and distinct machines
	ops := []operationBulletinOp{
		{Section: "Assembly", OperationID: "A1", Description: "Outseam CS", MachineType: "SNCS", SAM: 1.40, NoOfWS: 1},
		{Section: "Finishing & Packing", OperationID: "F1", Description: "Pack", MachineType: "HELPER", SAM: 0.90, NoOfWS: 1},
		{Section: "Back Section", OperationID: "B1", Description: "Welt APW", MachineType: "APW", SAM: 1.50, NoOfWS: 1},
		{Section: "Prep & Fusing", OperationID: "P1", Description: "Fuse", MachineType: "FUSING", SAM: 0.50, NoOfWS: 1},
	}
	// Factory owns 5 SNLS only — must NOT credit SNCS or APW!
	owned := map[string]int{"SINGLE_NEEDLE_LOCKSTITCH": 5}
	computed, sum := computeOperationBulletin(ops, 480, 70, 0, owned)

	// Canonical 5-stage section order must be enforced: Prep -> Back -> Assembly -> Finishing
	wantOrder := []string{"Prep & Fusing", "Back Section", "Assembly", "Finishing & Packing"}
	for i, want := range wantOrder {
		if computed[i].Section != want {
			t.Fatalf("op[%d].Section = %q, want %q", i, computed[i].Section, want)
		}
	}

	// Verify zero double-counting across SNLS vs SNCS vs APW
	for _, m := range sum.MachinerySummary {
		switch m.MachineType {
		case "SNLS":
			if m.OwnedCount != 5 {
				t.Fatalf("SNLS OwnedCount = %d, want 5", m.OwnedCount)
			}
		case "SNCS", "APW", "SNEC":
			if m.OwnedCount != 0 {
				t.Fatalf("%s falsely inherited OwnedCount = %d (double-counting bug)", m.MachineType, m.OwnedCount)
			}
		}
	}
	if sum.MachineShortageCount < 2 {
		t.Fatalf("expected shortages for APW and SNCS, got %d (%v)", sum.MachineShortageCount, sum.MachineShortages)
	}
	// Honest bottleneck capacity vs theoretical peak
	// effShift = 480 * 0.70 = 336; maxCycle = 1.50 -> AchievableTarget = floor(336 / 1.50) = 224
	if sum.AchievableTarget != 224 {
		t.Fatalf("AchievableTarget = %d, want 224", sum.AchievableTarget)
	}
	if sum.AchievableTarget >= sum.PeakTarget {
		t.Fatalf("expected AchievableTarget (%d) < PeakTarget (%d) on unbalanced line", sum.AchievableTarget, sum.PeakTarget)
	}
	// Fabric sanitizer must remove duplicate GSM
	if got := sanitizeFabricLabel("100% POLYESTER · 189 GSM GSM"); got != "100% POLYESTER · 189 GSM" {
		t.Fatalf("sanitizeFabricLabel = %q", got)
	}
}

func TestAutoBalanceLiftsEfficiencyAndClubsWorkstations(t *testing.T) {
	// Deliberately unbalanced flat 1.0 W/S line (~55% balance eff)
	ops := []operationBulletinOp{
		{Section: "Back Section", OperationID: "B1", Description: "Back Dart", MachineType: "SNLS", SAM: 0.30, NoOfWS: 1},
		{Section: "Back Section", OperationID: "B2", Description: "Back Tack", MachineType: "SNLS", SAM: 0.35, NoOfWS: 1},
		{Section: "Back Section", OperationID: "B3", Description: "Welt Pocket", MachineType: "APW", SAM: 1.50, NoOfWS: 1},
		{Section: "Assembly", OperationID: "A1", Description: "Side Seam", MachineType: "SNCS", SAM: 1.40, NoOfWS: 1},
		{Section: "Assembly", OperationID: "A2", Description: "Button Sew", MachineType: "BUTTON STITCH", SAM: 0.35, NoOfWS: 1},
		{Section: "Assembly", OperationID: "A3", Description: "Label Sew", MachineType: "SNLS", SAM: 0.30, NoOfWS: 1},
		{Section: "Quality & Pressing", OperationID: "Q1", Description: "Endline QC", MachineType: "CHECKER", SAM: 0.00, NoOfWS: 1},
	}
	rep := autoBalanceOperationBulletin(obBalanceRequest{
		Operations:          ops,
		ShiftMinutes:        480,
		TargetEfficiencyPct: 70,
		Mode:                "target",
		OrderQty:            16800,
		AvailableDays:       30,
		LineCount:           2,
		MinuteCost:          0.08,
		FOBPrice:            6.90,
	}, nil)

	if rep.AfterBalanceEffPct <= rep.BeforeBalanceEffPct {
		t.Fatalf("expected balance efficiency lift: before=%.1f%% after=%.1f%%", rep.BeforeBalanceEffPct, rep.AfterBalanceEffPct)
	}
	if rep.AfterBalanceEffPct < 75.0 {
		t.Fatalf("expected balanced efficiency >= 75%%, got %.1f%%", rep.AfterBalanceEffPct)
	}
	if rep.ClubbedWorkstations < 1 {
		t.Fatalf("expected at least 1 clubbed workstation (B1+B2), got %d", rep.ClubbedWorkstations)
	}
	if rep.DeliveryPlan == nil || rep.DeliveryPlan.EstimatedSewingDays <= 0 || rep.DeliveryPlan.CMCostPerPiece <= 0 {
		t.Fatalf("expected delivery feasibility + CM calculation, got %+v", rep.DeliveryPlan)
	}
	// Verify RFID auto-assigned NFC in sub-assembly and UHF in Assembly/QC
	if rep.Operations[0].ReaderID != "NFC-1" {
		t.Fatalf("expected NFC-1 in Back Section, got %q", rep.Operations[0].ReaderID)
	}
	last := rep.Operations[len(rep.Operations)-1]
	if !last.TrackValidate || last.ReaderID == "" {
		t.Fatalf("expected QC gate TrackValidate=true & UHF reader, got %+v", last)
	}
}

func TestPhase3MultiGarmentGenericOBSynthesis(t *testing.T) {
	catalog := defaultMasterOperationCatalog()

	// 1) Tailored Stretch Trouser (validates zero denim/duplicate collisions, French seam, open-seam CS, 4 buttons, 7 loops, CTQ)
	trouserPO := buyerSource{Segments: []buyerEvidence{{Ordinal: 1, Content: "ITEM DESCRIPTION: SLIM FF SOLID STRETCH TWILL PANT\nFABRIC CONTENT: 100% POLYESTER / 189 GSM\nNO BROKEN PREPACKS ALLOW\n24 PCS PER MASTER CARTON"}}}
	trouserTP := buyerSource{Segments: []buyerEvidence{{Ordinal: 1, Content: "SAVANE FLAT FRONT STRETCH TWILL PANT\nBACK DARTS 2 1/2 x 3/8\nBACK WELT POCKET\nFRONT POCKET BAG CLEAN FINISH FRENCH SEAM\nFRENCH FLY EXTENSION WITH PIPING\nINSEAM & OUTSEAM SERGE + CHAINSTITCH OPEN SEAM PRESS OPEN\nBLINDSTITCH BOTTOM HEM\n7 BELT LOOPS REGULAR, 9 BELT LOOPS EXTENDED WAIST 48+\n4-HOLE POLY HORN BUTTON (4 PCS)\n1ST PP APPROVED WITH CORRECTIONS: TRIM ALL THREADS, WAIST & THIGH OUT OF TOLERANCE"}}}
	trouserOpts := []buyerOrderOption{{
		PONumber: "PO-TR-1", StyleCode: "TR-01",
		SKUs:    []buyerSKU{{Color: "BLK", Size: "30", Quantity: 500}, {Color: "BLK", Size: "38", Quantity: 500}},
		Details: &buyerOrderDetails{ItemDesc: "SLIM FF SOLID STRETCH TWILL PANT", FabricContent: "100% POLYESTER", FabricWeightGSM: "189 GSM", PackingMode: "ASSORTED_PREPACK", PcsPerCarton: 24},
	}}
	trProfile := extractGarmentSpecProfile(trouserOpts, nil, trouserPO, trouserTP)
	trHints := synthesizeOBFromSpecProfile(catalog, &trProfile)

	if trProfile.GarmentFamily != "TROUSER_TAILORED" {
		t.Fatalf("expected TROUSER_TAILORED, got %q", trProfile.GarmentFamily)
	}
	if trProfile.BeltLoopCount != 7 {
		t.Fatalf("max waist 38 (<48) must resolve 7 belt loops, got %d", trProfile.BeltLoopCount)
	}
	if trProfile.BOMComponentCounts["buttons"] != 4 {
		t.Fatalf("expected 4 buttons, got %d", trProfile.BOMComponentCounts["buttons"])
	}
	if trProfile.FabricHandlingFactor <= 1.00 {
		t.Fatalf("stretch fabric should apply handling multiplier > 1.00, got %.2f", trProfile.FabricHandlingFactor)
	}
	seenCodes := map[string]bool{}
	var hasDart, hasYoke, hasShank, has4Hole, hasFrenchSeam, hasOpenCS, hasCTQ bool
	var totalSAM float64
	for _, h := range trHints {
		if seenCodes[h.OperationCode] {
			t.Fatalf("duplicate op code %q in synthesized trouser OB", h.OperationCode)
		}
		seenCodes[h.OperationCode] = true
		if h.OperationCode == "BK-DART" {
			hasDart = true
		}
		if h.OperationCode == "BK-YOKE" {
			hasYoke = true
		}
		if h.OperationCode == "AS-BTN-SHANK" {
			hasShank = true
		}
		if h.OperationCode == "AS-BTN-4H" {
			has4Hole = true
			if h.Frequency != 4 {
				t.Fatalf("AS-BTN-4H frequency = %d, want 4", h.Frequency)
			}
		}
		if h.OperationCode == "FR-PKT-FRENCH" {
			hasFrenchSeam = true
		}
		if h.OperationCode == "AS-OUT-CS" {
			hasOpenCS = true
		}
		if h.CTQNote != "" {
			hasCTQ = true
		}
		var v float64
		_, _ = fmt.Sscanf(h.DefaultSAM, "%f", &v)
		totalSAM += v
	}
	if !hasDart || hasYoke || hasShank || !has4Hole || !hasFrenchSeam || !hasOpenCS || !hasCTQ {
		t.Fatalf("trouser slot assertions failed: dart=%v yoke=%v shank=%v 4hole=%v french=%v openCS=%v ctq=%v",
			hasDart, hasYoke, hasShank, has4Hole, hasFrenchSeam, hasOpenCS, hasCTQ)
	}
	if totalSAM < 28.0 || totalSAM > 44.0 {
		t.Fatalf("realistic tailored trouser SAM should be ~30-40 min, got %.2f", totalSAM)
	}

	// 2) 5-Pocket Denim Jean (proves generic engine switches slots cleanly to Back Yoke, Patch Pocket, Shank Button, Lap-Fell!)
	denimTP := buyerSource{Segments: []buyerEvidence{{Ordinal: 1, Content: "5-POCKET INDIGO DENIM JEANS 360 GSM\nBACK YOKE, PATCH POCKETS, COIN POCKET, RIVETS, SHANK BUTTON, LAP FELL INSEAM"}}}
	denimProfile := extractGarmentSpecProfile(nil, nil, buyerSource{}, denimTP)
	denimHints := synthesizeOBFromSpecProfile(catalog, &denimProfile)
	if denimProfile.GarmentFamily != "DENIM_5POCKET" {
		t.Fatalf("expected DENIM_5POCKET, got %q", denimProfile.GarmentFamily)
	}
	denimCodes := map[string]bool{}
	for _, h := range denimHints {
		denimCodes[h.OperationCode] = true
	}
	if !denimCodes["BK-YOKE"] || denimCodes["BK-DART"] || !denimCodes["BK-PATCH-MK"] || denimCodes["BK-WELT-APW"] || !denimCodes["AS-BTN-SHANK"] {
		t.Fatalf("denim slot resolution failed: %+v", denimProfile.FeatureSlots)
	}

	// 3) Knit Crew-Neck Tee (proves generic scalability to completely different garment family!)
	knitTP := buyerSource{Segments: []buyerEvidence{{Ordinal: 1, Content: "SINGLE JERSEY KNIT T-SHIRT 180 GSM\nCREW NECK RIB NECKBAND, COVERSTITCH HEM"}}}
	knitProfile := extractGarmentSpecProfile(nil, nil, buyerSource{}, knitTP)
	knitHints := synthesizeOBFromSpecProfile(catalog, &knitProfile)
	if knitProfile.GarmentFamily != "KNIT_TOP" {
		t.Fatalf("expected KNIT_TOP, got %q", knitProfile.GarmentFamily)
	}
	if len(knitHints) < 6 {
		t.Fatalf("expected knit tee ops, got %d", len(knitHints))
	}
	for _, h := range knitHints {
		if h.OperationCode == "BK-YOKE" || h.OperationCode == "BK-WELT-APW" || h.OperationCode == "WB-CURTAIN" {
			t.Fatalf("trouser/denim op %q leaked into KNIT_TOP OB!", h.OperationCode)
		}
	}
}
