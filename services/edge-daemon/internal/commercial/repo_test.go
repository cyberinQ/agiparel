package commercial

import (
	"encoding/json"
	"testing"
)

func TestSheetDetailJSONShape(t *testing.T) {
	d := SheetDetail{
		SheetID:   "sheet-1",
		VersionID: "ver-1",
		VersionNo: 2,
		State:     "DRAFT",
		Lines:     []SheetMatrixLine{{Colour: "BLACK", Size: "30/30", UPC: "123", Qty: 100}},
		BOMLines:  []SheetBOMLine{{ItemID: "FAB-1", Category: "FABRIC", UOM: "M", Consumption: 1.25}},
	}
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	for _, k := range []string{"sheet_id", "version_id", "version_no", "lines", "bom_lines", "price_summary"} {
		if _, ok := m[k]; !ok {
			t.Fatalf("missing expected JSON key %q", k)
		}
	}
}
