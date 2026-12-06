package intake

import (
	"encoding/json"
	"testing"
)

func TestIntakeDTOJSONShape(t *testing.T) {
	if ErrNotFound == nil {
		t.Fatal("ErrNotFound must be non-nil")
	}
	r := OrderReport{
		PONumber:   "4500458016",
		StyleCode:  "GM09Y094",
		OrderedQty: 57600,
		SKUs:       []OrderSKU{{Color: "SOFT_SILVER", Size: "30", Quantity: 7200}},
		Materials:  []OrderMaterial{{SKU: "FAB-1", Category: "FABRIC", PerGarment: "1.250", UOM: "M"}},
	}
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	for _, k := range []string{"po_number", "style_code", "ordered_qty", "skus", "materials"} {
		if _, ok := m[k]; !ok {
			t.Fatalf("missing JSON key %q", k)
		}
	}
}
