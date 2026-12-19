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
	"log"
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

// Standard bulletin garment sections in canonical 5-stage production flow order.
// Supports any garment family (trousers, denim, shirts, knits, outerwear, dresses).
var standardOBSections = []string{
	"Prep & Fusing",
	"Back Section",
	"Front Section",
	"Collar & Cuff",
	"Sleeve Section",
	"Pocket Section",
	"Waist Band Section",
	"Assembly",
	"Quality & Pressing",
	"Finishing & Packing",
}

// sectionStageRank maps any section name (standard or custom) to the universal 5-stage
// garment flow order so sub-assemblies never print after Main Assembly or Finishing.
// 10 = Prep/Cutting/Fusing, 20-29 = Sub-Assemblies, 30 = Main Assembly, 40 = QC/Pressing, 50 = Finishing/Packing.
func sectionStageRank(section string) int {
	low := strings.ToLower(strings.TrimSpace(section))
	switch {
	case strings.Contains(low, "prep") || strings.Contains(low, "fus") || strings.Contains(low, "cut") || strings.Contains(low, "interlin"):
		return 10
	case strings.Contains(low, "back"):
		return 21
	case strings.Contains(low, "front"):
		return 22
	case strings.Contains(low, "collar") || strings.Contains(low, "cuff") || strings.Contains(low, "neck") || strings.Contains(low, "placket"):
		return 23
	case strings.Contains(low, "sleeve"):
		return 24
	case strings.Contains(low, "pocket"):
		return 25
	case strings.Contains(low, "hood") || strings.Contains(low, "lining"):
		return 26
	case strings.Contains(low, "waist") || strings.Contains(low, "belt"):
		return 27
	case strings.Contains(low, "sub"):
		return 28
	case strings.Contains(low, "assem") || strings.Contains(low, "join") || strings.Contains(low, "body"):
		return 30
	case strings.Contains(low, "qual") || strings.Contains(low, "press") || strings.Contains(low, "iron") || strings.Contains(low, "wash"):
		return 40
	case strings.Contains(low, "finish") || strings.Contains(low, "pack") || strings.Contains(low, "tag") || strings.Contains(low, "trim"):
		return 50
	default:
		return 29
	}
}

func sanitizeFabricLabel(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	// Eliminate duplicated units such as "189 GSM GSM" or "10 OZ OZ"
	fields := strings.Fields(s)
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if len(out) > 0 && strings.EqualFold(out[len(out)-1], f) && (strings.EqualFold(f, "GSM") || strings.EqualFold(f, "OZ") || strings.EqualFold(f, "G/M2")) {
			continue
		}
		out = append(out, f)
	}
	return strings.Join(out, " ")
}

