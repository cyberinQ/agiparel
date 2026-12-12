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

func TestUniqueOBOperationIDGuard(t *testing.T) {
	// Same Op ID + same description (multi-operator split) must be allowed
	if err := validateUniqueOBOperationIDs([]operationBulletinOp{
		{OperationID: "OP-01", Description: "Front Pocket Hemming"},
		{OperationID: "OP-01", Description: "Front Pocket Hemming"},
	}); err != nil {
		t.Fatalf("expected multi-operator split to pass, got %v", err)
	}
	// Same Op ID + different description must be blocked
	if err := validateUniqueOBOperationIDs([]operationBulletinOp{
		{OperationID: "OP-WE", Description: "Stretch Waistband Attach"},
		{OperationID: "OP-WE", Description: "Back Welt Pocket Set & Stitch"},
	}); err == nil {
		t.Fatalf("expected duplicate Op ID collision error, got nil")
	}
}

func TestLineRFIDTallyDiscrepancy(t *testing.T) {
	rows := computeLineRFIDTallyV68(
		map[string]int{"LINE-01": 50, "LINE-02": 30},
		map[string]int{"LINE-01": 40, "LINE-02": 20},
		map[string]int{"LINE-01": 10, "LINE-02": 7},
	)
	if len(rows) != 2 {
		t.Fatalf("expected 2 zones, got %d", len(rows))
	}
	if rows[0].Alert || rows[0].Discrepancy != 0 {
		t.Fatalf("expected LINE-01 balanced, got disc=%d alert=%v", rows[0].Discrepancy, rows[0].Alert)
	}
	if !rows[1].Alert || rows[1].Discrepancy != 3 {
		t.Fatalf("expected LINE-02 discrepancy=3 alert=true, got disc=%d alert=%v", rows[1].Discrepancy, rows[1].Alert)
	}
}
