// Author: Sunil Jain, CyberinQ LLC
package main

import "testing"

func TestUXNuggetsV68(t *testing.T) {
	rel, err := evaluateFabricRelaxationV68(relaxationCheckRequestV68{
		LotID: "LOT-01", FabricType: "KNIT",
		UnrolledAt: "2026-12-12T06:00:00Z", RelaxationHours: 24, Now: "2026-12-12T12:00:00Z",
	})
	if err != nil || rel.Status != "HOLDING" || rel.RemainingMinutes != 1080 {
		t.Fatalf("unexpected relaxation result: %+v err=%v", rel, err)
	}

	disp, err := evaluateBundleDisputeV68(bundleDisputeRequestV68{
		BundleID: "B-01", LineID: "LINE-01", BundleQty: 25, CurrentCutStk: 120, ReasonCode: "SHADE_MISMATCH",
	})
	if err != nil || disp.UpdatedLineCutStk != 95 || !disp.RouteToCutting {
		t.Fatalf("unexpected dispute result: %+v err=%v", disp, err)
	}

	cont := evaluateQuoteContentionV68([]quoteContentionItemV68{{
		SKUCode: "FAB-10", AvailableQty: 1000, RequestedQty: 500, OpenQuoteDemand: 700, OpenQuoteCount: 2,
	}})
	if cont[0].ShortfallQty != 200 || cont[0].ContendedBadge != "+2 open quote(s)" {
		t.Fatalf("unexpected contention result: %+v", cont[0])
	}

	exp, err := evaluateCapacityHoldExpiryV68(capacityHoldCheckV68{
		HoldID: "H-1", HeldMinutes: 240, HoldUntil: "2026-12-10T00:00:00Z", Now: "2026-12-12T12:00:00Z",
	})
	if err != nil || exp.Active || exp.EffectiveMinutes != 0 || exp.State != "EXPIRED_RELEASED" {
		t.Fatalf("unexpected expiry result: %+v err=%v", exp, err)
	}
}
