// Author: Sunil Jain, CyberinQ LLC
package main

import (
	"context"
	"testing"
)

func TestDetectPrepackSummaryPDFOrder_SWBS9064BlisterAndCartons(t *testing.T) {
	segs := []buyerEvidence{
		{Ordinal: 1, Kind: "PAGE", Content: `PURCHASE ORDER
PO Number: 02 BC 3853
Total Qty: 16,800
NO BROKEN PREPACKS ALLOW FOR THIS CUSTOMER
2/12 PCS PER BLISTER PACK
24 PCS PER MASTER CARTON`},
		{Ordinal: 3, Kind: "PAGE", Content: `SWBS9064 010 PP A BC 9,600 SLIM FF SOLID STRETC N/A, BLACK 6203.43.9010 68.00 0.00 6.90 66,240.00
SWBS9064 010 BC 30 29 1 760925528743 800
SWBS9064 010 BC 30 30 2 760925528767 1,600`},
	}
	opt, _ := detectPrepackSummaryPDFOrder(segs)
	if opt == nil || opt.Details == nil {
		t.Fatal("expected parsed prepack PO option")
	}
	if opt.Details.PackingMode != "ASSORTED_PREPACK" || opt.Details.PcsPerCarton != 24 || opt.Details.PcsPerBlister != 12 {
		t.Fatalf("unexpected packing details: %+v", opt.Details)
	}
	if opt.Details.TotalCases != "700" {
		t.Fatalf("expected 700 total cases, got %q", opt.Details.TotalCases)
	}
	if len(opt.SKUs) != 2 || opt.SKUs[0].PackRatio != "24/12" || opt.SKUs[0].BlisterRatio != 1 || opt.SKUs[1].BlisterRatio != 2 {
		t.Fatalf("unexpected SKU blister extraction: %+v", opt.SKUs)
	}
}

func TestBuildBuyerReconciliationFlagsAndPreOBHints(t *testing.T) {
	po := buyerSource{Segments: []buyerEvidence{{Ordinal: 1, Kind: "PAGE", Content: "FOLDED TABLE PROGRAM - NO HANGER\nALL SHADE BAND FROM PRODUCTION LOTS MUST BE SENT BEFORE MILL RELEASES"}}}
	bom := buyerSource{Segments: []buyerEvidence{{Ordinal: 1, Kind: "PAGE", Content: "Development Spec\nGSpecs_27059_SL892_ST_NYG3_DNU\nMUST USE RN 52469 ON ALL LABELING\nPINCH GRIP HANGER\nBACK WELT POCKET\nBARTACK\nBUTTONHOLE\nFUSIBLE"}}}
	hints := []buyerBOMHint{{Component: "HANGER", MaterialLabel: "WHB-12HR 12 PINCH GRIP HANGER"}}

	flags := buildBuyerReconciliationFlags(nil, hints, po, bom)
	got := map[string]bool{}
	for _, f := range flags {
		got[f.Code] = true
	}
	for _, want := range []string{"PO_OVERRIDE_NO_HANGER", "SPEC_DNU_PRESENT", "SPEC_DEVELOPMENT_ONLY", "MILL_SHADE_BAND_GATE", "MANDATORY_PRIVATE_BRAND_RN"} {
		if !got[want] {
			t.Errorf("missing expected reconciliation flag %s; got %+v", want, flags)
		}
	}

	ob := buildBuyerPreOBHints(context.Background(), nil, "dev", bom)
	if len(ob) < 4 {
		t.Fatalf("expected >=4 Pre-OB hints from construction keywords, got %+v", ob)
	}
}

func TestRedactBuyerReviewCostsForNonCEO(t *testing.T) {
	opts := []buyerOrderOption{{
		PONumber: "02-BC-3853",
		Details:  &buyerOrderDetails{UnitCost: "$6.90", RetailPrice: "$68.00", TotalOrderValue: "$115,920.00"},
		SKUs:     []buyerSKU{{Color: "BLACK", Size: "30/30", Quantity: 1600, UnitCost: "$6.90", LineTotal: "$11,040.00"}},
	}}
	hints := []buyerBOMHint{{Component: "FLASHER", MaterialLabel: "TRUELY APPROVED 5/18 $0.076 NO MIN"}}
	drafts := []buyerSavedDraft{{SKUs: []buyerSKU{{Color: "BLACK", Size: "30/30", UnitCost: "$6.90", LineTotal: "$11,040.00"}}}}

	redactBuyerReviewCosts(opts, hints, drafts)

	if opts[0].Details.UnitCost != "" || opts[0].Details.RetailPrice != "" || opts[0].Details.TotalOrderValue != "" {
		t.Fatalf("order details costs leaked: %+v", opts[0].Details)
	}
	if opts[0].SKUs[0].UnitCost != "" || opts[0].SKUs[0].LineTotal != "" || drafts[0].SKUs[0].UnitCost != "" {
		t.Fatalf("SKU costs leaked: %+v / %+v", opts[0].SKUs[0], drafts[0].SKUs[0])
	}
	if hints[0].MaterialLabel != "TRUELY APPROVED 5/18 [CEO-ONLY] NO MIN" {
		t.Fatalf("vendor price not redacted: %q", hints[0].MaterialLabel)
	}
}
