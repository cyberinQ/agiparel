// Author: Sunil Jain, CyberinQ LLC
package packing

import "testing"

func TestBuildPackingPlan_SWBS9064AssortedPrepackBlisters(t *testing.T) {
	ratio := []struct {
		size string
		r    int
	}{
		{"30/29", 1}, {"30/30", 2}, {"32/29", 1}, {"32/30", 2},
		{"34/30", 1}, {"34/32", 1}, {"36/30", 1}, {"36/32", 1},
		{"38/30", 1}, {"38/32", 1},
	}
	skus := []SKUDemand{}
	for _, c := range []struct {
		name     string
		blisters int
	}{{"010_BLACK", 800}, {"056_CASTLEROCK", 300}, {"483_DRESS_BLUES", 300}} {
		for _, item := range ratio {
			skus = append(skus, SKUDemand{
				Color:         c.name,
				Size:          item.size,
				UPC:           c.name + "-" + item.size,
				Qty:           c.blisters * item.r,
				PcsPerCarton:  24,
				PcsPerBlister: 12,
				BlisterRatio:  item.r,
			})
		}
	}
	plan, err := BuildPackingPlan(PlanRequest{
		PONumber:        "02-BC-3853",
		Mode:            PackModeAssortedPrepack,
		BlisterMode:     BlisterModeAssortedPrepack,
		PcsPerCarton:    24,
		PcsPerBlister:   12,
		DeclaredCartons: 700,
		Box:             BoxSpecSI{LengthM: 0.6, WidthM: 0.4, HeightM: 0.3, WeightKg: 12},
		SKUs:            skus,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(plan.Inconsistencies) != 0 {
		t.Fatalf("expected 0 inconsistencies for valid assorted prepack, got: %v", plan.Inconsistencies)
	}
	if plan.TotalCartons != 700 || plan.TotalPcs != 16800 {
		t.Fatalf("expected 700 cartons / 16800 pcs, got %d / %d", plan.TotalCartons, plan.TotalPcs)
	}
	if len(plan.Groups) != 3 || plan.Groups[0].StartBox != 1 || plan.Groups[0].EndBox != 400 ||
		plan.Groups[1].StartBox != 401 || plan.Groups[1].EndBox != 550 ||
		plan.Groups[2].StartBox != 551 || plan.Groups[2].EndBox != 700 {
		t.Fatalf("unexpected carton ranges: %+v", plan.Groups)
	}
}

func TestBuildPackingPlan_WalmartDualTierAndSolidRemainder(t *testing.T) {
	rep3, err := BuildPackingPlan(PlanRequest{
		PONumber:        "4500458016",
		Mode:            PackModeAssortedSize,
		BlisterMode:     BlisterModeSolidSize,
		DeclaredCartons: 1800,
		SKUs: []SKUDemand{
			{Color: "SOFT_SILVER", Size: "30", UPC: "U30", Qty: 7200, PcsPerCarton: 24, PcsPerBlister: 2},
			{Color: "SOFT_SILVER", Size: "32", UPC: "U32", Qty: 7200, PcsPerCarton: 24, PcsPerBlister: 2},
			{Color: "SOFT_SILVER", Size: "40", UPC: "U40", Qty: 7200, PcsPerCarton: 24, PcsPerBlister: 2},
			{Color: "SOFT_SILVER", Size: "42", UPC: "U42", Qty: 7200, PcsPerCarton: 24, PcsPerBlister: 2},
			{Color: "SOFT_SILVER", Size: "34", UPC: "U34", Qty: 9600, PcsPerCarton: 48, PcsPerBlister: 2},
			{Color: "SOFT_SILVER", Size: "36", UPC: "U36", Qty: 9600, PcsPerCarton: 48, PcsPerBlister: 2},
			{Color: "SOFT_SILVER", Size: "38", UPC: "U38", Qty: 9600, PcsPerCarton: 48, PcsPerBlister: 2},
		},
	})
	if err != nil || len(rep3.Inconsistencies) != 0 || rep3.TotalCartons != 1800 || rep3.TotalPcs != 57600 {
		t.Fatalf("REP3 failed: err=%v inc=%v ctns=%d pcs=%d", err, rep3.Inconsistencies, rep3.TotalCartons, rep3.TotalPcs)
	}

	rep1, err := BuildPackingPlan(PlanRequest{
		PONumber:    "4500458015",
		Mode:        PackModeSolid,
		BlisterMode: BlisterModeSolidSize,
		SKUs: []SKUDemand{
			{Color: "BLACK_SOOT", Size: "30", UPC: "P30", Qty: 1080, PcsPerCarton: 24, PcsPerBlister: 2},
			{Color: "BLACK_SOOT", Size: "42", UPC: "P42", Qty: 3952, PcsPerCarton: 24, PcsPerBlister: 2},
		},
	})
	if err != nil {
		t.Fatalf("REP1 unexpected error: %v", err)
	}
	if len(rep1.Inconsistencies) == 0 {
		t.Fatal("expected Size 42 remainder inconsistency on 3952 pcs @ 24/ctn")
	}
}

func TestBuildPackingPlan_SolidDualTierNumbersSmallToBig(t *testing.T) {
	// Deliberately pass out-of-order sizes across 24-pc and 48-pc tiers;
	// SOLID numbering must order strictly small -> big: 30 (1-45), 32 (46-150), 34 (151-293), ..., 42 (932-1096)
	plan, err := BuildPackingPlan(PlanRequest{
		PONumber:    "4500458015",
		Mode:        PackModeSolid,
		BlisterMode: BlisterModeSolidSize,
		SKUs: []SKUDemand{
			{Color: "BLACK_SOOT", Size: "40", UPC: "U40", Qty: 5040, PcsPerCarton: 24, PcsPerBlister: 2},
			{Color: "BLACK_SOOT", Size: "30", UPC: "U30", Qty: 1080, PcsPerCarton: 24, PcsPerBlister: 2},
			{Color: "BLACK_SOOT", Size: "34", UPC: "U34", Qty: 6864, PcsPerCarton: 48, PcsPerBlister: 2},
			{Color: "BLACK_SOOT", Size: "32", UPC: "U32", Qty: 2520, PcsPerCarton: 24, PcsPerBlister: 2},
			{Color: "BLACK_SOOT", Size: "38", UPC: "U38", Qty: 9024, PcsPerCarton: 48, PcsPerBlister: 2},
			{Color: "BLACK_SOOT", Size: "36", UPC: "U36", Qty: 11520, PcsPerCarton: 48, PcsPerBlister: 2},
			{Color: "BLACK_SOOT", Size: "42", UPC: "U42", Qty: 3952, PcsPerCarton: 24, PcsPerBlister: 2},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if plan.TotalCartons != 1096 || plan.TotalPcs != 40000 {
		t.Fatalf("expected 1096 cartons / 40000 pcs, got %d / %d", plan.TotalCartons, plan.TotalPcs)
	}
	if plan.Groups[0].StartBox != 1 || plan.Groups[0].EndBox != 45 ||
		plan.Groups[1].StartBox != 46 || plan.Groups[1].EndBox != 150 ||
		plan.Groups[2].StartBox != 151 || plan.Groups[2].EndBox != 293 {
		t.Fatalf("expected small-to-big carton ranges (1-45, 46-150, 151-293), got %+v", plan.Groups[:3])
	}
}
