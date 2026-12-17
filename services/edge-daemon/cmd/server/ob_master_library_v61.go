// Author: Sunil Jain, CyberinQ LLC
// Generic 3-Layer Master Operation Library & Style-Agnostic Tech Pack -> OB Synthesis Engine (v61):
// Layer 1: Tenant-owned Master Operation Library (multi-garment, mutually-exclusive feature slots).
// Layer 2: Style-agnostic PO + Tech Pack Feature, BOM Quantity, Size Rule & CTQ Quality Extractor.
// Layer 3: Deterministic Slot-Based OB Composer (zero duplicates, zero wrong-garment ops, auto-RFID & CTQ).
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type obMasterOperation struct {
	ID                string   `json:"id,omitempty"`
	OpCode            string   `json:"op_code"`
	OpName            string   `json:"op_name"`
	GarmentFamilies   []string `json:"garment_families"`
	SectionName       string   `json:"section_name"`
	SectionStage      int      `json:"section_stage"`
	FeatureSlot       string   `json:"feature_slot,omitempty"`
	FeatureValue      string   `json:"feature_value,omitempty"`
	RequiredTags      []string `json:"required_tags,omitempty"`
	ExcludedTags      []string `json:"excluded_tags,omitempty"`
	MachineType       string   `json:"machine_type"`
	SkillGrade        string   `json:"skill_grade"`
	BaseSAM           float64  `json:"base_sam"`
	DesiredSAM        float64  `json:"desired_sam"`
	BestSAMAchieved   float64  `json:"best_sam_achieved"`
	AverageSAM        float64  `json:"average_sam"`
	PlanningSAM       float64  `json:"planning_sam"`
	FreqSource        string   `json:"freq_source"` // FIXED | BOM_BUTTON | BOM_ZIPPER | BOM_LABEL | SIZE_BELT_LOOP | POCKET_PAIR
	DefaultFreq       int      `json:"default_freq"`
	SAMScalesWithFreq bool     `json:"sam_scales_with_freq"`
	RFIDRole          string   `json:"rfid_role"` // BUNDLE | MERGE | SINGLE_PC | QC_GATE
	Notes             string   `json:"notes,omitempty"`
	Active            bool     `json:"active"`
}

type garmentSpecProfile struct {
	GarmentFamily        string            `json:"garment_family"`
	FamilyConfidence     string            `json:"family_confidence"`
	FabricHandlingFactor float64           `json:"fabric_handling_factor"`
	FabricHandlingReason string            `json:"fabric_handling_reason"`
	FeatureSlots         map[string]string `json:"feature_slots"`
	DetectedTags         []string          `json:"detected_tags"`
	BOMComponentCounts   map[string]int    `json:"bom_component_counts"`
	MaxNumericSize       int               `json:"max_numeric_size,omitempty"`
	BeltLoopCount        int               `json:"belt_loop_count,omitempty"`
	CTQQualityPoints     []string          `json:"ctq_quality_points,omitempty"`
	UnmappedFeatures     []string          `json:"unmapped_features,omitempty"`
}

