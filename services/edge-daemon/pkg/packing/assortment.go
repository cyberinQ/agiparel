package packing

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// PackMode selects how SKUs are grouped into physical cartons per tech-pack rules.
type PackMode string

const (
	PackModeExplicitRecipe    PackMode = "EXPLICIT_RECIPE"
	PackModeAssortedSize      PackMode = "ASSORTED_SIZE"
	PackModeAssortedColorSize PackMode = "ASSORTED_COLOR_SIZE"
	PackModeAssortedPrepack   PackMode = "ASSORTED_PREPACK"
	PackModeSolid             PackMode = "SOLID"
)

// BlisterMode distinguishes solid-size inner polybags (e.g. Walmart 2 pcs/bag)
// from assorted multi-size prepack blisters (e.g. Perry Ellis 12 pcs/blister).
type BlisterMode string

const (
	BlisterModeSolidSize       BlisterMode = "SOLID_SIZE"
	BlisterModeAssortedPrepack BlisterMode = "ASSORTED_PREPACK"
)

// SKUDemand represents one colour/size/UPC quantity line from a buyer PO.
// Optional PackGroup, PcsPerCarton, and PcsPerBlister allow multiple carton
// pack specs within the same colorway (e.g., 24/2 for sizes 30,32,40,42 and
// 48/2 for sizes 34,36,38) with zero hardcoding.
type SKUDemand struct {
	Color         string `json:"color"`
	Size          string `json:"size"`
	UPC           string `json:"upc"`
	Qty           int    `json:"qty"`
	PackGroup     string `json:"pack_group,omitempty"`
	PcsPerCarton  int    `json:"pcs_per_carton,omitempty"`
	PcsPerBlister int    `json:"pcs_per_blister,omitempty"`
	BlisterRatio  int    `json:"blister_ratio,omitempty"`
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
	Label         string      `json:"label"`
	BoxIDPrefix   string      `json:"box_id_prefix"`
	Cartons       int         `json:"cartons"`
	PcsPerBlister int         `json:"pcs_per_blister,omitempty"`
	BlisterMode   BlisterMode `json:"blister_mode,omitempty"`
	Items         []RatioSlot `json:"items"`
	Box           BoxSpecSI   `json:"box"`
}

// PlanRequest is the zero-hardcoding input to BuildPackingPlan.
type PlanRequest struct {
	PONumber        string              `json:"po_number"`
	Mode            PackMode            `json:"mode"`
	BlisterMode     BlisterMode         `json:"blister_mode,omitempty"`
	PcsPerCarton    int                 `json:"pcs_per_carton"`
	PcsPerBlister   int                 `json:"pcs_per_blister,omitempty"`
	DeclaredCartons int                 `json:"declared_cartons,omitempty"`
	Box             BoxSpecSI           `json:"box"`
	SKUs            []SKUDemand         `json:"skus"`
	ExplicitGroups  []ExplicitGroupRule `json:"explicit_groups,omitempty"`
}

// CartonGroup is one homogeneous range of identical physical cartons [StartBox..EndBox].
type CartonGroup struct {
	GroupIndex        int         `json:"group_index"`
	Label             string      `json:"label"`
	Mode              PackMode    `json:"mode"`
	BlisterMode       BlisterMode `json:"blister_mode,omitempty"`
	StartBox          int         `json:"start_box"`
	EndBox            int         `json:"end_box"`
	Cartons           int         `json:"cartons"`
	PcsPerCarton      int         `json:"pcs_per_carton"`
	PcsPerBlister     int         `json:"pcs_per_blister,omitempty"`
	BlistersPerCarton int         `json:"blisters_per_carton,omitempty"`
	TotalBlisters     int         `json:"total_blisters,omitempty"`
	TotalPcs          int         `json:"total_pcs"`
	BoxIDPrefix       string      `json:"box_id_prefix"`
	Slots             []RatioSlot `json:"slots"`
	Box               BoxSpecSI   `json:"box"`
	TotalCBM          float64     `json:"total_cbm"`
	TotalWeightKg     float64     `json:"total_weight_kg"`
	IsResidual        bool        `json:"is_residual"`
}

