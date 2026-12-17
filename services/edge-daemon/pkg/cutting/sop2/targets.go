// Author: Sunil Jain, 2026-11-11 — Deterministic, bounded SOP-2 cutting target optimizer.
// Recommendations do not represent production cuts, approvals or stock movements.
package sop2

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// SKU keys are canonical "color|size" identifiers; ordered quantities come from the buyer PO.
type SKU struct {
	Key        string `json:"key"`
	Ordered    int64  `json:"ordered"`
	MinExtraBP int64  `json:"min_extra_bp"` // basis points; 100 == 1%.
	MaxExtraBP int64  `json:"max_extra_bp"`
}

type Marker struct {
	ID            string           `json:"id"`
	FabricSKU     string           `json:"fabric_sku"`
	Shade         string           `json:"shade"`
	LengthMM      int64            `json:"length_mm"`
	WidthMM       int64            `json:"width_mm"`
	TableLengthMM int64            `json:"table_length_mm"`
	MaxPlies      int64            `json:"max_plies"`
	MinutesPerCut int64            `json:"minutes_per_cut"`
	Ratios        map[string]int64 `json:"ratios"`
	Approved      bool             `json:"approved"`
}

type TargetRequest struct {
	SKUs         []SKU    `json:"skus"`
	Markers      []Marker `json:"markers"`
	POMinExtraBP int64    `json:"po_min_extra_bp"`
	POMaxExtraBP int64    `json:"po_max_extra_bp"`
	MaxCuts      int      `json:"max_cuts"`
	MaxStates    int      `json:"max_states"`
}

type CutStep struct {
	MarkerID string           `json:"marker_id"`
	Plies    int64            `json:"plies"`
	Yield    map[string]int64 `json:"yield"`
	FabricMM int64            `json:"fabric_mm"`
	Minutes  int64            `json:"minutes"`
}

type TargetResult struct {
	Feasible         bool             `json:"feasible"`
	OptimalityProven bool             `json:"optimality_proven"`
	SearchTruncated  bool             `json:"search_truncated"`
	Objective        string           `json:"objective"`
	Frozen           bool             `json:"frozen"`
	MaterialVerified bool             `json:"material_verified"`
	TargetBySKU      map[string]int64 `json:"target_by_sku"`
	ExtrasBySKU      map[string]int64 `json:"extras_by_sku"`
	Steps            []CutStep        `json:"steps"`
	Cuts             int              `json:"cuts"`
	FabricMM         int64            `json:"fabric_mm"`
	Minutes          int64            `json:"minutes"`
	Reason           string           `json:"reason,omitempty"`
}

type searchState struct {
	qty             []int64
	length, minutes int64
	steps           []CutStep
}

func ceilBP(q, bp int64) int64 { return (q*bp + 9999) / 10000 }
func qtyKey(v []int64) string {
	var b strings.Builder
	for _, n := range v {
		b.WriteString(strconv.FormatInt(n, 10))
		b.WriteByte('/')
	}
	return b.String()
}
func cheaper(a, b searchState) bool {
	return a.length < b.length || (a.length == b.length && a.minutes < b.minutes)
}