// defaultMasterOperationCatalog returns the starter generic GSD-style Master Operation Library
// spanning 5 major apparel garment families + universal finishing/QC/packing operations.
// Tenants customize this table via /api/v1/ob-master-library; no buyer or style is ever hardcoded.
func defaultMasterOperationCatalog() []obMasterOperation {
	return []obMasterOperation{
		// ==================== PREP & FUSING (Stage 10) ====================
		{OpCode: "PR-FUSE-WB", OpName: "Interlining Fusing (Waistband, Fly & Small Parts)", GarmentFamilies: []string{"TROUSER_TAILORED", "DENIM_5POCKET"}, SectionName: "Prep & Fusing", SectionStage: 10, RequiredTags: []string{"FUSIBLE"}, MachineType: "FUSING", SkillGrade: "B", BaseSAM: 0.65, FreqSource: "FIXED", DefaultFreq: 1, RFIDRole: "BUNDLE", Active: true},
		{OpCode: "PR-FUSE-SH", OpName: "Collar, Stand, Cuff & Placket Interlining Fusing", GarmentFamilies: []string{"WOVEN_SHIRT", "OUTERWEAR"}, SectionName: "Prep & Fusing", SectionStage: 10, RequiredTags: []string{"FUSIBLE"}, MachineType: "FUSING", SkillGrade: "B", BaseSAM: 0.70, FreqSource: "FIXED", DefaultFreq: 1, RFIDRole: "BUNDLE", Active: true},
		{OpCode: "PR-LOOP-MK", OpName: "Belt Loop Strip Make, Cut & Press", GarmentFamilies: []string{"TROUSER_TAILORED", "DENIM_5POCKET"}, SectionName: "Prep & Fusing", SectionStage: 10, RequiredTags: []string{"BELT_LOOPS"}, MachineType: "KANSAI", SkillGrade: "B", BaseSAM: 0.75, FreqSource: "SIZE_BELT_LOOP", DefaultFreq: 7, SAMScalesWithFreq: true, RFIDRole: "BUNDLE", Active: true},
		{OpCode: "PR-PART-SRG", OpName: "Cut Panel Edge Serging (Front, Back & Fly Pieces)", GarmentFamilies: []string{"TROUSER_TAILORED"}, SectionName: "Prep & Fusing", SectionStage: 10, MachineType: "3T O/L", SkillGrade: "B", BaseSAM: 1.35, FreqSource: "FIXED", DefaultFreq: 4, RFIDRole: "BUNDLE", Active: true},

		// ==================== BACK SECTION (Stage 21) ====================
		// Slot BACK_UPPER: BACK_DART vs BACK_YOKE (mutually exclusive)
		{OpCode: "BK-DART", OpName: "Back Waist Darts Sew & Press Flat", GarmentFamilies: []string{"TROUSER_TAILORED"}, SectionName: "Back Section", SectionStage: 21, FeatureSlot: "BACK_UPPER", FeatureValue: "BACK_DART", MachineType: "SNLS", SkillGrade: "B", BaseSAM: 0.90, FreqSource: "FIXED", DefaultFreq: 2, RFIDRole: "BUNDLE", Active: true},
		{OpCode: "BK-YOKE", OpName: "Back Yoke Join & Topstitch", GarmentFamilies: []string{"DENIM_5POCKET", "WOVEN_SHIRT"}, SectionName: "Back Section", SectionStage: 21, FeatureSlot: "BACK_UPPER", FeatureValue: "BACK_YOKE", MachineType: "DNCS", SkillGrade: "B", BaseSAM: 0.95, FreqSource: "FIXED", DefaultFreq: 1, RFIDRole: "BUNDLE", Active: true},

		// Slot BACK_POCKET: WELT_POCKET vs PATCH_POCKET (mutually exclusive)
		{OpCode: "BK-WELT-APW", OpName: "Back Welt Pocket Set, Cut & Auto-Stitch", GarmentFamilies: []string{"TROUSER_TAILORED", "OUTERWEAR"}, SectionName: "Back Section", SectionStage: 21, FeatureSlot: "BACK_POCKET", FeatureValue: "WELT_POCKET", MachineType: "APW", SkillGrade: "A", BaseSAM: 1.55, FreqSource: "POCKET_PAIR", DefaultFreq: 2, SAMScalesWithFreq: true, RFIDRole: "BUNDLE", Active: true},
		{OpCode: "BK-WELT-BAG", OpName: "Back Welt Pocket Bag Close, Clean Finish & Tack", GarmentFamilies: []string{"TROUSER_TAILORED"}, SectionName: "Back Section", SectionStage: 21, FeatureSlot: "BACK_POCKET", FeatureValue: "WELT_POCKET", MachineType: "SNLS", SkillGrade: "A", BaseSAM: 2.40, FreqSource: "POCKET_PAIR", DefaultFreq: 2, SAMScalesWithFreq: true, RFIDRole: "BUNDLE", Active: true},
		{OpCode: "BK-PATCH-MK", OpName: "Back Patch Pocket Hem, Crease & Attach", GarmentFamilies: []string{"DENIM_5POCKET"}, SectionName: "Back Section", SectionStage: 21, FeatureSlot: "BACK_POCKET", FeatureValue: "PATCH_POCKET", MachineType: "DNLS", SkillGrade: "B", BaseSAM: 1.85, FreqSource: "POCKET_PAIR", DefaultFreq: 2, SAMScalesWithFreq: true, RFIDRole: "BUNDLE", Active: true},

		{OpCode: "BK-TURN-HLP", OpName: "Back Pocket Turning, Corner Clipping & Trim", GarmentFamilies: []string{"TROUSER_TAILORED"}, SectionName: "Back Section", SectionStage: 21, FeatureSlot: "BACK_POCKET", FeatureValue: "WELT_POCKET", MachineType: "HELPER", SkillGrade: "C", BaseSAM: 1.15, FreqSource: "POCKET_PAIR", DefaultFreq: 2, RFIDRole: "BUNDLE", Active: true},
		{OpCode: "BK-PRESS", OpName: "Back Darts & Welt Pocket Underpressing", GarmentFamilies: []string{"TROUSER_TAILORED"}, SectionName: "Back Section", SectionStage: 21, MachineType: "I-TABLE", SkillGrade: "B", BaseSAM: 1.05, FreqSource: "FIXED", DefaultFreq: 2, RFIDRole: "BUNDLE", Active: true},
		{OpCode: "BK-QC", OpName: "Back Section Inline Quality Inspection", GarmentFamilies: []string{"TROUSER_TAILORED", "DENIM_5POCKET"}, SectionName: "Back Section", SectionStage: 21, MachineType: "CHECKER", SkillGrade: "B", BaseSAM: 0.00, FreqSource: "FIXED", DefaultFreq: 1, RFIDRole: "QC_GATE", Active: true},

		// ==================== FRONT SECTION (Stage 22) ====================
		// Slot POCKET_BAG_SEAM: FRENCH_SEAM vs OVERLOCK_BAG (mutually exclusive)
		{OpCode: "FR-PKT-FRENCH", OpName: "Front Pocket Opening Stitch & Clean-Finish French Seam Bag", GarmentFamilies: []string{"TROUSER_TAILORED"}, SectionName: "Front Section", SectionStage: 22, FeatureSlot: "POCKET_BAG_SEAM", FeatureValue: "FRENCH_SEAM", MachineType: "SNLS", SkillGrade: "A", BaseSAM: 3.10, FreqSource: "POCKET_PAIR", DefaultFreq: 2, RFIDRole: "BUNDLE", Active: true},
		{OpCode: "FR-PKT-OL", OpName: "Front Scoop/Slant Pocket Set & Overlock Pocket Bag", GarmentFamilies: []string{"TROUSER_TAILORED", "DENIM_5POCKET"}, SectionName: "Front Section", SectionStage: 22, FeatureSlot: "POCKET_BAG_SEAM", FeatureValue: "OVERLOCK_BAG", MachineType: "4T O/L", SkillGrade: "B", BaseSAM: 2.15, FreqSource: "POCKET_PAIR", DefaultFreq: 2, RFIDRole: "BUNDLE", Active: true},
		{OpCode: "FR-COIN-PKT", OpName: "Coin / Watch Pocket Hem & Set on Front Facing", GarmentFamilies: []string{"DENIM_5POCKET"}, SectionName: "Front Section", SectionStage: 22, RequiredTags: []string{"COIN_POCKET"}, MachineType: "DNLS", SkillGrade: "B", BaseSAM: 0.85, FreqSource: "FIXED", DefaultFreq: 1, RFIDRole: "BUNDLE", Active: true},

		// Zipper Fly, French Fly & Piping
		{OpCode: "FR-FLY-ZIP", OpName: "Zipper Attach, Fly Shield & J-Stitch Topstitch", GarmentFamilies: []string{"TROUSER_TAILORED", "DENIM_5POCKET"}, SectionName: "Front Section", SectionStage: 22, RequiredTags: []string{"ZIPPER_FLY"}, MachineType: "SNLS", SkillGrade: "A", BaseSAM: 2.35, FreqSource: "BOM_ZIPPER", DefaultFreq: 1, RFIDRole: "BUNDLE", Active: true},
		{OpCode: "FR-FRENCH-FLY", OpName: "French Fly Extension Make, Pipe Left Fly & Tack", GarmentFamilies: []string{"TROUSER_TAILORED"}, SectionName: "Front Section", SectionStage: 22, RequiredTags: []string{"FRENCH_FLY"}, MachineType: "SNLS", SkillGrade: "A", BaseSAM: 1.45, FreqSource: "FIXED", DefaultFreq: 1, RFIDRole: "BUNDLE", Active: true},
		{OpCode: "FR-TURN-HLP", OpName: "Front Pocket & Fly Turning, Trimming & Marking", GarmentFamilies: []string{"TROUSER_TAILORED"}, SectionName: "Front Section", SectionStage: 22, MachineType: "HELPER", SkillGrade: "C", BaseSAM: 1.35, FreqSource: "FIXED", DefaultFreq: 2, RFIDRole: "BUNDLE", Active: true},
		{OpCode: "FR-PRESS", OpName: "Front Pocket Opening & Fly Underpressing", GarmentFamilies: []string{"TROUSER_TAILORED"}, SectionName: "Front Section", SectionStage: 22, MachineType: "I-TABLE", SkillGrade: "B", BaseSAM: 0.90, FreqSource: "FIXED", DefaultFreq: 1, RFIDRole: "BUNDLE", Active: true},
		{OpCode: "FR-QC", OpName: "Front Section Inline Quality Inspection", GarmentFamilies: []string{"TROUSER_TAILORED", "DENIM_5POCKET"}, SectionName: "Front Section", SectionStage: 22, MachineType: "CHECKER", SkillGrade: "B", BaseSAM: 0.00, FreqSource: "FIXED", DefaultFreq: 1, RFIDRole: "QC_GATE", Active: true},

		// Shirt / Knit / Outerwear Sub-Assemblies (Stages 22-26)
		{OpCode: "SH-PLACKET", OpName: "Front Placket Fold, Stitch & Chest Pocket Attach", GarmentFamilies: []string{"WOVEN_SHIRT"}, SectionName: "Front Section", SectionStage: 22, MachineType: "SNLS", SkillGrade: "B", BaseSAM: 2.10, FreqSource: "FIXED", DefaultFreq: 1, RFIDRole: "BUNDLE", Active: true},
		{OpCode: "SH-COLLAR", OpName: "Collar & Stand Run-Stitch, Turn, Press & Topstitch", GarmentFamilies: []string{"WOVEN_SHIRT"}, SectionName: "Collar & Cuff", SectionStage: 23, FeatureSlot: "COLLAR_TYPE", FeatureValue: "DRESS_COLLAR", MachineType: "SNLS", SkillGrade: "A", BaseSAM: 3.20, FreqSource: "FIXED", DefaultFreq: 1, RFIDRole: "BUNDLE", Active: true},
		{OpCode: "SH-CUFF", OpName: "Cuff Make, Turn, Press & Topstitch (Pair)", GarmentFamilies: []string{"WOVEN_SHIRT"}, SectionName: "Collar & Cuff", SectionStage: 23, MachineType: "SNLS", SkillGrade: "A", BaseSAM: 1.85, FreqSource: "FIXED", DefaultFreq: 2, RFIDRole: "BUNDLE", Active: true},
		{OpCode: "SH-SLV-PLK", OpName: "Sleeve Placket & Pleat Make (Pair)", GarmentFamilies: []string{"WOVEN_SHIRT"}, SectionName: "Sleeve Section", SectionStage: 24, MachineType: "SNLS", SkillGrade: "A", BaseSAM: 1.95, FreqSource: "FIXED", DefaultFreq: 2, RFIDRole: "BUNDLE", Active: true},
		{OpCode: "KN-NECK-RIB", OpName: "Rib Neckband Prepare & Close", GarmentFamilies: []string{"KNIT_TOP"}, SectionName: "Collar & Cuff", SectionStage: 23, FeatureSlot: "COLLAR_TYPE", FeatureValue: "RIB_CREW_NECK", MachineType: "4T O/L", SkillGrade: "B", BaseSAM: 0.55, FreqSource: "FIXED", DefaultFreq: 1, RFIDRole: "BUNDLE", Active: true},
		{OpCode: "KN-POLO-PLK", OpName: "Polo Front Placket Box & Collar Prep", GarmentFamilies: []string{"KNIT_TOP"}, SectionName: "Collar & Cuff", SectionStage: 23, FeatureSlot: "COLLAR_TYPE", FeatureValue: "POLO_PLACKET", MachineType: "SNLS", SkillGrade: "A", BaseSAM: 2.15, FreqSource: "FIXED", DefaultFreq: 1, RFIDRole: "BUNDLE", Active: true},
		{OpCode: "OW-LINING", OpName: "Lining Body & Sleeve Sub-Assembly", GarmentFamilies: []string{"OUTERWEAR"}, SectionName: "Hood & Lining", SectionStage: 26, RequiredTags: []string{"LINING"}, MachineType: "SNLS", SkillGrade: "B", BaseSAM: 3.40, FreqSource: "FIXED", DefaultFreq: 1, RFIDRole: "BUNDLE", Active: true},
		{OpCode: "OW-HOOD", OpName: "Hood Panel Join, Lining & Drawcord Casing", GarmentFamilies: []string{"OUTERWEAR"}, SectionName: "Hood & Lining", SectionStage: 26, RequiredTags: []string{"HOOD"}, MachineType: "SNLS", SkillGrade: "B", BaseSAM: 2.60, FreqSource: "FIXED", DefaultFreq: 1, RFIDRole: "BUNDLE", Active: true},

		// ==================== WAIST BAND SECTION (Stage 27) ====================
		// Slot WAISTBAND_TYPE: STRETCH_CURTAIN_WB vs STANDARD_DENIM_WB vs ELASTIC_CASING
		{OpCode: "WB-CURTAIN", OpName: "Stretch / Curtain Waistband Prepare, Chainstitch Join & Attach", GarmentFamilies: []string{"TROUSER_TAILORED"}, SectionName: "Waist Band Section", SectionStage: 27, FeatureSlot: "WAISTBAND_TYPE", FeatureValue: "STRETCH_CURTAIN_WB", MachineType: "DNCS", SkillGrade: "A", BaseSAM: 2.85, FreqSource: "FIXED", DefaultFreq: 1, RFIDRole: "BUNDLE", Active: true},
		{OpCode: "WB-ENDS-SNLS", OpName: "Waistband Extension Ends Turn, Corner Stitch & Curtain Tack", GarmentFamilies: []string{"TROUSER_TAILORED"}, SectionName: "Waist Band Section", SectionStage: 27, FeatureSlot: "WAISTBAND_TYPE", FeatureValue: "STRETCH_CURTAIN_WB", MachineType: "SNLS", SkillGrade: "A", BaseSAM: 1.75, FreqSource: "FIXED", DefaultFreq: 1, RFIDRole: "BUNDLE", Active: true},
		{OpCode: "WB-DENIM-KS", OpName: "Continuous Denim Waistband Folder Attach & End Close", GarmentFamilies: []string{"DENIM_5POCKET"}, SectionName: "Waist Band Section", SectionStage: 27, FeatureSlot: "WAISTBAND_TYPE", FeatureValue: "STANDARD_DENIM_WB", MachineType: "KANSAI", SkillGrade: "A", BaseSAM: 1.65, FreqSource: "FIXED", DefaultFreq: 1, RFIDRole: "BUNDLE", Active: true},
		{OpCode: "WB-ELASTIC", OpName: "Elasticated Waistband Close, Attach & Multi-Needle Topstitch", GarmentFamilies: []string{"TROUSER_TAILORED", "KNIT_TOP"}, SectionName: "Waist Band Section", SectionStage: 27, FeatureSlot: "WAISTBAND_TYPE", FeatureValue: "ELASTIC_CASING", MachineType: "KANSAI", SkillGrade: "B", BaseSAM: 1.50, FreqSource: "FIXED", DefaultFreq: 1, RFIDRole: "BUNDLE", Active: true},
		{OpCode: "WB-PRESS", OpName: "Waistband Seam & Extension Pressing", GarmentFamilies: []string{"TROUSER_TAILORED"}, SectionName: "Waist Band Section", SectionStage: 27, MachineType: "I-TABLE", SkillGrade: "B", BaseSAM: 0.75, FreqSource: "FIXED", DefaultFreq: 1, RFIDRole: "BUNDLE", Active: true},

		// ==================== MAIN ASSEMBLY (Stage 30) ====================
		// Trouser / Denim Joining Slots
		// Slot OUTSEAM_CONSTR: OPEN_SEAM_CHAINSTITCH vs SAFETY_5T
		{OpCode: "AS-OUT-CS", OpName: "Outseam Join (Chainstitch Open Seam + Lockstitch at Pocket)", GarmentFamilies: []string{"TROUSER_TAILORED"}, SectionName: "Assembly", SectionStage: 30, FeatureSlot: "OUTSEAM_CONSTR", FeatureValue: "OPEN_SEAM_CHAINSTITCH", MachineType: "SNCS", SkillGrade: "A", BaseSAM: 1.95, FreqSource: "FIXED", DefaultFreq: 2, RFIDRole: "MERGE", Active: true},
		{OpCode: "AS-OUT-5T", OpName: "Outseam 5-Thread Safety Stitch Join", GarmentFamilies: []string{"TROUSER_TAILORED", "DENIM_5POCKET"}, SectionName: "Assembly", SectionStage: 30, FeatureSlot: "OUTSEAM_CONSTR", FeatureValue: "SAFETY_5T", MachineType: "5T O/L", SkillGrade: "B", BaseSAM: 1.35, FreqSource: "FIXED", DefaultFreq: 2, RFIDRole: "MERGE", Active: true},

		// Slot INSEAM_CONSTR: OPEN_SEAM_CHAINSTITCH vs SAFETY_5T vs LAP_FELL_DNCS
		{OpCode: "AS-IN-CS", OpName: "Inseam Join (Single-Needle Chainstitch Open Seam)", GarmentFamilies: []string{"TROUSER_TAILORED"}, SectionName: "Assembly", SectionStage: 30, FeatureSlot: "INSEAM_CONSTR", FeatureValue: "OPEN_SEAM_CHAINSTITCH", MachineType: "SNCS", SkillGrade: "A", BaseSAM: 1.65, FreqSource: "FIXED", DefaultFreq: 2, RFIDRole: "SINGLE_PC", Active: true},
		{OpCode: "AS-IN-5T", OpName: "Inseam 5-Thread Safety Stitch Join", GarmentFamilies: []string{"TROUSER_TAILORED", "DENIM_5POCKET"}, SectionName: "Assembly", SectionStage: 30, FeatureSlot: "INSEAM_CONSTR", FeatureValue: "SAFETY_5T", MachineType: "5T O/L", SkillGrade: "B", BaseSAM: 1.25, FreqSource: "FIXED", DefaultFreq: 2, RFIDRole: "SINGLE_PC", Active: true},
		{OpCode: "AS-IN-FELL", OpName: "Inseam Feed-of-Arm Flat-Fell Double-Needle Chainstitch", GarmentFamilies: []string{"DENIM_5POCKET"}, SectionName: "Assembly", SectionStage: 30, FeatureSlot: "INSEAM_CONSTR", FeatureValue: "LAP_FELL_DNCS", MachineType: "DNCS", SkillGrade: "A", BaseSAM: 1.55, FreqSource: "FIXED", DefaultFreq: 2, RFIDRole: "SINGLE_PC", Active: true},

		// Back Rise & Seat Seam
		{OpCode: "AS-RISE-2CS", OpName: "Back Rise Join (2-Row Tandem Chainstitch Seat Seam)", GarmentFamilies: []string{"TROUSER_TAILORED"}, SectionName: "Assembly", SectionStage: 30, MachineType: "SNCS", SkillGrade: "A", BaseSAM: 1.15, FreqSource: "FIXED", DefaultFreq: 2, RFIDRole: "SINGLE_PC", Active: true},
		{OpCode: "AS-RISE-DN", OpName: "Back Rise / Seat Seam Double-Needle Chainstitch", GarmentFamilies: []string{"DENIM_5POCKET"}, SectionName: "Assembly", SectionStage: 30, MachineType: "DNCS", SkillGrade: "A", BaseSAM: 0.95, FreqSource: "FIXED", DefaultFreq: 1, RFIDRole: "SINGLE_PC", Active: true},

		// Open-Seam Underpressing (Inseam, Outseam, Back Rise)
		{OpCode: "AS-OPEN-PRS", OpName: "Open-Seam Underpressing (Side Seam, Inseam & Back Rise)", GarmentFamilies: []string{"TROUSER_TAILORED"}, SectionName: "Assembly", SectionStage: 30, RequiredTags: []string{"OPEN_SEAM_PRESS"}, MachineType: "I-TABLE", SkillGrade: "B", BaseSAM: 1.35, FreqSource: "FIXED", DefaultFreq: 1, RFIDRole: "SINGLE_PC", Active: true},

		// Belt Loop Attach & Tack (Size-Rule Driven: 7 regular vs 9 extended!)
		{OpCode: "AS-LOOPS-BTK", OpName: "Belt Loop Positioning, Attach & Top/Bottom Bartacks", GarmentFamilies: []string{"TROUSER_TAILORED", "DENIM_5POCKET"}, SectionName: "Assembly", SectionStage: 30, RequiredTags: []string{"BELT_LOOPS"}, MachineType: "BARTACK", SkillGrade: "B", BaseSAM: 1.55, FreqSource: "SIZE_BELT_LOOP", DefaultFreq: 7, SAMScalesWithFreq: true, RFIDRole: "SINGLE_PC", Active: true},
		{OpCode: "AS-STRESS-BTK", OpName: "Pocket Corner, Fly Base & Stress-Point Bartacks", GarmentFamilies: []string{"TROUSER_TAILORED", "DENIM_5POCKET"}, SectionName: "Assembly", SectionStage: 30, MachineType: "BARTACK", SkillGrade: "B", BaseSAM: 0.85, FreqSource: "FIXED", DefaultFreq: 6, RFIDRole: "SINGLE_PC", Active: true},

		// Slot BOTTOM_HEM: BLIND_HEM vs LOCKSTITCH_HEM vs CHAINSTITCH_HEM vs COVERSTITCH_HEM
		{OpCode: "AS-HEM-BLIND", OpName: "Bottom Leg Hem Blindstitch (Serge + Blind Hem)", GarmentFamilies: []string{"TROUSER_TAILORED"}, SectionName: "Assembly", SectionStage: 30, FeatureSlot: "BOTTOM_HEM", FeatureValue: "BLIND_HEM", MachineType: "BLIND STITCH", SkillGrade: "B", BaseSAM: 1.15, FreqSource: "FIXED", DefaultFreq: 2, RFIDRole: "SINGLE_PC", Active: true},
		{OpCode: "AS-HEM-LS", OpName: "Bottom Hem Single-Needle Lockstitch Fold", GarmentFamilies: []string{"TROUSER_TAILORED", "WOVEN_SHIRT", "OUTERWEAR"}, SectionName: "Assembly", SectionStage: 30, FeatureSlot: "BOTTOM_HEM", FeatureValue: "LOCKSTITCH_HEM", MachineType: "SNLS", SkillGrade: "B", BaseSAM: 0.95, FreqSource: "FIXED", DefaultFreq: 2, RFIDRole: "SINGLE_PC", Active: true},
		{OpCode: "AS-HEM-CS", OpName: "Bottom Leg Hem Chainstitch Folder", GarmentFamilies: []string{"DENIM_5POCKET"}, SectionName: "Assembly", SectionStage: 30, FeatureSlot: "BOTTOM_HEM", FeatureValue: "CHAINSTITCH_HEM", MachineType: "SNCS", SkillGrade: "B", BaseSAM: 0.85, FreqSource: "FIXED", DefaultFreq: 2, RFIDRole: "SINGLE_PC", Active: true},
		{OpCode: "AS-HEM-FL", OpName: "Bottom & Sleeve Coverstitch Hemming (Flatlock)", GarmentFamilies: []string{"KNIT_TOP"}, SectionName: "Assembly", SectionStage: 30, FeatureSlot: "BOTTOM_HEM", FeatureValue: "COVERSTITCH_HEM", MachineType: "4T F/L", SkillGrade: "B", BaseSAM: 1.10, FreqSource: "FIXED", DefaultFreq: 3, RFIDRole: "SINGLE_PC", Active: true},

		// Slot BUTTONHOLE_TYPE: KEYHOLE_PLUS_STRAIGHT vs STRAIGHT_BH
		{OpCode: "AS-BH-KEY", OpName: "Waistband Keyhole Buttonhole (Front Closure)", GarmentFamilies: []string{"TROUSER_TAILORED", "DENIM_5POCKET", "OUTERWEAR"}, SectionName: "Assembly", SectionStage: 30, FeatureSlot: "BUTTONHOLE_TYPE", FeatureValue: "KEYHOLE_PLUS_STRAIGHT", MachineType: "KEY HOLE", SkillGrade: "B", BaseSAM: 0.35, FreqSource: "FIXED", DefaultFreq: 1, RFIDRole: "SINGLE_PC", Active: true},
		{OpCode: "AS-BH-STR-TR", OpName: "Straight Buttonholes (French Fly & Back Welt Pockets)", GarmentFamilies: []string{"TROUSER_TAILORED"}, SectionName: "Assembly", SectionStage: 30, FeatureSlot: "BUTTONHOLE_TYPE", FeatureValue: "KEYHOLE_PLUS_STRAIGHT", MachineType: "BUTTON HOLE", SkillGrade: "B", BaseSAM: 0.65, FreqSource: "BOM_BUTTON_AUX", DefaultFreq: 3, SAMScalesWithFreq: true, RFIDRole: "SINGLE_PC", Active: true},
		{OpCode: "AS-BH-STR", OpName: "Straight Buttonholes (Front Placket, Collar & Cuffs)", GarmentFamilies: []string{"WOVEN_SHIRT", "KNIT_TOP"}, SectionName: "Assembly", SectionStage: 30, FeatureSlot: "BUTTONHOLE_TYPE", FeatureValue: "STRAIGHT_BH", MachineType: "BUTTON HOLE", SkillGrade: "B", BaseSAM: 0.95, FreqSource: "BOM_BUTTON", DefaultFreq: 7, SAMScalesWithFreq: true, RFIDRole: "SINGLE_PC", Active: true},

		// Slot BUTTON_HARDWARE: FOUR_HOLE_BUTTON vs SHANK_BUTTON (mutually exclusive!)
		{OpCode: "AS-BTN-4H", OpName: "4-Hole Button Attach (X-Lock / Wrapped Stitch)", GarmentFamilies: []string{"TROUSER_TAILORED", "WOVEN_SHIRT", "KNIT_TOP", "OUTERWEAR"}, SectionName: "Assembly", SectionStage: 30, FeatureSlot: "BUTTON_HARDWARE", FeatureValue: "FOUR_HOLE_BUTTON", MachineType: "BUTTON STITCH", SkillGrade: "B", BaseSAM: 0.90, FreqSource: "BOM_BUTTON", DefaultFreq: 4, SAMScalesWithFreq: true, RFIDRole: "SINGLE_PC", Active: true},
		{OpCode: "AS-BTN-SHANK", OpName: "Metal Tack / Shank Button & Rivet Press Attach", GarmentFamilies: []string{"DENIM_5POCKET", "OUTERWEAR"}, SectionName: "Assembly", SectionStage: 30, FeatureSlot: "BUTTON_HARDWARE", FeatureValue: "SHANK_BUTTON", MachineType: "SNAP", SkillGrade: "B", BaseSAM: 0.55, FreqSource: "BOM_BUTTON", DefaultFreq: 1, SAMScalesWithFreq: true, RFIDRole: "SINGLE_PC", Active: true},

		// Shirt / Knit / Outerwear Main Assembly Ops
		{OpCode: "SH-AS-BODY", OpName: "Shoulder Join, Sleeve Set & Side Seam Feed-of-Arm", GarmentFamilies: []string{"WOVEN_SHIRT"}, SectionName: "Assembly", SectionStage: 30, MachineType: "DNCS", SkillGrade: "A", BaseSAM: 3.60, FreqSource: "FIXED", DefaultFreq: 1, RFIDRole: "MERGE", Active: true},
		{OpCode: "SH-AS-COL-CUF", OpName: "Collar & Cuff Attachment and Final Topstitch", GarmentFamilies: []string{"WOVEN_SHIRT"}, SectionName: "Assembly", SectionStage: 30, MachineType: "SNLS", SkillGrade: "A", BaseSAM: 2.95, FreqSource: "FIXED", DefaultFreq: 1, RFIDRole: "SINGLE_PC", Active: true},
		{OpCode: "KN-AS-SHLD-SLV", OpName: "Shoulder Join (Tape), Neckband Attach & Sleeve Set", GarmentFamilies: []string{"KNIT_TOP"}, SectionName: "Assembly", SectionStage: 30, MachineType: "4T O/L", SkillGrade: "B", BaseSAM: 2.10, FreqSource: "FIXED", DefaultFreq: 1, RFIDRole: "MERGE", Active: true},
		{OpCode: "KN-AS-SIDE", OpName: "Side Seam Close & Armhole Topstitch", GarmentFamilies: []string{"KNIT_TOP"}, SectionName: "Assembly", SectionStage: 30, MachineType: "4T O/L", SkillGrade: "B", BaseSAM: 1.15, FreqSource: "FIXED", DefaultFreq: 2, RFIDRole: "SINGLE_PC", Active: true},
		{OpCode: "OW-AS-ZIP-BAG", OpName: "Center Front Separating Zipper, Lining Bagging & Edge Topstitch", GarmentFamilies: []string{"OUTERWEAR"}, SectionName: "Assembly", SectionStage: 30, MachineType: "SNLS", SkillGrade: "A", BaseSAM: 5.40, FreqSource: "BOM_ZIPPER", DefaultFreq: 1, RFIDRole: "MERGE", Active: true},

		// Labels (Universal across all garments)
		{OpCode: "AS-LABELS", OpName: "Main Brand Label, Size Tab & Care/Origin Label Attach", GarmentFamilies: []string{"ALL"}, SectionName: "Assembly", SectionStage: 30, MachineType: "SNLS", SkillGrade: "C", BaseSAM: 0.85, FreqSource: "BOM_LABEL", DefaultFreq: 2, RFIDRole: "SINGLE_PC", Active: true},

		// ==================== QUALITY & PRESSING (Stage 40) ====================
		{OpCode: "QP-TRIM", OpName: "Loose Thread Trimming, Whisker Clean & Garment Turn", GarmentFamilies: []string{"ALL"}, SectionName: "Quality & Pressing", SectionStage: 40, MachineType: "HELPER", SkillGrade: "C", BaseSAM: 1.65, FreqSource: "FIXED", DefaultFreq: 1, RFIDRole: "SINGLE_PC", Active: true},
		{OpCode: "QP-END-QC", OpName: "End-Line Measurement, Spec & Workmanship Quality Audit", GarmentFamilies: []string{"ALL"}, SectionName: "Quality & Pressing", SectionStage: 40, MachineType: "CHECKER", SkillGrade: "A", BaseSAM: 0.00, FreqSource: "FIXED", DefaultFreq: 1, RFIDRole: "QC_GATE", Active: true},
		{OpCode: "QP-PRESS", OpName: "Final Garment Steam Pressing & Crease Set", GarmentFamilies: []string{"ALL"}, SectionName: "Quality & Pressing", SectionStage: 40, MachineType: "I-TABLE", SkillGrade: "B", BaseSAM: 1.50, FreqSource: "FIXED", DefaultFreq: 1, RFIDRole: "SINGLE_PC", Active: true},

		// ==================== FINISHING & PACKING (Stage 50) ====================
		{OpCode: "FN-TAGS", OpName: "Hangtags, Pocket Flasher, Joker Tag & Price Ticket Attach", GarmentFamilies: []string{"ALL"}, SectionName: "Finishing & Packing", SectionStage: 50, MachineType: "HELPER", SkillGrade: "C", BaseSAM: 0.75, FreqSource: "FIXED", DefaultFreq: 3, RFIDRole: "SINGLE_PC", Active: true},
		{OpCode: "FN-PREPACK", OpName: "Garment Fold, Blister/Poly Pack & Assorted Prepack Master Carton", GarmentFamilies: []string{"ALL"}, SectionName: "Finishing & Packing", SectionStage: 50, FeatureSlot: "PACKING_MODE", FeatureValue: "ASSORTED_PREPACK", MachineType: "HELPER", SkillGrade: "C", BaseSAM: 1.15, FreqSource: "FIXED", DefaultFreq: 1, RFIDRole: "SINGLE_PC", Active: true},
		{OpCode: "FN-SOLID-PACK", OpName: "Garment Fold, Polybag & Solid-Size Carton Packing", GarmentFamilies: []string{"ALL"}, SectionName: "Finishing & Packing", SectionStage: 50, FeatureSlot: "PACKING_MODE", FeatureValue: "SOLID_PACK", MachineType: "HELPER", SkillGrade: "C", BaseSAM: 0.90, FreqSource: "FIXED", DefaultFreq: 1, RFIDRole: "SINGLE_PC", Active: true},
		{OpCode: "FN-PACK-QC", OpName: "Pre-Shipment Carton Ratio, Barcode & Packing Verification", GarmentFamilies: []string{"ALL"}, SectionName: "Finishing & Packing", SectionStage: 50, MachineType: "CHECKER", SkillGrade: "A", BaseSAM: 0.00, FreqSource: "FIXED", DefaultFreq: 1, RFIDRole: "QC_GATE", Active: true},
	}
}