// PackingPlan is the deterministic, conserved carton packing output.
type PackingPlan struct {
	PONumber        string        `json:"po_number"`
	Groups          []CartonGroup `json:"groups"`
	TotalCartons    int           `json:"total_cartons"`
	TotalPcs        int           `json:"total_pcs"`
	TotalCBM        float64       `json:"total_cbm"`
	TotalWeightKg   float64       `json:"total_weight_kg"`
	Warnings        []string      `json:"warnings,omitempty"`
	Inconsistencies []string      `json:"inconsistencies,omitempty"`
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

	defaultBlisterMode := req.BlisterMode
	if defaultBlisterMode == "" {
		if mode == PackModeAssortedPrepack {
			defaultBlisterMode = BlisterModeAssortedPrepack
		} else {
			defaultBlisterMode = BlisterModeSolidSize
		}
	}

	boxCursor := 1
	addGroupWithBlister := func(label string, m PackMode, bm BlisterMode, cartons int, slots []RatioSlot, box BoxSpecSI, prefix string, pcsPerBlister int, residual bool) {
		if cartons <= 0 || len(slots) == 0 {
			return
		}
		if bm == "" {
			bm = defaultBlisterMode
		}
		pcsPer := 0
		for _, sl := range slots {
			pcsPer += sl.TargetQty
		}
		blistersPerCtn := 0
		if pcsPerBlister > 0 {
			if pcsPer%pcsPerBlister != 0 {
				plan.Inconsistencies = append(plan.Inconsistencies,
					fmt.Sprintf("%s: %d pcs/ctn is not divisible by %d pcs/polybag", label, pcsPer, pcsPerBlister))
			} else {
				blistersPerCtn = pcsPer / pcsPerBlister
			}
			if bm == BlisterModeAssortedPrepack {
				if blistersPerCtn > 0 {
					for _, sl := range slots {
						if sl.TargetQty%blistersPerCtn != 0 {
							plan.Inconsistencies = append(plan.Inconsistencies,
								fmt.Sprintf("%s (UPC %s): %d pcs/ctn cannot split evenly across %d assorted prepack blisters", label, sl.UPC, sl.TargetQty, blistersPerCtn))
						}
					}
				}
			} else {
				for _, sl := range slots {
					if sl.TargetQty%pcsPerBlister != 0 {
						plan.Inconsistencies = append(plan.Inconsistencies,
							fmt.Sprintf("%s (UPC %s): %d pcs/ctn is not a whole multiple of %d pcs/polybag", label, sl.UPC, sl.TargetQty, pcsPerBlister))
					}
				}
			}
		}
		if prefix == "" {
			prefix = fmt.Sprintf("%s-G%02d", plan.PONumber, len(plan.Groups)+1)
		}
		g := CartonGroup{
			GroupIndex:        len(plan.Groups) + 1,
			Label:             label,
			Mode:              m,
			BlisterMode:       bm,
			StartBox:          boxCursor,
			EndBox:            boxCursor + cartons - 1,
			Cartons:           cartons,
			PcsPerCarton:      pcsPer,
			PcsPerBlister:     pcsPerBlister,
			BlistersPerCarton: blistersPerCtn,
			TotalBlisters:     cartons * blistersPerCtn,
			TotalPcs:          cartons * pcsPer,
			BoxIDPrefix:       prefix,
			Slots:             slots,
			Box:               box,
			TotalCBM:          float64(cartons) * box.VolumeCBM(),
			TotalWeightKg:     float64(cartons) * box.WeightKg,
			IsResidual:        residual,
		}
		boxCursor += cartons
		plan.Groups = append(plan.Groups, g)
		plan.TotalCartons += g.Cartons
		plan.TotalPcs += g.TotalPcs
		plan.TotalCBM += g.TotalCBM
		plan.TotalWeightKg += g.TotalWeightKg
	}
	addGroup := func(label string, m PackMode, cartons int, slots []RatioSlot, box BoxSpecSI, prefix string, pcsPerBlister int, residual bool) {
		addGroupWithBlister(label, m, defaultBlisterMode, cartons, slots, box, prefix, pcsPerBlister, residual)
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
			blister := eg.PcsPerBlister
			if blister <= 0 {
				blister = req.PcsPerBlister
			}
			addGroupWithBlister(label, PackModeExplicitRecipe, eg.BlisterMode, eg.Cartons, eg.Items, eg.Box, eg.BoxIDPrefix, blister, false)
		}

	case PackModeAssortedPrepack:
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
		for _, color := range colorOrder {
			items := byColor[color]
			capVal := req.PcsPerCarton
			blisterVal := req.PcsPerBlister
			if items[0].PcsPerCarton > 0 {
				capVal = items[0].PcsPerCarton
			}
			if items[0].PcsPerBlister > 0 {
				blisterVal = items[0].PcsPerBlister
			}
			if err := solveAssortedPrepackGroup(color, items, capVal, blisterVal, req.Box, addGroupWithBlister, &plan.Warnings, &plan.Inconsistencies); err != nil {
				return plan, err
			}
		}

	case PackModeAssortedSize:
		if len(req.SKUs) == 0 {
			return plan, errors.New("ERR_PACK_EMPTY_SKUS")
		}
		var groupOrder []string
		byGroup := map[string][]SKUDemand{}
		groupCap := map[string]int{}
		groupBlister := map[string]int{}
		for _, s := range req.SKUs {
			if s.Qty <= 0 {
				continue
			}
			c := strings.TrimSpace(s.Color)
			capVal := s.PcsPerCarton
			if capVal <= 0 {
				capVal = req.PcsPerCarton
			}
			blisterVal := s.PcsPerBlister
			if blisterVal <= 0 {
				blisterVal = req.PcsPerBlister
			}
			pg := strings.TrimSpace(s.PackGroup)
			if pg == "" && (s.PcsPerCarton > 0 || s.PcsPerBlister > 0) {
				if blisterVal > 0 {
					pg = fmt.Sprintf("%d/%d", capVal, blisterVal)
				} else {
					pg = fmt.Sprintf("%d", capVal)
				}
			}
			key := c
			if pg != "" {
				key = c + " [" + pg + "]"
			}
			if _, ok := byGroup[key]; !ok {
				groupOrder = append(groupOrder, key)
				groupCap[key] = capVal
				groupBlister[key] = blisterVal
			}
			byGroup[key] = append(byGroup[key], s)
		}
		for _, key := range groupOrder {
			if err := solveAssortedGroup(key, byGroup[key], groupCap[key], groupBlister[key], req.Box, PackModeAssortedSize, addGroup, &plan.Warnings, &plan.Inconsistencies); err != nil {
				return plan, err
			}
		}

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
		if err := solveAssortedGroup("ALL_COLORS", active, req.PcsPerCarton, req.PcsPerBlister, req.Box, PackModeAssortedColorSize, addGroup, &plan.Warnings, &plan.Inconsistencies); err != nil {
			return plan, err
		}

	case PackModeSolid:
		if len(req.SKUs) == 0 {
			return plan, errors.New("ERR_PACK_EMPTY_SKUS")
		}
		colorRank := map[string]int{}
		for _, s := range req.SKUs {
			c := strings.TrimSpace(s.Color)
			if _, ok := colorRank[c]; !ok {
				colorRank[c] = len(colorRank)
			}
		}
		sortedSKUs := append([]SKUDemand(nil), req.SKUs...)
		sort.SliceStable(sortedSKUs, func(i, j int) bool {
			ci, cj := strings.TrimSpace(sortedSKUs[i].Color), strings.TrimSpace(sortedSKUs[j].Color)
			if colorRank[ci] != colorRank[cj] {
				return colorRank[ci] < colorRank[cj]
			}
			return compareSizeAsc(sortedSKUs[i].Size, sortedSKUs[j].Size)
		})
		for _, s := range sortedSKUs {
			if s.Qty <= 0 {
				continue
			}
			capVal := s.PcsPerCarton
			if capVal <= 0 {
				capVal = req.PcsPerCarton
			}
			if capVal <= 0 {
				return plan, errors.New("ERR_PACK_INVALID_PCS_PER_CARTON")
			}
			blisterVal := s.PcsPerBlister
			if blisterVal <= 0 {
				blisterVal = req.PcsPerBlister
			}
			full := s.Qty / capVal
			rem := s.Qty % capVal
			label := fmt.Sprintf("%s / %s", s.Color, s.Size)
			if full > 0 {
				addGroup(label, PackModeSolid, full, []RatioSlot{{UPC: s.UPC, TargetQty: capVal}}, req.Box, "", blisterVal, false)
			}
			if rem > 0 {
				addGroup(label+" (Residual)", PackModeSolid, 1, []RatioSlot{{UPC: s.UPC, TargetQty: rem}}, req.Box, "", blisterVal, true)
				plan.Warnings = append(plan.Warnings, fmt.Sprintf("Residual solid carton for %s: %d/%d pcs", label, rem, capVal))
				plan.Inconsistencies = append(plan.Inconsistencies, fmt.Sprintf("%s: %d pcs does not divide evenly into %d pcs/ctn (remainder %d pcs)", label, s.Qty, capVal, rem))
			}
		}

	default:
		return plan, fmt.Errorf("ERR_PACK_UNKNOWN_MODE: %q", mode)
	}

	if req.DeclaredCartons > 0 && plan.TotalCartons != req.DeclaredCartons {
		plan.Inconsistencies = append(plan.Inconsistencies,
			fmt.Sprintf("PO declared %d cartons, but current packing formula computes %d cartons (delta %+d)", req.DeclaredCartons, plan.TotalCartons, plan.TotalCartons-req.DeclaredCartons))
	}
	return plan, nil
}

