// Author: Sunil Jain, 2026-11-11 — SOP-2 inspection, roll-pool, remnant and conservation decisions.
package sop2

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

type Defect struct {
	Type   string `json:"type"`
	AtMM   int64  `json:"at_mm"`
	SizeMM int64  `json:"size_mm"`
	Points int64  `json:"points"`
}

type Roll struct {
	ID           string    `json:"id"`
	PlantID      string    `json:"plant_id"`
	FabricSKU    string    `json:"fabric_sku"`
	Shade        string    `json:"shade"`
	LengthMM     int64     `json:"length_mm"`
	WidthMM      int64     `json:"width_mm"`
	Inspected    bool      `json:"inspected"`
	Accepted     bool      `json:"accepted"`
	Relaxed      bool      `json:"relaxed"`
	RelaxReadyAt time.Time `json:"relax_ready_at,omitempty"`
	Opened       bool      `json:"opened,omitempty"`
	NonShell     bool      `json:"non_shell,omitempty"`    // Lining/interlining/pocketing exempt from mandatory 100% block (§3)
	ZeroDefects  bool      `json:"zero_defects,omitempty"` // §6.1: Roll with 0 defects at inspection may end with 0 end bit
}

type Inspection struct {
	RollID          string   `json:"roll_id"`
	TicketLengthMM  int64    `json:"ticket_length_mm"`
	ActualLengthMM  int64    `json:"actual_length_mm"`
	WidthSamplesMM  []int64  `json:"width_samples_mm"`
	Shade           string   `json:"shade"`
	Defects         []Defect `json:"defects"`
	RelaxationHours int64    `json:"relaxation_hours"`
	RelaxationDone  bool     `json:"relaxation_done"`
}

type InspectionPolicy struct {
	MinUsableWidthMM   int64 `json:"min_usable_width_mm"`
	MaxDefectPoints    int64 `json:"max_defect_points"`
	MaxLengthLossBP    int64 `json:"max_length_loss_bp"`
	RequiredSamples    int   `json:"required_width_samples"`
	RequiredRelaxHours int64 `json:"required_relax_hours"`
}

type InspectionDecision struct {
	Accepted      bool     `json:"accepted"`
	Status        string   `json:"status"`
	UsableWidthMM int64    `json:"usable_width_mm"`
	DefectPoints  int64    `json:"defect_points"`
	Reasons       []string `json:"reasons"`
}

const (
	mmPerYard = 914.4
	mmPerInch = 25.4
)

// ScoreDefectPoints computes ASTM D5430 4-point penalty for a single flaw (§3.1).
func ScoreDefectPoints(d Defect) (int64, error) {
	if d.Type == "" || d.AtMM < 0 || d.SizeMM < 0 {
		return 0, errors.New("DEFECT_MAP_INVALID")
	}
	if strings.EqualFold(strings.TrimSpace(d.Type), "HOLE") {
		return 4, nil
	}
	inches := float64(d.SizeMM) / mmPerInch
	switch {
	case inches <= 3.0:
		return 1, nil
	case inches <= 6.0:
		return 2, nil
	case inches <= 9.0:
		return 3, nil
	default:
		return 4, nil
	}
}

// ComputePointsPer100SqYd implements SOP-2 §3.1:
// points_per_100_sq_yd = (total_points * 3600) / (actual_length_yd * actual_width_in)
func ComputePointsPer100SqYd(totalPoints, actualLengthMM, usableWidthMM int64) float64 {
	if actualLengthMM <= 0 || usableWidthMM <= 0 {
		return 0
	}
	lengthYd := float64(actualLengthMM) / mmPerYard
	widthIn := float64(usableWidthMM) / mmPerInch
	return (float64(totalPoints) * 3600.0) / (lengthYd * widthIn)
}