func solveTargetsBounds(
	keys []string,
	orderedByIdx, minV, maxV []int64,
	requiredPO, allowedPO int64,
	markers []Marker,
	maxCuts, maxStates int,
) (TargetResult, error) {
	result := TargetResult{
		Objective:        "MIN_CUTS_THEN_FABRIC_MM_THEN_MINUTES",
		Frozen:           false,
		MaterialVerified: false,
		TargetBySKU:      map[string]int64{},
		ExtrasBySKU:      map[string]int64{},
	}
	if maxCuts == 0 {
		maxCuts = 24
	}
	if maxStates == 0 {
		maxStates = 40000
	}
	if maxCuts < 1 || maxCuts > 100 || maxStates < 1 || maxStates > 200000 {
		return result, errors.New("SOP2_SEARCH_LIMIT_INVALID")
	}
	var minPO, maxPO int64
	idx := make(map[string]int, len(keys))
	for i, k := range keys {
		idx[k] = i
		minPO += minV[i]
		maxPO += maxV[i]
	}
	if requiredPO > maxPO || allowedPO < minPO {
		result.Reason = "EXTRA_BANDS_INFEASIBLE"
		return result, nil
	}
	type action struct {
		step       CutStep
		increments []int64
	}
	actions := make([]action, 0)
	ms := append([]Marker(nil), markers...)
	sort.Slice(ms, func(i, j int) bool { return ms[i].ID < ms[j].ID })
	seenMarkers := map[string]bool{}
	for _, m := range ms {
		if seenMarkers[m.ID] || m.ID == "" || !m.Approved || m.LengthMM <= 0 || m.WidthMM <= 0 || m.TableLengthMM < m.LengthMM || m.MaxPlies < 1 || m.MaxPlies > 210 || m.MinutesPerCut < 1 || len(m.Ratios) == 0 {
			return result, fmt.Errorf("SOP2_MARKER_INVALID: %s", m.ID)
		}
		seenMarkers[m.ID] = true
		vec := make([]int64, len(keys))
		for key, ratio := range m.Ratios {
			i, ok := idx[key]
			if !ok || ratio < 1 || ratio > 80 {
				return result, errors.New("SOP2_MARKER_RATIO_INVALID")
			}
			vec[i] = ratio
		}
		for plies := int64(1); plies <= m.MaxPlies; plies++ {
			out, count := make(map[string]int64), int64(0)
			inc := make([]int64, len(vec))
			for i, r := range vec {
				inc[i] = r * plies
				if inc[i] > maxV[i] {
					count = -1
					break
				}
				if r > 0 {
					out[keys[i]] = inc[i]
					count += inc[i]
				}
			}
			if count < 0 {
				break
			}
			actions = append(actions, action{CutStep{MarkerID: m.ID, Plies: plies, Yield: out, FabricMM: m.LengthMM * plies, Minutes: m.MinutesPerCut}, inc})
		}
	}
	if len(actions) == 0 {
		result.Reason = "NO_FEASIBLE_MARKER_ACTIONS"
		return result, nil
	}
	zero := make([]int64, len(keys))
	states := map[string]searchState{qtyKey(zero): {qty: zero, steps: []CutStep{}}}
	visited := 0
	attempts := 0
	complete := func(q []int64) bool {
		total := int64(0)
		for i, n := range q {
			if n < minV[i] || n > maxV[i] {
				return false
			}
			total += n
		}
		return total >= requiredPO && total <= allowedPO
	}
	for depth := 1; depth <= maxCuts; depth++ {
		next := make(map[string]searchState)
		for _, state := range states {
			for _, a := range actions {
				qty := make([]int64, len(keys))
				total := int64(0)
				ok := true
				for i := range qty {
					qty[i] = state.qty[i] + a.increments[i]
					if qty[i] > maxV[i] {
						ok = false
						break
					}
					total += qty[i]
				}
				if !ok || total > allowedPO {
					continue
				}
				cand := searchState{qty: qty, length: state.length + a.step.FabricMM, minutes: state.minutes + a.step.Minutes, steps: append(append([]CutStep(nil), state.steps...), a.step)}
				key := qtyKey(qty)
				if old, exists := next[key]; !exists || cheaper(cand, old) {
					if !exists {
						visited++
					}
					next[key] = cand
				}
				attempts++
				if visited > maxStates || attempts > maxStates*100 {
					result.SearchTruncated = true
					result.Reason = "SEARCH_LIMIT_REACHED_MORE_CAPACITY_OR_SMALLER_PO_REQUIRED"
					break
				}
			}
			if result.SearchTruncated {
				break
			}
		}
		var best *searchState
		for _, s := range next {
			if complete(s.qty) && (best == nil || cheaper(s, *best)) {
				cp := s
				best = &cp
			}
		}
		if best != nil {
			for i, k := range keys {
				result.TargetBySKU[k] = best.qty[i]
				result.ExtrasBySKU[k] = best.qty[i] - orderedByIdx[i]
			}
			result.Feasible = true
			result.Steps = best.steps
			result.Cuts = depth
			result.FabricMM = best.length
			result.Minutes = best.minutes
			result.OptimalityProven = !result.SearchTruncated
			if result.SearchTruncated {
				result.Reason = "FEASIBLE_BUT_UNPROVEN_SEARCH_TRUNCATED"
			}
			return result, nil
		}
		if result.SearchTruncated {
			return result, nil
		}
		if len(next) == 0 {
			result.Reason = "DISCRETE_TARGETS_UNREACHABLE"
			return result, nil
		}
		states = next
	}
	result.Reason = "NO_FEASIBLE_PLAN_WITHIN_CUT_LIMIT"
	return result, nil
}