type operationBulletinOp struct {
	Section               string   `json:"section"`
	SlNo                  int      `json:"sl_no"`
	OperatorID            string   `json:"operator_id,omitempty"`
	WorkstationID         string   `json:"workstation_id,omitempty"`
	MachineID             string   `json:"machine_id,omitempty"`
	OperationID           string   `json:"operation_id"`
	Description           string   `json:"description"`
	Frequency             int      `json:"frequency,omitempty"`
	OperatorEffPct        float64  `json:"operator_eff_pct"`
	MachineEffPct         float64  `json:"machine_eff_pct"`
	ReaderID              string   `json:"reader_id,omitempty"`
	MachineType           string   `json:"machine_type"`
	CanonicalMachineClass string   `json:"canonical_machine_class,omitempty"`
	SkillGrade            string   `json:"skill_grade,omitempty"`
	SAM                   float64  `json:"sam"`
	DesiredSAM            float64  `json:"desired_sam,omitempty"`
	BestSAMAchieved       float64  `json:"best_sam_achieved,omitempty"`
	AverageSAM            float64  `json:"average_sam,omitempty"`
	PlanningSAM           float64  `json:"planning_sam,omitempty"`
	OperationOrder        int      `json:"operation_order,omitempty"`
	TheoreticalOps        float64  `json:"theoretical_ops,omitempty"`
	AssignedCapHr         float64  `json:"assigned_cap_hr,omitempty"`
	TargetHr              float64  `json:"target_hr,omitempty"`
	BalancePct            float64  `json:"balance_pct,omitempty"`
	BalanceColor          string   `json:"balance_color,omitempty"`
	GapReason             string   `json:"gap_reason,omitempty"`
	NoOfOperators         float64  `json:"no_of_operators"`
	OperatorAlloc         float64  `json:"operator_alloc,omitempty"`
	NoOfWS                float64  `json:"no_of_ws"`
	IsSharedDecoupled     bool     `json:"is_shared_decoupled,omitempty"`
	AvailWindow           string   `json:"avail_window,omitempty"`
	OccupiedHours         float64  `json:"occupied_hours,omitempty"`
	OccupiedDays          float64  `json:"occupied_days,omitempty"`
	ManualDurationHrs     *float64 `json:"manual_duration_hrs,omitempty"`
	TargetPerHr           int      `json:"target_per_hr"`
	TargetPerDay          int      `json:"target_per_day"`
	TargetPerHrOverride   *int     `json:"target_per_hr_override,omitempty"`
	TargetPerDayOverride  *int     `json:"target_per_day_override,omitempty"`
	CycleTimePerWS        float64  `json:"cycle_time_per_ws"`
	IsBottleneck          bool     `json:"is_bottleneck,omitempty"`
	TrackBundleAlone      bool     `json:"track_bundle_alone,omitempty"`
	TrackBundleWithBundle bool     `json:"track_bundle_with_bundle,omitempty"`
	TrackBundleToSingle   bool     `json:"track_bundle_to_single,omitempty"`
	TrackSinglePc         bool     `json:"track_single_pc,omitempty"`
	TrackValidate         bool     `json:"track_validate,omitempty"`
	ValidatorInstruction  string   `json:"validator_instruction,omitempty"`
	QCScopeOps            string   `json:"qc_scope_ops,omitempty"`
	QCHowToCheck          string   `json:"qc_how_to_check,omitempty"`
	QCEscalateTo          string   `json:"qc_escalate_to,omitempty"`
	QCDHULimit            float64  `json:"qc_dhu_limit,omitempty"`
	Notes                 string   `json:"notes,omitempty"`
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

type obDeliveryFeasibility struct {
	OrderQty                int     `json:"order_qty,omitempty"`
	AvailableDays           int     `json:"available_days,omitempty"`
	LineCount               int     `json:"line_count,omitempty"`
	AchievableTargetPerLine int     `json:"achievable_target_per_line,omitempty"`
	CombinedDailyTarget     int     `json:"combined_daily_target,omitempty"`
	EstimatedSewingDays     float64 `json:"estimated_sewing_days,omitempty"`
	RecommendedLines        int     `json:"recommended_lines,omitempty"`
	ScheduleStatus          string  `json:"schedule_status,omitempty"` // ON_TRACK | TIGHT | LATE_RISK
	CMCostPerPiece          float64 `json:"cm_cost_per_piece,omitempty"`
	CMShareOfFOBPct         float64 `json:"cm_share_of_fob_pct,omitempty"`
}

type operationBulletinSummary struct {
	TotalSAM              float64                 `json:"total_sam"`
	MachineSAM            float64                 `json:"machine_sam"`
	ManualSAM             float64                 `json:"manual_sam"`
	BasicPitchTime        float64                 `json:"basic_pitch_time"`
	EffectivePitchTime    float64                 `json:"effective_pitch_time"`
	PeakTarget            int                     `json:"peak_target"`
	AchievableTarget      int                     `json:"achievable_target"`
	TargetLossPct         float64                 `json:"target_loss_pct"`
	PeakPcsPerMc          int                     `json:"peak_pcs_per_mc"`
	AchievablePcsPerMc    int                     `json:"achievable_pcs_per_mc"`
	NoOfOperators         int                     `json:"no_of_operators"`
	NoOfHelpers           int                     `json:"no_of_helpers"`
	NoOfPressMen          int                     `json:"no_of_press_men"`
	NoOfCheckers          int                     `json:"no_of_checkers"`
	TotalManpower         int                     `json:"total_manpower"`
	UniqueWorkstations    int                     `json:"unique_workstations"`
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
	MachineShortageCount  int                     `json:"machine_shortage_count"`
	MachineShortages      []string                `json:"machine_shortages,omitempty"`
	GovernanceWarnings    []string                `json:"governance_warnings,omitempty"`
	DeliveryPlan          *obDeliveryFeasibility  `json:"delivery_plan,omitempty"`
	MachinerySummary      []obMachinerySummaryRow `json:"machinery_summary"`
	ManualSummary         []obManualSummaryRow    `json:"manual_summary"`
	SectionSummary        []obSectionSummaryRow   `json:"section_summary"`
}

type operationBulletinRecord struct {
	ID                     string                   `json:"id,omitempty"`
	BulletinCode           string                   `json:"bulletin_code,omitempty"`
	FactoryID              string                   `json:"factory_id,omitempty"`
	LineID                 string                   `json:"line_id,omitempty"`
	ProductTypeID          string                   `json:"product_type_id,omitempty"`
	StyleCode              string                   `json:"style_code"`
	PONumber               string                   `json:"po_number"`
	VersionNo              int                      `json:"version_no"`
	Status                 string                   `json:"status"`
	Buyer                  string                   `json:"buyer"`
	RefNo                  string                   `json:"ref_no"`
	SizeRange              string                   `json:"size_range"`
	Description            string                   `json:"description"`
	Fabric                 string                   `json:"fabric"`
	ShiftMinutes           int                      `json:"shift_minutes"`
	TargetEfficiencyPct    float64                  `json:"target_efficiency_pct"`
	PlannedTargetPerDay    int                      `json:"planned_target_per_day"`
	OrderQty               int                      `json:"order_qty,omitempty"`
	CuttingAllowancePct    float64                  `json:"cutting_allowance_pct,omitempty"`
	PlannedCutQty          int                      `json:"planned_cut_qty,omitempty"`
	TargetPerHour          float64                  `json:"target_per_hour,omitempty"`
	StartupHours           float64                  `json:"startup_hours,omitempty"`
	WorkingHoursPerDay     float64                  `json:"working_hours_per_day,omitempty"`
	TotalPlannedHours      int                      `json:"total_planned_hours,omitempty"`
	DeliveryDate           string                   `json:"delivery_date,omitempty"`
	WorkingCalendar        json.RawMessage          `json:"working_calendar,omitempty"`
	LinePlans              json.RawMessage          `json:"line_plans,omitempty"`
	RejectionComment       string                   `json:"rejection_comment,omitempty"`
	ParentApprovedID       string                   `json:"parent_approved_id,omitempty"`
	ProposedBy             string                   `json:"proposed_by,omitempty"`
	ProposedAt             *time.Time               `json:"proposed_at,omitempty"`
	ReleasedAt             *time.Time               `json:"released_at,omitempty"`
	CancelReason           string                   `json:"cancel_reason,omitempty"`
	CancelledBy            string                   `json:"cancelled_by,omitempty"`
	CancelledAt            *time.Time               `json:"cancelled_at,omitempty"`
	ValidFrom              *time.Time               `json:"valid_from,omitempty"`
	ValidTo                *time.Time               `json:"valid_to,omitempty"`
	AllowedDurationMinutes int                      `json:"allowed_duration_minutes,omitempty"`
	Operations             []operationBulletinOp    `json:"operations"`
	Summary                operationBulletinSummary `json:"summary"`
	PreparedBy             string                   `json:"prepared_by,omitempty"`
	ReviewedBy             string                   `json:"reviewed_by,omitempty"`
	ReviewedAt             *time.Time               `json:"reviewed_at,omitempty"`
	ApprovedBy             string                   `json:"approved_by,omitempty"`
	ApprovedAt             *time.Time               `json:"approved_at,omitempty"`
	ApprovalNote           string                   `json:"approval_note,omitempty"`
	ApprovalDigest         string                   `json:"approval_digest,omitempty"`
	CreatedAt              *time.Time               `json:"created_at,omitempty"`
	UpdatedAt              *time.Time               `json:"updated_at,omitempty"`
}

type operationBulletinVersionMeta struct {
	ID               string     `json:"id"`
	BulletinCode     string     `json:"bulletin_code,omitempty"`
	FactoryID        string     `json:"factory_id,omitempty"`
	LineID           string     `json:"line_id,omitempty"`
	ProductTypeID    string     `json:"product_type_id,omitempty"`
	StyleCode        string     `json:"style_code"`
	PONumber         string     `json:"po_number"`
	VersionNo        int        `json:"version_no"`
	Status           string     `json:"status"`
	Buyer            string     `json:"buyer"`
	RefNo            string     `json:"ref_no"`
	TotalSAM         float64    `json:"total_sam"`
	TotalManpower    int        `json:"total_manpower"`
	PeakTarget       int        `json:"peak_target"`
	OpCount          int        `json:"op_count"`
	ValidFromDisplay string     `json:"valid_from_display,omitempty"`
	ValidToDisplay   string     `json:"valid_to_display,omitempty"`
	PreparedBy       string     `json:"prepared_by,omitempty"`
	ReviewedBy       string     `json:"reviewed_by,omitempty"`
	ApprovedBy       string     `json:"approved_by,omitempty"`
	ApprovedAt       *time.Time `json:"approved_at,omitempty"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

type operationBulletinSaveRequest struct {
	ID                  string                   `json:"id,omitempty"`
	Action              string                   `json:"action,omitempty"` // save_draft | submit | manager_review | reject | approve | propose_change | withdraw | complete | approve_cancel | reopen_version
	NewVersion          bool                     `json:"new_version,omitempty"`
	BulletinCode        string                   `json:"bulletin_code,omitempty"`
	FactoryID           string                   `json:"factory_id,omitempty"`
	LineID              string                   `json:"line_id,omitempty"`
	ProductTypeID       string                   `json:"product_type_id,omitempty"`
	StyleCode           string                   `json:"style_code"`
	PONumber            string                   `json:"po_number"`
	Buyer               string                   `json:"buyer"`
	RefNo               string                   `json:"ref_no"`
	SizeRange           string                   `json:"size_range"`
	Description         string                   `json:"description"`
	Fabric              string                   `json:"fabric"`
	ShiftMinutes        int                      `json:"shift_minutes"`
	TargetEfficiencyPct float64                  `json:"target_efficiency_pct"`
	PlannedTargetPerDay int                      `json:"planned_target_per_day"`
	OrderQty            int                      `json:"order_qty,omitempty"`
	CuttingAllowancePct float64                  `json:"cutting_allowance_pct,omitempty"`
	PlannedCutQty       int                      `json:"planned_cut_qty,omitempty"`
	TargetPerHour       float64                  `json:"target_per_hour,omitempty"`
	StartupHours        float64                  `json:"startup_hours,omitempty"`
	WorkingHoursPerDay  float64                  `json:"working_hours_per_day,omitempty"`
	TotalPlannedHours   int                      `json:"total_planned_hours,omitempty"`
	DeliveryDate        string                   `json:"delivery_date,omitempty"`
	ValidFrom           string                   `json:"valid_from,omitempty"`
	ValidTo             string                   `json:"valid_to,omitempty"`
	Operations          []operationBulletinOp    `json:"operations"`
	MaterialLines       []obMaterialLockInputV62 `json:"material_lines,omitempty"`
	WindowFrom          string                   `json:"window_from,omitempty"`
	WindowTo            string                   `json:"window_to,omitempty"`
	ApprovalNote        string                   `json:"approval_note,omitempty"`
	ActorID             string                   `json:"actor_id,omitempty"`
	ReviewComment       string                   `json:"review_comment,omitempty"`
	CalendarPlan        json.RawMessage          `json:"calendar_plan,omitempty"`
	WorkingCalendar     json.RawMessage          `json:"working_calendar,omitempty"`
	LinePlans           json.RawMessage          `json:"line_plans,omitempty"`
	ParentApprovedID    string                   `json:"parent_approved_id,omitempty"`
	CancelReason        string                   `json:"cancel_reason,omitempty"`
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
	case "2T F/L", "2T FL", "FLATLOCK 2 THREAD":
		return "2T F/L"
	case "3T F/L", "3T FL", "FLATLOCK 3 THREAD":
		return "3T F/L"
	case "4T F/L", "4T FL", "FLATLOCK INTERLOCK", "FLATLOCK 4 THREAD", "FLATLOCK":
		return "4T F/L"
	case "5T F/L", "5T FL", "FLATLOCK 5 THREAD":
		return "5T F/L"
	case "KANSAI", "KANSAI MULTI NEEDLE", "MULTI NEEDLE", "WAISTBAND KANSAI":
		return "KANSAI"
	case "BARTACK", "BAR TACK":
		return "BARTACK"
	case "BUTTON HOLE", "BUTTONHOLE", "BUTTONHOLE STRAIGHT", "STRAIGHT BUTTONHOLE":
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
	case "SNAP", "SNAP ATTACHER", "HOOK & BAR", "HOOK AND BAR":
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

// Exact 1:1 canonical machine class mapping — eliminates roster double-counting
// across distinct machine classes (e.g., SNLS vs SNCS vs SNEC vs APW).
func canonicalMachineClassForIECode(ieCode string) string {
	switch normalizeIEMachineType(ieCode) {
	case "SNLS":
		return "SINGLE_NEEDLE_LOCKSTITCH"
	case "SNCS":
		return "SINGLE_NEEDLE_CHAINSTITCH"
	case "SNEC":
		return "SINGLE_NEEDLE_EDGE_CUTTER"
	case "APW":
		return "AUTO_POCKET_WELT"
	case "DNLS":
		return "DOUBLE_NEEDLE_LOCKSTITCH"
	case "DNCS":
		return "DOUBLE_NEEDLE_CHAINSTITCH"
	case "KANSAI":
		return "KANSAI_MULTI_NEEDLE"
	case "3T O/L":
		return "OVERLOCK_3_THREAD"
	case "4T O/L":
		return "OVERLOCK_4_THREAD"
	case "5T O/L":
		return "OVERLOCK_5_THREAD"
	case "2T F/L":
		return "FLATLOCK_2_THREAD"
	case "3T F/L":
		return "FLATLOCK_3_THREAD"
	case "4T F/L":
		return "FLATLOCK_4_THREAD"
	case "5T F/L":
		return "FLATLOCK_5_THREAD"
	case "BLIND STITCH":
		return "BLIND_STITCH"
	case "BARTACK":
		return "BARTACK"
	case "SPOT TACK":
		return "SPOT_TACK"
	case "BUTTON HOLE":
		return "BUTTONHOLE_STRAIGHT"
	case "KEY HOLE":
		return "BUTTONHOLE_INDEXER"
	case "BUTTON STITCH":
		return "BUTTON_SEWER"
	case "SNAP":
		return "SNAP_ATTACHER"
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
	case strings.Contains(low, "prep") || strings.Contains(low, "fus"):
		return "Prep & Fusing"
	case strings.Contains(low, "back"):
		return "Back Section"
	case strings.Contains(low, "front"):
		return "Front Section"
	case strings.Contains(low, "collar") || strings.Contains(low, "cuff"):
		return "Collar & Cuff"
	case strings.Contains(low, "sleeve"):
		return "Sleeve Section"
	case strings.Contains(low, "waist"):
		return "Waist Band Section"
	case strings.Contains(low, "assem"):
		return "Assembly"
	case strings.Contains(low, "qual") || strings.Contains(low, "press"):
		return "Quality & Pressing"
	case strings.Contains(low, "finish") || strings.Contains(low, "pack"):
		return "Finishing & Packing"
	default:
		return t
	}
}

func roundTo2(v float64) float64 { return math.Round(v*100) / 100 }
func roundTo1(v float64) float64 { return math.Round(v*10) / 10 }

// lookupOwnedMachineCount performs exact 1:1 canonical matching with a narrow legacy fallback
// ONLY for 4T F/L -> FLATLOCK_INTERLOCK so no factory machine is ever double-counted across rows.
func lookupOwnedMachineCount(mt string, ownedByCanonical map[string]int) int {
	if len(ownedByCanonical) == 0 {
		return 0
	}
	canon := canonicalMachineClassForIECode(mt)
	if c, ok := ownedByCanonical[mt]; ok {
		return c
	}
	if c, ok := ownedByCanonical[canon]; ok {
		return c
	}
	if mt == "4T F/L" {
		if c, ok := ownedByCanonical["FLATLOCK_INTERLOCK"]; ok {
			return c
		}
	}
	return 0
}

// computeDeliveryFeasibility simulates a generic apparel learning-curve ramp
// (Day 1: 40%, Day 2: 55%, Day 3: 68%, Day 4: 80%, Day 5: 90%, Day 6+: 100%)
// to compute realistic sewing days, recommended lines, and optional CM/FOB share.
func computeDeliveryFeasibility(
	orderQty int,
	availableDays int,
	lineCount int,
	achievableTargetPerLine int,
	totalSAM float64,
	targetEffPct float64,
	minuteCost float64,
	fobPrice float64,
) *obDeliveryFeasibility {
	if orderQty <= 0 && minuteCost <= 0 {
		return nil
	}
	if lineCount <= 0 {
		lineCount = 1
	}
	if targetEffPct <= 0 {
		targetEffPct = 100
	}
	ramp := []float64{0.40, 0.55, 0.68, 0.80, 0.90}
	simDays := func(lines int) float64 {
		if orderQty <= 0 || achievableTargetPerLine <= 0 || lines <= 0 {
			return 0
		}
		dailyFull := float64(achievableTargetPerLine * lines)
		rem := float64(orderQty)
		days := 0.0
		for _, f := range ramp {
			out := dailyFull * f
			if rem <= out {
				return roundTo1(days + rem/out)
			}
			rem -= out
			days += 1.0
		}
		return roundTo1(days + rem/dailyFull)
	}

	estDays := simDays(lineCount)
	recLines := lineCount
	status := ""
	if orderQty > 0 && availableDays > 0 && achievableTargetPerLine > 0 {
		recLines = 1
		for l := 1; l <= 20; l++ {
			if simDays(l) <= float64(availableDays) {
				recLines = l
				break
			}
			recLines = l
		}
		switch {
		case estDays <= float64(availableDays)*0.90:
			status = "ON_TRACK"
		case estDays <= float64(availableDays):
			status = "TIGHT"
		default:
			status = "LATE_RISK"
		}
	}

	var cmCost, cmShare float64
	if minuteCost > 0 && totalSAM > 0 {
		cmCost = roundTo2((totalSAM / (targetEffPct / 100.0)) * minuteCost)
		if fobPrice > 0 {
			cmShare = roundTo1((cmCost / fobPrice) * 100.0)
		}
	}
	return &obDeliveryFeasibility{
		OrderQty:                orderQty,
		AvailableDays:           availableDays,
		LineCount:               lineCount,
		AchievableTargetPerLine: achievableTargetPerLine,
		CombinedDailyTarget:     achievableTargetPerLine * lineCount,
		EstimatedSewingDays:     estDays,
		RecommendedLines:        recLines,
		ScheduleStatus:          status,
		CMCostPerPiece:          cmCost,
		CMShareOfFOBPct:         cmShare,
	}
}

// computeOperationBulletin deterministically recalculates every per-operation IE metric,
// enforces canonical 5-stage garment flow ordering, computes true bottleneck achievable output,
// exact 1:1 machinery requirements, manual rollups, and governance advisories.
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

	// Normalize & stably sort into universal 5-stage garment flow order
	// (Prep/Fusing -> Sub-Assemblies -> Main Assembly -> Quality & Pressing -> Finishing & Packing)
	type indexedOp struct {
		op       operationBulletinOp
		origIdx  int
		rank     int
		secFirst int
	}
	firstSeenSec := map[string]int{}
	staged := make([]indexedOp, 0, len(ops))
	for idx, raw := range ops {
		op := raw
		op.Section = normalizeOBSection(op.Section)
		if _, ok := firstSeenSec[op.Section]; !ok {
			firstSeenSec[op.Section] = idx
		}
		staged = append(staged, indexedOp{
			op:       op,
			origIdx:  idx,
			rank:     sectionStageRank(op.Section),
			secFirst: firstSeenSec[op.Section],
		})
	}
	sort.SliceStable(staged, func(i, j int) bool {
		if staged[i].rank != staged[j].rank {
			return staged[i].rank < staged[j].rank
		}
		if staged[i].secFirst != staged[j].secFirst {
			return staged[i].secFirst < staged[j].secFirst
		}
		return staged[i].origIdx < staged[j].origIdx
	})

	cleaned := make([]operationBulletinOp, 0, len(staged))
	secCounts := map[string]int{}
	seenSAMOp := map[string]bool{}
	var totalSAM, machineSAM, manualSAM float64
	var machineWS, helperWS, pressWS, checkerWS, totalWS float64

	for idx, item := range staged {
		op := item.op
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
		if op.OperatorEffPct <= 0 || math.IsNaN(op.OperatorEffPct) || math.IsInf(op.OperatorEffPct, 0) {
			op.OperatorEffPct = 100.0
		}
		if op.OperatorEffPct < 10.0 {
			op.OperatorEffPct = 10.0
		}
		if op.OperatorEffPct > 200.0 {
			op.OperatorEffPct = 200.0
		}
		op.OperatorEffPct = roundTo1(op.OperatorEffPct)
		if op.MachineEffPct <= 0 || math.IsNaN(op.MachineEffPct) || math.IsInf(op.MachineEffPct, 0) {
			op.MachineEffPct = 100.0
		}
		if op.MachineEffPct < 10.0 {
			op.MachineEffPct = 10.0
		}
		if op.MachineEffPct > 200.0 {
			op.MachineEffPct = 200.0
		}
		op.MachineEffPct = roundTo1(op.MachineEffPct)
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
		if op.BestSAMAchieved > 0 {
			op.BestSAMAchieved = roundTo2(op.BestSAMAchieved)
		}
		if op.AverageSAM > 0 {
			op.AverageSAM = roundTo2(op.AverageSAM)
		}
		if op.DesiredSAM <= 0 && op.SAM > 0 {
			op.DesiredSAM = roundTo2(op.SAM)
		} else if op.DesiredSAM > 0 {
			op.DesiredSAM = roundTo2(op.DesiredSAM)
		}
		if op.PlanningSAM <= 0 {
			if op.BestSAMAchieved > 0 {
				op.PlanningSAM = op.BestSAMAchieved
			} else if op.DesiredSAM > 0 {
				op.PlanningSAM = op.DesiredSAM
			} else {
				op.PlanningSAM = roundTo2(op.SAM)
			}
		}
		op.PlanningSAM = roundTo2(op.PlanningSAM)
		op.SAM = op.PlanningSAM
		if op.NoOfWS <= 0 || math.IsNaN(op.NoOfWS) || math.IsInf(op.NoOfWS, 0) {
			op.NoOfWS = 1.0
		}
		op.NoOfWS = roundTo2(op.NoOfWS)
		if op.OperatorAlloc <= 0 || math.IsNaN(op.OperatorAlloc) || math.IsInf(op.OperatorAlloc, 0) {
			op.OperatorAlloc = op.NoOfWS
		}
		op.OperatorAlloc = roundTo2(op.OperatorAlloc)
		op.OperatorID = strings.TrimSpace(op.OperatorID)
		op.WorkstationID = strings.TrimSpace(op.WorkstationID)
		op.MachineID = strings.TrimSpace(op.MachineID)
		op.ReaderID = strings.TrimSpace(op.ReaderID)
		op.AvailWindow = strings.TrimSpace(op.AvailWindow)
		op.QCScopeOps = strings.TrimSpace(op.QCScopeOps)
		op.QCHowToCheck = strings.TrimSpace(op.QCHowToCheck)
		op.QCEscalateTo = strings.TrimSpace(op.QCEscalateTo)
		op.ValidatorInstruction = strings.TrimSpace(op.ValidatorInstruction)
		if op.TrackValidate && op.ValidatorInstruction == "" {
			if op.QCHowToCheck != "" {
				op.ValidatorInstruction = op.QCHowToCheck
			} else {
				op.ValidatorInstruction = "Validator must manually inspect and validate " + op.Description + " in the operations line."
			}
		}
		op.Notes = strings.TrimSpace(op.Notes)
		op.IsBottleneck = false

		opSAMKey := strings.ToUpper(strings.TrimSpace(op.OperationID))
		countOpSAM := !op.IsSharedDecoupled && (opSAMKey == "" || !seenSAMOp[opSAMKey])
		if countOpSAM {
			if opSAMKey != "" {
				seenSAMOp[opSAMKey] = true
			}
			totalSAM += op.SAM
		}
		totalWS += op.NoOfWS
		switch op.MachineType {
		case "HELPER":
			if countOpSAM {
				manualSAM += op.SAM
			}
			if !op.IsSharedDecoupled {
				helperWS += op.NoOfWS
			}
		case "I-TABLE":
			if countOpSAM {
				manualSAM += op.SAM
			}
			if !op.IsSharedDecoupled {
				pressWS += op.NoOfWS
			}
		case "CHECKER":
			if countOpSAM {
				manualSAM += op.SAM
			}
			if !op.IsSharedDecoupled {
				checkerWS += op.NoOfWS
			}
		default:
			if countOpSAM {
				machineSAM += op.SAM
			}
			if !op.IsSharedDecoupled {
				machineWS += op.NoOfWS
			}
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

	// Track shared clubbed workstations (same non-empty WorkstationID) for exact station cycle time
	type wsGroup struct {
		sam   float64
		ws    float64
		count int
	}
	wsGroups := map[string]*wsGroup{}
	var ungroupedWS float64
	for _, op := range cleaned {
		if op.WorkstationID != "" {
			grp, ok := wsGroups[op.WorkstationID]
			if !ok {
				grp = &wsGroup{}
				wsGroups[op.WorkstationID] = grp
			}
			grp.sam += op.SAM
			grp.ws += op.NoOfWS
			grp.count++
		} else {
			ungroupedWS += op.NoOfWS
		}
	}
	uniqueWS := int(math.Round(ungroupedWS))
	for _, grp := range wsGroups {
		w := int(math.Round(grp.ws))
		if w < 1 {
			w = 1
		}
		uniqueWS += w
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
	seenSummarySAMOp := map[string]bool{}
	opCombinedEffCap := map[string]float64{}
	opSubRowCount := map[string]int{}
	for _, o := range cleaned {
		ok := strings.ToUpper(strings.TrimSpace(o.OperationID))
		if ok == "" || o.IsSharedDecoupled {
			continue
		}
		oEff := o.OperatorEffPct / 100.0
		if oEff <= 0 {
			oEff = 1.0
		}
		mEff := 1.0
		if !isManualMachineType(o.MachineType) && o.MachineEffPct > 0 {
			mEff = o.MachineEffPct / 100.0
		}
		aCap := o.OperatorAlloc
		if aCap <= 0 {
			aCap = o.NoOfWS
		}
		opCombinedEffCap[ok] += aCap * oEff * mEff
		opSubRowCount[ok]++
	}

	for i := range cleaned {
		op := &cleaned[i]
		if op.SAM > 0 && rawPitch > 0 {
			op.NoOfOperators = roundTo1(op.SAM / rawPitch)
			totalCalcOps += op.SAM / rawPitch
		} else {
			op.NoOfOperators = 0
		}
		opEffFactor := op.OperatorEffPct / 100.0
		if opEffFactor <= 0 {
			opEffFactor = 1.0
		}
		mcEffFactor := 1.0
		if !isManualMachineType(op.MachineType) {
			mcEffFactor = op.MachineEffPct / 100.0
			if mcEffFactor <= 0 {
				mcEffFactor = 1.0
			}
		}
		effFactor := opEffFactor * mcEffFactor
		allocCap := op.OperatorAlloc
		if allocCap <= 0 {
			allocCap = op.NoOfWS
		}
		if op.SAM > 0 {
			calcHr := int(math.Round((60.0 / op.SAM) * effFactor))
			calcDay := int(math.Round((effShiftMin / op.SAM) * allocCap * effFactor))
			op.TargetPerHr = calcHr
			op.TargetPerDay = calcDay
			if allocCap > 0 {
				opCycleKey := strings.ToUpper(strings.TrimSpace(op.OperationID))
				stationCycle := (op.SAM / allocCap) / effFactor
				if !op.IsSharedDecoupled && opCycleKey != "" && opSubRowCount[opCycleKey] > 1 && opCombinedEffCap[opCycleKey] > 0 {
					stationCycle = op.SAM / opCombinedEffCap[opCycleKey]
				} else if !op.IsSharedDecoupled && op.WorkstationID != "" {
					if grp := wsGroups[op.WorkstationID]; grp != nil && grp.count > 1 && grp.ws > 0 {
						stationCycle = (grp.sam / grp.ws) / effFactor
					}
				}
				op.CycleTimePerWS = roundTo2(stationCycle)
				if !op.IsSharedDecoupled && op.MachineType != "CHECKER" && stationCycle > maxCycle {
					maxCycle = stationCycle
					bottleneckIdx = i
				}
			}
		} else {
			op.TargetPerHr = 0
			op.TargetPerDay = peakTarget
			op.CycleTimePerWS = 0
		}
		if op.TargetPerHrOverride != nil && *op.TargetPerHrOverride >= 0 {
			op.TargetPerHr = *op.TargetPerHrOverride
		}
		if op.TargetPerDayOverride != nil && *op.TargetPerDayOverride >= 0 {
			op.TargetPerDay = *op.TargetPerDayOverride
		}

		opSumKey := strings.ToUpper(strings.TrimSpace(op.OperationID))
		countSummarySAM := !op.IsSharedDecoupled && (opSumKey == "" || !seenSummarySAMOp[opSumKey])
		if countSummarySAM && opSumKey != "" {
			seenSummarySAMOp[opSumKey] = true
		}

		machWSMap[op.MachineType] += op.NoOfWS
		if countSummarySAM {
			machSAMMap[op.MachineType] += op.SAM
		}
		if !isManualMachineType(op.MachineType) && !stdMachLookup[op.MachineType] {
			extraMachSet[op.MachineType] = true
		}

		sr, exists := sectionMap[op.Section]
		if !exists {
			sr = &obSectionSummaryRow{Section: op.Section}
			sectionMap[op.Section] = sr
			sectionOrder = append(sectionOrder, op.Section)
		}
		if countSummarySAM {
			sr.OpCount++
			sr.TotalSAM += op.SAM
			if isManualMachineType(op.MachineType) {
				sr.ManualSAM += op.SAM
			} else {
				sr.MachineSAM += op.SAM
			}
		}
		sr.TotalWS += op.NoOfWS
	}

	bottleneckOpID := ""
	bottleneckDesc := ""
	if bottleneckIdx >= 0 {
		cleaned[bottleneckIdx].IsBottleneck = true
		bottleneckOpID = cleaned[bottleneckIdx].OperationID
		bottleneckDesc = cleaned[bottleneckIdx].Description
	}

	achievableTarget := 0
	if maxCycle > 0 {
		achievableTarget = int(math.Floor(effShiftMin / maxCycle))
	} else {
		achievableTarget = peakTarget
	}
	achievablePcsPerMc := 0
	if machineWS > 0 && achievableTarget > 0 {
		achievablePcsPerMc = int(math.Round(float64(achievableTarget) / machineWS))
	}
	targetLossPct := 0.0
	if peakTarget > 0 && achievableTarget < peakTarget {
		targetLossPct = roundTo1((1.0 - float64(achievableTarget)/float64(peakTarget)) * 100.0)
	}

	lineBalanceEff := 0.0
	if directWS > 0 && maxCycle > 0 && totalSAM > 0 {
		lineBalanceEff = roundTo1((totalSAM / (directWS * maxCycle)) * 100.0)
		if lineBalanceEff > 100.0 {
			lineBalanceEff = 100.0
		}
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
	shortages := []string{}
	for idx, mt := range allMachTypes {
		canon := canonicalMachineClassForIECode(mt)
		owned := lookupOwnedMachineCount(mt, ownedByCanonical)
		reqWS := roundTo2(machWSMap[mt])
		reqInt := int(math.Ceil(reqWS - 1e-9))
		gap := 0
		if reqInt > 0 && owned > 0 {
			gap = owned - reqInt
		} else if reqInt > 0 && len(ownedByCanonical) > 0 {
			gap = -reqInt
		}
		if gap < 0 {
			shortages = append(shortages, fmt.Sprintf("%s (%d needed, %d owned, gap %d)", mt, reqInt, owned, gap))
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

	govWarnings := []string{}
	if len(shortages) > 0 {
		govWarnings = append(govWarnings, fmt.Sprintf("Machine shortage on %d type(s): %s. Suggested fix: Run Auto-Balance in 'Fit Factory Machines' mode, shift work to a standby machine, or move a spare machine from another line.", len(shortages), strings.Join(shortages, "; ")))
	}
	if lineBalanceEff > 0 && lineBalanceEff < 75.0 && len(cleaned) >= 4 {
		govWarnings = append(govWarnings, fmt.Sprintf("Line bottleneck at %s (%s) — balance is %.1f%% and output caps at %d pcs/day vs %d target. Suggested fix: Add +1 operator/machine to %s, swap in a faster operator, or click Auto-Balance Line.", bottleneckOpID, bottleneckDesc, lineBalanceEff, achievableTarget, peakTarget, bottleneckOpID))
	}
	if bottleneckIdx >= 0 && cleaned[bottleneckIdx].OperatorEffPct < 80.0 {
		govWarnings = append(govWarnings, fmt.Sprintf("Bottleneck %s has an operator running at %.0f%% historical efficiency. Suggested fix: Put a faster operator (90%%+) on %s, add a helper to split prep work, or increase seats by +0.5 W/S.", bottleneckOpID, cleaned[bottleneckIdx].OperatorEffPct, bottleneckOpID))
	}
	if targetEfficiencyPct >= 95.0 && len(cleaned) > 0 {
		govWarnings = append(govWarnings, fmt.Sprintf("Line efficiency is set to %.0f%% (theoretical max). Suggested fix: Lower Line Efficiency to 65–75%% for realistic daily sewing targets.", targetEfficiencyPct))
	}
	opAllocTotals := map[string]float64{}
	mcAllocTotals := map[string]float64{}
	for _, op := range cleaned {
		if op.IsSharedDecoupled {
			continue
		}
		if op.OperatorID != "" {
			opAllocTotals[strings.ToUpper(op.OperatorID)] += op.OperatorAlloc
		}
		if op.MachineID != "" {
			mcAllocTotals[strings.ToUpper(op.MachineID)] += op.NoOfWS
		}
	}
	for opID, tot := range opAllocTotals {
		if tot > 1.01 {
			govWarnings = append(govWarnings, fmt.Sprintf("Operator %s is allocated %.2f capacity across operations in this OB (>1.00). Suggested fix: Reduce fractional Op. Alloc. or assign a second Operator ID.", opID, tot))
		}
	}
	for mcID, tot := range mcAllocTotals {
		if tot > 1.01 {
			govWarnings = append(govWarnings, fmt.Sprintf("Machine %s is allocated %.2f capacity across operations in this OB (>1.00). Suggested fix: Split onto another Machine ID or mark as Shared / Decoupled if multi-head/multi-line.", mcID, tot))
		}
	}
	if len(cleaned) >= 6 && checkerWS <= 0 {
		govWarnings = append(govWarnings, "No Quality Checker row in this bulletin. Suggested fix: Add an Endline Quality Check (CHECKER) row before sending to the floor.")
	}

	summary := operationBulletinSummary{
		TotalSAM:              roundTo2(totalSAM),
		MachineSAM:            roundTo2(machineSAM),
		ManualSAM:             roundTo2(manualSAM),
		BasicPitchTime:        roundTo2(rawPitch),
		EffectivePitchTime:    roundTo2(maxCycle),
		PeakTarget:            peakTarget,
		AchievableTarget:      achievableTarget,
		TargetLossPct:         targetLossPct,
		PeakPcsPerMc:          peakPcsPerMc,
		AchievablePcsPerMc:    achievablePcsPerMc,
		NoOfOperators:         int(math.Round(machineWS)),
		NoOfHelpers:           int(math.Round(helperWS)),
		NoOfPressMen:          int(math.Round(pressWS)),
		NoOfCheckers:          int(math.Round(checkerWS)),
		TotalManpower:         int(math.Round(totalWS)),
		UniqueWorkstations:    uniqueWS,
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
		MachineShortageCount:  len(shortages),
		MachineShortages:      shortages,
		GovernanceWarnings:    govWarnings,
		MachinerySummary:      machSummary,
		ManualSummary:         manualSummary,
		SectionSummary:        secSummary,
	}
	return cleaned, summary
}

func loadOBIESettingsForFactoryTxV71(ctx context.Context, tx *sql.Tx, tenant, factoryID string) (secondOp, thirdOp, greenMin, amberMin, defaultEff float64) {
	secondOp, thirdOp, greenMin, amberMin, defaultEff = 90.0, 80.0, 100.0, 90.0, 75.0
	if tx == nil {
		return
	}
	if _, err := tx.ExecContext(ctx, "SAVEPOINT sp_ie_cfg_v71"); err == nil {
		var s2, s3, gMin, aMin, dEff float64
		if tx.QueryRowContext(ctx, `
			SELECT COALESCE(second_op_pct, 90.0)::double precision,
			       COALESCE(third_op_pct, 80.0)::double precision,
			       COALESCE(green_min_pct, 100.0)::double precision,
			       COALESCE(amber_min_pct, 90.0)::double precision,
			       COALESCE(default_eff_pct, 75.0)::double precision
			FROM public.ob_ie_settings_v70
			WHERE tenant_id=$1 AND factory_id=$2`,
			tenant, normalizeFactoryIDV70(factoryID)).Scan(&s2, &s3, &gMin, &aMin, &dEff) == nil {
			if s2 > 0 {
				secondOp = s2
			}
			if s3 > 0 {
				thirdOp = s3
			}
			if gMin > 0 {
				greenMin = gMin
			}
			if aMin > 0 {
				amberMin = aMin
			}
			if dEff > 0 {
				defaultEff = dEff
			}
			_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_ie_cfg_v71")
		} else {
			_, _ = tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT sp_ie_cfg_v71")
			_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_ie_cfg_v71")
		}
	}
	return
}

// enrichOBBalanceMetricsV71 computes PRD pp. 8-9 Q2 metrics per operation (theoretical_ops,
// assigned_cap_hr, target_hr, operation_order, balance_pct, balance_color) consistently on backend.
func enrichOBBalanceMetricsV71(
	ops []operationBulletinOp,
	plannedTargetPerDay int,
	workingHoursPerDay float64,
	secondOpPct, thirdOpPct, greenMinPct, amberMinPct, defaultEffPct float64,
) []operationBulletinOp {
	if len(ops) == 0 {
		return ops
	}
	if secondOpPct <= 0 {
		secondOpPct = 90.0
	}
	if thirdOpPct <= 0 {
		thirdOpPct = 80.0
	}
	if greenMinPct <= 0 {
		greenMinPct = 100.0
	}
	if amberMinPct <= 0 {
		amberMinPct = 90.0
	}
	if defaultEffPct <= 0 {
		defaultEffPct = 75.0
	}
	targetHr := 0.0
	if plannedTargetPerDay > 0 && workingHoursPerDay > 0 {
		targetHr = float64(plannedTargetPerDay) / workingHoursPerDay
	}

	out := make([]operationBulletinOp, len(ops))
	copy(out, ops)

	opOrderByOperator := map[string]int{}
	capByOpKey := map[string]float64{}

	for i := range out {
		op := &out[i]
		optrKey := strings.ToUpper(strings.TrimSpace(op.OperatorID))
		order := 1
		if optrKey != "" {
			opOrderByOperator[optrKey]++
			order = opOrderByOperator[optrKey]
		}
		op.OperationOrder = order

		decay := 1.0
		if op.OperatorAlloc <= 1.0 {
			if order == 2 {
				decay = secondOpPct / 100.0
			} else if order >= 3 {
				decay = thirdOpPct / 100.0
			}
		}

		eff := op.OperatorEffPct
		if eff <= 0 {
			eff = defaultEffPct
		}
		share := op.OperatorAlloc
		if share <= 0 {
			share = 1.0
		} else if share > 2.0 {
			share = 2.0
		}
		planSAM := op.PlanningSAM
		if planSAM <= 0 {
			planSAM = op.SAM
		}

		rowCap := 0.0
		if optrKey != "" && planSAM > 0 {
			rowCap = (60.0 / planSAM) * (eff / 100.0) * decay * share
		}
		opKey := strings.ToUpper(strings.TrimSpace(op.OperationID))
		if opKey == "" {
			opKey = fmt.Sprintf("ROW_%d", i)
		}
		capByOpKey[opKey] += rowCap
	}

	for i := range out {
		op := &out[i]
		planSAM := op.PlanningSAM
		if planSAM <= 0 {
			planSAM = op.SAM
		}
		isChecker := strings.EqualFold(strings.TrimSpace(op.MachineType), "CHECKER") || planSAM <= 0
		if isChecker {
			op.TargetHr = roundTo2(targetHr)
			op.TheoreticalOps = 0
			op.AssignedCapHr = 0
			op.BalancePct = 0
			op.BalanceColor = ""
			continue
		}
		opKey := strings.ToUpper(strings.TrimSpace(op.OperationID))
		if opKey == "" {
			opKey = fmt.Sprintf("ROW_%d", i)
		}
		op.TargetHr = roundTo2(targetHr)
		op.AssignedCapHr = roundTo2(capByOpKey[opKey])
		if targetHr > 0 {
			op.TheoreticalOps = roundTo2((targetHr * planSAM) / 60.0)
			bal := roundTo1((op.AssignedCapHr / targetHr) * 100.0)
			op.BalancePct = bal
			switch {
			case bal >= greenMinPct:
				op.BalanceColor = "GREEN"
			case bal >= amberMinPct:
				op.BalanceColor = "AMBER"
			default:
				op.BalanceColor = "RED"
			}
		} else {
			op.TheoreticalOps = 0
			op.BalancePct = 0
			op.BalanceColor = ""
		}
	}
	return out
}

// autoAssignOBRFID applies generic stage-driven RFID tracking modes and sequential
// NFC (Prep/Sub-Assembly) and UHF (Main Assembly/QC/Packing) reader IDs.
func autoAssignOBRFID(ops []operationBulletinOp) []operationBulletinOp {
	out := make([]operationBulletinOp, len(ops))
	copy(out, ops)
	nfcSeq := 0
	uhfSeq := 0
	sawAssemblyMerge := false
	for i := range out {
		op := &out[i]
		rank := sectionStageRank(op.Section)
		isChecker := normalizeIEMachineType(op.MachineType) == "CHECKER"
		op.TrackBundleAlone = false
		op.TrackBundleWithBundle = false
		op.TrackSinglePc = false
		op.TrackValidate = isChecker

		if rank < 30 {
			nfcSeq++
			op.ReaderID = fmt.Sprintf("NFC-%d", nfcSeq)
			if !isChecker {
				op.TrackBundleAlone = true
			}
		} else {
			uhfSeq++
			op.ReaderID = fmt.Sprintf("UHF-%d", uhfSeq)
			if !isChecker {
				if rank == 30 && !sawAssemblyMerge {
					op.TrackBundleWithBundle = true
					sawAssemblyMerge = true
				} else {
					op.TrackSinglePc = true
				}
			}
		}
	}
	return out
}

type obBalanceRequest struct {
	Operations          []operationBulletinOp `json:"operations"`
	ShiftMinutes        int                   `json:"shift_minutes"`
	TargetEfficiencyPct float64               `json:"target_efficiency_pct"`
	Mode                string                `json:"mode"` // target | manpower | roster
	DesiredDailyOutput  int                   `json:"desired_daily_output"`
	DesiredManpower     int                   `json:"desired_manpower"`
	OrderQty            int                   `json:"order_qty"`
	AvailableDays       int                   `json:"available_days"`
	LineCount           int                   `json:"line_count"`
	MinuteCost          float64               `json:"minute_cost"`
	FOBPrice            float64               `json:"fob_price"`
	EnableClubbing      *bool                 `json:"enable_clubbing,omitempty"`
	AutoAssignRFID      *bool                 `json:"auto_assign_rfid,omitempty"`
}

type obBalanceReport struct {
	Mode                   string                   `json:"mode"`
	TargetTaktMinutes      float64                  `json:"target_takt_minutes"`
	TargetDailyOutput      int                      `json:"target_daily_output"`
	BeforeBalanceEffPct    float64                  `json:"before_balance_eff_pct"`
	AfterBalanceEffPct     float64                  `json:"after_balance_eff_pct"`
	BeforeAchievableTarget int                      `json:"before_achievable_target"`
	AfterAchievableTarget  int                      `json:"after_achievable_target"`
	ClubbedWorkstations    int                      `json:"clubbed_workstations"`
	SubstitutedCount       int                      `json:"substituted_count,omitempty"`
	Substitutions          []string                 `json:"substitutions,omitempty"`
	DeliveryPlan           *obDeliveryFeasibility   `json:"delivery_plan,omitempty"`
	Operations             []operationBulletinOp    `json:"operations"`
	Summary                operationBulletinSummary `json:"summary"`
}

// findOwnedSubstituteMachine returns an owned fallback IE machine type and realistic
// method SAM addition when the factory owns 0 units of the requested machine type.
func findOwnedSubstituteMachine(mt string, ownedByCanonical map[string]int) (string, float64) {
	if len(ownedByCanonical) == 0 || isManualMachineType(mt) {
		return mt, 0
	}
	if lookupOwnedMachineCount(mt, ownedByCanonical) > 0 {
		return mt, 0
	}
	type subRule struct {
		target   string
		extraSAM float64
	}
	var chain []subRule
	switch mt {
	case "APW":
		chain = []subRule{{"SNLS", 0.40}, {"DNLS", 0.35}, {"SNCS", 0.40}}
	case "SNCS", "SNEC":
		chain = []subRule{{"SNLS", 0.05}, {"DNLS", 0.08}}
	case "DNCS", "DNLS", "KANSAI":
		chain = []subRule{{"DNLS", 0.05}, {"SNLS", 0.25}}
	case "3T O/L", "5T O/L":
		chain = []subRule{{"4T O/L", 0.08}, {"5T O/L", 0.05}, {"3T O/L", 0.05}, {"SNLS", 0.20}}
	case "4T O/L":
		chain = []subRule{{"5T O/L", 0.05}, {"3T O/L", 0.05}, {"SNLS", 0.20}}
	case "2T F/L", "3T F/L", "4T F/L", "5T F/L":
		chain = []subRule{{"4T F/L", 0.05}, {"3T F/L", 0.05}, {"DNLS", 0.15}, {"SNLS", 0.22}}
	case "BLIND STITCH":
		chain = []subRule{{"SNLS", 0.20}, {"4T F/L", 0.15}}
	case "BARTACK", "SPOT TACK":
		chain = []subRule{{"BARTACK", 0}, {"SNLS", 0.15}}
	case "BUTTON HOLE", "KEY HOLE":
		chain = []subRule{{"BUTTON HOLE", 0}, {"KEY HOLE", 0}, {"SNLS", 0.25}}
	case "BUTTON STITCH", "SNAP":
		chain = []subRule{{"BUTTON STITCH", 0}, {"SNAP", 0}, {"HELPER", 0.25}}
	default:
		chain = []subRule{{"SNLS", 0.15}, {"4T O/L", 0.15}}
	}
	for _, c := range chain {
		if c.target == "HELPER" || lookupOwnedMachineCount(c.target, ownedByCanonical) > 0 {
			return c.target, c.extraSAM
		}
	}
	bestMT := ""
	bestCnt := 0
	for _, std := range standardIEMachineTypes {
		if cnt := lookupOwnedMachineCount(std, ownedByCanonical); cnt > bestCnt {
			bestCnt = cnt
			bestMT = std
		}
	}
	if bestMT != "" {
		return bestMT, 0.20
	}
	return mt, 0
}

// autoBalanceOperationBulletin is a generic, garment-agnostic IE line-balancing & workstation-clubbing solver.
// Supports 3 modes: "target" (PO/Target-driven), "manpower" (headcount-driven), and "roster" (machine-inventory-constrained).
func autoBalanceOperationBulletin(req obBalanceRequest, ownedByCanonical map[string]int) obBalanceReport {
	shiftMin := req.ShiftMinutes
	if shiftMin <= 0 {
		shiftMin = 480
	}
	effPct := req.TargetEfficiencyPct
	if effPct <= 0 {
		effPct = 100
	}
	effShiftMin := float64(shiftMin) * (effPct / 100.0)
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "target"
	}
	clubbing := true
	if req.EnableClubbing != nil {
		clubbing = *req.EnableClubbing
	}
	assignRFID := true
	if req.AutoAssignRFID != nil {
		assignRFID = *req.AutoAssignRFID
	}

	beforeOps, beforeSum := computeOperationBulletin(req.Operations, shiftMin, effPct, 0, ownedByCanonical)
	if len(beforeOps) == 0 || beforeSum.TotalSAM <= 0 {
		return obBalanceReport{
			Mode:       mode,
			Operations: beforeOps,
			Summary:    beforeSum,
		}
	}

	// In "roster" (Fit Factory Machines) mode, first re-route any operation needing an unowned
	// specialty machine (owned == 0) onto an owned substitute machine in the factory.
	workingOps := make([]operationBulletinOp, len(beforeOps))
	copy(workingOps, beforeOps)
	substCount := 0
	substSeen := map[string]bool{}
	substList := []string{}
	if mode == "roster" && len(ownedByCanonical) > 0 {
		for i := range workingOps {
			op := &workingOps[i]
			if isManualMachineType(op.MachineType) {
				continue
			}
			if lookupOwnedMachineCount(op.MachineType, ownedByCanonical) <= 0 {
				subMT, extraSAM := findOwnedSubstituteMachine(op.MachineType, ownedByCanonical)
				if subMT != op.MachineType {
					origMT := op.MachineType
					op.MachineType = subMT
					op.CanonicalMachineClass = canonicalMachineClassForIECode(subMT)
					if op.SAM > 0 && extraSAM > 0 {
						op.SAM = roundTo2(op.SAM + extraSAM)
					}
					if !strings.Contains(op.Notes, "Fitted from ") {
						op.Notes = strings.TrimSpace(op.Notes + fmt.Sprintf(" [Fitted from %s → owned %s]", origMT, subMT))
					}
					substCount++
					key := origMT + " → " + subMT
					if !substSeen[key] {
						substSeen[key] = true
						substList = append(substList, key)
					}
				}
			}
		}
	}

	// Determine target takt time T (minutes/piece) based on selected mode
	targetOutput := req.DesiredDailyOutput
	switch mode {
	case "manpower":
		mp := float64(req.DesiredManpower)
		if mp <= 0 {
			mp = beforeSum.DirectManpowerWS
		}
		if mp < 1 {
			mp = 1
		}
		takt := beforeSum.TotalSAM / mp
		if takt > 0 {
			targetOutput = int(math.Round(effShiftMin / takt))
		}
	case "roster":
		machSAM := map[string]float64{}
		for _, op := range workingOps {
			if !isManualMachineType(op.MachineType) && op.SAM > 0 {
				machSAM[op.MachineType] += op.SAM
			}
		}
		maxOut := 0
		for mt, sam := range machSAM {
			owned := lookupOwnedMachineCount(mt, ownedByCanonical)
			if owned <= 0 || sam <= 0 {
				continue
			}
			capOut := int(math.Floor((float64(owned) * effShiftMin) / sam))
			if maxOut == 0 || capOut < maxOut {
				maxOut = capOut
			}
		}
		if maxOut > 0 {
			targetOutput = maxOut
		}
	default: // "target"
		if targetOutput <= 0 && req.OrderQty > 0 && req.AvailableDays > 0 {
			lines := req.LineCount
			if lines <= 0 {
				lines = 1
			}
			effDays := float64(req.AvailableDays) - 1.67
			if effDays < 1 {
				effDays = 1
			}
			targetOutput = int(math.Ceil(float64(req.OrderQty) / (effDays * float64(lines))))
		}
		if targetOutput <= 0 {
			if beforeSum.PeakTarget > 0 {
				targetOutput = beforeSum.PeakTarget
			} else {
				targetOutput = 500
			}
		}
	}
	if targetOutput < 10 {
		targetOutput = 10
	}
	takt := effShiftMin / float64(targetOutput)
	if takt <= 0.05 {
		takt = 0.05
	}

	balanced := make([]operationBulletinOp, len(workingOps))
	copy(balanced, workingOps)

	// Group operations within each section to club compatible sub-takt operations
	// sharing the same Section + MachineType without crossing CHECKER gates.
	wsSeq := 0
	clubbedStations := 0
	assigned := make([]bool, len(balanced))
	sectionDirectWS := map[string]float64{}

	for i := 0; i < len(balanced); i++ {
		if assigned[i] {
			continue
		}
		op := &balanced[i]
		if op.MachineType == "CHECKER" || op.SAM <= 0 {
			continue
		}

		// Try clubbing if enabled and op takes < 85% of takt
		if clubbing && op.SAM < takt*0.85 {
			cluster := []int{i}
			clusterSAM := op.SAM
			for j := i + 1; j < len(balanced); j++ {
				if assigned[j] {
					continue
				}
				cand := &balanced[j]
				if cand.Section != op.Section {
					break
				}
				if cand.MachineType == "CHECKER" {
					break // never club across a QC inspection gate
				}
				if cand.MachineType == op.MachineType && cand.SAM > 0 && cand.SAM < takt*0.85 && (clusterSAM+cand.SAM) <= takt*1.04 {
					cluster = append(cluster, j)
					clusterSAM += cand.SAM
				}
			}
			// If single-operator clubbing didn't combine, check if a 2-operator shared cell saves workstations
			if len(cluster) < 2 {
				cell := []int{i}
				cellSAM := op.SAM
				for j := i + 1; j < len(balanced); j++ {
					if assigned[j] {
						continue
					}
					cand := &balanced[j]
					if cand.Section != op.Section || cand.MachineType == "CHECKER" {
						break
					}
					if cand.MachineType == op.MachineType && cand.SAM > 0 && cand.SAM < takt*0.85 && (cellSAM+cand.SAM) <= takt*2.04 {
						cell = append(cell, j)
						cellSAM += cand.SAM
					}
				}
				if len(cell) >= 3 && math.Ceil(cellSAM/(takt*1.04)) < float64(len(cell)) {
					cluster = cell
					clusterSAM = cellSAM
				}
			}
			wsSeq++
			wsID := fmt.Sprintf("WS-%02d", wsSeq)
			if len(cluster) >= 2 {
				clubbedStations++
				clusterWS := math.Max(1.0, math.Ceil(clusterSAM/(takt*1.04)))
				var sumAlloc float64
				for ci, idx := range cluster {
					assigned[idx] = true
					balanced[idx].WorkstationID = wsID
					if ci == len(cluster)-1 {
						rem := roundTo2(clusterWS - sumAlloc)
						if rem < 0.05 {
							rem = 0.05
						}
						balanced[idx].NoOfWS = rem
					} else {
						share := roundTo2((balanced[idx].SAM / clusterSAM) * clusterWS)
						if share < 0.05 {
							share = 0.05
						}
						balanced[idx].NoOfWS = share
						sumAlloc += share
					}
					sectionDirectWS[balanced[idx].Section] += balanced[idx].NoOfWS
				}
				continue
			}
		}

		// Dedicated workstation allocation (integer or 0.5-step workstations)
		assigned[i] = true
		wsSeq++
		op.WorkstationID = fmt.Sprintf("WS-%02d", wsSeq)
		rawWS := op.SAM / takt
		var allocWS float64
		if rawWS <= 0.52 {
			allocWS = 0.5
		} else {
			// Snap to nearest 0.5 that keeps cycle time <= 1.05 * takt
			allocWS = math.Ceil((op.SAM/(takt*1.05))*2.0) / 2.0
			if allocWS < 0.5 {
				allocWS = 0.5
			}
		}
		op.NoOfWS = roundTo2(allocWS)
		sectionDirectWS[op.Section] += op.NoOfWS
	}

	// Allocate proportionate CHECKER stations (1 checker per ~12 direct workstations, min 1.0)
	for i := range balanced {
		if balanced[i].MachineType == "CHECKER" {
			wsSeq++
			balanced[i].WorkstationID = fmt.Sprintf("QC-%02d", wsSeq)
			chkWS := math.Max(1.0, math.Round(sectionDirectWS[balanced[i].Section]/12.0))
			balanced[i].NoOfWS = roundTo2(chkWS)
			balanced[i].TrackValidate = true
		}
	}

	// In "roster" (Fit Factory Machines) mode, strictly cap total allocated machines per type <= owned count
	if mode == "roster" && len(ownedByCanonical) > 0 {
		idxsByMT := map[string][]int{}
		sumByMT := map[string]float64{}
		for i, op := range balanced {
			if isManualMachineType(op.MachineType) || op.SAM <= 0 {
				continue
			}
			idxsByMT[op.MachineType] = append(idxsByMT[op.MachineType], i)
			sumByMT[op.MachineType] += op.NoOfWS
		}
		for mt, idxs := range idxsByMT {
			owned := lookupOwnedMachineCount(mt, ownedByCanonical)
			if owned <= 0 {
				continue
			}
			if math.Ceil(sumByMT[mt]-1e-9) > float64(owned) {
				scale := float64(owned) / sumByMT[mt]
				var running float64
				for k, idx := range idxs {
					if k == len(idxs)-1 {
						rem := roundTo2(float64(owned) - running)
						if rem < 0.05 {
							rem = 0.05
						}
						balanced[idx].NoOfWS = rem
					} else {
						w := roundTo2(balanced[idx].NoOfWS * scale)
						if w < 0.05 {
							w = 0.05
						}
						// Ensure remaining ops still have at least 0.05 each
						maxAllowed := roundTo2(float64(owned) - running - float64(len(idxs)-1-k)*0.05)
						if w > maxAllowed && maxAllowed >= 0.05 {
							w = maxAllowed
						}
						balanced[idx].NoOfWS = w
						running += w
					}
					// Club shared machines under the same workstation pool when fractional
					if balanced[idx].NoOfWS < 1.0 {
						balanced[idx].WorkstationID = fmt.Sprintf("POOL-%s", strings.ReplaceAll(mt, " ", ""))
					}
				}
			}
		}
	}

	for i := range balanced {
		if !balanced[i].IsSharedDecoupled {
			balanced[i].OperatorAlloc = balanced[i].NoOfWS
		}
	}

	if assignRFID {
		balanced = autoAssignOBRFID(balanced)
	}

	afterOps, afterSum := computeOperationBulletin(balanced, shiftMin, effPct, 0, ownedByCanonical)
	plan := computeDeliveryFeasibility(
		req.OrderQty, req.AvailableDays, req.LineCount,
		afterSum.AchievableTarget, afterSum.TotalSAM, effPct,
		req.MinuteCost, req.FOBPrice,
	)
	afterSum.DeliveryPlan = plan

	return obBalanceReport{
		Mode:                   mode,
		TargetTaktMinutes:      roundTo2(takt),
		TargetDailyOutput:      targetOutput,
		BeforeBalanceEffPct:    beforeSum.LineBalanceEffPct,
		AfterBalanceEffPct:     afterSum.LineBalanceEffPct,
		BeforeAchievableTarget: beforeSum.AchievableTarget,
		AfterAchievableTarget:  afterSum.AchievableTarget,
		ClubbedWorkstations:    clubbedStations,
		SubstitutedCount:       substCount,
		Substitutions:          substList,
		DeliveryPlan:           plan,
		Operations:             afterOps,
		Summary:                afterSum,
	}
}

func (s *EdgeServer) handleOperationBulletinBalanceV59(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	var req obBalanceRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	if len(req.Operations) == 0 {
		http.Error(w, "At least one operation is required to balance", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	owned := map[string]int{}
	if tx, txErr := s.docTransaction(ctx, tenant); txErr == nil {
		owned = loadOwnedMachinesRoster(ctx, tx, tenant)
		_ = tx.Rollback()
	}
	report := autoBalanceOperationBulletin(req, owned)
	docJSON(w, http.StatusOK, report)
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

func parseOBValidityTimeV67(raw string) *time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	layouts := []string{
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02T15:04",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			u := t.UTC()
			return &u
		}
	}
	return nil
}

func computeOBAllowedDurationMinutesV67(from, to *time.Time) int {
	if from == nil || to == nil || !to.After(*from) {
		return 0
	}
	mins := int(math.Round(to.Sub(*from).Minutes()))
	if mins < 0 {
		return 0
	}
	return mins
}

func scanOperationBulletinRow(row interface {
	Scan(dest ...any) error
}) (operationBulletinRecord, error) {
	var rec operationBulletinRecord
	var opsRaw, sumRaw []byte
	var revAt, appAt, validFrom, validTo sql.NullTime
	var createdAt, updatedAt time.Time
	err := row.Scan(
		&rec.ID, &rec.StyleCode, &rec.PONumber, &rec.VersionNo, &rec.Status,
		&rec.Buyer, &rec.RefNo, &rec.SizeRange, &rec.Description, &rec.Fabric,
		&rec.ShiftMinutes, &rec.TargetEfficiencyPct, &rec.PlannedTargetPerDay,
		&opsRaw, &sumRaw,
		&rec.PreparedBy, &rec.ReviewedBy, &revAt,
		&rec.ApprovedBy, &appAt, &rec.ApprovalNote, &rec.ApprovalDigest,
		&createdAt, &updatedAt,
		&validFrom, &validTo, &rec.AllowedDurationMinutes, &rec.OrderQty,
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
	if validFrom.Valid {
		t := validFrom.Time
		rec.ValidFrom = &t
	}
	if validTo.Valid {
		t := validTo.Time
		rec.ValidTo = &t
	}
	if rec.AllowedDurationMinutes <= 0 && rec.ValidFrom != nil && rec.ValidTo != nil {
		rec.AllowedDurationMinutes = computeOBAllowedDurationMinutesV67(rec.ValidFrom, rec.ValidTo)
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

	actor := resolveOBActorIDFromRequestV70(r, "dev1")
	principal := resolveOBUserPrincipalV70(ctx, tx, r, tenant, actor)
	if !principal.Active {
		http.Error(w, "ERR_USER_INACTIVE: caller account is deactivated", http.StatusForbidden)
		return
	}
	reqFactoryID := resolveRequestedFactoryIDV70(r, "")
	if !principal.HasFactoryAccess(reqFactoryID) {
		http.Error(w, "ERR_FACTORY_FORBIDDEN: caller does not have access to factory "+reqFactoryID, http.StatusForbidden)
		return
	}
	canApprove := principal.CanApproveBulletin(r)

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
				       created_at, updated_at,
				       valid_from, valid_to, COALESCE(allowed_duration_minutes, 0), COALESCE(order_qty, 0)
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
			enrichBulletinV70ColsTx(ctx, tx, tenant, &rec)
			if principal.IsViewerRestricted() && rec.Status != "APPROVED" && rec.Status != "IN_PRODUCTION" && rec.Status != "COMPLETED" {
				http.Error(w, "ERR_VIEWER_APPROVED_ONLY: Viewer role can only view and print APPROVED bulletins.", http.StatusForbidden)
				return
			}
			ops, sum := computeOperationBulletin(rec.Operations, rec.ShiftMinutes, rec.TargetEfficiencyPct, rec.PlannedTargetPerDay, owned)
			if rec.PreparedBy != "" && rec.ReviewedBy != "" && strings.EqualFold(rec.PreparedBy, rec.ReviewedBy) {
				sum.GovernanceWarnings = append(sum.GovernanceWarnings, fmt.Sprintf("Separation-of-duties advisory: Prepared By (%s) and Manager Review (%s) are the same account.", rec.PreparedBy, rec.ReviewedBy))
			}
			rec.Fabric = sanitizeFabricLabel(rec.Fabric)
			rec.Operations = ops
			rec.Summary = sum
			versions := listOBVersions(ctx, tx, tenant, rec.StyleCode, rec.PONumber)
			_ = tx.Commit()
			docJSON(w, http.StatusOK, map[string]any{
				"bulletin":          rec,
				"versions":          versions,
				"can_approve":       canApprove && checkOBSeparationOfDutiesV70(actor, rec.PreparedBy, rec.ProposedBy, rec.Status) == nil,
				"current_actor":     actor,
				"current_roles":     principal.Roles,
				"owned_machines":    owned,
				"standard_sections": standardOBSections,
				"standard_machines": standardIEMachineTypes,
				"standard_manual":   standardIEManualTypes,
			})
			return
		}

		if styleParam != "" {
			var row *sql.Row
			viewerClause := ""
			if principal.IsViewerRestricted() {
				viewerClause = " AND status IN ('APPROVED', 'IN_PRODUCTION', 'COMPLETED') "
			}
			if poParam != "" {
				row = tx.QueryRowContext(ctx, `
					SELECT id::text, style_code, po_number, version_no, status,
					       buyer, ref_no, size_range, description, fabric,
					       shift_minutes, target_efficiency_pct::double precision, planned_target_per_day,
					       operations, summary,
					       prepared_by, reviewed_by, reviewed_at,
					       approved_by, approved_at, approval_note, approval_digest,
					       created_at, updated_at,
					       valid_from, valid_to, COALESCE(allowed_duration_minutes, 0), COALESCE(order_qty, 0)
					FROM operation_bulletins_v59
					WHERE tenant_id=$1 AND UPPER(style_code)=$2 AND (po_number=$3 OR po_number='')`+viewerClause+`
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
					       created_at, updated_at,
					       valid_from, valid_to, COALESCE(allowed_duration_minutes, 0), COALESCE(order_qty, 0)
					FROM operation_bulletins_v59
					WHERE tenant_id=$1 AND UPPER(style_code)=$2`+viewerClause+`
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
					"current_roles":     principal.Roles,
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
			enrichBulletinV70ColsTx(ctx, tx, tenant, &rec)
			ops, sum := computeOperationBulletin(rec.Operations, rec.ShiftMinutes, rec.TargetEfficiencyPct, rec.PlannedTargetPerDay, owned)
			if rec.PreparedBy != "" && rec.ReviewedBy != "" && strings.EqualFold(rec.PreparedBy, rec.ReviewedBy) {
				sum.GovernanceWarnings = append(sum.GovernanceWarnings, fmt.Sprintf("Separation-of-duties advisory: Prepared By (%s) and Manager Review (%s) are the same account.", rec.PreparedBy, rec.ReviewedBy))
			}
			rec.Fabric = sanitizeFabricLabel(rec.Fabric)
			rec.Operations = ops
			rec.Summary = sum
			versions := listOBVersions(ctx, tx, tenant, rec.StyleCode, rec.PONumber)
			_ = tx.Commit()
			docJSON(w, http.StatusOK, map[string]any{
				"bulletin":          rec,
				"versions":          versions,
				"can_approve":       canApprove && checkOBSeparationOfDutiesV70(actor, rec.PreparedBy, rec.ProposedBy, rec.Status) == nil,
				"current_actor":     actor,
				"current_roles":     principal.Roles,
				"owned_machines":    owned,
				"standard_sections": standardOBSections,
				"standard_machines": standardIEMachineTypes,
				"standard_manual":   standardIEManualTypes,
			})
			return
		}

		// List recent bulletins across tenant (Screen 2 Bulletin List with filters by status, line, date, factory)
		list := listAllOBVersionsFilteredV70(ctx, tx, tenant, reqFactoryID, r.URL.Query().Get("status"), r.URL.Query().Get("line_id"), r.URL.Query().Get("from"), r.URL.Query().Get("to"), principal.IsViewerRestricted())
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{
			"bulletins":         list,
			"can_approve":       canApprove,
			"current_actor":     actor,
			"current_roles":     principal.Roles,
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
	// Prevent spoofing actor identity via JSON body when authenticated header/session is present.
	// Only fall back to req.ActorID when no authenticated X-OB-User header was provided.
	if strings.TrimSpace(r.Header.Get("X-OB-User")) != "" {
		req.ActorID = actor
	} else if req.ActorID != "" && !canApprove {
		req.ActorID = actor
	} else if strings.TrimSpace(req.ActorID) != "" {
		actor = strings.TrimSpace(req.ActorID)
		principal = resolveOBUserPrincipalV70(ctx, tx, r, tenant, actor)
		canApprove = principal.CanApproveBulletin(r)
	}
	saveFactoryID := resolveRequestedFactoryIDV70(r, req.FactoryID)
	if !principal.HasFactoryAccess(saveFactoryID) {
		http.Error(w, "ERR_FACTORY_FORBIDDEN: caller does not have access to factory "+saveFactoryID, http.StatusForbidden)
		return
	}

	// Enforce 5-Role PRD RBAC on every action
	switch action {
	case "approve", "reject", "return_to_ie", "approve_cancel":
		if !canApprove {
			http.Error(w, "ERR_CEO_ONLY: Only Production Manager / Approver accounts can approve, reject, or approve cancellation of an Operation Bulletin.", http.StatusForbidden)
			return
		}
	default:
		if !principal.CanEditBulletin() {
			http.Error(w, "ERR_RBAC_IE_REQUIRED: Only Industrial Engineer (IE) accounts can create, edit, submit, withdraw, or propose changes on an Operation Bulletin.", http.StatusForbidden)
			return
		}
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
			       created_at, updated_at,
			       valid_from, valid_to, COALESCE(allowed_duration_minutes, 0), COALESCE(order_qty, 0)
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
				operations, summary, prepared_by,
				valid_from, valid_to, allowed_duration_minutes, order_qty
			) VALUES ($1,$2,$3,$4,'DRAFT',$5,$6,$7,$8,$9,$10,$11,$12,$13::jsonb,$14::jsonb,$15,$16,$17,$18,$19)
			RETURNING id::text`,
			tenant, orig.StyleCode, orig.PONumber, maxVer+1,
			orig.Buyer, orig.RefNo, orig.SizeRange, orig.Description, orig.Fabric,
			orig.ShiftMinutes, orig.TargetEfficiencyPct, orig.PlannedTargetPerDay,
			string(opsJSON), string(sumJSON), actor,
			orig.ValidFrom, orig.ValidTo, orig.AllowedDurationMinutes, orig.OrderQty).Scan(&newID); err != nil {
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
			       created_at, updated_at,
			       valid_from, valid_to, COALESCE(allowed_duration_minutes, 0), COALESCE(order_qty, 0)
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
	req.Fabric = sanitizeFabricLabel(req.Fabric)

	ops, summary := computeOperationBulletin(req.Operations, req.ShiftMinutes, req.TargetEfficiencyPct, req.PlannedTargetPerDay, owned)
	workHrsDay := req.WorkingHoursPerDay
	if workHrsDay <= 0 {
		workHrsDay = float64(req.ShiftMinutes) / 60.0
	}
	s2, s3, gMin, aMin, dEff := loadOBIESettingsForFactoryTxV71(ctx, tx, tenant, resolveRequestedFactoryIDV70(r, req.FactoryID))
	ops = enrichOBBalanceMetricsV71(ops, req.PlannedTargetPerDay, workHrsDay, s2, s3, gMin, aMin, dEff)
	opsJSON, _ := json.Marshal(ops)
	sumJSON, _ := json.Marshal(summary)

	// Locate existing editable record if updating in place
	var targetID string
	var targetStatus string
	var targetVer int
	var existingPreparedBy string
	var existingProposedBy string
	var parentApprovedID string
	if strings.TrimSpace(req.ID) != "" && !req.NewVersion {
		qErr := tx.QueryRowContext(ctx, `
			SELECT id::text, status, version_no, prepared_by
			FROM operation_bulletins_v59
			WHERE tenant_id=$1 AND id=$2::uuid`, tenant, req.ID).Scan(&targetID, &targetStatus, &targetVer, &existingPreparedBy)
		if qErr != nil && !errors.Is(qErr, sql.ErrNoRows) {
			http.Error(w, "Failed to verify existing bulletin", http.StatusServiceUnavailable)
			return
		}
		if targetID != "" {
			_ = execWithSavepointV70(ctx, tx, "sp_read_prop_by_v70", `SELECT 1`)
			if _, spE := tx.ExecContext(ctx, "SAVEPOINT sp_read_prop_v70"); spE == nil {
				_ = tx.QueryRowContext(ctx, `SELECT COALESCE(proposed_by, ''), COALESCE(parent_approved_id::text, '') FROM operation_bulletins_v59 WHERE tenant_id=$1 AND id=$2::uuid`, tenant, targetID).Scan(&existingProposedBy, &parentApprovedID)
				_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_read_prop_v70")
			}
		}
		if (targetStatus == "APPROVED" || targetStatus == "IN_PRODUCTION") && action != "approve" && action != "in_production" && action != "complete" && action != "approve_cancel" {
			// Immutable approved version: fork a new revision linked via parent_approved_id; approved bulletin stays in force!
			parentApprovedID = targetID
			targetID = ""
		}
		if targetStatus == "APPROVED" && action == "approve" {
			http.Error(w, "This bulletin version is already APPROVED and immutable. Create a new revision to modify.", http.StatusConflict)
			return
		}
	}

	if targetID == "" && !req.NewVersion && action != "propose_change" {
		// Reuse latest non-approved/non-terminal version for same (style_code, po_number) if one exists
		qErr := tx.QueryRowContext(ctx, `
			SELECT id::text, status, version_no, prepared_by
			FROM operation_bulletins_v59
			WHERE tenant_id=$1 AND style_code=$2 AND po_number=$3
			  AND status NOT IN ('APPROVED', 'IN_PRODUCTION', 'COMPLETED', 'CANCELLED', 'WITHDRAWN')
			ORDER BY version_no DESC LIMIT 1`, tenant, styleCode, poNumber).Scan(&targetID, &targetStatus, &targetVer, &existingPreparedBy)
		if qErr != nil && !errors.Is(qErr, sql.ErrNoRows) {
			http.Error(w, "Failed to check existing draft bulletin", http.StatusServiceUnavailable)
			return
		}
		if targetID != "" {
			if _, spE := tx.ExecContext(ctx, "SAVEPOINT sp_read_prop2_v70"); spE == nil {
				_ = tx.QueryRowContext(ctx, `SELECT COALESCE(proposed_by, ''), COALESCE(parent_approved_id::text, '') FROM operation_bulletins_v59 WHERE tenant_id=$1 AND id=$2::uuid`, tenant, targetID).Scan(&existingProposedBy, &parentApprovedID)
				_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_read_prop2_v70")
			}
		}
	}

	if strings.TrimSpace(req.ParentApprovedID) != "" && parentApprovedID == "" {
		parentApprovedID = strings.TrimSpace(req.ParentApprovedID)
	}

	// Enforce Strict PRD Separation of Duties on Approval: a user can NEVER approve a bulletin or change they submitted themselves!
	if action == "approve" || action == "approve_cancel" {
		prepCheck := existingPreparedBy
		if prepCheck == "" && targetID == "" {
			prepCheck = actor
		}
		if sodErr := checkOBSeparationOfDutiesV70(actor, prepCheck, existingProposedBy, targetStatus); sodErr != nil {
			http.Error(w, sodErr.Error(), http.StatusForbidden)
			return
		}
	}

	// PRD SAM Sync/Freeze Lifecycle (p. 16): refresh Best SAM & Avg SAM while DRAFT or resubmitting from RETURNED;
	// keep frozen SAMs intact when proposing a floor change (e.g. operator swap) on an APPROVED bulletin.
	if targetStatus == "" || targetStatus == "DRAFT" || targetStatus == "RETURNED" {
		req.Operations = syncBulletinSAMFromMasterTxV70(ctx, tx, tenant, saveFactoryID, req.Operations)
		ops, summary = computeOperationBulletin(req.Operations, req.ShiftMinutes, req.TargetEfficiencyPct, req.PlannedTargetPerDay, owned)
		ops = enrichOBBalanceMetricsV71(ops, req.PlannedTargetPerDay, workHrsDay, s2, s3, gMin, aMin, dEff)
		opsJSON, _ = json.Marshal(ops)
		sumJSON, _ = json.Marshal(summary)
	}

	if dupErr := validateUniqueOBOperationIDs(ops); dupErr != nil {
		http.Error(w, dupErr.Error(), http.StatusUnprocessableEntity)
		return
	}
	if rdrErr := validateIntraBulletinReaderUniquenessV70(ops); rdrErr != nil {
		http.Error(w, rdrErr.Error(), http.StatusUnprocessableEntity)
		return
	}
	saveLineID := strings.ToUpper(strings.TrimSpace(req.LineID))
	if saveLineID == "" {
		saveLineID = "LINE-01"
	}
	if action == "submit" || action == "propose_change" || action == "approve" {
		if resErr := validateOBResourcesTxV71(ctx, tx, tenant, saveFactoryID, ops); resErr != nil {
			http.Error(w, resErr.Error(), http.StatusUnprocessableEntity)
			return
		}
	}
	if action == "submit" || action == "propose_change" {
		// PRD p. 5: Check that every operation reaches its target, has at least one machine,
		// and every assigned operator has a reader; allow submission if IE provides a gap_reason on that row.
		var gapMissing []string
		for _, op := range ops {
			if strings.TrimSpace(op.GapReason) != "" {
				continue
			}
			isManual := strings.EqualFold(strings.TrimSpace(op.MachineType), "HELPER") ||
				strings.EqualFold(strings.TrimSpace(op.MachineType), "CHECKER") ||
				strings.EqualFold(strings.TrimSpace(op.MachineType), "I-TABLE") ||
				strings.EqualFold(strings.TrimSpace(op.MachineType), "MANUAL")
			if op.TargetHr > 0 && op.BalancePct < 100.0 {
				gapMissing = append(gapMissing, fmt.Sprintf("%s (below target %.1f%%)", op.OperationID, op.BalancePct))
			} else if !isManual && strings.TrimSpace(op.MachineID) == "" && strings.TrimSpace(op.WorkstationID) == "" && strings.TrimSpace(op.OperatorID) != "" {
				gapMissing = append(gapMissing, fmt.Sprintf("%s (missing machine)", op.OperationID))
			} else if strings.TrimSpace(op.OperatorID) != "" && strings.TrimSpace(op.ReaderID) == "" {
				gapMissing = append(gapMissing, fmt.Sprintf("%s (operator %s missing reader)", op.OperationID, op.OperatorID))
			}
		}
		if len(gapMissing) > 0 {
			http.Error(w, "ERR_GAP_REASON_REQUIRED: Provide a gap_reason on operations with target, machine, or reader gaps before submitting: "+strings.Join(gapMissing, "; "), http.StatusUnprocessableEntity)
			return
		}
	}
	if action == "submit" || action == "manager_review" || action == "approve" || action == "propose_change" {
		checkValidFrom := strings.TrimSpace(req.ValidFrom)
		checkValidTo := strings.TrimSpace(req.ValidTo)
		if (checkValidFrom == "" || checkValidTo == "") && targetID != "" {
			var dbVF, dbVT sql.NullTime
			if err := tx.QueryRowContext(ctx, `SELECT valid_from, valid_to FROM operation_bulletins_v59 WHERE tenant_id=$1 AND id=$2::uuid`, tenant, targetID).Scan(&dbVF, &dbVT); err == nil {
				if checkValidFrom == "" && dbVF.Valid {
					checkValidFrom = dbVF.Time.UTC().Format(time.RFC3339)
				}
				if checkValidTo == "" && dbVT.Valid {
					checkValidTo = dbVT.Time.UTC().Format(time.RFC3339)
				}
			}
		}
		if clashErr := checkTransactionalOBClashesV70(ctx, tx, tenant, saveFactoryID, targetID, styleCode, poNumber, saveLineID, checkValidFrom, checkValidTo, req.Operations, req.LinePlans); clashErr != nil {
			http.Error(w, clashErr.Error(), http.StatusConflict)
			return
		}
	}

	nextStatus := "DRAFT"
	switch action {
	case "submit":
		nextStatus = "SUBMITTED"
	case "manager_review":
		nextStatus = "MANAGER_REVIEWED"
	case "reject", "return_to_ie":
		if strings.TrimSpace(req.ReviewComment) == "" {
			http.Error(w, "ERR_COMMENT_REQUIRED: Production Manager must provide a rejection comment when returning a bulletin to IE.", http.StatusBadRequest)
			return
		}
		// PRD p. 12: Rejecting a CHANGE_FOR_APPROVAL releases ONLY its provisional holds and leaves the old approved plan untouched.
		if targetStatus == "CHANGE_FOR_APPROVAL" {
			nextStatus = "CHANGE_REJECTED"
		} else {
			nextStatus = "RETURNED"
		}
	case "approve":
		nextStatus = "APPROVED"
	case "propose_change":
		if parentApprovedID == "" {
			_ = tx.QueryRowContext(ctx, `
				SELECT id::text FROM operation_bulletins_v59
				WHERE tenant_id=$1 AND style_code=$2 AND po_number=$3 AND status IN ('APPROVED', 'IN_PRODUCTION')
				ORDER BY version_no DESC LIMIT 1`, tenant, styleCode, poNumber).Scan(&parentApprovedID)
		}
		nextStatus = "CHANGE_FOR_APPROVAL"
	case "in_production":
		nextStatus = "IN_PRODUCTION"
	case "complete", "release":
		nextStatus = "COMPLETED"
	case "withdraw":
		if targetStatus == "APPROVED" || targetStatus == "IN_PRODUCTION" {
			http.Error(w, "ERR_ALREADY_APPROVED: Approved bulletins cannot be withdrawn unilaterally; submit a cancellation for Production Manager approval.", http.StatusConflict)
			return
		}
		nextStatus = "WITHDRAWN"
	case "approve_cancel":
		cancelNote := strings.TrimSpace(req.CancelReason)
		if cancelNote == "" {
			cancelNote = strings.TrimSpace(req.ReviewComment)
		}
		if cancelNote == "" {
			http.Error(w, "ERR_CANCEL_REASON_REQUIRED: Production Manager must record a reason when approving bulletin cancellation.", http.StatusBadRequest)
			return
		}
		req.CancelReason = cancelNote
		nextStatus = "CANCELLED"
	}

	validFrom := parseOBValidityTimeV67(req.ValidFrom)
	validTo := parseOBValidityTimeV67(req.ValidTo)
	allowedDurMin := computeOBAllowedDurationMinutesV67(validFrom, validTo)
	orderQty := req.OrderQty
	if orderQty < 0 {
		orderQty = 0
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
				operations, summary, prepared_by,
				valid_from, valid_to, allowed_duration_minutes, order_qty,
				updated_at
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14::jsonb,$15::jsonb,$16,$17,$18,$19,$20,clock_timestamp())
			RETURNING id::text`,
			tenant, styleCode, poNumber, targetVer, nextStatus,
			strings.TrimSpace(req.Buyer), strings.TrimSpace(req.RefNo), strings.TrimSpace(req.SizeRange),
			strings.TrimSpace(req.Description), strings.TrimSpace(req.Fabric),
			req.ShiftMinutes, req.TargetEfficiencyPct, req.PlannedTargetPerDay,
			string(opsJSON), string(sumJSON), actor,
			validFrom, validTo, allowedDurMin, orderQty).Scan(&targetID); err != nil {
			http.Error(w, "Failed to save operation bulletin", http.StatusServiceUnavailable)
			return
		}
	} else {
		// Prevent PM/Approver from overwriting original prepared_by!
		prepOverride := ""
		if action == "save_draft" || action == "submit" {
			prepOverride = actor
		}
		if _, err = tx.ExecContext(ctx, `
			UPDATE operation_bulletins_v59
			SET status=$3,
			    buyer=$4, ref_no=$5, size_range=$6, description=$7, fabric=$8,
			    shift_minutes=$9, target_efficiency_pct=$10, planned_target_per_day=$11,
			    operations=$12::jsonb, summary=$13::jsonb,
			    valid_from=COALESCE($14, valid_from),
			    valid_to=COALESCE($15, valid_to),
			    allowed_duration_minutes=CASE WHEN $16 > 0 THEN $16 ELSE allowed_duration_minutes END,
			    order_qty=CASE WHEN $17 > 0 THEN $17 ELSE order_qty END,
			    prepared_by=CASE WHEN $18 <> '' THEN $18 ELSE prepared_by END,
			    updated_at=clock_timestamp()
			WHERE tenant_id=$1 AND id=$2::uuid`,
			tenant, targetID, nextStatus,
			strings.TrimSpace(req.Buyer), strings.TrimSpace(req.RefNo), strings.TrimSpace(req.SizeRange),
			strings.TrimSpace(req.Description), strings.TrimSpace(req.Fabric),
			req.ShiftMinutes, req.TargetEfficiencyPct, req.PlannedTargetPerDay,
			string(opsJSON), string(sumJSON),
			validFrom, validTo, allowedDurMin, orderQty, prepOverride); err != nil {
			http.Error(w, "Failed to update operation bulletin", http.StatusServiceUnavailable)
			return
		}
	}

	persistBulletinV70ColsTx(ctx, tx, tenant, saveFactoryID, saveLineID, targetID, parentApprovedID, req, action, nextStatus, actor)

	if action == "approve" {
		// Supersede any prior APPROVED / IN_PRODUCTION revision of the same (style_code, po_number) and release old holds immediately!
		_ = execWithSavepointV70(ctx, tx, "sp_supersede_prior_ob_v70", `
			UPDATE public.operation_bulletins_v59
			SET status='COMPLETED', released_at=clock_timestamp(), updated_at=clock_timestamp()
			WHERE tenant_id=$1 AND style_code=$2 AND po_number=$3 AND id <> $4::uuid
			  AND status IN ('APPROVED', 'IN_PRODUCTION')`,
			tenant, styleCode, poNumber, targetID)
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
		       created_at, updated_at,
		       valid_from, valid_to, COALESCE(allowed_duration_minutes, 0), COALESCE(order_qty, 0)
		FROM operation_bulletins_v59 WHERE tenant_id=$1 AND id=$2::uuid`, tenant, targetID))
	if qErr != nil {
		http.Error(w, "Failed to reload saved bulletin", http.StatusServiceUnavailable)
		return
	}
	enrichBulletinV70ColsTx(ctx, tx, tenant, &saved)
	if saved.PreparedBy != "" && saved.ReviewedBy != "" && strings.EqualFold(saved.PreparedBy, saved.ReviewedBy) {
		saved.Summary.GovernanceWarnings = append(saved.Summary.GovernanceWarnings, fmt.Sprintf("Separation-of-duties advisory: Prepared By (%s) and Manager Review (%s) are the same account.", saved.PreparedBy, saved.ReviewedBy))
	}
	// Real-time two-tier OB locking: DRAFT/MANAGER_REVIEWED -> SOFT_LOCK; APPROVED -> HARD_LOCK
	_ = syncOBLocksForBulletinV62(ctx, tx, tenant, saved, req.WindowFrom, req.WindowTo, req.MaterialLines, actor)
	// Wire each OB row's Reader ID + RFID scan mode checkboxes directly to public.rfid_readers_v67
	syncOBReadersV67(ctx, tx, tenant, saved.ID, saved.Operations)
	versions := listOBVersions(ctx, tx, tenant, saved.StyleCode, saved.PONumber)
	calMeta := req.CalendarPlan
	if len(calMeta) == 0 && len(req.WorkingCalendar) > 0 {
		calMeta = req.WorkingCalendar
	}
	if strings.TrimSpace(req.ReviewComment) != "" || len(calMeta) > 0 || len(req.LinePlans) > 0 {
		if metaErr := upsertOBV69MetaTx(ctx, tx, tenant, targetID, req.ReviewComment, calMeta, req.LinePlans); metaErr != nil {
			log.Printf("ob v69 meta persist failed (bulletin=%s): %v", targetID, metaErr)
			http.Error(w, "Failed to persist v69 metadata", http.StatusServiceUnavailable)
			return
		}
	}

	// Record immutable audit trail & dispatch PRD notifications
	auditAct := "EDIT"
	switch action {
	case "save_draft":
		if targetVer == 1 && targetStatus == "" {
			auditAct = "CREATE"
		}
	case "submit", "manager_review":
		auditAct = "SUBMIT"
		createOBNotificationTxV70(ctx, tx, tenant, saveFactoryID, OBRoleProductionManager, "", "SUBMITTED_FOR_APPROVAL", "INFO", saved.ID,
			fmt.Sprintf("Bulletin Submitted: %s (%s) v%d", saved.StyleCode, saved.BulletinCode, saved.VersionNo),
			fmt.Sprintf("Submitted by %s on line %s. Provisional resource holds active.", actor, saved.LineID))
	case "propose_change":
		auditAct = "PROPOSE_CHANGE"
		createOBNotificationTxV70(ctx, tx, tenant, saveFactoryID, OBRoleProductionManager, "", "CHANGE_PROPOSED", "WARN", saved.ID,
			fmt.Sprintf("Change Proposed: %s v%d", saved.StyleCode, saved.VersionNo),
			fmt.Sprintf("Proposed by %s; current approved bulletin remains active until approved.", actor))
	case "reject", "return_to_ie":
		auditAct = "REJECT"
		createOBNotificationTxV70(ctx, tx, tenant, saveFactoryID, OBRoleIE, saved.PreparedBy, "REJECTED_TO_IE", "WARN", saved.ID,
			fmt.Sprintf("Bulletin Returned: %s v%d", saved.StyleCode, saved.VersionNo),
			fmt.Sprintf("Returned by %s: %s", actor, req.ReviewComment))
	case "approve":
		auditAct = "APPROVE"
		createOBNotificationTxV70(ctx, tx, tenant, saveFactoryID, OBRoleIE, saved.PreparedBy, "APPROVED", "INFO", saved.ID,
			fmt.Sprintf("Bulletin Approved: %s v%d", saved.StyleCode, saved.VersionNo),
			fmt.Sprintf("Approved by %s. Firm resource blocks active.", actor))
	case "complete", "release":
		auditAct = "RELEASE"
	case "withdraw":
		auditAct = "WITHDRAW"
	case "approve_cancel":
		auditAct = "CANCEL"
	}
	appendOBAuditTrailTxV70(ctx, tx, tenant, saveFactoryID, saved.ID, "BULLETIN", saved.ID, auditAct, actor, principal.Roles,
		map[string]any{"previous_status": targetStatus},
		map[string]any{"status": saved.Status, "version_no": saved.VersionNo, "line_id": saved.LineID, "bulletin_code": saved.BulletinCode},
		nonEmptyOr(req.ReviewComment, req.ApprovalNote))

	if err = tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusOK, map[string]any{
		"bulletin":       saved,
		"versions":       versions,
		"can_approve":    canApprove && checkOBSeparationOfDutiesV70(actor, saved.PreparedBy, saved.ProposedBy, saved.Status) == nil,
		"current_actor":  actor,
		"current_roles":  principal.Roles,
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