// InspectRoll evaluates policy-supplied raw defect points (legacy contract).
func InspectRoll(in Inspection, policy InspectionPolicy) (InspectionDecision, error) {
	out := InspectionDecision{Status: "HOLD", Reasons: []string{}}
	if in.RollID == "" || in.TicketLengthMM <= 0 || in.ActualLengthMM <= 0 || in.Shade == "" ||
		policy.MinUsableWidthMM <= 0 || policy.MaxDefectPoints < 0 || policy.MaxLengthLossBP < 0 ||
		policy.MaxLengthLossBP > 10000 || policy.RequiredSamples < 2 || policy.RequiredRelaxHours < 0 {
		return out, errors.New("FABRIC_INSPECTION_POLICY_OR_MEASUREMENT_INVALID")
	}
	if len(in.WidthSamplesMM) < policy.RequiredSamples {
		out.Reasons = append(out.Reasons, "WIDTH_SAMPLES_INCOMPLETE")
	}
	for i, w := range in.WidthSamplesMM {
		if w <= 0 {
			return out, fmt.Errorf("WIDTH_SAMPLE_%d_INVALID", i)
		}
		if out.UsableWidthMM == 0 || w < out.UsableWidthMM {
			out.UsableWidthMM = w
		}
	}
	if out.UsableWidthMM < policy.MinUsableWidthMM {
		out.Reasons = append(out.Reasons, "USABLE_WIDTH_BELOW_MINIMUM")
	}
	if in.TicketLengthMM > in.ActualLengthMM &&
		(in.TicketLengthMM-in.ActualLengthMM)*10000 > in.TicketLengthMM*policy.MaxLengthLossBP {
		out.Reasons = append(out.Reasons, "LENGTH_VARIANCE_OUTSIDE_POLICY")
	}
	for _, d := range in.Defects {
		if d.Type == "" || d.AtMM < 0 || d.AtMM > in.ActualLengthMM || d.SizeMM < 0 || d.Points < 0 {
			return out, errors.New("DEFECT_MAP_INVALID")
		}
		out.DefectPoints += d.Points
	}
	if out.DefectPoints > policy.MaxDefectPoints {
		out.Reasons = append(out.Reasons, "DEFECT_POINTS_EXCEED_POLICY")
	}
	if policy.RequiredRelaxHours > 0 && (!in.RelaxationDone || in.RelaxationHours < policy.RequiredRelaxHours) {
		out.Reasons = append(out.Reasons, "RELAXATION_NOT_VERIFIED")
	}
	if len(out.Reasons) == 0 {
		out.Status = "PASS"
		out.Accepted = true
	}
	return out, nil
}

// InspectRoll4Point evaluates a roll under ASTM D5430 area normalization and the 40-point limit (§3.1).
func InspectRoll4Point(in Inspection, policy InspectionPolicy) (InspectionDecision, error) {
	out := InspectionDecision{Status: "REJECTED", Reasons: []string{}}
	if in.RollID == "" || in.TicketLengthMM <= 0 || in.ActualLengthMM <= 0 || in.Shade == "" ||
		policy.MinUsableWidthMM <= 0 || policy.MaxLengthLossBP < 0 || policy.MaxLengthLossBP > 10000 ||
		policy.RequiredSamples < 2 || policy.RequiredRelaxHours < 0 {
		return out, errors.New("FABRIC_INSPECTION_POLICY_OR_MEASUREMENT_INVALID")
	}
	maxPtsPer100 := float64(policy.MaxDefectPoints)
	if maxPtsPer100 <= 0 {
		maxPtsPer100 = 40.0
	}
	if len(in.WidthSamplesMM) < policy.RequiredSamples {
		out.Reasons = append(out.Reasons, "WIDTH_SAMPLES_INCOMPLETE")
	}
	for i, w := range in.WidthSamplesMM {
		if w <= 0 {
			return out, fmt.Errorf("WIDTH_SAMPLE_%d_INVALID", i)
		}
		if out.UsableWidthMM == 0 || w < out.UsableWidthMM {
			out.UsableWidthMM = w
		}
	}
	if out.UsableWidthMM < policy.MinUsableWidthMM {
		out.Reasons = append(out.Reasons, "USABLE_WIDTH_BELOW_MINIMUM")
	}
	if in.TicketLengthMM > in.ActualLengthMM &&
		(in.TicketLengthMM-in.ActualLengthMM)*10000 > in.TicketLengthMM*policy.MaxLengthLossBP {
		out.Reasons = append(out.Reasons, "LENGTH_VARIANCE_OUTSIDE_POLICY")
	}
	for _, d := range in.Defects {
		if d.AtMM > in.ActualLengthMM {
			return out, errors.New("DEFECT_MAP_INVALID")
		}
		pts, err := ScoreDefectPoints(d)
		if err != nil {
			return out, err
		}
		out.DefectPoints += pts
	}
	score100 := ComputePointsPer100SqYd(out.DefectPoints, in.ActualLengthMM, out.UsableWidthMM)
	if score100 > maxPtsPer100 {
		out.Reasons = append(out.Reasons, fmt.Sprintf("DEFECT_SCORE_EXCEEDS_LIMIT:%.2f>%.2f", score100, maxPtsPer100))
	}
	if policy.RequiredRelaxHours > 0 && (!in.RelaxationDone || in.RelaxationHours < policy.RequiredRelaxHours) {
		out.Reasons = append(out.Reasons, "RELAXATION_NOT_VERIFIED")
	}
	if len(out.Reasons) == 0 {
		out.Status = "ACCEPTED"
		out.Accepted = true
	}
	return out, nil
}

