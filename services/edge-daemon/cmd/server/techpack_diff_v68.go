// Author: Sunil Jain, CyberinQ LLC
// Tech Pack V1 vs V2 Structured Diff Engine: highlights header, fabric/GSM,
// measurement spec, and BOM SKU deltas before cutting or re-costing.
package main

import (
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
)

type techPackBOMLineV68 struct {
	SKU         string  `json:"sku"`
	Description string  `json:"description,omitempty"`
	Consumption float64 `json:"consumption"`
	WastagePct  float64 `json:"wastage_pct,omitempty"`
	UOM         string  `json:"uom,omitempty"`
	Supplier    string  `json:"supplier,omitempty"`
}

type techPackSnapshotV68 struct {
	Version      string               `json:"version"`
	StyleCode    string               `json:"style_code"`
	Buyer        string               `json:"buyer,omitempty"`
	Season       string               `json:"season,omitempty"`
	Fabric       string               `json:"fabric,omitempty"`
	GSM          float64              `json:"gsm,omitempty"`
	Sizes        []string             `json:"sizes,omitempty"`
	Colors       []string             `json:"colors,omitempty"`
	Measurements map[string]float64   `json:"measurements,omitempty"`
	BOM          []techPackBOMLineV68 `json:"bom,omitempty"`
}

type techPackDiffRequestV68 struct {
	V1 techPackSnapshotV68 `json:"v1"`
	V2 techPackSnapshotV68 `json:"v2"`
}

type techPackDeltaV68 struct {
	Section    string `json:"section"` // HEADER | FABRIC | MEASUREMENT | BOM
	Field      string `json:"field"`
	ChangeType string `json:"change_type"` // ADDED | REMOVED | CHANGED
	OldValue   string `json:"old_value,omitempty"`
	NewValue   string `json:"new_value,omitempty"`
	Critical   bool   `json:"critical"`
}

type techPackDiffResultV68 struct {
	StyleCode           string             `json:"style_code"`
	FromVersion         string             `json:"from_version"`
	ToVersion           string             `json:"to_version"`
	TotalChanges        int                `json:"total_changes"`
	CriticalChangeCount int                `json:"critical_change_count"`
	RequiresRecosting   bool               `json:"requires_recosting"`
	Deltas              []techPackDeltaV68 `json:"deltas"`
}

func computeTechPackDiffV68(req techPackDiffRequestV68) techPackDiffResultV68 {
	v1, v2 := req.V1, req.V2
	res := techPackDiffResultV68{
		StyleCode:   strings.ToUpper(strings.TrimSpace(firstNonEmptyStr(v2.StyleCode, v1.StyleCode))),
		FromVersion: firstNonEmptyStr(v1.Version, "V1"),
		ToVersion:   firstNonEmptyStr(v2.Version, "V2"),
		Deltas:      []techPackDeltaV68{},
	}

	add := func(section, field, chType, oldV, newV string, critical bool) {
		res.Deltas = append(res.Deltas, techPackDeltaV68{
			Section: section, Field: field, ChangeType: chType,
			OldValue: oldV, NewValue: newV, Critical: critical,
		})
		res.TotalChanges++
		if critical {
			res.CriticalChangeCount++
		}
	}

	cmpStr := func(section, field, a, b string, critical bool) {
		ta, tb := strings.TrimSpace(a), strings.TrimSpace(b)
		if !strings.EqualFold(ta, tb) {
			ch := "CHANGED"
			if ta == "" {
				ch = "ADDED"
			} else if tb == "" {
				ch = "REMOVED"
			}
			add(section, field, ch, ta, tb, critical)
		}
	}

	cmpStr("HEADER", "buyer", v1.Buyer, v2.Buyer, false)
	cmpStr("HEADER", "season", v1.Season, v2.Season, false)
	cmpStr("FABRIC", "fabric", v1.Fabric, v2.Fabric, true)
	if math.Abs(v1.GSM-v2.GSM) > 0.01 {
		add("FABRIC", "gsm", "CHANGED", fmt.Sprintf("%.1f", v1.GSM), fmt.Sprintf("%.1f", v2.GSM), true)
	}

	normSlice := func(in []string) string {
		cp := make([]string, 0, len(in))
		for _, s := range in {
			if t := strings.ToUpper(strings.TrimSpace(s)); t != "" {
				cp = append(cp, t)
			}
		}
		sort.Strings(cp)
		return strings.Join(cp, ", ")
	}
	cmpStr("HEADER", "sizes", normSlice(v1.Sizes), normSlice(v2.Sizes), true)
	cmpStr("HEADER", "colors", normSlice(v1.Colors), normSlice(v2.Colors), true)

	// Measurements diff
	mKeys := map[string]bool{}
	for k := range v1.Measurements {
		mKeys[k] = true
	}
	for k := range v2.Measurements {
		mKeys[k] = true
	}
	sortedM := make([]string, 0, len(mKeys))
	for k := range mKeys {
		sortedM = append(sortedM, k)
	}
	sort.Strings(sortedM)
	for _, k := range sortedM {
		val1, ok1 := v1.Measurements[k]
		val2, ok2 := v2.Measurements[k]
		if ok1 && !ok2 {
			add("MEASUREMENT", k, "REMOVED", fmt.Sprintf("%.2f", val1), "", true)
		} else if !ok1 && ok2 {
			add("MEASUREMENT", k, "ADDED", "", fmt.Sprintf("%.2f", val2), true)
		} else if math.Abs(val1-val2) > 0.01 {
			add("MEASUREMENT", k, "CHANGED", fmt.Sprintf("%.2f", val1), fmt.Sprintf("%.2f", val2), true)
		}
	}

	// BOM diff keyed by SKU
	b1 := map[string]techPackBOMLineV68{}
	b2 := map[string]techPackBOMLineV68{}
	bKeys := map[string]bool{}
	for _, l := range v1.BOM {
		k := strings.ToUpper(strings.TrimSpace(l.SKU))
		if k != "" {
			b1[k] = l
			bKeys[k] = true
		}
	}
	for _, l := range v2.BOM {
		k := strings.ToUpper(strings.TrimSpace(l.SKU))
		if k != "" {
			b2[k] = l
			bKeys[k] = true
		}
	}
	sortedB := make([]string, 0, len(bKeys))
	for k := range bKeys {
		sortedB = append(sortedB, k)
	}
	sort.Strings(sortedB)
	for _, sku := range sortedB {
		l1, ok1 := b1[sku]
		l2, ok2 := b2[sku]
		if ok1 && !ok2 {
			add("BOM", sku, "REMOVED", fmt.Sprintf("%.3f %s", l1.Consumption, l1.UOM), "", true)
		} else if !ok1 && ok2 {
			add("BOM", sku, "ADDED", "", fmt.Sprintf("%.3f %s", l2.Consumption, l2.UOM), true)
		} else if math.Abs(l1.Consumption-l2.Consumption) > 0.0005 || math.Abs(l1.WastagePct-l2.WastagePct) > 0.01 {
			add("BOM", sku, "CHANGED",
				fmt.Sprintf("cons=%.3f, waste=%.1f%%", l1.Consumption, l1.WastagePct),
				fmt.Sprintf("cons=%.3f, waste=%.1f%%", l2.Consumption, l2.WastagePct), true)
		}
	}

	res.RequiresRecosting = res.CriticalChangeCount > 0
	return res
}

func (s *EdgeServer) handleTechPackDiffV68(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req techPackDiffRequestV68
	if !candidateJSONBody(w, r, 65536, &req) {
		return
	}
	docJSON(w, http.StatusOK, computeTechPackDiffV68(req))
}
