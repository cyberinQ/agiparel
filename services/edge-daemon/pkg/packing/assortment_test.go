package packing

import (
	"math"
	"testing"
)

func TestBuildPackingPlanAssortedSize_SWBS9064(t *testing.T) {
	// 02-BC-3853 / SWBS9064: 9600 BLACK + 3600 CASTLEROCK + 3600 DRESS_BLUES = 16800 pcs @ 24 pcs/ctn
	sizesBlack := []struct {
		sz  string
		qty int
		exp int
	}{
		{"30/29", 800, 2}, {"30/30", 1600, 4}, {"32/29", 800, 2}, {"32/30", 1600, 4},
		{"34/30", 800, 2}, {"34/32", 800, 2}, {"36/30", 800, 2}, {"36/32", 800, 2},
		{"38/30", 800, 2}, {"38/32", 800, 2},
	}
	var skus []SKUDemand
	for _, s := range sizesBlack {
		skus = append(skus, SKUDemand{Color: "010_BLACK", Size: s.sz, UPC: "BLK-" + s.sz, Qty: s.qty})
	}
	for _, c := range []string{"056_CASTLEROCK", "483_DRESS_BLUES"} {
		for _, s := range sizesBlack {
			skus = append(skus, SKUDemand{Color: c, Size: s.sz, UPC: c + "-" + s.sz, Qty: (s.qty * 3) / 8})
		}
	}

	plan, err := BuildPackingPlan(PlanRequest{
		PONumber:     "02-BC-3853",
		Mode:         PackModeAssortedSize,
		PcsPerCarton: 24,
		Box:          BoxSpecSI{LengthM: 0.60, WidthM: 0.40, HeightM: 0.30, WeightKg: 12.0},
		SKUs:         skus,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if plan.TotalCartons != 700 || plan.TotalPcs != 16800 {
		t.Fatalf("expected 700 cartons / 16800 pcs, got %d / %d", plan.TotalCartons, plan.TotalPcs)
	}
	if len(plan.Groups) != 3 {
		t.Fatalf("expected 3 colorway groups, got %d", len(plan.Groups))
	}
	if plan.Groups[0].StartBox != 1 || plan.Groups[0].EndBox != 400 || plan.Groups[0].Cartons != 400 {
		t.Fatalf("unexpected BLACK range: %+v", plan.Groups[0])
	}
	if plan.Groups[1].StartBox != 401 || plan.Groups[1].EndBox != 550 || plan.Groups[1].Cartons != 150 {
		t.Fatalf("unexpected CASTLEROCK range: %+v", plan.Groups[1])
	}
	if plan.Groups[2].StartBox != 551 || plan.Groups[2].EndBox != 700 || plan.Groups[2].Cartons != 150 {
		t.Fatalf("unexpected DRESS_BLUES range: %+v", plan.Groups[2])
	}
	for i, s := range sizesBlack {
		got := plan.Groups[0].Slots[i].TargetQty
		if got != s.exp {
			t.Fatalf("size %s: expected %d pcs/ctn, got %d", s.sz, s.exp, got)
		}
	}
}

func TestBuildPackingPlanExplicitRecipe_SampleDataSheet2(t *testing.T) {
	// SAMPLE DATA .xlsx Sheet 2:
	// Group 1: boxes 1-50, 2+2+2 = 6 pcs/box, 8x7x15 cm, 6.2 kg -> 310 kg, 0.0420 CBM
	// Group 2: boxes 51-150, 12 pcs/box, 12x10x22 cm, 7.8 kg -> 780 kg, 0.2640 CBM
	plan, err := BuildPackingPlan(PlanRequest{
		PONumber: "MK6574J9",
		Mode:     PackModeExplicitRecipe,
		ExplicitGroups: []ExplicitGroupRule{
			{
				Label:   "Box 1-50 Assorted",
				Cartons: 50,
				Items: []RatioSlot{
					{UPC: "760925382574", TargetQty: 2},
					{UPC: "760925382576", TargetQty: 2},
					{UPC: "760925382578", TargetQty: 2},
				},
				Box: BoxSpecSI{LengthM: 0.08, WidthM: 0.07, HeightM: 0.15, WeightKg: 6.2},
			},
			{
				Label:   "Box 51-150 Solid",
				Cartons: 100,
				Items:   []RatioSlot{{UPC: "760925383580", TargetQty: 12}},
				Box:     BoxSpecSI{LengthM: 0.12, WidthM: 0.10, HeightM: 0.22, WeightKg: 7.8},
			},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if plan.TotalCartons != 150 || plan.TotalPcs != 1500 {
		t.Fatalf("expected 150 cartons / 1500 pcs, got %d / %d", plan.TotalCartons, plan.TotalPcs)
	}
	if math.Abs(plan.Groups[0].TotalWeightKg-310.0) > 1e-6 || math.Abs(RoundCBM(plan.Groups[0].TotalCBM)-0.0420) > 1e-6 {
		t.Fatalf("Group 1 mismatch: wt=%.2f cbm=%.4f", plan.Groups[0].TotalWeightKg, plan.Groups[0].TotalCBM)
	}
	if math.Abs(plan.Groups[1].TotalWeightKg-780.0) > 1e-6 || math.Abs(RoundCBM(plan.Groups[1].TotalCBM)-0.2640) > 1e-6 {
		t.Fatalf("Group 2 mismatch: wt=%.2f cbm=%.4f", plan.Groups[1].TotalWeightKg, plan.Groups[1].TotalCBM)
	}
}

func TestBuildPackingPlanMultiGroupBlister_WalmartSoftSilver(t *testing.T) {
	// Walmart SOFT SILVER:
	// Group 1 (24/2): sizes 30, 32, 40, 42 -> 7200 pcs each = 28,800 pcs -> 1200 ctns @ 24 pcs/ctn (6 pcs = 3 blisters x 2 pcs per size)
	// Group 2 (48/2): sizes 34, 36, 38 -> 9600 pcs each = 28,800 pcs -> 600 ctns @ 48 pcs/ctn (16 pcs = 8 blisters x 2 pcs per size)
	// Total = 1800 ctns, 0 inconsistencies.
	plan, err := BuildPackingPlan(PlanRequest{
		PONumber:        "WM-SOFT-SILVER",
		Mode:            PackModeAssortedSize,
		DeclaredCartons: 1800,
		Box:             BoxSpecSI{LengthM: 0.60, WidthM: 0.40, HeightM: 0.30, WeightKg: 12.0},
		SKUs: []SKUDemand{
			{Color: "SOFT_SILVER", Size: "30", UPC: "SS-30", Qty: 7200, PackGroup: "24/2", PcsPerCarton: 24, PcsPerBlister: 2},
			{Color: "SOFT_SILVER", Size: "32", UPC: "SS-32", Qty: 7200, PackGroup: "24/2", PcsPerCarton: 24, PcsPerBlister: 2},
			{Color: "SOFT_SILVER", Size: "40", UPC: "SS-40", Qty: 7200, PackGroup: "24/2", PcsPerCarton: 24, PcsPerBlister: 2},
			{Color: "SOFT_SILVER", Size: "42", UPC: "SS-42", Qty: 7200, PackGroup: "24/2", PcsPerCarton: 24, PcsPerBlister: 2},
			{Color: "SOFT_SILVER", Size: "34", UPC: "SS-34", Qty: 9600, PackGroup: "48/2", PcsPerCarton: 48, PcsPerBlister: 2},
			{Color: "SOFT_SILVER", Size: "36", UPC: "SS-36", Qty: 9600, PackGroup: "48/2", PcsPerCarton: 48, PcsPerBlister: 2},
			{Color: "SOFT_SILVER", Size: "38", UPC: "SS-38", Qty: 9600, PackGroup: "48/2", PcsPerCarton: 48, PcsPerBlister: 2},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(plan.Inconsistencies) != 0 {
		t.Fatalf("expected 0 inconsistencies, got %v", plan.Inconsistencies)
	}
	if plan.TotalCartons != 1800 || plan.TotalPcs != 57600 {
		t.Fatalf("expected 1800 ctns / 57600 pcs, got %d / %d", plan.TotalCartons, plan.TotalPcs)
	}
	if len(plan.Groups) != 2 {
		t.Fatalf("expected 2 carton groups, got %d", len(plan.Groups))
	}
	if plan.Groups[0].Cartons != 1200 || plan.Groups[0].BlistersPerCarton != 12 || plan.Groups[0].Slots[0].TargetQty != 6 {
		t.Fatalf("Group 1 mismatch: %+v", plan.Groups[0])
	}
	if plan.Groups[1].Cartons != 600 || plan.Groups[1].BlistersPerCarton != 24 || plan.Groups[1].Slots[0].TargetQty != 16 {
		t.Fatalf("Group 2 mismatch: %+v", plan.Groups[1])
	}

	// Negative check: user edits blister size to 5 (does not divide 24 or 6) -> red-flag inconsistencies must fire
	bad, err := BuildPackingPlan(PlanRequest{
		PONumber:        "WM-BAD",
		Mode:            PackModeAssortedSize,
		DeclaredCartons: 1800,
		SKUs: []SKUDemand{
			{Color: "SOFT_SILVER", Size: "30", UPC: "SS-30", Qty: 7200, PackGroup: "24/5", PcsPerCarton: 24, PcsPerBlister: 5},
			{Color: "SOFT_SILVER", Size: "32", UPC: "SS-32", Qty: 7200, PackGroup: "24/5", PcsPerCarton: 24, PcsPerBlister: 5},
			{Color: "SOFT_SILVER", Size: "40", UPC: "SS-40", Qty: 7200, PackGroup: "24/5", PcsPerCarton: 24, PcsPerBlister: 5},
			{Color: "SOFT_SILVER", Size: "42", UPC: "SS-42", Qty: 7200, PackGroup: "24/5", PcsPerCarton: 24, PcsPerBlister: 5},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(bad.Inconsistencies) == 0 {
		t.Fatalf("expected red-flag inconsistencies for non-divisible blister & carton mismatch")
	}
}
