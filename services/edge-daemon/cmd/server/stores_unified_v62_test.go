// Author: Sunil Jain, CyberinQ LLC
package main

import (
	"testing"
)

func TestUnifiedStoresNormalizersV62(t *testing.T) {
	if got := normalizeInventoryCategory("buttons"); got != "BUTTON" {
		t.Fatalf("normalizeInventoryCategory(buttons) = %q, want BUTTON", got)
	}
	if got := normalizeInventoryCategory("hangtag"); got != "LABEL_TAG" {
		t.Fatalf("normalizeInventoryCategory(hangtag) = %q, want LABEL_TAG", got)
	}
	if got := normalizeInventoryCategory("polybag"); got != "PACKAGING" {
		t.Fatalf("normalizeInventoryCategory(polybag) = %q, want PACKAGING", got)
	}
	if got := normalizeOwnershipType("CMT"); got != "BUYER_SUPPLIED_FOC" || !isBuyerSuppliedOwnership(got) {
		t.Fatalf("CMT must map to BUYER_SUPPLIED_FOC, got %q", got)
	}
	if got := normalizeOwnershipType("ON_LOAN"); got != "BUYER_ON_LOAN" || !isBuyerSuppliedOwnership(got) {
		t.Fatalf("ON_LOAN must map to BUYER_ON_LOAN, got %q", got)
	}
	if got := normalizeOwnershipType(""); got != "FACTORY_OWNED" || isBuyerSuppliedOwnership(got) {
		t.Fatalf("default ownership must be FACTORY_OWNED, got %q", got)
	}
	// Manager's prerogative: empty EPC defaults to MANUAL_COUNT, non-empty defaults to RFID_TAGGED
	if got := normalizeTrackingMode("", ""); got != "MANUAL_COUNT" {
		t.Fatalf("empty mode+epc = %q, want MANUAL_COUNT", got)
	}
	if got := normalizeTrackingMode("", "E280117000000215A1B2C3D4"); got != "RFID_TAGGED" {
		t.Fatalf("empty mode with epc = %q, want RFID_TAGGED", got)
	}
	if got := normalizeTrackingMode("MANUAL_COUNT", "E280117000000215A1B2C3D4"); got != "MANUAL_COUNT" {
		t.Fatalf("explicit MANUAL_COUNT must override epc, got %q", got)
	}
}

func TestExcessOverrunCalculatorAndCryptographicChainOfLogs(t *testing.T) {
	// Excess-to-Extra-Pieces calculator (bottleneck-limited by zippers: 140 / 1 = 140 pcs)
	est := computeExcessOverrunEstimate([]excessOverrunComponent{
		{SKUCode: "FAB-TWILL", UOM: "m", ExcessQty: 185.0, ConsumptionPerPc: 1.25}, // 148 pcs
		{SKUCode: "BTN-4H", UOM: "pcs", ExcessQty: 620.0, ConsumptionPerPc: 4.0},   // 155 pcs
		{SKUCode: "ZIP-6IN", UOM: "pcs", ExcessQty: 140.0, ConsumptionPerPc: 1.0},  // 140 pcs (bottleneck)
	}, 6.90)
	if est.MaxExtraPcs != 140 || est.BottleneckSKU != "ZIP-6IN" {
		t.Fatalf("unexpected overrun estimate: %+v", est)
	}
	if est.RecoverableRevenueUSD != 966.00 {
		t.Fatalf("RecoverableRevenueUSD = %.2f, want 966.00", est.RecoverableRevenueUSD)
	}

	// Cryptographic Chain-of-Logs tamper-evidence test
	links := []chainOfLogsLinkV63{
		{Stage: "RAW_MATERIAL_ORIGIN", EventType: "LOT_ACCEPTED", Timestamp: "2026-12-08T10:00:00Z", Actor: "Rissone", Summary: "Lot 1"},
		{Stage: "ENGINEERING_OB", EventType: "OPERATION_BULLETIN_APPROVED", Timestamp: "2026-12-08T11:00:00Z", Actor: "dev", Summary: "OB v1", RefHash: "abc123"},
		{Stage: "SHIPPING_TAG_SEAL", EventType: "PROVENANCE_PASSPORT_PUBLISHED", Timestamp: "2026-12-08T12:00:00Z", Actor: "dev", Summary: "Carton 1"},
	}
	c1, root1 := buildCryptographicStoryChain(links)
	c2, root2 := buildCryptographicStoryChain(links)
	if len(root1) != 64 || root1 != root2 || len(c1) != 3 || len(c2) != 3 {
		t.Fatalf("chain of logs not deterministic: %q vs %q", root1, root2)
	}
	// Mutating any upstream event MUST change the final StoryRootSHA256
	links[0].Summary = "Tampered Lot 1"
	_, rootTampered := buildCryptographicStoryChain(links)
	if rootTampered == root1 {
		t.Fatalf("StoryRootSHA256 did not detect tampering in link 0!")
	}
}