var (
	reNumericSize   = regexp.MustCompile(`\b([2-6][0-9])\b`)
	reLoopRule      = regexp.MustCompile(`(?i)([0-9]{1,2})\s*(?:belt\s*)?loops?[^.\n]{0,60}?([0-9]{1,2})\s*(?:belt\s*)?loops?`)
	reLoopThreshold = regexp.MustCompile(`(?i)(?:waist|size|extended|above|over|>=?)\s*([3-6][0-9])`)
	reGSMVal        = regexp.MustCompile(`(?i)\b([0-9]{2,3})\s*(?:GSM|G/M2)\b`)
	reBtnQty        = regexp.MustCompile(`(?i)\b([1-9][0-9]?)\s*(?:x\s*)?(?:pcs?\s*)?(?:buttons?|4-?hole\s*buttons?)`)
)

// extractGarmentSpecProfile analyzes ANY PO + Tech Pack + SKU matrix + BOM hints generically
// to classify garment family, compute fabric handling factor, resolve mutually exclusive
// construction slots, extract BOM counts, evaluate size rules, and capture CTQ quality points.
func extractGarmentSpecProfile(opts []buyerOrderOption, techHints []buyerBOMHint, po, bom buyerSource) garmentSpecProfile {
	poText := joinSegmentText(po.Segments)
	bomText := joinSegmentText(bom.Segments)
	descText := ""
	fabricText := ""
	packingMode := ""
	pcsPerCtn := 0
	maxSize := 0

	if len(opts) > 0 {
		opt := opts[0]
		if opt.Details != nil {
			descText = opt.Details.ItemDesc
			fabricText = strings.Join([]string{opt.Details.FabricSpec, opt.Details.FabricContent, opt.Details.FabricWeightGSM}, " ")
			packingMode = opt.Details.PackingMode
			pcsPerCtn = opt.Details.PcsPerCarton
		}
		for _, sk := range opt.SKUs {
			if m := reNumericSize.FindStringSubmatch(sk.Size); len(m) > 1 {
				if n, err := strconv.Atoi(m[1]); err == nil && n > maxSize && n <= 68 {
					maxSize = n
				}
			}
		}
	}

	combined := strings.ToUpper(strings.Join([]string{descText, fabricText, poText, bomText}, "\n"))
	bomUpper := strings.ToUpper(bomText)

	// 1. Classify Garment Family via generic weighted cues
	scores := map[string]int{
		"TROUSER_TAILORED": 0,
		"DENIM_5POCKET":    0,
		"WOVEN_SHIRT":      0,
		"KNIT_TOP":         0,
		"OUTERWEAR":        0,
	}
	addScore := func(fam string, pts int, needles ...string) {
		for _, n := range needles {
			if strings.Contains(combined, n) {
				scores[fam] += pts
			}
		}
	}
	addScore("TROUSER_TAILORED", 4, "TROUSER", "SLIM FF", "FLAT FRONT", "PLEATED PANT", "DRESS PANT", "CHINO", "TWILL PANT", "STRETCH TWILL")
	addScore("TROUSER_TAILORED", 3, "WELT POCKET", "FRENCH FLY", "BLINDSTITCH", "BLIND HEM", "WAISTBAND", "INSEAM", "OUTSEAM", "BELT LOOP", "BACK DART", "BOTTOMS")
	addScore("DENIM_5POCKET", 5, "5-POCKET", "FIVE POCKET", "DENIM JEAN", "JEANS", "BACK YOKE", "COIN POCKET", "SHANK BUTTON", "RIVET")
	addScore("DENIM_5POCKET", 2, "INDIGO", "DENIM", "LAP FELL", "FLAT FELL")
	addScore("WOVEN_SHIRT", 5, "DRESS SHIRT", "WOVEN SHIRT", "BUTTON DOWN", "OXFORD SHIRT", "POPLIN SHIRT")
	addScore("WOVEN_SHIRT", 3, "COLLAR STAND", "CUFF", "SLEEVE PLACKET", "FRONT PLACKET", "SHIRTTAIL")
	addScore("KNIT_TOP", 5, "T-SHIRT", "TEE SHIRT", "POLO SHIRT", "JERSEY TEE", "CREW NECK", "HENLEY", "KNIT TOP")
	addScore("KNIT_TOP", 3, "RIB NECKBAND", "COVERSTITCH", "SINGLE JERSEY", "PIQUE", "INTERLOCK KNIT")
	addScore("OUTERWEAR", 5, "JACKET", "PARKA", "WINDBREAKER", "HOODIE", "BOMBER", "ANORAK", "COAT")
	addScore("OUTERWEAR", 3, "SEPARATING ZIPPER", "QUILTED LINING", "STORM FLAP", "DRAWCORD HOOD")

	family := "GENERIC"
	bestScore := 0
	for _, f := range []string{"TROUSER_TAILORED", "DENIM_5POCKET", "WOVEN_SHIRT", "KNIT_TOP", "OUTERWEAR"} {
		if scores[f] > bestScore {
			bestScore = scores[f]
			family = f
		}
	}
	conf := "LOW"
	if bestScore >= 10 {
		conf = "HIGH"
	} else if bestScore >= 5 {
		conf = "MEDIUM"
	}

	// 2. Compute Generic Fabric Handling Multiplier (1.00 - 1.25)
	factor := 1.00
	reasons := []string{}
	if strings.Contains(combined, "STRETCH") || strings.Contains(combined, "ELASTANE") || strings.Contains(combined, "SPANDEX") || strings.Contains(combined, "LYCRA") {
		factor += 0.06
		reasons = append(reasons, "stretch/elastane +6%")
	}
	if strings.Contains(combined, "SILK") || strings.Contains(combined, "SATIN") || strings.Contains(combined, "CHIFFON") || strings.Contains(combined, "RAYON") {
		factor += 0.12
		reasons = append(reasons, "slippery/drape +12%")
	}
	if m := reGSMVal.FindStringSubmatch(combined); len(m) > 1 {
		if gsm, err := strconv.Atoi(m[1]); err == nil {
			if gsm >= 300 {
				factor += 0.08
				reasons = append(reasons, fmt.Sprintf("heavyweight %d GSM +8%%", gsm))
			} else if gsm > 0 && gsm < 120 {
				factor += 0.06
				reasons = append(reasons, fmt.Sprintf("lightweight %d GSM +6%%", gsm))
			}
		}
	}
	if factor > 1.25 {
		factor = 1.25
	}
	factor = roundTo2(factor)
	factorReason := "standard handling (1.00×)"
	if len(reasons) > 0 {
		factorReason = strings.Join(reasons, ", ")
	}

	// 3. Resolve Mutually-Exclusive Feature Slots (eliminates duplicates & wrong-garment ops)
	slots := map[string]string{}
	tags := map[string]bool{}

	// Back upper construction
	if family == "DENIM_5POCKET" || family == "WOVEN_SHIRT" || (strings.Contains(bomUpper, "YOKE") && !strings.Contains(bomUpper, "DART")) {
		slots["BACK_UPPER"] = "BACK_YOKE"
	} else if family == "TROUSER_TAILORED" || strings.Contains(bomUpper, "DART") {
		slots["BACK_UPPER"] = "BACK_DART"
	}

	// Back pocket
	if strings.Contains(bomUpper, "WELT") || family == "TROUSER_TAILORED" {
		slots["BACK_POCKET"] = "WELT_POCKET"
	} else if strings.Contains(bomUpper, "PATCH POCKET") || family == "DENIM_5POCKET" {
		slots["BACK_POCKET"] = "PATCH_POCKET"
	}

	// Pocket bag seam
	if strings.Contains(bomUpper, "FRENCH SEAM") || strings.Contains(bomUpper, "CLEAN FINISH") {
		slots["POCKET_BAG_SEAM"] = "FRENCH_SEAM"
	} else if family == "TROUSER_TAILORED" || family == "DENIM_5POCKET" {
		slots["POCKET_BAG_SEAM"] = "OVERLOCK_BAG"
	}

	// Outseam & Inseam construction
	if strings.Contains(bomUpper, "OPEN SEAM") || (strings.Contains(bomUpper, "SERGE") && strings.Contains(bomUpper, "CHAINSTITCH")) {
		slots["OUTSEAM_CONSTR"] = "OPEN_SEAM_CHAINSTITCH"
		slots["INSEAM_CONSTR"] = "OPEN_SEAM_CHAINSTITCH"
		tags["OPEN_SEAM_PRESS"] = true
	} else if family == "DENIM_5POCKET" {
		slots["OUTSEAM_CONSTR"] = "SAFETY_5T"
		slots["INSEAM_CONSTR"] = "LAP_FELL_DNCS"
	} else if family == "TROUSER_TAILORED" {
		slots["OUTSEAM_CONSTR"] = "SAFETY_5T"
		slots["INSEAM_CONSTR"] = "SAFETY_5T"
	}

	// Waistband
	if family == "TROUSER_TAILORED" {
		if strings.Contains(bomUpper, "ELASTIC") && !strings.Contains(bomUpper, "CURTAIN") && !strings.Contains(bomUpper, "STRETCH WAISTBAND") {
			slots["WAISTBAND_TYPE"] = "ELASTIC_CASING"
		} else {
			slots["WAISTBAND_TYPE"] = "STRETCH_CURTAIN_WB"
		}
	} else if family == "DENIM_5POCKET" {
		slots["WAISTBAND_TYPE"] = "STANDARD_DENIM_WB"
	}

	// Bottom Hem
	if strings.Contains(bomUpper, "BLINDSTITCH") || strings.Contains(bomUpper, "BLIND HEM") || strings.Contains(bomUpper, "BLIND STITCH") {
		slots["BOTTOM_HEM"] = "BLIND_HEM"
	} else if family == "KNIT_TOP" || strings.Contains(bomUpper, "COVERSTITCH") || strings.Contains(bomUpper, "FLATLOCK") {
		slots["BOTTOM_HEM"] = "COVERSTITCH_HEM"
	} else if family == "DENIM_5POCKET" {
		slots["BOTTOM_HEM"] = "CHAINSTITCH_HEM"
	} else {
		slots["BOTTOM_HEM"] = "LOCKSTITCH_HEM"
	}

	// Button Hardware & Buttonholes
	if strings.Contains(bomUpper, "SHANK") || strings.Contains(bomUpper, "TACK BUTTON") || (family == "DENIM_5POCKET" && !strings.Contains(bomUpper, "4-HOLE") && !strings.Contains(bomUpper, "4 HOLE")) {
		slots["BUTTON_HARDWARE"] = "SHANK_BUTTON"
	} else if strings.Contains(combined, "BUTTON") || family == "TROUSER_TAILORED" || family == "WOVEN_SHIRT" {
		slots["BUTTON_HARDWARE"] = "FOUR_HOLE_BUTTON"
	}
	if family == "TROUSER_TAILORED" || family == "DENIM_5POCKET" || strings.Contains(bomUpper, "KEYHOLE") || strings.Contains(bomUpper, "KEY HOLE") {
		slots["BUTTONHOLE_TYPE"] = "KEYHOLE_PLUS_STRAIGHT"
	} else if family == "WOVEN_SHIRT" || strings.Contains(bomUpper, "BUTTONHOLE") {
		slots["BUTTONHOLE_TYPE"] = "STRAIGHT_BH"
	}

	// Collar for shirts / knits
	if family == "WOVEN_SHIRT" {
		slots["COLLAR_TYPE"] = "DRESS_COLLAR"
	} else if family == "KNIT_TOP" {
		if strings.Contains(combined, "POLO") || strings.Contains(bomUpper, "PLACKET") {
			slots["COLLAR_TYPE"] = "POLO_PLACKET"
		} else {
			slots["COLLAR_TYPE"] = "RIB_CREW_NECK"
		}
	}

	// Packing mode
	if packingMode == "ASSORTED_PREPACK" || strings.Contains(combined, "PREPACK") || strings.Contains(combined, "BLISTER PACK") {
		slots["PACKING_MODE"] = "ASSORTED_PREPACK"
	} else {
		slots["PACKING_MODE"] = "SOLID_PACK"
	}

	// Positive construction tags
	if strings.Contains(combined, "FUSIBLE") || strings.Contains(combined, "INTERLINING") || family == "TROUSER_TAILORED" || family == "WOVEN_SHIRT" {
		tags["FUSIBLE"] = true
	}
	if strings.Contains(combined, "ZIPPER") || strings.Contains(combined, "FLY") {
		tags["ZIPPER_FLY"] = true
	}
	if strings.Contains(bomUpper, "FRENCH FLY") || strings.Contains(bomUpper, "EXTENSION") || (family == "TROUSER_TAILORED" && strings.Contains(bomUpper, "PIPING")) {
		tags["FRENCH_FLY"] = true
	}
	if strings.Contains(combined, "BELT LOOP") || strings.Contains(combined, "LOOPS") || family == "TROUSER_TAILORED" || family == "DENIM_5POCKET" {
		tags["BELT_LOOPS"] = true
	}
	if strings.Contains(bomUpper, "COIN POCKET") || strings.Contains(bomUpper, "WATCH POCKET") {
		tags["COIN_POCKET"] = true
	}
	if strings.Contains(bomUpper, "LINING") {
		tags["LINING"] = true
	}
	if strings.Contains(bomUpper, "HOOD") {
		tags["HOOD"] = true
	}
	if strings.Contains(bomUpper, "PRESS OPEN") || strings.Contains(bomUpper, "UNDERPRESS") || strings.Contains(bomUpper, "OPEN SEAM") {
		tags["OPEN_SEAM_PRESS"] = true
	}

	// 4. Generic BOM Component Counts
	bomCounts := map[string]int{
		"buttons":        0,
		"zippers":        0,
		"labels_tags":    0,
		"pcs_per_carton": pcsPerCtn,
	}
	for _, h := range techHints {
		desc := strings.ToUpper(h.Component + " " + h.MaterialLabel + " " + h.Category + " " + h.Placement)
		qty := 1
		if q, err := strconv.ParseFloat(strings.TrimSpace(h.RawQuantity), 64); err == nil && q >= 1 && q <= 20 {
			qty = int(math.Round(q))
		}
		switch {
		case strings.Contains(desc, "BUTTON") && !strings.Contains(desc, "THREAD"):
			bomCounts["buttons"] += qty
		case strings.Contains(desc, "ZIPPER"):
			bomCounts["zippers"] += qty
		case strings.Contains(desc, "LABEL") || strings.Contains(desc, "TAG") || strings.Contains(desc, "FLASHER") || strings.Contains(desc, "TICKET"):
			bomCounts["labels_tags"]++
		}
	}
	if bomCounts["buttons"] == 0 {
		if m := reBtnQty.FindStringSubmatch(bomText); len(m) > 1 {
			if n, err := strconv.Atoi(m[1]); err == nil && n >= 1 && n <= 20 {
				bomCounts["buttons"] = n
			}
		}
	}
	if bomCounts["buttons"] == 0 && slots["BUTTON_HARDWARE"] == "FOUR_HOLE_BUTTON" {
		switch family {
		case "TROUSER_TAILORED":
			if tags["FRENCH_FLY"] {
				bomCounts["buttons"] = 4 // 1 front closure + 1 French fly + 2 back welt pockets
			} else {
				bomCounts["buttons"] = 3
			}
		case "WOVEN_SHIRT":
			bomCounts["buttons"] = 8
		default:
			bomCounts["buttons"] = 2
		}
	}
	if bomCounts["zippers"] == 0 && tags["ZIPPER_FLY"] {
		bomCounts["zippers"] = 1
	}
	if bomCounts["labels_tags"] < 2 {
		bomCounts["labels_tags"] = 2
	}

	// 5. Generic Size-Conditional Rule Evaluation (e.g., 7 vs 9 belt loops by PO max waist)
	beltLoops := 0
	if tags["BELT_LOOPS"] {
		beltLoops = 7
		if family == "DENIM_5POCKET" {
			beltLoops = 5
		}
		if m := reLoopRule.FindStringSubmatch(bomText); len(m) > 2 {
			regN, _ := strconv.Atoi(m[1])
			extN, _ := strconv.Atoi(m[2])
			if regN > extN {
				regN, extN = extN, regN
			}
			thresh := 48
			if tm := reLoopThreshold.FindStringSubmatch(bomText); len(tm) > 1 {
				if v, err := strconv.Atoi(tm[1]); err == nil && v >= 36 && v <= 60 {
					thresh = v
				}
			}
			if regN > 0 {
				beltLoops = regN
			}
			if maxSize >= thresh && extN > 0 {
				beltLoops = extN
			}
		}
	}

	// 6. Generic CTQ Quality Point Extraction from Tech Pack workmanship / sample eval comments
	ctqSet := map[string]bool{}
	ctqList := []string{}
	addCTQ := func(msg string) {
		k := strings.ToLower(strings.TrimSpace(msg))
		if k == "" || ctqSet[k] || len(ctqList) >= 6 {
			return
		}
		ctqSet[k] = true
		ctqList = append(ctqList, strings.TrimSpace(msg))
	}
	if strings.Contains(bomUpper, "TRIM ALL THREAD") || strings.Contains(bomUpper, "LOOSE THREAD") || strings.Contains(bomUpper, "THREAD END") {
		addCTQ("Trim all loose threads cleanly before pressing")
	}
	if strings.Contains(bomUpper, "PRESS OPEN") || strings.Contains(bomUpper, "PRESS SEAM") || strings.Contains(bomUpper, "PRESS FLAT") {
		addCTQ("Verify open seams pressed flat with zero bubbling/shine")
	}
	if strings.Contains(bomUpper, "SHADE BAND") || strings.Contains(bomUpper, "SHADE LOT") {
		addCTQ("Verify lot shade-band match across panels & trims")
	}
	if strings.Contains(bomUpper, "OUT OF TOL") || strings.Contains(bomUpper, "APPROVED WITH CORRECTION") || strings.Contains(bomUpper, "REVISE") {
		// Extract commonly flagged measurement areas mentioned near sample comments
		measKeywords := []string{"WAIST", "THIGH", "KNEE", "BACK RISE", "FRONT RISE", "INSEAM", "BELT LOOP", "CHEST", "SHOULDER", "SLEEVE LENGTH", "HEM"}
		flagged := []string{}
		for _, mk := range measKeywords {
			if strings.Contains(bomUpper, mk) && len(flagged) < 5 {
				flagged = append(flagged, mk)
			}
		}
		if len(flagged) > 0 {
			addCTQ("PP sample tolerance watch: " + strings.Join(flagged, ", "))
		}
	}
	if strings.Contains(combined, "NO BROKEN PREPACK") {
		addCTQ("Zero broken prepacks; verify exact carton size ratio")
	}

	tagList := make([]string, 0, len(tags))
	for t := range tags {
		tagList = append(tagList, t)
	}
	sort.Strings(tagList)

	return garmentSpecProfile{
		GarmentFamily:        family,
		FamilyConfidence:     conf,
		FabricHandlingFactor: factor,
		FabricHandlingReason: factorReason,
		FeatureSlots:         slots,
		DetectedTags:         tagList,
		BOMComponentCounts:   bomCounts,
		MaxNumericSize:       maxSize,
		BeltLoopCount:        beltLoops,
		CTQQualityPoints:     ctqList,
		UnmappedFeatures:     []string{},
	}
}

