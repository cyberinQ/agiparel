// Author: Sunil Jain, CyberinQ LLC, 2026-11-28 — End-to-end Cut-SOP-2 (§3-§10) verification tests.
package sop2

import (
	"reflect"
	"testing"
	"time"
)

func TestSolveTargetsIntegerPieceBandsAndOpenedRollsFirst(t *testing.T) {
	solved, err := SolveTargetsPcs(TargetPieceRequest{
		SKUs: []SKUPieceBand{
			{Key: "NAVY|M", Ordered: 1000, MinExtraPcs: 20, MaxExtraPcs: 40},
		},
		POMinExtraPcs: 20,
		POMaxExtraPcs: 40,
		MaxCuts:       20,
		MaxStates:     100000,
		Markers: []Marker{
			{ID: "M06", FabricSKU: "FAB-1", Shade: "N1", LengthMM: 8500, WidthMM: 1700, TableLengthMM: 10000, MaxPlies: 60, MinutesPerCut: 80, Ratios: map[string]int64{"NAVY|M": 2}, Approved: true},
		},
	})
	if err != nil || !solved.Feasible || solved.TargetBySKU["NAVY|M"] < 1020 || solved.TargetBySKU["NAVY|M"] > 1040 {
		t.Fatalf("SolveTargetsPcs failed: %+v err=%v", solved, err)
	}

	// §6.4: Prefer already-opened rolls over sealed rolls on equal waste; §3.4 block unrelaxed rolls.
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	alloc, err := AllocateRolls(RollAllocationRequest{
		ReserveMM: 1000,
		AsOf:      now,
		Rolls: []Roll{
			{ID: "R-SEALED", PlantID: "P1", FabricSKU: "F1", Shade: "A", LengthMM: 30400, WidthMM: 1700, Inspected: true, Accepted: true, Relaxed: true, Opened: false},
			{ID: "R-OPENED", PlantID: "P1", FabricSKU: "F1", Shade: "A", LengthMM: 30400, WidthMM: 1700, Inspected: true, Accepted: true, Relaxed: true, Opened: true},
			{ID: "R-UNRELAXED", PlantID: "P1", FabricSKU: "F1", Shade: "A", LengthMM: 30400, WidthMM: 1700, Inspected: true, Accepted: true, Relaxed: false, RelaxReadyAt: now.Add(4 * time.Hour), Opened: true},
		},
		Lays: []LayDemand{{ID: "L1", PlantID: "P1", FabricSKU: "F1", Shade: "A", MarkerMM: 9800, WidthMM: 1700, Plies: 3}},
	})
	if err != nil || !alloc.Feasible || len(alloc.Assignments) != 1 || alloc.Assignments[0].RollID != "R-OPENED" {
		t.Fatalf("expected opened relaxed roll R-OPENED, got %+v err=%v", alloc, err)
	}
}

func TestRecalculateColourBlockOnActualPliesPreservesOtherColours(t *testing.T) {
	// Navy frozen target: S=60, M=120 across 2 planned cuts of 50 and 10 plies (ratio 1-2).
	// Cut 1 lays 48 plies instead of 50 => remaining cut becomes 12 plies, total stays 180 garments (1..180).
	navyCuts := []PlannedCutInput{
		{ColourCode: "NAVY", CutSeq: 1, Plies: 50, BundleMinPcs: 10, BundleMaxPcs: 30, OrderedSizesL2R: []string{"S", "M", "M"}},
		{ColourCode: "NAVY", CutSeq: 2, Plies: 10, BundleMinPcs: 10, BundleMaxPcs: 30, OrderedSizesL2R: []string{"S", "M", "M"}},
	}
	markers := []Marker{
		{ID: "MK-12", FabricSKU: "F1", Shade: "N1", LengthMM: 5000, WidthMM: 1600, TableLengthMM: 10000, MaxPlies: 100, MinutesPerCut: 30, Ratios: map[string]int64{"NAVY|S": 1, "NAVY|M": 2}, Approved: true},
	}
	updated, allocs, err := RecalculateColourBlockOnActualPlies(
		navyCuts, 1, 1, 1, 48,
		map[string]int64{"S": 60, "M": 120},
		markers,
	)
	if err != nil {
		t.Fatalf("recalc error: %v", err)
	}
	if len(updated) != 2 || updated[0].Plies != 48 || updated[1].Plies != 12 {
		t.Fatalf("expected plies [48, 12], got %+v", updated)
	}
	last := allocs[len(allocs)-1]
	if last.GarmentEnd != 180 {
		t.Fatalf("expected Navy block to end at garment 180 so Black (181..) never shifts, got %d", last.GarmentEnd)
	}

	// §9.2 5-bucket fabric reconciliation including ShortLaysMM
	bal, err := ReconcileFabric(FabricBalance{
		IssuedMM:          52400,
		PliesMM:           49000,
		ReserveUsedMM:     600,
		ShortLaysMM:       1800,
		ReserveReturnedMM: 1000,
	})
	if err != nil || !bal.Balanced || bal.DifferenceMM != 0 {
		t.Fatalf("expected 5-bucket balance, got %+v err=%v", bal, err)
	}
	_ = reflect.DeepEqual(updated, updated)
}
