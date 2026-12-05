package costing

import (
	"math"
	"testing"
)

func TestNormalizeToSIAndInvariance(t *testing.T) {
	siUOM, siQty, siPrice, siStock, err := NormalizeToSI("CM", 23.0, 0.02, 5000.0)
	if err != nil {
		t.Fatalf("unexpected error for CM: %v", err)
	}
	if siUOM != "M" {
		t.Fatalf("expected SI base M, got %s", siUOM)
	}
	if math.Abs(siQty-0.23) > 1e-9 {
		t.Fatalf("expected 0.23 M, got %v", siQty)
	}
	// Monetary invariance: 23 CM * $0.02/CM == 0.23 M * $2.00/M == $0.46
	if math.Abs(siQty*siPrice-23.0*0.02) > 1e-9 {
		t.Fatalf("monetary invariance violated: got %v", siQty*siPrice)
	}
	if math.Abs(siStock-50.0) > 1e-9 {
		t.Fatalf("expected 50.0 M stock, got %v", siStock)
	}

	// FPS round-trip: YD -> M -> YD
	siUOM, siQty, _, _, err = NormalizeToSI("YD", 10.0, 4.50, 0)
	if err != nil || siUOM != "M" {
		t.Fatalf("YD normalization failed: uom=%s err=%v", siUOM, err)
	}
	ydBack, err := ConvertFromSI(siUOM, "YD", siQty)
	if err != nil || math.Abs(ydBack-10.0) > 1e-9 {
		t.Fatalf("YD round-trip failed: got %v err=%v", ydBack, err)
	}

	// Reject incompatible dimension conversion
	if _, err := ConvertFromSI("M", "KG", 1.0); err == nil {
		t.Fatalf("expected error converting M to KG")
	}

	// Reject unknown UOM
	if IsValidUOM("FURLONG") {
		t.Fatalf("expected FURLONG to be rejected")
	}
}