// SolveTargets minimizes cuts, then marker-length consumption, then cutting time (basis-point bands).
func SolveTargets(in TargetRequest) (TargetResult, error) {
	result := TargetResult{Objective: "MIN_CUTS_THEN_FABRIC_MM_THEN_MINUTES", TargetBySKU: map[string]int64{}, ExtrasBySKU: map[string]int64{}}
	if len(in.SKUs) == 0 || len(in.SKUs) > 12 || len(in.Markers) == 0 || len(in.Markers) > 24 {
		return result, errors.New("SOP2_SKUS_OR_MARKERS_OUT_OF_RANGE")
	}
	if in.POMinExtraBP < 0 || in.POMaxExtraBP > 10000 || in.POMinExtraBP > in.POMaxExtraBP {
		return result, errors.New("SOP2_PO_EXTRA_BAND_INVALID")
	}
	skus := append([]SKU(nil), in.SKUs...)
	sort.Slice(skus, func(i, j int) bool { return skus[i].Key < skus[j].Key })
	keys := make([]string, len(skus))
	ord, minV, maxV := make([]int64, len(skus)), make([]int64, len(skus)), make([]int64, len(skus))
	seen := map[string]bool{}
	var ordered int64
	for i, s := range skus {
		if strings.TrimSpace(s.Key) == "" || strings.ContainsAny(s.Key, "\x00\r\n") || s.Ordered <= 0 || s.Ordered > 10000000 || s.MinExtraBP < 0 || s.MaxExtraBP > 10000 || s.MinExtraBP > s.MaxExtraBP {
			return result, errors.New("SOP2_SKU_OR_EXTRA_BAND_INVALID")
		}
		if seen[s.Key] {
			return result, errors.New("SOP2_DUPLICATE_SKU")
		}
		seen[s.Key] = true
		keys[i] = s.Key
		ord[i] = s.Ordered
		minV[i] = s.Ordered + ceilBP(s.Ordered, s.MinExtraBP)
		maxV[i] = s.Ordered + ceilBP(s.Ordered, s.MaxExtraBP)
		ordered += s.Ordered
	}
	return solveTargetsBounds(keys, ord, minV, maxV, ordered+ceilBP(ordered, in.POMinExtraBP), ordered+ceilBP(ordered, in.POMaxExtraBP), in.Markers, in.MaxCuts, in.MaxStates)
}

type TargetPieceRequest struct {
	SKUs          []SKUPieceBand `json:"skus"`
	Markers       []Marker       `json:"markers"`
	POMinExtraPcs int64          `json:"po_min_extra_pcs"`
	POMaxExtraPcs int64          `json:"po_max_extra_pcs"`
	MaxCuts       int            `json:"max_cuts"`
	MaxStates     int            `json:"max_states"`
}

