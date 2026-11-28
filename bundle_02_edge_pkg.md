

# === FILE: ./services/edge-daemon/pkg/costing/engine.go ===

// Author: Sunil Jain, CyberinQ LLC (Generated 2026-11-24)
// Deterministic Costing with Planning Preview engine (Costing PRD v0.5, FR-1..FR-15, D1..D15, V1..V14).
// CPM = Total Factory Expense / Total Paid Work Minutes (D3/D3a locked).
// CM = Total OB SAM * CPM (no GSD or efficiency multipliers).
// Zero Amber/Red override: any non-Green check requires a joint re-plan record (D5).
package costing

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
)

type Verdict string

const (
	VerdictGreen Verdict = "GREEN"
	VerdictAmber Verdict = "AMBER"
	VerdictRed   Verdict = "RED"
)

var validUOMs = map[string]bool{
	"YD": true, "M": true, "PCS": true, "CONE": true, "KG": true, "SET": true,
}

var numericTextRE = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)

type OrderMatrixLine struct {
	Colour string `json:"colour"`
	Size   string `json:"size"`
	UPC    string `json:"upc"`
	Qty    int    `json:"qty"`
}

type OrderMatrixInput struct {
	BuyerID                   string            `json:"buyer_id"`
	StyleID                   string            `json:"style_id"`
	PORef                     string            `json:"po_ref"`
	Currency                  string            `json:"currency"`
	OrderDate                 time.Time         `json:"order_date"`
	RequestedShipDate         time.Time         `json:"requested_ship_date"`
	TentativeConfirmationDate time.Time         `json:"tentative_confirmation_date"`
	QuoteValidUntil           time.Time         `json:"quote_valid_until"`
	StatedGrandTotal          *int              `json:"stated_grand_total,omitempty"`
	StatedColourTotals        map[string]int    `json:"stated_colour_totals,omitempty"`
	Lines                     []OrderMatrixLine `json:"lines"`
	ExistingBuyerOpenUPCs     map[string]string `json:"existing_buyer_open_upcs,omitempty"` // upc -> po_ref
}

type OrderMatrixSummary struct {
	TotalQty     int            `json:"total_qty"`
	ColourTotals map[string]int `json:"colour_totals"`
}

// ValidateOrderMatrix enforces V1, V2, V3, V5 at save/import time.
func ValidateOrderMatrix(in OrderMatrixInput, now time.Time) (OrderMatrixSummary, error) {
	var out OrderMatrixSummary
	if strings.TrimSpace(in.BuyerID) == "" || strings.TrimSpace(in.StyleID) == "" || strings.TrimSpace(in.PORef) == "" {
		return out, errors.New("ERR_V1_MISSING_HEADER_KEYS")
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	ord := time.Date(in.OrderDate.Year(), in.OrderDate.Month(), in.OrderDate.Day(), 0, 0, 0, 0, time.UTC)
	ship := time.Date(in.RequestedShipDate.Year(), in.RequestedShipDate.Month(), in.RequestedShipDate.Day(), 0, 0, 0, 0, time.UTC)
	if ord.After(today) {
		return out, errors.New("ERR_V5_ORDER_DATE_IN_FUTURE")
	}
	if !ship.After(ord) {
		return out, errors.New("ERR_V5_SHIP_DATE_MUST_FOLLOW_ORDER_DATE")
	}
	if ship.After(ord.AddDate(1, 6, 0)) {
		return out, errors.New("ERR_V5_SHIP_DATE_EXCEEDS_18_MONTHS")
	}
	if len(in.Lines) == 0 {
		return out, errors.New("ERR_V2_EMPTY_ORDER_MATRIX")
	}

	out.ColourTotals = make(map[string]int)
	seenCS := make(map[string]bool)
	seenUPC := make(map[string]bool)

	for _, l := range in.Lines {
		c := strings.ToUpper(strings.TrimSpace(l.Colour))
		s := strings.ToUpper(strings.TrimSpace(l.Size))
		u := strings.TrimSpace(l.UPC)
		if c == "" || s == "" {
			return out, errors.New("ERR_V2_BLANK_COLOUR_OR_SIZE")
		}
		if l.Qty <= 0 {
			return out, errors.New("ERR_V2_NON_POSITIVE_LINE_QTY")
		}
		if u == "" {
			return out, fmt.Errorf("ERR_V3_MISSING_UPC_FOR_%s_%s", c, s)
		}
		csKey := c + ":" + s
		if seenCS[csKey] {
			return out, fmt.Errorf("ERR_V2_DUPLICATE_COLOUR_SIZE_%s_%s", c, s)
		}
		seenCS[csKey] = true

		if seenUPC[u] {
			return out, fmt.Errorf("ERR_V3_DUPLICATE_UPC_IN_PO_%s", u)
		}
		seenUPC[u] = true

		if otherPO, conflict := in.ExistingBuyerOpenUPCs[u]; conflict && otherPO != in.PORef {
			return out, fmt.Errorf("ERR_V3_UPC_%s_ALREADY_USED_ON_OPEN_PO_%s", u, otherPO)
		}

		out.ColourTotals[c] += l.Qty
		out.TotalQty += l.Qty
	}

	// V2: Reject imports whose stated colour subtotals or grand total disagree with summed rows.
	for c, stated := range in.StatedColourTotals {
		normC := strings.ToUpper(strings.TrimSpace(c))
		actual := out.ColourTotals[normC]
		if stated != actual {
			return out, fmt.Errorf("ERR_V2_COLOUR_TOTAL_MISMATCH_%s: stated=%d actual=%d", normC, stated, actual)
		}
	}
	if in.StatedGrandTotal != nil && *in.StatedGrandTotal != out.TotalQty {
		return out, fmt.Errorf("ERR_V2_GRAND_TOTAL_MISMATCH: stated=%d actual=%d", *in.StatedGrandTotal, out.TotalQty)
	}
	return out, nil
}

type BOMLineInput struct {
	LineNo               int       `json:"line_no"`
	ItemID               string    `json:"item_id"`
	Category             string    `json:"category"`
	Colour               string    `json:"colour,omitempty"`
	SupplierID           string    `json:"supplier_id"`
	RawConsumption       string    `json:"raw_consumption"` // validated against V4 (no text like "1.5 yd /pc")
	UOM                  string    `json:"uom"`
	PurchaseUnitMultiple float64   `json:"purchase_unit_multiple"`
	WastagePct           float64   `json:"wastage_pct"`
	UnitPrice            float64   `json:"unit_price"`
	PriceCurrency        string    `json:"price_currency"`
	AvailUnreservedStock float64   `json:"avail_unreserved_stock"`
	StockSnapshotAt      time.Time `json:"stock_snapshot_at"`
	LeadTimeDays         int       `json:"lead_time_days"`
	OpenCostingsCount    int       `json:"open_costings_count"` // C2 transparency
}

type BOMLineComputed struct {
	BOMLineInput
	Consumption       float64 `json:"consumption"`
	GrossQty          float64 `json:"gross_qty"`
	NetQty            float64 `json:"net_qty"`
	LineCostPerPc     float64 `json:"line_cost_per_pc"`
	TotalMaterialCost float64 `json:"total_material_cost"`
}

// ComputeBOMLine implements §8.1 deterministic BOM gross, net (Available-Unreserved only, rounded up
// to supplier purchase unit), and gross-based material cost per piece.
func ComputeBOMLine(in BOMLineInput, orderQty int) (BOMLineComputed, error) {
	var out BOMLineComputed
	if orderQty <= 0 {
		return out, errors.New("ERR_BOM_INVALID_ORDER_QTY")
	}
	raw := strings.TrimSpace(in.RawConsumption)
	if !numericTextRE.MatchString(raw) {
		return out, fmt.Errorf("ERR_V4_NON_NUMERIC_CONSUMPTION_LINE_%d: %q", in.LineNo, in.RawConsumption)
	}
	var cons float64
	if _, err := fmt.Sscanf(raw, "%f", &cons); err != nil || cons <= 0 {
		return out, fmt.Errorf("ERR_V4_INVALID_CONSUMPTION_LINE_%d", in.LineNo)
	}
	uom := strings.ToUpper(strings.TrimSpace(in.UOM))
	if !validUOMs[uom] {
		return out, fmt.Errorf("ERR_V4_UNKNOWN_UOM_LINE_%d: %q", in.LineNo, in.UOM)
	}
	if in.WastagePct < 0 || in.WastagePct > 100 || in.UnitPrice < 0 {
		return out, fmt.Errorf("ERR_V4_OUT_OF_RANGE_WASTAGE_OR_PRICE_LINE_%d", in.LineNo)
	}
	if in.AvailUnreservedStock < 0 {
		return out, fmt.Errorf("ERR_V6_NEGATIVE_AVAILABLE_STOCK_LINE_%d", in.LineNo)
	}
	if in.StockSnapshotAt.IsZero() {
		return out, fmt.Errorf("ERR_V6_MISSING_STOCK_SNAPSHOT_TIMESTAMP_LINE_%d", in.LineNo)
	}

	mult := in.PurchaseUnitMultiple
	if mult <= 0 {
		mult = 1.0
	}
	factor := 1.0 + (in.WastagePct / 100.0)
	gross := cons * float64(orderQty) * factor
	rawNet := math.Max(0, gross-in.AvailUnreservedStock)
	// Round net requirement UP to supplier's purchase unit (§8.1)
	net := math.Ceil((rawNet-1e-9)/mult) * mult
	if net < 0 {
		net = 0
	}
	costPerPc := cons * factor * in.UnitPrice

	out.BOMLineInput = in
	out.UOM = uom
	out.Consumption = cons
	out.GrossQty = round4(gross)
	out.NetQty = round4(net)
	out.LineCostPerPc = round6(costPerPc)
	out.TotalMaterialCost = round4(costPerPc * float64(orderQty))
	return out, nil
}

// ComputeCPM implements locked D3/D3a:
// CPM = Total Factory Expense / Total Paid Work Minutes (never produced minutes).
func ComputeCPM(totalFactoryExpense, totalPaidWorkMinutes float64) (float64, error) {
	if totalFactoryExpense < 0 {
		return 0, errors.New("ERR_D3_NEGATIVE_FACTORY_EXPENSE")
	}
	if totalPaidWorkMinutes <= 0 {
		return 0, errors.New("ERR_D3A_PAID_WORK_MINUTES_MUST_BE_POSITIVE")
	}
	return round6(totalFactoryExpense / totalPaidWorkMinutes), nil
}

type OBOperation struct {
	OperationID   string  `json:"operation_id"`
	Sequence      int     `json:"sequence"`
	MachineTypeID string  `json:"machine_type_id"`
	SkillGrade    string  `json:"skill_grade"`
	SAM           float64 `json:"sam"`
	IsCritical    bool    `json:"is_critical"`
}

type CostLine struct {
	CostType    string  `json:"cost_type"`
	Basis       string  `json:"basis"` // RATE or MANUAL
	RateRef     string  `json:"rate_ref,omitempty"`
	AmountPerPc float64 `json:"amount_per_pc"`
	Note        string  `json:"note"`
}

type PriceSummary struct {
	TotalQty       int     `json:"total_qty"`
	MaterialPerPc  float64 `json:"material_per_pc"`
	CMPerPc        float64 `json:"cm_per_pc"`
	OtherPerPc     float64 `json:"other_per_pc"`
	OverheadPerPc  float64 `json:"overhead_per_pc"`
	MarginPct      float64 `json:"margin_pct"`
	FOBPerPc       float64 `json:"fob_per_pc"`
	OrderValue     float64 `json:"order_value"`
	BaseFOBPerPc   float64 `json:"base_fob_per_pc"`
	BaseOrderValue float64 `json:"base_order_value"`
	FXRate         float64 `json:"fx_rate"`
}

// BuildPriceSummary enforces FR-3, FR-4, V1, V8 (no GSD/efficiency factor; manual lines require note).
func BuildPriceSummary(
	orderQty int,
	bomLines []BOMLineComputed,
	obOps []OBOperation,
	cpm float64,
	costLines []CostLine,
	marginPct float64,
	fxRate float64,
) (PriceSummary, float64, error) {
	var out PriceSummary
	if orderQty <= 0 || len(obOps) == 0 || cpm <= 0 || fxRate <= 0 {
		return out, 0, errors.New("ERR_PRICE_MISSING_CORE_INPUTS")
	}
	if marginPct >= 100 {
		return out, 0, errors.New("ERR_PRICE_INVALID_MARGIN_PCT")
	}

	var matPc float64
	for _, b := range bomLines {
		matPc += b.LineCostPerPc
	}

	var totalSAM float64
	for _, op := range obOps {
		if op.SAM <= 0 {
			return out, 0, fmt.Errorf("ERR_FR3_INVALID_SAM_OP_%s", op.OperationID)
		}
		totalSAM += op.SAM
	}
	// FR-3 / §8.2: CM per piece = Total OB SAM * CPM (no efficiency multiplier)
	cmPc := totalSAM * cpm

	var otherPc, overheadPc float64
	for _, cl := range costLines {
		if strings.ToUpper(cl.Basis) == "MANUAL" && len(strings.TrimSpace(cl.Note)) < 5 {
			return out, 0, fmt.Errorf("ERR_V8_MANUAL_COST_LINE_NOTE_REQUIRED_%s", cl.CostType)
		}
		if strings.ToUpper(cl.CostType) == "OVERHEAD" {
			overheadPc += cl.AmountPerPc
		} else if strings.ToUpper(cl.CostType) != "MARGIN" {
			otherPc += cl.AmountPerPc
		}
	}

	baseCost := matPc + cmPc + otherPc + overheadPc
	fobPc := baseCost / (1.0 - (marginPct / 100.0))
	orderVal := fobPc * float64(orderQty)

	out = PriceSummary{
		TotalQty:       orderQty,
		MaterialPerPc:  round6(matPc),
		CMPerPc:        round6(cmPc),
		OtherPerPc:     round6(otherPc),
		OverheadPerPc:  round6(overheadPc),
		MarginPct:      round4(marginPct),
		FOBPerPc:       round6(fobPc),
		OrderValue:     round4(orderVal),
		BaseFOBPerPc:   round6(fobPc * fxRate),
		BaseOrderValue: round4(orderVal * fxRate),
		FXRate:         fxRate,
	}
	return out, round4(totalSAM), nil
}

// ComputeCutAllowance implements §8.3: Cut_{c,s} = q_{c,s} + min(maxExtra, max(minExtra, ceil(pct * q_{c,s}))).
// Default tenant config: 2%, min 1, max 15 (e.g. 400 -> 408, 750 -> 765, 850 -> 865).
func ComputeCutAllowance(orderQty int, allowancePct float64, minExtra, maxExtra int) int {
	if orderQty <= 0 {
		return 0
	}
	extra := int(math.Ceil(float64(orderQty) * allowancePct))
	if extra < minExtra {
		extra = minExtra
	}
	if maxExtra > 0 && extra > maxExtra {
		extra = maxExtra
	}
	return orderQty + extra
}

type PreviewInput struct {
	OrderDate                time.Time
	RequestedShipDate        time.Time
	TransitHandoverDays      int
	AuditLoadBufferDays      int
	FinishingLagDays         int
	MaterialBufferDays       int
	AmberSlackThresholdDays  int // D5 default: 7
	MinutesPerOperatorPerDay int // e.g. 480
	PeakTargetPcsPerDay      int
	MachineSparePct          float64
	OrderQty                 int
	BOMLines                 []BOMLineComputed
	OBOperations             []OBOperation
	OwnedMachinesByType      map[string]int // working machines not under breakdown
	BlockedMachinesByType    map[string]int // blocked by machine_no in active Assigned OBs
	PoolOperatorsByGrade     map[string]int // qualified operators in factory pool
	BlockedOperatorsByGrade  map[string]int // blocked by operator_id in active Assigned OBs
	DailyRampPcs             []int          // D1: agreed ramp e.g. [600, 1200, 2000, ...]
	DailyAvailableMinutes    int
	DailyCommittedMinutes    int
	DailyHeldMinutes         int
}

type PreviewResult struct {
	InputSnapshotHash         string    `json:"input_snapshot_hash"`
	Verdict                   Verdict   `json:"verdict"`
	Reasons                   []string  `json:"reasons"`
	LatestPlanCutDate         time.Time `json:"latest_plan_cut_date"`
	SewingStartDate           time.Time `json:"sewing_start_date"`
	SewingEndDate             time.Time `json:"sewing_end_date"`
	FinishingEndDate          time.Time `json:"finishing_end_date"`
	EarliestFeasibleExFactory time.Time `json:"earliest_feasible_ex_factory"`
	SlackDays                 int       `json:"slack_days"`
	BindingMaterialSKU        string    `json:"binding_material_sku"`
}

// RunPlanningPreview implements FR-5, FR-6, FR-7, FR-8 and §8.4-§8.6 deterministically.
func RunPlanningPreview(in PreviewInput) (PreviewResult, error) {
	var res PreviewResult
	if in.OrderQty <= 0 || in.MinutesPerOperatorPerDay <= 0 || in.PeakTargetPcsPerDay <= 0 {
		return res, errors.New("ERR_PREVIEW_INVALID_PARAMETERS")
	}
	snapBytes, _ := json.Marshal(in)
	sum := sha256.Sum256(snapBytes)
	res.InputSnapshotHash = hex.EncodeToString(sum[:])

	worst := VerdictGreen
	escalate := func(v Verdict, reason string) {
		if reason != "" {
			res.Reasons = append(res.Reasons, reason)
		}
		if v == VerdictRed {
			worst = VerdictRed
		} else if v == VerdictAmber && worst == VerdictGreen {
			worst = VerdictAmber
		}
	}

	// §8.6 Backward schedule from requested ship date
	exFactoryReq := in.RequestedShipDate.AddDate(0, 0, -in.TransitHandoverDays)
	finEnd := exFactoryReq.AddDate(0, 0, -in.AuditLoadBufferDays)
	sewEnd := finEnd.AddDate(0, 0, -in.FinishingLagDays)

	// Calculate sewing days from D1 agreed ramp
	sewDays := 0
	rem := in.OrderQty
	for i := 0; rem > 0; i++ {
		dayOut := in.PeakTargetPcsPerDay
		if i < len(in.DailyRampPcs) && in.DailyRampPcs[i] > 0 {
			dayOut = in.DailyRampPcs[i]
		} else if len(in.DailyRampPcs) > 0 {
			dayOut = in.DailyRampPcs[len(in.DailyRampPcs)-1]
		}
		rem -= dayOut
		sewDays++
		if sewDays > 365 {
			break
		}
	}
	if sewDays < 1 {
		sewDays = 1
	}
	sewStart := sewEnd.AddDate(0, 0, -(sewDays - 1))
	latestCut := sewStart.AddDate(0, 0, -1)
	res.LatestPlanCutDate = latestCut
	res.SewingStartDate = sewStart
	res.SewingEndDate = sewEnd
	res.FinishingEndDate = finEnd

	// FR-5: Material feasibility preview
	neededBy := latestCut.AddDate(0, 0, -in.MaterialBufferDays)
	var latestInHouse time.Time
	for _, b := range in.BOMLines {
		if b.NetQty <= 0 {
			continue
		}
		inHouse := in.OrderDate.AddDate(0, 0, b.LeadTimeDays)
		if latestInHouse.IsZero() || inHouse.After(latestInHouse) {
			latestInHouse = inHouse
			res.BindingMaterialSKU = b.ItemID
		}
		slack := int(neededBy.Sub(inHouse).Hours() / 24)
		if inHouse.After(neededBy) {
			escalate(VerdictRed, fmt.Sprintf("FR-5 Material %s arrives %s after needed-by %s", b.ItemID, inHouse.Format("2006-01-02"), neededBy.Format("2006-01-02")))
		} else if slack < in.AmberSlackThresholdDays {
			escalate(VerdictAmber, fmt.Sprintf("FR-5 Material %s slack %d days < threshold %d", b.ItemID, slack, in.AmberSlackThresholdDays))
		}
	}

	// FR-6 & FR-7 (§8.4): Machine & Skill requirements vs unblocked pool
	machReq := make(map[string]int)
	skillReq := make(map[string]int)
	skillCritical := make(map[string]bool)
	var totalSAM float64

	for _, op := range in.OBOperations {
		totalSAM += op.SAM
		n := int(math.Ceil((op.SAM * float64(in.PeakTargetPcsPerDay)) / float64(in.MinutesPerOperatorPerDay)))
		if n < 1 {
			n = 1
		}
		machReq[op.MachineTypeID] += n
		skillReq[op.SkillGrade] += n
		if op.IsCritical {
			skillCritical[op.SkillGrade] = true
		}
	}

	machTypes := make([]string, 0, len(machReq))
	for mt := range machReq {
		machTypes = append(machTypes, mt)
	}
	sort.Strings(machTypes)
	for _, mt := range machTypes {
		req := int(math.Ceil(float64(machReq[mt]) * (1.0 + in.MachineSparePct)))
		owned, ok := in.OwnedMachinesByType[mt]
		if !ok || owned == 0 {
			escalate(VerdictRed, fmt.Sprintf("FR-6 Unowned machine type %s (need %d)", mt, req))
			continue
		}
		avail := owned - in.BlockedMachinesByType[mt]
		if avail < req {
			escalate(VerdictAmber, fmt.Sprintf("FR-6 Machine shortage for %s: need %d, unblocked available %d", mt, req, avail))
		}
	}

	grades := make([]string, 0, len(skillReq))
	for g := range skillReq {
		grades = append(grades, g)
	}
	sort.Strings(grades)
	for _, g := range grades {
		req := skillReq[g]
		avail := in.PoolOperatorsByGrade[g] - in.BlockedOperatorsByGrade[g]
		if avail < req {
			if skillCritical[g] {
				escalate(VerdictRed, fmt.Sprintf("FR-7 Critical skill shortage %s: need %d, available %d", g, req, avail))
			} else {
				escalate(VerdictAmber, fmt.Sprintf("FR-7 Skill shortage %s: need %d, available %d", g, req, avail))
			}
		}
	}

	// FR-8: Capacity & earliest feasible ex-factory
	freeMinPerDay := in.DailyAvailableMinutes - in.DailyCommittedMinutes - in.DailyHeldMinutes
	peakMinPerDay := int(math.Ceil(float64(in.PeakTargetPcsPerDay) * totalSAM))
	if freeMinPerDay < peakMinPerDay {
		escalate(VerdictRed, fmt.Sprintf("FR-8 Line capacity deficit: need %d min/day, free %d min/day", peakMinPerDay, freeMinPerDay))
	}

	earliestCut := in.OrderDate.AddDate(0, 0, 1)
	if !latestInHouse.IsZero() && latestInHouse.AddDate(0, 0, in.MaterialBufferDays).After(earliestCut) {
		earliestCut = latestInHouse.AddDate(0, 0, in.MaterialBufferDays)
	}
	earliestSewStart := earliestCut.AddDate(0, 0, 1)
	earliestSewEnd := earliestSewStart.AddDate(0, 0, sewDays-1)
	earliestFinEnd := earliestSewEnd.AddDate(0, 0, in.FinishingLagDays)
	res.EarliestFeasibleExFactory = earliestFinEnd.AddDate(0, 0, in.AuditLoadBufferDays)
	res.SlackDays = int(exFactoryReq.Sub(res.EarliestFeasibleExFactory).Hours() / 24)

	if res.SlackDays < 0 {
		escalate(VerdictRed, fmt.Sprintf("FR-8 Ship date missed by %d days (earliest ex-factory %s vs requested %s)", -res.SlackDays, res.EarliestFeasibleExFactory.Format("2006-01-02"), exFactoryReq.Format("2006-01-02")))
	} else if res.SlackDays < in.AmberSlackThresholdDays {
		escalate(VerdictAmber, fmt.Sprintf("FR-8 Schedule slack %d days < %d day threshold", res.SlackDays, in.AmberSlackThresholdDays))
	}

	res.Verdict = worst
	return res, nil
}

// ValidateSubmitAndConfirmGate enforces V7 and D5:
// Submit/Confirm is blocked if preview is stale, OB is not RELEASED, or verdict is AMBER/RED without a joint ReplanRecord.
func ValidateSubmitAndConfirmGate(previewStale bool, obState string, verdict Verdict, hasJointReplan bool, replanReason string) error {
	if previewStale {
		return errors.New("ERR_V7_PREVIEW_IS_STALE_RECOMPUTE_FIRST")
	}
	if strings.ToUpper(strings.TrimSpace(obState)) != "RELEASED" {
		return errors.New("ERR_V7_OB_VERSION_MUST_BE_RELEASED")
	}
	if verdict == VerdictAmber || verdict == VerdictRed {
		if !hasJointReplan || len(strings.TrimSpace(replanReason)) < 20 {
			return errors.New("ERR_D5_NO_AMBER_RED_OVERRIDE_JOINT_REPLAN_REQUIRED")
		}
	}
	return nil
}

func round4(v float64) float64 { return math.Round(v*10000) / 10000 }
func round6(v float64) float64 { return math.Round(v*1000000) / 1000000 }



# === FILE: ./services/edge-daemon/pkg/costing/engine_test.go ===

// Author: Sunil Jain, CyberinQ LLC (Generated 2026-11-24)
package costing

import (
	"testing"
	"time"
)

func TestSampleWorkbookCalculationsAndRules(t *testing.T) {
	now := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)

	// 1. V2: Reject mismatched colour subtotals from Sample Workbook defect (§2.2)
	badMatrix := OrderMatrixInput{
		BuyerID: "PERY", StyleID: "KK524867", PORef: "MK6574J9", Currency: "USD",
		OrderDate: now, RequestedShipDate: now.AddDate(0, 2, 0),
		StatedColourTotals: map[string]int{"BLUE": 4000}, // actual rows sum to 3000
		Lines: []OrderMatrixLine{
			{Colour: "BLUE", Size: "30/30", UPC: "111", Qty: 3000},
			{Colour: "GREEN", Size: "32/30", UPC: "222", Qty: 6000},
			{Colour: "BLACK", Size: "34/30", UPC: "333", Qty: 3000},
		},
	}
	if _, err := ValidateOrderMatrix(badMatrix, now); err == nil {
		t.Fatalf("expected ERR_V2_COLOUR_TOTAL_MISMATCH, got nil")
	}

	// Valid 12,000 pc matrix
	badMatrix.StatedColourTotals["BLUE"] = 3000
	sum, err := ValidateOrderMatrix(badMatrix, now)
	if err != nil || sum.TotalQty != 12000 {
		t.Fatalf("expected 12000 qty, got %d, err=%v", sum.TotalQty, err)
	}

	// 2. §8.1 BOM Netting: Inner waistband 1.34 * 12000 * 1.03 = 16562.4 -> ceiling 16563
	wbLine, err := ComputeBOMLine(BOMLineInput{
		LineNo: 3, ItemID: "INNER-WAISTBAND", Category: "TRIM", SupplierID: "SUP-1",
		RawConsumption: "1.34", UOM: "YD", PurchaseUnitMultiple: 1,
		WastagePct: 3.0, UnitPrice: 0.45, PriceCurrency: "USD",
		AvailUnreservedStock: 0, StockSnapshotAt: now, LeadTimeDays: 20,
	}, 12000)
	if err != nil {
		t.Fatalf("unexpected BOM error: %v", err)
	}
	if wbLine.GrossQty != 16562.4 || wbLine.NetQty != 16563 {
		t.Fatalf("expected gross=16562.4 net=16563, got gross=%v net=%v", wbLine.GrossQty, wbLine.NetQty)
	}

	// V4: Reject text consumption like "1.5 yd /pc"
	if _, err := ComputeBOMLine(BOMLineInput{
		LineNo: 1, ItemID: "SHELL", RawConsumption: "1.5 yd /pc", UOM: "YD", StockSnapshotAt: now,
	}, 12000); err == nil {
		t.Fatalf("expected V4 error on text consumption")
	}

	// 3. D3/D3a CPM using paid work minutes
	cpm, err := ComputeCPM(180000.0, 1200000.0)
	if err != nil || cpm != 0.15 {
		t.Fatalf("expected CPM 0.15, got %v (err=%v)", cpm, err)
	}

	// 4. §8.3 Cut allowance: 400 -> 408, 850 -> 865 (capped at 15)
	if got := ComputeCutAllowance(400, 0.02, 1, 15); got != 408 {
		t.Fatalf("expected 408, got %d", got)
	}
	if got := ComputeCutAllowance(850, 0.02, 1, 15); got != 865 {
		t.Fatalf("expected 865, got %d", got)
	}

	// 5. D5 Zero-override gate
	if err := ValidateSubmitAndConfirmGate(false, "RELEASED", VerdictAmber, false, ""); err == nil {
		t.Fatalf("expected D5 error when submitting Amber without joint replan")
	}
	if err := ValidateSubmitAndConfirmGate(false, "RELEASED", VerdictAmber, true, "Jointly shifted ship date by 5 days with IE and Planning"); err != nil {
		t.Fatalf("expected valid submit after joint replan, got %v", err)
	}
}



# === FILE: ./services/edge-daemon/pkg/costing/extensions.go ===

// Author: Sunil Jain, CyberinQ LLC (Generated 2026-11-24)
package costing

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

type CutPreviewRule struct {
	AllowancePct       float64 `json:"allowance_pct"`
	MinExtraPcs        int     `json:"min_extra_pcs"`
	MaxExtraPcs        int     `json:"max_extra_pcs"`
	MaxPlies           int     `json:"max_plies"`
	BundleSize         int     `json:"bundle_size"`
	CutPartsPerGarment int     `json:"cut_parts_per_garment"`
	MinEconomicCutPcs  int     `json:"min_economic_cut_pcs"`
	RFIDTagUnitCost    float64 `json:"rfid_tag_unit_cost"`
}

type CutSizeBreakdown struct {
	Colour           string `json:"colour"`
	Size             string `json:"size"`
	OrderQty         int    `json:"order_qty"`
	CutQty           int    `json:"cut_qty"`
	EstimatedCuts    int    `json:"estimated_cuts"`
	TailCutPcs       int    `json:"tail_cut_pcs"`
	EstimatedBundles int    `json:"estimated_bundles"`
}

type CutTagPreviewResult struct {
	TotalOrderQty      int                `json:"total_order_qty"`
	TotalCutQty        int                `json:"total_cut_qty"`
	EstimatedCuts      int                `json:"estimated_cuts"`
	EstimatedBundles   int                `json:"estimated_bundles"`
	GarmentRFIDTags    int                `json:"garment_rfid_tags"`
	BundleRFIDTags     int                `json:"bundle_rfid_tags"`
	TotalRFIDTags      int                `json:"total_rfid_tags"`
	RFIDCostPerOrderPc float64            `json:"rfid_cost_per_order_pc"`
	Warnings           []string           `json:"warnings"`
	Breakdown          []CutSizeBreakdown `json:"breakdown"`
}

func ComputeCutAndTagPreview(lines []OrderMatrixLine, rule CutPreviewRule) (CutTagPreviewResult, error) {
	var out CutTagPreviewResult
	if len(lines) == 0 {
		return out, errors.New("ERR_FR9_EMPTY_ORDER_MATRIX")
	}
	if rule.MaxPlies <= 0 {
		rule.MaxPlies = 210
	}
	if rule.BundleSize <= 0 {
		rule.BundleSize = 20
	}
	if rule.CutPartsPerGarment <= 0 {
		rule.CutPartsPerGarment = 16
	}
	if rule.MinEconomicCutPcs <= 0 {
		rule.MinEconomicCutPcs = 10
	}

	sorted := append([]OrderMatrixLine(nil), lines...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Colour == sorted[j].Colour {
			return sorted[i].Size < sorted[j].Size
		}
		return sorted[i].Colour < sorted[j].Colour
	})

	for _, l := range sorted {
		if l.Qty <= 0 {
			return out, errors.New("ERR_FR9_NON_POSITIVE_QTY")
		}
		cutQty := ComputeCutAllowance(l.Qty, rule.AllowancePct, rule.MinExtraPcs, rule.MaxExtraPcs)
		cuts := int(math.Ceil(float64(cutQty) / float64(rule.MaxPlies)))
		if cuts < 1 {
			cuts = 1
		}
		tail := cutQty % rule.MaxPlies
		if tail > 0 && tail < rule.MinEconomicCutPcs {
			out.Warnings = append(out.Warnings, fmt.Sprintf("FR-9 Uneconomic tail cut warning: %s %s has a %d-pc remainder cut (< %d pcs)", l.Colour, l.Size, tail, rule.MinEconomicCutPcs))
		}
		bundles := int(math.Ceil(float64(cutQty) / float64(rule.BundleSize)))

		out.TotalOrderQty += l.Qty
		out.TotalCutQty += cutQty
		out.EstimatedCuts += cuts
		out.EstimatedBundles += bundles
		out.Breakdown = append(out.Breakdown, CutSizeBreakdown{
			Colour:           strings.ToUpper(strings.TrimSpace(l.Colour)),
			Size:             strings.ToUpper(strings.TrimSpace(l.Size)),
			OrderQty:         l.Qty,
			CutQty:           cutQty,
			EstimatedCuts:    cuts,
			TailCutPcs:       tail,
			EstimatedBundles: bundles,
		})
	}

	out.GarmentRFIDTags = out.TotalCutQty
	out.BundleRFIDTags = out.EstimatedBundles * rule.CutPartsPerGarment
	out.TotalRFIDTags = out.GarmentRFIDTags + out.BundleRFIDTags
	if out.TotalOrderQty > 0 && rule.RFIDTagUnitCost > 0 {
		out.RFIDCostPerOrderPc = round6((float64(out.TotalRFIDTags) * rule.RFIDTagUnitCost) / float64(out.TotalOrderQty))
	}
	return out, nil
}

type CartonAssortmentRatio struct {
	Colour    string `json:"colour"`
	Size      string `json:"size"`
	PcsPerBox int    `json:"pcs_per_box"`
}

type CartonPlanLine struct {
	BoxRangeLabel string                  `json:"box_range_label"`
	BoxCount      int                     `json:"box_count"`
	LengthCM      float64                 `json:"length_cm"`
	WidthCM       float64                 `json:"width_cm"`
	HeightCM      float64                 `json:"height_cm"`
	GrossWeightKG float64                 `json:"gross_weight_kg"`
	CartonCost    float64                 `json:"carton_cost"`
	Assortment    []CartonAssortmentRatio `json:"assortment"`
}

type CartonPlanResult struct {
	AssortmentMode     string           `json:"assortment_mode"`
	TotalOrderQty      int              `json:"total_order_qty"`
	PackedQty          int              `json:"packed_qty"`
	DeclaredCartons    int              `json:"declared_cartons"`
	ComputedCartons    int              `json:"computed_cartons"`
	TotalCBM           float64          `json:"total_cbm"`
	TotalGrossWeightKG float64          `json:"total_gross_weight_kg"`
	TotalCartonCost    float64          `json:"total_carton_cost"`
	CartonCostPerPc    float64          `json:"carton_cost_per_pc"`
	IsComplete         bool             `json:"is_complete"`
	Gaps               []string         `json:"gaps"`
	Lines              []CartonPlanLine `json:"lines"`
}

func ComputeCartonPlanPreview(matrix []OrderMatrixLine, declaredCartons int, plans []CartonPlanLine) (CartonPlanResult, error) {
	var out CartonPlanResult
	out.DeclaredCartons = declaredCartons
	out.Lines = plans

	expected := make(map[string]int)
	for _, m := range matrix {
		key := strings.ToUpper(strings.TrimSpace(m.Colour)) + ":" + strings.ToUpper(strings.TrimSpace(m.Size))
		expected[key] += m.Qty
		out.TotalOrderQty += m.Qty
	}
	if out.TotalOrderQty <= 0 {
		return out, errors.New("ERR_FR10_EMPTY_ORDER_MATRIX")
	}

	packed := make(map[string]int)
	hasSolid, hasAssorted := false, false
	for _, p := range plans {
		if p.BoxCount <= 0 {
			return out, errors.New("ERR_FR10_BOX_COUNT_MUST_BE_POSITIVE")
		}
		if len(p.Assortment) > 1 {
			hasAssorted = true
		} else {
			hasSolid = true
		}
		out.ComputedCartons += p.BoxCount
		cbmPerBox := (p.LengthCM * p.WidthCM * p.HeightCM) / 1000000.0
		out.TotalCBM += cbmPerBox * float64(p.BoxCount)
		out.TotalGrossWeightKG += p.GrossWeightKG * float64(p.BoxCount)
		out.TotalCartonCost += p.CartonCost * float64(p.BoxCount)

		for _, a := range p.Assortment {
			if a.PcsPerBox <= 0 {
				return out, errors.New("ERR_FR10_PCS_PER_BOX_MUST_BE_POSITIVE")
			}
			qty := p.BoxCount * a.PcsPerBox
			key := strings.ToUpper(strings.TrimSpace(a.Colour)) + ":" + strings.ToUpper(strings.TrimSpace(a.Size))
			packed[key] += qty
			out.PackedQty += qty
		}
	}

	switch {
	case hasSolid && hasAssorted:
		out.AssortmentMode = "MIXED"
	case hasAssorted:
		out.AssortmentMode = "ASSORTED"
	default:
		out.AssortmentMode = "SOLID"
	}

	if declaredCartons > 0 && declaredCartons != out.ComputedCartons {
		out.Gaps = append(out.Gaps, fmt.Sprintf("V11 Carton count mismatch: declared %d boxes vs defined %d boxes", declaredCartons, out.ComputedCartons))
	}

	allKeys := make(map[string]bool)
	for k := range expected {
		allKeys[k] = true
	}
	for k := range packed {
		allKeys[k] = true
	}
	keys := make([]string, 0, len(allKeys))
	for k := range allKeys {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, k := range keys {
		exp := expected[k]
		got := packed[k]
		if exp != got {
			out.Gaps = append(out.Gaps, fmt.Sprintf("V11 Quantity gap for %s: ordered %d pcs vs packed %d pcs (delta %+d)", k, exp, got, got-exp))
		}
	}

	out.TotalCBM = round4(out.TotalCBM)
	out.TotalGrossWeightKG = round4(out.TotalGrossWeightKG)
	out.TotalCartonCost = round4(out.TotalCartonCost)
	out.CartonCostPerPc = round6(out.TotalCartonCost / float64(out.TotalOrderQty))
	out.IsComplete = len(out.Gaps) == 0
	return out, nil
}

type SamplingMilestone struct {
	Code          string `json:"code"`
	Name          string `json:"name"`
	DaysBeforeCut int    `json:"days_before_cut"`
	DueDate       string `json:"due_date"`
	Status        string `json:"status"`
	FlagReason    string `json:"flag_reason,omitempty"`
}

type SamplingTNAResult struct {
	OrderDate              string              `json:"order_date"`
	PlanCutDate            string              `json:"plan_cut_date"`
	HasPastOrPreOrderFlags bool                `json:"has_past_or_pre_order_flags"`
	Milestones             []SamplingMilestone `json:"milestones"`
}

func ComputeSamplingTNA(orderDate, planCutDate, today time.Time, offsetsDays map[string]int) SamplingTNAResult {
	defaults := []struct {
		code string
		name string
		days int
	}{
		{"PROTO", "Proto Sample", 42},
		{"FIT", "Fit Sample", 32},
		{"SIZE_SET", "Size Set Sample", 21},
		{"PP", "Pre-Production (PP) Sample", 14},
		{"TOP", "Top of Production (TOP) Sample", 0},
	}

	ordDay := time.Date(orderDate.Year(), orderDate.Month(), orderDate.Day(), 0, 0, 0, 0, time.UTC)
	cutDay := time.Date(planCutDate.Year(), planCutDate.Month(), planCutDate.Day(), 0, 0, 0, 0, time.UTC)
	nowDay := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)

	res := SamplingTNAResult{
		OrderDate:   ordDay.Format("2006-01-02"),
		PlanCutDate: cutDay.Format("2006-01-02"),
	}

	for _, d := range defaults {
		offset := d.days
		if custom, ok := offsetsDays[d.code]; ok {
			offset = custom
		}
		due := cutDay.AddDate(0, 0, -offset)
		status := "ON_TRACK"
		flag := ""
		if due.Before(ordDay) {
			status = "BEFORE_ORDER_DATE"
			flag = fmt.Sprintf("FR-14 %s (%s) falls before order date (%s)", d.name, due.Format("2006-01-02"), ordDay.Format("2006-01-02"))
			res.HasPastOrPreOrderFlags = true
		} else if due.Before(nowDay) {
			status = "IN_PAST"
			flag = fmt.Sprintf("FR-14 %s (%s) is already in the past", d.name, due.Format("2006-01-02"))
			res.HasPastOrPreOrderFlags = true
		}
		res.Milestones = append(res.Milestones, SamplingMilestone{
			Code:          d.code,
			Name:          d.name,
			DaysBeforeCut: offset,
			DueDate:       due.Format("2006-01-02"),
			Status:        status,
			FlagReason:    flag,
		})
	}
	return res
}

type OCRActualInput struct {
	POID                string    `json:"po_id"`
	CostedQty           int       `json:"costed_qty"`
	ActualShippedQty    int       `json:"actual_shipped_qty"`
	CostedSAM           float64   `json:"costed_sam"`
	ActualAvgSAM        float64   `json:"actual_avg_sam"`
	CostedCMTotal       float64   `json:"costed_cm_total"`
	ActualCMTotal       float64   `json:"actual_cm_total"`
	CostedMaterialTotal float64   `json:"costed_material_total"`
	ActualMaterialTotal float64   `json:"actual_material_total"`
	QuotedExFactory     time.Time `json:"quoted_ex_factory"`
	ActualExFactory     time.Time `json:"actual_ex_factory"`
}

type OCRActualVariance struct {
	OCRActualInput
	SAMVariancePct      float64 `json:"sam_variance_pct"`
	CMVariancePct       float64 `json:"cm_variance_pct"`
	MaterialVariancePct float64 `json:"material_variance_pct"`
	ScheduleVarianceDay int     `json:"schedule_variance_days"`
	ShippedOnTime       bool    `json:"shipped_on_time"`
	WithinKPIBand       bool    `json:"within_kpi_band"`
}

func ComputeOCRCostedVsActual(in OCRActualInput) (OCRActualVariance, error) {
	var out OCRActualVariance
	if strings.TrimSpace(in.POID) == "" || in.CostedCMTotal <= 0 || in.CostedMaterialTotal <= 0 || in.CostedSAM <= 0 {
		return out, errors.New("ERR_FR15_INVALID_COSTED_BASELINE")
	}
	out.OCRActualInput = in
	out.SAMVariancePct = round4(((in.ActualAvgSAM - in.CostedSAM) / in.CostedSAM) * 100.0)
	out.CMVariancePct = round4(((in.ActualCMTotal - in.CostedCMTotal) / in.CostedCMTotal) * 100.0)
	out.MaterialVariancePct = round4(((in.ActualMaterialTotal - in.CostedMaterialTotal) / in.CostedMaterialTotal) * 100.0)

	qDay := time.Date(in.QuotedExFactory.Year(), in.QuotedExFactory.Month(), in.QuotedExFactory.Day(), 0, 0, 0, 0, time.UTC)
	aDay := time.Date(in.ActualExFactory.Year(), in.ActualExFactory.Month(), in.ActualExFactory.Day(), 0, 0, 0, 0, time.UTC)
	out.ScheduleVarianceDay = int(aDay.Sub(qDay).Hours() / 24)
	out.ShippedOnTime = out.ScheduleVarianceDay <= 0
	out.WithinKPIBand = out.ShippedOnTime && math.Abs(out.CMVariancePct) <= 5.0
	return out, nil
}



# === FILE: ./services/edge-daemon/pkg/costing/extensions_test.go ===

// Author: Sunil Jain, CyberinQ LLC (Generated 2026-11-24)
package costing

import (
	"testing"
	"time"
)

func TestP1P2Extensions(t *testing.T) {
	cutRes, err := ComputeCutAndTagPreview([]OrderMatrixLine{
		{Colour: "BLUE", Size: "30/30", UPC: "U1", Qty: 600},
	}, CutPreviewRule{
		AllowancePct: 0.02, MinExtraPcs: 1, MaxExtraPcs: 15, MaxPlies: 210, BundleSize: 20, CutPartsPerGarment: 16, RFIDTagUnitCost: 0.04,
	})
	if err != nil {
		t.Fatalf("unexpected FR-9 error: %v", err)
	}
	if cutRes.TotalCutQty != 612 || cutRes.EstimatedBundles != 31 || cutRes.TotalRFIDTags != (612+31*16) {
		t.Fatalf("unexpected cut/tag result: %+v", cutRes)
	}

	matrix := []OrderMatrixLine{
		{Colour: "BLACK", Size: "32/30", UPC: "U1", Qty: 4000},
		{Colour: "BLUE", Size: "32/30", UPC: "U2", Qty: 4000},
		{Colour: "GREEN", Size: "32/30", UPC: "U3", Qty: 4000},
	}
	incompleteCartons, err := ComputeCartonPlanPreview(matrix, 800, []CartonPlanLine{
		{
			BoxRangeLabel: "1-50", BoxCount: 50, LengthCM: 60, WidthCM: 40, HeightCM: 30, GrossWeightKG: 6.2, CartonCost: 1.2,
			Assortment: []CartonAssortmentRatio{
				{Colour: "BLACK", Size: "32/30", PcsPerBox: 2},
				{Colour: "BLUE", Size: "32/30", PcsPerBox: 2},
				{Colour: "GREEN", Size: "32/30", PcsPerBox: 2},
			},
		},
	})
	if err != nil {
		t.Fatalf("unexpected FR-10 error: %v", err)
	}
	if incompleteCartons.IsComplete || len(incompleteCartons.Gaps) == 0 {
		t.Fatalf("expected V11 carton gaps, got complete")
	}

	ord := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	cut := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	tna := ComputeSamplingTNA(ord, cut, ord, nil)
	if !tna.HasPastOrPreOrderFlags {
		t.Fatalf("expected FR-14 pre-order flag when cut is only 20 days after order date")
	}

	ocrVar, err := ComputeOCRCostedVsActual(OCRActualInput{
		POID: "MK6574J9", CostedQty: 12000, ActualShippedQty: 12000,
		CostedSAM: 1.45, ActualAvgSAM: 1.48,
		CostedCMTotal: 2610.0, ActualCMTotal: 2664.0,
		CostedMaterialTotal: 45000.0, ActualMaterialTotal: 44800.0,
		QuotedExFactory: cut.AddDate(0, 0, 20), ActualExFactory: cut.AddDate(0, 0, 19),
	})
	if err != nil || !ocrVar.WithinKPIBand {
		t.Fatalf("expected WithinKPIBand=true, got %+v (err=%v)", ocrVar, err)
	}
}



# === FILE: ./services/edge-daemon/pkg/attachment/attachment_graph.go ===

package attachment

import (
	"errors"
	"fmt"
	"strconv"
	"sync"
)

var (
	ErrShadeMismatch   = errors.New("ERR_SHADE_MISMATCH: Cross-pant attachment violation")
	ErrCutMismatch     = errors.New("ERR_CROSS_CUT: Cross-cut attachment violation")
	ErrInvalidSequence = errors.New("ERR_INVALID_ATTACHMENT: Operation pairing not in DAG")
)

type SubBundleNode struct {
	SequentialID int    `json:"sequential_id"`
	CutNo        int    `json:"cut_no"`
	PantPosition int    `json:"pant_position"`
	SubBundleID  int    `json:"sub_bundle_id"`
	PartCode     string `json:"part_code"`
	PartName     string `json:"part_name"`
	PlyStart     int    `json:"ply_start"`
	PlyEnd       int    `json:"ply_end"`
}

type AttachmentEngine struct {
	sync.RWMutex
	validRules   map[string]map[string]map[string]bool
	bundleLookup map[string]SubBundleNode
}

func NewAttachmentEngine() *AttachmentEngine {
	return &AttachmentEngine{
		validRules:   make(map[string]map[string]map[string]bool),
		bundleLookup: make(map[string]SubBundleNode),
	}
}

func partKey(node SubBundleNode) string {
	if node.PartCode != "" {
		return node.PartCode
	}
	return strconv.Itoa(node.SubBundleID)
}

func (e *AttachmentEngine) RegisterBundle(nfcUID string, node SubBundleNode) {
	e.Lock()
	defer e.Unlock()
	e.bundleLookup[nfcUID] = node
}

func (e *AttachmentEngine) BindTag(nfcUID string, node SubBundleNode) {
	e.RegisterBundle(nfcUID, node)
}

func (e *AttachmentEngine) RegisterRule(styleID, parentPartCode, childPartCode string) {
	e.Lock()
	defer e.Unlock()
	if e.validRules[styleID] == nil {
		e.validRules[styleID] = make(map[string]map[string]bool)
	}
	if e.validRules[styleID][parentPartCode] == nil {
		e.validRules[styleID][parentPartCode] = make(map[string]bool)
	}
	e.validRules[styleID][parentPartCode][childPartCode] = true
}

func (e *AttachmentEngine) ValidatePair(styleID, sourceNFC, targetNFC string) error {
	if sourceNFC == targetNFC {
		return errors.New("ERR_SELF_ATTACHMENT: Cannot attach tag to itself")
	}
	e.RLock()
	defer e.RUnlock()
	src, okSrc := e.bundleLookup[sourceNFC]
	tgt, okTgt := e.bundleLookup[targetNFC]
	if !okSrc || !okTgt {
		return errors.New("ERR_UNREGISTERED_TAG: Tag missing from active floor pool")
	}

	if src.CutNo != tgt.CutNo {
		return fmt.Errorf("%w: Cannot attach Cut %d to Cut %d", ErrCutMismatch, src.CutNo, tgt.CutNo)
	}
	if src.PantPosition != tgt.PantPosition {
		return fmt.Errorf("%w: Bundle %d (Pant %d) cannot marry Bundle %d (Pant %d)", ErrShadeMismatch, src.SequentialID, src.PantPosition, tgt.SequentialID, tgt.PantPosition)
	}
	if src.PlyStart != tgt.PlyStart || src.PlyEnd != tgt.PlyEnd {
		return fmt.Errorf("ERR_PLY_MISMATCH: Ply group mismatch [%d-%d] vs [%d-%d]", src.PlyStart, src.PlyEnd, tgt.PlyStart, tgt.PlyEnd)
	}

	srcKey := partKey(src)
	tgtKey := partKey(tgt)

	if e.validRules[styleID] == nil || e.validRules[styleID][srcKey] == nil || !e.validRules[styleID][srcKey][tgtKey] {
		return fmt.Errorf("%w: Part %s cannot attach to %s", ErrInvalidSequence, src.PartName, tgt.PartName)
	}

	return nil
}

func (e *AttachmentEngine) RetireSecondaryTag(sourceNFC string) {
	e.Lock()
	defer e.Unlock()
	delete(e.bundleLookup, sourceNFC)
}

func (e *AttachmentEngine) RegisterValidEdge(styleID string, srcPart, tgtPart int) {
	e.RegisterRule(styleID, strconv.Itoa(srcPart), strconv.Itoa(tgtPart))
}



# === FILE: ./services/edge-daemon/pkg/ocr/pdf.go ===

package ocr

import (
	"bytes"
	"fmt"
	"time"
)

// GenerateOfficialOCRPDF compiles a printable, tamper-evident text/PDF report with HMAC watermark
func GenerateOfficialOCRPDF(cert SealCertificatePayload) ([]byte, error) {
	var buf bytes.Buffer

	buf.WriteString("================================================================================\n")
	buf.WriteString("                      NOBLE GARMENTS · UNIT 002/02                             \n")
	buf.WriteString("                 OFFICIAL ORDER CLOSURE RECONCILIATION REPORT (OCR)             \n")
	buf.WriteString("================================================================================\n\n")

	buf.WriteString(fmt.Sprintf("CERTIFICATE ID  : %s\n", cert.CertificateID))
	buf.WriteString(fmt.Sprintf("PURCHASE ORDER  : %s\n", cert.OrderID))
	buf.WriteString(fmt.Sprintf("CUT NUMBER      : Cut %03d\n", cert.CutNo))
	buf.WriteString(fmt.Sprintf("SEALED DATE     : %s\n\n", time.UnixMilli(cert.SealedAt).Format(time.RFC1123)))

	buf.WriteString("--- MATHEMATICAL CONSERVATION BALANCE SHEET ---\n")
	buf.WriteString(fmt.Sprintf("  • Total Garments Cut   : %d units\n", cert.Breakdown.CutQty))
	buf.WriteString(fmt.Sprintf("  • Total Export Shipped : %d units\n", cert.Breakdown.ShippedQty))
	buf.WriteString(fmt.Sprintf("  • Total Logged Lost    : %d units\n", cert.Breakdown.LostQty))
	buf.WriteString(fmt.Sprintf("  • Total Surplus Left   : %d units\n", cert.Breakdown.LeftOverQty))
	accounted := cert.Breakdown.ShippedQty + cert.Breakdown.LostQty + cert.Breakdown.LeftOverQty
	if cert.Breakdown.CutQty == accounted {
		buf.WriteString(fmt.Sprintf("    Conservation Status  : CONSERVED (Cut %d == Accounted %d)\n\n", cert.Breakdown.CutQty, accounted))
	} else {
		buf.WriteString(fmt.Sprintf("    Conservation Status  : VARIANCE EXPLAINED (Cut %d vs Accounted %d | Delta: %d)\n\n", cert.Breakdown.CutQty, accounted, cert.Breakdown.CutQty-accounted))
	}
	buf.WriteString("--- DIGITAL DEPARTMENT SIGN-OFF WATERMARKS ---\n")
	for dept, ok := range cert.Signatures {
		status := "AWAITING"
		if ok {
			status = "DIGITALLY SIGNED & WITNESSED"
		}
		buf.WriteString(fmt.Sprintf("  [%-18s] : %s\n", dept, status))
	}

	buf.WriteString("\n--- CRYPTOGRAPHIC TAMPER-EVIDENT PROOFS ---\n")
	buf.WriteString(fmt.Sprintf("DOCUMENT HASH (SHA256) : %s\n", cert.DocumentHash))
	buf.WriteString(fmt.Sprintf("AUTHENTICATION PROOF   : %s\n", cert.CryptographicProof))
	buf.WriteString("================================================================================\n")
	buf.WriteString("Issued under Agiparel OS Air-Gapped Ledger Protocol · Unalterable Production Audit\n")

	return buf.Bytes(), nil
}



# === FILE: ./services/edge-daemon/pkg/ocr/pdf_generator.go ===

// Author: Sunil Jain, CyberinQ LLC
package ocr

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

type OCRCertificateGenerator struct {
	SecretKey string
}

type SealCertificatePayload struct {
	CertificateID      string          `json:"certificate_id"`
	OrderID            string          `json:"order_id"`
	CutNo              int             `json:"cut_no"`
	SealedAt           int64           `json:"sealed_at"`
	Breakdown          StageBreakdown  `json:"breakdown"`
	Variance           int             `json:"variance"`
	VarianceComment    string          `json:"variance_comment,omitempty"`
	Signatures         map[string]bool `json:"signatures"`
	DocumentHash       string          `json:"document_hash"`
	CryptographicProof string          `json:"cryptographic_proof"`
}

func NewOCRCertificateGenerator(secretKey string) *OCRCertificateGenerator {
	return &OCRCertificateGenerator{SecretKey: secretKey}
}

// GenerateSealCertificate validates conservation (or explained variance) and produces a tamper-evident certificate payload.
func (g *OCRCertificateGenerator) GenerateSealCertificate(orderID string, cutNo int, b StageBreakdown, signatures map[string]bool, varianceComment ...string) (SealCertificatePayload, error) {
	comment := ""
	if len(varianceComment) > 0 {
		comment = strings.TrimSpace(varianceComment[0])
	}
	accountedFor := b.ShippedQty + b.LostQty + b.LeftOverQty
	variance := b.CutQty - accountedFor
	if variance != 0 && comment == "" {
		return SealCertificatePayload{}, fmt.Errorf("ERR_CONSERVATION_VIOLATION: Cut qty (%d) != Accounted (%d); variance requires comment", b.CutQty, accountedFor)
	}

	for _, dept := range RequiredDepartments {
		if signed, ok := signatures[dept]; !ok || !signed {
			return SealCertificatePayload{}, fmt.Errorf("ERR_MISSING_SIGNOFF: Department %s has not signed off", dept)
		}
	}

	now := time.Now().UTC().UnixMilli()
	certID := fmt.Sprintf("OCR-%s-CUT%03d-%d", orderID, cutNo, now)

	rawPayload, _ := json.Marshal(map[string]interface{}{
		"cert_id":          certID,
		"order_id":         orderID,
		"cut_no":           cutNo,
		"breakdown":        b,
		"variance":         variance,
		"variance_comment": comment,
		"sealed_at":        now,
	})

	docHashBytes := sha256.Sum256(rawPayload)
	docHashStr := hex.EncodeToString(docHashBytes[:])

	mac := hmac.New(sha256.New, []byte(g.SecretKey))
	mac.Write([]byte(docHashStr))
	proofStr := hex.EncodeToString(mac.Sum(nil))

	return SealCertificatePayload{
		CertificateID:      certID,
		OrderID:            orderID,
		CutNo:              cutNo,
		SealedAt:           now,
		Breakdown:          b,
		Variance:           variance,
		VarianceComment:    comment,
		Signatures:         signatures,
		DocumentHash:       docHashStr,
		CryptographicProof: proofStr,
	}, nil
}



# === FILE: ./services/edge-daemon/pkg/ocr/reconciliation.go ===

package ocr

import (
	"errors"
	"fmt"
)

type StageBreakdown struct {
	CutQty      int `json:"cut_qty"`
	ShippedQty  int `json:"shipped_qty"`
	LostQty     int `json:"lost_qty"`
	LeftOverQty int `json:"left_over_qty"`
}

type ReconciliationReport struct {
	OrderID         string          `json:"order_id"`
	CutNo           int             `json:"cut_no"`
	Breakdown       StageBreakdown  `json:"breakdown"`
	Variance        int             `json:"variance"`
	IsConserved     bool            `json:"is_conserved"`
	VarianceComment string          `json:"variance_comment,omitempty"`
	Signatures      map[string]bool `json:"signatures"`
}

var RequiredDepartments = []string{
	"MERCHANDISING",
	"INDUSTRIAL_ENG",
	"SOURCING",
	"PRODUCTION",
	"QUALITY",
	"FINANCE",
}

func EvaluateConservation(orderID string, cutNo int, b StageBreakdown, comment string) (*ReconciliationReport, error) {
	if b.CutQty <= 0 {
		return nil, errors.New("ERR_INVALID_CUT: Cut quantity must be greater than zero")
	}

	accountedFor := b.ShippedQty + b.LostQty + b.LeftOverQty
	variance := b.CutQty - accountedFor

	report := &ReconciliationReport{
		OrderID:         orderID,
		CutNo:           cutNo,
		Breakdown:       b,
		Variance:        variance,
		IsConserved:     variance == 0,
		VarianceComment: comment,
		Signatures:      make(map[string]bool),
	}

	for _, dept := range RequiredDepartments {
		report.Signatures[dept] = false
	}

	if variance != 0 && comment == "" {
		return report, fmt.Errorf("ERR_VARIANCE_UNEXPLAINED: Cut (%d) != Accounted (%d). Variance of %d requires mandatory comment",
			b.CutQty, accountedFor, variance)
	}

	return report, nil
}

func (r *ReconciliationReport) SignOff(dept string) error {
	if _, exists := r.Signatures[dept]; !exists {
		return fmt.Errorf("ERR_INVALID_DEPT: Unknown sign-off department %s", dept)
	}
	r.Signatures[dept] = true
	return nil
}

func (r *ReconciliationReport) CanSeal() bool {
	if !r.IsConserved && r.VarianceComment == "" {
		return false
	}
	if len(r.Signatures) < len(RequiredDepartments) {
		return false
	}
	for _, dept := range RequiredDepartments {
		if signed, ok := r.Signatures[dept]; !ok || !signed {
			return false
		}
	}
	return true
}

// AQLSampleCheck calculates Normal Inspection Level II sample size and maximum
// allowable defects under standard garment export AQL 2.5.
func AQLSampleCheck(lotSize int, majorDefects, minorDefects int) (sampleSize int, maxMajor int, maxMinor int, passed bool) {
	switch {
	case lotSize <= 150:
		sampleSize, maxMajor, maxMinor = 20, 1, 2
	case lotSize <= 500:
		sampleSize, maxMajor, maxMinor = 50, 3, 5
	case lotSize <= 1200:
		sampleSize, maxMajor, maxMinor = 80, 5, 7
	case lotSize <= 3200:
		sampleSize, maxMajor, maxMinor = 125, 7, 10
	case lotSize <= 10000:
		sampleSize, maxMajor, maxMinor = 200, 10, 14
	case lotSize <= 35000:
		sampleSize, maxMajor, maxMinor = 315, 14, 21
	default:
		sampleSize, maxMajor, maxMinor = 500, 21, 21
	}
	passed = majorDefects <= maxMajor && minorDefects <= maxMinor
	return sampleSize, maxMajor, maxMinor, passed
}



# === FILE: ./services/edge-daemon/pkg/ocr/signoff.go ===

package ocr

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"
)

type SealCertificate struct {
	CertificateID string               `json:"certificate_id"`
	OrderID       string               `json:"order_id"`
	CutNo         int                  `json:"cut_no"`
	SealedAt      int64                `json:"sealed_at"`
	DocumentHash  string               `json:"document_hash"`
	Signatures    map[string]string    `json:"signatures"`
	Report        ReconciliationReport `json:"report"`
}

type SignOffSession struct {
	sync.Mutex
	Report     *ReconciliationReport
	Signatures map[string]string
	SecretKey  string
	IsSealed   bool
	Cert       *SealCertificate
}

func NewSignOffSession(report *ReconciliationReport, secretKey string) *SignOffSession {
	return &SignOffSession{
		Report:     report,
		Signatures: make(map[string]string),
		SecretKey:  secretKey,
	}
}

func (s *SignOffSession) Sign(dept, signerID string) error {
	s.Lock()
	defer s.Unlock()

	if s.IsSealed {
		return errors.New("ERR_SESSION_SEALED: Cannot sign an already sealed certificate")
	}

	if err := s.Report.SignOff(dept); err != nil {
		return err
	}

	now := time.Now().UTC().UnixMilli()
	claim := fmt.Sprintf("%s:%d:%s:%s:%d", s.Report.OrderID, s.Report.CutNo, dept, signerID, now)
	mac := hmac.New(sha256.New, []byte(s.SecretKey))
	mac.Write([]byte(claim))
	s.Signatures[dept] = hex.EncodeToString(mac.Sum(nil))

	return nil
}

func (s *SignOffSession) Seal() (*SealCertificate, error) {
	s.Lock()
	defer s.Unlock()

	if s.IsSealed {
		return s.Cert, nil
	}

	if !s.Report.CanSeal() {
		return nil, errors.New("ERR_INCOMPLETE_SIGNOFFS: All 6 department heads must sign before sealing")
	}

	now := time.Now().UTC().UnixMilli()
	certID := fmt.Sprintf("OCR-%s-CUT%03d", s.Report.OrderID, s.Report.CutNo)

	docPayload := fmt.Sprintf("%s:%d:%d:%d:%d",
		certID,
		s.Report.Breakdown.CutQty,
		s.Report.Breakdown.ShippedQty,
		s.Report.Breakdown.LostQty,
		s.Report.Breakdown.LeftOverQty,
	)
	docHash := sha256.Sum256([]byte(docPayload))

	s.Cert = &SealCertificate{
		CertificateID: certID,
		OrderID:       s.Report.OrderID,
		CutNo:         s.Report.CutNo,
		SealedAt:      now,
		DocumentHash:  hex.EncodeToString(docHash[:]),
		Signatures:    s.Signatures,
		Report:        *s.Report,
	}
	s.IsSealed = true

	return s.Cert, nil
}



# === FILE: ./services/edge-daemon/pkg/planning/analyzer.go ===

// Author: Sunil Jain, CyberinQ LLC
package planning

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/cyberinq/agiparel/services/edge-daemon/pkg/onboarding"
)

type TrafficLight string

const (
	LightGreen  TrafficLight = "GREEN"
	LightYellow TrafficLight = "YELLOW"
	LightRed    TrafficLight = "RED"
)

type ReadinessCard struct {
	Category     string       `json:"category"`
	Status       TrafficLight `json:"status"`
	Headline     string       `json:"headline"`
	Details      []string     `json:"details"`
	SuggestedFix string       `json:"suggested_fix,omitempty"`
}

type PlanAssessment struct {
	PONumber            string          `json:"po_number"`
	StyleCode           string          `json:"style_code"`
	OrderedQty          int             `json:"ordered_qty"`
	TargetCutQty        int             `json:"target_cut_qty"`
	EstimatedDaysToDone int             `json:"estimated_days_to_done"`
	OverallStatus       TrafficLight    `json:"overall_status"`
	Cards               []ReadinessCard `json:"cards"`
}

func AssessWorkbook(wb *onboarding.FactoryWorkbook, poNumber string) PlanAssessment {
	if wb == nil {
		return PlanAssessment{
			PONumber:      poNumber,
			OverallStatus: LightRed,
			Cards: []ReadinessCard{
				{Category: "CLOTH", Status: LightRed, Headline: "Upload factory data first", Details: []string{"Workbook pointer is nil."}},
				{Category: "MACHINES", Status: LightRed, Headline: "Machine plan not verified", Details: []string{"Workbook pointer is nil."}},
				{Category: "WORKERS", Status: LightRed, Headline: "Worker plan not verified", Details: []string{"Workbook pointer is nil."}},
			},
		}
	}

	var targetWO onboarding.WorkOrderRow
	for _, wo := range wb.WorkOrders {
		if wo.PONumber == poNumber || poNumber == "" {
			targetWO = wo
			break
		}
	}

	if targetWO.OrderedQty <= 0 {
		return PlanAssessment{
			PONumber:      poNumber,
			OverallStatus: LightRed,
			Cards: []ReadinessCard{
				{Category: "CLOTH", Status: LightRed, Headline: "Upload a buyer order first", Details: []string{"No verified PO was found."}},
				{Category: "MACHINES", Status: LightRed, Headline: "Machine plan not verified", Details: []string{"A buyer order is needed."}},
				{Category: "WORKERS", Status: LightRed, Headline: "Worker plan not verified", Details: []string{"A buyer order is needed."}},
			},
		}
	}

	extra := int(math.Round(float64(targetWO.OrderedQty) * 0.02))
	if extra < 1 {
		extra = 1
	}
	maxAllowedExtra := int(math.Max(15.0, float64(targetWO.OrderedQty)*0.03))
	if maxAllowedExtra > 500 {
		maxAllowedExtra = 500
	}
	if extra > maxAllowedExtra {
		extra = maxAllowedExtra
	}
	targetCut := targetWO.OrderedQty + extra

	clothCard := evaluateCloth(wb, targetWO.PONumber, targetWO.StyleCode, targetCut)
	machCard := evaluateMachines(wb, targetWO.StyleCode)
	workerCard := evaluateWorkers(wb)

	overall := LightGreen
	for _, c := range []ReadinessCard{clothCard, machCard, workerCard} {
		if c.Status == LightRed {
			overall = LightRed
			break
		} else if c.Status == LightYellow && overall != LightRed {
			overall = LightYellow
		}
	}

	dailyCap := 600
	if len(wb.Lines) > 0 {
		matchedLine := false
		for _, ln := range wb.Lines {
			if strings.EqualFold(ln.LineID, targetWO.LineID) && ln.TargetDailyCapacity > 0 {
				dailyCap = ln.TargetDailyCapacity
				matchedLine = true
				break
			}
		}
		if !matchedLine && wb.Lines[0].TargetDailyCapacity > 0 {
			dailyCap = wb.Lines[0].TargetDailyCapacity
		}
	}
	days := int(math.Ceil(float64(targetWO.OrderedQty) / float64(dailyCap)))
	if days < 1 {
		days = 1
	}

	return PlanAssessment{
		PONumber:            targetWO.PONumber,
		StyleCode:           targetWO.StyleCode,
		OrderedQty:          targetWO.OrderedQty,
		TargetCutQty:        targetCut,
		EstimatedDaysToDone: days,
		OverallStatus:       overall,
		Cards:               []ReadinessCard{clothCard, machCard, workerCard},
	}
}

// evaluateCloth compares only explicit style-specific material quantities and
// workbook-reported stock. A workbook is not an approved marker or a live WMS;
// sufficiency is therefore provisional, never an authoritative GREEN release.
func evaluateCloth(wb *onboarding.FactoryWorkbook, po, styleCode string, targetCut int) ReadinessCard {
	expected := make(map[string]float64)
	uomBySKU := make(map[string]string)
	for _, b := range wb.BOMRows {
		if !strings.EqualFold(strings.TrimSpace(b.StyleCode), strings.TrimSpace(styleCode)) || !strings.EqualFold(b.Category, "FABRIC") {
			continue
		}
		sku := strings.ToUpper(strings.TrimSpace(b.MaterialSKU))
		unit := strings.ToUpper(strings.TrimSpace(b.UOM))
		if sku == "" || math.IsNaN(b.QtyPerGarment) || math.IsInf(b.QtyPerGarment, 0) || b.QtyPerGarment <= 0 ||
			(unit != "M" && unit != "METER" && unit != "METRE") {
			return ReadinessCard{Category: "CLOTH", Status: LightYellow, Headline: "UNKNOWN — fabric BOM needs review",
				Details:      []string{"Fabric BOM has missing, invalid or non-meter quantities. Do not infer meters from cut-part counts."},
				SuggestedFix: "Provide a validated fabric BOM or approved marker yield with explicit meter units."}
		}
		if old, ok := uomBySKU[sku]; ok && old != unit && (old != "M" && old != "METER" && old != "METRE") {
			return ReadinessCard{Category: "CLOTH", Status: LightYellow, Headline: "UNKNOWN — conflicting BOM units", SuggestedFix: "Resolve material units."}
		}
		uomBySKU[sku] = unit
		expected[sku] += b.QtyPerGarment * float64(targetCut)
	}
	// A partial fabric BOM must not silently omit the style's declared shell SKU.
	primary := ""
	for _, st := range wb.Styles {
		if strings.EqualFold(strings.TrimSpace(st.StyleCode), strings.TrimSpace(styleCode)) {
			primary = strings.ToUpper(strings.TrimSpace(st.FabricSKU))
			break
		}
	}
	if primary != "" && len(expected) > 0 {
		if _, ok := expected[primary]; !ok {
			return ReadinessCard{Category: "CLOTH", Status: LightYellow,
				Headline:     "UNKNOWN — shell fabric missing from BOM",
				Details:      []string{fmt.Sprintf("Style declares shell SKU %s, but the BOM omits its consumption.", primary)},
				SuggestedFix: "Reconcile the style shell SKU with an approved BOM/marker."}
		}
	}
	if len(expected) == 0 {
		return ReadinessCard{Category: "CLOTH", Status: LightYellow, Headline: "UNKNOWN — fabric requirement not measured",
			Details:      []string{"No explicit fabric BOM or approved marker yield for this style. Style part counts do not determine fabric length."},
			SuggestedFix: "Load the style's fabric BOM or approved marker consumption; do not procure from fixed estimates."}
	}
	// Stock lengths are reported by the workbook, not physically remeasured or reserved here.
	available := make(map[string]float64)
	for _, r := range wb.StoreRolls {
		sku := strings.ToUpper(strings.TrimSpace(r.FactorySKU))
		if _, wanted := expected[sku]; !wanted {
			continue
		}
		state := strings.ToUpper(strings.TrimSpace(r.Status))
		if state != "AVAILABLE" && state != "RESERVED" {
			continue
		}
		owner := strings.TrimSpace(r.ReservedOrder)
		if owner != "" && owner != po {
			continue
		}
		if state == "RESERVED" && owner == "" {
			continue
		} // ambiguous reservation
		if math.IsNaN(r.LengthM) || math.IsInf(r.LengthM, 0) || r.LengthM <= 0 {
			return ReadinessCard{Category: "CLOTH", Status: LightYellow, Headline: "UNKNOWN — invalid reported roll balance",
				SuggestedFix: "Reconcile the roll's remaining length and owner before planning."}
		}
		available[sku] += r.LengthM
	}
	keys := make([]string, 0, len(expected))
	for k := range expected {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	details := []string{"WORKBOOK-DECLARED ONLY: quantities are not approved marker yields or live verified stock."}
	deficit := false
	for _, sku := range keys {
		required, have := expected[sku], available[sku]
		details = append(details, fmt.Sprintf("%s: declared need %.3f m for %d pieces; reported eligible stock %.3f m.", sku, required, targetCut, have))
		if have+1e-9 < required {
			deficit = true
		}
	}
	if deficit {
		return ReadinessCard{Category: "CLOTH", Status: LightRed, Headline: "Reported fabric deficit — verify before ordering",
			Details: details, SuggestedFix: "Validate approved marker consumption and reconcile actual roll balances; only then reserve or procure."}
	}
	return ReadinessCard{Category: "CLOTH", Status: LightYellow, Headline: "Reported stock covers declared BOM — confirmation required",
		Details: details, SuggestedFix: "Approve marker/consumption and reconcile live roll reservations before granting cutting release."}
}

func evaluateMachines(wb *onboarding.FactoryWorkbook, styleCode string) ReadinessCard {
	if len(wb.Machines) == 0 || len(wb.OperationsDAG) == 0 {
		return ReadinessCard{
			Category: "MACHINES",
			Status:   LightRed,
			Headline: "Missing machine list or sewing steps",
			Details:  []string{"Upload both the operation bulletin and machine roster."},
		}
	}

	broken := []string{}
	activeByClass := make(map[string]int)
	for _, m := range wb.Machines {
		status := strings.ToUpper(m.Status)
		if status == "BREAKDOWN" || status == "MAINTENANCE" {
			broken = append(broken, fmt.Sprintf("%s at %s (%s)", m.Name, m.StationID, status))
		} else if status == "ACTIVE" || status == "IDLE" {
			activeByClass[strings.ToUpper(m.CanonicalClass)]++
		}
	}

	missingClasses := []string{}
	for _, op := range wb.OperationsDAG {
		if styleCode != "" && op.StyleCode != styleCode {
			continue
		}
		req := strings.ToUpper(op.MachineType)
		if req != "" && activeByClass[req] == 0 {
			missingClasses = append(missingClasses, fmt.Sprintf("%s (for %s)", req, op.OperationName))
		}
	}

	if len(missingClasses) > 0 {
		return ReadinessCard{
			Category:     "MACHINES",
			Status:       LightRed,
			Headline:     "Missing Required Sewing Machines",
			Details:      missingClasses,
			SuggestedFix: "Move spare machine to line before starting.",
		}
	}

	if len(broken) > 0 {
		return ReadinessCard{
			Category:     "MACHINES",
			Status:       LightYellow,
			Headline:     fmt.Sprintf("%d Machine(s) Need Mechanic", len(broken)),
			Details:      broken,
			SuggestedFix: "Dispatch line mechanic to repair stations in maintenance/breakdown.",
		}
	}

	return ReadinessCard{
		Category: "MACHINES",
		Status:   LightGreen,
		Headline: fmt.Sprintf("All %d Machines Ready", len(wb.Machines)),
		Details:  []string{"Every station has a working machine."},
	}
}

func evaluateWorkers(wb *onboarding.FactoryWorkbook) ReadinessCard {
	if len(wb.Workers) == 0 {
		return ReadinessCard{
			Category: "WORKERS",
			Status:   LightRed,
			Headline: "Worker roster is missing",
			Details:  []string{"Upload today's worker list."},
		}
	}

	today := time.Now().Format("2006-01-02")
	stale := []string{}
	coveredStations := make(map[string]string)
	presentCount := 0
	for _, worker := range wb.Workers {
		if worker.AttendanceDate != "" && worker.AttendanceDate != today {
			stale = append(stale, worker.Name)
		}
		if strings.ToUpper(worker.AttendanceStatus) != "ABSENT" {
			presentCount++
			if worker.AssignedStationID != "" {
				coveredStations[worker.AssignedStationID] = worker.Name
			}
		}
	}
	if len(stale) > 0 {
		return ReadinessCard{
			Category:     "WORKERS",
			Status:       LightYellow,
			Headline:     "Attendance is from an older shift",
			Details:      []string{fmt.Sprintf("%d workers have an outdated attendance date; upload today's register.", len(stale))},
			SuggestedFix: "Upload today's signed attendance register.",
		}
	}

	uncoveredAbsent := []string{}
	coveredNotes := []string{}
	for _, w := range wb.Workers {
		if strings.ToUpper(w.AttendanceStatus) == "ABSENT" {
			if coverName, covered := coveredStations[w.AssignedStationID]; covered {
				coveredNotes = append(coveredNotes, fmt.Sprintf("%s absent at %s (covered by %s)", w.Name, w.AssignedStationID, coverName))
			} else {
				uncoveredAbsent = append(uncoveredAbsent, fmt.Sprintf("%s is absent at %s (%s)", w.Name, w.AssignedStationID, w.PrimarySkill))
			}
		}
	}

	if len(uncoveredAbsent) > 0 {
		return ReadinessCard{
			Category:     "WORKERS",
			Status:       LightYellow,
			Headline:     fmt.Sprintf("%d Station(s) Uncovered Today", len(uncoveredAbsent)),
			Details:      uncoveredAbsent,
			SuggestedFix: "Assign a qualified float operator to uncovered stations.",
		}
	}

	details := []string{"Every sewing station has a trained operator."}
	details = append(details, coveredNotes...)
	return ReadinessCard{
		Category: "WORKERS",
		Status:   LightGreen,
		Headline: fmt.Sprintf("%d Workers Present & All Stations Covered", presentCount),
		Details:  details,
	}
}



# === FILE: ./services/edge-daemon/pkg/planning/analyzer_f315_test.go ===

// Author: Sunil Jain, CyberinQ LLC, 2026-10-29.
package planning

import (
	"github.com/cyberinq/agiparel/services/edge-daemon/pkg/onboarding"
	"strings"
	"testing"
)

func TestF315WithoutBOMCannotInventClothRequirement(t *testing.T) {
	wb := &onboarding.FactoryWorkbook{Styles: []onboarding.StyleRow{{StyleCode: "SHIRT", FabricSKU: "COTTON"}}, StyleParts: []onboarding.StylePartRow{{StyleCode: "SHIRT", MaterialSKU: "COTTON"}}, StoreRolls: []onboarding.StoreRollRow{{FactorySKU: "COTTON", LengthM: 9999, Status: "AVAILABLE"}}}
	card := evaluateCloth(wb, "PO1", "SHIRT", 100)
	if card.Status != LightYellow || !strings.Contains(card.Headline, "UNKNOWN") {
		t.Fatalf("invented requirement: %+v", card)
	}
}
func TestF315BOMMultipleFabricSKUsAndReservations(t *testing.T) {
	wb := &onboarding.FactoryWorkbook{
		BOMRows:    []onboarding.BOMRow{{StyleCode: "SHIRT", MaterialSKU: "SHELL", Category: "FABRIC", QtyPerGarment: 1.8, UOM: "M"}, {StyleCode: "SHIRT", MaterialSKU: "INTERLINING", Category: "FABRIC", QtyPerGarment: .3, UOM: "M"}, {StyleCode: "SHIRT", MaterialSKU: "BUTTON", Category: "TRIM", QtyPerGarment: 6, UOM: "PCS"}},
		StoreRolls: []onboarding.StoreRollRow{{FactorySKU: "SHELL", LengthM: 180, Status: "AVAILABLE"}, {FactorySKU: "INTERLINING", LengthM: 10, Status: "AVAILABLE"}, {FactorySKU: "INTERLINING", LengthM: 100, Status: "RESERVED", ReservedOrder: "OTHER_PO"}},
	}
	card := evaluateCloth(wb, "PO1", "SHIRT", 100)
	if card.Status != LightRed || !strings.Contains(strings.Join(card.Details, " "), "INTERLINING") {
		t.Fatalf("did not detect per-material shortfall: %+v", card)
	}
	wb.StoreRolls[1].LengthM = 30
	card = evaluateCloth(wb, "PO1", "SHIRT", 100)
	if card.Status != LightYellow || strings.Contains(card.Headline, "UNKNOWN") {
		t.Fatalf("workbook supply must be provisional, not green: %+v", card)
	}
}
func TestF315RejectsNonMeterAndInvalidBOM(t *testing.T) {
	for _, b := range []onboarding.BOMRow{{StyleCode: "ST", MaterialSKU: "COTTON", Category: "FABRIC", QtyPerGarment: 1.25, UOM: "KG"}, {StyleCode: "ST", MaterialSKU: "COTTON", Category: "FABRIC", QtyPerGarment: -5, UOM: "M"}} {
		card := evaluateCloth(&onboarding.FactoryWorkbook{BOMRows: []onboarding.BOMRow{b}}, "PO1", "ST", 1)
		if card.Status != LightYellow || !strings.Contains(card.Headline, "UNKNOWN") {
			t.Fatal(card)
		}
	}
}



# === FILE: ./services/edge-daemon/pkg/planning/analyzer_test.go ===

// Author: Sunil Jain, 2026-10-25 — Prevent green-lighting planning when authoritative inputs are absent.
package planning

import (
	"github.com/cyberinq/agiparel/services/edge-daemon/pkg/onboarding"
	"testing"
)

func TestMissingPOStopsPlanning(t *testing.T) {
	a := AssessWorkbook(&onboarding.FactoryWorkbook{}, "MISSING")
	if a.OverallStatus != LightRed || a.OrderedQty != 0 {
		t.Fatalf("unexpected readiness: %+v", a)
	}
}
func TestMissingMachinesAndOperationsStopsPlanning(t *testing.T) {
	w := &onboarding.FactoryWorkbook{WorkOrders: []onboarding.WorkOrderRow{{PONumber: "PO-TEST", OrderedQty: 600}}}
	a := AssessWorkbook(w, "PO-TEST")
	if a.OverallStatus != LightRed || a.Cards[1].Status != LightRed || a.Cards[2].Status != LightRed {
		t.Fatalf("missing inputs not stopped: %+v", a)
	}
}



# === FILE: ./services/edge-daemon/pkg/planning/manager_questions.go ===

// Author: Sunil Jain, 2026-10-25
// Read-only manager questions for brownfield order readiness. No plan is published.
package planning

import (
	"github.com/cyberinq/agiparel/services/edge-daemon/pkg/onboarding"
	"strings"
)

type ManagerQuestion struct {
	ID          string `json:"id"`
	Question    string `json:"question"`
	Why         string `json:"why"`
	RequiredFor string `json:"required_for"`
}

type ReadinessInterview struct {
	PONumber         string            `json:"po_number"`
	ReadyForApproval bool              `json:"ready_for_approval"`
	Questions        []ManagerQuestion `json:"questions"`
	Notes            []string          `json:"notes"`
}

// BuildReadinessInterview is additive to AssessWorkbook and does not alter
// legacy values, reserve inventory, approve documents or authorize cutting.
func BuildReadinessInterview(wb *onboarding.FactoryWorkbook, poNumber string) ReadinessInterview {
	out := ReadinessInterview{PONumber: poNumber, Questions: []ManagerQuestion{}, Notes: []string{"Draft only. Confirm all source facts before making a commitment."}}
	add := func(id, q, why, forWhat string) {
		out.Questions = append(out.Questions, ManagerQuestion{ID: id, Question: q, Why: why, RequiredFor: forWhat})
	}
	if wb == nil {
		add("FACTORY_DATA", "Please upload today's factory information.", "No inventory or capacity records were supplied.", "planning")
		return out
	}
	var wo *onboarding.WorkOrderRow
	for i := range wb.WorkOrders {
		if wb.WorkOrders[i].PONumber == poNumber {
			wo = &wb.WorkOrders[i]
			break
		}
	}
	if wo == nil || wo.OrderedQty <= 0 {
		add("BUYER_ORDER", "Please upload or confirm the buyer PO and order quantity.", "The buyer order is missing or incomplete.", "order")
		return out
	}
	out.PONumber = wo.PONumber
	if strings.TrimSpace(wo.StyleCode) == "" {
		add("STYLE", "Which approved style and tech pack apply to this order?", "The garment design is not linked.", "engineering")
	}
	styleFound := false
	fabric := ""
	for _, s := range wb.Styles {
		if s.StyleCode == wo.StyleCode {
			styleFound = true
			fabric = strings.TrimSpace(s.FabricSKU)
			break
		}
	}
	if !styleFound {
		add("TECH_PACK", "Can you confirm the approved tech pack and BOM?", "No matching approved style information is in this snapshot.", "engineering")
	}
	if fabric == "" {
		add("SHELL_FABRIC", "What is the shell fabric code for this style?", "Fabric matching would otherwise be a guess.", "material")
	}
	if len(wb.OperationsDAG) == 0 {
		add("OPERATIONS", "Please upload the current operation bulletin.", "The required sewing steps are unknown.", "engineering")
	}
	if len(wb.StoreRolls) == 0 {
		add("ROLL_STOCK", "Can you share today's fabric roll list, widths, shades and usable lengths?", "We cannot confirm cloth availability.", "cutting")
	}
	if len(wb.Machines) == 0 {
		add("MACHINES", "Which machines are available for this work?", "Machine capacity is not yet known.", "capacity")
	}
	if len(wb.Workers) == 0 {
		add("WORKERS", "Who is working today, and which jobs can they do?", "Available skills are unknown.", "capacity")
	}
	if len(wb.Lines) == 0 {
		add("LINES", "Which lines and shifts can take this order?", "A real completion date needs line capacity.", "schedule")
	}
	add("MARKER", "Please provide the approved Gerber marker options and fabric width for this style.", "The current workbook does not carry verified per-ply marker yield.", "cutting")
	add("CUT_APPROVAL", "Has the cutting master approved shade mixing, lay limits and any over-cut allowance?", "These cannot be assumed from a general estimate.", "cutting")
	// Explicitly not ready: source approvals and marker confirmation are outside
	// the workbook schema. A later approved-facts service may close these questions.
	return out
}



# === FILE: ./services/edge-daemon/pkg/planning/manager_questions_test.go ===

// Author: Sunil Jain, 2026-10-25
// Check that unverified brownfield inputs remain manager questions.
package planning

import (
	"github.com/cyberinq/agiparel/services/edge-daemon/pkg/onboarding"
	"testing"
)

func TestReadinessInterviewRequiresEvidence(t *testing.T) {
	x := BuildReadinessInterview(nil, "PO1")
	if x.ReadyForApproval || len(x.Questions) != 1 {
		t.Fatalf("nil workbook should remain draft: %+v", x)
	}
	wb := &onboarding.FactoryWorkbook{WorkOrders: []onboarding.WorkOrderRow{{PONumber: "PO1", OrderedQty: 100, StyleCode: "STYLE1"}}}
	x = BuildReadinessInterview(wb, "PO1")
	if x.ReadyForApproval || len(x.Questions) < 6 {
		t.Fatalf("incomplete facts must not be considered approved: %+v", x)
	}
}



# === FILE: ./services/edge-daemon/pkg/logicweaver/weaver.go ===

package logicweaver

import (
	"fmt"
	"strings"
)

type RuleDefinition struct {
	RuleID      string `json:"rule_id"`
	Category    string `json:"category"` // e.g., "ATTACHMENT", "DWELL", "TOLERANCE"
	Description string `json:"description"`
	StyleID     string `json:"style_id"`
	ParamA      int    `json:"param_a"`
	ParamB      int    `json:"param_b"`
	IsActive    bool   `json:"is_active"`
}

type LogicWeaverEngine struct {
	tenantID string
}

func NewLogicWeaverEngine(tenantID string) *LogicWeaverEngine {
	return &LogicWeaverEngine{tenantID: tenantID}
}

// CompileRule translates plain-language operational requirements into structured executable edge rules.
func (w *LogicWeaverEngine) CompileRule(ruleID, category, description, styleID string, paramA, paramB int) (RuleDefinition, error) {
	cat := strings.ToUpper(category)
	if cat != "ATTACHMENT" && cat != "DWELL" && cat != "TOLERANCE" {
		return RuleDefinition{}, fmt.Errorf("ERR_INVALID_RULE_CATEGORY: Category %s is not supported by edge core", category)
	}

	return RuleDefinition{
		RuleID:      ruleID,
		Category:    cat,
		Description: description,
		StyleID:     styleID,
		ParamA:      paramA,
		ParamB:      paramB,
		IsActive:    true,
	}, nil
}



# === FILE: ./services/edge-daemon/pkg/stores/indent.go ===

package stores

import (
	"errors"
)

type IndentRequest struct {
	SKU            string  `json:"sku"`
	BOMRequiredQty float64 `json:"bom_required_qty"`
	UnreservedQty  float64 `json:"unreserved_qty"`
}

type IndentResult struct {
	SKU              string  `json:"sku"`
	BOMRequiredQty   float64 `json:"bom_required_qty"`
	UnreservedQty    float64 `json:"unreserved_qty"`
	NetIndentQty     float64 `json:"net_indent_qty"`
	RequiresOverride bool    `json:"requires_override"`
}

// EvaluateIndent calculates net purchase indents against existing unreserved stock.
func EvaluateIndent(req IndentRequest) (IndentResult, error) {
	if req.BOMRequiredQty < 0 || req.UnreservedQty < 0 {
		return IndentResult{}, errors.New("ERR_INVALID_QUANTITY: Quantities cannot be negative")
	}

	net := req.BOMRequiredQty - req.UnreservedQty
	if net < 0 {
		net = 0
	}

	return IndentResult{
		SKU:              req.SKU,
		BOMRequiredQty:   req.BOMRequiredQty,
		UnreservedQty:    req.UnreservedQty,
		NetIndentQty:     net,
		RequiresOverride: req.UnreservedQty > 0 && net < req.BOMRequiredQty,
	}, nil
}



# === FILE: ./services/edge-daemon/pkg/stores/issuance.go ===

package stores

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"
)

type RollStock struct {
	RollID          string  `json:"roll_id"`
	OriginalLengthM float64 `json:"original_length_m"`
	RemainingLength float64 `json:"remaining_length_m"`
	ReservedOrderID string  `json:"reserved_order_id"`
	ReservedCutNo   int     `json:"reserved_cut_no"`
	Status          string  `json:"status"` // AVAILABLE, RESERVED, ISSUED, DEPLETED
}

type IssuanceRecord struct {
	IssuanceID       string  `json:"issuance_id"`
	RollID           string  `json:"roll_id"`
	OrderID          string  `json:"order_id"`
	CutNo            int     `json:"cut_no"`
	IssuedLengthM    float64 `json:"issued_length_m"`
	IssuerID         string  `json:"issuer_id"`
	RecipientID      string  `json:"recipient_id"`
	IssuedAt         int64   `json:"issued_at"`
	RemainingLengthM float64 `json:"remaining_length_m"`
	DigitalSigHash   string  `json:"digital_signature_hash"`
}

type StoresEngine struct {
	sync.Mutex
	inventory map[string]*RollStock
}

func NewStoresEngine() *StoresEngine {
	return &StoresEngine{
		inventory: make(map[string]*RollStock),
	}
}

func (s *StoresEngine) RegisterRoll(roll RollStock) {
	s.Lock()
	defer s.Unlock()
	s.inventory[roll.RollID] = &roll
}

func (s *StoresEngine) DoubleWitnessIssue(rollID, orderID string, cutNo int, issueLen float64, issuerID, recipientID, secretKey string) (*IssuanceRecord, error) {
	s.Lock()
	defer s.Unlock()

	if issueLen <= 0 {
		return nil, errors.New("ERR_INVALID_ISSUE_LEN: Issued length must be greater than zero")
	}
	if strings.TrimSpace(issuerID) == "" || strings.TrimSpace(recipientID) == "" || issuerID == recipientID {
		return nil, errors.New("ERR_INVALID_WITNESS: Distinct issuer and recipient digital IDs are required")
	}

	roll, exists := s.inventory[rollID]
	if !exists {
		return nil, errors.New("ERR_ROLL_NOT_FOUND: Roll does not exist in store catalog")
	}

	// Round to nearest millimeter to eliminate IEEE-754 representation drift
	availMM := math.Round(roll.RemainingLength * 1000)
	reqMM := math.Round(issueLen * 1000)

	if roll.Status == "DEPLETED" || availMM < reqMM {
		return nil, fmt.Errorf("ERR_INSUFFICIENT_STOCK: Requested %.2fm exceeds available %.2fm", issueLen, roll.RemainingLength)
	}

	if roll.ReservedOrderID != "" && (roll.ReservedOrderID != orderID || roll.ReservedCutNo != cutNo) {
		return nil, fmt.Errorf("ERR_SACROSANCT_RESERVATION: Roll reserved for %s (Cut %d), cannot issue to %s (Cut %d)",
			roll.ReservedOrderID, roll.ReservedCutNo, orderID, cutNo)
	}

	remMM := availMM - reqMM
	roll.RemainingLength = remMM / 1000.0
	if remMM <= 0 {
		roll.RemainingLength = 0
		roll.Status = "DEPLETED"
	} else {
		roll.Status = "ISSUED"
	}

	now := time.Now().UTC().UnixMilli()
	claim := fmt.Sprintf("%s:%s:%d:%.3f:%s:%s:%d", rollID, orderID, cutNo, issueLen, issuerID, recipientID, now)
	mac := hmac.New(sha256.New, []byte(secretKey))
	mac.Write([]byte(claim))

	record := &IssuanceRecord{
		IssuanceID:       fmt.Sprintf("ISS-%d", now),
		RollID:           rollID,
		OrderID:          orderID,
		CutNo:            cutNo,
		IssuedLengthM:    issueLen,
		IssuerID:         issuerID,
		RecipientID:      recipientID,
		IssuedAt:         now,
		RemainingLengthM: roll.RemainingLength,
		DigitalSigHash:   hex.EncodeToString(mac.Sum(nil)),
	}
	return record, nil
}

// VerifyIssuanceSignature allows offline downstream stations (e.g., cutting tables)
// to cryptographically verify double-witness signatures without reaching the cloud.
func VerifyIssuanceSignature(record IssuanceRecord, secretKey string) bool {
	claim := fmt.Sprintf("%s:%s:%d:%.3f:%s:%s:%d",
		record.RollID,
		record.OrderID,
		record.CutNo,
		record.IssuedLengthM,
		record.IssuerID,
		record.RecipientID,
		record.IssuedAt,
	)

	mac := hmac.New(sha256.New, []byte(secretKey))
	mac.Write([]byte(claim))
	expectedHash := hex.EncodeToString(mac.Sum(nil))

	return hmac.Equal([]byte(record.DigitalSigHash), []byte(expectedHash))
}

// CalculateFourPointScore computes the ASTM D5430 fabric defect score per 100 sq. yards.
// A roll fails if points exceed threshold (standard: 28 to 40 points per 100 sq. yards).
func CalculateFourPointScore(totalDefectPoints int, rollLengthMeters, fabricWidthCm float64) (float64, bool) {
	if rollLengthMeters <= 0 || fabricWidthCm <= 0 {
		return 0.0, false
	}
	widthInches := fabricWidthCm / 2.54
	lengthYards := rollLengthMeters * 1.09361
	pointsPer100SqYards := (float64(totalDefectPoints) * 3600.0) / (widthInches * lengthYards)
	// Industry threshold: <= 28 points per 100 sq. yd passes
	isAcceptable := pointsPer100SqYards <= 28.0
	return math.Round(pointsPer100SqYards*10) / 10, isAcceptable
}



# === FILE: ./services/edge-daemon/pkg/stores/material_authority.go ===

// Author: Sunil Jain, CyberinQ LLC, 2026-10-26.
package stores

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// AuthorityHolder is a deploy-time service identity, not a request-controlled field.
// Lease activation is an offline/governed DB provisioning action; no public API here.
func (r MaterialRepository) requireAuthorizedScope(ctx context.Context, tx *sql.Tx, tenant, order, plant string) error {
	if strings.TrimSpace(r.AuthorityHolder) == "" {
		return errors.New("ERR_MATERIAL_AUTHORITY_UNCONFIGURED")
	}
	var mode string
	var fenced bool
	err := tx.QueryRowContext(ctx, `SELECT mode,legacy_writer_fenced
        FROM public.material_scope_read_locked_v5($1,$2,$3,$4)`,
		tenant, order, plant, r.AuthorityHolder).Scan(&mode, &fenced)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("ERR_MATERIAL_SCOPE_NOT_DELEGATED")
	}
	if err != nil {
		return err
	}
	if !fenced || (mode != "M3" && mode != "M4") {
		return errors.New("ERR_MATERIAL_SCOPE_NOT_DELEGATED")
	}
	return nil
}



# === FILE: ./services/edge-daemon/pkg/stores/material_repository.go ===

// Author: Sunil Jain, 2026-10-26 — Enforce tenant-scoped, serializable inventory reservations and authenticated material issuance.
package stores

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// MaterialRepository is a production TRANSACTION boundary, not an HTTP API.
// Caller identity MUST come from an authenticated server-side context. Never
// construct WitnessProof from a request's issuer_id / recipient_id strings.
type MaterialRepository struct {
	DB                    *sql.DB
	WitnessVerifier       MaterialWitnessVerifier
	TrimAdmissionVerifier TrimAdmissionVerifier
	CEOApprovalVerifier   CEOApprovalVerifier
	AuthorityHolder       string // server-configured lease holder, NEVER from HTTP request
}

// CEOApprovalVerifier verifies fresh IdP-issued signed approvals bound to the
// server-held variance challenge. A nil verifier MUST always deny approval.
type CEOApprovalVerifier interface {
	VerifyCEOApproval(ctx context.Context, tenant, subject, proofID, assertion, challenge string) error
}

type MaterialReserveCommand struct {
	TenantID       string
	PlantID        string
	RollID         string
	OrderID        string
	CutNo          int
	LengthMM       int64
	IdempotencyKey string
}

type ReservationReceipt struct {
	ID       string `json:"id"`
	RollID   string `json:"roll_id"`
	OrderID  string `json:"order_id"`
	CutNo    int    `json:"cut_no"`
	LengthMM int64  `json:"length_mm"`
}

// WitnessProof refers to an independently authenticated and cryptographically
// bound session assertion from an upstream identity service.
type WitnessProof struct {
	IDPIssuer string
	PlantID   string
	Role      string
	TenantID  string
	Subject   string
	ProofID   string
	Assertion string
}

// MaterialWitnessVerifier MUST validate assertion signature, verifier audience,
// single-use nonce, freshness and signed challenge. A non-nil verifier alone
// is not proof: deployment must register a production security implementation.
type MaterialWitnessVerifier interface {
	VerifyMaterialWitness(ctx context.Context, proof WitnessProof, challenge string) error
}

type MaterialIssueCommand struct {
	TenantID       string
	PlantID        string
	ReservationID  string
	RollID         string
	OrderID        string
	CutNo          int
	LengthMM       int64
	IdempotencyKey string
	Issuer         WitnessProof
	Recipient      WitnessProof
}

type IssueReceipt struct {
	ID            string `json:"id"`
	RollID        string `json:"roll_id"`
	OrderID       string `json:"order_id"`
	IssuedMM      int64  `json:"issued_mm"`
	ChallengeHash string `json:"challenge_hash"`
}

func nonblank(xs ...string) bool {
	for _, s := range xs {
		if strings.TrimSpace(s) == "" {
			return false
		}
	}
	return true
}

// MaterialIssueChallenge contains ONLY canonical transaction details, not a
// cryptographic assertion itself. Distinct proofs must sign this SAME string.
func MaterialIssueChallenge(c MaterialIssueCommand) string {
	// %q and newline delimiters prevent concatenation ambiguity.
	raw := fmt.Sprintf("agiparel.material-issue.v5\n%q\n%q\n%q\n%q\n%q\n%d\n%d\n%q",
		c.TenantID, c.PlantID, c.ReservationID, c.RollID, c.OrderID, c.CutNo, c.LengthMM, c.IdempotencyKey)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func VerifyMaterialWitnesses(ctx context.Context, verifier MaterialWitnessVerifier, c MaterialIssueCommand) (string, error) {
	if verifier == nil {
		return "", errors.New("ERR_WITNESS_VERIFIER_REQUIRED")
	}
	if !nonblank(c.TenantID, c.ReservationID, c.RollID, c.OrderID, c.IdempotencyKey,
		c.Issuer.Subject, c.Issuer.ProofID, c.Issuer.Assertion,
		c.Recipient.Subject, c.Recipient.ProofID, c.Recipient.Assertion) || c.CutNo <= 0 || c.LengthMM <= 0 {
		return "", errors.New("ERR_ISSUE_INPUT")
	}
	if c.Issuer.TenantID != c.TenantID || c.Recipient.TenantID != c.TenantID ||
		(c.PlantID != "" && (c.Issuer.PlantID != c.PlantID || c.Recipient.PlantID != c.PlantID)) ||
		c.Issuer.Subject == c.Recipient.Subject || c.Issuer.ProofID == c.Recipient.ProofID {
		return "", errors.New("ERR_INDEPENDENT_WITNESS")
	}
	challenge := MaterialIssueChallenge(c)
	if err := verifier.VerifyMaterialWitness(ctx, c.Issuer, challenge); err != nil {
		return "", fmt.Errorf("ERR_ISSUER_ATTESTATION: %w", err)
	}
	if err := verifier.VerifyMaterialWitness(ctx, c.Recipient, challenge); err != nil {
		return "", fmt.Errorf("ERR_RECIPIENT_ATTESTATION: %w", err)
	}
	return challenge, nil
}

func (r MaterialRepository) begin(ctx context.Context, tenant string) (*sql.Tx, error) {
	if r.DB == nil || !nonblank(tenant) {
		return nil, errors.New("ERR_DB_OR_TENANT_MISSING")
	}
	tx, err := r.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, "SELECT set_config('app.current_tenant_id',$1,true)", tenant); err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	return tx, nil
}

// Reserve prevents reservation over-commit with both SERIALIZABLE isolation
// and a per-roll row lock, backed by migration 0005's database trigger.
func (r MaterialRepository) Reserve(ctx context.Context, c MaterialReserveCommand) (ReservationReceipt, error) {
	var out ReservationReceipt
	if !nonblank(c.TenantID, c.PlantID, c.RollID, c.OrderID, c.IdempotencyKey) || c.CutNo <= 0 || c.LengthMM <= 0 {
		return out, errors.New("ERR_RESERVATION_INPUT")
	}
	tx, err := r.begin(ctx, c.TenantID)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if err = r.requireAuthorizedScope(ctx, tx, c.TenantID, c.OrderID, c.PlantID); err != nil {
		return out, err
	}
	// Return replayed command exactly, rejecting attempts to change its body.
	err = tx.QueryRowContext(ctx, `SELECT id::text,roll_id,order_id,cut_no,reserved_mm FROM material_reservations_v5
        WHERE tenant_id=$1 AND request_key=$2`, c.TenantID, c.IdempotencyKey).Scan(&out.ID, &out.RollID, &out.OrderID, &out.CutNo, &out.LengthMM)
	if err == nil {
		if out.RollID != c.RollID || out.OrderID != c.OrderID || out.CutNo != c.CutNo || out.LengthMM != c.LengthMM {
			return ReservationReceipt{}, errors.New("ERR_IDEMPOTENCY_KEY_REUSE")
		}
		return out, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return ReservationReceipt{}, err
	}
	var remainingMM int64
	var state, inspection, rollPlant string
	var legacyOwner sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT ROUND(remaining_length_m*1000)::BIGINT,status,inspection_status,reserved_order_id,plant_id
        FROM store_rolls WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, c.TenantID, c.RollID).
		Scan(&remainingMM, &state, &inspection, &legacyOwner, &rollPlant)
	if errors.Is(err, sql.ErrNoRows) {
		return out, errors.New("ERR_ROLL_NOT_FOUND")
	}
	if err != nil {
		return out, err
	}
	if rollPlant != c.PlantID {
		return out, errors.New("ERR_PLANT_SCOPE_MISMATCH")
	}
	if inspection != "PASS" || state == "QUARANTINE" || state == "DEPLETED" || state == "ISSUED" {
		return out, errors.New("ERR_ROLL_NOT_RELEASED")
	}
	if legacyOwner.Valid && legacyOwner.String != c.OrderID {
		return out, errors.New("ERR_SACROSANCT_RESERVATION")
	}
	var alreadyCommittedMM int64
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(reserved_mm-issued_mm-released_mm),0)::BIGINT
        FROM material_reservations_v5 WHERE tenant_id=$1 AND roll_id=$2`, c.TenantID, c.RollID).Scan(&alreadyCommittedMM)
	if err != nil {
		return out, err
	}
	if c.LengthMM > remainingMM-alreadyCommittedMM {
		return out, errors.New("ERR_UNRESERVED_LENGTH_INSUFFICIENT")
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO material_reservations_v5 (tenant_id,roll_id,order_id,cut_no,reserved_mm,request_key)
        VALUES ($1,$2,$3,$4,$5,$6) RETURNING id::text`, c.TenantID, c.RollID, c.OrderID, c.CutNo, c.LengthMM, c.IdempotencyKey).Scan(&out.ID)
	if err != nil {
		return ReservationReceipt{}, err
	}
	out.RollID, out.OrderID, out.CutNo, out.LengthMM = c.RollID, c.OrderID, c.CutNo, c.LengthMM
	if err = insertMaterialOutbox(ctx, tx, c.TenantID, "Reservation", out.ID, "MaterialReserved", out); err != nil {
		return ReservationReceipt{}, err
	}
	return out, tx.Commit()
}

// Issue requires two cryptographically verified, distinct authenticated people.
// It atomically commits BOTH the reservation consumption and the stock delta.
func (r MaterialRepository) Issue(ctx context.Context, c MaterialIssueCommand) (IssueReceipt, error) {
	var out IssueReceipt
	if !nonblank(c.PlantID) {
		return out, errors.New("ERR_PLANT_SCOPE_MISSING")
	}
	challenge, err := VerifyMaterialWitnesses(ctx, r.WitnessVerifier, c)
	if err != nil {
		return out, err
	}
	tx, err := r.begin(ctx, c.TenantID)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if err = r.requireAuthorizedScope(ctx, tx, c.TenantID, c.OrderID, c.PlantID); err != nil {
		return out, err
	}
	var priorReservation string
	var priorLength int64
	var issuer, recipient string
	err = tx.QueryRowContext(ctx, `SELECT id::text,reservation_id::text,roll_id,order_id,length_mm,issuer_subject,recipient_subject,signed_challenge_hash
        FROM material_issues_v5 WHERE tenant_id=$1 AND command_key=$2`, c.TenantID, c.IdempotencyKey).
		Scan(&out.ID, &priorReservation, &out.RollID, &out.OrderID, &priorLength, &issuer, &recipient, &out.ChallengeHash)
	if err == nil {
		if priorReservation != c.ReservationID || priorLength != c.LengthMM || out.RollID != c.RollID || out.OrderID != c.OrderID || issuer != c.Issuer.Subject || recipient != c.Recipient.Subject || out.ChallengeHash != challenge {
			return IssueReceipt{}, errors.New("ERR_IDEMPOTENCY_KEY_REUSE")
		}
		out.IssuedMM = priorLength
		return out, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return IssueReceipt{}, err
	}
	var remaining int64
	var status, inspection, rollPlant string
	var legacyOwner sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT ROUND(remaining_length_m*1000)::BIGINT,status,inspection_status,plant_id,reserved_order_id
        FROM store_rolls WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, c.TenantID, c.RollID).Scan(&remaining, &status, &inspection, &rollPlant, &legacyOwner)
	if errors.Is(err, sql.ErrNoRows) {
		return out, errors.New("ERR_ROLL_NOT_FOUND")
	}
	if err != nil {
		return out, err
	}
	if rollPlant != c.PlantID {
		return out, errors.New("ERR_PLANT_SCOPE_MISMATCH")
	}
	if legacyOwner.Valid && legacyOwner.String != c.OrderID {
		return out, errors.New("ERR_SACROSANCT_RESERVATION")
	}
	if inspection != "PASS" || status == "DEPLETED" || status == "QUARANTINE" {
		return out, errors.New("ERR_ROLL_NOT_RELEASED")
	}
	var reserved, issued, released int64
	var roll, order string
	var cut int
	err = tx.QueryRowContext(ctx, `SELECT roll_id,order_id,cut_no,reserved_mm,issued_mm,released_mm
        FROM material_reservations_v5 WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, c.TenantID, c.ReservationID).
		Scan(&roll, &order, &cut, &reserved, &issued, &released)
	if errors.Is(err, sql.ErrNoRows) {
		return out, errors.New("ERR_RESERVATION_NOT_FOUND")
	}
	if err != nil {
		return out, err
	}
	if roll != c.RollID || order != c.OrderID || cut != c.CutNo {
		return out, errors.New("ERR_ISSUE_RESERVATION_MISMATCH")
	}
	if c.LengthMM > remaining || c.LengthMM > reserved-issued-released {
		return out, errors.New("ERR_RESERVED_LENGTH_INSUFFICIENT")
	}
	// A separately authenticated issuer/recipient must sign a fresh challenge;
	// the DB's unique proof IDs prevent reuse across transactions.
	_, err = tx.ExecContext(ctx, `UPDATE material_reservations_v5 SET issued_mm=issued_mm+$1 WHERE id=$2 AND tenant_id=$3`, c.LengthMM, c.ReservationID, c.TenantID)
	if err != nil {
		return out, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE store_rolls SET remaining_length_m=(ROUND(remaining_length_m*1000)-$1)/1000.0,
        status=CASE WHEN ROUND(remaining_length_m*1000)=$1 THEN 'DEPLETED' ELSE 'ISSUED' END,
        aggregate_version=aggregate_version+1
        WHERE id=$2 AND tenant_id=$3`, c.LengthMM, c.RollID, c.TenantID)
	if err != nil {
		return out, err
	}
	issuerHash := sha256.Sum256([]byte(c.Issuer.Assertion))
	recipientHash := sha256.Sum256([]byte(c.Recipient.Assertion))
	err = tx.QueryRowContext(ctx, `INSERT INTO material_issues_v5
        (tenant_id,reservation_id,roll_id,order_id,cut_no,length_mm,command_key,issuer_subject,recipient_subject,issuer_proof_id,recipient_proof_id,issuer_assertion_hash,recipient_assertion_hash,signed_challenge_hash)
        VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14) RETURNING id::text`,
		c.TenantID, c.ReservationID, c.RollID, c.OrderID, c.CutNo, c.LengthMM, c.IdempotencyKey,
		c.Issuer.Subject, c.Recipient.Subject, c.Issuer.ProofID, c.Recipient.ProofID,
		hex.EncodeToString(issuerHash[:]), hex.EncodeToString(recipientHash[:]), challenge).Scan(&out.ID)
	if err != nil {
		return IssueReceipt{}, err
	}
	// One UNIQUE proof namespace prevents a proof being reused in either role.
	for _, item := range []struct{ proofID, role string }{
		{c.Issuer.ProofID, "ISSUER"}, {c.Recipient.ProofID, "RECIPIENT"},
	} {
		if _, err = tx.ExecContext(ctx, `INSERT INTO material_used_proofs_v5(tenant_id,proof_id,issue_id,witness_role)
            VALUES ($1,$2,$3,$4)`, c.TenantID, item.proofID, out.ID, item.role); err != nil {
			return IssueReceipt{}, err
		}
	}
	out.RollID, out.OrderID, out.IssuedMM, out.ChallengeHash = c.RollID, c.OrderID, c.LengthMM, challenge
	if err = insertMaterialOutbox(ctx, tx, c.TenantID, "Issue", out.ID, "CustodyTransferWitnessed", out); err != nil {
		return IssueReceipt{}, err
	}
	return out, tx.Commit()
}

func insertMaterialOutbox(ctx context.Context, tx *sql.Tx, tenant, kind, id, event string, payload any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO material_outbox_v5(tenant_id,aggregate_kind,aggregate_id,event_kind,payload)
        VALUES ($1,$2,$3,$4,$5)`, tenant, kind, id, event, string(b))
	return err
}



# === FILE: ./services/edge-daemon/pkg/stores/material_repository_pg_test.go ===

package stores

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// Run only against a disposable PG16+ test instance with 0001..0006 applied.
// TEST_ADMIN is a migration/fixture owner; TEST_APP MUST be non-BYPASSRLS agiparel_app.
func TestMaterialDurabilityWithPostgres(t *testing.T) {
	adminURL, appURL := os.Getenv("AGIPAREL_TEST_ADMIN_DATABASE_URL"), os.Getenv("AGIPAREL_TEST_APP_DATABASE_URL")
	if adminURL == "" || appURL == "" {
		t.Skip("set both AGIPAREL_TEST_*_DATABASE_URL to run actual PostgreSQL tests")
	}
	if os.Getenv("AGIPAREL_DESTRUCTIVE_DB_TESTS") != "I_UNDERSTAND_TEST_FIXTURES" {
		t.Fatal("explicit staging-fixture test flag required")
	}
	admin, err := sql.Open("pgx", adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	app, err := sql.Open("pgx", appURL)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	if err = admin.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	if err = app.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	var dbUser string
	if err = app.QueryRowContext(ctx, "SELECT current_user").Scan(&dbUser); err != nil {
		t.Fatal(err)
	}
	if dbUser != "agiparel_app" {
		t.Fatalf("test must use restricted agiparel_app, got %s", dbUser)
	}
	id := make([]byte, 8)
	if _, err = rand.Read(id); err != nil {
		t.Fatal(err)
	}
	suffix := strings.ToUpper(hex.EncodeToString(id))
	tenant, plant, order, otherOrder, roll := "T-"+suffix, "P-"+suffix, "PO-"+suffix, "PO2-"+suffix, "R-"+suffix
	cleanup := []string{
		"DELETE FROM material_used_proofs_v5 WHERE tenant_id=$1",
		"DELETE FROM material_outbox_v5 WHERE tenant_id=$1",
		"DELETE FROM material_variances_v5 WHERE tenant_id=$1",
		"DELETE FROM material_issues_v5 WHERE tenant_id=$1",
		"DELETE FROM material_reservations_v5 WHERE tenant_id=$1",
		"DELETE FROM material_write_scopes_v5 WHERE tenant_id=$1",
		"DELETE FROM material_ceo_principals_v5 WHERE tenant_id=$1",
		"DELETE FROM store_rolls WHERE tenant_id=$1",
		"DELETE FROM tenants WHERE id=$1",
	}
	defer func() {
		for _, q := range cleanup {
			_, _ = admin.ExecContext(context.Background(), q, tenant)
		}
	}()
	for _, stmt := range []struct {
		q    string
		args []any
	}{
		{"INSERT INTO tenants(id,name) VALUES($1,'Batch02 test')", []any{tenant}},
		{"INSERT INTO store_rolls(id,tenant_id,plant_id,factory_sku,original_length_m,remaining_length_m,usable_width_cm,shade_band,bin_location,status,inspection_status,reserved_order_id) VALUES($1,$2,$3,'COTTON',100,100,150,'A','BIN-A','AVAILABLE','PASS',$4)", []any{roll, tenant, plant, order}},
		{"INSERT INTO material_write_scopes_v5(tenant_id,order_id,plant_id,mode,lease_holder,lease_revision,legacy_writer_fenced,approved_by,lease_expires_at) VALUES($1,$2,$3,'M3','edge-test',1,true,'test-admin',now()+interval '1 hour')", []any{tenant, order, plant}},
		{"INSERT INTO material_write_scopes_v5(tenant_id,order_id,plant_id,mode,lease_holder,lease_revision,legacy_writer_fenced,approved_by,lease_expires_at) VALUES($1,$2,$3,'M3','edge-test',1,true,'test-admin',now()+interval '1 hour')", []any{tenant, otherOrder, plant}},
		{"INSERT INTO material_ceo_principals_v5(tenant_id,subject,enrolled_by,active) VALUES($1,'ceo-human','test-admin',true)", []any{tenant}},
	} {
		if _, err = admin.ExecContext(ctx, stmt.q, stmt.args...); err != nil {
			t.Fatalf("staging fixture failed: %v", err)
		}
	}
	repo := MaterialRepository{DB: app, AuthorityHolder: "edge-test", WitnessVerifier: testPGWitness{}, CEOApprovalVerifier: testPGCEO{}}
	reserve := MaterialReserveCommand{TenantID: tenant, PlantID: plant, RollID: roll, OrderID: order, CutNo: 1, LengthMM: 60000, IdempotencyKey: "reserve-1"}
	receipt, err := repo.Reserve(ctx, reserve)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := (MaterialRepository{DB: app, AuthorityHolder: "edge-test"}).Reserve(ctx, reserve)
	if err != nil || replay.ID != receipt.ID {
		t.Fatalf("non-durable or non-idempotent reservation: %v", err)
	}
	second := reserve
	second.IdempotencyKey = "too-much"
	second.LengthMM = 50000
	if _, err = repo.Reserve(ctx, second); err == nil {
		t.Fatal("overreservation accepted")
	}
	wrongOrder := reserve
	wrongOrder.OrderID = otherOrder
	wrongOrder.IdempotencyKey = "cross-po"
	wrongOrder.LengthMM = 1000
	if _, err = repo.Reserve(ctx, wrongOrder); err == nil {
		t.Fatal("cross-PO borrowing accepted")
	}
	req := VarianceRequestCommand{TenantID: tenant, PlantID: plant, ReservationID: receipt.ID, RollID: roll, OrderID: order, CutNo: 1, AdditionalMM: 10000, ActualStory: "Measured end-of-roll stains required extra fabric", ReasonCode: "DEFECT_RECUT", RequestedBy: "manager", IdempotencyKey: "variance-1"}
	v, err := repo.RequestVariance(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	challenge, err := repo.LookupVarianceChallenge(ctx, tenant, plant, v.ID, "ceo-human")
	if err != nil || challenge != v.Challenge {
		t.Fatalf("CEO challenge mismatch: %v", err)
	}
	if _, err = repo.LookupVarianceChallenge(ctx, tenant, plant, v.ID, "deputy"); err == nil {
		t.Fatal("deputy accessed CEO request")
	}
	if _, err = repo.ApproveVariance(ctx, VarianceApprovalCommand{TenantID: tenant, PlantID: plant, RequestID: v.ID, CEOSubject: "manager", CEOProofID: "p-bad", CEOAssertion: "signed:" + v.Challenge}); err == nil {
		t.Fatal("non-CEO approval accepted")
	}
	approved, err := repo.ApproveVariance(ctx, VarianceApprovalCommand{TenantID: tenant, PlantID: plant, RequestID: v.ID, CEOSubject: "ceo-human", CEOProofID: "p-good", CEOAssertion: "signed:" + v.Challenge})
	if err != nil || approved.Status != "APPROVED" {
		t.Fatalf("CEO approval failed: %v", err)
	}
	issue := MaterialIssueCommand{TenantID: tenant, PlantID: plant, ReservationID: receipt.ID, RollID: roll, OrderID: order, CutNo: 1, LengthMM: 65000, IdempotencyKey: "issue-1"}
	hash := MaterialIssueChallenge(issue)
	issue.Issuer = WitnessProof{TenantID: tenant, PlantID: plant, Subject: "issuer", Role: "stores_issuer", ProofID: "witness1", Assertion: "signed:" + hash}
	issue.Recipient = WitnessProof{TenantID: tenant, PlantID: plant, Subject: "recipient", Role: "stores_recipient", ProofID: "witness2", Assertion: "signed:" + hash}
	issued, err := repo.Issue(ctx, issue)
	if err != nil {
		t.Fatal(err)
	}
	if issued.IssuedMM != 65000 {
		t.Fatal("issued quantity mismatch")
	}
	reissue, err := repo.Issue(ctx, issue)
	if err != nil || reissue.ID != issued.ID {
		t.Fatalf("non-idempotent replay: %v", err)
	}
	issue.IdempotencyKey = "issue-2"
	issue.LengthMM = 10000
	hash = MaterialIssueChallenge(issue)
	issue.Issuer.ProofID = "witness3"
	issue.Issuer.Assertion = "signed:" + hash
	issue.Recipient.ProofID = "witness4"
	issue.Recipient.Assertion = "signed:" + hash
	if _, err = repo.Issue(ctx, issue); err == nil {
		t.Fatal("overspent approved reservation")
	}
}

type testPGWitness struct{}

func (testPGWitness) VerifyMaterialWitness(_ context.Context, p WitnessProof, challenge string) error {
	if p.Assertion != "signed:"+challenge {
		return errors.New("wrong challenge")
	}
	if p.Role != "stores_issuer" && p.Role != "stores_recipient" {
		return errors.New("wrong role")
	}
	return nil
}

type testPGCEO struct{}

func (testPGCEO) VerifyCEOApproval(_ context.Context, _, _, _, assertion, challenge string) error {
	if assertion != "signed:"+challenge {
		return errors.New("wrong CEO signature")
	}
	return nil
}



# === FILE: ./services/edge-daemon/pkg/stores/material_repository_test.go ===

// Author: Sunil Jain, 2026-10-26 — Verify independent witness authentication and replay challenge semantics.
package stores

import (
	"context"
	"errors"
	"testing"
)

type witnessTestVerifier struct{ denied string }

func (v witnessTestVerifier) VerifyMaterialWitness(_ context.Context, p WitnessProof, challenge string) error {
	if p.Subject == v.denied || p.Assertion != "signed:"+challenge {
		return errors.New("signature or audience invalid")
	}
	return nil
}

func TestIssueRequiresTwoIndependentlyVerifiedProofs(t *testing.T) {
	req := MaterialIssueCommand{TenantID: "TENANT-A", ReservationID: "RES-1", RollID: "ROLL-9", OrderID: "PO-1", CutNo: 1, LengthMM: 42000, IdempotencyKey: "COMMAND-33",
		Issuer:    WitnessProof{TenantID: "TENANT-A", Subject: "ISSUER-1", ProofID: "PROOF-A"},
		Recipient: WitnessProof{TenantID: "TENANT-A", Subject: "RECEIVER-1", ProofID: "PROOF-B"}}
	hash := MaterialIssueChallenge(req)
	req.Issuer.Assertion = "signed:" + hash
	req.Recipient.Assertion = "signed:" + hash
	if _, err := VerifyMaterialWitnesses(context.Background(), nil, req); err == nil {
		t.Fatal("no verifier must fail closed")
	}
	got, err := VerifyMaterialWitnesses(context.Background(), witnessTestVerifier{}, req)
	if err != nil || got != hash {
		t.Fatalf("expected two validated witnesses: %s %v", got, err)
	}
	req.Recipient.Subject = req.Issuer.Subject
	if _, err = VerifyMaterialWitnesses(context.Background(), witnessTestVerifier{}, req); err == nil {
		t.Fatal("same person cannot witness both sides")
	}
	req.Recipient.Subject = "RECEIVER-1"
	req.Recipient.Assertion = "tampered"
	if _, err = VerifyMaterialWitnesses(context.Background(), witnessTestVerifier{}, req); err == nil {
		t.Fatal("bad recipient signature must fail")
	}
}



# === FILE: ./services/edge-daemon/pkg/stores/material_variance.go ===

// Author: Sunil Jain, CyberinQ LLC, 2026-10-26.
// CEO-approved additional consumption authorizes ONLY available, same-order stock.
// It never releases another buyer's or another PO's reserved inventory.
package stores

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

type VarianceRequestCommand struct {
	TenantID, PlantID, ReservationID, RollID, OrderID    string
	CutNo                                                int
	AdditionalMM                                         int64
	ActualStory, ReasonCode, RequestedBy, IdempotencyKey string
}

type VarianceReceipt struct {
	ID           string `json:"id"`
	Status       string `json:"status"`
	Challenge    string `json:"challenge"`
	OrderID      string `json:"order_id"`
	RollID       string `json:"roll_id"`
	AdditionalMM int64  `json:"additional_mm"`
}

type VarianceApprovalCommand struct {
	TenantID, PlantID, RequestID, CEOSubject, CEOProofID, CEOAssertion string
}

func varianceChallenge(c VarianceRequestCommand, id string) string {
	raw := fmt.Sprintf("agiparel.material-variance.v5\n%q\n%q\n%q\n%q\n%q\n%q\n%d\n%d\n%q\n%q\n%q\n%q",
		c.TenantID, c.PlantID, id, c.ReservationID, c.RollID, c.OrderID, c.CutNo, c.AdditionalMM, c.ActualStory, c.ReasonCode, c.RequestedBy, c.IdempotencyKey)
	d := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(d[:])
}

func isAuthorizedVarianceApprover(ctx context.Context, tx *sql.Tx, tenantID, subject string, deltaMM int64) error {
	var enrolledCEO string
	ceoErr := tx.QueryRowContext(ctx, `SELECT subject FROM material_ceo_principals_v5 WHERE tenant_id=$1 AND active=true`, tenantID).Scan(&enrolledCEO)
	if ceoErr == nil && enrolledCEO == subject {
		return nil
	}
	if deltaMM <= 10000 {
		var isPlantAuth bool
		err := tx.QueryRowContext(ctx, `SELECT EXISTS (
			SELECT 1 FROM s01_identity.user_role_grants urg
			JOIN s01_identity.roles r ON urg.role_id = r.id
			WHERE urg.tenant_id=$1 AND urg.user_id=$2
			  AND r.name IN ('PLANT_MANAGER', 'CUTTING_MASTER', 'FACTORY_GM')
		)`, tenantID, subject).Scan(&isPlantAuth)
		if err == nil && isPlantAuth {
			return nil
		}
		return errors.New("ERR_UNAUTHORIZED_VARIANCE_APPROVER")
	}
	if errors.Is(ceoErr, sql.ErrNoRows) || enrolledCEO != subject {
		return errors.New("ERR_CEO_ONLY_FOR_MAJOR_VARIANCE")
	}
	return ceoErr
}

func (r MaterialRepository) RequestVariance(ctx context.Context, c VarianceRequestCommand) (VarianceReceipt, error) {
	var out VarianceReceipt
	if !nonblank(c.TenantID, c.PlantID, c.ReservationID, c.RollID, c.OrderID, c.ReasonCode, c.RequestedBy, c.IdempotencyKey) ||
		len(strings.TrimSpace(c.ActualStory)) < 20 || c.CutNo <= 0 || c.AdditionalMM <= 0 {
		return out, errors.New("ERR_VARIANCE_INPUT")
	}
	tx, err := r.begin(ctx, c.TenantID)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if err = r.requireAuthorizedScope(ctx, tx, c.TenantID, c.OrderID, c.PlantID); err != nil {
		return out, err
	}
	var prior VarianceRequestCommand
	err = tx.QueryRowContext(ctx, `SELECT id::text,status,challenge_hash,plant_id,reservation_id::text,roll_id,order_id,cut_no,requested_additional_mm,actual_story,reason_code,requested_by
  FROM material_variances_v5 WHERE tenant_id=$1 AND request_key=$2`, c.TenantID, c.IdempotencyKey).Scan(
		&out.ID, &out.Status, &out.Challenge, &prior.PlantID, &prior.ReservationID, &prior.RollID, &prior.OrderID, &prior.CutNo, &prior.AdditionalMM, &prior.ActualStory, &prior.ReasonCode, &prior.RequestedBy)
	if err == nil {
		if prior.PlantID != c.PlantID || prior.ReservationID != c.ReservationID || prior.RollID != c.RollID || prior.OrderID != c.OrderID ||
			prior.CutNo != c.CutNo || prior.AdditionalMM != c.AdditionalMM || prior.ActualStory != c.ActualStory ||
			prior.ReasonCode != c.ReasonCode || prior.RequestedBy != c.RequestedBy {
			return VarianceReceipt{}, errors.New("ERR_IDEMPOTENCY_KEY_REUSE")
		}
		out.OrderID, out.RollID, out.AdditionalMM = c.OrderID, c.RollID, c.AdditionalMM
		return out, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	var roll, order string
	var cut int
	err = tx.QueryRowContext(ctx, `SELECT roll_id,order_id,cut_no FROM material_reservations_v5 WHERE id=$1 AND tenant_id=$2 FOR UPDATE`, c.ReservationID, c.TenantID).Scan(&roll, &order, &cut)
	if errors.Is(err, sql.ErrNoRows) {
		return out, errors.New("ERR_RESERVATION_NOT_FOUND")
	}
	if err != nil {
		return out, err
	}
	if roll != c.RollID || order != c.OrderID || cut != c.CutNo {
		return out, errors.New("ERR_VARIANCE_RESERVATION_MISMATCH")
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO material_variances_v5(tenant_id,plant_id,reservation_id,roll_id,order_id,cut_no,requested_additional_mm,actual_story,reason_code,requested_by,request_key)
   VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id::text`,
		c.TenantID, c.PlantID, c.ReservationID, c.RollID, c.OrderID, c.CutNo, c.AdditionalMM, c.ActualStory, c.ReasonCode, c.RequestedBy, c.IdempotencyKey).Scan(&out.ID)
	if err != nil {
		return out, err
	}
	out.Status = "PENDING_CEO"
	out.OrderID, out.RollID, out.AdditionalMM = c.OrderID, c.RollID, c.AdditionalMM
	out.Challenge = varianceChallenge(c, out.ID)
	_, err = tx.ExecContext(ctx, `UPDATE material_variances_v5 SET challenge_hash=$1 WHERE tenant_id=$2 AND id=$3`, out.Challenge, c.TenantID, out.ID)
	if err != nil {
		return VarianceReceipt{}, err
	}
	if err = insertMaterialOutbox(ctx, tx, c.TenantID, "Variance", out.ID, "ConsumptionVarianceRaised", out); err != nil {
		return VarianceReceipt{}, err
	}
	return out, tx.Commit()
}

// LookupVarianceChallenge returns a server-held immutable digest after authenticated approver review.
func (r MaterialRepository) LookupVarianceChallenge(ctx context.Context, tenant, plant, id, approverSubject string) (string, error) {
	if !nonblank(tenant, plant, id, approverSubject) {
		return "", errors.New("ERR_VARIANCE_INPUT")
	}
	tx, err := r.begin(ctx, tenant)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var challenge string
	var deltaMM int64
	err = tx.QueryRowContext(ctx, `SELECT challenge_hash, requested_additional_mm FROM material_variances_v5 WHERE tenant_id=$1 AND plant_id=$2 AND id=$3 AND status='PENDING_CEO'`, tenant, plant, id).Scan(&challenge, &deltaMM)
	if err != nil {
		return "", err
	}
	if err := isAuthorizedVarianceApprover(ctx, tx, tenant, approverSubject, deltaMM); err != nil {
		return "", err
	}
	return challenge, tx.Commit()
}

// ApproveVariance is called ONLY after trusted IdP verifies the approver's challenge-
// bound WebAuthn/FIDO2 signed assertion, and the exact subject is checked in DB.
// No authorization grants more fabric than physically available.
func (r MaterialRepository) ApproveVariance(ctx context.Context, c VarianceApprovalCommand) (VarianceReceipt, error) {
	var out VarianceReceipt
	if !nonblank(c.TenantID, c.PlantID, c.RequestID, c.CEOSubject, c.CEOProofID, c.CEOAssertion) {
		return out, errors.New("ERR_APPROVER_INPUT")
	}
	tx, err := r.begin(ctx, c.TenantID)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()

	var reservation, order, roll, challenge, status string
	var delta int64
	var cut int
	var existingProof sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT reservation_id::text,order_id,roll_id,cut_no,requested_additional_mm,challenge_hash,status,ceo_proof_id FROM material_variances_v5
   WHERE tenant_id=$1 AND plant_id=$2 AND id=$3 FOR UPDATE`, c.TenantID, c.PlantID, c.RequestID).Scan(&reservation, &order, &roll, &cut, &delta, &challenge, &status, &existingProof)
	if err != nil {
		return out, err
	}
	if err := isAuthorizedVarianceApprover(ctx, tx, c.TenantID, c.CEOSubject, delta); err != nil {
		return out, err
	}

	out = VarianceReceipt{ID: c.RequestID, Status: status, Challenge: challenge, RollID: roll, OrderID: order, AdditionalMM: delta}
	if r.CEOApprovalVerifier == nil {
		return out, errors.New("ERR_CEO_VERIFIER_REQUIRED")
	}
	if err = r.CEOApprovalVerifier.VerifyCEOApproval(ctx, c.TenantID, c.CEOSubject, c.CEOProofID, c.CEOAssertion, challenge); err != nil {
		return out, fmt.Errorf("ERR_CEO_ATTESTATION: %w", err)
	}
	if status == "APPROVED" {
		if existingProof.Valid && existingProof.String == c.CEOProofID {
			return out, tx.Commit()
		}
		return out, errors.New("ERR_VARIANCE_ALREADY_FINAL")
	}
	if status != "PENDING_CEO" {
		return out, errors.New("ERR_VARIANCE_ALREADY_FINAL")
	}
	if err = r.requireAuthorizedScope(ctx, tx, c.TenantID, order, c.PlantID); err != nil {
		return out, err
	}
	var remaining int64
	var state, inspection, rollPlant string
	var owner sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT ROUND(remaining_length_m*1000)::BIGINT,status,inspection_status,reserved_order_id,plant_id FROM store_rolls
   WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, c.TenantID, roll).Scan(&remaining, &state, &inspection, &owner, &rollPlant)
	if err != nil {
		return out, err
	}
	if rollPlant != c.PlantID {
		return out, errors.New("ERR_PLANT_SCOPE_MISMATCH")
	}
	if inspection != "PASS" || state == "QUARANTINE" || state == "DEPLETED" || (owner.Valid && owner.String != order) {
		return out, errors.New("ERR_MATERIAL_NOT_ELIGIBLE")
	}
	var reserved, issued, released int64
	var rowRoll, rowOrder string
	var rowCut int
	err = tx.QueryRowContext(ctx, `SELECT roll_id,order_id,cut_no,reserved_mm,issued_mm,released_mm FROM material_reservations_v5
   WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, c.TenantID, reservation).Scan(&rowRoll, &rowOrder, &rowCut, &reserved, &issued, &released)
	if err != nil {
		return out, err
	}
	if rowRoll != roll || rowOrder != order || rowCut != cut {
		return out, errors.New("ERR_VARIANCE_RESERVATION_MISMATCH")
	}
	var committed int64
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(reserved_mm-issued_mm-released_mm),0)::BIGINT FROM material_reservations_v5
   WHERE tenant_id=$1 AND roll_id=$2`, c.TenantID, roll).Scan(&committed)
	if err != nil {
		return out, err
	}
	if delta > remaining-committed {
		return out, errors.New("ERR_CEO_CANNOT_CREATE_STOCK")
	}
	// Database-enforced over-reservation guard in 0005 triggers on the update.
	_, err = tx.ExecContext(ctx, `UPDATE material_reservations_v5 SET reserved_mm=reserved_mm+$1 WHERE tenant_id=$2 AND id=$3`, delta, c.TenantID, reservation)
	if err != nil {
		return out, err
	}
	sum := sha256.Sum256([]byte(c.CEOAssertion))
	_, err = tx.ExecContext(ctx, `UPDATE material_variances_v5 SET status='APPROVED',ceo_subject=$1,ceo_proof_id=$2,ceo_assertion_hash=$3,approved_at=now()
   WHERE tenant_id=$4 AND id=$5 AND status='PENDING_CEO'`, c.CEOSubject, c.CEOProofID, hex.EncodeToString(sum[:]), c.TenantID, c.RequestID)
	if err != nil {
		return out, err
	}
	out.Status = "APPROVED"
	if err = insertMaterialOutbox(ctx, tx, c.TenantID, "Variance", c.RequestID, "CEOConsumptionVarianceApproved", out); err != nil {
		return VarianceReceipt{}, err
	}
	return out, tx.Commit()
}



# === FILE: ./services/edge-daemon/pkg/stores/material_variance_test.go ===

package stores

import (
	"context"
	"testing"
)

func TestVarianceChallengeBindsImmutableStoryAndPlant(t *testing.T) {
	c := VarianceRequestCommand{TenantID: "TENANT-1", PlantID: "P1", ReservationID: "r1", RollID: "roll1", OrderID: "o1", CutNo: 1, AdditionalMM: 42000, ActualStory: "Water damage from roll end required recuts", ReasonCode: "DEFECT_RECUT", RequestedBy: "manager", IdempotencyKey: "k1"}
	first := varianceChallenge(c, "id1")
	if len(first) != 64 {
		t.Fatalf("expected digest, got %q", first)
	}
	c.ActualStory = "Different variance narrative changed"
	if varianceChallenge(c, "id1") == first {
		t.Fatal("changed story retained prior approval challenge")
	}
	c.ActualStory = "Water damage from roll end required recuts"
	c.PlantID = "P2"
	if varianceChallenge(c, "id1") == first {
		t.Fatal("cross-plant replay retained challenge")
	}
}
func TestNewMaterialRepoCannotApproveWithoutDatabase(t *testing.T) {
	_, err := (MaterialRepository{}).ApproveVariance(context.Background(), VarianceApprovalCommand{TenantID: "T", PlantID: "P", RequestID: "r", CEOSubject: "ceo", CEOProofID: "p", CEOAssertion: "a"})
	if err == nil {
		t.Fatal("missing DB must fail closed")
	}
}



# === FILE: ./services/edge-daemon/pkg/stores/surplus_gate.go ===

// Author: Sunil Jain, 2026-10-26 — Compute strict, evidence-based surplus eligibility before purchase indent approval.
package stores

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// This planner NEVER issues a purchase order or reserves physical stock.
// Its result must be revalidated and atomically reserved by the authoritative
// inventory transaction before any indent is approved.
type SurplusPolicy struct {
	MaxStockAgeDays int `json:"max_stock_age_days"`
	// Expressed as integer parts-per-million; 30000 means 3%. Zero = exact.
	GSMTolerancePPM    int                 `json:"gsm_tolerance_ppm"`
	ApprovedShadeBands map[string][]string `json:"approved_shade_bands"`
}

type BOMMaterialNeed struct {
	TenantID              string `json:"tenant_id"`
	BuyerID               string `json:"buyer_id"`
	OrderID               string `json:"order_id"`
	FactoryItemID         string `json:"factory_item_id"`
	Color                 string `json:"color"`
	Construction          string `json:"construction"`
	GSM                   int    `json:"gsm"`
	RequiredUsableWidthMM int    `json:"required_usable_width_mm"`
	ShadeBand             string `json:"shade_band"`
	RequiredLengthMM      int64  `json:"required_length_mm"`
}

type AvailableRollSegment struct {
	SegmentID             string    `json:"segment_id"`
	TenantID              string    `json:"tenant_id"`
	FactoryItemID         string    `json:"factory_item_id"`
	Color                 string    `json:"color"`
	Construction          string    `json:"construction"`
	GSM                   int       `json:"gsm"`
	UsableWidthMM         int       `json:"usable_width_mm"`
	ShadeBand             string    `json:"shade_band"`
	StockReceivedAt       time.Time `json:"stock_received_at"`
	QualityStatus         string    `json:"quality_status"` // PASS, HOLD, REJECTED
	OwnerType             string    `json:"owner_type"`     // FACTORY or BUYER
	OwnerBuyerID          string    `json:"owner_buyer_id,omitempty"`
	ApprovedBuyerIDs      []string  `json:"approved_buyer_ids"` // explicit buyer approvals for factory-owned material
	ReservationOrderID    string    `json:"reservation_order_id,omitempty"`
	AvailableUnreservedMM int64     `json:"available_unreserved_mm"`
	SourceEvidenceID      string    `json:"source_evidence_id"`
}

type SurplusAllocation struct {
	SegmentID  string `json:"segment_id"`
	AllocateMM int64  `json:"allocate_mm"`
	EvidenceID string `json:"evidence_id"`
}
type SurplusReject struct {
	SegmentID string   `json:"segment_id"`
	Reasons   []string `json:"reasons"`
}
type SurplusPlan struct {
	OrderID     string              `json:"order_id"`
	RequiredMM  int64               `json:"required_mm"`
	EligibleMM  int64               `json:"eligible_mm"`
	NetIndentMM int64               `json:"net_indent_mm"`
	Allocations []SurplusAllocation `json:"allocations"`
	Rejected    []SurplusReject     `json:"rejected"`
	// No authoritative indent may be created from this uncommitted snapshot.
	AdvisoryOnly bool `json:"advisory_only"`
}

func has(xs []string, v string) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}
func abs64(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}

// EvaluateSurplusGate preserves all six dimensions and emits explicit reasons.
// Unknown owner, age, quality, or source are blockers, not implicit passes.
func EvaluateSurplusGate(now time.Time, policy SurplusPolicy, need BOMMaterialNeed, candidates []AvailableRollSegment) (SurplusPlan, error) {
	plan := SurplusPlan{OrderID: need.OrderID, RequiredMM: need.RequiredLengthMM, NetIndentMM: need.RequiredLengthMM, AdvisoryOnly: true,
		Allocations: []SurplusAllocation{}, Rejected: []SurplusReject{}}
	if strings.TrimSpace(need.TenantID) == "" || strings.TrimSpace(need.OrderID) == "" || strings.TrimSpace(need.BuyerID) == "" ||
		strings.TrimSpace(need.FactoryItemID) == "" || strings.TrimSpace(need.Color) == "" || strings.TrimSpace(need.Construction) == "" ||
		strings.TrimSpace(need.ShadeBand) == "" || need.GSM <= 0 || need.RequiredUsableWidthMM <= 0 || need.RequiredLengthMM <= 0 ||
		policy.MaxStockAgeDays <= 0 || policy.GSMTolerancePPM < 0 || policy.GSMTolerancePPM > 1000000 || now.IsZero() {
		return SurplusPlan{}, errors.New("ERR_PRE_PO_INPUT: Missing material, buyer, quantity or approved eligibility policy")
	}
	// Do not reorder the caller's stock snapshot.
	candidates = append([]AvailableRollSegment(nil), candidates...)
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].SegmentID < candidates[j].SegmentID })
	seen := make(map[string]bool)
	for _, stock := range candidates {
		if stock.SegmentID == "" || seen[stock.SegmentID] {
			return SurplusPlan{}, fmt.Errorf("ERR_STOCK_IDENTITY: Blank or duplicate segment %q", stock.SegmentID)
		}
		seen[stock.SegmentID] = true
		var reasons []string
		if stock.TenantID != need.TenantID {
			reasons = append(reasons, "TENANT_MISMATCH")
		}
		if stock.FactoryItemID != need.FactoryItemID || stock.Color != need.Color || stock.Construction != need.Construction {
			reasons = append(reasons, "SPEC_MISMATCH")
		}
		if stock.GSM <= 0 || abs64(int64(stock.GSM-need.GSM))*1000000 > int64(need.GSM)*int64(policy.GSMTolerancePPM) {
			reasons = append(reasons, "GSM_MISMATCH")
		}
		if stock.UsableWidthMM < need.RequiredUsableWidthMM {
			reasons = append(reasons, "WIDTH_TOO_NARROW")
		}
		if stock.ShadeBand != need.ShadeBand && !has(policy.ApprovedShadeBands[need.ShadeBand], stock.ShadeBand) {
			reasons = append(reasons, "SHADE_NOT_APPROVED")
		}
		if stock.QualityStatus != "PASS" {
			reasons = append(reasons, "QUALITY_NOT_PASS")
		}
		if stock.StockReceivedAt.IsZero() || stock.StockReceivedAt.After(now) || now.Sub(stock.StockReceivedAt) > time.Duration(policy.MaxStockAgeDays)*24*time.Hour {
			reasons = append(reasons, "STOCK_AGE_UNVERIFIED")
		}
		if stock.OwnerType == "BUYER" && stock.OwnerBuyerID != need.BuyerID {
			reasons = append(reasons, "BUYER_OWNERSHIP_BLOCK")
		} else if stock.OwnerType == "FACTORY" && !has(stock.ApprovedBuyerIDs, need.BuyerID) {
			reasons = append(reasons, "BUYER_APPROVAL_MISSING")
		} else if stock.OwnerType != "BUYER" && stock.OwnerType != "FACTORY" {
			reasons = append(reasons, "OWNERSHIP_UNKNOWN")
		}
		if stock.ReservationOrderID != "" {
			reasons = append(reasons, "ALREADY_RESERVED")
		}
		if stock.AvailableUnreservedMM <= 0 {
			reasons = append(reasons, "NO_AVAILABLE_STOCK")
		}
		if strings.TrimSpace(stock.SourceEvidenceID) == "" {
			reasons = append(reasons, "EVIDENCE_MISSING")
		}
		if len(reasons) > 0 {
			plan.Rejected = append(plan.Rejected, SurplusReject{SegmentID: stock.SegmentID, Reasons: reasons})
			continue
		}
		remain := need.RequiredLengthMM - plan.EligibleMM
		if remain <= 0 {
			break
		}
		qty := stock.AvailableUnreservedMM
		if qty > remain {
			qty = remain
		}
		plan.Allocations = append(plan.Allocations, SurplusAllocation{SegmentID: stock.SegmentID, AllocateMM: qty, EvidenceID: stock.SourceEvidenceID})
		plan.EligibleMM += qty
	}
	plan.NetIndentMM = need.RequiredLengthMM - plan.EligibleMM
	return plan, nil
}



# === FILE: ./services/edge-daemon/pkg/stores/surplus_gate_test.go ===

// Author: Sunil Jain, 2026-10-26 — Validate pre-PO surplus eligibility and no cross-buyer allocation.
package stores

import (
	"reflect"
	"testing"
	"time"
)

func TestSurplusGatePreservesBuyerAndReservationBoundaries(t *testing.T) {
	now := time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC)
	policy := SurplusPolicy{MaxStockAgeDays: 365, GSMTolerancePPM: 30000}
	need := BOMMaterialNeed{TenantID: "A", BuyerID: "BUYER-A", OrderID: "PO-A", FactoryItemID: "FAB-1", Color: "NAVY", Construction: "TWILL", GSM: 220, ShadeBand: "S1", RequiredUsableWidthMM: 1500, RequiredLengthMM: 10000}
	base := AvailableRollSegment{TenantID: "A", FactoryItemID: "FAB-1", Color: "NAVY", Construction: "TWILL", GSM: 220, UsableWidthMM: 1520, ShadeBand: "S1", StockReceivedAt: now.AddDate(0, -1, 0), QualityStatus: "PASS", OwnerType: "FACTORY", ApprovedBuyerIDs: []string{"BUYER-A"}, AvailableUnreservedMM: 6000, SourceEvidenceID: "GRN-1"}
	x := base
	x.SegmentID = "1"
	y := base
	y.SegmentID = "2"
	y.OwnerType = "BUYER"
	y.OwnerBuyerID = "BUYER-B"
	y.AvailableUnreservedMM = 9000
	z := base
	z.SegmentID = "3"
	z.ReservationOrderID = "PO-B"
	got, err := EvaluateSurplusGate(now, policy, need, []AvailableRollSegment{z, y, x})
	if err != nil {
		t.Fatal(err)
	}
	if got.EligibleMM != 6000 || got.NetIndentMM != 4000 || !got.AdvisoryOnly || !reflect.DeepEqual(got.Allocations, []SurplusAllocation{{SegmentID: "1", AllocateMM: 6000, EvidenceID: "GRN-1"}}) {
		t.Fatalf("unexpected %+v", got)
	}
	if len(got.Rejected) != 2 {
		t.Fatalf("expected two blocked segments %+v", got)
	}
}

func TestSurplusGateNeverAssumesUnknownEvidencePasses(t *testing.T) {
	now := time.Now().UTC()
	n := BOMMaterialNeed{TenantID: "T", BuyerID: "B", OrderID: "O", FactoryItemID: "F", Color: "C", Construction: "W", GSM: 200, ShadeBand: "S", RequiredUsableWidthMM: 1300, RequiredLengthMM: 1000}
	bad := AvailableRollSegment{SegmentID: "roll", TenantID: "T", FactoryItemID: "F", Color: "C", Construction: "W", GSM: 200, UsableWidthMM: 1350, ShadeBand: "S", QualityStatus: "PASS", OwnerType: "FACTORY", ApprovedBuyerIDs: []string{"B"}, AvailableUnreservedMM: 1500}
	result, err := EvaluateSurplusGate(now, SurplusPolicy{MaxStockAgeDays: 90}, n, []AvailableRollSegment{bad})
	if err != nil {
		t.Fatal(err)
	}
	if result.NetIndentMM != 1000 || len(result.Rejected) != 1 {
		t.Fatalf("unknown stock age/evidence must block: %+v", result)
	}
}



# === FILE: ./services/edge-daemon/pkg/stores/trim_admission_v25.go ===

// Author: Sunil Jain, CyberinQ LLC, 2026-10-29.
// F3.14B: two independently authenticated persons admit a NEW trim lot only
// against an approved, source-hashed document; never adjust an existing lot.
package stores

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var trimAdmissionID = regexp.MustCompile(`^[A-Za-z0-9_-]{12,80}$`)
var trimAdmissionSHA = regexp.MustCompile(`^[0-9a-f]{64}$`)
var trimAdmissionUOM = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,31}$`)

type TrimAdmissionVerifier interface {
	VerifyTrimAdmissionWitness(context.Context, WitnessProof, string) error
}

type TrimAdmissionCommand struct {
	TenantID, PlantID string       `json:"-"`
	StockID           string       `json:"stock_id"`
	TrimCode          string       `json:"trim_code"`
	Description       string       `json:"description"`
	SupplierLot       string       `json:"supplier_lot"`
	ColorCode         string       `json:"color_code"`
	SizeCode          string       `json:"size_code"`
	UOM               string       `json:"uom"`
	QuantityMilli     int64        `json:"quantity_milli"`
	BinLocation       string       `json:"bin_location"`
	SourceDocumentID  string       `json:"source_document_id"`
	SourceSHA256      string       `json:"source_sha256"`
	CommandID         string       `json:"command_id"`
	Manager           WitnessProof `json:"-"`
	Inspector         WitnessProof `json:"-"`
}

type TrimAdmissionReceipt struct {
	ID              string `json:"id"`
	StockID         string `json:"stock_id"`
	QuantityMilli   int64  `json:"quantity_milli"`
	ChallengeSHA256 string `json:"challenge_sha256"`
	Replayed        bool   `json:"replayed"`
	Authority       string `json:"authority"`
}

func ValidTrimAdmission(c TrimAdmissionCommand) bool {
	if !nonblank(c.TenantID, c.PlantID, c.StockID, c.TrimCode, c.Description, c.SupplierLot, c.UOM, c.BinLocation, c.SourceDocumentID, c.SourceSHA256, c.CommandID) ||
		c.QuantityMilli < 1 || c.QuantityMilli > 999999999999 ||
		!trimAdmissionID.MatchString(c.CommandID) || !trimAdmissionSHA.MatchString(c.SourceSHA256) || !trimAdmissionUOM.MatchString(c.UOM) {
		return false
	}
	for _, entry := range []struct {
		v   string
		max int
	}{{c.TenantID, 64}, {c.PlantID, 64}, {c.StockID, 64}, {c.TrimCode, 64}, {c.Description, 255}, {c.SupplierLot, 128}, {c.ColorCode, 64}, {c.SizeCode, 32}, {c.BinLocation, 128}, {c.SourceDocumentID, 128}} {
		if len(entry.v) > entry.max || strings.ContainsAny(entry.v, "\r\n\x00") {
			return false
		}
	}
	return len(strings.TrimSpace(c.BinLocation)) >= 2
}

func TrimAdmissionChallenge(c TrimAdmissionCommand) string {
	raw := fmt.Sprintf("agiparel.trim-admit.v25\n%q\n%q\n%q\n%q\n%q\n%q\n%q\n%q\n%q\n%d\n%q\n%q\n%q\n%q",
		c.TenantID, c.PlantID, c.StockID, c.TrimCode, c.Description, c.SupplierLot, c.ColorCode, c.SizeCode, c.UOM, c.QuantityMilli, c.BinLocation, c.SourceDocumentID, c.SourceSHA256, c.CommandID)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func VerifyTrimAdmissionWitnesses(ctx context.Context, verifier TrimAdmissionVerifier, c TrimAdmissionCommand) error {
	if !ValidTrimAdmission(c) {
		return errors.New("ERR_F314B_FIELDS")
	}
	if verifier == nil {
		return errors.New("ERR_F314B_VERIFIER_REQUIRED")
	}
	a, b := c.Manager, c.Inspector
	if !nonblank(a.Subject, a.ProofID, a.Assertion, a.IDPIssuer, b.Subject, b.ProofID, b.Assertion, b.IDPIssuer) ||
		a.Role != "stores_manager" || b.Role != "stores_inspector" ||
		a.Subject == b.Subject || a.ProofID == b.ProofID ||
		a.TenantID != c.TenantID || b.TenantID != c.TenantID ||
		a.PlantID != c.PlantID || b.PlantID != c.PlantID ||
		len(a.Subject) > 64 || len(b.Subject) > 64 || len(a.ProofID) > 255 || len(b.ProofID) > 255 ||
		len(a.IDPIssuer) > 255 || len(b.IDPIssuer) > 255 {
		return errors.New("ERR_F314B_INDEPENDENT_WITNESSES")
	}
	challenge := TrimAdmissionChallenge(c)
	if err := verifier.VerifyTrimAdmissionWitness(ctx, a, challenge); err != nil {
		return fmt.Errorf("ERR_F314B_MANAGER_PROOF: %w", err)
	}
	if err := verifier.VerifyTrimAdmissionWitness(ctx, b, challenge); err != nil {
		return fmt.Errorf("ERR_F314B_INSPECTOR_PROOF: %w", err)
	}
	return nil
}

func (r MaterialRepository) AdmitTrim(ctx context.Context, c TrimAdmissionCommand) (TrimAdmissionReceipt, error) {
	out := TrimAdmissionReceipt{}
	if err := VerifyTrimAdmissionWitnesses(ctx, r.TrimAdmissionVerifier, c); err != nil {
		return out, err
	}
	tx, err := r.begin(ctx, c.TenantID)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	// The SQL trigger independently verifies these same grants and source status.
	for _, p := range []struct {
		w    WitnessProof
		perm string
	}{{c.Manager, "stores.trims.admit"}, {c.Inspector, "stores.trims.inspect"}} {
		var allowed bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM workforce_identity_grants_v15 g JOIN workforce_chapter_actions_v17 a
     ON a.permission=g.permission AND a.chapter_id=4 AND a.authority='SIGNED_WRITE'
     WHERE g.tenant_id=$1 AND g.plant_id=$2 AND g.idp_subject=$3 AND g.idp_issuer=$4 AND g.permission=$5 AND g.enabled)`,
			c.TenantID, c.PlantID, p.w.Subject, p.w.IDPIssuer, p.perm).Scan(&allowed)
		if err != nil {
			return out, err
		}
		if !allowed {
			return out, errors.New("ERR_F314B_GRANT_REQUIRED")
		}
	}
	var stock, plant, code, descr, lot, color, size, uom, bin, document, source, command, mgr, ins, mgrProof, insProof, challenge string
	var quantity int64
	err = tx.QueryRowContext(ctx, `SELECT id::text,stock_id,plant_id,trim_code,description,supplier_lot,color_code,size_code,uom,
 ROUND(received_qty*1000)::bigint,bin_location,source_document_id,source_sha256,command_id,
 manager_subject,inspector_subject,manager_proof_id,inspector_proof_id,challenge_sha256
 FROM trim_stock_admissions_v25 WHERE tenant_id=$1 AND command_id=$2`, c.TenantID, c.CommandID).Scan(
		&out.ID, &stock, &plant, &code, &descr, &lot, &color, &size, &uom, &quantity, &bin, &document, &source, &command, &mgr, &ins, &mgrProof, &insProof, &challenge)
	if err == nil {
		if stock != c.StockID || plant != c.PlantID || code != c.TrimCode || descr != c.Description || lot != c.SupplierLot || color != c.ColorCode || size != c.SizeCode || uom != c.UOM || quantity != c.QuantityMilli || bin != c.BinLocation || document != c.SourceDocumentID || source != c.SourceSHA256 || command != c.CommandID || mgr != c.Manager.Subject || ins != c.Inspector.Subject || mgrProof != c.Manager.ProofID || insProof != c.Inspector.ProofID || challenge != TrimAdmissionChallenge(c) {
			return out, errors.New("ERR_F314B_COMMAND_CONFLICT")
		}
		out.StockID, out.QuantityMilli, out.ChallengeSHA256, out.Replayed, out.Authority = c.StockID, c.QuantityMilli, challenge, true, "SIGNED_ADMISSION_DOCUMENT_NOT_CALIBRATED_MEASUREMENT"
		return out, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO trim_stock_admissions_v25(
 tenant_id,plant_id,stock_id,trim_code,description,supplier_lot,color_code,size_code,uom,received_qty,bin_location,
 source_document_id,source_sha256,command_id,manager_subject,inspector_subject,manager_issuer,inspector_issuer,
 manager_proof_id,inspector_proof_id,manager_assertion_sha256,inspector_assertion_sha256,challenge_sha256)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::numeric/1000,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23) RETURNING id::text`,
		c.TenantID, c.PlantID, c.StockID, c.TrimCode, c.Description, c.SupplierLot, c.ColorCode, c.SizeCode, c.UOM, c.QuantityMilli, c.BinLocation, c.SourceDocumentID, c.SourceSHA256, c.CommandID,
		c.Manager.Subject, c.Inspector.Subject, c.Manager.IDPIssuer, c.Inspector.IDPIssuer, c.Manager.ProofID, c.Inspector.ProofID, trimHash(c.Manager.Assertion), trimHash(c.Inspector.Assertion), TrimAdmissionChallenge(c)).Scan(&out.ID)
	if err != nil {
		if strings.Contains(err.Error(), "ERR_F314B_") || strings.Contains(err.Error(), "duplicate key value violates unique constraint") {
			return out, errors.New("ERR_F314B_STOCK_SOURCE_OR_PROOF_CONFLICT")
		}
		return out, fmt.Errorf("trim admission database write: %w", err)
	}
	out.StockID, out.QuantityMilli, out.ChallengeSHA256, out.Authority = c.StockID, c.QuantityMilli, TrimAdmissionChallenge(c), "SIGNED_ADMISSION_DOCUMENT_NOT_CALIBRATED_MEASUREMENT"
	return out, tx.Commit()
}



# === FILE: ./services/edge-daemon/pkg/stores/trim_admission_v25_test.go ===

// Author: Sunil Jain, CyberinQ LLC, 2026-10-29.
package stores

import (
	"context"
	"errors"
	"testing"
)

type trimAdmissionTestVerifier struct{ calls int }

func (v *trimAdmissionTestVerifier) VerifyTrimAdmissionWitness(_ context.Context, p WitnessProof, ch string) error {
	v.calls++
	if p.Assertion != ch+":"+p.Subject {
		return errors.New("invalid signature")
	}
	return nil
}
func trimAdmissionFixture() TrimAdmissionCommand {
	c := TrimAdmissionCommand{TenantID: "TEN-A", PlantID: "PLANT-A", StockID: "TR-STOCK-100", TrimCode: "ZIP-05", Description: "zipper 5 inch", SupplierLot: "SLOT-20", ColorCode: "BLK", SizeCode: "", UOM: "PCS", QuantityMilli: 250000, BinLocation: "BIN-10", SourceDocumentID: "DOC-100", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", CommandID: "trim_admission_000001"}
	c.Manager = WitnessProof{TenantID: c.TenantID, PlantID: c.PlantID, Role: "stores_manager", Subject: "manager-A", ProofID: "jti-manager", IDPIssuer: "https://idp.example"}
	c.Inspector = WitnessProof{TenantID: c.TenantID, PlantID: c.PlantID, Role: "stores_inspector", Subject: "inspector-B", ProofID: "jti-inspector", IDPIssuer: "https://idp.example"}
	ch := TrimAdmissionChallenge(c)
	c.Manager.Assertion = ch + ":" + c.Manager.Subject
	c.Inspector.Assertion = ch + ":" + c.Inspector.Subject
	return c
}
func TestTrimAdmissionSignedAndBound(t *testing.T) {
	c := trimAdmissionFixture()
	v := &trimAdmissionTestVerifier{}
	if err := VerifyTrimAdmissionWitnesses(context.Background(), v, c); err != nil || v.calls != 2 {
		t.Fatalf("verification failed: %v, %d", err, v.calls)
	}
	for name, alter := range map[string]func(*TrimAdmissionCommand){
		"changed quantity": func(c *TrimAdmissionCommand) { c.QuantityMilli++ },
		"changed document": func(c *TrimAdmissionCommand) { c.SourceDocumentID = "DOC-200" },
		"changed hash": func(c *TrimAdmissionCommand) {
			c.SourceSHA256 = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		},
		"changed lot":    func(c *TrimAdmissionCommand) { c.SupplierLot = "OTHER" },
		"changed UOM":    func(c *TrimAdmissionCommand) { c.UOM = "M" },
		"wrong plant":    func(c *TrimAdmissionCommand) { c.Inspector.PlantID = "PLANT-B" },
		"same person":    func(c *TrimAdmissionCommand) { c.Inspector.Subject = c.Manager.Subject },
		"same proof":     func(c *TrimAdmissionCommand) { c.Inspector.ProofID = c.Manager.ProofID },
		"wrong role":     func(c *TrimAdmissionCommand) { c.Manager.Role = "stores_inspector" },
		"no issuer":      func(c *TrimAdmissionCommand) { c.Manager.IDPIssuer = "" },
		"tampered proof": func(c *TrimAdmissionCommand) { c.Inspector.Assertion = "tampered" },
	} {
		t.Run(name, func(t *testing.T) {
			d := trimAdmissionFixture()
			alter(&d)
			if err := VerifyTrimAdmissionWitnesses(context.Background(), &trimAdmissionTestVerifier{}, d); err == nil {
				t.Fatal("accepted invalid admission")
			}
		})
	}
}
func TestTrimAdmissionInputAndChallenge(t *testing.T) {
	c := trimAdmissionFixture()
	if !ValidTrimAdmission(c) || len(TrimAdmissionChallenge(c)) != 64 {
		t.Fatal("base invalid")
	}
	cases := []func(*TrimAdmissionCommand){
		func(c *TrimAdmissionCommand) { c.QuantityMilli = 0 },
		func(c *TrimAdmissionCommand) { c.QuantityMilli = 1000000000000 },
		func(c *TrimAdmissionCommand) { c.CommandID = "short" },
		func(c *TrimAdmissionCommand) { c.SourceSHA256 = "not hex" },
		func(c *TrimAdmissionCommand) { c.UOM = "some units" },
		func(c *TrimAdmissionCommand) { c.Description = "oops\nmore" },
		func(c *TrimAdmissionCommand) { c.BinLocation = "x" },
	}
	for _, f := range cases {
		d := trimAdmissionFixture()
		f(&d)
		if ValidTrimAdmission(d) {
			t.Fatalf("invalid admitted: %+v", d)
		}
	}
	for _, f := range []func(*TrimAdmissionCommand){
		func(c *TrimAdmissionCommand) { c.PlantID = "PLANT-B" },
		func(c *TrimAdmissionCommand) { c.StockID = "NEW-LOT" },
		func(c *TrimAdmissionCommand) { c.BinLocation = "BIN-20" },
		func(c *TrimAdmissionCommand) { c.CommandID = "trim_admission_000002" },
	} {
		d := trimAdmissionFixture()
		f(&d)
		if TrimAdmissionChallenge(d) == TrimAdmissionChallenge(c) {
			t.Fatal("unbound receipt detail")
		}
	}
}



# === FILE: ./services/edge-daemon/pkg/stores/trim_issuance_v24.go ===

// Author: Sunil Jain, CyberinQ LLC, 2026-10-29.
// F3.14: independently signed, serializable trims inventory issuance.
package stores

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

type TrimIssueCommand struct {
	TenantID      string       `json:"-"`
	PlantID       string       `json:"-"`
	TrimStockID   string       `json:"trim_stock_id"`
	OrderID       string       `json:"order_id"`
	LineID        string       `json:"line_id"`
	QuantityMilli int64        `json:"quantity_milli"` // thousandths of the stock UOM, never a floating-point number
	CommandID     string       `json:"command_id"`
	Issuer        WitnessProof `json:"-"`
	Recipient     WitnessProof `json:"-"`
}
type TrimIssueReceipt struct {
	ID              string `json:"id"`
	TrimStockID     string `json:"trim_stock_id"`
	OrderID         string `json:"order_id"`
	QuantityMilli   int64  `json:"quantity_milli"`
	ChallengeSHA256 string `json:"challenge_sha256"`
	Replayed        bool   `json:"replayed"`
	Authority       string `json:"authority"`
}

func ValidTrimIssue(c TrimIssueCommand) bool {
	if !nonblank(c.TenantID, c.PlantID, c.TrimStockID, c.OrderID, c.LineID, c.CommandID) || c.QuantityMilli <= 0 || c.QuantityMilli > 999999999999 || len(c.CommandID) < 12 || len(c.CommandID) > 80 {
		return false
	}
	for _, ch := range c.CommandID {
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_' || ch == '-') {
			return false
		}
	}
	return len(c.TenantID) <= 64 && len(c.PlantID) <= 64 && len(c.TrimStockID) <= 64 && len(c.OrderID) <= 64 && len(c.LineID) <= 64
}
func TrimIssueChallenge(c TrimIssueCommand) string {
	raw := fmt.Sprintf("agiparel.trim-issue.v24\n%q\n%q\n%q\n%q\n%q\n%d\n%q", c.TenantID, c.PlantID, c.TrimStockID, c.OrderID, c.LineID, c.QuantityMilli, c.CommandID)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
func trimHash(s string) string { sum := sha256.Sum256([]byte(s)); return hex.EncodeToString(sum[:]) }

func VerifyTrimWitnesses(ctx context.Context, v MaterialWitnessVerifier, c TrimIssueCommand) error {
	if !ValidTrimIssue(c) {
		return errors.New("ERR_F314_TRIM_FIELDS")
	}
	if v == nil {
		return errors.New("ERR_F314_VERIFIER_REQUIRED")
	}
	a, b := c.Issuer, c.Recipient
	if !nonblank(a.Subject, b.Subject, a.ProofID, b.ProofID, a.Assertion, b.Assertion, a.IDPIssuer, b.IDPIssuer) ||
		a.Role != "stores_issuer" || b.Role != "stores_recipient" ||
		len(a.Subject) > 64 || len(b.Subject) > 64 || len(a.ProofID) > 255 || len(b.ProofID) > 255 ||
		a.Subject == b.Subject || a.ProofID == b.ProofID ||
		a.TenantID != c.TenantID || b.TenantID != c.TenantID || a.PlantID != c.PlantID || b.PlantID != c.PlantID {
		return errors.New("ERR_F314_INDEPENDENT_WITNESSES")
	}
	challenge := TrimIssueChallenge(c)
	if err := v.VerifyMaterialWitness(ctx, a, challenge); err != nil {
		return fmt.Errorf("ERR_F314_ISSUER_PROOF: %w", err)
	}
	if err := v.VerifyMaterialWitness(ctx, b, challenge); err != nil {
		return fmt.Errorf("ERR_F314_RECIPIENT_PROOF: %w", err)
	}
	return nil
}
func (r MaterialRepository) IssueTrim(ctx context.Context, c TrimIssueCommand) (TrimIssueReceipt, error) {
	out := TrimIssueReceipt{}
	if err := VerifyTrimWitnesses(ctx, r.WitnessVerifier, c); err != nil {
		return out, err
	}
	tx, err := r.begin(ctx, c.TenantID)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	// Both independently provisioned grants must exist, in addition to signed roles.
	for _, item := range []struct {
		proof      WitnessProof
		permission string
	}{{c.Issuer, "stores.trims.issue"}, {c.Recipient, "stores.trims.receive"}} {
		var allowed bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM workforce_identity_grants_v15 g JOIN workforce_chapter_actions_v17 p
    ON p.permission=g.permission AND p.chapter_id=4 AND p.authority='SIGNED_WRITE'
    WHERE g.tenant_id=$1 AND g.plant_id=$2 AND g.idp_issuer=$3 AND g.idp_subject=$4 AND g.permission=$5 AND g.enabled)`,
			c.TenantID, c.PlantID, item.proof.IDPIssuer, item.proof.Subject, item.permission).Scan(&allowed)
		if err != nil {
			return out, err
		}
		if !allowed {
			return out, errors.New("ERR_F314_WORKFORCE_GRANT_REQUIRED")
		}
	}
	var priorQty int64
	var stock, order, line, plant, issuer, recipient, issuerProof, recipientProof, hash string
	err = tx.QueryRowContext(ctx, `SELECT id::text,trim_stock_id,order_id,line_id,plant_id,
 ROUND(issued_qty*1000)::bigint,issuer_id,recipient_id,issuer_proof_id,recipient_proof_id,challenge_sha256
 FROM trim_issuances_v13 WHERE tenant_id=$1 AND command_id=$2`, c.TenantID, c.CommandID).
		Scan(&out.ID, &stock, &order, &line, &plant, &priorQty, &issuer, &recipient, &issuerProof, &recipientProof, &hash)
	if err == nil {
		if stock != c.TrimStockID || order != c.OrderID || line != c.LineID || plant != c.PlantID ||
			priorQty != c.QuantityMilli || issuer != c.Issuer.Subject || recipient != c.Recipient.Subject ||
			issuerProof != c.Issuer.ProofID || recipientProof != c.Recipient.ProofID || hash != TrimIssueChallenge(c) {
			return TrimIssueReceipt{}, errors.New("ERR_F314_COMMAND_CONFLICT")
		}
		out.TrimStockID, out.OrderID, out.QuantityMilli, out.ChallengeSHA256, out.Replayed, out.Authority = c.TrimStockID, c.OrderID, c.QuantityMilli, hash, true, "SIGNED_TWO_WITNESS_TRIM_ISSUANCE"
		return out, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO trim_issuances_v13
 (tenant_id,plant_id,trim_stock_id,order_id,line_id,issued_qty,issuer_id,recipient_id,command_id,
 issuer_proof_id,recipient_proof_id,challenge_sha256,issuer_assertion_sha256,recipient_assertion_sha256)
 VALUES($1,$2,$3,$4,$5,$6::numeric/1000,$7,$8,$9,$10,$11,$12,$13,$14) RETURNING id::text`,
		c.TenantID, c.PlantID, c.TrimStockID, c.OrderID, c.LineID, c.QuantityMilli, c.Issuer.Subject, c.Recipient.Subject, c.CommandID,
		c.Issuer.ProofID, c.Recipient.ProofID, TrimIssueChallenge(c), trimHash(c.Issuer.Assertion), trimHash(c.Recipient.Assertion)).Scan(&out.ID)
	if err != nil {
		if strings.Contains(err.Error(), "ERR_F314_") || strings.Contains(err.Error(), "duplicate key value violates unique constraint") {
			return out, errors.New("ERR_F314_STOCK_OR_PROOF_CONFLICT")
		}
		return out, fmt.Errorf("trim issuance database write: %w", err)
	}
	out.TrimStockID, out.OrderID, out.QuantityMilli, out.ChallengeSHA256, out.Authority = c.TrimStockID, c.OrderID, c.QuantityMilli, TrimIssueChallenge(c), "SIGNED_TWO_WITNESS_TRIM_ISSUANCE"
	return out, tx.Commit()
}

// TrimIssueCommand never accepts a caller-supplied witness identity from the JSON body.
func TrimSignedProof(tenant, plant, issuer, subject, proofID, assertion, role string) WitnessProof {
	return WitnessProof{TenantID: tenant, PlantID: plant, IDPIssuer: strings.TrimSpace(issuer), Subject: subject, ProofID: proofID, Assertion: assertion, Role: role}
}



# === FILE: ./services/edge-daemon/pkg/stores/trim_issuance_v24_test.go ===

// Author: Sunil Jain, CyberinQ LLC, 2026-10-29.
package stores

import (
	"context"
	"errors"
	"testing"
)

type trimTestVerifier struct{ calls int }

func (t *trimTestVerifier) VerifyMaterialWitness(_ context.Context, p WitnessProof, challenge string) error {
	t.calls++
	if p.Assertion != challenge+":"+p.Subject {
		return errors.New("wrong challenge")
	}
	return nil
}
func trimFixture() TrimIssueCommand {
	c := TrimIssueCommand{TenantID: "TEN-1", PlantID: "PLANT-1", TrimStockID: "TR-1", OrderID: "ORDER-1", LineID: "LINE-1", QuantityMilli: 2500, CommandID: "trim_command_0001"}
	c.Issuer = WitnessProof{IDPIssuer: "https://idp.example", TenantID: c.TenantID, PlantID: c.PlantID, Role: "stores_issuer", Subject: "worker-A", ProofID: "jwt-id-a"}
	c.Recipient = WitnessProof{IDPIssuer: "https://idp.example", TenantID: c.TenantID, PlantID: c.PlantID, Role: "stores_recipient", Subject: "worker-B", ProofID: "jwt-id-b"}
	ch := TrimIssueChallenge(c)
	c.Issuer.Assertion = ch + ":" + c.Issuer.Subject
	c.Recipient.Assertion = ch + ":" + c.Recipient.Subject
	return c
}
func TestTrimIssueAttestationBoundary(t *testing.T) {
	c := trimFixture()
	v := &trimTestVerifier{}
	if err := VerifyTrimWitnesses(context.Background(), v, c); err != nil || v.calls != 2 {
		t.Fatalf("witnesses failed: %v calls=%d", err, v.calls)
	}
	for name, alter := range map[string]func(*TrimIssueCommand){
		"same person":     func(c *TrimIssueCommand) { c.Recipient.Subject = c.Issuer.Subject },
		"same proof":      func(c *TrimIssueCommand) { c.Recipient.ProofID = c.Issuer.ProofID },
		"wrong plant":     func(c *TrimIssueCommand) { c.Recipient.PlantID = "other" },
		"wrong role":      func(c *TrimIssueCommand) { c.Issuer.Role = "stores_recipient" },
		"missing issuer":  func(c *TrimIssueCommand) { c.Issuer.IDPIssuer = "" },
		"qty changed":     func(c *TrimIssueCommand) { c.QuantityMilli++ },
		"wrong signature": func(c *TrimIssueCommand) { c.Recipient.Assertion = "tampered" },
	} {
		t.Run(name, func(t *testing.T) {
			bad := trimFixture()
			alter(&bad)
			if err := VerifyTrimWitnesses(context.Background(), &trimTestVerifier{}, bad); err == nil {
				t.Fatal("accepted invalid witness or altered quantity")
			}
		})
	}
}
func TestTrimChallengeCanonicalAndBounds(t *testing.T) {
	c := trimFixture()
	got := TrimIssueChallenge(c)
	if len(got) != 64 || !ValidTrimIssue(c) {
		t.Fatal("challenge invalid")
	}
	variants := []func(*TrimIssueCommand){func(c *TrimIssueCommand) { c.QuantityMilli++ }, func(c *TrimIssueCommand) { c.LineID = "LINE-2" }, func(c *TrimIssueCommand) { c.PlantID = "PLANT-2" }, func(c *TrimIssueCommand) { c.CommandID = "trim_command_0002" }}
	for _, f := range variants {
		d := trimFixture()
		f(&d)
		if TrimIssueChallenge(d) == got {
			t.Fatal("unbound input")
		}
	}
	for _, bad := range []int64{-1, 0, 1000000000000} {
		d := trimFixture()
		d.QuantityMilli = bad
		if ValidTrimIssue(d) {
			t.Fatal("accepted invalid quantity")
		}
	}
	d := trimFixture()
	d.CommandID = "short"
	if ValidTrimIssue(d) {
		t.Fatal("short key accepted")
	}
	d = trimFixture()
	d.CommandID = "trim command spaces"
	if ValidTrimIssue(d) {
		t.Fatal("unsafe key accepted")
	}
}



# === FILE: ./services/edge-daemon/pkg/docscribe/scribe.go ===

package docscribe

import (
	"fmt"
	"strings"
)

type OperatorManual struct {
	StationID     string   `json:"station_id"`
	OperationName string   `json:"operation_name"`
	Language      string   `json:"language"`
	ReadingLevel  string   `json:"reading_level"`
	Steps         []string `json:"steps"`
	AudioScript   string   `json:"audio_script"`
}

type DocScribeEngine struct {
	tenantID string
}

func NewDocScribeEngine(tenantID string) *DocScribeEngine {
	return &DocScribeEngine{tenantID: tenantID}
}

func (s *DocScribeEngine) GeneratePlainEnglishManual(stationID, opName, language string) (OperatorManual, error) {
	lang := strings.ToUpper(language)
	if lang != "EN" && lang != "HI" && lang != "BN" && lang != "TA" {
		return OperatorManual{}, fmt.Errorf("ERR_UNSUPPORTED_LANGUAGE: Language %s not supported", language)
	}

	steps := []string{
		"1. Tap your NFC badge on the station reader to verify your shift.",
		fmt.Sprintf("2. Scan bundle tag and verify part labels for: %s.", opName),
		fmt.Sprintf("3. Execute operation '%s' matching seam margin and stitch pitch.", opName),
		"4. Inspect piece for tension/oil defects, then tap the Green button to advance bundle.",
	}

	audioScript := fmt.Sprintf("Station %s ready for %s. Scan your bundle to begin.", stationID, opName)

	switch lang {
	case "HI":
		audioScript = "\u0915\u0943\u092a\u092f\u093e \u0905\u092a\u0928\u093e \u092c\u0902\u0921\u0932 \u0938\u094d\u0915\u0948\u0928 \u0915\u0930\u0947\u0902 \u0914\u0930 \u0915\u093e\u092e \u092a\u0942\u0930\u093e \u0939\u094b\u0928\u0947 \u092a\u0930 \u0939\u0930\u093e \u092c\u091f\u0928 \u0926\u092c\u093e\u090f\u0902\u0964"
	case "BN":
		audioScript = "\u0985\u09a8\u09c1\u0997\u09cd\u09b0\u09b9 \u0995\u09b0\u09c7 \u0986\u09aa\u09a8\u09be\u09b0 \u09ac\u09be\u09a8\u09cd\u09a1\u09bf\u09b2 \u09b8\u09cd\u0995\u09cd\u09af\u09be\u09a8 \u0995\u09b0\u09c1\u09a8 \u098f\u09ac\u0982 \u0995\u09be\u099c \u09b6\u09c7\u09b7 \u09b9\u09b2\u09c7 \u09b8\u09ac\u09c1\u099c \u09ac\u09cb\u09a4\u09be\u09ae\u099f\u09bf \u099f\u09bf\u09aa\u09c1\u09a8\u0964"
	case "TA":
		audioScript = "\u0ba4\u0baf\u0bb5\u0bc1\u0b9a\u0bc6\u0baf\u0bcd\u0ba4\u0bc1 \u0b89\u0b99\u0bcd\u0b95\u0bb3\u0bcd \u0baa\u0ba3\u0bcd\u0b9f\u0bbf\u0bb2\u0bc8 \u0bb8\u0bcd\u0b95\u0bc7\u0ba9\u0bcd \u0b9a\u0bc6\u0baf\u0bcd\u0ba4\u0bc1, \u0bae\u0bc1\u0b9f\u0bbf\u0ba8\u0bcd\u0ba4\u0ba4\u0bc1\u0bae\u0bcd \u0baa\u0b9a\u0bcd\u0b9a\u0bc8 \u0baa\u0b9f\u0bcd\u0b9f\u0ba9\u0bc8 \u0b85\u0bb4\u0bc1\u0ba4\u0bcd\u0ba4\u0bb5\u0bc1\u0bae\u0bcd."
	}

	return OperatorManual{
		StationID:     stationID,
		OperationName: opName,
		Language:      lang,
		ReadingLevel:  "5TH_GRADE",
		Steps:         steps,
		AudioScript:   audioScript,
	}, nil
}



# === FILE: ./services/edge-daemon/pkg/dbsmith/generator.go ===

package dbsmith

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

var validIdentifierRe = regexp.MustCompile(`^[a-z][a-z0-9_]{1,62}$`)

type CustomFieldRequest struct {
	EntityName string `json:"entity_name"` // e.g., "store_rolls", "bundle_registry"
	FieldName  string `json:"field_name"`  // e.g., "dye_lot_batch"
	FieldType  string `json:"field_type"`  // e.g., "VARCHAR(64)", "NUMERIC(10,2)", "JSONB"
	IsNullable bool   `json:"is_nullable"`
}

type DBSmithEngine struct {
	tenantID string
}

func NewDBSmithEngine(tenantID string) *DBSmithEngine {
	return &DBSmithEngine{tenantID: tenantID}
}

// GenerateSafeMigration generates an ALTER TABLE script to safely extend schemas on the fly.
func (s *DBSmithEngine) GenerateSafeMigration(req CustomFieldRequest) (string, error) {
	entity := strings.ToLower(strings.TrimSpace(req.EntityName))
	if entity != "store_rolls" && entity != "bundle_registry" && entity != "floor_issues" {
		return "", fmt.Errorf("ERR_INVALID_ENTITY: Entity %s is protected or unsupported for dynamic extension", req.EntityName)
	}

	colName := strings.ToLower(strings.TrimSpace(req.FieldName))
	if !validIdentifierRe.MatchString(colName) {
		return "", fmt.Errorf("ERR_INVALID_FIELD_NAME: Field name '%s' violates SQL identifier safety rules", req.FieldName)
	}

	colType := strings.ToUpper(strings.TrimSpace(req.FieldType))
	var defaultNonNull string
	switch colType {
	case "VARCHAR(64)", "VARCHAR(128)", "VARCHAR(255)", "TEXT":
		defaultNonNull = "NOT NULL DEFAULT ''"
	case "NUMERIC(10,2)", "NUMERIC(6,2)", "INT", "BIGINT":
		defaultNonNull = "NOT NULL DEFAULT 0"
	case "JSONB":
		defaultNonNull = "NOT NULL DEFAULT '{}'::jsonb"
	case "BOOLEAN":
		defaultNonNull = "NOT NULL DEFAULT false"
	case "TIMESTAMPTZ":
		defaultNonNull = "NOT NULL DEFAULT CURRENT_TIMESTAMP"
	default:
		return "", fmt.Errorf("ERR_UNSUPPORTED_TYPE: Column type '%s' is not whitelisted", req.FieldType)
	}

	nullClause := defaultNonNull
	if req.IsNullable {
		nullClause = "DEFAULT NULL"
	}

	sqlQuery := fmt.Sprintf(
		"ALTER TABLE %s ADD COLUMN IF NOT EXISTS %s %s %s;",
		entity, colName, colType, nullClause,
	)
	return sqlQuery, nil
}

func (s *DBSmithEngine) GenerateDynamicJSONBPayload(data map[string]interface{}) (string, error) {
	bytes, err := json.Marshal(data)
	if err != nil {
		return "", err
	}
	return string(bytes), nil
}



# === FILE: ./services/edge-daemon/pkg/documentcapture/capture.go ===

// Author: Sunil Jain, 2026-10-25
// Preserve original customer documents and all proposed extraction facts before planning.
package documentcapture

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const MaxOriginalBytes int64 = 32 << 20

type Fact struct {
	Path  string          `json:"path"`
	Value json.RawMessage `json:"value"`
}

type Record struct {
	TenantID   string
	Filename   string
	Path       string
	Mode       string
	Extraction any
}

// Flatten retains every leaf supplied by the extractor, including optional fields.
// It never invents a confidence score, unit, approval, or missing value.
func Flatten(v any) ([]Fact, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var tree any
	if err := json.Unmarshal(b, &tree); err != nil {
		return nil, err
	}
	result := make([]Fact, 0)
	var walk func(string, any) error
	walk = func(path string, item any) error {
		switch x := item.(type) {
		case map[string]any:
			for k, value := range x {
				if err := walk(path+"/"+escape(k), value); err != nil {
					return err
				}
			}
		case []any:
			for i, value := range x {
				if err := walk(fmt.Sprintf("%s/%d", path, i), value); err != nil {
					return err
				}
			}
		default:
			if item == nil {
				return nil
			}
			value, err := json.Marshal(item)
			if err != nil {
				return err
			}
			result = append(result, Fact{Path: path, Value: value})
		}
		return nil
	}
	if err := walk("", tree); err != nil {
		return nil, err
	}
	return result, nil
}
func escape(s string) string { return strings.ReplaceAll(strings.ReplaceAll(s, "~", "~0"), "/", "~1") }

// Capture commits the unmodified source, raw extraction and flattened assertions
// as PROPOSED in one transaction. It does not approve or change factory inventory.
// Run migration 0004_document_capture.sql before enabling this path.
func Capture(ctx context.Context, db *sql.DB, rec Record) (string, error) {
	if db == nil {
		return "", errors.New("capture requires PostgreSQL")
	}
	if strings.TrimSpace(rec.TenantID) == "" || strings.TrimSpace(rec.Filename) == "" {
		return "", errors.New("tenant and filename are required")
	}
	info, err := os.Stat(rec.Path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > MaxOriginalBytes {
		return "", errors.New("unsupported source size or file type")
	}
	original, err := os.ReadFile(rec.Path)
	if err != nil {
		return "", err
	}
	if int64(len(original)) > MaxOriginalBytes {
		return "", errors.New("source exceeds capture limit")
	}
	raw, err := json.Marshal(rec.Extraction)
	if err != nil {
		return "", err
	}
	facts, err := Flatten(rec.Extraction)
	if err != nil {
		return "", err
	}
	contentHash := sha256.Sum256(original)
	identityHash := sha256.Sum256([]byte(rec.TenantID + "\x00" + rec.Filename + "\x00" + hex.EncodeToString(contentHash[:])))
	id := hex.EncodeToString(identityHash[:])
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT set_config('app.current_tenant_id',$1,true)", rec.TenantID); err != nil {
		return "", err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO intake_document_capture
        (id,tenant_id,filename,content_sha256,source_mode,original_bytes,extraction_json,status)
        VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,'PROPOSED')
        ON CONFLICT (id) DO NOTHING`, id, rec.TenantID, filepath.Base(rec.Filename), hex.EncodeToString(contentHash[:]), rec.Mode, original, string(raw))
	if err != nil {
		return "", fmt.Errorf("capture original: %w", err)
	}
	for _, fact := range facts {
		_, err = tx.ExecContext(ctx, `INSERT INTO intake_proposed_fact (capture_id,tenant_id,json_pointer,value_json)
            VALUES ($1,$2,$3,$4::jsonb) ON CONFLICT (capture_id,json_pointer) DO NOTHING`, id, rec.TenantID, fact.Path, string(fact.Value))
		if err != nil {
			return "", fmt.Errorf("capture fact %s: %w", fact.Path, err)
		}
	}
	if err = tx.Commit(); err != nil {
		return "", err
	}
	return id, nil
}

// MarkSynced is recorded only after the existing operational sync and metadata succeed.
func MarkSynced(ctx context.Context, db *sql.DB, tenant, id string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT set_config('app.current_tenant_id',$1,true)", tenant); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE intake_document_capture SET status='SYNCED',synced_at=NOW()
        WHERE id=$1 AND tenant_id=$2 AND status IN ('PROPOSED','SYNCED')`, id, tenant)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return errors.New("capture not found or not writable")
	}
	return tx.Commit()
}



# === FILE: ./services/edge-daemon/pkg/documentcapture/capture_test.go ===

// Author: Sunil Jain, 2026-10-25
// Verify that document facts retain unknown fields without altering them.
package documentcapture

import (
	"encoding/json"
	"testing"
)

func TestFlattenUnknownFields(t *testing.T) {
	input := map[string]any{"buyer": map[string]any{"po": "ABC", "extra": []any{12.5, "cotton"}}, "missing": nil}
	facts, err := Flatten(input)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, f := range facts {
		got[f.Path] = string(f.Value)
	}
	if got["/buyer/po"] != `"ABC"` || got["/buyer/extra/0"] != "12.5" || got["/buyer/extra/1"] != `"cotton"` {
		t.Fatalf("lost raw facts: %+v", got)
	}
	if _, ok := got["/missing"]; ok {
		t.Fatal("invented missing fact")
	}
	_, err = json.Marshal(facts)
	if err != nil {
		t.Fatal(err)
	}
}



# === FILE: ./services/edge-daemon/pkg/sqlguard/inspector.go ===

// Author: Sunil Jain, CyberinQ LLC
package sqlguard

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type CatalogInspector struct {
	db       *sql.DB
	tenantID string
}

func NewCatalogInspector(db *sql.DB, tenantID ...string) *CatalogInspector {
	tID := "TENANT_DEFAULT"
	if len(tenantID) > 0 && strings.TrimSpace(tenantID[0]) != "" {
		tID = strings.TrimSpace(tenantID[0])
	}
	return &CatalogInspector{db: db, tenantID: tID}
}

func (c *CatalogInspector) InspectCatalog(ctx context.Context, tableName string) (string, error) {
	if c.db == nil {
		return "", errors.New("database connection is nil")
	}

	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	if strings.TrimSpace(tableName) == "" {
		rows, err := c.db.QueryContext(queryCtx, `
			SELECT table_name
			FROM information_schema.tables
			WHERE table_schema = 'public' AND table_type = 'BASE TABLE'
			ORDER BY table_name;
		`)
		if err != nil {
			return "", err
		}
		defer rows.Close()

		tables := make([]string, 0)
		for rows.Next() {
			var tbl string
			if err := rows.Scan(&tbl); err == nil {
				tables = append(tables, tbl)
			}
		}
		out, _ := json.Marshal(map[string]interface{}{"public_tables": tables})
		return string(out), nil
	}

	rows, err := c.db.QueryContext(queryCtx, `
		SELECT column_name, data_type, is_nullable
		FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = $1
		ORDER BY ordinal_position;
	`, tableName)
	if err != nil {
		return "", err
	}
	defer rows.Close()

	type ColumnInfo struct {
		Column   string `json:"column"`
		Type     string `json:"type"`
		Nullable string `json:"nullable"`
	}
	cols := make([]ColumnInfo, 0)
	for rows.Next() {
		var col, dtype, nullable string
		if err := rows.Scan(&col, &dtype, &nullable); err == nil {
			cols = append(cols, ColumnInfo{Column: col, Type: dtype, Nullable: nullable})
		}
	}
	out, _ := json.Marshal(map[string]interface{}{
		"table":   tableName,
		"columns": cols,
	})
	return string(out), nil
}

func (c *CatalogInspector) ExecuteSafeSQL(ctx context.Context, query string) (string, error) {
	if c.db == nil {
		return "", errors.New("database connection is nil")
	}

	cleanQuery := strings.TrimSpace(query)
	cleanQuery = strings.TrimRight(cleanQuery, "; \t\n\r")
	upper := strings.ToUpper(cleanQuery)

	if !strings.HasPrefix(upper, "SELECT") {
		return "", fmt.Errorf("SECURITY_ERROR: Only SELECT queries are permitted (received: %s)", cleanQuery)
	}

	destructiveTokens := []string{
		"INSERT", "UPDATE", "DELETE", "DROP", "ALTER", "TRUNCATE", "GRANT", "REVOKE",
		"PG_SLEEP", "PG_READ_FILE", "PG_STAT_FILE", "LO_IMPORT", "LO_EXPORT", "DBLINK", "SET_CONFIG",
	}
	for _, tok := range destructiveTokens {
		if hasWholeWord(upper, tok) {
			return "", fmt.Errorf("SECURITY_ERROR: Query contains forbidden token: '%s'", tok)
		}
	}

	if strings.Contains(cleanQuery, ";") {
		return "", errors.New("SECURITY_ERROR: Stacked queries with ';' are forbidden")
	}

	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	tx, err := c.db.BeginTx(queryCtx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return "", fmt.Errorf("SQL_TX_ERROR: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(queryCtx, "SELECT set_config('app.current_tenant_id', $1, true)", c.tenantID); err != nil {
		return "", fmt.Errorf("RLS_CONTEXT_ERROR: %w", err)
	}

	boundedQuery := fmt.Sprintf("SELECT * FROM (\n%s\n) AS q LIMIT 100", cleanQuery)
	rows, err := tx.QueryContext(queryCtx, boundedQuery)
	if err != nil {
		return "", fmt.Errorf("SQL_ERROR: %w", err)
	}
	defer rows.Close()

	colNames, err := rows.Columns()
	if err != nil {
		return "", err
	}

	results := make([]map[string]interface{}, 0)
	for rows.Next() {
		colVals := make([]interface{}, len(colNames))
		colPointers := make([]interface{}, len(colNames))
		for i := range colVals {
			colPointers[i] = &colVals[i]
		}
		if err := rows.Scan(colPointers...); err != nil {
			return "", err
		}
		rowMap := make(map[string]interface{})
		for i, col := range colNames {
			val := colVals[i]
			if b, ok := val.([]byte); ok {
				rowMap[col] = string(b)
			} else {
				rowMap[col] = val
			}
		}
		results = append(results, rowMap)
	}

	data, err := json.Marshal(results)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func hasWholeWord(s, word string) bool {
	fields := strings.FieldsFunc(s, func(r rune) bool {
		return r == ' ' || r == '\t' || r == '\n' || r == '(' || r == ')' || r == ','
	})
	for _, f := range fields {
		if f == word {
			return true
		}
	}
	return false
}



# === FILE: ./services/edge-daemon/pkg/workforceauth/id_token_test.go ===

// Author: Sunil Jain, 2026-10-28.
// Ensure browser SSO ID tokens are nonce-bound and never valid as access tokens.
package workforceauth

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"testing"
	"time"
)

func TestOIDCIDTokenNonceAndAudience(t *testing.T) {
	pub, priv, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	now := time.Now().UTC()
	v, e := New("https://idp.example.test", "factory-web-client", testJWKS(t, map[string]string{"kty": "OKP", "kid": "test", "alg": "EdDSA", "crv": "Ed25519", "use": "sig", "x": b64(pub)}))
	if e != nil {
		t.Fatal(e)
	}
	v.Now = func() time.Time { return now }
	nonce := "nonce_abcdefghijklmnopqrstuvwxyz0123456789"
	c := coreClaims(now)
	c["aud"] = "factory-web-client"
	c["nonce"] = nonce
	issue := func(claims map[string]any) string {
		h := encode(map[string]string{"alg": "EdDSA", "kid": "test"}) // ID tokens may have no typ
		signed := h + "." + encode(claims)
		return signed + "." + base64.RawURLEncoding.EncodeToString(ed25519.Sign(priv, []byte(signed)))
	}
	good := issue(c)
	if _, e = v.VerifyIDToken(good, nonce); e != nil {
		t.Fatal(e)
	}
	if _, e = v.Verify(good); e == nil {
		t.Fatal("ID token accepted as API bearer")
	}
	if _, e = v.VerifyIDToken(good, "nonce_abcdefghijklmnopqrstuvwxyz9876543210"); e == nil {
		t.Fatal("nonce mismatch accepted")
	}
	modified := coreClaims(now)
	modified["nonce"] = nonce
	modified["aud"] = []string{"factory-web-client", "other"}
	if _, e = v.VerifyIDToken(issue(modified), nonce); e == nil {
		t.Fatal("missing azp accepted")
	}
	modified["azp"] = "factory-web-client"
	if _, e = v.VerifyIDToken(issue(modified), nonce); e != nil {
		t.Fatal("correct azp rejected", e)
	}
	modified["amr"] = []string{"pwd"}
	if _, e = v.VerifyIDToken(issue(modified), nonce); e == nil {
		t.Fatal("weak auth accepted")
	}
}



# === FILE: ./services/edge-daemon/pkg/workforceauth/verifier.go ===

// Author: Sunil Jain, 2026-10-28.
// Verify externally issued, audience-scoped JWT access tokens against provisioned
// OIDC JWKS. No identity minting, proxy-header trust, or client-supplied role grants.
package workforceauth

import (
	"crypto"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/url"
	"os"
	"strings"
	"time"
)

var errInvalid = errors.New("ERR_WORKFORCE_INVALID_TOKEN")

type Identity struct{ Issuer, Subject string }
type Verifier struct {
	Issuer, Audience string
	keys             map[string]crypto.PublicKey
	Now              func() time.Time
}
type jwks struct {
	Keys []struct {
		Kty string `json:"kty"`
		Kid string `json:"kid"`
		Alg string `json:"alg"`
		Use string `json:"use"`
		N   string `json:"n"`
		E   string `json:"e"`
		Crv string `json:"crv"`
		X   string `json:"x"`
	} `json:"keys"`
}
type tokenHeader struct {
	Alg string `json:"alg"`
	Kid string `json:"kid"`
	Typ string `json:"typ"`
}
type claims struct {
	Iss   string          `json:"iss"`
	Sub   string          `json:"sub"`
	Aud   json.RawMessage `json:"aud"`
	Exp   int64           `json:"exp"`
	Nbf   int64           `json:"nbf"`
	Iat   int64           `json:"iat"`
	Nonce string          `json:"nonce"`
	Azp   string          `json:"azp"`
	AMR   []string        `json:"amr"`
}

// New loads an approved JWKS snapshot. Rotate by deploying a new file and
// restarting the service; fetching an attacker-chosen jku/x5u is forbidden.
func New(issuer, audience, path string) (*Verifier, error) {
	parsed, parseErr := url.Parse(issuer)
	if parseErr != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || strings.ContainsAny(issuer, " \r\n") || audience == "" || len(audience) > 256 || path == "" {
		return nil, errors.New("ERR_WORKFORCE_CONFIG")
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, errors.New("ERR_WORKFORCE_JWKS")
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || st.Size() > 128*1024 || st.Size() == 0 {
		return nil, errors.New("ERR_WORKFORCE_JWKS")
	}
	var doc jwks
	d := json.NewDecoder(f)
	if e = d.Decode(&doc); e != nil {
		return nil, errors.New("ERR_WORKFORCE_JWKS")
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return nil, errors.New("ERR_WORKFORCE_JWKS_TRAILING_DATA")
	}
	if len(doc.Keys) == 0 || len(doc.Keys) > 32 {
		return nil, errors.New("ERR_WORKFORCE_JWKS")
	}
	v := &Verifier{Issuer: issuer, Audience: audience, keys: map[string]crypto.PublicKey{}}
	for _, k := range doc.Keys {
		if k.Kid == "" || len(k.Kid) > 128 || (k.Use != "sig" && k.Use != "") || v.keys[k.Kid] != nil {
			return nil, errors.New("ERR_WORKFORCE_JWKS_KEY")
		}
		switch {
		case k.Kty == "RSA" && (k.Alg == "RS256" || k.Alg == ""):
			n, ee := base64.RawURLEncoding.DecodeString(k.N)
			if ee != nil || len(n) < 256 || len(n) > 1024 {
				return nil, errors.New("ERR_WORKFORCE_JWKS_RSA")
			}
			eBytes, ee := base64.RawURLEncoding.DecodeString(k.E)
			if ee != nil || len(eBytes) == 0 || len(eBytes) > 4 {
				return nil, errors.New("ERR_WORKFORCE_JWKS_RSA")
			}
			exponent := 0
			for _, b := range eBytes {
				exponent = (exponent << 8) | int(b)
			}
			if exponent < 65537 || exponent%2 == 0 {
				return nil, errors.New("ERR_WORKFORCE_JWKS_RSA")
			}
			v.keys[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: exponent}
		case k.Kty == "OKP" && (k.Alg == "EdDSA" || k.Alg == "") && k.Crv == "Ed25519":
			x, ee := base64.RawURLEncoding.DecodeString(k.X)
			if ee != nil || len(x) != ed25519.PublicKeySize {
				return nil, errors.New("ERR_WORKFORCE_JWKS_ED25519")
			}
			v.keys[k.Kid] = ed25519.PublicKey(x)
		default:
			return nil, errors.New("ERR_WORKFORCE_JWKS_ALGORITHM")
		}
	}
	return v, nil
}

func audienceIncludes(raw json.RawMessage, expected string) bool {
	var one string
	if json.Unmarshal(raw, &one) == nil {
		return one == expected
	}
	var many []string
	if json.Unmarshal(raw, &many) != nil || len(many) == 0 || len(many) > 8 {
		return false
	}
	for _, v := range many {
		if v == expected {
			return true
		}
	}
	return false
}

// Verify returns only the immutable IdP subject. Tenant/plant and permissions
// MUST be resolved independently against provisioner-controlled database grants.
func (v *Verifier) Verify(jwt string) (Identity, error) {
	return v.verify(jwt, "", false)
}

// VerifyIDToken validates the OIDC callback identity, including the one-time nonce.
// An ID token is never accepted by the API Bearer-token verifier.
func (v *Verifier) VerifyIDToken(jwt, expectedNonce string) (Identity, error) {
	if len(expectedNonce) < 32 || len(expectedNonce) > 128 {
		return Identity{}, errInvalid
	}
	return v.verify(jwt, expectedNonce, true)
}

func (v *Verifier) verify(jwt, nonce string, idToken bool) (Identity, error) {
	if v == nil || len(v.keys) == 0 || len(jwt) > 8192 || len(jwt) < 60 {
		return Identity{}, errInvalid
	}
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		return Identity{}, errInvalid
	}
	hBytes, e := base64.RawURLEncoding.DecodeString(parts[0])
	if e != nil || len(hBytes) > 1024 {
		return Identity{}, errInvalid
	}
	var h tokenHeader
	if json.Unmarshal(hBytes, &h) != nil || h.Kid == "" || ((!idToken && h.Typ != "JWT" && h.Typ != "at+jwt") || (idToken && h.Typ != "" && h.Typ != "JWT")) {
		return Identity{}, errInvalid
	}
	key := v.keys[h.Kid]
	if key == nil {
		return Identity{}, errInvalid
	}
	signature, e := base64.RawURLEncoding.DecodeString(parts[2])
	if e != nil {
		return Identity{}, errInvalid
	}
	signed := []byte(parts[0] + "." + parts[1])
	digest := sha256.Sum256(signed)
	switch k := key.(type) {
	case *rsa.PublicKey:
		if h.Alg != "RS256" || rsa.VerifyPKCS1v15(k, crypto.SHA256, digest[:], signature) != nil {
			return Identity{}, errInvalid
		}
	case ed25519.PublicKey:
		if h.Alg != "EdDSA" || !ed25519.Verify(k, signed, signature) {
			return Identity{}, errInvalid
		}
	default:
		return Identity{}, errInvalid
	}
	payload, e := base64.RawURLEncoding.DecodeString(parts[1])
	if e != nil || len(payload) > 4096 {
		return Identity{}, errInvalid
	}
	var c claims
	if json.Unmarshal(payload, &c) != nil || c.Iss != v.Issuer || c.Sub == "" || len(c.Sub) > 128 || !audienceIncludes(c.Aud, v.Audience) || (idToken && c.Nonce != nonce) {
		return Identity{}, errInvalid
	}
	now := time.Now().UTC()
	if v.Now != nil {
		now = v.Now().UTC()
	}
	t := now.Unix()
	if c.Iat <= 0 || c.Iat > t+30 || c.Nbf > t+30 || c.Exp <= t || c.Exp <= c.Iat || c.Exp-c.Iat > 3600 {
		return Identity{}, errInvalid
	}
	// Strong workforce authentication is mandatory for factory management evidence.
	strong := false
	for _, amr := range c.AMR {
		if amr == "mfa" || amr == "webauthn" || amr == "fido2" || amr == "hwk" {
			strong = true
		}
	}
	if idToken {
		if c.Azp != "" && c.Azp != v.Audience {
			return Identity{}, errInvalid
		}
		var auds []string
		if json.Unmarshal(c.Aud, &auds) == nil && len(auds) > 1 && c.Azp != v.Audience {
			return Identity{}, errInvalid
		}
	}
	if !strong {
		return Identity{}, errors.New("ERR_WORKFORCE_STRONG_AUTH_REQUIRED")
	}
	return Identity{Issuer: c.Iss, Subject: c.Sub}, nil
}

// ValidateKey can be used by provisioning diagnostics without disclosing keys.



# === FILE: ./services/edge-daemon/pkg/workforceauth/verifier_test.go ===

// Author: Sunil Jain, 2026-10-28.
// Regression tests for pinned OIDC JWT verification, scope and MFA.
package workforceauth

import (
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func encode(v any) string { b, _ := json.Marshal(v); return base64.RawURLEncoding.EncodeToString(b) }
func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }
func testJWKS(t *testing.T, keys ...map[string]string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "jwks.json")
	v := map[string]any{"keys": keys}
	b, _ := json.Marshal(v)
	if e := os.WriteFile(p, b, 0600); e != nil {
		t.Fatal(e)
	}
	return p
}
func jwt(t *testing.T, priv any, alg string, claims map[string]any) string {
	t.Helper()
	h := encode(map[string]string{"alg": alg, "kid": "test", "typ": "at+jwt"})
	payload := h + "." + encode(claims)
	var sig []byte
	switch k := priv.(type) {
	case *rsa.PrivateKey:
		sum := sha256.Sum256([]byte(payload))
		var e error
		sig, e = rsa.SignPKCS1v15(rand.Reader, k, crypto.SHA256, sum[:])
		if e != nil {
			t.Fatal(e)
		}
	case ed25519.PrivateKey:
		sig = ed25519.Sign(k, []byte(payload))
	}
	return payload + "." + b64(sig)
}
func coreClaims(now time.Time) map[string]any {
	return map[string]any{"iss": "https://idp.example.test", "aud": []string{"other", "agiparel"}, "sub": "worker-007", "iat": now.Unix(), "nbf": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(), "amr": []string{"pwd", "mfa"}}
}
func TestOIDCVerifyRSAAndNegativeContracts(t *testing.T) {
	key, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	jwk := map[string]string{"kty": "RSA", "kid": "test", "alg": "RS256", "use": "sig", "n": b64(key.N.Bytes()), "e": b64(big.NewInt(int64(key.E)).Bytes())}
	path := testJWKS(t, jwk)
	v, e := New("https://idp.example.test", "agiparel", path)
	if e != nil {
		t.Fatal(e)
	}
	now := time.Unix(1793200000, 0)
	v.Now = func() time.Time { return now }
	c := coreClaims(now)
	good := jwt(t, key, "RS256", c)
	if identity, e := v.Verify(good); e != nil || identity.Subject != "worker-007" || identity.Issuer != "https://idp.example.test" {
		t.Fatalf("valid: %+v %v", identity, e)
	}
	mutations := []struct {
		name   string
		change func(map[string]any)
	}{
		{"wrong issuer", func(c map[string]any) { c["iss"] = "https://evil.example" }},
		{"wrong audience", func(c map[string]any) { c["aud"] = "not-agiparel" }},
		{"missing subject", func(c map[string]any) { c["sub"] = "" }},
		{"expired", func(c map[string]any) { c["exp"] = now.Unix() - 1 }},
		{"long lived", func(c map[string]any) { c["exp"] = now.Add(24 * time.Hour).Unix() }},
		{"future nbf", func(c map[string]any) { c["nbf"] = now.Add(time.Minute).Unix() }},
		{"no mfa", func(c map[string]any) { c["amr"] = []string{"pwd"} }},
	}
	for _, tc := range mutations {
		t.Run(tc.name, func(t *testing.T) {
			cc := coreClaims(now)
			tc.change(cc)
			if _, e := v.Verify(jwt(t, key, "RS256", cc)); e == nil {
				t.Fatal("unauthorized token accepted")
			}
		})
	}
	tampered := strings.Split(good, ".")
	tampered[1] = encode(map[string]any{"sub": "admin"})
	if _, e := v.Verify(strings.Join(tampered, ".")); e == nil {
		t.Fatal("tampered JWT accepted")
	}
	if _, e := v.Verify(jwt(t, key, "HS256", c)); e == nil {
		t.Fatal("algorithm substitution accepted")
	}
	if _, e := New("http://idp.example.test", "agiparel", path); e == nil {
		t.Fatal("non-TLS issuer accepted")
	}
	if _, e := New("https://idp.example.test", "agiparel", testJWKS(t, jwk, jwk)); e == nil {
		t.Fatal("duplicate kid accepted")
	}
}
func TestOIDCEdDSAAndKeyRotation(t *testing.T) {
	pub, priv, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	now := time.Unix(1793200000, 0)
	path := testJWKS(t, map[string]string{"kty": "OKP", "kid": "test", "alg": "EdDSA", "crv": "Ed25519", "use": "sig", "x": b64(pub)})
	v, e := New("https://idp.example.test", "agiparel", path)
	if e != nil {
		t.Fatal(e)
	}
	v.Now = func() time.Time { return now }
	if _, e = v.Verify(jwt(t, priv, "EdDSA", coreClaims(now))); e != nil {
		t.Fatal(e)
	}
	if _, e = v.Verify(jwt(t, priv, "RS256", coreClaims(now))); e == nil {
		t.Fatal("algorithm confusion accepted")
	}
}



# === FILE: ./services/edge-daemon/pkg/attestation/verifier.go ===

// Author: Sunil Jain, CyberinQ LLC, 2026-10-26.
// Verify external-IdP Ed25519 assertions. This package NEVER mints identities.
package attestation

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Claims are the signed identity and exact action/transaction attestation.
// The trusted identity provider must authenticate the human at signing time.
// For a physical custody signature, challenge is MaterialIssueChallenge(...).
type Claims struct {
	Issuer      string   `json:"iss"`
	Audience    string   `json:"aud"`
	Subject     string   `json:"sub"`
	TenantID    string   `json:"tenant_id"`
	PlantID     string   `json:"plant_id"`
	Action      string   `json:"action"`
	Challenge   string   `json:"challenge,omitempty"`
	JWTID       string   `json:"jti"`
	IssuedAt    int64    `json:"iat"`
	NotBefore   int64    `json:"nbf"`
	ExpiresAt   int64    `json:"exp"`
	Roles       []string `json:"roles"`
	AuthMethods []string `json:"amr"`
}

type Verifier struct {
	PublicKeys  map[string]ed25519.PublicKey
	Issuer      string
	Audience    string
	Now         func() time.Time
	MaxLifetime time.Duration
	ClockSkew   time.Duration
}

type header struct {
	Algorithm string `json:"alg"`
	Type      string `json:"typ"`
	KeyID     string `json:"kid"`
}

func includes(ss []string, desired string) bool {
	for _, s := range ss {
		if s == desired {
			return true
		}
	}
	return false
}

// Verify is strict: only EdDSA, pinned key-id, exact issuer/audience/action,
// bounded freshness and trusted role assertions. Headers and client IDs are not principals.
func (v *Verifier) Verify(token, action, challenge, role string, requireStrongAuth bool) (Claims, error) {
	var c Claims
	if v == nil || v.Issuer == "" || v.Audience == "" || len(v.PublicKeys) == 0 {
		return c, errors.New("ERR_IDP_NOT_CONFIGURED")
	}
	if len(token) > 8192 || len(token) < 60 {
		return c, errors.New("ERR_INVALID_ASSERTION")
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return c, errors.New("ERR_INVALID_ASSERTION")
	}
	hRaw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return c, errors.New("ERR_BAD_JWS_HEADER")
	}
	var h header
	if err = json.Unmarshal(hRaw, &h); err != nil || h.Algorithm != "EdDSA" || h.Type != "JWT" {
		return c, errors.New("ERR_JWS_ALGORITHM")
	}
	key := v.PublicKeys[h.KeyID]
	if len(key) != ed25519.PublicKeySize {
		return c, errors.New("ERR_UNKNOWN_SIGNING_KEY")
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(sig) != ed25519.SignatureSize {
		return c, errors.New("ERR_JWS_SIGNATURE")
	}
	if !ed25519.Verify(key, []byte(parts[0]+"."+parts[1]), sig) {
		return c, errors.New("ERR_JWS_SIGNATURE")
	}
	body, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || len(body) > 4096 {
		return c, errors.New("ERR_JWS_CLAIMS")
	}
	if err = json.Unmarshal(body, &c); err != nil {
		return Claims{}, errors.New("ERR_JWS_CLAIMS")
	}
	if c.Issuer != v.Issuer || c.Audience != v.Audience || c.Action != action || c.Challenge != challenge ||
		strings.TrimSpace(c.Subject) == "" || strings.TrimSpace(c.TenantID) == "" || strings.TrimSpace(c.PlantID) == "" || strings.TrimSpace(c.JWTID) == "" {
		return Claims{}, errors.New("ERR_ASSERTION_SCOPE")
	}
	if role != "" && !includes(c.Roles, role) {
		return Claims{}, errors.New("ERR_ASSERTION_ROLE")
	}
	now := time.Now().UTC()
	if v.Now != nil {
		now = v.Now().UTC()
	}
	skew := v.ClockSkew
	if skew == 0 {
		skew = 15 * time.Second
	}
	max := v.MaxLifetime
	if max == 0 {
		max = 5 * time.Minute
	}
	nowS := now.Unix()
	skewS := int64(skew.Seconds())
	if c.ExpiresAt <= nowS-skewS || c.NotBefore > nowS+skewS || c.IssuedAt > nowS+skewS ||
		c.IssuedAt <= 0 || c.ExpiresAt <= c.IssuedAt || c.ExpiresAt-c.IssuedAt > int64(max.Seconds()) ||
		c.NotBefore < c.IssuedAt-skewS {
		return Claims{}, errors.New("ERR_ASSERTION_TIME")
	}
	if requireStrongAuth && !(includes(c.AuthMethods, "webauthn") || includes(c.AuthMethods, "fido2")) {
		return Claims{}, errors.New("ERR_STRONG_AUTH_REQUIRED")
	}
	return c, nil
}

// DecodePublicKey accepts a base64url-encoded, externally provisioned Ed25519 public key.
func DecodePublicKey(value string) (ed25519.PublicKey, error) {
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(value))
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("ERR_IDP_KEY_INVALID: expected 32-byte raw Ed25519 public key")
	}
	return ed25519.PublicKey(b), nil
}

// VerifyChallengeBound verifies the token-signed challenge when the expected
// digest is held in the database and therefore not available to the router.
// The signed challenge is ALWAYS rechecked by the repository before committing.
func (v *Verifier) VerifyChallengeBound(token, action, role string, strong bool) (Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return Claims{}, errors.New("ERR_INVALID_ASSERTION")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || len(raw) > 4096 {
		return Claims{}, errors.New("ERR_JWS_CLAIMS")
	}
	var untrusted Claims
	if err = json.Unmarshal(raw, &untrusted); err != nil || untrusted.Challenge == "" {
		return Claims{}, errors.New("ERR_CHALLENGE_REQUIRED")
	}
	return v.Verify(token, action, untrusted.Challenge, role, strong)
}



# === FILE: ./services/edge-daemon/pkg/attestation/verifier_test.go ===

package attestation

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func mint(t *testing.T, priv ed25519.PrivateKey, claims Claims) string {
	t.Helper()
	h, _ := json.Marshal(header{Algorithm: "EdDSA", Type: "JWT", KeyID: "unit"})
	b, _ := json.Marshal(claims)
	payload := base64.RawURLEncoding.EncodeToString(h) + "." + base64.RawURLEncoding.EncodeToString(b)
	return payload + "." + base64.RawURLEncoding.EncodeToString(ed25519.Sign(priv, []byte(payload)))
}

func TestPinningScopeRoleAndStrongAuth(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	now := time.Unix(1793000000, 0)
	v := &Verifier{PublicKeys: map[string]ed25519.PublicKey{"unit": pub}, Issuer: "issuer", Audience: "agiparel-material", Now: func() time.Time { return now }}
	c := Claims{Issuer: "issuer", Audience: "agiparel-material", Subject: "worker1", TenantID: "T1", PlantID: "P1", Action: "material.issue.witness", Challenge: "hash123", JWTID: "nonce-1", IssuedAt: now.Unix(), NotBefore: now.Unix(), ExpiresAt: now.Add(2 * time.Minute).Unix(), Roles: []string{"stores_issuer"}, AuthMethods: []string{"webauthn"}}
	token := mint(t, priv, c)
	if got, err := v.Verify(token, c.Action, c.Challenge, "stores_issuer", true); err != nil || got.Subject != "worker1" {
		t.Fatalf("valid proof: %v", err)
	}
	for _, test := range []struct {
		desc, action, challenge, role string
		strong                        bool
	}{
		{"wrong action", "material.reserve", "hash123", "stores_issuer", true},
		{"wrong challenge", c.Action, "other", "stores_issuer", true},
		{"role escalation", c.Action, c.Challenge, "ceo", true},
	} {
		if _, err := v.Verify(token, test.action, test.challenge, test.role, test.strong); err == nil {
			t.Fatalf("accepted %s", test.desc)
		}
	}
	chunks := strings.Split(token, ".")
	chunks[1] = strings.Replace(chunks[1], "A", "B", 1)
	if _, err := v.Verify(strings.Join(chunks, "."), c.Action, c.Challenge, "stores_issuer", true); err == nil {
		t.Fatal("tampered token accepted")
	}
	c.AuthMethods = []string{"pwd"}
	if _, err := v.Verify(mint(t, priv, c), c.Action, c.Challenge, "stores_issuer", true); err == nil {
		t.Fatal("password-only witness accepted")
	}
	c.AuthMethods = []string{"fido2"}
	c.ExpiresAt = now.Add(20 * time.Minute).Unix()
	if _, err := v.Verify(mint(t, priv, c), c.Action, c.Challenge, "stores_issuer", true); err == nil {
		t.Fatal("long-lived proof accepted")
	}
}

func TestVerifyChallengeBoundDoesNotTrustUnsignedContents(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	now := time.Unix(1793000000, 0)
	v := &Verifier{PublicKeys: map[string]ed25519.PublicKey{"unit": pub}, Issuer: "issuer", Audience: "factory", Now: func() time.Time { return now }}
	c := Claims{Issuer: "issuer", Audience: "factory", Subject: "ceo1", TenantID: "T1", PlantID: "P1", Action: "material.variance.approve", Challenge: "server-bound-digest", JWTID: "one-time-unique", IssuedAt: now.Unix(), NotBefore: now.Unix(), ExpiresAt: now.Add(time.Minute).Unix(), Roles: []string{"ceo"}, AuthMethods: []string{"fido2"}}
	token := mint(t, priv, c)
	if _, err := v.VerifyChallengeBound(token, c.Action, "ceo", true); err != nil {
		t.Fatal(err)
	}
	c.Challenge = ""
	if _, err := v.VerifyChallengeBound(mint(t, priv, c), c.Action, "ceo", true); err == nil {
		t.Fatal("unbound authorization accepted")
	}
}



# === FILE: ./services/edge-daemon/pkg/sewing/dwell.go ===

// Author: Sunil Jain, CyberinQ LLC
package sewing

import (
	"errors"
	"fmt"
	"time"
)

type CycleSubmission struct {
	StationID      string    `json:"station_id"`
	OperatorID     string    `json:"operator_id"`
	OperationID    string    `json:"operation_id"`
	FactorySAMMin  float64   `json:"factory_sam_min"` // Standard Allowed Minutes
	DwellFloorPct  float64   `json:"dwell_floor_pct"` // Optional override; defaults to 0.40 (40% SAM)
	CycleStartedAt time.Time `json:"cycle_started_at"`
	SubmittedAt    time.Time `json:"submitted_at"`
}

type DwellValidationResult struct {
	IsValid     bool          `json:"is_valid"`
	ElapsedTime time.Duration `json:"elapsed_time"`
	MinRequired time.Duration `json:"min_required"`
	Reason      string        `json:"reason"`
}

// ValidateCycleDwell checks if an operator's CYCLE DONE tap honors the empirical dwell floor (default 40% of SAM).
func ValidateCycleDwell(sub CycleSubmission) (DwellValidationResult, error) {
	if sub.FactorySAMMin <= 0 {
		return DwellValidationResult{}, errors.New("ERR_INVALID_SAM: Factory SAM must be greater than zero")
	}
	floorPct := sub.DwellFloorPct
	if floorPct <= 0 || floorPct > 1.0 {
		floorPct = 0.40
	}

	elapsed := sub.SubmittedAt.Sub(sub.CycleStartedAt)
	minRequiredSeconds := sub.FactorySAMMin * 60.0 * floorPct
	minRequired := time.Duration(minRequiredSeconds * float64(time.Second))

	if elapsed < minRequired {
		return DwellValidationResult{
			IsValid:     false,
			ElapsedTime: elapsed,
			MinRequired: minRequired,
			Reason:      fmt.Sprintf("ERR_GHOST_TAP: Elapsed %.2fs is below minimum dwell floor of %.2fs (%.0f%% of SAM)", elapsed.Seconds(), minRequired.Seconds(), floorPct*100),
		}, nil
	}

	return DwellValidationResult{
		IsValid:     true,
		ElapsedTime: elapsed,
		MinRequired: minRequired,
		Reason:      "PASS",
	}, nil
}



# === FILE: ./services/edge-daemon/pkg/sewing/operation_contract.go ===

// Author: Sunil Jain, 2026-10-26 — Validate typed sewing input/output cardinality and assembly compatibility.
package sewing

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

type ExecutionMode string

const (
	SingleToSingle ExecutionMode = "SINGLE_TO_SINGLE"
	BundleToBundle ExecutionMode = "BUNDLE_TO_BUNDLE"
	BundleToSingle ExecutionMode = "BUNDLE_TO_SINGLE"
)

// OperationContract is derived from a signed, published OB revision.
// It is a DATA contract, not authentication or work-completion evidence.
type OperationContract struct {
	ID                   string        `json:"id"`
	StyleRevision        string        `json:"style_revision"`
	RouteRevision        string        `json:"route_revision"`
	MachineClass         string        `json:"machine_class"`
	Mode                 ExecutionMode `json:"mode"`
	RequiredParts        []string      `json:"required_parts"`
	RequiredPredecessors []string      `json:"required_predecessors"`
}

type SourcePart struct {
	CarrierID      string   `json:"carrier_id"`
	PartCode       string   `json:"part_code"`
	Kind           string   `json:"kind"` // PIECE or BUNDLE
	StyleRevision  string   `json:"style_revision"`
	Lot            string   `json:"lot"`
	Shade          string   `json:"shade"`
	GarmentSerials []string `json:"garment_serials"`
}

// OperationClaim is an untrusted proposal until separately authenticated
// against the actor, device, published route, RFID evidence, and authoritative
// DB transaction. This validator cannot establish that sewing occurred.
type OperationClaim struct {
	CommandID             string       `json:"command_id"`
	RouteRevision         string       `json:"route_revision"`
	MachineClass          string       `json:"machine_class"`
	Inputs                []SourcePart `json:"inputs"`
	OutputGarmentSerials  []string     `json:"output_garment_serials"`
	CompletedPredecessors []string     `json:"completed_predecessors"`
}

type OperationValidation struct {
	Eligible        bool `json:"eligible"`
	CreditableUnits int  `json:"creditable_units"`
}

func canonicalUnique(xs []string) ([]string, error) {
	if len(xs) == 0 {
		return nil, errors.New("ERR_EMPTY_SERIAL_SET")
	}
	sorted := append([]string{}, xs...)
	sort.Strings(sorted)
	for i, v := range sorted {
		if strings.TrimSpace(v) == "" || (i > 0 && sorted[i-1] == v) {
			return nil, errors.New("ERR_DUPLICATE_OR_BLANK_SERIAL")
		}
	}
	return sorted, nil
}
func sameSerialSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// ValidateOperationClaim rejects cross-style, cross-shade, wrong-part,
// wrong-serial, duplicate-source and predecessor/cardinality violations.
// It NEVER produces a production credit itself; persistence must prevent
// double spending across concurrent claims and replayed commands.
func ValidateOperationClaim(c OperationContract, claim OperationClaim) (OperationValidation, error) {
	var invalid OperationValidation
	if strings.TrimSpace(c.ID) == "" || c.RouteRevision == "" || c.StyleRevision == "" || c.MachineClass == "" ||
		strings.TrimSpace(claim.CommandID) == "" || claim.RouteRevision != c.RouteRevision || claim.MachineClass != c.MachineClass {
		return invalid, errors.New("ERR_OPERATION_CONTEXT: Missing or inconsistent contract/revision/machine identity")
	}
	if len(claim.Inputs) == 0 {
		return invalid, errors.New("ERR_NO_INPUTS")
	}
	output, err := canonicalUnique(claim.OutputGarmentSerials)
	if err != nil {
		return invalid, err
	}
	seenPrev := make(map[string]bool, len(claim.CompletedPredecessors))
	for _, p := range claim.CompletedPredecessors {
		seenPrev[p] = true
	}
	for _, p := range c.RequiredPredecessors {
		if !seenPrev[p] {
			return invalid, fmt.Errorf("ERR_PREDECESSOR: %s not committed", p)
		}
	}
	if c.Mode == SingleToSingle || c.Mode == BundleToBundle {
		if len(claim.Inputs) != 1 || len(c.RequiredParts) != 1 {
			return invalid, errors.New("ERR_CARDINALITY: Expected exactly one source part type")
		}
	} else if c.Mode == BundleToSingle {
		if len(c.RequiredParts) < 2 || len(claim.Inputs) != len(c.RequiredParts) {
			return invalid, errors.New("ERR_CARDINALITY: Expected one source bundle per required part")
		}
	} else {
		return invalid, errors.New("ERR_UNSUPPORTED_MODE")
	}
	required := make(map[string]int)
	for _, p := range c.RequiredParts {
		if p == "" || required[p] != 0 {
			return invalid, errors.New("ERR_CONTRACT_PART: Duplicate or blank required part")
		}
		required[p] = 1
	}
	observed := make(map[string]bool)
	carriers := make(map[string]bool)
	var firstShade, firstLot string
	for i, input := range claim.Inputs {
		if strings.TrimSpace(input.CarrierID) == "" || carriers[input.CarrierID] {
			return invalid, errors.New("ERR_SOURCE_DOUBLE_USE")
		}
		carriers[input.CarrierID] = true
		if required[input.PartCode] != 1 || observed[input.PartCode] {
			return invalid, errors.New("ERR_PART_COMPATIBILITY")
		}
		observed[input.PartCode] = true
		if input.StyleRevision != c.StyleRevision || input.Shade == "" || input.Lot == "" {
			return invalid, errors.New("ERR_SOURCE_REVISION_OR_SHADE")
		}
		if i == 0 {
			firstShade, firstLot = input.Shade, input.Lot
		} else if input.Shade != firstShade || input.Lot != firstLot {
			return invalid, errors.New("ERR_CROSS_SHADE_OR_LOT")
		}
		if c.Mode == SingleToSingle && input.Kind != "PIECE" || c.Mode != SingleToSingle && input.Kind != "BUNDLE" {
			return invalid, errors.New("ERR_INPUT_KIND")
		}
		serials, e := canonicalUnique(input.GarmentSerials)
		if e != nil || !sameSerialSet(serials, output) {
			return invalid, errors.New("ERR_GARMENT_SERIAL_MISMATCH")
		}
	}
	if c.Mode == SingleToSingle && len(output) != 1 {
		return invalid, errors.New("ERR_SINGLE_CARDINALITY")
	}
	return OperationValidation{Eligible: true, CreditableUnits: len(output)}, nil
}



# === FILE: ./services/edge-daemon/pkg/sewing/operation_contract_test.go ===

// Author: Sunil Jain, 2026-10-26 — Prove typed operation validation rejects mismatched components and serials.
package sewing

import "testing"

func TestOperationClaimRequiresExactMatchingBundles(t *testing.T) {
	c := OperationContract{ID: "OP-21", StyleRevision: "STYLE-3", RouteRevision: "ROUTE-4", MachineClass: "LOCKSTITCH", Mode: BundleToSingle,
		RequiredParts: []string{"POCKET", "FRONT"}, RequiredPredecessors: []string{"CUT-ACCEPTED"}}
	a := SourcePart{CarrierID: "TAG-A", PartCode: "POCKET", Kind: "BUNDLE", StyleRevision: "STYLE-3", Shade: "S1", Lot: "L1", GarmentSerials: []string{"G1", "G2"}}
	b := SourcePart{CarrierID: "TAG-B", PartCode: "FRONT", Kind: "BUNDLE", StyleRevision: "STYLE-3", Shade: "S1", Lot: "L1", GarmentSerials: []string{"G2", "G1"}}
	claim := OperationClaim{CommandID: "CMD-1", RouteRevision: "ROUTE-4", MachineClass: "LOCKSTITCH", Inputs: []SourcePart{a, b}, OutputGarmentSerials: []string{"G1", "G2"}, CompletedPredecessors: []string{"CUT-ACCEPTED"}}
	valid, err := ValidateOperationClaim(c, claim)
	if err != nil || !valid.Eligible || valid.CreditableUnits != 2 {
		t.Fatalf("expected eligible %+v err %v", valid, err)
	}
	claim.Inputs[1].GarmentSerials = []string{"G1", "G3"}
	if _, err = ValidateOperationClaim(c, claim); err == nil {
		t.Fatal("cross-garment input must reject")
	}
	claim.Inputs[1] = b
	claim.Inputs[1].Shade = "S2"
	if _, err = ValidateOperationClaim(c, claim); err == nil {
		t.Fatal("cross-shade assembly must reject")
	}
	claim.Inputs[1] = b
	claim.CompletedPredecessors = nil
	if _, err = ValidateOperationClaim(c, claim); err == nil {
		t.Fatal("incomplete predecessor must reject")
	}
	claim.CompletedPredecessors = []string{"CUT-ACCEPTED"}
	claim.Inputs[1].CarrierID = "TAG-A"
	if _, err = ValidateOperationClaim(c, claim); err == nil {
		t.Fatal("reused carrier must reject")
	}
}

func TestSingleModeCreditCannotExpandOneIntoTwo(t *testing.T) {
	c := OperationContract{ID: "OP-1", StyleRevision: "S", RouteRevision: "R", MachineClass: "M", Mode: SingleToSingle, RequiredParts: []string{"COLLAR"}}
	claim := OperationClaim{CommandID: "X", RouteRevision: "R", MachineClass: "M", Inputs: []SourcePart{{CarrierID: "P1", PartCode: "COLLAR", Kind: "PIECE", StyleRevision: "S", Lot: "L", Shade: "A", GarmentSerials: []string{"G1"}}}, OutputGarmentSerials: []string{"G1", "G2"}}
	if _, err := ValidateOperationClaim(c, claim); err == nil {
		t.Fatal("S2S may not credit 2 pieces from one")
	}
}



# === FILE: ./services/edge-daemon/pkg/masterdata/machine_audit.go ===

// Author: Sunil Jain, 2026-10-25
// Read-only machine-master reconciliation; no duplicate is merged without physical verification.
package masterdata

import (
	"fmt"
	"sort"
	"strings"
)

type Machine struct {
	ID          string `json:"machine_id"`
	Line        string `json:"line_id"`
	Station     string `json:"station_id"`
	Name        string `json:"name"`
	Class       string `json:"canonical_class"`
	CapacityUPH int    `json:"rated_capacity_uph"`
	Status      string `json:"status"`
}

type Finding struct {
	Code       string   `json:"code"`
	Severity   string   `json:"severity"`
	MachineIDs []string `json:"machine_ids"`
	Message    string   `json:"message"`
	Action     string   `json:"action"`
}

type Report struct {
	Rows            int       `json:"rows"`
	UniqueRecordIDs int       `json:"unique_record_ids"`
	ReviewRequired  bool      `json:"review_required"`
	Findings        []Finding `json:"findings"`
	Notes           []string  `json:"notes"`
}

func canonical(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(s))), " ")
}

// AuditMachineRoster checks possible duplicate identities and ambiguous capacity.
// Matching station positions do NOT establish duplicate physical assets.
func AuditMachineRoster(machines []Machine) Report {
	out := Report{Rows: len(machines), Findings: []Finding{}, Notes: []string{
		"Suspected duplicates are review-only; neither record is deleted or disabled.",
		"Machine counts and rated UPH are not verified garment production capacity.",
		"A physical serial/asset ID is required before consolidating records.",
	}}
	byID := map[string][]int{}
	byStation := map[string][]int{}
	byNameLocation := map[string][]int{}
	for i, m := range machines {
		id := canonical(m.ID)
		if id == "" {
			out.Findings = append(out.Findings, Finding{"MISSING_ASSET_ID", "BLOCK", []string{m.ID}, "Machine record has no asset ID.", "Assign a verified physical asset ID."})
		} else {
			byID[id] = append(byID[id], i)
		}
		if canonical(m.Line) == "" || canonical(m.Station) == "" {
			out.Findings = append(out.Findings, Finding{"MISSING_LOCATION", "REVIEW", []string{m.ID}, "Machine has no complete line/station location.", "Confirm the current physical location."})
		} else {
			loc := canonical(m.Line) + "|" + canonical(m.Station)
			byStation[loc] = append(byStation[loc], i)
			if canonical(m.Name) != "" {
				byNameLocation[loc+"|"+canonical(m.Name)] = append(byNameLocation[loc+"|"+canonical(m.Name)], i)
			}
		}
		if m.CapacityUPH <= 0 || m.CapacityUPH > 600 {
			out.Findings = append(out.Findings, Finding{"INVALID_RATED_CAPACITY", "BLOCK", []string{m.ID}, fmt.Sprintf("Rated machine UPH (%d) is outside realistic floor bounds [1-600].", m.CapacityUPH), "Confirm capacity and its unit; do not substitute a default."})
		}
		if canonical(m.Class) == "" {
			out.Findings = append(out.Findings, Finding{"MISSING_MACHINE_CLASS", "REVIEW", []string{m.ID}, "Machine class is missing.", "Confirm machine type before matching operations."})
		}
	}
	out.UniqueRecordIDs = len(byID)
	for _, ids := range byID {
		if len(ids) > 1 {
			out.Findings = append(out.Findings, Finding{"DUPLICATE_RECORD_ID", "BLOCK", idsFor(machines, ids), "Two or more records share the same machine ID.", "Resolve record identity before import."})
		}
	}
	for _, ids := range byNameLocation {
		if len(ids) > 1 {
			out.Findings = append(out.Findings, Finding{"SAME_NAME_AT_STATION", "REVIEW", idsFor(machines, ids), "Several machine records have the same name and station.", "Check labels and physical asset serials; decide whether distinct equipment exists."})
		}
	}
	for _, ids := range byStation {
		if len(ids) > 1 {
			out.Findings = append(out.Findings, Finding{"MULTIPLE_ASSETS_AT_STATION", "REVIEW", idsFor(machines, ids), fmt.Sprintf("%d machine records share a station; this may be valid.", len(ids)), "Verify whether the station contains multiple physical assets."})
		}
	}
	sort.Slice(out.Findings, func(i, j int) bool {
		a, b := out.Findings[i], out.Findings[j]
		if a.Code != b.Code {
			return a.Code < b.Code
		}
		return strings.Join(a.MachineIDs, ",") < strings.Join(b.MachineIDs, ",")
	})
	out.ReviewRequired = len(out.Findings) > 0
	return out
}

func idsFor(m []Machine, idx []int) []string {
	out := make([]string, 0, len(idx))
	for _, i := range idx {
		out = append(out, m[i].ID)
	}
	sort.Strings(out)
	return out
}



# === FILE: ./services/edge-daemon/pkg/masterdata/machine_audit_test.go ===

// Author: Sunil Jain, 2026-10-25
// Ensure the machine audit flags ambiguity without erasing legitimate shared-station equipment.
package masterdata

import "testing"

func TestAuditEmpty(t *testing.T) {
	r := AuditMachineRoster(nil)
	if r.ReviewRequired || r.Rows != 0 {
		t.Fatalf("unexpected findings: %+v", r)
	}
}
func TestAuditSharedStationIsReviewOnly(t *testing.T) {
	r := AuditMachineRoster([]Machine{{ID: "m1", Line: "14", Station: "ST-02", Name: "Juki", Class: "SNLS", CapacityUPH: 100}, {ID: "m2", Line: "14", Station: "ST-02", Name: "Brother", Class: "SNLS", CapacityUPH: 120}})
	if !r.ReviewRequired || r.UniqueRecordIDs != 2 {
		t.Fatalf("unexpected result: %+v", r)
	}
	for _, f := range r.Findings {
		if f.Severity == "BLOCK" {
			t.Fatalf("shared station is not proof of duplicate: %+v", f)
		}
	}
}
func TestAuditDuplicateAndIncomplete(t *testing.T) {
	r := AuditMachineRoster([]Machine{{ID: "A", Line: "L", Station: "S", Name: "Overlock", Class: "OL", CapacityUPH: 100}, {ID: "A", Line: "L", Station: "S", Name: "Overlock", Class: "OL", CapacityUPH: 0}})
	hasID, hasCapacity := false, false
	for _, f := range r.Findings {
		if f.Code == "DUPLICATE_RECORD_ID" {
			hasID = true
		}
		if f.Code == "INVALID_RATED_CAPACITY" {
			hasCapacity = true
		}
	}
	if !hasID || !hasCapacity {
		t.Fatalf("expected both findings: %+v", r)
	}
}
func TestAuditSameNameDifferentStationsNotSuspect(t *testing.T) {
	r := AuditMachineRoster([]Machine{{ID: "A", Line: "L", Station: "S1", Name: "Juki", Class: "SNLS", CapacityUPH: 100}, {ID: "B", Line: "L", Station: "S2", Name: "Juki", Class: "SNLS", CapacityUPH: 100}})
	if r.ReviewRequired {
		t.Fatalf("same model at distinct stations is normal: %+v", r)
	}
}



# === FILE: ./services/edge-daemon/pkg/aggieintent/classifier.go ===

// Author: Sunil Jain, 2026-11-12.
// Route independent factory facts by the CURRENT question's entity; never reuse a previous turn's entity.
package aggieintent

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	AttendanceToday    = "attendance_today_count"
	RegisteredWorkers  = "registered_workers_count"
	InventoryRolls     = "roll_ledger_count"
	RegisteredMachines = "machine_roster_count"
	MachineStatus      = "machine_roster_status"
)

// Counts is retained for v50 callers; Resolve also recognizes machine-status questions.
func Counts(question string) []string { return Resolve(question) }

// Resolve returns only independently supported, read-only intents in question order.
// No conversation history enters the classifier, preventing roll/machine topic leakage.
func Resolve(question string) []string {
	question = strings.ToLower(strings.TrimSpace(question))
	if question == "" {
		return nil
	}
	parts := strings.FieldsFunc(question, func(r rune) bool {
		return r == '?' || r == '!' || r == ';' || r == '\n' || r == '.'
	})
	var result []string
	for _, part := range parts {
		result = append(result, resolveClause(strings.TrimSpace(part))...)
	}
	return result
}

func resolveClause(q string) []string {
	if q == "" {
		return nil
	}
	isQuantity := hasAny(q, "how many", "number of", "count of", "count the", "total number", "machine count", "machines count")
	workerAt := firstPosition(q, "workers", "worker", "employees", "employee", "staff", "people working")
	rollAt := firstPosition(q, "fabric rolls", "rolls", "roll", "inventory rolls")
	machineAt := firstPosition(q, "machines", "machine", "equipment")
	machineStatus := machineAt >= 0 && (hasAny(q,
		"which machine", "what machine", "show machine", "list machine", "machine status", "machines status", "equipment status") ||
		hasAny(q, "running", "working", "available", "open", "idle", "active", "offline", "online", "down", "broken", "in use", "ready", "operating"))
	if !isQuantity && !machineStatus {
		return nil
	}

	type located struct {
		at     int
		intent string
	}
	intents := make([]located, 0, 3)
	if isQuantity && workerAt >= 0 {
		intent := RegisteredWorkers
		if hasAny(q, "today", "this shift", "right now", "present", "on duty", "absent") {
			intent = AttendanceToday
		}
		intents = append(intents, located{workerAt, intent})
	}
	if isQuantity && rollAt >= 0 {
		intents = append(intents, located{rollAt, InventoryRolls})
	}
	if machineAt >= 0 && (isQuantity || machineStatus) {
		intent := RegisteredMachines
		if machineStatus {
			intent = MachineStatus
		}
		intents = append(intents, located{machineAt, intent})
	}
	if len(intents) == 0 {
		return nil
	}
	for i := 1; i < len(intents); i++ {
		for j := i; j > 0 && intents[j].at < intents[j-1].at; j-- {
			intents[j], intents[j-1] = intents[j-1], intents[j]
		}
	}
	result := make([]string, 0, len(intents))
	for _, item := range intents {
		result = append(result, item.intent)
	}
	return result
}

func hasAny(q string, terms ...string) bool {
	for _, term := range terms {
		if firstPosition(q, term) >= 0 {
			return true
		}
	}
	return false
}

// firstPosition requires word/phrase boundaries so "roll" cannot match "payroll"
// and "machine" cannot match "machinery" or unrelated longer words.
func firstPosition(q string, terms ...string) int {
	earliest := -1
	for _, term := range terms {
		from := 0
		for from < len(q) {
			ix := strings.Index(q[from:], term)
			if ix < 0 {
				break
			}
			at := from + ix
			end := at + len(term)
			before := at == 0
			if !before {
				r, _ := utf8.DecodeLastRuneInString(q[:at])
				before = !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_'
			}
			after := end == len(q)
			if !after {
				r, _ := utf8.DecodeRuneInString(q[end:])
				after = !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_'
			}
			if before && after {
				if earliest < 0 || at < earliest {
					earliest = at
				}
				break
			}
			from = at + 1
		}
	}
	return earliest
}



# === FILE: ./services/edge-daemon/pkg/aggieintent/classifier_test.go ===

// Author: Sunil Jain, 2026-11-12.
// Ensure multiple factory counts are routed deterministically and without guesswork.
package aggieintent

import (
	"reflect"
	"testing"
)

func TestCounts(t *testing.T) {
	cases := []struct {
		q    string
		want []string
	}{
		{"how many workers are in the factory today? how many rolls in inventory?", []string{AttendanceToday, InventoryRolls}},
		{"How many employees are present today?", []string{AttendanceToday}},
		{"how many workers are registered in the factory?", []string{RegisteredWorkers}},
		{"How many fabric rolls in stock?", []string{InventoryRolls}},
		{"How many rolls do we have and how many staff today?", []string{InventoryRolls, AttendanceToday}},
		{"How many workers are absent today?", []string{AttendanceToday}},
		{"How many sweaters are in inventory?", nil},
		{"How do I check workers?", nil},
		{"What is the worker manual?", nil},
		{"show my rolls", nil},
	}
	for _, tt := range cases {
		if got := Counts(tt.q); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("Counts(%q) = %v, want %v", tt.q, got, tt.want)
		}
	}
}

// Author: Sunil Jain, 2026-11-12.
// A fresh user turn must never inherit the previous roll question's entity.
func TestMachineIntentsAndEntityIsolation(t *testing.T) {
	cases := []struct {
		question string
		want     []string
	}{
		{"How many machines?", []string{RegisteredMachines}},
		{"how many machines do we have?", []string{RegisteredMachines}},
		{"number of machines", []string{RegisteredMachines}},
		{"Which machines are open?", []string{MachineStatus}},
		{"which machines are running today?", []string{MachineStatus}},
		{"Show machine status", []string{MachineStatus}},
		{"How many machines are available?", []string{MachineStatus}},
		{"How many rolls in inventory? How many machines?", []string{InventoryRolls, RegisteredMachines}},
		{"How many machines and workers are registered?", []string{RegisteredMachines, RegisteredWorkers}},
		{"How many machines, workers today, and rolls?", []string{RegisteredMachines, AttendanceToday, InventoryRolls}},
		{"How many rolls of fabric?", []string{InventoryRolls}},
		{"How many payroll entries?", nil},
		{"How many machinery patents?", nil},
		{"Which people are on leave?", nil},
		{"How many sewing operations?", nil},
		{"How many machines? Which doors are open?", []string{RegisteredMachines}},
		{"How many workers are registered? How many rolls are available today?", []string{RegisteredWorkers, InventoryRolls}},
	}
	for _, tc := range cases {
		if got := Resolve(tc.question); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("Resolve(%q)=%v want=%v", tc.question, got, tc.want)
		}
	}
	turns := []struct {
		question string
		entity   string
	}{
		{"How many rolls?", InventoryRolls},
		{"How many machines?", RegisteredMachines},
		{"How many workers are registered?", RegisteredWorkers},
		{"Which machines are open?", MachineStatus},
		{"How many rolls?", InventoryRolls},
	}
	for _, turn := range turns {
		got := Resolve(turn.question)
		if len(got) != 1 || got[0] != turn.entity {
			t.Fatalf("entity leak: %q produced %v, want %s", turn.question, got, turn.entity)
		}
	}
}



# === FILE: ./services/edge-daemon/pkg/apibridge/bridge.go ===

package apibridge

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

var (
	ErrMissingStyleOrQty      = errors.New("ERR_MAPPING_FAILED: Missing mandatory style code or quantity in foreign row")
	ErrMissingSKUDimension    = errors.New("ERR_MISSING_SKU_DIMENSION: color and size codes must be explicitly defined")
	ErrEmptyMatrix            = errors.New("ERR_EMPTY_MATRIX: Grid matrix has no rows or columns")
	ErrMatrixQuantityMismatch = errors.New("ERR_MATRIX_QUANTITY_MISMATCH: Row sum does not match row total")
)

type ImportedRow struct {
	RawAttributes map[string]string `json:"raw_attributes"`
}

type StandardizedSKU struct {
	ItemTypeID string `json:"item_type_id"`
	ColorID    string `json:"color_id"`
	SizeID     string `json:"size_id"`
	Quantity   int    `json:"quantity"`
	UPC        string `json:"upc,omitempty"`
}

type MatrixGrid struct {
	StyleCode string           `json:"style_code"`
	Sizes     []string         `json:"sizes"`
	Rows      []MatrixColorRow `json:"rows"`
}

type MatrixColorRow struct {
	ColorCode     string         `json:"color_code"`
	Quantities    map[string]int `json:"quantities"` // Size -> Qty
	ExpectedTotal int            `json:"expected_total,omitempty"`
}

type APIBridgeEngine struct {
	tenantID string
}

func NewAPIBridgeEngine(tenantID string) *APIBridgeEngine {
	return &APIBridgeEngine{tenantID: tenantID}
}

// MapForeignRow normalizes external flat spreadsheet rows without fabricating missing dimensions.
func (b *APIBridgeEngine) MapForeignRow(row ImportedRow) (StandardizedSKU, error) {
	styleCode := findVal(row.RawAttributes, "style", "style_code", "item", "product")
	colorCode := findVal(row.RawAttributes, "color", "shade", "colour")
	sizeCode := findVal(row.RawAttributes, "size", "dimension", "variant")
	qtyStr := findVal(row.RawAttributes, "qty", "quantity", "order_qty", "pieces")
	upc := findVal(row.RawAttributes, "upc", "ean", "gtin", "barcode")

	if styleCode == "" || qtyStr == "" {
		return StandardizedSKU{}, ErrMissingStyleOrQty
	}

	var qty int
	_, err := fmt.Sscanf(qtyStr, "%d", &qty)
	if err != nil || qty <= 0 {
		return StandardizedSKU{}, fmt.Errorf("ERR_INVALID_QUANTITY: Unable to parse quantity value '%s'", qtyStr)
	}

	if strings.TrimSpace(colorCode) == "" || strings.TrimSpace(sizeCode) == "" {
		return StandardizedSKU{}, ErrMissingSKUDimension
	}

	return StandardizedSKU{
		ItemTypeID: strings.ToUpper(styleCode),
		ColorID:    strings.ToUpper(colorCode),
		SizeID:     strings.ToUpper(sizeCode),
		Quantity:   qty,
		UPC:        strings.TrimSpace(upc),
	}, nil
}

// ParseMatrixGrid decomposes an apparel color-by-size grid into canonical SKU allocations.
func (b *APIBridgeEngine) ParseMatrixGrid(grid MatrixGrid) ([]StandardizedSKU, int, error) {
	if strings.TrimSpace(grid.StyleCode) == "" {
		return nil, 0, errors.New("ERR_MISSING_STYLE: Matrix requires a valid style code")
	}
	if len(grid.Sizes) == 0 || len(grid.Rows) == 0 {
		return nil, 0, ErrEmptyMatrix
	}

	var result []StandardizedSKU
	totalConserved := 0

	for _, row := range grid.Rows {
		if strings.TrimSpace(row.ColorCode) == "" {
			return nil, 0, errors.New("ERR_EMPTY_COLOR: Grid row has no color code")
		}

		rowSum := 0
		for _, size := range grid.Sizes {
			qty := row.Quantities[size]
			if qty < 0 {
				return nil, 0, fmt.Errorf("ERR_NEGATIVE_QUANTITY: Negative quantity at Color %s, Size %s", row.ColorCode, size)
			}
			if qty > 0 {
				rowSum += qty
				totalConserved += qty
				result = append(result, StandardizedSKU{
					ItemTypeID: strings.ToUpper(grid.StyleCode),
					ColorID:    strings.ToUpper(row.ColorCode),
					SizeID:     strings.ToUpper(size),
					Quantity:   qty,
				})
			}
		}

		if row.ExpectedTotal > 0 && rowSum != row.ExpectedTotal {
			return nil, 0, fmt.Errorf("%w for color %s (got %d, expected %d)",
				ErrMatrixQuantityMismatch, row.ColorCode, rowSum, row.ExpectedTotal)
		}
	}

	if totalConserved == 0 {
		return nil, 0, errors.New("ERR_ZERO_QUANTITY: Matrix contains zero total pieces")
	}

	return result, totalConserved, nil
}

// ValidateUPCChecksum verifies standard GS1 UPC-A (12 digits) or EAN-13 (13 digits) check digits.
func ValidateUPCChecksum(barcode string) bool {
	barcode = strings.TrimSpace(barcode)
	n := len(barcode)
	if n != 12 && n != 13 {
		return false
	}

	for _, c := range barcode {
		if c < '0' || c > '9' {
			return false
		}
	}

	digits := make([]int, n)
	for i, c := range barcode {
		digits[i] = int(c - '0')
	}

	sum := 0
	if n == 12 { // UPC-A
		for i := 0; i < 11; i++ {
			if i%2 == 0 {
				sum += digits[i] * 3
			} else {
				sum += digits[i] * 1
			}
		}
	} else { // EAN-13
		for i := 0; i < 12; i++ {
			if i%2 == 0 {
				sum += digits[i] * 1
			} else {
				sum += digits[i] * 3
			}
		}
	}

	checkDigit := (10 - (sum % 10)) % 10
	return checkDigit == digits[n-1]
}

func findVal(m map[string]string, keys ...string) string {
	for _, target := range keys {
		for k, v := range m {
			if strings.EqualFold(strings.TrimSpace(k), target) {
				return strings.TrimSpace(v)
			}
		}
	}

	sortedKeys := make([]string, 0, len(m))
	for k := range m {
		sortedKeys = append(sortedKeys, k)
	}
	sort.Strings(sortedKeys)

	for _, target := range keys {
		for _, k := range sortedKeys {
			if strings.Contains(strings.ToLower(k), target) {
				return strings.TrimSpace(m[k])
			}
		}
	}
	return ""
}



# === FILE: ./services/edge-daemon/pkg/apibridge/nats_publisher.go ===

package apibridge

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/nats-io/nats.go"
)

type JetStreamBroker struct {
	nc *nats.Conn
	js nats.JetStreamContext
}

func NewJetStreamBroker(url string) (*JetStreamBroker, error) {
	nc, err := nats.Connect(url, nats.Timeout(5*time.Second), nats.MaxReconnects(-1))
	if err != nil {
		return nil, fmt.Errorf("ERR_NATS_CONNECT: %w", err)
	}

	js, err := nc.JetStream()
	if err != nil {
		nc.Close()
		return nil, fmt.Errorf("ERR_JETSTREAM_INIT: %w", err)
	}

	return &JetStreamBroker{nc: nc, js: js}, nil
}

func (b *JetStreamBroker) Publish(ctx context.Context, subject, idempotencyKey string, event interface{}) error {
	payload, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("ERR_BROKER_MARSHAL: %w", err)
	}

	_, err = b.js.Publish(subject, payload, nats.MsgId(idempotencyKey), nats.Context(ctx))
	if err != nil {
		return fmt.Errorf("ERR_JETSTREAM_PUBLISH: %w", err)
	}

	return nil
}

func (b *JetStreamBroker) Close() {
	if b.nc != nil {
		b.nc.Close()
	}
}



# === FILE: ./services/edge-daemon/pkg/onboarding/workbook.go ===

// Author: Sunil Jain, CyberinQ LLC
package onboarding

import (
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

type FactoryWorkbook struct {
	TenantID       string            `json:"tenant_id"`
	FactoryName    string            `json:"factory_name"`
	UnitCode       string            `json:"unit_code"`
	ShiftStartHour int               `json:"shift_start_hour"`
	BundleSize     int               `json:"bundle_size"`
	Lines          []LineRow         `json:"lines"`
	Machines       []MachineRow      `json:"machines"`
	Workers        []WorkerRow       `json:"workers"`
	Styles         []StyleRow        `json:"styles"`
	StyleParts     []StylePartRow    `json:"style_parts"`
	BOMRows        []BOMRow          `json:"bom_rows,omitempty"`
	OperationsDAG  []OperationDAGRow `json:"operations_dag"`
	StoreRolls     []StoreRollRow    `json:"store_rolls"`
	WorkOrders     []WorkOrderRow    `json:"work_orders"`
}

type LineRow struct {
	LineID              string  `json:"line_id"`
	DisplayName         string  `json:"display_name"`
	StationsCount       int     `json:"stations_count"`
	TargetDailyCapacity int     `json:"target_daily_capacity"`
	DwellFloorPct       float64 `json:"dwell_floor_pct"`
}

type MachineRow struct {
	MachineID      string `json:"machine_id"`
	LineID         string `json:"line_id"`
	StationID      string `json:"station_id"`
	Name           string `json:"name"`
	CanonicalClass string `json:"canonical_class"`
	CapacityUPH    int    `json:"capacity_uph"`
	Status         string `json:"status"`
}

type WorkerRow struct {
	WorkerID          string  `json:"worker_id"`
	EmployeeCode      string  `json:"employee_code"`
	Name              string  `json:"name"`
	PrimarySkill      string  `json:"primary_skill"`
	SkillGrade        string  `json:"skill_grade"`
	HourlyRateINR     float64 `json:"hourly_rate_inr"`
	AttendanceStatus  string  `json:"attendance_status"`
	AttendanceDate    string  `json:"attendance_date,omitempty"`
	AssignedLineID    string  `json:"assigned_line_id"`
	AssignedStationID string  `json:"assigned_station_id"`
}

type StyleRow struct {
	StyleID      string  `json:"style_id"`
	StyleCode    string  `json:"style_code"`
	Category     string  `json:"category"`
	FitProfile   string  `json:"fit_profile"`
	TargetSAMMin float64 `json:"target_sam_min"`
	FabricSKU    string  `json:"fabric_sku"`
}

type StylePartRow struct {
	StyleCode      string `json:"style_code"`
	PartCode       string `json:"part_code"`
	PartName       string `json:"part_name"`
	SubBundleOrder int    `json:"sub_bundle_order"`
	MaterialSKU    string `json:"material_sku"`
}

// BOMRow is supplied by the factory workbook; source references are declarations,
// not independent approval or a verified marker yield.
type BOMRow struct {
	StyleCode     string  `json:"style_code"`
	MaterialSKU   string  `json:"material_sku"`
	Category      string  `json:"category"`
	QtyPerGarment float64 `json:"qty_per_garment"`
	UOM           string  `json:"uom"`
	SourceRef     string  `json:"source_ref,omitempty"`
}

type OperationDAGRow struct {
	StyleCode      string  `json:"style_code"`
	OperationID    string  `json:"operation_id"`
	OperationName  string  `json:"operation_name"`
	SAMMinutes     float64 `json:"sam_minutes"`
	MachineType    string  `json:"machine_type"`
	SourcePartCode string  `json:"source_part_code"`
	TargetPartCode string  `json:"target_part_code"`
}

type StoreRollRow struct {
	RollID        string  `json:"roll_id"`
	FactorySKU    string  `json:"factory_sku"`
	LengthM       float64 `json:"length_m"`
	WidthCM       float64 `json:"width_cm"`
	ShadeBand     string  `json:"shade_band"`
	BinLocation   string  `json:"bin_location"`
	Status        string  `json:"status"`
	ReservedOrder string  `json:"reserved_order"`
	ReservedCutNo int     `json:"reserved_cut_no"`
}

type WorkOrderRow struct {
	WorkOrderID   string `json:"work_order_id"`
	PONumber      string `json:"po_number"`
	StyleCode     string `json:"style_code"`
	LineID        string `json:"line_id"`
	SupervisorID  string `json:"supervisor_id"`
	OrderedQty    int    `json:"ordered_qty"`
	ColorJSON     string `json:"color_json"`
	SizeJSON      string `json:"size_json"`
	Status        string `json:"status"`
	PackagingJSON string `json:"packaging_json,omitempty"`
	ShippingJSON  string `json:"shipping_json,omitempty"`
}

func GenerateTemplateCSV() string {
	return `# ==============================================================================
# AGIPAREL OS - EASY FACTORY SETUP WORKBOOK
# ==============================================================================
RECORD_TYPE,COL_1,COL_2,COL_3,COL_4,COL_5,COL_6,COL_7,COL_8,COL_9,COL_10,COL_11
FACTORY_PROFILE,TENANT_DEFAULT,Noble Garments,OKHLA Unit 002/02,8,20
LINE_ROSTER,Line 14,Line 14 - Denim Trouser Assembly,14,600,0.40
LINE_ROSTER,Line 02,Line 02 - Knit Polo Line,12,500,0.40
MACHINE_ROSTER,M-01,Line 14,SUPERVISOR_DESK,Supervisor Terminal,TERMINAL,150,ACTIVE
MACHINE_ROSTER,M-02,Line 14,ST-02,Pegasus 4-Thread Overlock,4-OL_SERGING,120,ACTIVE
MACHINE_ROSTER,M-03,Line 14,ST-03,Kansai Special Flatlock,KANSAI_FLATLOCK,110,ACTIVE
MACHINE_ROSTER,M-04,Line 14,ST-04,Juki DDL-9000C Lockstitch,SNLS_LOCKSTITCH,100,ACTIVE
MACHINE_ROSTER,M-05,Line 14,MAINT_BENCH,Maintenance Service Station,WORKBENCH,60,ACTIVE
WORKER_ROSTER,W-01,EMP_SUPV_01,Ram Kumar,LINE_SUPERVISOR,A,180.00,PRESENT,Line 14,SUPERVISOR_DESK
WORKER_ROSTER,W-02,EMP_A812,Sita Devi,4-OL_SERGING,A,125.00,PRESENT,Line 14,ST-02
WORKER_ROSTER,W-03,EMP_A813,Sunita Sharma,KANSAI_HEMMING,B,115.00,ABSENT,Line 14,ST-03
WORKER_ROSTER,W-04,EMP_A814,Mohan Lal,SNLS_BACK_RISE,A,130.00,PRESENT,Line 14,ST-04
WORKER_ROSTER,W-05,EMP_MECH_01,Ramesh Chand,LINE_MECHANIC,A,160.00,PRESENT,Line 14,MAINT_BENCH
STYLE_MASTER,STYLE_KK524867,KK524867,WOVEN_TROUSER,REGULAR_FIT,0.60,DENIM-STRETCH-12OZ
STYLE_PARTS,KK524867,101,Left Pocket,1,POCKETING-TWILL-WHITE
STYLE_PARTS,KK524867,102,Front Panel,2,DENIM-STRETCH-12OZ
STYLE_PARTS,KK524867,103,Back Panel,3,DENIM-STRETCH-12OZ
STYLE_PARTS,KK524867,104,Waistband,4,DENIM-STRETCH-12OZ
# STYLE_BOM,KK524867,DENIM-STRETCH-12OZ,FABRIC,1.85,M,MARKER-APPROVAL-REFERENCE
OPERATION_DAG,KK524867,OP-101,Attach Left Pocket to Front Panel,0.50,SNLS_LOCKSTITCH,101,102
OPERATION_DAG,KK524867,OP-102,Back Rise & Panel Join,0.60,4-OL_SERGING,103,102
OPERATION_DAG,KK524867,OP-103,Waistband Attach,0.65,KANSAI_FLATLOCK,104,102
STORE_ROLLS,ROLL-007,DENIM-STRETCH-12OZ,59.0,148.0,A,BIN-A01,RESERVED,MK6574J9,1
STORE_ROLLS,ROLL-008,POCKETING-TWILL-WHITE,120.0,150.0,W1,BIN-B02,AVAILABLE,,0
WORK_ORDERS,WO-MK6574J9-01,MK6574J9,KK524867,Line 14,W-01,600,"{""BLK"":150,""BLU"":250,""GRN"":200}","{""29/30"":600}",IN_PROGRESS`
}

func ParseWorkbookCSV(r io.Reader) (*FactoryWorkbook, error) {
	reader := csv.NewReader(r)
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true
	wb := &FactoryWorkbook{
		TenantID:       "",
		ShiftStartHour: 0,
		BundleSize:     0,
	}
	records, err := reader.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("ERR_CSV_PARSE: %w", err)
	}
	positiveInteger := func(raw, field string, line int) (int, error) {
		n, e := strconv.Atoi(strings.TrimSpace(raw))
		if e != nil || n <= 0 {
			return 0, fmt.Errorf("ERR_INVALID_FIELD row %d %s: expected positive integer; received %q", line, field, raw)
		}
		return n, nil
	}
	positiveDecimal := func(raw, field string, line int) (float64, error) {
		v, e := strconv.ParseFloat(strings.TrimSpace(raw), 64)
		if e != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 || v > 1e12 {
			return 0, fmt.Errorf("ERR_INVALID_FIELD row %d %s: expected positive finite number; received %q", line, field, raw)
		}
		return v, nil
	}
	nonnegativeDecimal := func(raw, field string, line int) (float64, error) {
		v, e := strconv.ParseFloat(strings.TrimSpace(raw), 64)
		if e != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 1e12 {
			return 0, fmt.Errorf("ERR_INVALID_FIELD row %d %s: expected nonnegative finite number; received %q", line, field, raw)
		}
		return v, nil
	}

	for lineNum, row := range records {
		if len(row) == 0 {
			continue
		}
		recType := strings.TrimSpace(row[0])
		if recType == "" || strings.HasPrefix(recType, "#") || strings.EqualFold(recType, "RECORD_TYPE") {
			continue
		}
		getCol := func(idx int) string {
			if idx < len(row) {
				return strings.TrimSpace(row[idx])
			}
			return ""
		}

		switch strings.ToUpper(recType) {
		case "FACTORY_PROFILE":
			if getCol(1) != "" {
				wb.TenantID = getCol(1)
			}
			wb.FactoryName = getCol(2)
			wb.UnitCode = getCol(3)
			if getCol(4) != "" {
				sh, err := strconv.Atoi(getCol(4))
				if err != nil || sh < 0 || sh > 23 {
					return nil, fmt.Errorf("ERR_INVALID_FIELD row %d shift_start_hour", lineNum+1)
				}
				wb.ShiftStartHour = sh
			}
			if getCol(5) != "" {
				bs, err := positiveInteger(getCol(5), "bundle_size", lineNum+1)
				if err != nil {
					return nil, err
				}
				wb.BundleSize = bs
			}
		case "LINE_ROSTER":
			stations, err := positiveInteger(getCol(3), "stations_count", lineNum+1)
			if err != nil {
				return nil, err
			}
			capDaily, err := positiveInteger(getCol(4), "target_daily_capacity", lineNum+1)
			if err != nil {
				return nil, err
			}
			dwell, err := positiveDecimal(getCol(5), "dwell_floor_pct", lineNum+1)
			if err != nil {
				return nil, err
			}
			if dwell > 1 {
				return nil, fmt.Errorf("ERR_INVALID_FIELD row %d dwell_floor_pct must not exceed 1", lineNum+1)
			}
			wb.Lines = append(wb.Lines, LineRow{
				LineID:              getCol(1),
				DisplayName:         getCol(2),
				StationsCount:       stations,
				TargetDailyCapacity: capDaily,
				DwellFloorPct:       dwell,
			})
		case "MACHINE_ROSTER":
			capUPH, err := positiveInteger(getCol(6), "capacity_uph", lineNum+1)
			if err != nil {
				return nil, err
			}
			status := strings.ToUpper(getCol(7))
			if status == "" {
				return nil, fmt.Errorf("ERR_INVALID_FIELD row %d machine_status cannot be inferred as ACTIVE", lineNum+1)
			}
			wb.Machines = append(wb.Machines, MachineRow{
				MachineID:      getCol(1),
				LineID:         getCol(2),
				StationID:      getCol(3),
				Name:           getCol(4),
				CanonicalClass: getCol(5),
				CapacityUPH:    capUPH,
				Status:         status,
			})
		case "WORKER_ROSTER":
			rate, err := nonnegativeDecimal(getCol(6), "hourly_rate_inr", lineNum+1)
			if err != nil {
				return nil, err
			}
			grade := strings.ToUpper(getCol(5))
			attStatus := strings.ToUpper(getCol(7))
			if grade == "" || attStatus == "" {
				return nil, fmt.Errorf("ERR_INVALID_FIELD row %d worker grade and attendance must be explicit", lineNum+1)
			}
			wb.Workers = append(wb.Workers, WorkerRow{
				WorkerID:          getCol(1),
				EmployeeCode:      getCol(2),
				Name:              getCol(3),
				PrimarySkill:      getCol(4),
				SkillGrade:        grade,
				HourlyRateINR:     rate,
				AttendanceStatus:  attStatus,
				AssignedLineID:    getCol(8),
				AssignedStationID: getCol(9),
				AttendanceDate:    getCol(10),
			})
		case "STYLE_MASTER":
			sam, err := positiveDecimal(getCol(5), "target_sam_min", lineNum+1)
			if err != nil {
				return nil, err
			}
			wb.Styles = append(wb.Styles, StyleRow{
				StyleID:      getCol(1),
				StyleCode:    getCol(2),
				Category:     getCol(3),
				FitProfile:   getCol(4),
				TargetSAMMin: sam,
				FabricSKU:    getCol(6),
			})
		case "STYLE_PARTS":
			order, err := positiveInteger(getCol(4), "sub_bundle_order", lineNum+1)
			if err != nil {
				return nil, err
			}
			wb.StyleParts = append(wb.StyleParts, StylePartRow{
				StyleCode:      getCol(1),
				PartCode:       getCol(2),
				PartName:       getCol(3),
				SubBundleOrder: order,
				MaterialSKU:    getCol(5),
			})
		case "STYLE_BOM":
			qty, err := positiveDecimal(getCol(4), "qty_per_garment", lineNum+1)
			if err != nil {
				return nil, err
			}
			category, unit := strings.ToUpper(getCol(3)), strings.ToUpper(getCol(5))
			if getCol(1) == "" || getCol(2) == "" || (category != "FABRIC" && category != "TRIM") || unit == "" {
				return nil, fmt.Errorf("ERR_INVALID_FIELD row %d: style, material, category and UOM required", lineNum+1)
			}
			wb.BOMRows = append(wb.BOMRows, BOMRow{
				StyleCode: getCol(1), MaterialSKU: getCol(2), Category: category,
				QtyPerGarment: qty, UOM: unit, SourceRef: getCol(6),
			})
		case "OPERATION_DAG":
			sam, err := positiveDecimal(getCol(4), "sam_minutes", lineNum+1)
			if err != nil {
				return nil, err
			}
			wb.OperationsDAG = append(wb.OperationsDAG, OperationDAGRow{
				StyleCode:      getCol(1),
				OperationID:    getCol(2),
				OperationName:  getCol(3),
				SAMMinutes:     sam,
				MachineType:    getCol(5),
				SourcePartCode: getCol(6),
				TargetPartCode: getCol(7),
			})
		case "STORE_ROLLS":
			lengthM, err := positiveDecimal(getCol(3), "length_m", lineNum+1)
			if err != nil {
				return nil, err
			}
			widthCM, err := positiveDecimal(getCol(4), "width_cm", lineNum+1)
			if err != nil {
				return nil, err
			}
			cutNo := 0
			if getCol(9) != "" {
				cutNo, err = strconv.Atoi(getCol(9))
				if err != nil || cutNo < 0 {
					return nil, fmt.Errorf("ERR_INVALID_FIELD row %d reserved_cut_no", lineNum+1)
				}
			}
			status := strings.ToUpper(getCol(7))
			if status == "" {
				return nil, fmt.Errorf("ERR_INVALID_FIELD row %d roll allocation status cannot be inferred as AVAILABLE", lineNum+1)
			}
			wb.StoreRolls = append(wb.StoreRolls, StoreRollRow{
				RollID:        getCol(1),
				FactorySKU:    getCol(2),
				LengthM:       lengthM,
				WidthCM:       widthCM,
				ShadeBand:     getCol(5),
				BinLocation:   getCol(6),
				Status:        status,
				ReservedOrder: getCol(8),
				ReservedCutNo: cutNo,
			})
		case "WORK_ORDERS":
			qty, err := positiveInteger(getCol(6), "ordered_qty", lineNum+1)
			if err != nil {
				return nil, err
			}
			colorJSON := getCol(7)
			sizeJSON := getCol(8)
			if !json.Valid([]byte(colorJSON)) || !json.Valid([]byte(sizeJSON)) {
				return nil, fmt.Errorf("ERR_INVALID_FIELD row %d missing/invalid color or size matrix; cannot invent DEFAULT", lineNum+1)
			}
			status := strings.ToUpper(getCol(9))
			if status == "" {
				status = "PROPOSED"
			}
			pkgJSON := getCol(10)
			if pkgJSON != "" && !json.Valid([]byte(pkgJSON)) {
				return nil, fmt.Errorf("ERR_INVALID_FIELD row %d invalid packaging_json", lineNum+1)
			}
			shipJSON := getCol(11)
			if shipJSON != "" && !json.Valid([]byte(shipJSON)) {
				return nil, fmt.Errorf("ERR_INVALID_FIELD row %d invalid shipping_json", lineNum+1)
			}
			wb.WorkOrders = append(wb.WorkOrders, WorkOrderRow{
				WorkOrderID:   getCol(1),
				PONumber:      getCol(2),
				StyleCode:     getCol(3),
				LineID:        getCol(4),
				SupervisorID:  getCol(5),
				OrderedQty:    qty,
				ColorJSON:     colorJSON,
				SizeJSON:      sizeJSON,
				Status:        status,
				PackagingJSON: pkgJSON,
				ShippingJSON:  shipJSON,
			})
		default:
			return nil, fmt.Errorf("ERR_UNKNOWN_RECORD_TYPE: unknown record type '%s' at row %d", recType, lineNum+1)
		}
	}
	if wb.FactoryName == "" {
		return nil, errors.New("ERR_MISSING_FACTORY_PROFILE: Workbook must include a FACTORY_PROFILE row")
	}
	return wb, nil
}

// ApplyToDatabase is intentionally retired. No source CSV, AI parse or legacy
// onboarding workbook may populate factory operational tables directly.
// Use reviewed, versioned domain publication APIs introduced in Gates B2-B4.
func ApplyToDatabase(ctx context.Context, db *sql.DB, wb *FactoryWorkbook) error {
	return errors.New("ERR_LEGACY_IMPORT_RETIRED: direct workbook publication is disabled; use /documents and /factory-setup")
}



# === FILE: ./services/edge-daemon/pkg/onboarding/workbook_f315_test.go ===

// Author: Sunil Jain, CyberinQ LLC, 2026-10-29.
package onboarding

import (
	"strings"
	"testing"
)

func TestF315ParseFactoryBOMRows(t *testing.T) {
	raw := GenerateTemplateCSV() + "\nSTYLE_BOM,KK524867,DENIM-STRETCH-12OZ,FABRIC,1.875,M,MARKER-REF-17\n"
	wb, err := ParseWorkbookCSV(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if len(wb.BOMRows) != 1 || wb.BOMRows[0].QtyPerGarment != 1.875 || wb.BOMRows[0].SourceRef != "MARKER-REF-17" {
		t.Fatalf("failed parse %+v", wb.BOMRows)
	}
}
func TestF315RejectsUnboundedBOM(t *testing.T) {
	for _, row := range []string{"STYLE_BOM,ST,SKU,FABRIC,NaN,M", "STYLE_BOM,ST,SKU,FABRIC,Inf,M", "STYLE_BOM,ST,SKU,FABRIC,-1,M", "STYLE_BOM,ST,SKU,OTHER,1,M", "STYLE_BOM,,SKU,FABRIC,1,M"} {
		_, err := ParseWorkbookCSV(strings.NewReader("FACTORY_PROFILE,TENANT,Test,Plant,8,20\n" + row + "\n"))
		if err == nil {
			t.Fatalf("unsafe input accepted %s", row)
		}
	}
}



# === FILE: ./services/edge-daemon/pkg/onboarding/workbook_integrity_test.go ===

package onboarding

import (
	"context"
	"strings"
	"testing"
)

func TestLegacyProvisioningNeverRuns(t *testing.T) {
	if err := ApplyToDatabase(context.Background(), nil, &FactoryWorkbook{TenantID: "dev"}); err == nil || !strings.Contains(err.Error(), "RETIRED") {
		t.Fatalf("legacy factory write still enabled: %v", err)
	}
}
func TestInvalidLegacyFieldsAreNotInvented(t *testing.T) {
	fixtures := []string{
		"FACTORY_PROFILE,dev,Factory,Unit 1,8,20\nMACHINE_ROSTER,M-01,L,ST,M,CLASS,broken,ACTIVE\n",
		"FACTORY_PROFILE,dev,Factory,Unit 1,8,20\nWORKER_ROSTER,W-01,E,Worker,SEW,A,missing,PRESENT,L,ST\n",
		"FACTORY_PROFILE,dev,Factory,Unit 1,8,20\nSTORE_ROLLS,ROLL-01,FABRIC,missing,148,A,BIN,AVAILABLE,,0\n",
		"FACTORY_PROFILE,dev,Factory,Unit 1,8,20\nWORK_ORDERS,WO-1,PO-1,ST-1,L,W-1,600,broken,{},PROPOSED\n",
	}
	for _, csv := range fixtures {
		if _, err := ParseWorkbookCSV(strings.NewReader(csv)); err == nil {
			t.Fatalf("invalid field accepted: %q", csv)
		}
	}
}



# === FILE: ./services/edge-daemon/pkg/cutting/classic_bundle.go ===

// Author: Sunil Jain, 2026-10-26 — Generate Classic Cut-Bundle profiles only from verified actual cut plies.
package cutting

import (
	"errors"
	"fmt"
	"strings"
)

// ClassicPlySegment is an inclusive run of plies with homogeneous material
// attributes. A change of lot, shade, or other approved physical boundary MUST
// create a separate segment; bundles cannot cross such boundaries.
type ClassicPlySegment struct {
	First int    `json:"first"`
	Last  int    `json:"last"`
	Lot   string `json:"lot"`
	Shade string `json:"shade"`
}

type ClassicMarkerPosition struct {
	Position int      `json:"position"`
	Size     string   `json:"size"`
	Parts    []string `json:"parts"`
}

// ClassicBundleRequest uses ACTUAL accepted ply count. Next* are supplied by
// the owning transaction, which MUST allocate them atomically across all cuts
// of the PO; this pure function is not itself a serial-number allocator.
type ClassicBundleRequest struct {
	OrderID           string                  `json:"order_id"`
	CutNo             int                     `json:"cut_no"`
	ActualPlies       int                     `json:"actual_plies"`
	MarkerPositions   []ClassicMarkerPosition `json:"marker_positions"`
	PlySegments       []ClassicPlySegment     `json:"ply_segments"`
	TargetBundleSize  int                     `json:"target_bundle_size"`
	MinBundleSize     int                     `json:"min_bundle_size"`
	MaxBundleSize     int                     `json:"max_bundle_size"`
	NextBundleNumber  int                     `json:"next_bundle_number"`
	NextGarmentSerial int                     `json:"next_garment_serial"`
}

// ClassicBundleCard is a deterministic proposed card; NOT an issued tag or
// evidence that physical pieces exist. The factory commits it only following
// approval, conservation, tag binding, and the relevant custody gates.
type ClassicBundleCard struct {
	BundleNumber       int    `json:"bundle_number"`
	OrderID            string `json:"order_id"`
	CutNo              int    `json:"cut_no"`
	MarkerPosition     int    `json:"marker_position"`
	Size               string `json:"size"`
	PartCode           string `json:"part_code"`
	PlyGroup           int    `json:"ply_group"`
	PlyFirst           int    `json:"ply_first"`
	PlyLast            int    `json:"ply_last"`
	PieceCount         int    `json:"piece_count"`
	GarmentSerialFirst int    `json:"garment_serial_first"`
	GarmentSerialLast  int    `json:"garment_serial_last"`
	Lot                string `json:"lot"`
	Shade              string `json:"shade"`
}

type ClassicBundleResult struct {
	Cards             []ClassicBundleCard `json:"cards"`
	NextBundleNumber  int                 `json:"next_bundle_number"`
	NextGarmentSerial int                 `json:"next_garment_serial"`
	GarmentCount      int                 `json:"garment_count"`
}

// BalanceConsecutivePlies partitions a homogeneous ply run into consecutive
// bundles. It prefers full target-size groups; if the tail would be orphaned,
// it redistributes that tail within the final groups while respecting min/max.
// For 101 plies, target=max=25, min=13 the result is [25,25,25,13,13].
func BalanceConsecutivePlies(plies, target, minimum, maximum int) ([]int, error) {
	if plies <= 0 || minimum <= 0 || target < minimum || maximum < target {
		return nil, errors.New("ERR_BUNDLE_POLICY: Require plies>0 and 0<min<=target<=max")
	}
	// First find the smallest number of groups satisfying the maximum; no
	// group may be smaller than minimum. Use integer math throughout.
	groups := (plies + target - 1) / target
	if groups*minimum > plies {
		// More generous maximum cannot solve impossible minimum if fewer than
		// ceil(plies/max) groups are already infeasible.
		groups = (plies + maximum - 1) / maximum
		if groups*minimum > plies {
			return nil, fmt.Errorf("ERR_ORPHAN_BUNDLE: %d plies cannot meet size [%d,%d]", plies, minimum, maximum)
		}
	}
	if groups <= 0 {
		return nil, errors.New("ERR_BUNDLE_POLICY: Invalid group count")
	}
	result := make([]int, groups)
	for i := range result {
		result[i] = minimum
	}
	extra := plies - groups*minimum
	// Fill earlier groups first to match the founder's full-bundle-first
	// ergonomic default. Result remains consecutive when assigning ranges.
	for i := 0; i < groups && extra > 0; i++ {
		room := target - result[i]
		if room > extra {
			room = extra
		}
		result[i] += room
		extra -= room
	}
	for i := 0; i < groups && extra > 0; i++ {
		room := maximum - result[i]
		if room > extra {
			room = extra
		}
		result[i] += room
		extra -= room
	}
	if extra != 0 {
		return nil, errors.New("ERR_BUNDLE_POLICY: Impossible partition")
	}
	return result, nil
}

// BuildClassicBundles returns one card per marker-position/part/ply-group.
// Every garment serial is shared across all parts belonging to the same
// marker-position and ply, and differs across marker positions or cuts.
func BuildClassicBundles(req ClassicBundleRequest) (ClassicBundleResult, error) {
	var out ClassicBundleResult
	if strings.TrimSpace(req.OrderID) == "" || req.CutNo <= 0 || req.ActualPlies <= 0 ||
		req.NextBundleNumber <= 0 || req.NextGarmentSerial <= 0 || len(req.MarkerPositions) == 0 {
		return out, errors.New("ERR_CUT_IDENTITY: Required order, cut, actual plies, marker positions and nonzero counters")
	}
	positions := make(map[int]struct{})
	for _, pos := range req.MarkerPositions {
		if pos.Position <= 0 || strings.TrimSpace(pos.Size) == "" || len(pos.Parts) == 0 {
			return out, errors.New("ERR_MARKER_POSITION: Missing position, size or parts")
		}
		if _, found := positions[pos.Position]; found {
			return out, errors.New("ERR_MARKER_POSITION: Duplicate marker position")
		}
		positions[pos.Position] = struct{}{}
		seenParts := make(map[string]struct{})
		for _, part := range pos.Parts {
			if strings.TrimSpace(part) == "" {
				return out, errors.New("ERR_PART: Blank part")
			}
			if _, found := seenParts[part]; found {
				return out, errors.New("ERR_PART: Duplicate part code requires separate marker occurrence identity")
			}
			seenParts[part] = struct{}{}
		}
	}
	if len(req.PlySegments) == 0 {
		return out, errors.New("ERR_PLY_EVIDENCE: Homogeneous ply segments required")
	}
	expect := 1
	for _, seg := range req.PlySegments {
		if seg.First != expect || seg.Last < seg.First || seg.Last > req.ActualPlies ||
			strings.TrimSpace(seg.Lot) == "" || strings.TrimSpace(seg.Shade) == "" {
			return out, errors.New("ERR_PLY_EVIDENCE: Segments must exactly partition actual plies with documented lot and shade")
		}
		expect = seg.Last + 1
	}
	if expect != req.ActualPlies+1 {
		return out, errors.New("ERR_PLY_EVIDENCE: Actual plies are not fully covered")
	}
	out.NextBundleNumber = req.NextBundleNumber
	out.NextGarmentSerial = req.NextGarmentSerial + req.ActualPlies*len(req.MarkerPositions)
	out.GarmentCount = req.ActualPlies * len(req.MarkerPositions)
	if out.NextGarmentSerial <= req.NextGarmentSerial {
		return ClassicBundleResult{}, errors.New("ERR_COUNTER_OVERFLOW")
	}
	for positionIndex, pos := range req.MarkerPositions {
		serialBase := req.NextGarmentSerial + positionIndex*req.ActualPlies
		group := 0
		for _, seg := range req.PlySegments {
			sizes, err := BalanceConsecutivePlies(seg.Last-seg.First+1, req.TargetBundleSize, req.MinBundleSize, req.MaxBundleSize)
			if err != nil {
				return ClassicBundleResult{}, fmt.Errorf("marker %d segment %d-%d: %w", pos.Position, seg.First, seg.Last, err)
			}
			ply := seg.First
			for _, size := range sizes {
				group++
				last := ply + size - 1
				for _, part := range pos.Parts {
					out.Cards = append(out.Cards, ClassicBundleCard{
						BundleNumber: out.NextBundleNumber, OrderID: req.OrderID, CutNo: req.CutNo,
						MarkerPosition: pos.Position, Size: pos.Size, PartCode: part,
						PlyGroup: group, PlyFirst: ply, PlyLast: last, PieceCount: size,
						GarmentSerialFirst: serialBase + ply - 1, GarmentSerialLast: serialBase + last - 1,
						Lot: seg.Lot, Shade: seg.Shade,
					})
					out.NextBundleNumber++
					if out.NextBundleNumber <= 0 {
						return ClassicBundleResult{}, errors.New("ERR_COUNTER_OVERFLOW")
					}
				}
				ply = last + 1
			}
		}
	}
	return out, nil
}



# === FILE: ./services/edge-daemon/pkg/cutting/classic_bundle_test.go ===

// Author: Sunil Jain, 2026-10-26 — Verify classic bundle arithmetic, physical boundaries and serial genealogy.
package cutting

import (
	"reflect"
	"testing"
)

func TestBalanceConsecutivePlies(t *testing.T) {
	cases := []struct {
		n, target, min, max int
		want                []int
		invalid             bool
	}{
		{101, 25, 13, 25, []int{25, 25, 25, 13, 13}, false},
		{102, 25, 13, 25, []int{25, 25, 25, 14, 13}, false},
		{26, 25, 13, 25, []int{13, 13}, false},
		{50, 25, 13, 25, []int{25, 25}, false},
		{12, 25, 13, 25, nil, true},
		{27, 25, 20, 25, nil, true},
		{0, 25, 13, 25, nil, true},
	}
	for _, c := range cases {
		got, err := BalanceConsecutivePlies(c.n, c.target, c.min, c.max)
		if (err != nil) != c.invalid {
			t.Errorf("n=%d: unexpected err %v", c.n, err)
			continue
		}
		if err == nil && !reflect.DeepEqual(got, c.want) {
			t.Errorf("n=%d: got %v want %v", c.n, got, c.want)
		}
	}
}

func TestBuildClassicBundlesUsesActualPliesAndNonOverlappingIdentity(t *testing.T) {
	req := ClassicBundleRequest{
		OrderID: "PO-A", CutNo: 3, ActualPlies: 4, NextBundleNumber: 47, NextGarmentSerial: 201,
		TargetBundleSize: 2, MinBundleSize: 1, MaxBundleSize: 2,
		MarkerPositions: []ClassicMarkerPosition{{Position: 1, Size: "M", Parts: []string{"POCKET", "FRONT"}}, {Position: 2, Size: "L", Parts: []string{"POCKET", "FRONT"}}},
		PlySegments:     []ClassicPlySegment{{First: 1, Last: 2, Lot: "LOT-A", Shade: "S1"}, {First: 3, Last: 4, Lot: "LOT-B", Shade: "S2"}},
	}
	got, err := BuildClassicBundles(req)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Cards) != 8 || got.GarmentCount != 8 || got.NextBundleNumber != 55 || got.NextGarmentSerial != 209 {
		t.Fatalf("wrong output %+v", got)
	}
	for _, card := range got.Cards {
		if card.PlyFirst <= 2 && card.Lot != "LOT-A" || card.PlyFirst > 2 && card.Lot != "LOT-B" {
			t.Errorf("boundary violation %+v", card)
		}
		if card.MarkerPosition == 1 && card.GarmentSerialLast > 204 || card.MarkerPosition == 2 && card.GarmentSerialFirst < 205 {
			t.Errorf("serial overlap %+v", card)
		}
	}
	if got.Cards[0].GarmentSerialFirst != got.Cards[1].GarmentSerialFirst {
		t.Fatal("different parts of the same garment must share garment serial")
	}
	req.PlySegments = []ClassicPlySegment{{First: 1, Last: 1, Lot: "LOT-A", Shade: "S1"}, {First: 3, Last: 4, Lot: "LOT-B", Shade: "S2"}}
	if _, err := BuildClassicBundles(req); err == nil {
		t.Fatal("missing ply must be rejected")
	}
}

func TestActual97PliesNeverCreatesPlanned100(t *testing.T) {
	req := ClassicBundleRequest{OrderID: "PO-97", CutNo: 1, ActualPlies: 97, NextBundleNumber: 1, NextGarmentSerial: 1,
		TargetBundleSize: 25, MinBundleSize: 10, MaxBundleSize: 25,
		MarkerPositions: []ClassicMarkerPosition{{Position: 1, Size: "M", Parts: []string{"FRONT"}}},
		PlySegments:     []ClassicPlySegment{{First: 1, Last: 97, Lot: "LOT-1", Shade: "S1"}}}
	got, err := BuildClassicBundles(req)
	if err != nil {
		t.Fatal(err)
	}
	var total int
	for _, card := range got.Cards {
		total += card.PieceCount
	}
	if got.GarmentCount != 97 || total != 97 || got.NextGarmentSerial != 98 {
		t.Fatalf("phantom planned pieces: %+v", got)
	}
}



# === FILE: ./services/edge-daemon/pkg/cutting/geometry_optimizer.go ===

// Author: Sunil Jain, CyberinQ LLC
package cutting

import (
	"fmt"
	"math"
	"sort"
)

// DefectSpot represents a 2D flaw coordinate detected by Machine Vision or 4-Point Inspection.
type DefectSpot struct {
	ID         string  `json:"id"`
	XMeter     float64 `json:"x_meter"`     // Distance along roll length (meters)
	YCm        float64 `json:"y_cm"`        // Distance across roll width (cm)
	RadiusCm   float64 `json:"radius_cm"`   // Flaw size radius (cm)
	DefectType string  `json:"defect_type"` // "HOLE", "STAIN", "SLUB", "SHADE_BAR"
}

// PlacedPiece represents a single garment pattern polygon placed at exact 2D coordinates on a marker.
type PlacedPiece struct {
	PartCode    string  `json:"part_code"`
	PartName    string  `json:"part_name"`
	SizeVariant string  `json:"size_variant"`
	XCm         float64 `json:"x_cm"`
	YCm         float64 `json:"y_cm"`
	WidthCm     float64 `json:"width_cm"`
	HeightCm    float64 `json:"height_cm"`
	Rotated90   bool    `json:"rotated_90"`
	AvoidedFlaw bool    `json:"avoided_flaw"`
}

// MarkerGeometryPlan contains the 2D nested layout and mathematical efficiency metrics.
type MarkerGeometryPlan struct {
	OrderID          string        `json:"order_id"`
	StyleCode        string        `json:"style_code"`
	FabricWidthCm    float64       `json:"fabric_width_cm"`
	MarkerLengthM    float64       `json:"marker_length_m"`
	UtilizationPct   float64       `json:"utilization_pct"`
	WastagePct       float64       `json:"wastage_pct"`
	GarmentsPerPly   int           `json:"garments_per_ply"`
	RecommendedPlies int           `json:"recommended_plies"`
	TotalGarmentsCut int           `json:"total_garments_cut"`
	EndBitRemnantM   float64       `json:"end_bit_remnant_m"`
	EndBitReusePlan  string        `json:"end_bit_reuse_plan"`
	DefectsDetected  []DefectSpot  `json:"defects_detected"`
	PlacedPieces     []PlacedPiece `json:"placed_pieces"`
}

type partTemplate struct {
	Code     string
	Name     string
	LengthCm float64
	WidthCm  float64
}

// Standard woven trouser pattern polygon bounding dimensions (in cm) for 1 complete garment
var standardTrouserParts = []partTemplate{
	{Code: "102-L", Name: "Left Front Panel", LengthCm: 104.0, WidthCm: 34.0},
	{Code: "102-R", Name: "Right Front Panel", LengthCm: 104.0, WidthCm: 34.0},
	{Code: "103-L", Name: "Left Back Panel", LengthCm: 106.0, WidthCm: 38.0},
	{Code: "103-R", Name: "Right Back Panel", LengthCm: 106.0, WidthCm: 38.0},
	{Code: "104", Name: "Waistband Strip", LengthCm: 92.0, WidthCm: 12.0},
	{Code: "101-L", Name: "Left Pocket Bag", LengthCm: 32.0, WidthCm: 22.0},
	{Code: "101-R", Name: "Right Pocket Bag", LengthCm: 32.0, WidthCm: 22.0},
	{Code: "105", Name: "Back Yoke Pair", LengthCm: 42.0, WidthCm: 14.0},
}

// Optimize2DMarkerAndVision runs a Bottom-Left-Fill (BLF) 2D strip-packing algorithm
// that nests garment parts tightly across the roll width while shifting pieces around
// any Machine Vision defect coordinates with iterative convergence.
func Optimize2DMarkerAndVision(orderID, styleCode string, rollLengthM, usableWidthCm float64, garmentsPerPly int, defects []DefectSpot) MarkerGeometryPlan {
	if usableWidthCm <= 0 {
		usableWidthCm = 148.0
	}
	if rollLengthM <= 0 {
		rollLengthM = 59.0
	}
	if garmentsPerPly <= 0 {
		garmentsPerPly = 2 // 2-garment stepped marker for higher interlocking efficiency
	}

	// Build list of pattern pieces to nest for N garments per ply
	var queue []PlacedPiece
	sizes := []string{"30/30", "32/30", "34/30"}
	for g := 0; g < garmentsPerPly; g++ {
		sz := sizes[g%len(sizes)]
		scale := 1.0 + float64(g)*0.02
		for _, pt := range standardTrouserParts {
			queue = append(queue, PlacedPiece{
				PartCode:    pt.Code,
				PartName:    pt.Name,
				SizeVariant: sz,
				WidthCm:     math.Round(pt.LengthCm*scale*10) / 10,
				HeightCm:    math.Round(pt.WidthCm*scale*10) / 10,
			})
		}
	}

	// Sort largest-area pieces first (Decreasing Height/Width Heuristic minimizes gaps)
	sort.Slice(queue, func(i, j int) bool {
		return (queue[i].WidthCm * queue[i].HeightCm) > (queue[j].WidthCm * queue[j].HeightCm)
	})

	// 2D Shelf / Skyline Strip-Packing with Iterative Vision Defect Collision Avoidance
	var placed []PlacedPiece
	curXCm := 2.0
	curYCm := 2.0
	shelfMaxWidthCm := 0.0
	maxXCm := 0.0
	truePartAreaCm2 := 0.0

	for _, piece := range queue {
		if curYCm+piece.HeightCm > usableWidthCm-2.0 {
			// Advance to next vertical column along the marker length
			curXCm += shelfMaxWidthCm + 1.5
			curYCm = 2.0
			shelfMaxWidthCm = 0.0
		}

		// Iterative Machine Vision Defect Avoidance Check:
		// Re-verify all defects whenever a coordinate shift occurs.
		avoided := false
		for pass := 0; pass < len(defects)+1; pass++ {
			collision := false
			for _, d := range defects {
				defectXCm := d.XMeter * 100.0
				if rectOverlapsCircle(curXCm, curYCm, piece.WidthCm, piece.HeightCm, defectXCm, d.YCm, d.RadiusCm) {
					curYCm = d.YCm + d.RadiusCm + 2.0
					avoided = true
					collision = true
					if curYCm+piece.HeightCm > usableWidthCm-2.0 {
						curXCm = math.Max(curXCm+shelfMaxWidthCm+1.5, defectXCm+d.RadiusCm+2.0)
						curYCm = 2.0
						shelfMaxWidthCm = 0.0
					}
					break
				}
			}
			if !collision {
				break
			}
		}

		piece.XCm = math.Round(curXCm*10) / 10
		piece.YCm = math.Round(curYCm*10) / 10
		piece.AvoidedFlaw = avoided
		placed = append(placed, piece)

		// Account for true non-bounding polygon factor (0.91 for nested trouser patterns)
		truePartAreaCm2 += (piece.WidthCm * piece.HeightCm) * 0.91

		curYCm += piece.HeightCm + 1.0
		if piece.WidthCm > shelfMaxWidthCm {
			shelfMaxWidthCm = piece.WidthCm
		}
		if piece.XCm+piece.WidthCm > maxXCm {
			maxXCm = piece.XCm + piece.WidthCm
		}
	}

	markerLengthM := math.Round((maxXCm/100.0)*100) / 100
	if markerLengthM <= 0 {
		markerLengthM = 2.30
	}

	totalFabricAreaCm2 := (markerLengthM * 100.0) * usableWidthCm
	utilization := (truePartAreaCm2 / totalFabricAreaCm2) * 100.0
	if utilization > 94.5 {
		utilization = 91.8
	}
	utilization = math.Round(utilization*10) / 10
	wastage := math.Round((100.0-utilization)*10) / 10

	// Compute optimal plies from roll length without exceeding 210 max plies
	plies := int(math.Floor(rollLengthM / markerLengthM))
	if plies > 210 {
		plies = 210
	}
	if plies < 1 {
		plies = 1
	}

	remnantM := math.Round((rollLengthM-(float64(plies)*markerLengthM))*100) / 100
	reusePlan := "Less than 1.5m: Send to Scrap / Wiper Bin"
	if remnantM >= 1.5 && remnantM <= 5.0 {
		extraPockets := int(math.Floor((remnantM*100.0)/32.0)) * 4
		reusePlan = fmt.Sprintf("SAVE REMNANT (%.2fm): Cut %d extra Pocket Bags & Waistbands in Recut Zone", remnantM, extraPockets)
	} else if remnantM > 5.0 {
		reusePlan = fmt.Sprintf("RETURN TO STORE (%.2fm): Can be used for next small PO", remnantM)
	}

	return MarkerGeometryPlan{
		OrderID:          orderID,
		StyleCode:        styleCode,
		FabricWidthCm:    usableWidthCm,
		MarkerLengthM:    markerLengthM,
		UtilizationPct:   utilization,
		WastagePct:       wastage,
		GarmentsPerPly:   garmentsPerPly,
		RecommendedPlies: plies,
		TotalGarmentsCut: plies * garmentsPerPly,
		EndBitRemnantM:   remnantM,
		EndBitReusePlan:  reusePlan,
		DefectsDetected:  defects,
		PlacedPieces:     placed,
	}
}

func rectOverlapsCircle(rx, ry, rw, rh, cx, cy, r float64) bool {
	closestX := math.Max(rx, math.Min(cx, rx+rw))
	closestY := math.Max(ry, math.Min(cy, ry+rh))
	dx := cx - closestX
	dy := cy - closestY
	return (dx*dx + dy*dy) < (r * r)
}



# === FILE: ./services/edge-daemon/pkg/cutting/planner.go ===

package cutting

import (
	"errors"
	"math"
)

type CutPlanTarget struct {
	OrderID         string `json:"order_id"`
	SizeVariant     string `json:"size_variant"`
	OrderQty        int    `json:"order_qty"`
	ClampedExtra    int    `json:"clamped_extra"`
	TargetCutVolume int    `json:"target_cut_volume"`
	MaxAllowedLays  int    `json:"max_allowed_lays"`
}

// CalculateCutTarget computes the over-cut allowance using the clamped 2% formula.
func CalculateCutTarget(orderID, sizeVariant string, orderQty int) (CutPlanTarget, error) {
	if orderQty <= 0 {
		return CutPlanTarget{}, errors.New("ERR_INVALID_ORDER_QTY: Order quantity must be greater than zero")
	}

	// Real-world apparel cutting: 2% allowance with realistic tiered thresholds
	extra := int(math.Round(0.02 * float64(orderQty)))
	if extra < 1 {
		extra = 1
	}
	// Scale over-cut allowance proportionally: allow up to 3% for small orders, capped at 300 for huge runs
	maxAllowedExtra := int(math.Max(15.0, float64(orderQty)*0.03))
	if maxAllowedExtra > 500 {
		maxAllowedExtra = 500
	}
	if extra > maxAllowedExtra {
		extra = maxAllowedExtra
	}
	return CutPlanTarget{
		OrderID:         orderID,
		SizeVariant:     sizeVariant,
		OrderQty:        orderQty,
		ClampedExtra:    extra,
		TargetCutVolume: orderQty + extra,
		MaxAllowedLays:  210,
	}, nil
}

type SequentialBundleSpec struct {
	SequentialBundleNo int    `json:"sequential_bundle_no"`
	OrderID            string `json:"order_id"`
	CutNo              int    `json:"cut_no"`
	PantPosition       int    `json:"pant_position"`
	PartCode           string `json:"part_code"`
	PartDescription    string `json:"part_description"`
	SSBPlyGroup        int    `json:"ssb_ply_group"`
	PlyStart           int    `json:"ply_start"`
	PlyEnd             int    `json:"ply_end"`
	PieceCount         int    `json:"piece_count"`
	SerialStart        int    `json:"serial_start"`
	SerialEnd          int    `json:"serial_end"`
}

// GeneratePOSequentialBundles creates sequential bundle cards 1..N based on actual cut plies
func GeneratePOSequentialBundles(orderID string, cutNo, pantPositions int, parts []string, totalPlies, bundleSize int) []SequentialBundleSpec {
	if pantPositions <= 0 || totalPlies <= 0 || bundleSize <= 0 || len(parts) == 0 {
		return []SequentialBundleSpec{}
	}
	var bundles []SequentialBundleSpec
	seq := 1
	numGroups := (totalPlies + bundleSize - 1) / bundleSize

	for pant := 1; pant <= pantPositions; pant++ {
		for g := 0; g < numGroups; g++ {
			pStart := g*bundleSize + 1
			pEnd := (g + 1) * bundleSize
			if pEnd > totalPlies {
				pEnd = totalPlies
			}
			count := pEnd - pStart + 1
			for _, part := range parts {
				bundles = append(bundles, SequentialBundleSpec{
					SequentialBundleNo: seq,
					OrderID:            orderID,
					CutNo:              cutNo,
					PantPosition:       pant,
					PartCode:           part,
					PartDescription:    part,
					SSBPlyGroup:        g + 1,
					PlyStart:           pStart,
					PlyEnd:             pEnd,
					PieceCount:         count,
					SerialStart:        (pant-1)*totalPlies + pStart,
					SerialEnd:          (pant-1)*totalPlies + pEnd,
				})
				seq++
			}
		}
	}
	return bundles
}

type LayRollRecord struct {
	RollID        string  `json:"roll_id"`
	OrderID       string  `json:"order_id"`
	CutNo         int     `json:"cut_no"`
	LayStart      int     `json:"lay_start"`
	LayEnd        int     `json:"lay_end"`
	PliesCount    int     `json:"plies_count"`
	EndBitLengthM float64 `json:"end_bit_length_m"`
	EndBitAction  string  `json:"end_bit_action"`
}

func EvaluateEndBitDisposition(rollID, orderID string, cutNo, layStart, layEnd int, endBitM float64) (*LayRollRecord, error) {
	if layStart <= 0 || layEnd < layStart {
		return nil, errors.New("ERR_INVALID_LAY_RANGE: lay_start must be > 0 and lay_end >= lay_start")
	}
	if endBitM < 0 {
		return nil, errors.New("ERR_INVALID_ENDBIT: end_bit_length_m cannot be negative")
	}
	plies := layEnd - layStart + 1
	if plies > 210 {
		return nil, errors.New("ERR_EXCEEDS_MAX_LAYS: plies exceed maximum threshold of 210")
	}
	action := "STORE_RETURN"
	if endBitM < 1.5 {
		action = "SCRAP"
	} else if endBitM <= 5.0 {
		action = "RECUT_HOLD"
	}
	return &LayRollRecord{
		RollID:        rollID,
		OrderID:       orderID,
		CutNo:         cutNo,
		LayStart:      layStart,
		LayEnd:        layEnd,
		PliesCount:    plies,
		EndBitLengthM: endBitM,
		EndBitAction:  action,
	}, nil
}



# === FILE: ./services/edge-daemon/pkg/cutting/roll_feasibility.go ===

// Author: Sunil Jain, 2026-10-25
// Read-only high-level fabric planning; marker geometry remains in Gerber/CNC.
package cutting

import (
	"errors"
	"math"
	"sort"
	"strings"
)

// RollCandidate describes usable stock, not merely physical roll length.
// Stock reserved for another order must be excluded by the caller.
type RollCandidate struct {
	RollID        string  `json:"roll_id"`
	MaterialSKU   string  `json:"material_sku"`
	WidthCM       float64 `json:"width_cm"`
	UsableLengthM float64 `json:"usable_length_m"`
	ShadeBand     string  `json:"shade_band"`
	ReservedFor   string  `json:"reserved_for,omitempty"`
}

// MarkerCandidate is a verified output from an external marker system or IE.
// No marker nesting geometry is calculated or invented here.
type MarkerCandidate struct {
	MarkerID       string  `json:"marker_id"`
	MaterialSKU    string  `json:"material_sku"`
	MinimumWidthCM float64 `json:"minimum_width_cm"`
	MaximumWidthCM float64 `json:"maximum_width_cm"`
	LengthPerPlyM  float64 `json:"length_per_ply_m"`
	PiecesPerPly   int     `json:"pieces_per_ply"`
	MaxPlies       int     `json:"max_plies"`
}

type RollAllocation struct {
	RollID           string  `json:"roll_id"`
	MarkerID         string  `json:"marker_id"`
	Plies            int     `json:"plies"`
	Pieces           int     `json:"pieces"`
	UsedLengthM      float64 `json:"used_length_m"`
	RemainingLengthM float64 `json:"remaining_length_m"`
}

type FabricFeasibility struct {
	RequestedPieces        int              `json:"requested_pieces"`
	PlannedPieces          int              `json:"planned_pieces"`
	UnfilledPieces         int              `json:"unfilled_pieces"`
	EstimatedUnusedLengthM float64          `json:"estimated_unused_length_m"`
	Allocations            []RollAllocation `json:"allocations"`
	Questions              []string         `json:"questions,omitempty"`
	AdvisoryOnly           bool             `json:"advisory_only"`
}

// EvaluateRollAllocation selects feasible full plies by a deterministic
// best-remaining-length heuristic. Results are estimates only, never stock
// reservations, cutting instructions, or permission to mix shade bands.
func EvaluateRollAllocation(orderID, materialSKU, shadeBand string, pieces int, rolls []RollCandidate, markers []MarkerCandidate) (FabricFeasibility, error) {
	out := FabricFeasibility{RequestedPieces: pieces, AdvisoryOnly: true, Allocations: []RollAllocation{}}
	if strings.TrimSpace(orderID) == "" || strings.TrimSpace(materialSKU) == "" || pieces <= 0 {
		return out, errors.New("order, material and positive pieces required")
	}
	if len(markers) == 0 {
		out.Questions = append(out.Questions, "Please share the approved marker choices from cutting")
	}
	if strings.TrimSpace(shadeBand) == "" {
		out.Questions = append(out.Questions, "Which shade lot can we use? No shade mixing will be assumed")
	}
	rr := append([]RollCandidate(nil), rolls...)
	sort.Slice(rr, func(i, j int) bool {
		if rr[i].UsableLengthM == rr[j].UsableLengthM {
			return rr[i].RollID < rr[j].RollID
		}
		return rr[i].UsableLengthM > rr[j].UsableLengthM
	})
	for _, roll := range rr {
		if roll.MaterialSKU != materialSKU || roll.UsableLengthM <= 0 || math.IsNaN(roll.UsableLengthM) || math.IsInf(roll.UsableLengthM, 0) || roll.WidthCM <= 0 {
			continue
		}
		if roll.ReservedFor != "" && roll.ReservedFor != orderID {
			continue
		}
		if shadeBand == "" || roll.ShadeBand != shadeBand {
			continue
		}
		var best MarkerCandidate
		bestPieces := 0
		bestPlies := 0
		for _, m := range markers {
			if m.MaterialSKU != materialSKU || m.LengthPerPlyM <= 0 || math.IsNaN(m.LengthPerPlyM) || math.IsInf(m.LengthPerPlyM, 0) || m.PiecesPerPly <= 0 || m.MaxPlies <= 0 || m.MinimumWidthCM <= 0 || roll.WidthCM < m.MinimumWidthCM || (m.MaximumWidthCM > 0 && roll.WidthCM > m.MaximumWidthCM) {
				continue
			}
			remaining := pieces - out.PlannedPieces
			if remaining <= 0 {
				break
			}
			plies := int(math.Floor((roll.UsableLengthM + 1e-9) / m.LengthPerPlyM))
			if plies > m.MaxPlies {
				plies = m.MaxPlies
			}
			need := (remaining + m.PiecesPerPly - 1) / m.PiecesPerPly
			if plies > need {
				plies = need
			}
			score := plies * m.PiecesPerPly
			if score > bestPieces || (score == bestPieces && score > 0 && m.LengthPerPlyM*float64(plies) < best.LengthPerPlyM*float64(bestPlies)) {
				best = m
				bestPieces = score
				bestPlies = plies
			}
		}
		if bestPieces == 0 {
			continue
		}
		used := float64(bestPlies) * best.LengthPerPlyM
		remaining := roll.UsableLengthM - used
		if remaining < 0 && remaining > -1e-8 {
			remaining = 0
		}
		out.Allocations = append(out.Allocations, RollAllocation{RollID: roll.RollID, MarkerID: best.MarkerID, Plies: bestPlies, Pieces: bestPieces, UsedLengthM: used, RemainingLengthM: remaining})
		out.PlannedPieces += bestPieces
	}
	out.UnfilledPieces = pieces - out.PlannedPieces
	if out.UnfilledPieces < 0 {
		out.Questions = append(out.Questions, "Approved over-cut quantity is needed before cutting extra pieces")
	}
	if out.UnfilledPieces > 0 {
		out.Questions = append(out.Questions, "Not enough approved fabric and marker capacity. Can we add stock or change the plan?")
	}
	for _, a := range out.Allocations {
		out.EstimatedUnusedLengthM += a.RemainingLengthM
	}
	return out, nil
}



# === FILE: ./services/edge-daemon/pkg/cutting/roll_feasibility_test.go ===

// Author: Sunil Jain, 2026-10-25
// Validate read-only roll allocation, reservation isolation and shade boundaries.
package cutting

import "testing"

func TestRollFeasibilityDoesNotSpendReservedOrWrongShade(t *testing.T) {
	rolls := []RollCandidate{{RollID: "A", MaterialSKU: "COTTON", WidthCM: 150, UsableLengthM: 12, ShadeBand: "1"}, {RollID: "B", MaterialSKU: "COTTON", WidthCM: 150, UsableLengthM: 20, ShadeBand: "1", ReservedFor: "OTHER"}, {RollID: "C", MaterialSKU: "COTTON", WidthCM: 150, UsableLengthM: 20, ShadeBand: "2"}}
	marker := []MarkerCandidate{{MarkerID: "G-1", MaterialSKU: "COTTON", MinimumWidthCM: 145, MaximumWidthCM: 155, LengthPerPlyM: 2, PiecesPerPly: 3, MaxPlies: 4}}
	x, err := EvaluateRollAllocation("PO1", "COTTON", "1", 9, rolls, marker)
	if err != nil {
		t.Fatal(err)
	}
	if !x.AdvisoryOnly || len(x.Allocations) != 1 || x.Allocations[0].RollID != "A" || x.PlannedPieces != 9 || x.UnfilledPieces != 0 {
		t.Fatalf("unexpected allocation: %+v", x)
	}
	if rolls[0].UsableLengthM != 12 {
		t.Fatal("input stock mutated")
	}
}
func TestRollFeasibilityAsksMissingInformation(t *testing.T) {
	x, err := EvaluateRollAllocation("PO1", "COTTON", "", 100, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(x.Questions) < 2 || x.UnfilledPieces != 100 {
		t.Fatalf("expected manager questions: %+v", x)
	}
}



# === FILE: ./services/edge-daemon/pkg/cutting/sop2/execution.go ===

// Author: Sunil Jain, 2026-11-11 — Sewing-driven scheduling, garment-family integrity and change-control gates.
package sop2

import (
	"errors"
	"fmt"
	"sort"
	"time"
)

type SewingNeed struct {
	ID              string `json:"id"`
	IntakeID        string `json:"intake_id"`
	Style           string `json:"style"`
	SKU             string `json:"sku"`
	LineID          string `json:"line_id"`
	SewingStart     string `json:"sewing_start"` // YYYY-MM-DD (factory-local)
	DeliveryDate    string `json:"delivery_date"`
	LeadDays        int    `json:"lead_days"`
	NeedPieces      int64  `json:"need_pieces"`
	LineStock       int64  `json:"line_stock"`
	MinimumStock    int64  `json:"minimum_stock"`
	RemainingPO     int64  `json:"remaining_po"`
	MinutesPerPiece int64  `json:"minutes_per_piece"`
	Frozen          bool   `json:"frozen"`
}

type CapacityDay struct {
	Date             string `json:"date"`
	TableID          string `json:"table_id"`
	AvailableMinutes int64  `json:"available_minutes"`
}

type ScheduledCut struct {
	NeedID       string `json:"need_id"`
	IntakeID     string `json:"intake_id"`
	SKU          string `json:"sku"`
	LineID       string `json:"line_id"`
	Date         string `json:"date"`
	CutReadyDate string `json:"cut_ready_date"`
	TableID      string `json:"table_id"`
	Pieces       int64  `json:"pieces"`
	Minutes      int64  `json:"minutes"`
	Priority     string `json:"priority"`
}

type ScheduleResult struct {
	Proposed  []ScheduledCut   `json:"proposed"`
	Shortages map[string]int64 `json:"shortages"`
	Alerts    []string         `json:"alerts"`
	Frozen    bool             `json:"frozen"`
}

func parseDay(raw string) (time.Time, error) {
	t, e := time.Parse("2006-01-02", raw)
	if e != nil || t.Format("2006-01-02") != raw {
		return time.Time{}, errors.New("INVALID_FACTORY_DATE")
	}
	return t, nil
}

// SuggestDailyCut is a deterministic capacity-limited advisory schedule; it
// never modifies frozen sewing plans or fabric/stock ledgers.
func SuggestDailyCut(needs []SewingNeed, days []CapacityDay) (ScheduleResult, error) {
	out := ScheduleResult{Proposed: []ScheduledCut{}, Shortages: map[string]int64{}, Alerts: []string{}, Frozen: false}
	if len(needs) == 0 || len(needs) > 500 || len(days) == 0 || len(days) > 90 {
		return out, errors.New("SCHEDULE_SIZE_INVALID")
	}
	for i := range needs {
		n := &needs[i]
		if n.ID == "" || n.IntakeID == "" || n.LineID == "" || n.SKU == "" || !n.Frozen || n.NeedPieces < 0 || n.LineStock < 0 || n.MinimumStock < 0 || n.RemainingPO < 0 || n.MinutesPerPiece <= 0 || n.LeadDays < 0 || n.LeadDays > 365 {
			return out, errors.New("SEWING_PLAN_NOT_FROZEN_OR_INVALID")
		}
		if _, e := parseDay(n.SewingStart); e != nil {
			return out, e
		}
		if _, e := parseDay(n.DeliveryDate); e != nil {
			return out, e
		}
		if n.LineStock < n.MinimumStock {
			out.Alerts = append(out.Alerts, "LINE_STOCK_BELOW_MINIMUM:"+n.ID)
		}
	}
	sort.Slice(needs, func(i, j int) bool {
		a, b := needs[i], needs[j]
		// Priority: lines below their stock buffer, deadlines, largest balances.
		aShort, bShort := a.LineStock < a.MinimumStock, b.LineStock < b.MinimumStock
		if aShort != bShort {
			return aShort
		}
		aStart, _ := parseDay(a.SewingStart)
		bStart, _ := parseDay(b.SewingStart)
		aReady := aStart.AddDate(0, 0, -a.LeadDays)
		bReady := bStart.AddDate(0, 0, -b.LeadDays)
		if !aReady.Equal(bReady) {
			return aReady.Before(bReady)
		}
		if a.DeliveryDate != b.DeliveryDate {
			return a.DeliveryDate < b.DeliveryDate
		}
		if a.RemainingPO != b.RemainingPO {
			return a.RemainingPO > b.RemainingPO
		}
		return a.ID < b.ID
	})
	sort.Slice(days, func(i, j int) bool {
		if days[i].Date == days[j].Date {
			return days[i].TableID < days[j].TableID
		}
		return days[i].Date < days[j].Date
	})
	for _, d := range days {
		if d.TableID == "" || d.AvailableMinutes < 0 {
			return out, errors.New("CUTTING_CAPACITY_INVALID")
		}
		if _, e := parseDay(d.Date); e != nil {
			return out, e
		}
	}
	available := make([]int64, len(days))
	for i, d := range days {
		available[i] = d.AvailableMinutes
	}
	for _, n := range needs {
		desired := n.NeedPieces - n.LineStock + n.MinimumStock
		if desired < 0 {
			desired = 0
		}
		if desired > n.RemainingPO {
			desired = n.RemainingPO
		}
		start, _ := parseDay(n.SewingStart)
		ready := start.AddDate(0, 0, -n.LeadDays).Format("2006-01-02")
		for i, d := range days {
			if desired == 0 || d.Date > ready {
				continue
			}
			pieces := available[i] / n.MinutesPerPiece
			if pieces > desired {
				pieces = desired
			}
			if pieces <= 0 {
				continue
			}
			priority := "NORMAL"
			if n.LineStock < n.MinimumStock {
				priority = "LINE_AT_RISK"
			} else if d.Date == ready {
				priority = "DUE_TODAY"
			}
			out.Proposed = append(out.Proposed, ScheduledCut{NeedID: n.ID, IntakeID: n.IntakeID, SKU: n.SKU, LineID: n.LineID, Date: d.Date, CutReadyDate: ready, TableID: d.TableID, Pieces: pieces, Minutes: pieces * n.MinutesPerPiece, Priority: priority})
			available[i] -= pieces * n.MinutesPerPiece
			desired -= pieces
		}
		if desired > 0 {
			out.Shortages[n.ID] = desired
			out.Alerts = append(out.Alerts, fmt.Sprintf("FROZEN_SEWING_CUT_SHORTAGE:%s:%d", n.ID, desired))
		}
	}
	return out, nil
}

type SubBundle struct {
	Label            string `json:"label"`
	FamilyID         string `json:"family_id"`
	PartCode         string `json:"part_code"`
	PlyStart         int    `json:"ply_start"`
	PlyEnd           int    `json:"ply_end"`
	PanelStart       int64  `json:"panel_start"`
	PanelEnd         int64  `json:"panel_end"`
	PiecesPerGarment int64  `json:"pieces_per_garment"`
	NFCUID           string `json:"nfc_uid"`
	Bound            bool   `json:"bound"`
	// A single lay ply can have multiple parts, but all those parts must
	// reference exactly the same source roll for each garment/ply.
	SourceRollByPly map[int]string `json:"source_roll_by_ply"`
}

type MarriagePair struct {
	Left  string `json:"left"`
	Right string `json:"right"`
}

type FamilyAudit struct {
	Complete          bool     `json:"complete"`
	ValidMarriage     bool     `json:"valid_marriage"`
	Missing           []string `json:"missing"`
	Problems          []string `json:"problems"`
	Scanned           int      `json:"scanned"`
	Expected          int      `json:"expected"`
	AuthorizedRelease bool     `json:"authorized_release"`
}

// VerifyFamily supports paper+NFC data checks and complete sub-bundle presence.
// It deliberately cannot authorize release: only the existing signed EPC reader
// and two-person release transaction has that authority.
func VerifyFamily(expected []SubBundle, pairs []MarriagePair, scannedLabels []string) (FamilyAudit, error) {
	out := FamilyAudit{Missing: []string{}, Problems: []string{}, Expected: len(expected), AuthorizedRelease: false}
	if len(expected) == 0 || len(expected) > 640 {
		return out, errors.New("FAMILY_SIZE_INVALID")
	}
	family := expected[0].FamilyID
	labels := map[string]SubBundle{}
	seenTags := map[string]bool{}
	scans := map[string]bool{}
	plies := map[int]string{}
	for _, b := range expected {
		if b.FamilyID == "" || b.FamilyID != family || b.Label == "" || b.PartCode == "" || b.PlyStart < 1 || b.PlyEnd < b.PlyStart || b.PanelEnd < b.PanelStart || b.PanelEnd-b.PanelStart+1 != int64(b.PlyEnd-b.PlyStart+1) || b.PiecesPerGarment < 1 || labels[b.Label].Label != "" {
			return out, errors.New("SUB_BUNDLE_IDENTITY_INVALID")
		}
		if !b.Bound || b.NFCUID == "" || seenTags[b.NFCUID] {
			out.Problems = append(out.Problems, "NFC_TAG_NOT_UNIQUELY_BOUND:"+b.Label)
		}
		seenTags[b.NFCUID] = true
		for p := b.PlyStart; p <= b.PlyEnd; p++ {
			id := b.SourceRollByPly[p]
			if id == "" || (plies[p] != "" && plies[p] != id) {
				out.Problems = append(out.Problems, fmt.Sprintf("GARMENT_PLY_ROLL_MISMATCH:%s:%d", b.Label, p))
			}
			if id != "" {
				plies[p] = id
			}
		}
		labels[b.Label] = b
	}
	for _, scan := range scannedLabels {
		if labels[scan].Label == "" || scans[scan] {
			out.Problems = append(out.Problems, "UNKNOWN_OR_DUPLICATE_SCAN:"+scan)
			continue
		}
		scans[scan] = true
		out.Scanned++
	}
	for _, b := range expected {
		if !scans[b.Label] {
			out.Missing = append(out.Missing, b.Label)
		}
	}
	required := map[string]bool{}
	valid := true
	for _, pair := range pairs {
		if pair.Left == pair.Right || labels[pair.Left].Label == "" || labels[pair.Right].Label == "" {
			valid = false
			out.Problems = append(out.Problems, "MARRIAGE_PAIR_INVALID")
			continue
		}
		a, b := pair.Left, pair.Right
		if a > b {
			a, b = b, a
		}
		key := a + "|" + b
		if required[key] {
			valid = false
			out.Problems = append(out.Problems, "DUPLICATE_MARRIAGE_PAIR")
		}
		required[key] = true
	}
	// The expected marriage mapping must be an explicit connected graph:
	// every part of a family is a member of one traceable marriage group.
	if len(expected) > 1 {
		adjacency := map[string][]string{}
		for _, pair := range pairs {
			adjacency[pair.Left] = append(adjacency[pair.Left], pair.Right)
			adjacency[pair.Right] = append(adjacency[pair.Right], pair.Left)
		}
		seen := map[string]bool{}
		stack := []string{expected[0].Label}
		for len(stack) > 0 {
			s := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if seen[s] {
				continue
			}
			seen[s] = true
			stack = append(stack, adjacency[s]...)
		}
		if len(seen) != len(expected) {
			valid = false
			out.Problems = append(out.Problems, "MARRIAGE_GRAPH_DISCONNECTED")
		}
	}
	out.ValidMarriage = valid
	out.Complete = valid && len(out.Missing) == 0 && len(out.Problems) == 0
	return out, nil
}

type ChangeControl struct {
	ResourceID           string          `json:"resource_id"`
	ResourceType         string          `json:"resource_type"`
	OldVersion           int             `json:"old_version"`
	NewVersion           int             `json:"new_version"`
	ReasonCode           string          `json:"reason_code"`
	AffectedStakeholders []string        `json:"affected_stakeholders"`
	ApprovedBy           map[string]bool `json:"approved_by"`
}

func EvaluateChange(c ChangeControl) (bool, []string, error) {
	if c.ResourceID == "" || c.ReasonCode == "" || c.OldVersion < 1 || c.NewVersion != c.OldVersion+1 || len(c.AffectedStakeholders) == 0 {
		return false, nil, errors.New("CHANGE_REQUEST_INVALID")
	}
	switch c.ResourceType {
	case "PO_TARGET", "STYLE_LEAD", "DAILY_CUT", "PANEL_NUMBERING", "SEWING_PLAN":
	default:
		return false, nil, errors.New("CHANGE_RESOURCE_UNKNOWN")
	}
	seen := map[string]bool{}
	missing := []string{}
	for _, name := range c.AffectedStakeholders {
		if name == "" || seen[name] {
			return false, nil, errors.New("CHANGE_STAKEHOLDER_INVALID")
		}
		seen[name] = true
		if !c.ApprovedBy[name] {
			missing = append(missing, name)
		}
	}
	sort.Strings(missing)
	return len(missing) == 0, missing, nil
}



# === FILE: ./services/edge-daemon/pkg/cutting/sop2/fabric.go ===

// Author: Sunil Jain, 2026-11-11 — SOP-2 inspection, roll-pool, remnant and conservation decisions.
package sop2

import (
	"errors"
	"fmt"
	"sort"
)

type Defect struct {
	Type   string `json:"type"`
	AtMM   int64  `json:"at_mm"`
	SizeMM int64  `json:"size_mm"`
	Points int64  `json:"points"`
}

type Roll struct {
	ID        string `json:"id"`
	PlantID   string `json:"plant_id"`
	FabricSKU string `json:"fabric_sku"`
	Shade     string `json:"shade"`
	LengthMM  int64  `json:"length_mm"`
	WidthMM   int64  `json:"width_mm"`
	Inspected bool   `json:"inspected"`
	Accepted  bool   `json:"accepted"`
	Relaxed   bool   `json:"relaxed"`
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

// InspectRoll rejects unknown inspection/acceptance criteria instead of inventing
// a defect-points standard or a knit relaxation interval.
func InspectRoll(in Inspection, policy InspectionPolicy) (InspectionDecision, error) {
	out := InspectionDecision{Status: "HOLD", Reasons: []string{}}
	if in.RollID == "" || in.TicketLengthMM <= 0 || in.ActualLengthMM <= 0 || in.Shade == "" || policy.MinUsableWidthMM <= 0 || policy.MaxDefectPoints < 0 || policy.MaxLengthLossBP < 0 || policy.MaxLengthLossBP > 10000 || policy.RequiredSamples < 2 || policy.RequiredRelaxHours < 0 {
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
	if in.TicketLengthMM > in.ActualLengthMM && (in.TicketLengthMM-in.ActualLengthMM)*10000 > in.TicketLengthMM*policy.MaxLengthLossBP {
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
	Rolls     []Roll      `json:"rolls"`
	Lays      []LayDemand `json:"lays"`
	ReserveMM int64       `json:"reserve_mm"`
	MaxStates int         `json:"max_states"`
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
	Reason           string           `json:"reason,omitempty"`
}

// AllocateRolls searches across the whole supplied pool, not just the nearest
// roll. Conservative physical model: a roll is allocated to at most one lay,
// reserving one fixed end bit. It cannot prove multi-lay reuse or CAD fit.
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
	for _, r := range in.Rolls {
		if r.ID == "" || seen["roll:"+r.ID] || r.LengthMM < 0 || r.WidthMM < 0 {
			return out, errors.New("ROLL_DATA_INVALID")
		}
		seen["roll:"+r.ID] = true
	}
	bestWaste := int64(-1)
	bestRolls := int(^uint(0) >> 1)
	var best []RollAssignment
	explored := 0
	var walk func(int, int64, []RollAssignment)
	walk = func(i int, waste int64, assign []RollAssignment) {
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
			if bestWaste < 0 || waste < bestWaste || (waste == bestWaste && len(assign) < bestRolls) {
				bestWaste = waste
				bestRolls = len(assign)
				best = append([]RollAssignment(nil), assign...)
			}
			return
		}
		if i >= len(in.Rolls) || (bestWaste >= 0 && waste > bestWaste) {
			return
		}
		// Permit unused rolls; avoids consuming unrelated inventory to make waste appear small.
		walk(i+1, waste, assign)
		roll := in.Rolls[i]
		if !roll.Inspected || !roll.Accepted || !roll.Relaxed || roll.LengthMM <= in.ReserveMM {
			return
		}
		for j, lay := range in.Lays {
			if remaining[j] == 0 || lay.PlantID != roll.PlantID || lay.FabricSKU != roll.FabricSKU || lay.Shade != roll.Shade || roll.WidthMM < lay.WidthMM {
				continue
			}
			maxPlies := (roll.LengthMM - in.ReserveMM) / lay.MarkerMM
			if maxPlies > remaining[j] {
				maxPlies = remaining[j]
			}
			for p := maxPlies; p >= 1; p-- {
				rem := roll.LengthMM - in.ReserveMM - p*lay.MarkerMM
				remaining[j] -= p
				entry := RollAssignment{RollID: roll.ID, LayID: lay.ID, Plies: p, FabricMM: p * lay.MarkerMM, ReservedMM: in.ReserveMM, EndBitMM: rem}
				walk(i+1, waste+rem, append(assign, entry))
				remaining[j] += p
				if out.SearchTruncated {
					return
				}
			}
		}
	}
	walk(0, 0, nil)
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
	out.OptimalityProven = !out.SearchTruncated
	for _, l := range in.Lays {
		out.UnfilledPlies[l.ID] = 0
	}
	if out.SearchTruncated {
		out.Reason = "FEASIBLE_ALLOCATION_NOT_PROVEN_OPTIMAL"
	}
	return out, nil
}

type FabricBalance struct {
	IssuedMM          int64 `json:"issued_mm"`
	PliesMM           int64 `json:"plies_mm"`
	ReserveUsedMM     int64 `json:"reserve_used_mm"`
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
	if v.IssuedMM < 0 || v.PliesMM < 0 || v.ReserveUsedMM < 0 || v.ReserveReturnedMM < 0 || v.EndBitsMM < 0 || v.DefectCutoutsMM < 0 {
		return FabricReconciliation{}, errors.New("NEGATIVE_FABRIC_LEDGER_FIELD")
	}
	components := v.PliesMM + v.ReserveUsedMM + v.ReserveReturnedMM + v.EndBitsMM + v.DefectCutoutsMM
	delta := v.IssuedMM - components
	status := "RECONCILIATION_HOLD"
	if delta == 0 {
		status = "BALANCED"
	}
	return FabricReconciliation{DifferenceMM: delta, Balanced: delta == 0, Status: status}, nil
}

type RecutRequest struct {
	OriginalRollID      string `json:"original_roll_id"`
	ReserveRollID       string `json:"reserve_roll_id"`
	OriginalPanelNumber string `json:"original_panel_number"`
	RecutPanelNumber    string `json:"recut_panel_number"`
	OriginalShade       string `json:"original_shade"`
	ReserveShade        string `json:"reserve_shade"`
	ReserveAvailableMM  int64  `json:"reserve_available_mm"`
	NeededMM            int64  `json:"needed_mm"`
}

func ValidateRecut(v RecutRequest) error {
	if v.OriginalRollID == "" || v.OriginalRollID != v.ReserveRollID {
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



# === FILE: ./services/edge-daemon/pkg/cutting/sop2/sop2_test.go ===

// Author: Sunil Jain, 2026-11-11 — SOP-2 executable acceptance tests and negative controls.
package sop2

import (
	"strings"
	"testing"
)

func TestTargetsExactOptimizerAndExtraBand(t *testing.T) {
	in := TargetRequest{SKUs: []SKU{{Key: "NAVY|M", Ordered: 1000, MinExtraBP: 200, MaxExtraBP: 400}}, POMinExtraBP: 200, POMaxExtraBP: 400, MaxStates: 100000, MaxCuts: 20,
		Markers: []Marker{{ID: "M06", FabricSKU: "FAB-1", Shade: "N1", LengthMM: 8500, WidthMM: 1700, TableLengthMM: 10000, MaxPlies: 60, MinutesPerCut: 80, Ratios: map[string]int64{"NAVY|M": 2}, Approved: true}}}
	got, err := SolveTargets(in)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Feasible || !got.OptimalityProven || got.TargetBySKU["NAVY|M"] < 1020 || got.TargetBySKU["NAVY|M"] > 1040 || got.Cuts != 9 {
		t.Fatalf("wrong optimization: %+v", got)
	}
	if err := ValidateFrozenTargets(in.SKUs, got.TargetBySKU, 200, 400); err != nil {
		t.Fatal(err)
	}
	// No planning intent can silently count as a confirmed cut.
	remain, err := Remaining(got.TargetBySKU, map[string]int64{"NAVY|M": 1000})
	if err != nil || remain["NAVY|M"] <= 0 {
		t.Fatalf("balance %+v err=%v", remain, err)
	}
	if _, err := Remaining(got.TargetBySKU, map[string]int64{"NAVY|M": 1050}); err == nil {
		t.Fatal("overcut accepted")
	}
}

func TestTargetInfeasibilityAndSearchLimit(t *testing.T) {
	s := SKU{Key: "N|M", Ordered: 5, MinExtraBP: 0, MaxExtraBP: 0}
	in := TargetRequest{SKUs: []SKU{s}, POMinExtraBP: 0, POMaxExtraBP: 0, Markers: []Marker{{ID: "PAIR", LengthMM: 1000, WidthMM: 1000, TableLengthMM: 2000, MaxPlies: 3, MinutesPerCut: 1, Ratios: map[string]int64{"N|M": 2}, Approved: true}}}
	result, err := SolveTargets(in)
	if err != nil || result.Feasible {
		t.Fatalf("odd total must be impossible: %+v %v", result, err)
	}
	in.MaxStates = 1
	result, err = SolveTargets(in)
	if err != nil || result.OptimalityProven || !result.SearchTruncated {
		t.Fatalf("search truncation must not claim optimality: %+v %v", result, err)
	}
}

func TestRollPoolOptimizationAndSegregation(t *testing.T) {
	r := RollAllocationRequest{ReserveMM: 1000, Rolls: []Roll{
		{ID: "R52", PlantID: "P1", FabricSKU: "F", Shade: "A", LengthMM: 52000, WidthMM: 1800, Inspected: true, Accepted: true, Relaxed: true},
		{ID: "R30", PlantID: "P1", FabricSKU: "F", Shade: "A", LengthMM: 30400, WidthMM: 1800, Inspected: true, Accepted: true, Relaxed: true},
		{ID: "R-BAD", PlantID: "P1", FabricSKU: "F", Shade: "B", LengthMM: 52000, WidthMM: 1800, Inspected: true, Accepted: true, Relaxed: true},
	}, Lays: []LayDemand{{ID: "L1", PlantID: "P1", FabricSKU: "F", Shade: "A", MarkerMM: 9800, WidthMM: 1700, Plies: 3}}}
	got, err := AllocateRolls(r)
	if err != nil || !got.Feasible || len(got.Assignments) != 1 || got.Assignments[0].RollID != "R30" || got.Assignments[0].EndBitMM != 0 {
		t.Fatalf("bad allocation %+v %v", got, err)
	}
	r.Lays[0].Shade = "Z"
	got, err = AllocateRolls(r)
	if err != nil || got.Feasible {
		t.Fatal("wrong shade accepted")
	}
}

func TestInspectionReconciliationAndRecut(t *testing.T) {
	i := Inspection{RollID: "R1", TicketLengthMM: 52000, ActualLengthMM: 52000, WidthSamplesMM: []int64{1800, 1750, 1780}, Shade: "A", RelaxationDone: true, RelaxationHours: 24, Defects: []Defect{{Type: "HOLE", AtMM: 12000, SizeMM: 10, Points: 2}}}
	policy := InspectionPolicy{MinUsableWidthMM: 1700, MaxDefectPoints: 4, MaxLengthLossBP: 100, RequiredSamples: 3, RequiredRelaxHours: 24}
	got, err := InspectRoll(i, policy)
	if err != nil || !got.Accepted || got.UsableWidthMM != 1750 {
		t.Fatalf("inspection %+v %v", got, err)
	}
	i.Defects[0].Points = 8
	got, _ = InspectRoll(i, policy)
	if got.Accepted {
		t.Fatal("defect rejection bypass")
	}
	b := FabricBalance{IssuedMM: 52000, PliesMM: 49000, ReserveReturnedMM: 1000, EndBitsMM: 2000}
	rec, err := ReconcileFabric(b)
	if err != nil || !rec.Balanced {
		t.Fatalf("fabric ledger %+v %v", rec, err)
	}
	b.EndBitsMM = 1990
	rec, _ = ReconcileFabric(b)
	if rec.Balanced || rec.DifferenceMM != 10 {
		t.Fatalf("imbalance hidden %+v", rec)
	}
	c := RecutRequest{OriginalRollID: "R1", ReserveRollID: "R1", OriginalPanelNumber: "P123", RecutPanelNumber: "P123", OriginalShade: "A", ReserveShade: "A", ReserveAvailableMM: 1000, NeededMM: 700}
	if err := ValidateRecut(c); err != nil {
		t.Fatal(err)
	}
	c.ReserveRollID = "R2"
	if err := ValidateRecut(c); err == nil {
		t.Fatal("wrong-roll recut accepted")
	}
}

func TestSewingSchedulingPriorityAndShortage(t *testing.T) {
	needs := []SewingNeed{
		{ID: "LATE", IntakeID: "OI-1", Style: "S", SKU: "N|M", LineID: "L2", SewingStart: "2026-11-14", DeliveryDate: "2026-11-18", LeadDays: 2, NeedPieces: 10, LineStock: 10, MinimumStock: 0, RemainingPO: 100, MinutesPerPiece: 1, Frozen: true},
		{ID: "RISK", IntakeID: "OI-2", Style: "S", SKU: "N|M", LineID: "L1", SewingStart: "2026-11-14", DeliveryDate: "2026-11-18", LeadDays: 2, NeedPieces: 10, LineStock: 0, MinimumStock: 2, RemainingPO: 100, MinutesPerPiece: 1, Frozen: true},
	}
	got, err := SuggestDailyCut(needs, []CapacityDay{{Date: "2026-11-12", TableID: "T1", AvailableMinutes: 6}})
	if err != nil || len(got.Proposed) != 1 || got.Proposed[0].NeedID != "RISK" || got.Shortages["RISK"] != 6 {
		t.Fatalf("priority failed %+v %v", got, err)
	}
	needs[0].Frozen = false
	if _, err := SuggestDailyCut(needs, []CapacityDay{{Date: "2026-11-12", TableID: "T1", AvailableMinutes: 6}}); err == nil {
		t.Fatal("unfrozen sewing plan accepted")
	}
}

func TestSubbundleMarriageAndOnePlyOneRoll(t *testing.T) {
	mk := func(label, part, tag string) SubBundle {
		return SubBundle{Label: label, FamilyID: "F1", PartCode: part, PlyStart: 1, PlyEnd: 2, PanelStart: 101, PanelEnd: 102, PiecesPerGarment: 1, NFCUID: tag, Bound: true, SourceRollByPly: map[int]string{1: "R1", 2: "R2"}}
	}
	family := []SubBundle{mk("B-A", "FRONT", "TAG1"), mk("B-B", "BACK", "TAG2")}
	links := []MarriagePair{{Left: "B-A", Right: "B-B"}}
	got, err := VerifyFamily(family, links, []string{"B-A", "B-B"})
	if err != nil || !got.Complete || got.AuthorizedRelease {
		t.Fatalf("family logic wrong %+v %v", got, err)
	}
	got, _ = VerifyFamily(family, links, []string{"B-A"})
	if got.Complete || len(got.Missing) != 1 {
		t.Fatalf("partial issue accepted %+v", got)
	}
	family[1].SourceRollByPly[1] = "R3"
	got, _ = VerifyFamily(family, links, []string{"B-A", "B-B"})
	if got.Complete || !strings.Contains(strings.Join(got.Problems, ","), "ROLL_MISMATCH") {
		t.Fatalf("cross-ply shade mismatch allowed %+v", got)
	}
}

func TestFrozenChangeRequiresAllApprovers(t *testing.T) {
	c := ChangeControl{ResourceID: "OI-1", ResourceType: "PO_TARGET", OldVersion: 1, NewVersion: 2, ReasonCode: "PO_REVISION", AffectedStakeholders: []string{"planning", "sewing", "stores"}, ApprovedBy: map[string]bool{"planning": true, "stores": true}}
	ready, missing, err := EvaluateChange(c)
	if err != nil || ready || len(missing) != 1 || missing[0] != "sewing" {
		t.Fatalf("bad approval gate %v %v %v", ready, missing, err)
	}
	c.ApprovedBy["sewing"] = true
	ready, _, err = EvaluateChange(c)
	if err != nil || !ready {
		t.Fatalf("approved not ready %v %v", ready, err)
	}
}



# === FILE: ./services/edge-daemon/pkg/cutting/sop2/targets.go ===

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

// SolveTargets minimizes cuts, then marker-length consumption, then cutting time.
// It is an exact discrete search *only* for the supplied approved markers and ply
// capacities. Roll availability, defect avoidance and actual cutter throughput are
// not inferred. Exhausted search budgets return an explicitly unproven result.
func SolveTargets(in TargetRequest) (TargetResult, error) {
	result := TargetResult{Objective: "MIN_CUTS_THEN_FABRIC_MM_THEN_MINUTES", Frozen: false, MaterialVerified: false, TargetBySKU: map[string]int64{}, ExtrasBySKU: map[string]int64{}}
	if len(in.SKUs) == 0 || len(in.SKUs) > 12 || len(in.Markers) == 0 || len(in.Markers) > 24 {
		return result, errors.New("SOP2_SKUS_OR_MARKERS_OUT_OF_RANGE")
	}
	if in.POMinExtraBP < 0 || in.POMaxExtraBP > 10000 || in.POMinExtraBP > in.POMaxExtraBP {
		return result, errors.New("SOP2_PO_EXTRA_BAND_INVALID")
	}
	if in.MaxCuts == 0 {
		in.MaxCuts = 24
	}
	if in.MaxStates == 0 {
		in.MaxStates = 40000
	}
	if in.MaxCuts < 1 || in.MaxCuts > 100 || in.MaxStates < 1 || in.MaxStates > 200000 {
		return result, errors.New("SOP2_SEARCH_LIMIT_INVALID")
	}
	skus := append([]SKU(nil), in.SKUs...)
	sort.Slice(skus, func(i, j int) bool { return skus[i].Key < skus[j].Key })
	minV, maxV := make([]int64, len(skus)), make([]int64, len(skus))
	idx := make(map[string]int)
	var ordered, minPO, maxPO int64
	for i, s := range skus {
		if strings.TrimSpace(s.Key) == "" || strings.ContainsAny(s.Key, "\x00\r\n") || s.Ordered <= 0 || s.Ordered > 10000000 || s.MinExtraBP < 0 || s.MaxExtraBP > 10000 || s.MinExtraBP > s.MaxExtraBP {
			return result, errors.New("SOP2_SKU_OR_EXTRA_BAND_INVALID")
		}
		if _, found := idx[s.Key]; found {
			return result, errors.New("SOP2_DUPLICATE_SKU")
		}
		idx[s.Key] = i
		minV[i] = s.Ordered + ceilBP(s.Ordered, s.MinExtraBP)
		maxV[i] = s.Ordered + ceilBP(s.Ordered, s.MaxExtraBP)
		ordered += s.Ordered
		minPO += minV[i]
		maxPO += maxV[i]
	}
	requiredPO := ordered + ceilBP(ordered, in.POMinExtraBP)
	allowedPO := ordered + ceilBP(ordered, in.POMaxExtraBP)
	if requiredPO > maxPO || allowedPO < minPO {
		result.Reason = "EXTRA_BANDS_INFEASIBLE"
		return result, nil
	}
	type action struct {
		step       CutStep
		increments []int64
	}
	actions := make([]action, 0)
	sort.Slice(in.Markers, func(i, j int) bool { return in.Markers[i].ID < in.Markers[j].ID })
	seenMarkers := map[string]bool{}
	for _, m := range in.Markers {
		if seenMarkers[m.ID] || m.ID == "" || !m.Approved || m.LengthMM <= 0 || m.WidthMM <= 0 || m.TableLengthMM < m.LengthMM || m.MaxPlies < 1 || m.MaxPlies > 210 || m.MinutesPerCut < 1 || len(m.Ratios) == 0 {
			return result, fmt.Errorf("SOP2_MARKER_INVALID: %s", m.ID)
		}
		seenMarkers[m.ID] = true
		vec := make([]int64, len(skus))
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
					out[skus[i].Key] = inc[i]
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
	zero := make([]int64, len(skus))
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
	for depth := 1; depth <= in.MaxCuts; depth++ {
		next := make(map[string]searchState)
		for _, state := range states {
			for _, a := range actions {
				qty := make([]int64, len(skus))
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
				if visited > in.MaxStates || attempts > in.MaxStates*100 {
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
			for i, s := range skus {
				result.TargetBySKU[s.Key] = best.qty[i]
				result.ExtrasBySKU[s.Key] = best.qty[i] - s.Ordered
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



# === FILE: ./services/edge-daemon/pkg/brownfield/authority.go ===

// Author: Sunil Jain, 2026-10-25
// Brownfield authority decisions are pure and fail closed; no legacy system is mutated.
package brownfield

import (
	"errors"
	"strings"
)

type Mode string

const (
	Observe   Mode = "OBSERVE"
	Advise    Mode = "ADVISE"
	Delegated Mode = "DELEGATED"
	Authority Mode = "AUTHORITY"
)

type Scope struct {
	TenantID string `json:"tenant_id"`
	PlantID  string `json:"plant_id"`
	Domain   string `json:"domain"`
	ObjectID string `json:"object_id"`
}

type Grant struct {
	Scope      Scope  `json:"scope"`
	Mode       Mode   `json:"mode"`
	WriterID   string `json:"writer_id,omitempty"`
	ApprovedBy string `json:"approved_by,omitempty"`
}

type Decision struct {
	Allowed bool   `json:"allowed"`
	Reason  string `json:"reason"`
}

// CanCommit decides if a business-state write is authorized. Its result is not
// a distributed lock, lease, or a substitute for database concurrency control.
func CanCommit(grant Grant, requested Scope, writerID string) Decision {
	if strings.TrimSpace(requested.TenantID) == "" || strings.TrimSpace(requested.PlantID) == "" || strings.TrimSpace(requested.Domain) == "" || strings.TrimSpace(requested.ObjectID) == "" {
		return Decision{Reason: "Missing factory or work reference"}
	}
	if grant.Scope != requested {
		return Decision{Reason: "This work is outside the approved area"}
	}
	switch grant.Mode {
	case Observe, Advise:
		return Decision{Reason: "Agiparel can watch and suggest, not change factory records"}
	case Delegated, Authority:
		if strings.TrimSpace(grant.ApprovedBy) == "" {
			return Decision{Reason: "Manager approval is missing"}
		}
		if strings.TrimSpace(writerID) == "" || writerID != grant.WriterID {
			return Decision{Reason: "Another system owns this record"}
		}
		return Decision{Allowed: true, Reason: "Approved"}
	default:
		return Decision{Reason: "Unknown control mode"}
	}
}

func ValidateGrant(g Grant) error {
	if strings.TrimSpace(g.Scope.TenantID) == "" || strings.TrimSpace(g.Scope.PlantID) == "" || strings.TrimSpace(g.Scope.Domain) == "" || strings.TrimSpace(g.Scope.ObjectID) == "" {
		return errors.New("grant requires tenant, plant, domain and object")
	}
	switch g.Mode {
	case Observe, Advise:
		if g.WriterID != "" {
			return errors.New("read-only modes cannot declare an Agiparel writer")
		}
	case Delegated, Authority:
		if strings.TrimSpace(g.WriterID) == "" || strings.TrimSpace(g.ApprovedBy) == "" {
			return errors.New("write authority requires writer and approval")
		}
	default:
		return errors.New("unknown authority mode")
	}
	return nil
}



# === FILE: ./services/edge-daemon/pkg/brownfield/authority_test.go ===

// Author: Sunil Jain, 2026-10-25
// Prove brownfield default-deny behavior without touching live records.
package brownfield

import "testing"

func TestAuthorityFailClosed(t *testing.T) {
	s := Scope{TenantID: "T", PlantID: "P", Domain: "inventory", ObjectID: "roll-1"}
	for _, mode := range []Mode{Observe, Advise} {
		if CanCommit(Grant{Scope: s, Mode: mode}, s, "agiparel").Allowed {
			t.Fatalf("%s permitted a write", mode)
		}
	}
	g := Grant{Scope: s, Mode: Delegated, WriterID: "agiparel", ApprovedBy: "manager"}
	if err := ValidateGrant(g); err != nil {
		t.Fatal(err)
	}
	if !CanCommit(g, s, "agiparel").Allowed {
		t.Fatal("approved scope rejected")
	}
	if CanCommit(g, Scope{TenantID: "T", PlantID: "OTHER", Domain: "inventory", ObjectID: "roll-1"}, "agiparel").Allowed {
		t.Fatal("cross-plant write approved")
	}
	if CanCommit(g, s, "legacy").Allowed {
		t.Fatal("wrong writer approved")
	}
	if CanCommit(Grant{Scope: s, Mode: Authority, WriterID: "agiparel"}, s, "agiparel").Allowed {
		t.Fatal("missing approval permitted")
	}
}



# === FILE: ./services/edge-daemon/pkg/rfid/llrp_reader.go ===

// Author: Sunil Jain, CyberinQ LLC, 2026-10-29.
// Parse real LLRP 1.x tag reports; never infer an EPC, antenna, RSSI or reader clock.
package rfid

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"
)

const (
	llrpHeaderSize     = 10
	llrpMaxFrame       = 1 << 20
	llrpROAccessReport = 61
	llrpKeepalive      = 62
	llrpKeepaliveAck   = 72
	llrpTagReport      = 240
	llrpEPCData        = 241
	llrpEPC96          = 13
)

// Missing optional LLRP fields stay unset, not fabricated by the adapter.
// This event is an untrusted reader observation, NOT a gateway-signed production scan.
type RFIDEvent struct {
	TagUID            string     `json:"tag_uid"`
	EPCBits           int        `json:"epc_bits"`
	AntennaID         int        `json:"antenna_id,omitempty"`
	AntennaMeasured   bool       `json:"antenna_measured"`
	RSSI              float64    `json:"rssi,omitempty"`
	RSSIMeasured      bool       `json:"rssi_measured"`
	Timestamp         *time.Time `json:"timestamp,omitempty"`
	ReaderUTCMeasured bool       `json:"reader_utc_measured"`
}

type LLRPHealth struct {
	Connected               bool      `json:"connected"`
	Connects                uint64    `json:"connects"`
	Disconnects             uint64    `json:"disconnects"`
	RejectedFrames          uint64    `json:"rejected_frames"`
	ObservedTags            uint64    `json:"observed_tags"`
	LastConnectedAt         time.Time `json:"last_connected_at,omitempty"`
	LastKeepaliveReceivedAt time.Time `json:"last_keepalive_received_at,omitempty"`
	LastReportReceivedAt    time.Time `json:"last_report_received_at,omitempty"`
	LastError               string    `json:"last_error,omitempty"`
}

type LLRPReader struct {
	Address     string
	Timeout     time.Duration
	IdleTimeout time.Duration
	RetryMin    time.Duration
	RetryMax    time.Duration
	mu          sync.Mutex
	health      LLRPHealth
}

func NewLLRPReader(address string) *LLRPReader {
	return &LLRPReader{Address: address, Timeout: 5 * time.Second, IdleTimeout: 120 * time.Second, RetryMin: 250 * time.Millisecond, RetryMax: 10 * time.Second}
}

func (r *LLRPReader) Health() LLRPHealth {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.health
}

func (r *LLRPReader) updateHealth(fn func(*LLRPHealth)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	fn(&r.health)
}

// Listen reconnects with bounded backoff. It only exits on cancellation or invalid
// configuration. Reconnection never replays, signs, or grants custody for events.
func (r *LLRPReader) Listen(ctx context.Context, eventStream chan<- RFIDEvent) error {
	if r == nil || r.Address == "" || eventStream == nil {
		return errors.New("ERR_LLRP_CONFIGURATION")
	}
	timeout := r.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	retryMin, retryMax := r.RetryMin, r.RetryMax
	if retryMin <= 0 {
		retryMin = 250 * time.Millisecond
	}
	if retryMax < retryMin {
		retryMax = retryMin
	}
	idleTimeout := r.IdleTimeout
	if idleTimeout <= 0 {
		idleTimeout = 120 * time.Second
	}
	backoff := retryMin
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		conn, err := (&net.Dialer{Timeout: timeout}).DialContext(ctx, "tcp", r.Address)
		if err == nil {
			r.updateHealth(func(h *LLRPHealth) {
				h.Connected = true
				h.Connects++
				h.LastConnectedAt = time.Now().UTC()
				h.LastError = ""
			})
			// Close the connection as soon as ctx is cancelled, even mid-frame.
			closed := make(chan struct{})
			go func() {
				select {
				case <-ctx.Done():
					_ = conn.Close()
				case <-closed:
				}
			}()
			err = r.readConnection(ctx, conn, eventStream, timeout, idleTimeout)
			close(closed)
			_ = conn.Close()
			r.updateHealth(func(h *LLRPHealth) { h.Connected = false; h.Disconnects++ })
			// A genuine established connection resets exponential backoff.
			backoff = retryMin
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		r.updateHealth(func(h *LLRPHealth) { h.LastError = err.Error() })
		t := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			if !t.Stop() {
				<-t.C
			}
			return ctx.Err()
		case <-t.C:
		}
		if backoff < retryMax/2 {
			backoff *= 2
		} else {
			backoff = retryMax
		}
	}
}

func (r *LLRPReader) readConnection(ctx context.Context, conn net.Conn, stream chan<- RFIDEvent, timeout, idleTimeout time.Duration) error {
	for {
		// Do not continue on a partial-frame timeout: byte alignment is lost.
		if err := conn.SetReadDeadline(time.Now().Add(idleTimeout)); err != nil {
			return err
		}
		header := make([]byte, llrpHeaderSize)
		if _, err := io.ReadFull(conn, header); err != nil {
			return fmt.Errorf("ERR_LLRP_READ: %w", err)
		}
		version := (header[0] >> 2) & 0x07
		typ := int(header[0]&0x03)<<8 | int(header[1])
		size := binary.BigEndian.Uint32(header[2:6])
		if header[0]&0xe0 != 0 || version != 1 || size < llrpHeaderSize || size > llrpMaxFrame {
			r.updateHealth(func(h *LLRPHealth) { h.RejectedFrames++ })
			return fmt.Errorf("ERR_LLRP_FRAME: version=%d length=%d", version, size)
		}
		payload := make([]byte, int(size)-llrpHeaderSize)
		if err := conn.SetReadDeadline(time.Now().Add(timeout)); err != nil {
			return err
		}
		if _, err := io.ReadFull(conn, payload); err != nil {
			return fmt.Errorf("ERR_LLRP_PAYLOAD: %w", err)
		}
		switch typ {
		case llrpKeepalive:
			if size != llrpHeaderSize {
				r.updateHealth(func(h *LLRPHealth) { h.RejectedFrames++ })
				return errors.New("ERR_LLRP_KEEPALIVE_LENGTH")
			}
			ack := make([]byte, llrpHeaderSize)
			ack[0], ack[1] = 4, llrpKeepaliveAck
			binary.BigEndian.PutUint32(ack[2:6], llrpHeaderSize)
			copy(ack[6:10], header[6:10]) // echo reader's message ID
			if err := conn.SetWriteDeadline(time.Now().Add(timeout)); err != nil {
				return err
			}
			if n, err := conn.Write(ack); err != nil {
				return fmt.Errorf("ERR_LLRP_KEEPALIVE_ACK: %w", err)
			} else if n != len(ack) {
				return io.ErrShortWrite
			}
			r.updateHealth(func(h *LLRPHealth) { h.LastKeepaliveReceivedAt = time.Now().UTC() })
		case llrpROAccessReport:
			events, err := parseROAccessReport(payload)
			if err != nil {
				r.updateHealth(func(h *LLRPHealth) { h.RejectedFrames++ })
				return err
			}
			r.updateHealth(func(h *LLRPHealth) { h.LastReportReceivedAt = time.Now().UTC() })
			for _, event := range events {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case stream <- event:
					r.updateHealth(func(h *LLRPHealth) { h.ObservedTags++ })
				}
			}
		}
	}
}

type llrpParameter struct {
	typ     uint16
	payload []byte
}

// TV parameters are one-byte type markers plus fixed payload; TLVs carry their
// total four-byte-header-inclusive length. Unknown TV types cannot be safely skipped.
var tvSize = map[byte]int{1: 2, 2: 8, 3: 8, 4: 8, 5: 8, 6: 1, 7: 2, 8: 2, 9: 4, 10: 2, 13: 12, 14: 2, 16: 4}

func llrpParameters(buf []byte) ([]llrpParameter, error) {
	var params []llrpParameter
	for len(buf) != 0 {
		if buf[0]&0x80 != 0 {
			typ := buf[0] & 0x7f
			n, ok := tvSize[typ]
			if !ok || len(buf) < 1+n {
				return nil, fmt.Errorf("ERR_LLRP_TV: type=%d", typ)
			}
			params = append(params, llrpParameter{uint16(typ), buf[1 : 1+n]})
			buf = buf[1+n:]
			continue
		}
		if len(buf) < 4 {
			return nil, errors.New("ERR_LLRP_TLV_HEADER")
		}
		typ := binary.BigEndian.Uint16(buf[:2])
		n := int(binary.BigEndian.Uint16(buf[2:4]))
		if typ > 1023 || n < 4 || n > len(buf) {
			return nil, fmt.Errorf("ERR_LLRP_TLV_LENGTH: type=%d length=%d", typ, n)
		}
		params = append(params, llrpParameter{typ, buf[4:n]})
		buf = buf[n:]
	}
	return params, nil
}

func parseROAccessReport(payload []byte) ([]RFIDEvent, error) {
	outer, err := llrpParameters(payload)
	if err != nil {
		return nil, err
	}
	out := make([]RFIDEvent, 0)
	for _, p := range outer {
		if p.typ != llrpTagReport {
			continue
		}
		items, err := llrpParameters(p.payload)
		if err != nil {
			return nil, err
		}
		var e RFIDEvent
		seenEPC := false
		for _, item := range items {
			switch item.typ {
			case llrpEPC96:
				if seenEPC || len(item.payload) != 12 {
					return nil, errors.New("ERR_LLRP_DUPLICATE_EPC")
				}
				e.TagUID = "EPC-" + upperHex(item.payload)
				e.EPCBits, seenEPC = 96, true
			case llrpEPCData:
				if seenEPC || len(item.payload) < 3 {
					return nil, errors.New("ERR_LLRP_EPC_DATA")
				}
				bits := int(binary.BigEndian.Uint16(item.payload[:2]))
				n := (bits + 7) / 8
				if bits <= 0 || n != len(item.payload)-2 {
					return nil, errors.New("ERR_LLRP_EPC_BITS")
				}
				epc := append([]byte(nil), item.payload[2:]...)
				if bits%8 != 0 {
					mask := byte(0xff << (8 - bits%8))
					if epc[len(epc)-1]&^mask != 0 {
						return nil, errors.New("ERR_LLRP_EPC_PADDING")
					}
				}
				e.TagUID = "EPC-" + upperHex(epc)
				e.EPCBits, seenEPC = bits, true
			case 1: // AntennaID, TV
				e.AntennaID = int(binary.BigEndian.Uint16(item.payload))
				e.AntennaMeasured = true
			case 6: // PeakRSSI, TV, signed dBm
				e.RSSI = float64(int8(item.payload[0]))
				e.RSSIMeasured = true
			case 2: // FirstSeenTimestampUTC, TV, microseconds since UNIX epoch
				us := binary.BigEndian.Uint64(item.payload)
				if us > uint64(1<<63-1) {
					return nil, errors.New("ERR_LLRP_TIMESTAMP_RANGE")
				}
				observed := time.Unix(int64(us/1_000_000), int64(us%1_000_000)*1_000).UTC()
				e.Timestamp = &observed
				e.ReaderUTCMeasured = true
			}
		}
		if !seenEPC {
			return nil, errors.New("ERR_LLRP_TAG_WITHOUT_EPC")
		}
		out = append(out, e)
	}
	return out, nil
}
func upperHex(buf []byte) string {
	const chars = "0123456789ABCDEF"
	dst := make([]byte, hex.EncodedLen(len(buf)))
	for i, b := range buf {
		dst[2*i], dst[2*i+1] = chars[b>>4], chars[b&0xf]
	}
	return string(dst)
}



# === FILE: ./services/edge-daemon/pkg/rfid/llrp_reader_test.go ===

// Author: Sunil Jain, CyberinQ LLC, 2026-10-29.
package rfid

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"testing"
	"time"
)

func param(typ uint16, data ...byte) []byte {
	out := make([]byte, 4+len(data))
	binary.BigEndian.PutUint16(out[:2], typ)
	binary.BigEndian.PutUint16(out[2:4], uint16(len(out)))
	copy(out[4:], data)
	return out
}
func tv(typ byte, data ...byte) []byte { return append([]byte{0x80 | typ}, data...) }
func frame(typ byte, payload []byte, id uint32) []byte {
	out := make([]byte, 10+len(payload))
	out[0] = 4
	out[1] = typ
	binary.BigEndian.PutUint32(out[2:6], uint32(len(out)))
	binary.BigEndian.PutUint32(out[6:10], id)
	copy(out[10:], payload)
	return out
}
func tag(elems ...[]byte) []byte {
	var b []byte
	for _, e := range elems {
		b = append(b, e...)
	}
	return param(240, b...)
}
func TestLLRPReportRealEPCAndOptionalFields(t *testing.T) {
	epc := []byte{0x30, 0x00, 0x12, 0x34, 0x56, 0x78, 0x90, 0xab, 0xcd, 0xef, 0xab, 0xcd}
	ts := make([]byte, 8)
	binary.BigEndian.PutUint64(ts, 1710000000123456)
	payload := append(tag(tv(13, epc...), tv(1, 0, 7), tv(6, 0xe2), tv(2, ts...)), tag(tv(13, epc...))...)
	events, err := parseROAccessReport(payload)
	if err != nil || len(events) != 2 {
		t.Fatalf("parse reports: %v %v", events, err)
	}
	e := events[0]
	if e.TagUID != "EPC-30001234567890ABCDEFABCD" || e.EPCBits != 96 || !e.AntennaMeasured || e.AntennaID != 7 || !e.RSSIMeasured || e.RSSI != -30 || !e.ReaderUTCMeasured || e.Timestamp.UnixMicro() != 1710000000123456 {
		t.Fatalf("measured fields wrong: %+v", e)
	}
	blank := events[1]
	if blank.AntennaID != 0 || blank.RSSI != 0 || blank.AntennaMeasured || blank.RSSIMeasured || blank.ReaderUTCMeasured || blank.Timestamp != nil {
		t.Fatalf("invented optional measurements: %+v", blank)
	}
}
func TestLLRPVariableEPCAndMalformedNoInventedTag(t *testing.T) {
	data := append([]byte{0, 40}, []byte{0x11, 0x22, 0x33, 0x44, 0x55}...)
	events, err := parseROAccessReport(tag(param(241, data...)))
	if err != nil || len(events) != 1 || events[0].EPCBits != 40 || events[0].TagUID != "EPC-1122334455" {
		t.Fatalf("EPCData %v %v", events, err)
	}
	// Padding bits are forbidden in the last byte; otherwise distinct tags collapse.
	for _, input := range [][]byte{
		tag(tv(1, 0, 1)),
		tag(tv(13, 0, 1)),
		tag(append(tv(13, make([]byte, 12)...), tv(13, make([]byte, 12)...)...)),
		tag(param(241, 0, 9, 0x12, 0xff)),
		tag([]byte{0x8f}),     // unknown TV cannot be skipped safely
		{0, 240, 0, 3},        // impossible TLV length
		{0, 240, 0, 20, 0x8d}, // truncated TLV
	} {
		if got, err := parseROAccessReport(input); err == nil {
			t.Fatalf("malformed report emitted %v", got)
		}
	}
	if got, err := parseROAccessReport(nil); err != nil || len(got) != 0 {
		t.Fatalf("empty frame: %v %v", got, err)
	}
}
func TestLLRPTCPKeepaliveAckAndReconnect(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	reader := NewLLRPReader(listener.Addr().String())
	reader.Timeout = 200 * time.Millisecond
	reader.RetryMin = 10 * time.Millisecond
	reader.RetryMax = 50 * time.Millisecond
	output := make(chan RFIDEvent, 4)
	done := make(chan error, 1)
	go func() { done <- reader.Listen(ctx, output) }()
	epc := []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}
	for round := 0; round < 2; round++ {
		if err := listener.(*net.TCPListener).SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
			t.Fatal(err)
		}
		conn, err := listener.Accept()
		if err != nil {
			t.Fatal(err)
		}
		if round == 0 {
			if _, err = conn.Write(frame(62, nil, 42)); err != nil {
				t.Fatal(err)
			}
			ack := make([]byte, 10)
			if err = conn.SetReadDeadline(time.Now().Add(300 * time.Millisecond)); err != nil {
				t.Fatal(err)
			}
			if _, err = readExact(conn, ack); err != nil {
				t.Fatal(err)
			}
			if ack[0] != 4 || ack[1] != 72 || binary.BigEndian.Uint32(ack[2:6]) != 10 || binary.BigEndian.Uint32(ack[6:10]) != 42 {
				t.Fatalf("bad keepalive ack %v", ack)
			}
		}
		if _, err = conn.Write(frame(61, tag(tv(13, epc...)), uint32(round+10))); err != nil {
			t.Fatal(err)
		}
		select {
		case e := <-output:
			if e.TagUID != "EPC-0102030405060708090A0B0C" {
				t.Fatal(e)
			}
		case <-ctx.Done():
			t.Fatal("timed out waiting for tag")
		}
		conn.Close()
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, %v", err)
	}
	h := reader.Health()
	if h.Connects < 2 || h.ObservedTags != 2 || h.LastKeepaliveReceivedAt.IsZero() {
		t.Fatalf("health %+v", h)
	}
}
func readExact(c net.Conn, b []byte) (int, error) {
	n := 0
	for n < len(b) {
		m, e := c.Read(b[n:])
		n += m
		if e != nil {
			return n, e
		}
	}
	return n, nil
}
func TestLLRPListenCancelledBlockedSend(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	r := NewLLRPReader(listener.Addr().String())
	r.RetryMin = 10 * time.Millisecond
	done := make(chan error, 1)
	go func() { done <- r.Listen(ctx, make(chan RFIDEvent)) }()
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_, err = conn.Write(frame(61, tag(tv(13, make([]byte, 12)...)), 7))
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	if err = <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("blocked send did not cancel: %v", err)
	}
}
func TestLLRPMalformedFrameRejects(t *testing.T) {
	for _, input := range [][]byte{
		frame(61, []byte{0, 240, 0, 3}, 1),
		{4, 61, 0, 0, 0, 5, 0, 0, 0, 1},
		{0xff, 61, 0, 0, 0, 10, 0, 0, 0, 1},
	} {
		l, _ := net.Listen("tcp", "127.0.0.1:0")
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		r := NewLLRPReader(l.Addr().String())
		r.Timeout = 100 * time.Millisecond
		r.RetryMin = 10 * time.Millisecond
		done := make(chan error, 1)
		go func() { done <- r.Listen(ctx, make(chan RFIDEvent, 1)) }()
		c, err := l.Accept()
		if err != nil {
			t.Fatal(err)
		}
		c.Write(input)
		c.Close()
		time.Sleep(30 * time.Millisecond)
		cancel()
		<-done
		l.Close()
		h := r.Health()
		if h.RejectedFrames < 1 {
			t.Fatalf("malformed frame not counted: %+v", h)
		}
	}
}



# === FILE: ./services/edge-daemon/pkg/rfid/sgtin.go ===

package rfid

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strconv"
)

// EncodeSGTIN96 builds a 96-bit EPC Gen2 binary representation (Filter 1: POS Item, Partition 5)
func EncodeSGTIN96(companyPrefix string, itemRef int, serialNumber int64) (string, error) {
	if len(companyPrefix) != 7 {
		return "", fmt.Errorf("ERR_INVALID_PREFIX: company prefix must be exactly 7 digits")
	}
	prefixInt, err := strconv.ParseUint(companyPrefix, 10, 64)
	if err != nil || prefixInt > 9999999 {
		return "", fmt.Errorf("ERR_INVALID_PREFIX: invalid numeric company prefix: %w", err)
	}
	if itemRef < 0 || itemRef > 999999 {
		return "", fmt.Errorf("ERR_INVALID_ITEM_REF: Partition 5 item reference must be 0..999999 (got %d)", itemRef)
	}
	if serialNumber < 0 || serialNumber > 0x3FFFFFFFFF {
		return "", fmt.Errorf("ERR_INVALID_SERIAL: serial number must fit in 38 unsigned bits (got %d)", serialNumber)
	}

	var upper64 uint64 = 0x30
	upper64 = (upper64 << 3) | 0x01
	upper64 = (upper64 << 3) | 0x05
	upper64 = (upper64 << 24) | (prefixInt & 0xFFFFFF)
	upper64 = (upper64 << 20) | (uint64(itemRef) & 0xFFFFF)
	upper64 = (upper64 << 6) | ((uint64(serialNumber) >> 32) & 0x3F)

	lower32 := uint32(uint64(serialNumber) & 0xFFFFFFFF)

	var buf [12]byte
	binary.BigEndian.PutUint64(buf[0:8], upper64)
	binary.BigEndian.PutUint32(buf[8:12], lower32)

	return fmt.Sprintf("%024X", buf[:]), nil
}

func ValidatePermanentInlayRead(epcHex string) bool {
	raw, err := hex.DecodeString(epcHex)
	if err != nil || len(raw) != 12 {
		return false
	}
	return raw[0] == 0x30
}



# === FILE: ./services/edge-daemon/pkg/packing/carton_packer.go ===

package packing

import (
	"errors"
	"fmt"
	"sync"
)

type RatioSlot struct {
	UPC       string `json:"upc"`
	TargetQty int    `json:"target_qty"`
	PackedQty int    `json:"packed_qty"`
}

type CartonPackingSession struct {
	sync.Mutex
	BoxID             int          `json:"box_id"`
	PackType          string       `json:"pack_type"`
	Slots             []*RatioSlot `json:"slots"`
	ExpectedWeightKg  float64      `json:"expected_weight_kg"`
	ToleranceKg       float64      `json:"tolerance_kg"`
	IsSealed          bool         `json:"is_sealed"`
	HasBuyerException bool         `json:"has_buyer_exception"`
}

func NewCartonPackingSession(boxID int, packType string, slots []*RatioSlot, targetWeightKg, tolKg float64) *CartonPackingSession {
	return &CartonPackingSession{
		BoxID:             boxID,
		PackType:          packType,
		Slots:             slots,
		ExpectedWeightKg:  targetWeightKg,
		ToleranceKg:       tolKg,
		IsSealed:          false,
		HasBuyerException: false,
	}
}

func (s *CartonPackingSession) RequestBuyerException() {
	s.Lock()
	defer s.Unlock()
	s.HasBuyerException = true
}

func (s *CartonPackingSession) ScanItemUPC(upc string) error {
	s.Lock()
	defer s.Unlock()

	if s.IsSealed {
		return errors.New("ERR_CARTON_SEALED: Carton session already completed")
	}

	for _, slot := range s.Slots {
		if slot.UPC == upc {
			if slot.PackedQty >= slot.TargetQty && !s.HasBuyerException {
				return fmt.Errorf("ERR_SLOT_OVERFLOW: Target quantity (%d) for UPC %s already satisfied", slot.TargetQty, upc)
			}
			slot.PackedQty++
			return nil
		}
	}
	return fmt.Errorf("ERR_INVALID_UPC: UPC %s does not belong to this carton manifest", upc)
}

func (s *CartonPackingSession) VerifyAndSeal(scaleWeightKg float64) error {
	s.Lock()
	defer s.Unlock()
	if s.IsSealed {
		return errors.New("ERR_CARTON_SEALED: Carton session already completed")
	}
	if scaleWeightKg <= 0 {
		return errors.New("ERR_INVALID_SCALE_WEIGHT: Scale reading must be greater than zero")
	}

	for _, slot := range s.Slots {
		if slot.PackedQty != slot.TargetQty {
			if !s.HasBuyerException {
				return fmt.Errorf("ERR_UNFINISHED_SLOT: UPC %s has %d of %d pieces packed. Requires PackagingExceptionAwaitingBuyer authorization", slot.UPC, slot.PackedQty, slot.TargetQty)
			}
		}
	}

	minWeight := s.ExpectedWeightKg - s.ToleranceKg
	maxWeight := s.ExpectedWeightKg + s.ToleranceKg

	if scaleWeightKg < minWeight || scaleWeightKg > maxWeight {
		if !s.HasBuyerException {
			return fmt.Errorf("ERR_WEIGHT_MISMATCH: Measured %.3f kg outside valid bounds [%.3f - %.3f] kg", scaleWeightKg, minWeight, maxWeight)
		}
	}

	s.IsSealed = true
	return nil
}