func solveAssortedGroup(
	label string,
	skus []SKUDemand,
	pcsPerCarton int,
	pcsPerBlister int,
	box BoxSpecSI,
	mode PackMode,
	addGroup func(label string, m PackMode, cartons int, slots []RatioSlot, box BoxSpecSI, prefix string, pcsPerBlister int, residual bool),
	warnings *[]string,
	inconsistencies *[]string,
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
		addGroup(label, mode, cartons, slots, box, "", pcsPerBlister, false)
		return nil
	}

	// Non-exact fallback: flag explicit inconsistency and pack solid cartons per SKU
	msg := fmt.Sprintf("%s: total %d pcs (base ratio sum %d) cannot form exact %d pcs/ctn assorted cartons", label, totalQty, baseSum, targetCap)
	*warnings = append(*warnings, msg)
	*inconsistencies = append(*inconsistencies, msg)
	for _, s := range skus {
		full := s.Qty / targetCap
		rem := s.Qty % targetCap
		subLabel := fmt.Sprintf("%s / %s", s.Color, s.Size)
		if full > 0 {
			addGroup(subLabel, PackModeSolid, full, []RatioSlot{{UPC: s.UPC, TargetQty: targetCap}}, box, "", pcsPerBlister, false)
		}
		if rem > 0 {
			addGroup(subLabel+" (Residual)", PackModeSolid, 1, []RatioSlot{{UPC: s.UPC, TargetQty: rem}}, box, "", pcsPerBlister, true)
		}
	}
	return nil
}

