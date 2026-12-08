// Author: Sunil Jain, CyberinQ LLC
// Operation Breakdown (OB) Bulletin Engine & API (v59):
// Supports IE section-grouped operation tables, live SAM / pitch / target / manpower rollups,
// NFC/UHF reader & tracking modes, 21-type machinery + manual work summary vs. factory roster,
// and DRAFT -> MANAGER_REVIEWED -> CEO/Approver immutable sign-off workflow.
package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"
)

// Standard factory IE machine types in canonical bulletin display order.
var standardIEMachineTypes = []string{
	"SNLS",
	"SNCS",
	"SNEC",
	"DNCS",
	"DNLS",
	"3T O/L",
	"4T O/L",
	"5T O/L",
	"2T F/L",
	"3T F/L",
	"4T F/L",
	"5T F/L",
	"KANSAI",
	"BARTACK",
	"BUTTON HOLE",
	"BUTTON STITCH",
	"APW",
	"BLIND STITCH",
	"KEY HOLE",
	"SPOT TACK",
	"SNAP",
}

// Standard manual work categories in canonical bulletin display order.
var standardIEManualTypes = []string{
	"HELPER",
	"I-TABLE",
	"CHECKER",
}

// Standard bulletin garment sections in display order.
var standardOBSections = []string{
	"Back Section",
	"Front Section",
	"Waist Band Section",
	"Assembly",
	"Finishing & Packing",
}

type operationBulletinOp struct {
	Section               string  `json:"section"`
	SlNo                  int     `json:"sl_no"`
	OperatorID            string  `json:"operator_id,omitempty"`
	WorkstationID         string  `json:"workstation_id,omitempty"`
	OperationID           string  `json:"operation_id"`
	Description           string  `json:"description"`
	Frequency             int     `json:"frequency"`
	ReaderID              string  `json:"reader_id,omitempty"`
	MachineType           string  `json:"machine_type"`
	CanonicalMachineClass string  `json:"canonical_machine_class,omitempty"`
	SkillGrade            string  `json:"skill_grade"`
	SAM                   float64 `json:"sam"`
	NoOfOperators         float64 `json:"no_of_operators"`
	NoOfWS                float64 `json:"no_of_ws"`
	TargetPerHr           int     `json:"target_per_hr"`
	TargetPerDay          int     `json:"target_per_day"`
	CycleTimePerWS        float64 `json:"cycle_time_per_ws"`
	IsBottleneck          bool    `json:"is_bottleneck,omitempty"`
	TrackBundleAlone      bool    `json:"track_bundle_alone,omitempty"`
	TrackBundleWithBundle bool    `json:"track_bundle_with_bundle,omitempty"`
	TrackSinglePc         bool    `json:"track_single_pc,omitempty"`
	TrackValidate         bool    `json:"track_validate,omitempty"`
	Notes                 string  `json:"notes,omitempty"`
}

type obMachinerySummaryRow struct {
	SlNo          int     `json:"sl_no"`
	MachineType   string  `json:"machine_type"`
	CanonicalType string  `json:"canonical_type,omitempty"`
	NoOfMachines  float64 `json:"no_of_machines"`
	SAM           float64 `json:"sam"`
	OwnedCount    int     `json:"owned_count"`
	Gap           int     `json:"gap"`
}

type obManualSummaryRow struct {
	SlNo        int     `json:"sl_no"`
	Category    string  `json:"category"`
	NoOfWorkers float64 `json:"no_of_workers"`
	SAM         float64 `json:"sam"`
}

type obSectionSummaryRow struct {
	Section    string  `json:"section"`
	OpCount    int     `json:"op_count"`
	TotalSAM   float64 `json:"total_sam"`
	TotalWS    float64 `json:"total_ws"`
	MachineSAM float64 `json:"machine_sam"`
	ManualSAM  float64 `json:"manual_sam"`
}

type operationBulletinSummary struct {
	TotalSAM              float64                 `json:"total_sam"`
	MachineSAM            float64                 `json:"machine_sam"`
	ManualSAM             float64                 `json:"manual_sam"`
	BasicPitchTime        float64                 `json:"basic_pitch_time"`
	PeakTarget            int                     `json:"peak_target"`
	PeakPcsPerMc          int                     `json:"peak_pcs_per_mc"`
	NoOfOperators         int                     `json:"no_of_operators"`
	NoOfHelpers           int                     `json:"no_of_helpers"`
	NoOfPressMen          int                     `json:"no_of_press_men"`
	NoOfCheckers          int                     `json:"no_of_checkers"`
	TotalManpower         int                     `json:"total_manpower"`
	MachineWSTotal        float64                 `json:"machine_ws_total"`
	ManualWSTotal         float64                 `json:"manual_ws_total"`
	DirectManpowerWS      float64                 `json:"direct_manpower_ws"`
	TotalCalcOperators    float64                 `json:"total_calc_operators"`
	TotalWSTotal          float64                 `json:"total_ws_total"`
	EffectiveShiftMinutes float64                 `json:"effective_shift_minutes"`
	LineBalanceEffPct     float64                 `json:"line_balance_eff_pct"`
	BottleneckOperationID string                  `json:"bottleneck_operation_id,omitempty"`
	BottleneckDescription string                  `json:"bottleneck_description,omitempty"`
	BottleneckCycleTime   float64                 `json:"bottleneck_cycle_time"`
	MachinerySummary      []obMachinerySummaryRow `json:"machinery_summary"`
	ManualSummary         []obManualSummaryRow    `json:"manual_summary"`
	SectionSummary        []obSectionSummaryRow   `json:"section_summary"`
}