// SolveTargetsPcs implements SOP-2 §4.1-4.2 using exact integer-piece extra bands per SKU and PO total.
func SolveTargetsPcs(in TargetPieceRequest) (TargetResult, error) {
	result := TargetResult{Objective: "MIN_CUTS_THEN_FABRIC_MM_THEN_MINUTES", TargetBySKU: map[string]int64{}, ExtrasBySKU: map[string]int64{}}
	if len(in.SKUs) == 0 || len(in.SKUs) > 12 || len(in.Markers) == 0 || len(in.Markers) > 24 {
		return result, errors.New("SOP2_SKUS_OR_MARKERS_OUT_OF_RANGE")
	}
	if in.POMinExtraPcs < 0 || in.POMaxExtraPcs < in.POMinExtraPcs {
		return result, errors.New("SOP2_PO_EXTRA_BAND_INVALID")
	}
	skus := append([]SKUPieceBand(nil), in.SKUs...)
	sort.Slice(skus, func(i, j int) bool { return skus[i].Key < skus[j].Key })
	keys := make([]string, len(skus))
	ord, minV, maxV := make([]int64, len(skus)), make([]int64, len(skus)), make([]int64, len(skus))
	seen := map[string]bool{}
	var ordered int64
	for i, s := range skus {
		if strings.TrimSpace(s.Key) == "" || strings.ContainsAny(s.Key, "\x00\r\n") || s.Ordered <= 0 || s.Ordered > 10000000 || s.MinExtraPcs < 0 || s.MaxExtraPcs < s.MinExtraPcs {
			return result, errors.New("SOP2_SKU_OR_EXTRA_BAND_INVALID")
		}
		if seen[s.Key] {
			return result, errors.New("SOP2_DUPLICATE_SKU")
		}
		seen[s.Key] = true
		keys[i] = s.Key
		ord[i] = s.Ordered
		minV[i] = s.Ordered + s.MinExtraPcs
		maxV[i] = s.Ordered + s.MaxExtraPcs
		ordered += s.Ordered
	}
	return solveTargetsBounds(keys, ord, minV, maxV, ordered+in.POMinExtraPcs, ordered+in.POMaxExtraPcs, in.Markers, in.MaxCuts, in.MaxStates)
}

// ValidateFrozenTargets checks the proposed frozen quantities against authoritative
// buyer order quantities and both per-SKU and PO-wide extra bands.
func ValidateFrozenTargets(skus []SKU, targets map[string]int64, minPOBP, maxPOBP int64) error {
	if len(skus) == 0 || len(skus) != len(targets) || minPOBP < 0 || maxPOBP > 10000 || minPOBP > maxPOBP {
		return errors.New("TARGET_MATRIX_INVALID")
	}
	ordered, total := int64(0), int64(0)
	for _, sku := range skus {
		if sku.Key == "" || sku.Ordered <= 0 || sku.Ordered > 10000000 || sku.MinExtraBP < 0 || sku.MaxExtraBP > 10000 || sku.MinExtraBP > sku.MaxExtraBP {
			return errors.New("TARGET_BAND_INVALID")
		}
		t, ok := targets[sku.Key]
		if !ok || t < sku.Ordered+ceilBP(sku.Ordered, sku.MinExtraBP) || t > sku.Ordered+ceilBP(sku.Ordered, sku.MaxExtraBP) {
			return errors.New("TARGET_OUTSIDE_SKU_BAND")
		}
		ordered += sku.Ordered
		total += t
	}
	if total < ordered+ceilBP(ordered, minPOBP) || total > ordered+ceilBP(ordered, maxPOBP) {
		return errors.New("TARGET_OUTSIDE_PO_BAND")
	}
	return nil
}

// Remaining never goes negative; actual plies, not planned plies, must drive confirmation.
func Remaining(targets, confirmed map[string]int64) (map[string]int64, error) {
	result := make(map[string]int64, len(targets))
	for k, n := range confirmed {
		if _, ok := targets[k]; !ok || n < 0 {
			return nil, errors.New("UNKNOWN_OR_NEGATIVE_CONFIRMED_SKU")
		}
	}
	for k, t := range targets {
		if t < 0 || confirmed[k] > t {
			return nil, errors.New("OVER_CUT_FROZEN_TARGET")
		}
		result[k] = t - confirmed[k]
	}
	return result, nil
}