func stringSliceContainsFold(list []string, needle string) bool {
	for _, s := range list {
		if strings.EqualFold(strings.TrimSpace(s), needle) {
			return true
		}
	}
	return false
}

// synthesizeOBFromSpecProfile deterministically composes a clean, non-duplicated,
// stage-ordered Draft OB from the factory's Master Operation Library + extracted Spec Profile.
func synthesizeOBFromSpecProfile(
	catalog []obMasterOperation,
	profile *garmentSpecProfile,
) []buyerPreOBHint {
	if profile == nil {
		return []buyerPreOBHint{}
	}
	tagSet := map[string]bool{}
	for _, t := range profile.DetectedTags {
		tagSet[strings.ToUpper(t)] = true
	}

	matchedSlots := map[string]bool{}
	selected := []obMasterOperation{}

	for _, op := range catalog {
		if !op.Active {
			continue
		}
		// Match garment family (or ALL universal ops)
		famMatch := stringSliceContainsFold(op.GarmentFamilies, "ALL") ||
			stringSliceContainsFold(op.GarmentFamilies, profile.GarmentFamily)
		if !famMatch {
			continue
		}
		// Enforce mutually-exclusive feature slot match
		if op.FeatureSlot != "" {
			wantVal := profile.FeatureSlots[op.FeatureSlot]
			if wantVal == "" || !strings.EqualFold(wantVal, op.FeatureValue) {
				continue
			}
			matchedSlots[op.FeatureSlot] = true
		}
		// Check required tags
		reqOK := true
		for _, rt := range op.RequiredTags {
			if !tagSet[strings.ToUpper(rt)] {
				reqOK = false
				break
			}
		}
		if !reqOK {
			continue
		}
		// Check excluded tags
		exclHit := false
		for _, et := range op.ExcludedTags {
			if tagSet[strings.ToUpper(et)] {
				exclHit = true
				break
			}
		}
		if exclHit {
			continue
		}
		selected = append(selected, op)
	}

	// Detect any resolved Tech Pack feature slot that had no matching operation in the Master Library
	for slot, val := range profile.FeatureSlots {
		if !matchedSlots[slot] {
			profile.UnmappedFeatures = append(profile.UnmappedFeatures, fmt.Sprintf("%s=%s", slot, val))
		}
	}
	sort.Strings(profile.UnmappedFeatures)

	// Sort selected ops into canonical 5-stage section order
	sort.SliceStable(selected, func(i, j int) bool {
		ri := selected[i].SectionStage
		if ri <= 0 {
			ri = sectionStageRank(selected[i].SectionName)
		}
		rj := selected[j].SectionStage
		if rj <= 0 {
			rj = sectionStageRank(selected[j].SectionName)
		}
		if ri != rj {
			return ri < rj
		}
		return false
	})

	ctqSummary := ""
	if len(profile.CTQQualityPoints) > 0 {
		ctqSummary = "CTQ: " + strings.Join(profile.CTQQualityPoints, " · ")
	}

	// Build hints with dynamic frequency, fabric-factor scaled SAM, stage RFID & CTQ notes
	nfcSeq := 0
	uhfSeq := 0
	sawMerge := false
	hints := make([]buyerPreOBHint, 0, len(selected))

	for _, op := range selected {
		freq := op.DefaultFreq
		if freq <= 0 {
			freq = 1
		}
		switch strings.ToUpper(op.FreqSource) {
		case "BOM_BUTTON":
			if n := profile.BOMComponentCounts["buttons"]; n > 0 {
				freq = n
			}
		case "BOM_BUTTON_AUX":
			if n := profile.BOMComponentCounts["buttons"]; n > 1 {
				freq = n - 1
			}
		case "BOM_ZIPPER":
			if n := profile.BOMComponentCounts["zippers"]; n > 0 {
				freq = n
			}
		case "BOM_LABEL":
			if n := profile.BOMComponentCounts["labels_tags"]; n > 0 {
				freq = n
			}
		case "SIZE_BELT_LOOP":
			if profile.BeltLoopCount > 0 {
				freq = profile.BeltLoopCount
			}
		}

		sam := op.BaseSAM
		if sam > 0 {
			if op.SAMScalesWithFreq && op.DefaultFreq > 0 && freq != op.DefaultFreq {
				sam = sam * (float64(freq) / float64(op.DefaultFreq))
			}
			if !isManualMachineType(op.MachineType) && profile.FabricHandlingFactor > 0 {
				sam = sam * profile.FabricHandlingFactor
			}
			sam = roundTo2(sam)
		}

		mt := normalizeIEMachineType(op.MachineType)
		rank := op.SectionStage
		if rank <= 0 {
			rank = sectionStageRank(op.SectionName)
		}
		readerID := ""
		var tBA, tBB, tSP, tVal bool
		isChecker := mt == "CHECKER"
		if rank < 30 {
			nfcSeq++
			readerID = fmt.Sprintf("NFC-%d", nfcSeq)
			tBA = !isChecker
			tVal = isChecker
		} else {
			uhfSeq++
			readerID = fmt.Sprintf("UHF-%d", uhfSeq)
			if isChecker {
				tVal = true
			} else if op.RFIDRole == "MERGE" || (rank == 30 && !sawMerge) {
				tBB = true
				sawMerge = true
			} else {
				tSP = true
			}
		}

		srcNote := fmt.Sprintf("Master Library (%s)", profile.GarmentFamily)
		if op.FeatureSlot != "" {
			srcNote = fmt.Sprintf("Slot %s=%s", op.FeatureSlot, op.FeatureValue)
		}
		ctqNote := ""
		if isChecker && ctqSummary != "" {
			ctqNote = ctqSummary
		}

		hints = append(hints, buyerPreOBHint{
			Section:               op.SectionName,
			OperationCode:         op.OpCode,
			OperationName:         op.OpName,
			MachineClass:          canonicalMachineClassForIECode(mt),
			MachineType:           mt,
			Frequency:             freq,
			ReaderID:              readerID,
			SkillGrade:            op.SkillGrade,
			DefaultSAM:            fmt.Sprintf("%.2f", sam),
			TrackBundleAlone:      tBA,
			TrackBundleWithBundle: tBB,
			TrackSinglePc:         tSP,
			TrackValidate:         tVal,
			FeatureSlot:           op.FeatureSlot,
			CTQNote:               ctqNote,
			SourceNote:            srcNote,
		})
	}
	return hints
}

