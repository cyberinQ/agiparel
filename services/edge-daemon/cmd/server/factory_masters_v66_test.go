// Author: Sunil Jain, CyberinQ LLC
// Unit tests for Module 01 Factory Masters & In-Line QC helpers (v66).
package main

import (
	"encoding/json"
	"testing"
)

func TestComputeMachineEffPctV66(t *testing.T) {
	if got := computeMachineEffPctV66(0, 0, 0); got != 100.0 {
		t.Fatalf("expected 100.0%% for zero downtime, got %.1f%%", got)
	}
	// 2400 / (2400 + 600) * 100 = 80.0%
	if got := computeMachineEffPctV66(400, 100, 200); got != 80.0 {
		t.Fatalf("expected 80.0%% for 600 weighted downtime min, got %.1f%%", got)
	}
	// Floor at 20.0% for extreme downtime
	if got := computeMachineEffPctV66(50000, 0, 0); got != 20.0 {
		t.Fatalf("expected floor 20.0%%, got %.1f%%", got)
	}
}

func TestClampEffPctV66(t *testing.T) {
	if got := clampEffPctV66(0); got != 100.0 {
		t.Fatalf("expected default 100.0 for <=0, got %.1f", got)
	}
	if got := clampEffPctV66(5); got != 10.0 {
		t.Fatalf("expected floor 10.0, got %.1f", got)
	}
	if got := clampEffPctV66(250); got != 200.0 {
		t.Fatalf("expected ceiling 200.0, got %.1f", got)
	}
	if got := clampEffPctV66(92.46); got != 92.5 {
		t.Fatalf("expected rounded 92.5, got %.1f", got)
	}
}

func TestSkillRowProposalCapturesV66Fields(t *testing.T) {
	headers := map[string]string{
		"worker_id": "A", "worker_name": "B", "role": "C",
		"operation_name": "D", "operation_id": "E", "efficiency_pct": "F", "dhu": "G",
	}
	values := map[string]string{
		"A": "NGOK-32189", "B": "Dharmendra Singh", "C": "CHECKER",
		"D": "Bottom Hemming", "E": "219", "F": "94.5", "G": "1.2",
	}
	seg := factoryEvidenceSegment{Ordinal: 2, Kind: "csv_row", Locator: json.RawMessage(`{"row":2}`)}

	prop, ok := rowProposal("doc-1", seg, "skills.csv", headers, values)
	if !ok {
		t.Fatal("expected valid SKILL proposal")
	}
	if prop.EntityType != "SKILL" || prop.EntityKey != "NGOK-32189:Bottom Hemming" {
		t.Fatalf("unexpected proposal entity: %s / %s", prop.EntityType, prop.EntityKey)
	}
	var attrs map[string]string
	if err := json.Unmarshal(prop.Attributes, &attrs); err != nil {
		t.Fatalf("unmarshal attrs: %v", err)
	}
	if attrs["worker_name"] != "Dharmendra Singh" || attrs["role"] != "CHECKER" ||
		attrs["operation_name"] != "Bottom Hemming" || attrs["operation_id"] != "219" ||
		attrs["efficiency_pct"] != "94.5" || attrs["dhu"] != "1.2" {
		t.Fatalf("missing v66 attrs: %+v", attrs)
	}
}
