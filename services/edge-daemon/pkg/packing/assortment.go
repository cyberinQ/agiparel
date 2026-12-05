package packing

import (
	"errors"
	"fmt"
	"math"
	"strings"
)

// PackMode selects how SKUs are grouped into physical cartons per tech-pack rules.
type PackMode string

const (
	PackModeExplicitRecipe    PackMode = "EXPLICIT_RECIPE"
	PackModeAssortedSize      PackMode = "ASSORTED_SIZE"
	PackModeAssortedColorSize PackMode = "ASSORTED_COLOR_SIZE"
	PackModeSolid             PackMode = "SOLID"
)

// SKUDemand represents one colour/size/UPC quantity line from a buyer PO.
type SKUDemand struct {
	Color string `json:"color"`
	Size  string `json:"size"`
	UPC   string `json:"upc"`
	Qty   int    `json:"qty"`
}

// BoxSpecSI stores physical carton dimensions and gross weight in canonical SI units (meters, kg).
type BoxSpecSI struct {
	LengthM  float64 `json:"length_m"`
	WidthM   float64 `json:"width_m"`
	HeightM  float64 `json:"height_m"`
	WeightKg float64 `json:"weight_kg"`
}

// VolumeCBM returns the exterior volume of one carton in cubic meters (m^3).
func (b BoxSpecSI) VolumeCBM() float64 {
	if b.LengthM <= 0 || b.WidthM <= 0 || b.HeightM <= 0 {
		return 0
	}
	return b.LengthM * b.WidthM * b.HeightM
}

// ExplicitGroupRule defines a tech-pack or buyer packing-list carton group directly.
type ExplicitGroupRule struct {
	Label       string      `json:"label"`
	BoxIDPrefix string      `json:"box_id_prefix"`
	Cartons     int         `json:"cartons"`
	Items       []RatioSlot `json:"items"`
	Box         BoxSpecSI   `json:"box"`
}

// PlanRequest is the zero-hardcoding input to BuildPackingPlan.
type PlanRequest struct {
	PONumber       string              `json:"po_number"`
	Mode           PackMode            `json:"mode"`
	PcsPerCarton   int                 `json:"pcs_per_carton"`
	Box            BoxSpecSI           `json:"box"`
	SKUs           []SKUDemand         `json:"skus"`
	ExplicitGroups []ExplicitGroupRule `json:"explicit_groups,omitempty"`
}

// CartonGroup is one homogeneous range of identical physical cartons [StartBox..EndBox].
type CartonGroup struct {
	GroupIndex    int         `json:"group_index"`
	Label         string      `json:"label"`
	Mode          PackMode    `json:"mode"`
	StartBox      int         `json:"start_box"`
	EndBox        int         `json:"end_box"`
	Cartons       int         `json:"cartons"`
	PcsPerCarton  int         `json:"pcs_per_carton"`
	TotalPcs      int         `json:"total_pcs"`
	BoxIDPrefix   string      `json:"box_id_prefix"`
	Slots         []RatioSlot `json:"slots"`
	Box           BoxSpecSI   `json:"box"`
	TotalCBM      float64     `json:"total_cbm"`
	TotalWeightKg float64     `json:"total_weight_kg"`
	IsResidual    bool        `json:"is_residual"`
}

// PackingPlan is the deterministic, conserved carton packing output.
type PackingPlan struct {
	PONumber      string        `json:"po_number"`
	Groups        []CartonGroup `json:"groups"`
	TotalCartons  int           `json:"total_cartons"`
	TotalPcs      int           `json:"total_pcs"`
	TotalCBM      float64       `json:"total_cbm"`
	TotalWeightKg float64       `json:"total_weight_kg"`
	Warnings      []string      `json:"warnings,omitempty"`
}

