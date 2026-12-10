// Author: Sunil Jain, CyberinQ LLC
package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestPrepareBuyerSubmissionPerColorBOM(t *testing.T) {
	po := buyerSource{ID: "DOC-PO-1", SHA256: "aaa", Segments: []buyerEvidence{{Ordinal: 1}}}
	bom := buyerSource{ID: "DOC-BOM-1", SHA256: "bbb", Segments: []buyerEvidence{{Ordinal: 1}}}
	baseReq := buyerReviewRequest{
		PODocumentID:  po.ID,
		BOMDocumentID: bom.ID,
		PONumber:      "PO-MULTI-1",
		StyleCode:     "STY-100",
		ReviewNote:    "Checked two-color BOM carefully",
		Acknowledged:  true,
		SKUs: []buyerSKU{
			{Color: "BLACK", Size: "M", Quantity: 100, SourceOrdinal: 1},
			{Color: "NAVY", Size: "M", Quantity: 200, SourceOrdinal: 1},
		},
		Materials: []buyerMaterial{
			{ColorCode: "BLACK", SKU: "SHELL-FAB", Category: "FABRIC", PerGarment: "1.500", UOM: "M", SourceOrdinal: 1},
			{ColorCode: "NAVY", SKU: "SHELL-FAB", Category: "FABRIC", PerGarment: "1.750", UOM: "M", SourceOrdinal: 1},
		},
	}
	sub, err := prepareBuyerSubmission(baseReq, po, bom)
	if err != nil {
		t.Fatalf("expected valid per-color BOM, got err: %v", err)
	}
	if len(sub.Report.Materials) != 2 {
		t.Fatalf("expected 2 per-color materials, got %d", len(sub.Report.Materials))
	}
	if sub.Report.Materials[0].Required != "150.000" || sub.Report.Materials[1].Required != "350.000" {
		t.Fatalf("unexpected per-color required totals: %+v", sub.Report.Materials)
	}

	// Second color with invalid 0 consumption must be rejected even though first color was valid.
	badReq := baseReq
	badReq.Materials = []buyerMaterial{
		{ColorCode: "BLACK", SKU: "SHELL-FAB", Category: "FABRIC", PerGarment: "1.500", UOM: "M", SourceOrdinal: 1},
		{ColorCode: "NAVY", SKU: "SHELL-FAB", Category: "FABRIC", PerGarment: "0", UOM: "M", SourceOrdinal: 1},
	}
	if _, err := prepareBuyerSubmission(badReq, po, bom); err == nil {
		t.Fatal("expected error for zero consumption on second color BOM row")
	}
}

func TestCostingRedirectAndCEOGatingAndSourceRedaction(t *testing.T) {
	t.Setenv("AGIPAREL_EDITOR_USER", "dev1")

	// Approver keeps ?intake= query string on redirect.
	req := httptest.NewRequest(http.MethodGet, "http://example.test/costing?intake=OI-abc123", nil)
	req.SetBasicAuth("dev", "1212")
	rec := httptest.NewRecorder()
	handleCostingRedirect(rec, req)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/static/costing.html?intake=OI-abc123" {
		t.Fatalf("unexpected approver redirect: code=%d loc=%q", rec.Code, rec.Header().Get("Location"))
	}

	// Editor is also allowed to access /costing and costing APIs (CEO-only costing restriction voided).
	edReq := httptest.NewRequest(http.MethodGet, "http://example.test/costing?intake=OI-abc123", nil)
	edReq.SetBasicAuth("dev1", "1212")
	edRec := httptest.NewRecorder()
	handleCostingRedirect(edRec, edReq)
	if edRec.Code != http.StatusFound || edRec.Header().Get("Location") != "/static/costing.html?intake=OI-abc123" {
		t.Fatalf("expected 302 redirect for editor on /costing, got code=%d loc=%q", edRec.Code, edRec.Header().Get("Location"))
	}

	apiCalled := false
	guarded := requireCEOOrApprover(func(w http.ResponseWriter, r *http.Request) {
		apiCalled = true
		w.WriteHeader(http.StatusOK)
	})
	apiRec := httptest.NewRecorder()
	guarded(apiRec, edReq)
	if apiRec.Code != http.StatusOK || !apiCalled {
		t.Fatalf("expected editor allowed on costing API: code=%d called=%v", apiRec.Code, apiCalled)
	}

	apiCalled = false
	okRec := httptest.NewRecorder()
	guarded(okRec, req)
	if okRec.Code != http.StatusOK || !apiCalled {
		t.Fatalf("expected approver allowed on costing API: code=%d called=%v", okRec.Code, apiCalled)
	}

	// Source segment price tokens (including comma-formatted totals) are redacted.
	src := buyerSource{Segments: []buyerEvidence{{Ordinal: 1, Content: "Unit Price $6.90 Total Amount $115,920.00"}}}
	redactBuyerSourceCosts(&src)
	if strings.Contains(src.Segments[0].Content, "6.90") || strings.Contains(src.Segments[0].Content, "115,920.00") {
		t.Fatalf("source segment prices leaked: %q", src.Segments[0].Content)
	}
}