type LayDemand struct {
	ID        string `json:"id"`
	PlantID   string `json:"plant_id"`
	FabricSKU string `json:"fabric_sku"`
	Shade     string `json:"shade"`
	MarkerMM  int64  `json:"marker_mm"`
	WidthMM   int64  `json:"width_mm"`
	Plies     int64  `json:"plies"`
}

type RollAllocationRequest struct {
	Rolls       []Roll      `json:"rolls"`
	Lays        []LayDemand `json:"lays"`
	ReserveMM   int64       `json:"reserve_mm"`
	MaxStates   int         `json:"max_states"`
	IgnoreShade bool        `json:"ignore_shade,omitempty"` // §3.2 PO checkbox: false => group strictly by shade
	AsOf        time.Time   `json:"as_of,omitempty"`        // §3.4 relaxation completion check
}

type RollAssignment struct {
	RollID     string `json:"roll_id"`
	LayID      string `json:"lay_id"`
	Plies      int64  `json:"plies"`
	FabricMM   int64  `json:"fabric_mm"`
	ReservedMM int64  `json:"reserved_mm"`
	EndBitMM   int64  `json:"end_bit_mm"`
}

type RollAllocationResult struct {
	Feasible         bool             `json:"feasible"`
	OptimalityProven bool             `json:"optimality_proven"`
	SearchTruncated  bool             `json:"search_truncated"`
	MaterialVerified bool             `json:"material_verified"`
	Assignments      []RollAssignment `json:"assignments"`
	UnfilledPlies    map[string]int64 `json:"unfilled_plies"`
	EndBitMM         int64            `json:"end_bit_mm"`
	OpenedRollsUsed  int              `json:"opened_rolls_used"`
	Reason           string           `json:"reason,omitempty"`
}

