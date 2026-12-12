// Author: Sunil Jain, CyberinQ LLC
package main

import (
	"testing"
)

func TestPackingMatrixConservationAndCBM(t *testing.T) {
	res, err := calculatePackingMatrixV68(packingMatrixRequestV68{
		PONumber:   "PO-1001",
		StyleCode:  "ST-900",
		OrderedQty: 500,
		Lines: []packingMatrixLineV68{{
			Color:         "NAVY",
			Assortment:    "RATIO",
			PcsPerCarton:  10,
			RatioPerBox:   map[string]int{"S": 2, "M": 4, "L": 4},
			SizeBreakdown: map[string]int{"S": 100, "M": 200, "L": 200},
			LengthCM:      60,
			WidthCM:       40,
			HeightCM:      30,
			GarmentNetKG:  0.25,
			CartonTareKG:  0.80,
		}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.ConservationMatch || res.PackedQty != 500 || res.TotalCartons != 50 {
		t.Fatalf("expected 500 pcs in 50 cartons, got %d pcs in %d cartons (match=%v)", res.PackedQty, res.TotalCartons, res.ConservationMatch)
	}
	if res.TotalCBM != 3.6 {
		t.Fatalf("expected 3.6 CBM, got %.4f", res.TotalCBM)
	}
	if res.TotalGrossKG != 165.0 {
		t.Fatalf("expected 165.0 kg gross, got %.3f", res.TotalGrossKG)
	}
}

func TestBackwardTNAScheduler(t *testing.T) {
	plan, err := computeBackwardTNAV68(tnaRequestV68{
		PONumber:        "PO-2002",
		StyleCode:       "ST-500",
		ExFactoryDate:   "2027-02-15",
		AsOfDate:        "2026-12-12",
		OrderedQty:      5000,
		DailyLineTarget: 500,
		LineCount:       2,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if plan.EstimatedSewingDays < 6 || plan.OverallStatus != "ON_TRACK" {
		t.Fatalf("unexpected TNA plan: days=%d status=%s", plan.EstimatedSewingDays, plan.OverallStatus)
	}
	if len(plan.Milestones) != 8 {
		t.Fatalf("expected 8 TNA milestones, got %d", len(plan.Milestones))
	}
}

func TestTechPackDiffV1ToV2(t *testing.T) {
	diff := computeTechPackDiffV68(techPackDiffRequestV68{
		V1: techPackSnapshotV68{
			Version: "V1", StyleCode: "ST-900", Fabric: "Cotton Jersey", GSM: 180,
			Sizes:        []string{"S", "M", "L"},
			Measurements: map[string]float64{"chest": 52.0, "length": 70.0},
			BOM:          []techPackBOMLineV68{{SKU: "FAB-01", Consumption: 1.25, WastagePct: 3, UOM: "m"}},
		},
		V2: techPackSnapshotV68{
			Version: "V2", StyleCode: "ST-900", Fabric: "Cotton Jersey", GSM: 200,
			Sizes:        []string{"S", "M", "L", "XL"},
			Measurements: map[string]float64{"chest": 53.5, "length": 70.0},
			BOM: []techPackBOMLineV68{
				{SKU: "FAB-01", Consumption: 1.35, WastagePct: 5, UOM: "m"},
				{SKU: "ZIP-YKK", Consumption: 1, UOM: "pcs"},
			},
		},
	})
	if !diff.RequiresRecosting || diff.CriticalChangeCount != 5 {
		t.Fatalf("expected 5 critical changes requiring recosting, got %d (recost=%v)", diff.CriticalChangeCount, diff.RequiresRecosting)
	}
}