type operationBulletinRecord struct {
	ID                  string                   `json:"id,omitempty"`
	StyleCode           string                   `json:"style_code"`
	PONumber            string                   `json:"po_number"`
	VersionNo           int                      `json:"version_no"`
	Status              string                   `json:"status"`
	Buyer               string                   `json:"buyer"`
	RefNo               string                   `json:"ref_no"`
	SizeRange           string                   `json:"size_range"`
	Description         string                   `json:"description"`
	Fabric              string                   `json:"fabric"`
	ShiftMinutes        int                      `json:"shift_minutes"`
	TargetEfficiencyPct float64                  `json:"target_efficiency_pct"`
	PlannedTargetPerDay int                      `json:"planned_target_per_day"`
	Operations          []operationBulletinOp    `json:"operations"`
	Summary             operationBulletinSummary `json:"summary"`
	PreparedBy          string                   `json:"prepared_by,omitempty"`
	ReviewedBy          string                   `json:"reviewed_by,omitempty"`
	ReviewedAt          *time.Time               `json:"reviewed_at,omitempty"`
	ApprovedBy          string                   `json:"approved_by,omitempty"`
	ApprovedAt          *time.Time               `json:"approved_at,omitempty"`
	ApprovalNote        string                   `json:"approval_note,omitempty"`
	ApprovalDigest      string                   `json:"approval_digest,omitempty"`
	CreatedAt           *time.Time               `json:"created_at,omitempty"`
	UpdatedAt           *time.Time               `json:"updated_at,omitempty"`
}