func pgTextArrayLiteral(items []string) string {
	if len(items) == 0 {
		return "{}"
	}
	quoted := make([]string, 0, len(items))
	for _, s := range items {
		t := strings.TrimSpace(s)
		if t == "" {
			continue
		}
		t = strings.ReplaceAll(t, `\`, `\\`)
		t = strings.ReplaceAll(t, `"`, `\"`)
		quoted = append(quoted, `"`+t+`"`)
	}
	return "{" + strings.Join(quoted, ",") + "}"
}

func parseOBMasterTextArray(raw string) []string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "{")
	s = strings.TrimSuffix(s, "}")
	if s == "" {
		return []string{}
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.Trim(strings.TrimSpace(p), `"`)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// loadTenantMasterOperations loads the tenant's editable Master Operation Library from DB,
// idempotently seeding defaultMasterOperationCatalog on first access, or falling back
// cleanly to the in-memory starter catalog if migration 0023 has not been applied yet.
func loadTenantMasterOperations(ctx context.Context, tx *sql.Tx, tenant string) []obMasterOperation {
	if tx == nil {
		return defaultMasterOperationCatalog()
	}
	if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_ob_master_lib`); spErr != nil {
		return defaultMasterOperationCatalog()
	}
	queryRows := func() ([]obMasterOperation, error) {
		rows, err := tx.QueryContext(ctx, `
			SELECT id::text, op_code, op_name, array_to_string(garment_families, ','),
			       section_name, section_stage, feature_slot, feature_value,
			       array_to_string(required_tags, ','), array_to_string(excluded_tags, ','),
			       machine_type, skill_grade, base_sam::double precision,
			       COALESCE(desired_sam, base_sam)::double precision,
			       COALESCE(best_sam_achieved, 0)::double precision,
			       COALESCE(average_sam, 0)::double precision,
			       freq_source, default_freq, sam_scales_with_freq, rfid_role, notes, active
			FROM ob_master_operations_v61
			WHERE tenant_id=$1
			ORDER BY section_stage ASC, op_code ASC`, tenant)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []obMasterOperation{}
		for rows.Next() {
			var op obMasterOperation
			var fams, reqs, excls string
			if err := rows.Scan(&op.ID, &op.OpCode, &op.OpName, &fams,
				&op.SectionName, &op.SectionStage, &op.FeatureSlot, &op.FeatureValue,
				&reqs, &excls, &op.MachineType, &op.SkillGrade, &op.BaseSAM,
				&op.DesiredSAM, &op.BestSAMAchieved, &op.AverageSAM,
				&op.FreqSource, &op.DefaultFreq, &op.SAMScalesWithFreq, &op.RFIDRole, &op.Notes, &op.Active); err == nil {
				op.GarmentFamilies = parseOBMasterTextArray(fams)
				op.RequiredTags = parseOBMasterTextArray(reqs)
				op.ExcludedTags = parseOBMasterTextArray(excls)
				op.BaseSAM = roundTo2(op.BaseSAM)
				op.DesiredSAM = roundTo2(op.DesiredSAM)
				op.BestSAMAchieved = roundTo2(op.BestSAMAchieved)
				op.AverageSAM = roundTo2(op.AverageSAM)
				if op.BestSAMAchieved > 0 {
					op.PlanningSAM = op.BestSAMAchieved
				} else {
					op.PlanningSAM = op.DesiredSAM
				}
				out = append(out, op)
			}
		}
		return out, nil
	}

	items, err := queryRows()
	if err != nil {
		_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_ob_master_lib`)
		_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_ob_master_lib`)
		return defaultMasterOperationCatalog()
	}
	if len(items) == 0 {
		// Seed starter catalog once for this tenant
		seed := defaultMasterOperationCatalog()
		for _, op := range seed {
			_, _ = tx.ExecContext(ctx, `
				INSERT INTO ob_master_operations_v61 (
					tenant_id, op_code, op_name, garment_families,
					section_name, section_stage, feature_slot, feature_value,
					required_tags, excluded_tags, machine_type, skill_grade,
					base_sam, freq_source, default_freq, sam_scales_with_freq, rfid_role, notes, active, updated_by
				) VALUES ($1,$2,$3,$4::text[],$5,$6,$7,$8,$9::text[],$10::text[],$11,$12,$13,$14,$15,$16,$17,$18,$19,'system_seed')
				ON CONFLICT (tenant_id, op_code) DO NOTHING`,
				tenant, op.OpCode, op.OpName, pgTextArrayLiteral(op.GarmentFamilies),
				op.SectionName, op.SectionStage, op.FeatureSlot, op.FeatureValue,
				pgTextArrayLiteral(op.RequiredTags), pgTextArrayLiteral(op.ExcludedTags),
				op.MachineType, op.SkillGrade, op.BaseSAM, op.FreqSource, op.DefaultFreq,
				op.SAMScalesWithFreq, op.RFIDRole, op.Notes, op.Active)
		}
		if reloaded, rErr := queryRows(); rErr == nil && len(reloaded) > 0 {
			items = reloaded
		} else {
			items = seed
		}
	}
	_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_ob_master_lib`)
	return items
}