func TestTechPackOnlyAlertsAreMinimalAndZeroFalsePositives(t *testing.T) {
	// Tech Pack-only Inquiry (po == bom): must NOT fire PO-override false positives or noisy
	// missing-GSM/width/consumption nags (managers use conservative estimates during early RFQ).
	// Should ONLY surface real spec traps (like superseded *_DNU spec pages).
	tp := buyerSource{
		ID:       "DOC-TP-99",
		Filename: "WM-GM09Y094 Tech Pack.pdf",
		Format:   "PDF",
		Segments: []buyerEvidence{{
			Ordinal: 1,
			Kind:    "PAGE",
			Content: "Style No: WM-GM09Y094\nFOLDED TABLE PROGRAM - NO HANGER\nPINCH GRIP HANGER\nGSpecs_27059_DNU\n98% COTTON 2% SPANDEX\n010 BLACK",
		}},
	}
	hints := []buyerBOMHint{
		{Component: "HANGER", MaterialLabel: "PINCH GRIP HANGER", Colorways: "FOUR-WAY FOUR-WAY STRETCH, EXPANDABLE WAIST, WRINKLE RESISTANT, BLACK TYPE), 010 BLACK", QuantityState: "SOURCE_QUANTITY_UNVERIFIED"},
	}
	prof := extractTechPackInquiryProfile(tp, hints, nil)
	for _, c := range prof.Colors {
		if strings.Contains(c, "STRETCH") || strings.Contains(c, "WRINKLE") || strings.Contains(c, "WAIST") || strings.Contains(c, "TYPE") {
			t.Fatalf("hangtag/marketing copy leaked into Tech Pack colors: %+v", prof.Colors)
		}
	}
	flags := buildBuyerReconciliationFlags([]buyerOrderOption{{StyleCode: "WM-GM09Y094", SKUs: []buyerSKU{{Color: "010 BLACK", Size: "32", Quantity: 1000}}}}, hints, tp, tp)
	got := map[string]bool{}
	for _, f := range flags {
		got[f.Code] = true
	}
	for _, forbidden := range []string{"PO_OVERRIDE_NO_HANGER", "COLORWAY_NOT_IN_TECHPACK", "ZERO_BROKEN_PREPACK_POLICY", "TP_MISSING_FABRIC_GSM", "TP_MISSING_BOM_CONSUMPTION", "TP_MISSING_COMMERCIAL_TERMS"} {
		if got[forbidden] {
			t.Fatalf("noisy/false-positive alert %s fired in Tech Pack Inquiry mode: %+v", forbidden, flags)
		}
	}
	if !got["SPEC_DNU_PRESENT"] {
		t.Fatalf("expected real spec trap SPEC_DNU_PRESENT; got %+v", flags)
	}
}
