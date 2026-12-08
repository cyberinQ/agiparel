// Author: Sunil Jain, CyberinQ LLC
package main

import (
	"testing"
)

func TestRFIDLedgerSummaryAndTargetCounts(t *testing.T) {
	q1, q2, q3 := 120.5, 25.0, 500.0
	tags := []rfidLedgerTag{
		{EPC: "E2800001", TagType: "UHF_ROLL", Reusable: true, Status: "MAPPED", TargetType: "ROLL", TargetID: "RL-01", Qty: &q1, UOM: "M", Zone: "STORES", Cycles: 3},
		{EPC: "E2800002", TagType: "UHF_BUNDLE", Reusable: true, Status: "MAPPED", TargetType: "BUNDLE", TargetID: "B-01", Qty: &q2, UOM: "PCS", Zone: "SEWING", CurrentOperationID: "PB199", CurrentReaderID: "NFC-1", Cycles: 5},
		{EPC: "E2800003", TagType: "UHF_TRIM", Reusable: true, Status: "MAPPED", TargetType: "TRIM", TargetID: "TRM-ZIP-01", Qty: &q3, UOM: "PCS", Zone: "TRIM_STORE", Cycles: 2},
		{EPC: "E2800004", TagType: "UHF_BUNDLE", Reusable: true, Status: "UNUSED", Zone: "TAG_STORE", Cycles: 4},
		{EPC: "E2800005", TagType: "UHF_BUNDLE", Reusable: true, Status: "FAULTY", Zone: "QUARANTINE", Cycles: 1},
	}
	events := []rfidMovementEvent{
		{EPC: "E2800002", EventType: "SCAN_MOVE", OperationID: "PB199", ReaderID: "NFC-1", Qty: &q2},
	}

	sum := computeRFIDLedgerSummary(tags, events)
	if sum.TotalTags != 5 || sum.MappedTags != 3 || sum.UnusedTags != 1 || sum.FaultyTags != 1 || sum.TotalCycles != 15 {
		t.Fatalf("unexpected ledger counts: %+v", sum)
	}
	if sum.ByTargetType["ROLL"] != 1 || sum.ByTargetType["BUNDLE"] != 1 || sum.ByTargetType["TRIM"] != 1 {
		t.Fatalf("unexpected target type counts: %+v", sum.ByTargetType)
	}
	if sum.QtyByTargetType["ROLL"] != 120.5 || sum.QtyByTargetType["TRIM"] != 500 {
		t.Fatalf("unexpected qty by target type: %+v", sum.QtyByTargetType)
	}
	wip, ok := sum.OperationWIP["PB199"]
	if !ok || wip.ActiveTags != 1 || wip.ActiveQty != 25 || wip.ScanEvents != 1 || wip.ScannedQty != 25 {
		t.Fatalf("unexpected operation WIP for PB199: %+v", wip)
	}
}

func TestValidateBulletinScanMode(t *testing.T) {
	opBundle := operationBulletinOp{OperationID: "PB199", TrackBundleAlone: true}
	if ok, warn := validateBulletinScanMode(opBundle, "BUNDLE_ALONE"); !ok || warn != "" {
		t.Fatalf("expected match for BUNDLE_ALONE, got ok=%v warn=%q", ok, warn)
	}
	if ok, warn := validateBulletinScanMode(opBundle, "SINGLE_PC"); ok || warn == "" {
		t.Fatalf("expected mismatch warning for SINGLE_PC on bundle op")
	}

	opChecker := operationBulletinOp{OperationID: "CH1", TrackValidate: true}
	if ok, warn := validateBulletinScanMode(opChecker, "VALIDATE"); !ok || warn != "" {
		t.Fatalf("expected match for VALIDATE on checker op, got ok=%v warn=%q", ok, warn)
	}
}

func TestNormalizeRFIDEPCAndDefaults(t *testing.T) {
	if got := normalizeRFIDEPC(" e2-80:11 70 "); got != "E2801170" {
		t.Fatalf("normalizeRFIDEPC = %q, want E2801170", got)
	}
	if !defaultReusableForTagType("UHF_BUNDLE") || !defaultReusableForTagType("UHF_ROLL") || !defaultReusableForTagType("UHF_TRIM") {
		t.Fatalf("bundle/roll/trim tags must default to reusable=true")
	}
	if defaultReusableForTagType("UHF_GARMENT") || defaultReusableForTagType("UHF_CARTON") {
		t.Fatalf("garment/carton inlays should default to reusable=false")
	}
	if got := normalizeRFIDUOM("", "ROLL"); got != "M" {
		t.Fatalf("ROLL default UOM = %q, want M", got)
	}
	if got := normalizeRFIDTrackingMode("", "TRIM"); got != "TRIM_ISSUE" {
		t.Fatalf("TRIM default tracking mode = %q, want TRIM_ISSUE", got)
	}
}
