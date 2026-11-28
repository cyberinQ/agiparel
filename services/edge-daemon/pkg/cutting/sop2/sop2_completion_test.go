package sop2

import (
	"math"
	"reflect"
	"testing"
)

func TestASTMFourPointScoringAnd40PtCeiling(t *testing.T) {
	cases := []struct {
		defect Defect
		want   int64
	}{
		{Defect{Type: "SLUB", AtMM: 1000, SizeMM: 50}, 1},
		{Defect{Type: "SLUB", AtMM: 2000, SizeMM: 120}, 2},
		{Defect{Type: "SLUB", AtMM: 3000, SizeMM: 200}, 3},
		{Defect{Type: "SLUB", AtMM: 4000, SizeMM: 260}, 4},
		{Defect{Type: "HOLE", AtMM: 5000, SizeMM: 5}, 4},
	}
	for _, tc := range cases {
		got, err := ScoreDefectPoints(tc.defect)
		if err != nil || got != tc.want {
			t.Fatalf("ScoreDefectPoints(%+v) = %d, %v; want %d", tc.defect, got, err, tc.want)
		}
	}

	score := ComputePointsPer100SqYd(30, 45720, 1524)
	if math.Abs(score-36.0) > 0.01 {
		t.Fatalf("expected 36.0 pts/100 sq yd, got %.4f", score)
	}

	policy := InspectionPolicy{
		MinUsableWidthMM:   1500,
		MaxDefectPoints:    40,
		MaxLengthLossBP:    100,
		RequiredSamples:    3,
		RequiredRelaxHours: 24,
	}
	passRoll := Inspection{
		RollID:          "ROLL-PASS-01",
		TicketLengthMM:  45720,
		ActualLengthMM:  45720,
		WidthSamplesMM:  []int64{1524, 1530, 1525},
		Shade:           "SHADE-A",
		RelaxationDone:  true,
		RelaxationHours: 24,
		Defects: []Defect{
			{Type: "SLUB", AtMM: 1000, SizeMM: 260},
			{Type: "SLUB", AtMM: 2000, SizeMM: 260},
		},
	}
	dec, err := InspectRoll4Point(passRoll, policy)
	if err != nil || !dec.Accepted || dec.Status != "ACCEPTED" {
		t.Fatalf("expected roll under 40 pts/100 sq yd to be ACCEPTED, got %+v err=%v", dec, err)
	}

	for i := 0; i < 8; i++ {
		passRoll.Defects = append(passRoll.Defects, Defect{Type: "HOLE", AtMM: int64(3000 + i*100), SizeMM: 10})
	}
	dec, err = InspectRoll4Point(passRoll, policy)
	if err != nil || dec.Accepted || dec.Status != "REJECTED" {
		t.Fatalf("expected roll > 40 pts/100 sq yd to be REJECTED, got %+v err=%v", dec, err)
	}
}

func TestValidateFrozenTargetsIntegerPieceBands(t *testing.T) {
	skus := []SKUPieceBand{
		{Key: "NAVY|S", Ordered: 500, MinExtraPcs: 10, MaxExtraPcs: 25},
		{Key: "NAVY|M", Ordered: 1000, MinExtraPcs: 20, MaxExtraPcs: 40},
	}
	validTargets := map[string]int64{
		"NAVY|S": 520,
		"NAVY|M": 1032,
	}
	if err := ValidateFrozenTargetsPcs(skus, validTargets, 35, 60); err != nil {
		t.Fatalf("expected valid integer piece target, got %v", err)
	}

	badSKU := map[string]int64{"NAVY|S": 505, "NAVY|M": 1032}
	if err := ValidateFrozenTargetsPcs(skus, badSKU, 35, 60); err == nil {
		t.Fatal("expected TARGET_OUTSIDE_SKU_PIECE_BAND error")
	}

	if err := ValidateFrozenTargetsPcs(skus, validTargets, 55, 60); err == nil {
		t.Fatal("expected TARGET_OUTSIDE_PO_PIECE_BAND error")
	}
}

func TestSplitPliesSOP2EqualTailSplit(t *testing.T) {
	got, err := SplitPliesSOP2(55, 10, 25)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []int{25, 15, 15}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("SplitPliesSOP2(55, 10, 25) = %v; want %v", got, want)
	}

	got60, err := SplitPliesSOP2(60, 10, 25)
	if err != nil || !reflect.DeepEqual(got60, []int{25, 25, 10}) {
		t.Fatalf("SplitPliesSOP2(60, 10, 25) = %v, %v; want [25 25 10]", got60, err)
	}
}

func TestAllocatePOBundlesAndNumbersSOP2Example(t *testing.T) {
	allocs, err := AllocatePOBundlesAndNumbers([]PlannedCutInput{
		{
			ColourCode:      "NAVY",
			CutSeq:          1,
			Plies:           60,
			BundleMinPcs:    10,
			BundleMaxPcs:    25,
			OrderedSizesL2R: []string{"S", "M", "M", "L", "L"},
		},
		{
			ColourCode:      "BLACK",
			CutSeq:          2,
			Plies:           20,
			BundleMinPcs:    10,
			BundleMaxPcs:    20,
			OrderedSizesL2R: []string{"S", "M"},
		},
	})
	if err != nil {
		t.Fatalf("unexpected allocation error: %v", err)
	}
	if len(allocs) != 17 {
		t.Fatalf("expected 17 bundles across PO, got %d", len(allocs))
	}
	if allocs[0].BundleNo != 1 || allocs[0].GarmentStart != 1 || allocs[0].GarmentEnd != 25 {
		t.Fatalf("unexpected bundle 1: %+v", allocs[0])
	}
	if allocs[14].BundleNo != 15 || allocs[14].GarmentStart != 291 || allocs[14].GarmentEnd != 300 {
		t.Fatalf("unexpected bundle 15: %+v", allocs[14])
	}
	if allocs[15].BundleNo != 16 || allocs[15].GarmentStart != 301 || allocs[15].GarmentEnd != 320 {
		t.Fatalf("unexpected bundle 16: %+v", allocs[15])
	}
	if allocs[16].BundleNo != 17 || allocs[16].GarmentStart != 321 || allocs[16].GarmentEnd != 340 {
		t.Fatalf("unexpected bundle 17: %+v", allocs[16])
	}
}