// handleOBMasterLibraryV61 lets factory IEs view, add, update, or toggle operations in their
// tenant-owned Master Operation Library (/api/v1/ob-master-library).
func (s *EdgeServer) handleOBMasterLibraryV61(w http.ResponseWriter, r *http.Request) {
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	if r.Method == http.MethodGet {
		familyFilter := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("family")))
		all := loadTenantMasterOperations(ctx, tx, tenant)
		out := make([]obMasterOperation, 0, len(all))
		for _, op := range all {
			if familyFilter == "" || stringSliceContainsFold(op.GarmentFamilies, familyFilter) || stringSliceContainsFold(op.GarmentFamilies, "ALL") {
				out = append(out, op)
			}
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{
			"operations": out,
			"count":      len(out),
			"families":   []string{"TROUSER_TAILORED", "DENIM_5POCKET", "WOVEN_SHIRT", "KNIT_TOP", "OUTERWEAR", "ALL"},
		})
		return
	}

	if r.Method == http.MethodPost {
		caller := resolveOBUserPrincipalV70(ctx, tx, r, tenant, "")
		if !caller.CanManageIEMasters() {
			http.Error(w, "ERR_RBAC_IE_REQUIRED: Only Industrial Engineer (IE) accounts can edit the Master Operation Library.", http.StatusForbidden)
			return
		}
		var op obMasterOperation
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&op); err != nil {
			http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
			return
		}
		op.OpCode = strings.ToUpper(strings.TrimSpace(op.OpCode))
		op.OpName = strings.TrimSpace(op.OpName)
		if op.OpCode == "" || op.OpName == "" {
			http.Error(w, "op_code and op_name are required", http.StatusBadRequest)
			return
		}
		if len(op.GarmentFamilies) == 0 {
			op.GarmentFamilies = []string{"ALL"}
		}
		op.SectionName = normalizeOBSection(op.SectionName)
		if op.SectionStage <= 0 {
			op.SectionStage = sectionStageRank(op.SectionName)
		}
		op.MachineType = normalizeIEMachineType(op.MachineType)
		if op.SkillGrade != "A" && op.SkillGrade != "B" && op.SkillGrade != "C" {
			op.SkillGrade = "B"
		}
		if op.DefaultFreq <= 0 {
			op.DefaultFreq = 1
		}
		if op.FreqSource == "" {
			op.FreqSource = "FIXED"
		}
		if op.RFIDRole == "" {
			if op.MachineType == "CHECKER" {
				op.RFIDRole = "QC_GATE"
			} else if op.SectionStage < 30 {
				op.RFIDRole = "BUNDLE"
			} else {
				op.RFIDRole = "SINGLE_PC"
			}
		}
		desSAM := roundTo2(op.DesiredSAM)
		if desSAM <= 0 && op.BaseSAM > 0 {
			desSAM = roundTo2(op.BaseSAM)
		}
		op.BaseSAM = desSAM
		op.DesiredSAM = desSAM
		actor := caller.UserID
		if actor == "" {
			actor = resolveOperatorID(r, "dev")
		}
		var savedID string
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO ob_master_operations_v61 (
				tenant_id, op_code, op_name, garment_families,
				section_name, section_stage, feature_slot, feature_value,
				required_tags, excluded_tags, machine_type, skill_grade,
				base_sam, desired_sam, freq_source, default_freq, sam_scales_with_freq, rfid_role, notes, active, updated_by, updated_at
			) VALUES ($1,$2,$3,$4::text[],$5,$6,$7,$8,$9::text[],$10::text[],$11,$12,$13,$13,$14,$15,$16,$17,$18,$19,$20,clock_timestamp())
			ON CONFLICT (tenant_id, op_code) DO UPDATE SET
				op_name=EXCLUDED.op_name,
				garment_families=EXCLUDED.garment_families,
				section_name=EXCLUDED.section_name,
				section_stage=EXCLUDED.section_stage,
				feature_slot=EXCLUDED.feature_slot,
				feature_value=EXCLUDED.feature_value,
				required_tags=EXCLUDED.required_tags,
				excluded_tags=EXCLUDED.excluded_tags,
				machine_type=EXCLUDED.machine_type,
				skill_grade=EXCLUDED.skill_grade,
				base_sam=EXCLUDED.base_sam,
				desired_sam=EXCLUDED.desired_sam,
				freq_source=EXCLUDED.freq_source,
				default_freq=EXCLUDED.default_freq,
				sam_scales_with_freq=EXCLUDED.sam_scales_with_freq,
				rfid_role=EXCLUDED.rfid_role,
				notes=EXCLUDED.notes,
				active=EXCLUDED.active,
				updated_by=EXCLUDED.updated_by,
				updated_at=clock_timestamp()
			RETURNING id::text`,
			tenant, op.OpCode, op.OpName, pgTextArrayLiteral(op.GarmentFamilies),
			op.SectionName, op.SectionStage, strings.TrimSpace(op.FeatureSlot), strings.TrimSpace(op.FeatureValue),
			pgTextArrayLiteral(op.RequiredTags), pgTextArrayLiteral(op.ExcludedTags),
			op.MachineType, op.SkillGrade, desSAM, strings.ToUpper(op.FreqSource), op.DefaultFreq,
			op.SAMScalesWithFreq, strings.ToUpper(op.RFIDRole), strings.TrimSpace(op.Notes), op.Active, actor).Scan(&savedID); err != nil {
			http.Error(w, "Failed to upsert master operation (apply migration 0023)", http.StatusServiceUnavailable)
			return
		}
		op.ID = savedID
		if err := tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusServiceUnavailable)
			return
		}
		docJSON(w, http.StatusOK, map[string]any{"operation": op})
		return
	}

	w.Header().Set("Allow", "GET, POST")
	http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
}