func gcd(a, b int) int {
	if a < 0 {
		a = -a
	}
	if b < 0 {
		b = -b
	}
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

func gcdSlice(vals []int) int {
	g := 0
	for _, v := range vals {
		if v > 0 {
			g = gcd(g, v)
		}
	}
	return g
}

// BuildPackingPlan computes a deterministic, zero-hardcoding carton packing plan in SI units.
func BuildPackingPlan(req PlanRequest) (PackingPlan, error) {
	plan := PackingPlan{PONumber: strings.TrimSpace(req.PONumber)}
	mode := req.Mode
	if mode == "" {
		if len(req.ExplicitGroups) > 0 {
			mode = PackModeExplicitRecipe
		} else {
			mode = PackModeAssortedSize
		}
	}

	boxCursor := 1
	addGroup := func(label string, m PackMode, cartons int, slots []RatioSlot, box BoxSpecSI, prefix string, residual bool) {
		if cartons <= 0 || len(slots) == 0 {
			return
		}
		pcsPer := 0
		for _, sl := range slots {
			pcsPer += sl.TargetQty
		}
		if prefix == "" {
			prefix = fmt.Sprintf("%s-G%02d", plan.PONumber, len(plan.Groups)+1)
		}
		g := CartonGroup{
			GroupIndex:    len(plan.Groups) + 1,
			Label:         label,
			Mode:          m,
			StartBox:      boxCursor,
			EndBox:        boxCursor + cartons - 1,
			Cartons:       cartons,
			PcsPerCarton:  pcsPer,
			TotalPcs:      cartons * pcsPer,
			BoxIDPrefix:   prefix,
			Slots:         slots,
			Box:           box,
			TotalCBM:      float64(cartons) * box.VolumeCBM(),
			TotalWeightKg: float64(cartons) * box.WeightKg,
			IsResidual:    residual,
		}
		boxCursor += cartons
		plan.Groups = append(plan.Groups, g)
		plan.TotalCartons += g.Cartons
		plan.TotalPcs += g.TotalPcs
		plan.TotalCBM += g.TotalCBM
		plan.TotalWeightKg += g.TotalWeightKg
	}

	switch mode {
	case PackModeExplicitRecipe:
		if len(req.ExplicitGroups) == 0 {
			return plan, errors.New("ERR_PACK_EMPTY_EXPLICIT_GROUPS")
		}
		for i, eg := range req.ExplicitGroups {
			if eg.Cartons <= 0 {
				return plan, fmt.Errorf("ERR_PACK_INVALID_CARTON_COUNT_GROUP_%d", i+1)
			}
			label := strings.TrimSpace(eg.Label)
			if label == "" {
				label = fmt.Sprintf("Group %d", i+1)
			}
			addGroup(label, PackModeExplicitRecipe, eg.Cartons, eg.Items, eg.Box, eg.BoxIDPrefix, false)
		}
		return plan, nil

	case PackModeAssortedSize:
		if len(req.SKUs) == 0 {
			return plan, errors.New("ERR_PACK_EMPTY_SKUS")
		}
		var colorOrder []string
		byColor := map[string][]SKUDemand{}
		for _, s := range req.SKUs {
			if s.Qty <= 0 {
				continue
			}
			c := strings.TrimSpace(s.Color)
			if _, ok := byColor[c]; !ok {
				colorOrder = append(colorOrder, c)
			}
			byColor[c] = append(byColor[c], s)
		}
		for _, c := range colorOrder {
			if err := solveAssortedGroup(c, byColor[c], req.PcsPerCarton, req.Box, PackModeAssortedSize, addGroup, &plan.Warnings); err != nil {
				return plan, err
			}
		}
		return plan, nil

	case PackModeAssortedColorSize:
		if len(req.SKUs) == 0 {
			return plan, errors.New("ERR_PACK_EMPTY_SKUS")
		}
		var active []SKUDemand
		for _, s := range req.SKUs {
			if s.Qty > 0 {
				active = append(active, s)
			}
		}
		if err := solveAssortedGroup("ALL_COLORS", active, req.PcsPerCarton, req.Box, PackModeAssortedColorSize, addGroup, &plan.Warnings); err != nil {
			return plan, err
		}
		return plan, nil

	case PackModeSolid:
		if len(req.SKUs) == 0 {
			return plan, errors.New("ERR_PACK_EMPTY_SKUS")
		}
		if req.PcsPerCarton <= 0 {
			return plan, errors.New("ERR_PACK_INVALID_PCS_PER_CARTON")
		}
		for _, s := range req.SKUs {
			if s.Qty <= 0 {
				continue
			}
			full := s.Qty / req.PcsPerCarton
			rem := s.Qty % req.PcsPerCarton
			label := fmt.Sprintf("%s / %s", s.Color, s.Size)
			if full > 0 {
				addGroup(label, PackModeSolid, full, []RatioSlot{{UPC: s.UPC, TargetQty: req.PcsPerCarton}}, req.Box, "", false)
			}
			if rem > 0 {
				addGroup(label+" (Residual)", PackModeSolid, 1, []RatioSlot{{UPC: s.UPC, TargetQty: rem}}, req.Box, "", true)
				plan.Warnings = append(plan.Warnings, fmt.Sprintf("Residual solid carton for %s: %d/%d pcs", label, rem, req.PcsPerCarton))
			}
		}
		return plan, nil

	default:
		return plan, fmt.Errorf("ERR_PACK_UNKNOWN_MODE: %q", mode)
	}
}

func solveAssortedGroup(
	label string,
	skus []SKUDemand,
	pcsPerCarton int,
	box BoxSpecSI,
	mode PackMode,
	addGroup func(label string, m PackMode, cartons int, slots []RatioSlot, box BoxSpecSI, prefix string, residual bool),
	warnings *[]string,
) error {
	if len(skus) == 0 {
		return nil
	}
	qtys := make([]int, len(skus))
	totalQty := 0
	for i, s := range skus {
		qtys[i] = s.Qty
		totalQty += s.Qty
	}
	g := gcdSlice(qtys)
	if g <= 0 {
		return fmt.Errorf("ERR_PACK_ZERO_DEMAND_%s", label)
	}
	baseSum := totalQty / g
	targetCap := pcsPerCarton
	if targetCap <= 0 {
		targetCap = baseSum
	}

	// Exact GCD ratio pack when targetCap is a multiple of the irreducible base ratio sum
	if targetCap%baseSum == 0 && totalQty%targetCap == 0 {
		mult := targetCap / baseSum
		cartons := totalQty / targetCap
		slots := make([]RatioSlot, 0, len(skus))
		for _, s := range skus {
			slots = append(slots, RatioSlot{
				UPC:       s.UPC,
				TargetQty: (s.Qty / g) * mult,
			})
		}
		addGroup(label, mode, cartons, slots, box, "", false)
		return nil
	}

	// Non-exact fallback: pack full solid cartons per SKU + explicit residual warning
	*warnings = append(*warnings, fmt.Sprintf("%s: demand ratio sum %d does not divide %d pcs/carton evenly; falling back to per-SKU solid cartons", label, baseSum, targetCap))
	for _, s := range skus {
		full := s.Qty / targetCap
		rem := s.Qty % targetCap
		subLabel := fmt.Sprintf("%s / %s", s.Color, s.Size)
		if full > 0 {
			addGroup(subLabel, PackModeSolid, full, []RatioSlot{{UPC: s.UPC, TargetQty: targetCap}}, box, "", false)
		}
		if rem > 0 {
			addGroup(subLabel+" (Residual)", PackModeSolid, 1, []RatioSlot{{UPC: s.UPC, TargetQty: rem}}, box, "", true)
		}
	}
	return nil
}

// RoundCBM rounds a cubic meter value to 4 decimal places for display.
func RoundCBM(cbm float64) float64 {
	return math.Round(cbm*10000) / 10000
}