type operationBulletinVersionMeta struct {
	ID            string     `json:"id"`
	StyleCode     string     `json:"style_code"`
	PONumber      string     `json:"po_number"`
	VersionNo     int        `json:"version_no"`
	Status        string     `json:"status"`
	Buyer         string     `json:"buyer"`
	RefNo         string     `json:"ref_no"`
	TotalSAM      float64    `json:"total_sam"`
	TotalManpower int        `json:"total_manpower"`
	PeakTarget    int        `json:"peak_target"`
	OpCount       int        `json:"op_count"`
	PreparedBy    string     `json:"prepared_by,omitempty"`
	ReviewedBy    string     `json:"reviewed_by,omitempty"`
	ApprovedBy    string     `json:"approved_by,omitempty"`
	ApprovedAt    *time.Time `json:"approved_at,omitempty"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

type operationBulletinSaveRequest struct {
	ID                  string                `json:"id,omitempty"`
	Action              string                `json:"action,omitempty"` // save_draft | manager_review | approve | reopen_version
	NewVersion          bool                  `json:"new_version,omitempty"`
	StyleCode           string                `json:"style_code"`
	PONumber            string                `json:"po_number"`
	Buyer               string                `json:"buyer"`
	RefNo               string                `json:"ref_no"`
	SizeRange           string                `json:"size_range"`
	Description         string                `json:"description"`
	Fabric              string                `json:"fabric"`
	ShiftMinutes        int                   `json:"shift_minutes"`
	TargetEfficiencyPct float64               `json:"target_efficiency_pct"`
	PlannedTargetPerDay int                   `json:"planned_target_per_day"`
	Operations          []operationBulletinOp `json:"operations"`
	ApprovalNote        string                `json:"approval_note,omitempty"`
	ActorID             string                `json:"actor_id,omitempty"`
}

func isManualMachineType(mt string) bool {
	switch normalizeIEMachineType(mt) {
	case "HELPER", "I-TABLE", "CHECKER":
		return true
	default:
		return false
	}
}

func normalizeIEMachineType(raw string) string {
	u := strings.ToUpper(strings.TrimSpace(raw))
	u = strings.ReplaceAll(u, "_", " ")
	u = strings.Join(strings.Fields(u), " ")
	switch u {
	case "", "SINGLE NEEDLE LOCKSTITCH", "SINGLE NEEDLE", "SNLS", "LOCKSTITCH":
		return "SNLS"
	case "SNCS", "SINGLE NEEDLE CHAINSTITCH":
		return "SNCS"
	case "SNEC", "SINGLE NEEDLE EDGE CUTTER", "EDGE CUTTER":
		return "SNEC"
	case "DNCS", "DOUBLE NEEDLE CHAINSTITCH", "FEED OF THE ARM":
		return "DNCS"
	case "DNLS", "DOUBLE NEEDLE LOCKSTITCH", "DOUBLE NEEDLE":
		return "DNLS"
	case "3T O/L", "3T OL", "OVERLOCK 3 THREAD", "3 THREAD OVERLOCK", "3T OVERLOCK":
		return "3T O/L"
	case "4T O/L", "4T OL", "OVERLOCK 4 THREAD", "4 THREAD OVERLOCK", "4T OVERLOCK", "OVERLOCK":
		return "4T O/L"
	case "5T O/L", "5T OL", "OVERLOCK 5 THREAD", "5 THREAD OVERLOCK", "5T OVERLOCK":
		return "5T O/L"
	case "2T F/L", "2T FL":
		return "2T F/L"
	case "3T F/L", "3T FL":
		return "3T F/L"
	case "4T F/L", "4T FL", "FLATLOCK INTERLOCK", "FLATLOCK":
		return "4T F/L"
	case "5T F/L", "5T FL":
		return "5T F/L"
	case "KANSAI", "MULTI NEEDLE", "WAISTBAND KANSAI":
		return "KANSAI"
	case "BARTACK", "BAR TACK":
		return "BARTACK"
	case "BUTTON HOLE", "BUTTONHOLE", "STRAIGHT BUTTONHOLE":
		return "BUTTON HOLE"
	case "KEY HOLE", "KEYHOLE", "BUTTONHOLE INDEXER", "KEYHOLE BUTTONHOLE":
		return "KEY HOLE"
	case "BUTTON STITCH", "BUTTON SEWER", "BUTTON ATTACH":
		return "BUTTON STITCH"
	case "APW", "AUTO POCKET WELT", "AUTO WELT":
		return "APW"
	case "BLIND STITCH", "BLINDSTITCH", "BLIND HEM":
		return "BLIND STITCH"
	case "SPOT TACK", "SPOTTACK":
		return "SPOT TACK"
	case "SNAP", "HOOK & BAR", "HOOK AND BAR":
		return "SNAP"
	case "FUSING PRESS", "FUSING", "FUSE":
		return "FUSING"
	case "HELPER", "MANUAL", "HAND WORK", "HANDWORK", "TABLE":
		return "HELPER"
	case "I-TABLE", "ITABLE", "IRON TABLE", "PRESS", "STEAM PRESS", "GRAVITY STEAM PRESS", "IRONING":
		return "I-TABLE"
	case "CHECKER", "QC", "INSPECTION", "QUALITY CHECKER":
		return "CHECKER"
	default:
		return u
	}
}

func canonicalMachineClassForIECode(ieCode string) string {
	switch normalizeIEMachineType(ieCode) {
	case "SNLS", "SNCS", "SNEC", "APW":
		return "SINGLE_NEEDLE_LOCKSTITCH"
	case "DNLS", "DNCS", "KANSAI":
		return "DOUBLE_NEEDLE_LOCKSTITCH"
	case "3T O/L":
		return "OVERLOCK_3_THREAD"
	case "4T O/L":
		return "OVERLOCK_4_THREAD"
	case "5T O/L":
		return "OVERLOCK_5_THREAD"
	case "2T F/L", "3T F/L", "4T F/L", "5T F/L", "BLIND STITCH":
		return "FLATLOCK_INTERLOCK"
	case "BARTACK", "SPOT TACK":
		return "BARTACK"
	case "BUTTON HOLE", "KEY HOLE":
		return "BUTTONHOLE_INDEXER"
	case "BUTTON STITCH", "SNAP":
		return "BUTTON_SEWER"
	case "FUSING":
		return "FUSING_PRESS"
	case "I-TABLE":
		return "GRAVITY_STEAM_PRESS"
	case "HELPER":
		return "MANUAL_HELPER"
	case "CHECKER":
		return "QC_CHECKER"
	default:
		return strings.ReplaceAll(normalizeIEMachineType(ieCode), " ", "_")
	}
}

func normalizeOBSection(raw string) string {
	t := strings.TrimSpace(raw)
	if t == "" {
		return "Assembly"
	}
	low := strings.ToLower(t)
	switch {
	case strings.Contains(low, "back"):
		return "Back Section"
	case strings.Contains(low, "front"):
		return "Front Section"
	case strings.Contains(low, "waist"):
		return "Waist Band Section"
	case strings.Contains(low, "assem"):
		return "Assembly"
	case strings.Contains(low, "finish") || strings.Contains(low, "pack"):
		return "Finishing & Packing"
	default:
		return t
	}
}

func roundTo2(v float64) float64 { return math.Round(v*100) / 100 }
func roundTo1(v float64) float64 { return math.Round(v*10) / 10 }

// computeOperationBulletin deterministically recalculates every per-operation IE metric,
// section rollup, 21-type machinery requirement, and 3-category manual work summary.
func computeOperationBulletin(
	ops []operationBulletinOp,
	shiftMinutes int,
	targetEfficiencyPct float64,
	plannedTargetPerDay int,
	ownedByCanonical map[string]int,
) ([]operationBulletinOp, operationBulletinSummary) {
	if shiftMinutes <= 0 {
		shiftMinutes = 480
	}
	if targetEfficiencyPct <= 0 {
		targetEfficiencyPct = 100
	}
	effShiftMin := float64(shiftMinutes) * (targetEfficiencyPct / 100.0)

	cleaned := make([]operationBulletinOp, 0, len(ops))
	secCounts := map[string]int{}
	var totalSAM, machineSAM, manualSAM float64
	var machineWS, helperWS, pressWS, checkerWS, totalWS float64

	for idx, raw := range ops {
		op := raw
		op.Section = normalizeOBSection(op.Section)
		secCounts[op.Section]++
		op.SlNo = secCounts[op.Section]
		op.OperationID = strings.TrimSpace(op.OperationID)
		if op.OperationID == "" {
			op.OperationID = fmt.Sprintf("OP-%03d", idx+1)
		}
		op.Description = strings.TrimSpace(op.Description)
		if op.Description == "" {
			op.Description = op.OperationID
		}
		if op.Frequency <= 0 {
			op.Frequency = 1
		}
		op.MachineType = normalizeIEMachineType(op.MachineType)
		op.CanonicalMachineClass = canonicalMachineClassForIECode(op.MachineType)
		g := strings.ToUpper(strings.TrimSpace(op.SkillGrade))
		if g != "A" && g != "B" && g != "C" {
			g = "B"
		}
		op.SkillGrade = g
		if op.SAM < 0 || math.IsNaN(op.SAM) || math.IsInf(op.SAM, 0) {
			op.SAM = 0
		}
		op.SAM = roundTo2(op.SAM)
		if op.NoOfWS <= 0 || math.IsNaN(op.NoOfWS) || math.IsInf(op.NoOfWS, 0) {
			op.NoOfWS = 1.0
		}
		op.NoOfWS = roundTo2(op.NoOfWS)
		op.OperatorID = strings.TrimSpace(op.OperatorID)
		op.WorkstationID = strings.TrimSpace(op.WorkstationID)
		op.ReaderID = strings.TrimSpace(op.ReaderID)
		op.Notes = strings.TrimSpace(op.Notes)
		op.IsBottleneck = false

		totalSAM += op.SAM
		totalWS += op.NoOfWS
		switch op.MachineType {
		case "HELPER":
			manualSAM += op.SAM
			helperWS += op.NoOfWS
		case "I-TABLE":
			manualSAM += op.SAM
			pressWS += op.NoOfWS
		case "CHECKER":
			manualSAM += op.SAM
			checkerWS += op.NoOfWS
		default:
			machineSAM += op.SAM
			machineWS += op.NoOfWS
		}
		cleaned = append(cleaned, op)
	}

	directWS := machineWS + helperWS + pressWS
	var rawPitch float64
	if plannedTargetPerDay > 0 {
		rawPitch = effShiftMin / float64(plannedTargetPerDay)
	} else if directWS > 0 && totalSAM > 0 {
		rawPitch = totalSAM / directWS
	}

	peakTarget := 0
	if plannedTargetPerDay > 0 {
		peakTarget = plannedTargetPerDay
	} else if rawPitch > 0 {
		peakTarget = int(math.Round(effShiftMin / rawPitch))
	}

	peakPcsPerMc := 0
	if machineWS > 0 && peakTarget > 0 {
		peakPcsPerMc = int(math.Round(float64(peakTarget) / machineWS))
	}

	var totalCalcOps float64
	bottleneckIdx := -1
	var maxCycle float64

	machWSMap := map[string]float64{}
	machSAMMap := map[string]float64{}
	extraMachSet := map[string]bool{}
	stdMachLookup := map[string]bool{}
	for _, mt := range standardIEMachineTypes {
		stdMachLookup[mt] = true
	}

	sectionOrder := []string{}
	sectionMap := map[string]*obSectionSummaryRow{}

	for i := range cleaned {
		op := &cleaned[i]
		if op.SAM > 0 && rawPitch > 0 {
			op.NoOfOperators = roundTo1(op.SAM / rawPitch)
			totalCalcOps += op.SAM / rawPitch
		} else {
			op.NoOfOperators = 0
		}
		if op.SAM > 0 {
			op.TargetPerHr = int(math.Round(60.0 / op.SAM))
			op.TargetPerDay = int(math.Round((effShiftMin / op.SAM) * op.NoOfWS))
			if op.NoOfWS > 0 {
				op.CycleTimePerWS = roundTo2(op.SAM / op.NoOfWS)
				if op.MachineType != "CHECKER" && (op.SAM/op.NoOfWS) > maxCycle {
					maxCycle = op.SAM / op.NoOfWS
					bottleneckIdx = i
				}
			}
		} else {
			op.TargetPerHr = 0
			op.TargetPerDay = peakTarget
			op.CycleTimePerWS = 0
		}

		machWSMap[op.MachineType] += op.NoOfWS
		machSAMMap[op.MachineType] += op.SAM
		if !isManualMachineType(op.MachineType) && !stdMachLookup[op.MachineType] {
			extraMachSet[op.MachineType] = true
		}

		sr, exists := sectionMap[op.Section]
		if !exists {
			sr = &obSectionSummaryRow{Section: op.Section}
			sectionMap[op.Section] = sr
			sectionOrder = append(sectionOrder, op.Section)
		}
		sr.OpCount++
		sr.TotalSAM += op.SAM
		sr.TotalWS += op.NoOfWS
		if isManualMachineType(op.MachineType) {
			sr.ManualSAM += op.SAM
		} else {
			sr.MachineSAM += op.SAM
		}
	}

	bottleneckOpID := ""
	bottleneckDesc := ""
	if bottleneckIdx >= 0 {
		cleaned[bottleneckIdx].IsBottleneck = true
		bottleneckOpID = cleaned[bottleneckIdx].OperationID
		bottleneckDesc = cleaned[bottleneckIdx].Description
	}

	lineBalanceEff := 0.0
	if directWS > 0 && maxCycle > 0 && totalSAM > 0 {
		lineBalanceEff = roundTo1((totalSAM / (directWS * maxCycle)) * 100.0)
	}

	// Build Machinery Requirement Summary (all 21 standard + any extra non-manual types)
	extraMach := make([]string, 0, len(extraMachSet))
	for mt := range extraMachSet {
		extraMach = append(extraMach, mt)
	}
	sort.Strings(extraMach)

	allMachTypes := make([]string, 0, len(standardIEMachineTypes)+len(extraMach))
	allMachTypes = append(allMachTypes, standardIEMachineTypes...)
	allMachTypes = append(allMachTypes, extraMach...)

	machSummary := make([]obMachinerySummaryRow, 0, len(allMachTypes))
	for idx, mt := range allMachTypes {
		canon := canonicalMachineClassForIECode(mt)
		owned := 0
		if ownedByCanonical != nil {
			if c, ok := ownedByCanonical[mt]; ok {
				owned = c
			} else if c, ok := ownedByCanonical[canon]; ok {
				owned = c
			}
		}
		reqWS := roundTo2(machWSMap[mt])
		reqInt := int(math.Ceil(reqWS - 1e-9))
		gap := 0
		if reqInt > 0 && owned > 0 {
			gap = owned - reqInt
		} else if reqInt > 0 && len(ownedByCanonical) > 0 {
			gap = -reqInt
		}
		machSummary = append(machSummary, obMachinerySummaryRow{
			SlNo:          idx + 1,
			MachineType:   mt,
			CanonicalType: canon,
			NoOfMachines:  reqWS,
			SAM:           roundTo2(machSAMMap[mt]),
			OwnedCount:    owned,
			Gap:           gap,
		})
	}

	manualSummary := make([]obManualSummaryRow, 0, len(standardIEManualTypes))
	for idx, cat := range standardIEManualTypes {
		manualSummary = append(manualSummary, obManualSummaryRow{
			SlNo:        idx + 1,
			Category:    cat,
			NoOfWorkers: roundTo2(machWSMap[cat]),
			SAM:         roundTo2(machSAMMap[cat]),
		})
	}

	secSummary := make([]obSectionSummaryRow, 0, len(sectionOrder))
	for _, sName := range sectionOrder {
		sr := sectionMap[sName]
		sr.TotalSAM = roundTo2(sr.TotalSAM)
		sr.TotalWS = roundTo2(sr.TotalWS)
		sr.MachineSAM = roundTo2(sr.MachineSAM)
		sr.ManualSAM = roundTo2(sr.ManualSAM)
		secSummary = append(secSummary, *sr)
	}

	summary := operationBulletinSummary{
		TotalSAM:              roundTo2(totalSAM),
		MachineSAM:            roundTo2(machineSAM),
		ManualSAM:             roundTo2(manualSAM),
		BasicPitchTime:        roundTo2(rawPitch),
		PeakTarget:            peakTarget,
		PeakPcsPerMc:          peakPcsPerMc,
		NoOfOperators:         int(math.Round(machineWS)),
		NoOfHelpers:           int(math.Round(helperWS)),
		NoOfPressMen:          int(math.Round(pressWS)),
		NoOfCheckers:          int(math.Round(checkerWS)),
		TotalManpower:         int(math.Round(totalWS)),
		MachineWSTotal:        roundTo2(machineWS),
		ManualWSTotal:         roundTo2(helperWS + pressWS + checkerWS),
		DirectManpowerWS:      roundTo2(directWS),
		TotalCalcOperators:    roundTo2(totalCalcOps),
		TotalWSTotal:          roundTo2(totalWS),
		EffectiveShiftMinutes: roundTo2(effShiftMin),
		LineBalanceEffPct:     lineBalanceEff,
		BottleneckOperationID: bottleneckOpID,
		BottleneckDescription: bottleneckDesc,
		BottleneckCycleTime:   roundTo2(maxCycle),
		MachinerySummary:      machSummary,
		ManualSummary:         manualSummary,
		SectionSummary:        secSummary,
	}
	return cleaned, summary
}

func computeBulletinApprovalDigest(rec operationBulletinRecord) string {
	payload := map[string]any{
		"style_code":             rec.StyleCode,
		"po_number":              rec.PONumber,
		"version_no":             rec.VersionNo,
		"buyer":                  rec.Buyer,
		"ref_no":                 rec.RefNo,
		"size_range":             rec.SizeRange,
		"description":            rec.Description,
		"fabric":                 rec.Fabric,
		"shift_minutes":          rec.ShiftMinutes,
		"target_efficiency_pct":  rec.TargetEfficiencyPct,
		"planned_target_per_day": rec.PlannedTargetPerDay,
		"operations":             rec.Operations,
		"total_sam":              rec.Summary.TotalSAM,
		"total_manpower":         rec.Summary.TotalManpower,
	}
	raw, _ := json.Marshal(payload)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func loadOwnedMachinesRoster(ctx context.Context, tx *sql.Tx, tenant string) map[string]int {
	owned := map[string]int{}
	if tx == nil {
		return owned
	}
	if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_ob_roster`); spErr != nil {
		return owned
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT UPPER(TRIM(canonical_class)), COUNT(*)::int
		FROM machine_roster
		WHERE tenant_id=$1 AND UPPER(COALESCE(status,'ACTIVE')) NOT IN ('BREAKDOWN','DOWN','MAINTENANCE','RETIRED')
		GROUP BY UPPER(TRIM(canonical_class))`, tenant)
	if err == nil {
		for rows.Next() {
			var cls string
			var cnt int
			if rows.Scan(&cls, &cnt) == nil && cls != "" {
				owned[cls] = cnt
			}
		}
		rows.Close()
	} else {
		_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_ob_roster`)
	}
	_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_ob_roster`)
	return owned
}

func scanOperationBulletinRow(row interface {
	Scan(dest ...any) error
}) (operationBulletinRecord, error) {
	var rec operationBulletinRecord
	var opsRaw, sumRaw []byte
	var revAt, appAt sql.NullTime
	var createdAt, updatedAt time.Time
	err := row.Scan(
		&rec.ID, &rec.StyleCode, &rec.PONumber, &rec.VersionNo, &rec.Status,
		&rec.Buyer, &rec.RefNo, &rec.SizeRange, &rec.Description, &rec.Fabric,
		&rec.ShiftMinutes, &rec.TargetEfficiencyPct, &rec.PlannedTargetPerDay,
		&opsRaw, &sumRaw,
		&rec.PreparedBy, &rec.ReviewedBy, &revAt,
		&rec.ApprovedBy, &appAt, &rec.ApprovalNote, &rec.ApprovalDigest,
		&createdAt, &updatedAt,
	)
	if err != nil {
		return rec, err
	}
	if revAt.Valid {
		t := revAt.Time
		rec.ReviewedAt = &t
	}
	if appAt.Valid {
		t := appAt.Time
		rec.ApprovedAt = &t
	}
	rec.CreatedAt = &createdAt
	rec.UpdatedAt = &updatedAt
	_ = json.Unmarshal(opsRaw, &rec.Operations)
	if rec.Operations == nil {
		rec.Operations = []operationBulletinOp{}
	}
	_ = json.Unmarshal(sumRaw, &rec.Summary)
	return rec, nil
}

func (s *EdgeServer) handleOperationBulletinV59(w http.ResponseWriter, r *http.Request) {
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	canApprove := isCEOOrApprover(r)
	actor := resolveOperatorID(r, "dev1")

	if r.Method == http.MethodGet {
		owned := loadOwnedMachinesRoster(ctx, tx, tenant)
		idParam := strings.TrimSpace(r.URL.Query().Get("id"))
		styleParam := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("style")))
		poParam := strings.TrimSpace(r.URL.Query().Get("po"))

		if idParam != "" {
			rec, qErr := scanOperationBulletinRow(tx.QueryRowContext(ctx, `
				SELECT id::text, style_code, po_number, version_no, status,
				       buyer, ref_no, size_range, description, fabric,
				       shift_minutes, target_efficiency_pct::double precision, planned_target_per_day,
				       operations, summary,
				       prepared_by, reviewed_by, reviewed_at,
				       approved_by, approved_at, approval_note, approval_digest,
				       created_at, updated_at
				FROM operation_bulletins_v59
				WHERE tenant_id=$1 AND id=$2::uuid`, tenant, idParam))
			if errors.Is(qErr, sql.ErrNoRows) {
				http.Error(w, "Operation bulletin not found", http.StatusNotFound)
				return
			}
			if qErr != nil {
				http.Error(w, "Failed to load operation bulletin (apply migration 0021)", http.StatusServiceUnavailable)
				return
			}
			ops, sum := computeOperationBulletin(rec.Operations, rec.ShiftMinutes, rec.TargetEfficiencyPct, rec.PlannedTargetPerDay, owned)
			rec.Operations = ops
			rec.Summary = sum
			versions := listOBVersions(ctx, tx, tenant, rec.StyleCode, rec.PONumber)
			_ = tx.Commit()
			docJSON(w, http.StatusOK, map[string]any{
				"bulletin":          rec,
				"versions":          versions,
				"can_approve":       canApprove,
				"current_actor":     actor,
				"owned_machines":    owned,
				"standard_sections": standardOBSections,
				"standard_machines": standardIEMachineTypes,
				"standard_manual":   standardIEManualTypes,
			})
			return
		}

		if styleParam != "" {
			var row *sql.Row
			if poParam != "" {
				row = tx.QueryRowContext(ctx, `
					SELECT id::text, style_code, po_number, version_no, status,
					       buyer, ref_no, size_range, description, fabric,
					       shift_minutes, target_efficiency_pct::double precision, planned_target_per_day,
					       operations, summary,
					       prepared_by, reviewed_by, reviewed_at,
					       approved_by, approved_at, approval_note, approval_digest,
					       created_at, updated_at
					FROM operation_bulletins_v59
					WHERE tenant_id=$1 AND UPPER(style_code)=$2 AND (po_number=$3 OR po_number='')
					ORDER BY (CASE WHEN po_number=$3 THEN 0 ELSE 1 END) ASC, version_no DESC
					LIMIT 1`, tenant, styleParam, poParam)
			} else {
				row = tx.QueryRowContext(ctx, `
					SELECT id::text, style_code, po_number, version_no, status,
					       buyer, ref_no, size_range, description, fabric,
					       shift_minutes, target_efficiency_pct::double precision, planned_target_per_day,
					       operations, summary,
					       prepared_by, reviewed_by, reviewed_at,
					       approved_by, approved_at, approval_note, approval_digest,
					       created_at, updated_at
					FROM operation_bulletins_v59
					WHERE tenant_id=$1 AND UPPER(style_code)=$2
					ORDER BY version_no DESC, updated_at DESC
					LIMIT 1`, tenant, styleParam)
			}
			rec, qErr := scanOperationBulletinRow(row)
			if errors.Is(qErr, sql.ErrNoRows) {
				_ = tx.Commit()
				docJSON(w, http.StatusOK, map[string]any{
					"bulletin":          nil,
					"versions":          []operationBulletinVersionMeta{},
					"can_approve":       canApprove,
					"current_actor":     actor,
					"owned_machines":    owned,
					"standard_sections": standardOBSections,
					"standard_machines": standardIEMachineTypes,
					"standard_manual":   standardIEManualTypes,
				})
				return
			}
			if qErr != nil {
				http.Error(w, "Failed to load operation bulletin (apply migration 0021)", http.StatusServiceUnavailable)
				return
			}
			ops, sum := computeOperationBulletin(rec.Operations, rec.ShiftMinutes, rec.TargetEfficiencyPct, rec.PlannedTargetPerDay, owned)
			rec.Operations = ops
			rec.Summary = sum
			versions := listOBVersions(ctx, tx, tenant, rec.StyleCode, rec.PONumber)
			_ = tx.Commit()
			docJSON(w, http.StatusOK, map[string]any{
				"bulletin":          rec,
				"versions":          versions,
				"can_approve":       canApprove,
				"current_actor":     actor,
				"owned_machines":    owned,
				"standard_sections": standardOBSections,
				"standard_machines": standardIEMachineTypes,
				"standard_manual":   standardIEManualTypes,
			})
			return
		}

		// List recent bulletins across tenant
		list := listAllOBVersions(ctx, tx, tenant)
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{
			"bulletins":         list,
			"can_approve":       canApprove,
			"current_actor":     actor,
			"owned_machines":    owned,
			"standard_sections": standardOBSections,
			"standard_machines": standardIEMachineTypes,
			"standard_manual":   standardIEManualTypes,
		})
		return
	}

	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req operationBulletinSaveRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20))
	if err = dec.Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action == "" {
		action = "save_draft"
	}
	if req.ActorID != "" && !canApprove {
		// Prevent editor from spoofing actor identity
		req.ActorID = actor
	}
	if strings.TrimSpace(req.ActorID) != "" {
		actor = strings.TrimSpace(req.ActorID)
	}

	// Enforce CEO/Approver RBAC on final approval
	if action == "approve" && !canApprove {
		http.Error(w, "ERR_CEO_ONLY: Only Manager/CEO Approver accounts can finalize and approve an Operation Bulletin.", http.StatusForbidden)
		return
	}

	owned := loadOwnedMachinesRoster(ctx, tx, tenant)

	// Reopen an existing APPROVED bulletin into a new DRAFT version_no + 1
	if action == "reopen_version" {
		if strings.TrimSpace(req.ID) == "" {
			http.Error(w, "id is required to create a revised version", http.StatusBadRequest)
			return
		}
		orig, qErr := scanOperationBulletinRow(tx.QueryRowContext(ctx, `
			SELECT id::text, style_code, po_number, version_no, status,
			       buyer, ref_no, size_range, description, fabric,
			       shift_minutes, target_efficiency_pct::double precision, planned_target_per_day,
			       operations, summary,
			       prepared_by, reviewed_by, reviewed_at,
			       approved_by, approved_at, approval_note, approval_digest,
			       created_at, updated_at
			FROM operation_bulletins_v59
			WHERE tenant_id=$1 AND id=$2::uuid`, tenant, req.ID))
		if qErr != nil {
			http.Error(w, "Source bulletin not found", http.StatusNotFound)
			return
		}
		var maxVer int
		if err = tx.QueryRowContext(ctx, `
			SELECT COALESCE(MAX(version_no), 0)
			FROM operation_bulletins_v59
			WHERE tenant_id=$1 AND style_code=$2 AND po_number=$3`,
			tenant, orig.StyleCode, orig.PONumber).Scan(&maxVer); err != nil {
			http.Error(w, "Failed to read version sequence", http.StatusServiceUnavailable)
			return
		}
		ops, sum := computeOperationBulletin(orig.Operations, orig.ShiftMinutes, orig.TargetEfficiencyPct, orig.PlannedTargetPerDay, owned)
		opsJSON, _ := json.Marshal(ops)
		sumJSON, _ := json.Marshal(sum)
		var newID string
		if err = tx.QueryRowContext(ctx, `
			INSERT INTO operation_bulletins_v59 (
				tenant_id, style_code, po_number, version_no, status,
				buyer, ref_no, size_range, description, fabric,
				shift_minutes, target_efficiency_pct, planned_target_per_day,
				operations, summary, prepared_by
			) VALUES ($1,$2,$3,$4,'DRAFT',$5,$6,$7,$8,$9,$10,$11,$12,$13::jsonb,$14::jsonb,$15)
			RETURNING id::text`,
			tenant, orig.StyleCode, orig.PONumber, maxVer+1,
			orig.Buyer, orig.RefNo, orig.SizeRange, orig.Description, orig.Fabric,
			orig.ShiftMinutes, orig.TargetEfficiencyPct, orig.PlannedTargetPerDay,
			string(opsJSON), string(sumJSON), actor).Scan(&newID); err != nil {
			http.Error(w, "Failed to create revised bulletin version", http.StatusServiceUnavailable)
			return
		}
		created, _ := scanOperationBulletinRow(tx.QueryRowContext(ctx, `
			SELECT id::text, style_code, po_number, version_no, status,
			       buyer, ref_no, size_range, description, fabric,
			       shift_minutes, target_efficiency_pct::double precision, planned_target_per_day,
			       operations, summary,
			       prepared_by, reviewed_by, reviewed_at,
			       approved_by, approved_at, approval_note, approval_digest,
			       created_at, updated_at
			FROM operation_bulletins_v59 WHERE tenant_id=$1 AND id=$2::uuid`, tenant, newID))
		versions := listOBVersions(ctx, tx, tenant, created.StyleCode, created.PONumber)
		if err = tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusServiceUnavailable)
			return
		}
		docJSON(w, http.StatusCreated, map[string]any{
			"bulletin":    created,
			"versions":    versions,
			"can_approve": canApprove,
		})
		return
	}

	styleCode := strings.ToUpper(strings.TrimSpace(req.StyleCode))
	poNumber := strings.TrimSpace(req.PONumber)
	if styleCode == "" {
		http.Error(w, "style_code is required", http.StatusBadRequest)
		return
	}
	if len(req.Operations) == 0 {
		http.Error(w, "At least one operation is required in the bulletin", http.StatusBadRequest)
		return
	}
	if req.ShiftMinutes <= 0 {
		req.ShiftMinutes = 480
	}
	if req.ShiftMinutes > 1440 {
		http.Error(w, "shift_minutes must be between 1 and 1440", http.StatusBadRequest)
		return
	}
	if req.TargetEfficiencyPct <= 0 {
		req.TargetEfficiencyPct = 100
	}
	if req.TargetEfficiencyPct > 200 {
		http.Error(w, "target_efficiency_pct must be between 1 and 200", http.StatusBadRequest)
		return
	}
	if req.PlannedTargetPerDay < 0 {
		req.PlannedTargetPerDay = 0
	}

	ops, summary := computeOperationBulletin(req.Operations, req.ShiftMinutes, req.TargetEfficiencyPct, req.PlannedTargetPerDay, owned)
	opsJSON, _ := json.Marshal(ops)
	sumJSON, _ := json.Marshal(summary)

	// Locate existing editable record if updating in place
	var targetID string
	var targetStatus string
	var targetVer int
	if strings.TrimSpace(req.ID) != "" && !req.NewVersion {
		qErr := tx.QueryRowContext(ctx, `
			SELECT id::text, status, version_no
			FROM operation_bulletins_v59
			WHERE tenant_id=$1 AND id=$2::uuid`, tenant, req.ID).Scan(&targetID, &targetStatus, &targetVer)
		if qErr != nil && !errors.Is(qErr, sql.ErrNoRows) {
			http.Error(w, "Failed to verify existing bulletin", http.StatusServiceUnavailable)
			return
		}
		if targetStatus == "APPROVED" && action != "approve" {
			// Immutable approved version: automatically fork a new version instead of mutating approved snapshot
			targetID = ""
		}
		if targetStatus == "APPROVED" && action == "approve" {
			http.Error(w, "This bulletin version is already APPROVED and immutable. Create a new revision to modify.", http.StatusConflict)
			return
		}
	}

	if targetID == "" && !req.NewVersion {
		// Reuse latest non-approved version for same (style_code, po_number) if one exists
		qErr := tx.QueryRowContext(ctx, `
			SELECT id::text, status, version_no
			FROM operation_bulletins_v59
			WHERE tenant_id=$1 AND style_code=$2 AND po_number=$3 AND status <> 'APPROVED'
			ORDER BY version_no DESC LIMIT 1`, tenant, styleCode, poNumber).Scan(&targetID, &targetStatus, &targetVer)
		if qErr != nil && !errors.Is(qErr, sql.ErrNoRows) {
			http.Error(w, "Failed to check existing draft bulletin", http.StatusServiceUnavailable)
			return
		}
	}

	nextStatus := "DRAFT"
	switch action {
	case "manager_review":
		nextStatus = "MANAGER_REVIEWED"
	case "approve":
		nextStatus = "APPROVED"
	}

	if targetID == "" {
		var maxVer int
		if err = tx.QueryRowContext(ctx, `
			SELECT COALESCE(MAX(version_no), 0)
			FROM operation_bulletins_v59
			WHERE tenant_id=$1 AND style_code=$2 AND po_number=$3`, tenant, styleCode, poNumber).Scan(&maxVer); err != nil {
			http.Error(w, "Failed to compute bulletin version", http.StatusServiceUnavailable)
			return
		}
		targetVer = maxVer + 1
		if err = tx.QueryRowContext(ctx, `
			INSERT INTO operation_bulletins_v59 (
				tenant_id, style_code, po_number, version_no, status,
				buyer, ref_no, size_range, description, fabric,
				shift_minutes, target_efficiency_pct, planned_target_per_day,
				operations, summary, prepared_by, updated_at
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14::jsonb,$15::jsonb,$16,clock_timestamp())
			RETURNING id::text`,
			tenant, styleCode, poNumber, targetVer, nextStatus,
			strings.TrimSpace(req.Buyer), strings.TrimSpace(req.RefNo), strings.TrimSpace(req.SizeRange),
			strings.TrimSpace(req.Description), strings.TrimSpace(req.Fabric),
			req.ShiftMinutes, req.TargetEfficiencyPct, req.PlannedTargetPerDay,
			string(opsJSON), string(sumJSON), actor).Scan(&targetID); err != nil {
			http.Error(w, "Failed to save operation bulletin", http.StatusServiceUnavailable)
			return
		}
	} else {
		if _, err = tx.ExecContext(ctx, `
			UPDATE operation_bulletins_v59
			SET status=$3,
			    buyer=$4, ref_no=$5, size_range=$6, description=$7, fabric=$8,
			    shift_minutes=$9, target_efficiency_pct=$10, planned_target_per_day=$11,
			    operations=$12::jsonb, summary=$13::jsonb,
			    updated_at=clock_timestamp()
			WHERE tenant_id=$1 AND id=$2::uuid`,
			tenant, targetID, nextStatus,
			strings.TrimSpace(req.Buyer), strings.TrimSpace(req.RefNo), strings.TrimSpace(req.SizeRange),
			strings.TrimSpace(req.Description), strings.TrimSpace(req.Fabric),
			req.ShiftMinutes, req.TargetEfficiencyPct, req.PlannedTargetPerDay,
			string(opsJSON), string(sumJSON)); err != nil {
			http.Error(w, "Failed to update operation bulletin", http.StatusServiceUnavailable)
			return
		}
	}

	if action == "manager_review" {
		if _, err = tx.ExecContext(ctx, `
			UPDATE operation_bulletins_v59
			SET reviewed_by=$3, reviewed_at=clock_timestamp(), approval_note=CASE WHEN $4<>'' THEN $4 ELSE approval_note END
			WHERE tenant_id=$1 AND id=$2::uuid`,
			tenant, targetID, actor, strings.TrimSpace(req.ApprovalNote)); err != nil {
			http.Error(w, "Failed to record manager review", http.StatusServiceUnavailable)
			return
		}
	}

	if action == "approve" {
		digestRec := operationBulletinRecord{
			StyleCode:           styleCode,
			PONumber:            poNumber,
			VersionNo:           targetVer,
			Buyer:               strings.TrimSpace(req.Buyer),
			RefNo:               strings.TrimSpace(req.RefNo),
			SizeRange:           strings.TrimSpace(req.SizeRange),
			Description:         strings.TrimSpace(req.Description),
			Fabric:              strings.TrimSpace(req.Fabric),
			ShiftMinutes:        req.ShiftMinutes,
			TargetEfficiencyPct: req.TargetEfficiencyPct,
			PlannedTargetPerDay: req.PlannedTargetPerDay,
			Operations:          ops,
			Summary:             summary,
		}
		digest := computeBulletinApprovalDigest(digestRec)
		if _, err = tx.ExecContext(ctx, `
			UPDATE operation_bulletins_v59
			SET status='APPROVED',
			    approved_by=$3, approved_at=clock_timestamp(),
			    approval_note=$4, approval_digest=$5,
			    updated_at=clock_timestamp()
			WHERE tenant_id=$1 AND id=$2::uuid`,
			tenant, targetID, actor, strings.TrimSpace(req.ApprovalNote), digest); err != nil {
			http.Error(w, "Failed to approve operation bulletin", http.StatusServiceUnavailable)
			return
		}
	}

	saved, qErr := scanOperationBulletinRow(tx.QueryRowContext(ctx, `
		SELECT id::text, style_code, po_number, version_no, status,
		       buyer, ref_no, size_range, description, fabric,
		       shift_minutes, target_efficiency_pct::double precision, planned_target_per_day,
		       operations, summary,
		       prepared_by, reviewed_by, reviewed_at,
		       approved_by, approved_at, approval_note, approval_digest,
		       created_at, updated_at
		FROM operation_bulletins_v59 WHERE tenant_id=$1 AND id=$2::uuid`, tenant, targetID))
	if qErr != nil {
		http.Error(w, "Failed to reload saved bulletin", http.StatusServiceUnavailable)
		return
	}
	versions := listOBVersions(ctx, tx, tenant, saved.StyleCode, saved.PONumber)
	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusOK, map[string]any{
		"bulletin":       saved,
		"versions":       versions,
		"can_approve":    canApprove,
		"current_actor":  actor,
		"owned_machines": owned,
	})
}

func listOBVersions(ctx context.Context, tx *sql.Tx, tenant, styleCode, poNumber string) []operationBulletinVersionMeta {
	out := []operationBulletinVersionMeta{}
	rows, err := tx.QueryContext(ctx, `
		SELECT id::text, style_code, po_number, version_no, status, buyer, ref_no,
		       COALESCE((summary->>'total_sam')::double precision, 0),
		       COALESCE((summary->>'total_manpower')::int, 0),
		       COALESCE((summary->>'peak_target')::int, 0),
		       COALESCE(jsonb_array_length(operations), 0),
		       prepared_by, reviewed_by, approved_by, approved_at, updated_at
		FROM operation_bulletins_v59
		WHERE tenant_id=$1 AND UPPER(style_code)=UPPER($2) AND ($3='' OR po_number=$3 OR po_number='')
		ORDER BY version_no DESC, updated_at DESC LIMIT 20`, tenant, styleCode, poNumber)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var m operationBulletinVersionMeta
		var appAt sql.NullTime
		if rows.Scan(&m.ID, &m.StyleCode, &m.PONumber, &m.VersionNo, &m.Status, &m.Buyer, &m.RefNo,
			&m.TotalSAM, &m.TotalManpower, &m.PeakTarget, &m.OpCount,
			&m.PreparedBy, &m.ReviewedBy, &m.ApprovedBy, &appAt, &m.UpdatedAt) == nil {
			if appAt.Valid {
				t := appAt.Time
				m.ApprovedAt = &t
			}
			out = append(out, m)
		}
	}
	return out
}

func listAllOBVersions(ctx context.Context, tx *sql.Tx, tenant string) []operationBulletinVersionMeta {
	out := []operationBulletinVersionMeta{}
	rows, err := tx.QueryContext(ctx, `
		SELECT id::text, style_code, po_number, version_no, status, buyer, ref_no,
		       COALESCE((summary->>'total_sam')::double precision, 0),
		       COALESCE((summary->>'total_manpower')::int, 0),
		       COALESCE((summary->>'peak_target')::int, 0),
		       COALESCE(jsonb_array_length(operations), 0),
		       prepared_by, reviewed_by, approved_by, approved_at, updated_at
		FROM operation_bulletins_v59
		WHERE tenant_id=$1
		ORDER BY updated_at DESC LIMIT 60`, tenant)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var m operationBulletinVersionMeta
		var appAt sql.NullTime
		if rows.Scan(&m.ID, &m.StyleCode, &m.PONumber, &m.VersionNo, &m.Status, &m.Buyer, &m.RefNo,
			&m.TotalSAM, &m.TotalManpower, &m.PeakTarget, &m.OpCount,
			&m.PreparedBy, &m.ReviewedBy, &m.ApprovedBy, &appAt, &m.UpdatedAt) == nil {
			if appAt.Valid {
				t := appAt.Time
				m.ApprovedAt = &t
			}
			out = append(out, m)
		}
	}
	return out
}