type SKUPieceBand struct {
	Key         string `json:"key"`
	Ordered     int64  `json:"ordered"`
	MinExtraPcs int64  `json:"min_extra_pcs"`
	MaxExtraPcs int64  `json:"max_extra_pcs"`
}

// ValidateFrozenTargetsPcs enforces SOP-2 §4.1 integer-piece bands per SKU and PO total.
func ValidateFrozenTargetsPcs(skus []SKUPieceBand, targets map[string]int64, poMinExtraPcs, poMaxExtraPcs int64) error {
	if len(skus) == 0 || len(skus) != len(targets) || poMinExtraPcs < 0 || poMaxExtraPcs < poMinExtraPcs {
		return errors.New("TARGET_MATRIX_INVALID")
	}
	var ordered, total int64
	for _, s := range skus {
		if s.Key == "" || s.Ordered <= 0 || s.MinExtraPcs < 0 || s.MaxExtraPcs < s.MinExtraPcs {
			return errors.New("TARGET_BAND_INVALID")
		}
		t, ok := targets[s.Key]
		if !ok || t < s.Ordered+s.MinExtraPcs || t > s.Ordered+s.MaxExtraPcs {
			return errors.New("TARGET_OUTSIDE_SKU_PIECE_BAND")
		}
		ordered += s.Ordered
		total += t
	}
	if total < ordered+poMinExtraPcs || total > ordered+poMaxExtraPcs {
		return errors.New("TARGET_OUTSIDE_PO_PIECE_BAND")
	}
	return nil
}

// SplitPliesSOP2 implements SOP-2 §7.1: split plies into bundles within [minBundle, maxBundle],
// merging and equally splitting the last two bundles if the remainder falls below minBundle.
func SplitPliesSOP2(plies, minBundle, maxBundle int) ([]int, error) {
	if plies <= 0 || minBundle <= 0 || maxBundle < minBundle {
		return nil, errors.New("BUNDLE_SIZE_BOUNDS_INVALID")
	}
	if plies < minBundle {
		return nil, errors.New("PLIES_BELOW_MIN_BUNDLE_SIZE")
	}
	if plies <= maxBundle {
		return []int{plies}, nil
	}
	full := plies / maxBundle
	rem := plies % maxBundle
	out := make([]int, 0, full+1)
	for i := 0; i < full; i++ {
		out = append(out, maxBundle)
	}
	if rem == 0 {
		return out, nil
	}
	if rem >= minBundle {
		return append(out, rem), nil
	}
	// Last bundle is < minBundle: merge with preceding bundle and split equally (§7.1).
	combined := out[len(out)-1] + rem
	left := (combined + 1) / 2
	right := combined / 2
	if left > maxBundle || right < minBundle {
		return nil, errors.New("BUNDLE_TAIL_SPLIT_OUT_OF_BOUNDS")
	}
	out[len(out)-1] = left
	out = append(out, right)
	return out, nil
}

type PlannedCutInput struct {
	ColourCode      string   `json:"colour_code"`
	CutSeq          int      `json:"cut_seq"`
	Plies           int      `json:"plies"`
	BundleMinPcs    int      `json:"bundle_min_pcs"`
	BundleMaxPcs    int      `json:"bundle_max_pcs"`
	OrderedSizesL2R []string `json:"ordered_sizes_l2r"` // position 1 (smallest) -> position N (largest)
}

type AllocatedBundle struct {
	CutSeq         int    `json:"cut_seq"`
	ColourCode     string `json:"colour_code"`
	MarkerPosition int    `json:"marker_position"`
	SizeCode       string `json:"size_code"`
	BundleNo       int    `json:"bundle_no"`
	PlyStart       int    `json:"ply_start"`
	PlyEnd         int    `json:"ply_end"`
	GarmentStart   int64  `json:"garment_start"`
	GarmentEnd     int64  `json:"garment_end"`
	Quantity       int    `json:"quantity"`
}

