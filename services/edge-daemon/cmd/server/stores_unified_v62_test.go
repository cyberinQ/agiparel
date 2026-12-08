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