func solveAssortedPrepackGroup(
	label string,
	skus []SKUDemand,
	pcsPerCarton int,
	pcsPerBlister int,
	box BoxSpecSI,
	addGroup func(label string, m PackMode, bm BlisterMode, cartons int, slots []RatioSlot, box BoxSpecSI, prefix string, pcsPerBlister int, residual bool),
	warnings *[]string,
	inconsistencies *[]string,
) error {
	if len(skus) == 0 {
		return nil
	}
	qtys := make([]int, len(skus))
	totalQty := 0
	hasExplicitRatio := true
	ratioSum := 0
	for i, s := range skus {
		qtys[i] = s.Qty
		totalQty += s.Qty
		if s.BlisterRatio <= 0 {
			hasExplicitRatio = false
		} else {
			ratioSum += s.BlisterRatio
		}
	}
	g := gcdSlice(qtys)
	if g <= 0 {
		return fmt.Errorf("ERR_PACK_ZERO_DEMAND_%s", label)
	}
	ratios := make([]int, len(skus))
	if hasExplicitRatio && ratioSum > 0 {
		for i, s := range skus {
			ratios[i] = s.BlisterRatio
		}
	} else {
		ratioSum = totalQty / g
		for i, s := range skus {
			ratios[i] = s.Qty / g
		}
	}
	if pcsPerBlister <= 0 {
		pcsPerBlister = ratioSum
	}
	if pcsPerCarton <= 0 {
		pcsPerCarton = pcsPerBlister
	}
	if ratioSum != pcsPerBlister {
		msg := fmt.Sprintf("%s: prepack blister ratio sum %d does not equal %d pcs/blister", label, ratioSum, pcsPerBlister)
		*warnings = append(*warnings, msg)
		*inconsistencies = append(*inconsistencies, msg)
	}
	if pcsPerCarton%pcsPerBlister != 0 {
		msg := fmt.Sprintf("%s: %d pcs/ctn is not divisible by %d pcs/blister", label, pcsPerCarton, pcsPerBlister)
		*warnings = append(*warnings, msg)
		*inconsistencies = append(*inconsistencies, msg)
		return nil
	}
	blistersPerCtn := pcsPerCarton / pcsPerBlister
	if totalQty%pcsPerCarton != 0 {
		msg := fmt.Sprintf("%s: %d pcs is not divisible by %d pcs/ctn (broken prepack prohibited)", label, totalQty, pcsPerCarton)
		*warnings = append(*warnings, msg)
		*inconsistencies = append(*inconsistencies, msg)
		return nil
	}
	cartons := totalQty / pcsPerCarton
	slots := make([]RatioSlot, 0, len(skus))
	for i, s := range skus {
		pcsInCtn := ratios[i] * blistersPerCtn
		if s.Qty != cartons*pcsInCtn {
			msg := fmt.Sprintf("%s Size %s: ordered %d pcs != %d cartons x %d pcs/ctn", label, s.Size, s.Qty, cartons, pcsInCtn)
			*warnings = append(*warnings, msg)
			*inconsistencies = append(*inconsistencies, msg)
		}
		slots = append(slots, RatioSlot{UPC: s.UPC, TargetQty: pcsInCtn})
	}
	addGroup(label, PackModeAssortedPrepack, BlisterModeAssortedPrepack, cartons, slots, box, "", pcsPerBlister, false)
	return nil
}