func allocateCutBlock(cuts []PlannedCutInput, startBundle int, startGarment int64) ([]AllocatedBundle, int, int64, error) {
	nextBundle := startBundle
	nextGarment := startGarment
	var out []AllocatedBundle

	for _, c := range cuts {
		chunks, err := SplitPliesSOP2(c.Plies, c.BundleMinPcs, c.BundleMaxPcs)
		if err != nil {
			return nil, 0, 0, fmt.Errorf("cut %d: %w", c.CutSeq, err)
		}
		for posIdx, sz := range c.OrderedSizesL2R {
			plyCursor := 1
			for _, qty := range chunks {
				gStart := nextGarment
				gEnd := nextGarment + int64(qty) - 1
				out = append(out, AllocatedBundle{
					CutSeq:         c.CutSeq,
					ColourCode:     c.ColourCode,
					MarkerPosition: posIdx + 1,
					SizeCode:       sz,
					BundleNo:       nextBundle,
					PlyStart:       plyCursor,
					PlyEnd:         plyCursor + qty - 1,
					GarmentStart:   gStart,
					GarmentEnd:     gEnd,
					Quantity:       qty,
				})
				nextBundle++
				nextGarment = gEnd + 1
				plyCursor += qty
			}
		}
	}
	return out, nextBundle, nextGarment, nil
}

// AllocatePOBundlesAndNumbers allocates continuous garment numbers (1..N) and bundle numbers (1..M)
// across all cuts and colours of a PO upon freeze (§4.3, §7.1, §7.2).
func AllocatePOBundlesAndNumbers(cuts []PlannedCutInput) ([]AllocatedBundle, error) {
	if len(cuts) == 0 {
		return nil, errors.New("NO_CUTS_TO_ALLOCATE")
	}
	out, _, _, err := allocateCutBlock(cuts, 1, 1)
	return out, err
}