func AllocateRolls(in RollAllocationRequest) (RollAllocationResult, error) {
	out := RollAllocationResult{Assignments: []RollAssignment{}, UnfilledPlies: map[string]int64{}, MaterialVerified: false}
	if len(in.Rolls) == 0 || len(in.Lays) == 0 || len(in.Rolls) > 24 || len(in.Lays) > 12 || in.ReserveMM < 0 {
		return out, errors.New("ROLL_PLAN_INPUT_INVALID")
	}
	if in.MaxStates == 0 {
		in.MaxStates = 70000
	}
	if in.MaxStates < 1 || in.MaxStates > 200000 {
		return out, errors.New("ROLL_SEARCH_LIMIT_INVALID")
	}
	now := in.AsOf
	if now.IsZero() {
		now = time.Now().UTC()
	}
	sort.Slice(in.Rolls, func(i, j int) bool { return in.Rolls[i].ID < in.Rolls[j].ID })
	sort.Slice(in.Lays, func(i, j int) bool { return in.Lays[i].ID < in.Lays[j].ID })
	seen := map[string]bool{}
	remaining := make([]int64, len(in.Lays))
	for i, l := range in.Lays {
		if l.ID == "" || seen["lay:"+l.ID] || l.PlantID == "" || l.Shade == "" || l.FabricSKU == "" || l.MarkerMM < 1 || l.WidthMM < 1 || l.Plies < 1 || l.Plies > 210 {
			return out, errors.New("LAY_DEMAND_INVALID")
		}
		seen["lay:"+l.ID] = true
		remaining[i] = l.Plies
	}
	rollOpened := map[string]bool{}
	for _, r := range in.Rolls {
		if r.ID == "" || seen["roll:"+r.ID] || r.LengthMM < 0 || r.WidthMM < 0 {
			return out, errors.New("ROLL_DATA_INVALID")
		}
		seen["roll:"+r.ID] = true
		rollOpened[r.ID] = r.Opened
	}
	bestWaste := int64(-1)
	bestRolls := int(^uint(0) >> 1)
	bestOpened := -1
	var best []RollAssignment
	explored := 0
	var walk func(int, int64, int, []RollAssignment)
	walk = func(i int, waste int64, openedUsed int, assign []RollAssignment) {
		if out.SearchTruncated {
			return
		}
		explored++
		if explored > in.MaxStates {
			out.SearchTruncated = true
			return
		}
		filled := true
		for _, n := range remaining {
			if n != 0 {
				filled = false
				break
			}
		}
		if filled {
			better := bestWaste < 0 || waste < bestWaste ||
				(waste == bestWaste && len(assign) < bestRolls) ||
				(waste == bestWaste && len(assign) == bestRolls && openedUsed > bestOpened)
			if better {
				bestWaste = waste
				bestRolls = len(assign)
				bestOpened = openedUsed
				best = append([]RollAssignment(nil), assign...)
			}
			return
		}
		if i >= len(in.Rolls) || (bestWaste >= 0 && waste > bestWaste) {
			return
		}
		walk(i+1, waste, openedUsed, assign)
		roll := in.Rolls[i]
		// §3: Shell fabric requires mandatory inspection + acceptance; non-shell fabrics are not blocked.
		if !roll.NonShell && (!roll.Inspected || !roll.Accepted) {
			return
		}
		// §3.4: Block rolls still in relaxation hold.
		if !roll.Relaxed && (roll.RelaxReadyAt.IsZero() || now.Before(roll.RelaxReadyAt)) {
			return
		}
		effReserve := in.ReserveMM
		if roll.ZeroDefects {
			effReserve = 0
		}
		if roll.LengthMM < effReserve || (effReserve > 0 && roll.LengthMM <= effReserve) {
			return
		}
		addOpen := 0
		if roll.Opened {
			addOpen = 1
		}
		for j, lay := range in.Lays {
			shadeOK := in.IgnoreShade || lay.Shade == roll.Shade
			if remaining[j] == 0 || lay.PlantID != roll.PlantID || lay.FabricSKU != roll.FabricSKU || !shadeOK || roll.WidthMM < lay.WidthMM {
				continue
			}
			maxPlies := (roll.LengthMM - effReserve) / lay.MarkerMM
			if maxPlies > remaining[j] {
				maxPlies = remaining[j]
			}
			for p := maxPlies; p >= 1; p-- {
				rem := roll.LengthMM - effReserve - p*lay.MarkerMM
				remaining[j] -= p
				entry := RollAssignment{RollID: roll.ID, LayID: lay.ID, Plies: p, FabricMM: p * lay.MarkerMM, ReservedMM: effReserve, EndBitMM: rem}
				walk(i+1, waste+rem, openedUsed+addOpen, append(assign, entry))
				remaining[j] += p
				if out.SearchTruncated {
					return
				}
			}
		}
	}
	walk(0, 0, 0, nil)
	if bestWaste < 0 {
		out.Reason = "INSUFFICIENT_COMPATIBLE_ROLL_CAPACITY_OR_SEARCH_LIMIT"
		for i, l := range in.Lays {
			out.UnfilledPlies[l.ID] = remaining[i]
		}
		return out, nil
	}
	out.Feasible = true
	out.Assignments = best
	out.EndBitMM = bestWaste
	out.OpenedRollsUsed = bestOpened
	out.OptimalityProven = !out.SearchTruncated
	for _, l := range in.Lays {
		out.UnfilledPlies[l.ID] = 0
	}
	if out.SearchTruncated {
		out.Reason = "FEASIBLE_ALLOCATION_NOT_PROVEN_OPTIMAL"
	}
	return out, nil
}