var apparelSizeOrder = map[string]int{
	"XXXS": 1, "XXS": 2, "XS": 3, "S": 4, "M": 5, "L": 6, "XL": 7,
	"XXL": 8, "2XL": 8, "XXXL": 9, "3XL": 9, "4XL": 10, "5XL": 11, "6XL": 12, "OS": 99,
}

func sizeSortTuple(raw string) (int, int, int, string) {
	u := strings.ToUpper(strings.TrimSpace(raw))
	if r, ok := apparelSizeOrder[u]; ok {
		return 0, r, 0, u
	}
	parts := strings.FieldsFunc(u, func(r rune) bool { return r == '/' || r == 'X' || r == '-' || r == ' ' })
	if len(parts) >= 1 {
		p0 := strings.TrimRight(parts[0], "WLRT")
		if n0, err := strconv.Atoi(p0); err == nil {
			n1 := 0
			if len(parts) >= 2 {
				if v, err2 := strconv.Atoi(strings.TrimRight(parts[1], "WLRT")); err2 == nil {
					n1 = v
				}
			}
			return 1, n0, n1, u
		}
	}
	return 2, 0, 0, u
}

func compareSizeAsc(a, b string) bool {
	ak, a1, a2, as := sizeSortTuple(a)
	bk, b1, b2, bs := sizeSortTuple(b)
	if ak != bk {
		return ak < bk
	}
	if a1 != b1 {
		return a1 < b1
	}
	if a2 != b2 {
		return a2 < b2
	}
	return as < bs
}

// RoundCBM rounds a cubic meter value to 4 decimal places for display.
func RoundCBM(cbm float64) float64 {
	return math.Round(cbm*10000) / 10000
}