// RecalculateColourBlockOnActualPlies implements SOP-2 §5.3:
// When actual plies laid on `actualCutSeq` differ from planned plies, the remaining
// cuts of that colour are adjusted so the colour's frozen target balance reaches 0,
// and garment/bundle numbers from `actualCutSeq` onward shift strictly inside that
// colour's reserved block—never moving other colours' frozen numbers.
func RecalculateColourBlockOnActualPlies(
	colourCuts []PlannedCutInput,
	colourStartBundle int,
	colourStartGarment int64,
	actualCutSeq int,
	actualPlies int,
	frozenTargetBySize map[string]int64,
	approvedMarkers []Marker,
) ([]PlannedCutInput, []AllocatedBundle, error) {
	if len(colourCuts) == 0 || actualPlies < 1 || actualPlies > 210 {
		return nil, nil, errors.New("RECALC_INPUT_INVALID")
	}
	colour := colourCuts[0].ColourCode
	var updated []PlannedCutInput
	cutSoFar := map[string]int64{}
	found := false

	for _, c := range colourCuts {
		if c.ColourCode != colour {
			return nil, nil, errors.New("RECALC_REQUIRES_SINGLE_COLOUR_BLOCK")
		}
		if c.CutSeq < actualCutSeq {
			updated = append(updated, c)
			for _, sz := range c.OrderedSizesL2R {
				cutSoFar[sz] += int64(c.Plies)
			}
		} else if c.CutSeq == actualCutSeq {
			found = true
			cp := c
			cp.Plies = actualPlies
			updated = append(updated, cp)
			for _, sz := range cp.OrderedSizesL2R {
				cutSoFar[sz] += int64(actualPlies)
			}
		}
	}
	if !found {
		return nil, nil, errors.New("RECALC_CUT_SEQ_NOT_FOUND")
	}

	var remBands []SKUPieceBand
	var remTotal int64
	sizes := make([]string, 0, len(frozenTargetBySize))
	for sz := range frozenTargetBySize {
		sizes = append(sizes, sz)
	}
	sort.Strings(sizes)

	for _, sz := range sizes {
		target := frozenTargetBySize[sz]
		done := cutSoFar[sz]
		if done > target {
			return nil, nil, fmt.Errorf("RECALC_OVER_CUT_TARGET:%s:%d>%d", sz, done, target)
		}
		rem := target - done
		remTotal += rem
		if rem > 0 {
			remBands = append(remBands, SKUPieceBand{
				Key:         colour + "|" + sz,
				Ordered:     rem,
				MinExtraPcs: 0,
				MaxExtraPcs: 0,
			})
		}
	}

	if remTotal > 0 {
		solved, err := SolveTargetsPcs(TargetPieceRequest{
			SKUs:          remBands,
			Markers:       approvedMarkers,
			POMinExtraPcs: 0,
			POMaxExtraPcs: 0,
			MaxCuts:       24,
			MaxStates:     80000,
		})
		if err != nil {
			return nil, nil, err
		}
		if !solved.Feasible {
			return nil, nil, errors.New("RECALC_REMAINING_BALANCE_UNREACHABLE_WITH_MARKERS")
		}
		markerByID := map[string]Marker{}
		for _, m := range approvedMarkers {
			markerByID[m.ID] = m
		}
		template := updated[len(updated)-1]
		nextSeq := actualCutSeq + 1
		for _, step := range solved.Steps {
			m := markerByID[step.MarkerID]
			var l2r []string
			rKeys := make([]string, 0, len(m.Ratios))
			for k := range m.Ratios {
				rKeys = append(rKeys, k)
			}
			sort.Slice(rKeys, func(i, j int) bool {
				szI := strings.TrimPrefix(rKeys[i], colour+"|")
				szJ := strings.TrimPrefix(rKeys[j], colour+"|")
				ri, rj := sizeRankSOP2(szI), sizeRankSOP2(szJ)
				if ri != rj {
					return ri < rj
				}
				return szI < szJ
			})
			for _, k := range rKeys {
				sz := strings.TrimPrefix(k, colour+"|")
				for r := int64(0); r < m.Ratios[k]; r++ {
					l2r = append(l2r, sz)
				}
			}
			updated = append(updated, PlannedCutInput{
				ColourCode:      colour,
				CutSeq:          nextSeq,
				Plies:           int(step.Plies),
				BundleMinPcs:    template.BundleMinPcs,
				BundleMaxPcs:    template.BundleMaxPcs,
				OrderedSizesL2R: l2r,
			})
			nextSeq++
		}
	}

	allocs, _, _, err := allocateCutBlock(updated, colourStartBundle, colourStartGarment)
	if err != nil {
		return nil, nil, err
	}
	return updated, allocs, nil
}

// sizeRankSOP2 orders garment sizes smallest-left to largest-right (§4.2 & §7.2).
func sizeRankSOP2(sz string) int {
	u := strings.ToUpper(strings.TrimSpace(sz))
	switch u {
	case "XXXS", "3XS":
		return 1
	case "XXS", "2XS":
		return 2
	case "XS":
		return 3
	case "S":
		return 4
	case "M":
		return 5
	case "L":
		return 6
	case "XL":
		return 7
	case "XXL", "2XL":
		return 8
	case "XXXL", "3XL":
		return 9
	case "4XL":
		return 10
	case "5XL":
		return 11
	}
	// Numeric sizes (e.g. 28, 30, 32, 8, 10, 12)
	val := 0
	digits := 0
	for i := 0; i < len(u); i++ {
		if u[i] >= '0' && u[i] <= '9' {
			val = val*10 + int(u[i]-'0')
			digits++
		}
	}
	if digits > 0 {
		return 100 + val
	}
	return 10000
}