// FabricBalance models SOP-2 §9.2 5-bucket conservation:
// IssuedMM == PliesMM + ReserveUsedMM (Recuts) + ShortLaysMM + ReserveReturnedMM + EndBitsMM + DefectCutoutsMM.
type FabricBalance struct {
	IssuedMM          int64 `json:"issued_mm"`
	PliesMM           int64 `json:"plies_mm"`
	ReserveUsedMM     int64 `json:"reserve_used_mm"`
	ShortLaysMM       int64 `json:"short_lays_mm"`
	ReserveReturnedMM int64 `json:"reserve_returned_mm"`
	EndBitsMM         int64 `json:"end_bits_mm"`
	DefectCutoutsMM   int64 `json:"defect_cutouts_mm"`
}

type FabricReconciliation struct {
	DifferenceMM int64  `json:"difference_mm"`
	Balanced     bool   `json:"balanced"`
	Status       string `json:"status"`
}

func ReconcileFabric(v FabricBalance) (FabricReconciliation, error) {
	if v.IssuedMM < 0 || v.PliesMM < 0 || v.ReserveUsedMM < 0 || v.ShortLaysMM < 0 || v.ReserveReturnedMM < 0 || v.EndBitsMM < 0 || v.DefectCutoutsMM < 0 {
		return FabricReconciliation{}, errors.New("NEGATIVE_FABRIC_LEDGER_FIELD")
	}
	components := v.PliesMM + v.ReserveUsedMM + v.ShortLaysMM + v.ReserveReturnedMM + v.EndBitsMM + v.DefectCutoutsMM
	delta := v.IssuedMM - components
	status := "RECONCILIATION_HOLD"
	if delta == 0 {
		status = "BALANCED"
	}
	return FabricReconciliation{DifferenceMM: delta, Balanced: delta == 0, Status: status}, nil
}

type RecutRequest struct {
	OriginalRollID             string `json:"original_roll_id"`
	ReserveRollID              string `json:"reserve_roll_id"`
	OriginalPanelNumber        string `json:"original_panel_number"`
	RecutPanelNumber           string `json:"recut_panel_number"`
	OriginalShade              string `json:"original_shade"`
	ReserveShade               string `json:"reserve_shade"`
	ReserveAvailableMM         int64  `json:"reserve_available_mm"`
	NeededMM                   int64  `json:"needed_mm"`
	ZeroDefectEyeMatchApproved bool   `json:"zero_defect_eye_match_approved,omitempty"`
}

func ValidateRecut(v RecutRequest) error {
	if v.OriginalRollID == "" || (!v.ZeroDefectEyeMatchApproved && v.OriginalRollID != v.ReserveRollID) {
		return errors.New("RECUT_REQUIRES_ORIGINAL_ROLL_RESERVE")
	}
	if v.OriginalPanelNumber == "" || v.OriginalPanelNumber != v.RecutPanelNumber {
		return errors.New("RECUT_MUST_RETAIN_PANEL_NUMBER")
	}
	if v.OriginalShade == "" || v.OriginalShade != v.ReserveShade {
		return errors.New("RECUT_SHADE_MISMATCH")
	}
	if v.NeededMM <= 0 || v.ReserveAvailableMM < v.NeededMM {
		return errors.New("RECUT_RESERVE_INSUFFICIENT")
	}
	return nil
}
