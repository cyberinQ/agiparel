// Author: Sunil Jain, CyberinQ LLC
// Unified Materials & Stores Control Tower + Real-Time OB Soft/Hard Resource Locking (v62):
// - Unifies Fabric + all Trim categories with Multi-Vendor sourcing & Multi-Currency FX.
// - First-class Buyer-Supplied Material ownership (FACTORY_OWNED | BUYER_SUPPLIED_FOC | BUYER_ON_LOAN | CONSIGNMENT).
// - Universal & Optional RFID Tracking (RFID_TAGGED | MANUAL_COUNT per manager's prerogative).
// - Real-time SOFT_LOCK (pre-approved OB) -> HARD_LOCK (approved OB) across Materials, Machines & Skills.
// - Hash-chained append-only inventory ledger for cryptographic Garment Chain of Logs.
package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"
)

type inventoryItemV62 struct {
	ID                string                 `json:"id,omitempty"`
	SKUCode           string                 `json:"sku_code"`
	Name              string                 `json:"name"`
	Category          string                 `json:"category"`
	UOM               string                 `json:"uom"`
	DefaultWastagePct float64                `json:"default_wastage_pct"`
	MinUsableRemnant  float64                `json:"min_usable_remnant"`
	HSCode            string                 `json:"hs_code,omitempty"`
	DefaultOwnership  string                 `json:"default_ownership"`
	Notes             string                 `json:"notes,omitempty"`
	Active            bool                   `json:"active"`
	VendorOptions     []materialVendorOptV62 `json:"vendor_options,omitempty"`
}

type materialVendorOptV62 struct {
	ID              string  `json:"id,omitempty"`
	SKUCode         string  `json:"sku_code"`
	VendorName      string  `json:"vendor_name"`
	VendorCode      string  `json:"vendor_code,omitempty"`
	UnitCost        float64 `json:"unit_cost"`
	Currency        string  `json:"currency"`
	FXRateToUSD     float64 `json:"fx_rate_to_usd"`
	MOQ             float64 `json:"moq"`
	LeadTimeDays    int     `json:"lead_time_days"`
	PaymentTerms    string  `json:"payment_terms"`
	Incoterms       string  `json:"incoterms"`
	CountryOfOrigin string  `json:"country_of_origin,omitempty"`
	QualityRating   string  `json:"quality_rating"`
	PreferredRank   int     `json:"preferred_rank"`
	ComplianceCerts string  `json:"compliance_certs,omitempty"`
	Active          bool    `json:"active"`
}

type inventoryLotV62 struct {
	ID                   string  `json:"id,omitempty"`
	LotCode              string  `json:"lot_code"`
	SKUCode              string  `json:"sku_code"`
	VendorName           string  `json:"vendor_name,omitempty"`
	SupplierPONo         string  `json:"supplier_po_no,omitempty"`
	ShadeBand            string  `json:"shade_band,omitempty"`
	ColorCode            string  `json:"color_code,omitempty"`
	UsableWidthMM        int     `json:"usable_width_mm,omitempty"`
	ReceivedQty          float64 `json:"received_qty"`
	RemainingQty         float64 `json:"remaining_qty"`
	UOM                  string  `json:"uom"`
	UnitCost             float64 `json:"unit_cost"`
	Currency             string  `json:"currency"`
	FXRateToUSD          float64 `json:"fx_rate_to_usd"`
	DeclaredCustomsValue float64 `json:"declared_customs_value"`
	OwnershipType        string  `json:"ownership_type"`
	OwnerBuyer           string  `json:"owner_buyer,omitempty"`
	QCStatus             string  `json:"qc_status"`
	QCFourPointScore     float64 `json:"qc_four_point_score,omitempty"`
	TrackingMode         string  `json:"tracking_mode"` // RFID_TAGGED | MANUAL_COUNT
	RFIDEPC              string  `json:"rfid_epc,omitempty"`
	BinLocation          string  `json:"bin_location"`
	WarehouseUnit        string  `json:"warehouse_unit"`
	IsRemnant            bool    `json:"is_remnant"`
	MillCountryOfOrigin  string  `json:"mill_country_of_origin,omitempty"`
	ComplianceCerts      string  `json:"compliance_certs,omitempty"`
	Notes                string  `json:"notes,omitempty"`
}

type supplierPOV62 struct {
	ID                    string  `json:"id,omitempty"`
	SupplierPONo          string  `json:"supplier_po_no"`
	SupplierName          string  `json:"supplier_name"`
	SKUCode               string  `json:"sku_code"`
	OwnershipType         string  `json:"ownership_type"`
	OrderedQty            float64 `json:"ordered_qty"`
	ReceivedQty           float64 `json:"received_qty"`
	PendingQty            float64 `json:"pending_qty"`
	UOM                   string  `json:"uom"`
	UnitCost              float64 `json:"unit_cost"`
	Currency              string  `json:"currency"`
	FXRateToUSD           float64 `json:"fx_rate_to_usd"`
	ETADate               string  `json:"eta_date,omitempty"`
	Status                string  `json:"status"`
	LinkedBulletinID      string  `json:"linked_bulletin_id,omitempty"`
	LinkedPONumber        string  `json:"linked_po_number,omitempty"`
	SupersedesPOID        string  `json:"supersedes_po_id,omitempty"`
	ShadeApprovalRequired bool    `json:"shade_approval_required,omitempty"`
	Notes                 string  `json:"notes,omitempty"`
}

type obResourceLockV62 struct {
	ID                 string  `json:"id,omitempty"`
	BulletinID         string  `json:"bulletin_id"`
	StyleCode          string  `json:"style_code"`
	PONumber           string  `json:"po_number"`
	Buyer              string  `json:"buyer,omitempty"`
	ResourceType       string  `json:"resource_type"` // MATERIAL | MACHINE | SKILL
	ResourceKey        string  `json:"resource_key"`
	ResourceLabel      string  `json:"resource_label"`
	UOM                string  `json:"uom"`
	PlannedQty         float64 `json:"planned_qty"`
	WastagePct         float64 `json:"wastage_pct"`
	RejectReplenishQty float64 `json:"reject_replenish_qty"`
	LockedQty          float64 `json:"locked_qty"`
	IssuedQty          float64 `json:"issued_qty"`
	RemainingLockQty   float64 `json:"remaining_lock_qty"`
	LockTier           string  `json:"lock_tier"` // SOFT_LOCK | HARD_LOCK
	Status             string  `json:"status"`    // ACTIVE | RELEASED | CONSUMED
	WindowFrom         string  `json:"window_from"`
	WindowTo           string  `json:"window_to"`
	Contended          bool    `json:"contended,omitempty"`
	ContendedNote      string  `json:"contended_note,omitempty"`
	PreCutLabDipOK     bool    `json:"pre_cut_lab_dip_ok"`
	PreCutTrimCardOK   bool    `json:"pre_cut_trim_card_ok"`
	PreCutPPSampleOK   bool    `json:"pre_cut_pp_sample_ok"`
}

type skuBalanceRowV62 struct {
	SKUCode             string                 `json:"sku_code"`
	Name                string                 `json:"name"`
	Category            string                 `json:"category"`
	UOM                 string                 `json:"uom"`
	DefaultWastagePct   float64                `json:"default_wastage_pct"`
	MinUsableRemnant    float64                `json:"min_usable_remnant"`
	HSCode              string                 `json:"hs_code,omitempty"`
	DefaultOwnership    string                 `json:"default_ownership"`
	UsableOnHandQty     float64                `json:"usable_on_hand_qty"`
	FactoryOwnedQty     float64                `json:"factory_owned_qty"`
	BuyerSuppliedQty    float64                `json:"buyer_supplied_qty"`
	QuarantinedQty      float64                `json:"quarantined_qty"`
	RemnantQty          float64                `json:"remnant_qty"`
	HardLockedQty       float64                `json:"hard_locked_qty"`
	SoftLockedQty       float64                `json:"soft_locked_qty"`
	FreeExcessQty       float64                `json:"free_excess_qty"`
	FreeAfterSoftQty    float64                `json:"free_after_soft_qty"`
	AwaitedETAQty       float64                `json:"awaited_eta_qty"`
	EarliestETA         string                 `json:"earliest_eta,omitempty"`
	NetBalanceAfterETA  float64                `json:"net_balance_after_eta"`
	WeightedUnitCostUSD float64                `json:"weighted_unit_cost_usd"`
	RFIDTaggedLots      int                    `json:"rfid_tagged_lots"`
	ManualCountLots     int                    `json:"manual_count_lots"`
	ReadinessStatus     string                 `json:"readiness_status"` // READY | COVERED_BY_ETA | LATE_ETA_RISK | SHORTAGE
	OBAllocations       []obResourceLockV62    `json:"ob_allocations"`
	AwaitedOrders       []supplierPOV62        `json:"awaited_orders"`
	VendorOptions       []materialVendorOptV62 `json:"vendor_options"`
	Lots                []inventoryLotV62      `json:"lots"`
}

type capacityPoolRowV62 struct {
	ResourceType  string              `json:"resource_type"` // MACHINE | SKILL
	ResourceKey   string              `json:"resource_key"`
	ResourceLabel string              `json:"resource_label"`
	OwnedCount    int                 `json:"owned_count"`
	HardLockedQty float64             `json:"hard_locked_qty"`
	SoftLockedQty float64             `json:"soft_locked_qty"`
	FreeAfterHard float64             `json:"free_after_hard"`
	FreeAfterSoft float64             `json:"free_after_soft"`
	Contended     bool                `json:"contended"`
	Allocations   []obResourceLockV62 `json:"allocations"`
}

type obCommitmentSummaryV62 struct {
	BulletinID       string              `json:"bulletin_id"`
	StyleCode        string              `json:"style_code"`
	PONumber         string              `json:"po_number"`
	Buyer            string              `json:"buyer"`
	LockTier         string              `json:"lock_tier"`
	WindowFrom       string              `json:"window_from"`
	WindowTo         string              `json:"window_to"`
	MaterialLocks    []obResourceLockV62 `json:"material_locks"`
	MachineLocks     []obResourceLockV62 `json:"machine_locks"`
	SkillLocks       []obResourceLockV62 `json:"skill_locks"`
	ContendedCount   int                 `json:"contended_count"`
	PreCutLabDipOK   bool                `json:"pre_cut_lab_dip_ok"`
	PreCutTrimCardOK bool                `json:"pre_cut_trim_card_ok"`
	PreCutPPSampleOK bool                `json:"pre_cut_pp_sample_ok"`
	PreCutReady      bool                `json:"pre_cut_ready"`
}

type buyerSuppliedRowV62 struct {
	OwnershipType      string  `json:"ownership_type"`
	OwnerBuyer         string  `json:"owner_buyer"`
	SKUCode            string  `json:"sku_code"`
	UOM                string  `json:"uom"`
	TotalReceivedQty   float64 `json:"total_received_qty"`
	RemainingOnHandQty float64 `json:"remaining_on_hand_qty"`
	ConsumedQty        float64 `json:"consumed_qty"`
	DeclaredCustomsUSD float64 `json:"declared_customs_usd"`
	LotCount           int     `json:"lot_count"`
}

func roundTo3(v float64) float64 { return math.Round(v*1000) / 1000 }

func normalizeInventoryCategory(raw string) string {
	u := strings.ToUpper(strings.TrimSpace(raw))
	u = strings.ReplaceAll(u, " ", "_")
	switch u {
	case "FABRIC", "SHELL", "POCKETING", "LINING":
		return "FABRIC"
	case "INTERLINING", "FUSIBLE":
		return "INTERLINING"
	case "BUTTON", "BUTTONS":
		return "BUTTON"
	case "ZIPPER", "ZIPPERS", "ZIP":
		return "ZIPPER"
	case "THREAD", "THREADS":
		return "THREAD"
	case "LABEL_TAG", "LABEL", "LABELS", "HANGTAG", "TAG", "FLASHER", "TICKET":
		return "LABEL_TAG"
	case "ELASTIC_TAPE", "ELASTIC", "TAPE", "WAISTBAND_CURTAIN":
		return "ELASTIC_TAPE"
	case "HARDWARE", "SNAP", "RIVET", "HOOK_BAR", "EYELET":
		return "HARDWARE"
	case "PACKAGING", "CARTON", "POLYBAG", "BLISTER", "PACKING":
		return "PACKAGING"
	default:
		return "OTHER"
	}
}

func normalizeOwnershipType(raw string) string {
	u := strings.ToUpper(strings.TrimSpace(raw))
	switch u {
	case "BUYER_SUPPLIED_FOC", "FOC", "BUYER_SUPPLIED", "CMT", "WORK_ORDER":
		return "BUYER_SUPPLIED_FOC"
	case "BUYER_ON_LOAN", "ON_LOAN", "LOAN":
		return "BUYER_ON_LOAN"
	case "CONSIGNMENT":
		return "CONSIGNMENT"
	default:
		return "FACTORY_OWNED"
	}
}

func isBuyerSuppliedOwnership(own string) bool {
	o := normalizeOwnershipType(own)
	return o == "BUYER_SUPPLIED_FOC" || o == "BUYER_ON_LOAN" || o == "CONSIGNMENT"
}

func normalizeTrackingMode(raw string, epc string) string {
	u := strings.ToUpper(strings.TrimSpace(raw))
	if u == "RFID_TAGGED" || u == "RFID" {
		return "RFID_TAGGED"
	}
	if u == "MANUAL_COUNT" || u == "MANUAL" || u == "NONE" {
		return "MANUAL_COUNT"
	}
	if strings.TrimSpace(epc) != "" {
		return "RFID_TAGGED"
	}
	return "MANUAL_COUNT"
}

// appendInventoryLedgerEventV62 writes an immutable, SHA-256 hash-chained ledger event
// so every material movement feeds directly into the cryptographic Garment Chain of Logs.
func appendInventoryLedgerEventV62(
	ctx context.Context,
	tx *sql.Tx,
	tenant, eventType, skuCode, lotCode, bulletinID, styleCode, poNumber string,
	qtyDelta float64,
	uom, ownershipType, trackingMode, rfidEPC, actor, reason string,
	metadata map[string]any,
) string {
	if tx == nil {
		return ""
	}
	if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_inv_evt_v62`); spErr != nil {
		return ""
	}
	var prevHash string
	_ = tx.QueryRowContext(ctx, `
		SELECT COALESCE(event_hash, '')
		FROM inventory_ledger_events_v62
		WHERE tenant_id=$1
		ORDER BY created_at DESC, id DESC LIMIT 1`, tenant).Scan(&prevHash)

	metaBytes, _ := json.Marshal(metadata)
	if len(metaBytes) == 0 {
		metaBytes = []byte("{}")
	}
	hashInput := fmt.Sprintf("%s|%s|%s|%s|%s|%s|%.3f|%s|%s|%s|%s|%s",
		prevHash, tenant, eventType, skuCode, lotCode, bulletinID, qtyDelta, uom, ownershipType, trackingMode, actor, string(metaBytes))
	sum := sha256.Sum256([]byte(hashInput))
	eventHash := hex.EncodeToString(sum[:])

	_, err := tx.ExecContext(ctx, `
		INSERT INTO inventory_ledger_events_v62 (
			tenant_id, event_type, sku_code, lot_code, bulletin_id, style_code, po_number,
			qty_delta, uom, ownership_type, tracking_mode, rfid_epc, actor, reason, metadata, prev_hash, event_hash
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15::jsonb,$16,$17)`,
		tenant, eventType, strings.ToUpper(strings.TrimSpace(skuCode)), strings.TrimSpace(lotCode),
		strings.TrimSpace(bulletinID), strings.ToUpper(strings.TrimSpace(styleCode)), strings.TrimSpace(poNumber),
		roundTo3(qtyDelta), strings.TrimSpace(uom), normalizeOwnershipType(ownershipType),
		normalizeTrackingMode(trackingMode, rfidEPC), strings.TrimSpace(rfidEPC),
		strings.TrimSpace(actor), strings.TrimSpace(reason), string(metaBytes), prevHash, eventHash)
	if err != nil {
		_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_inv_evt_v62`)
		_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_inv_evt_v62`)
		return ""
	}
	_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_inv_evt_v62`)
	return eventHash
}

// syncOBLocksForBulletinV62 enforces the factory locking policy:
// resources (Materials, Machines, Skills) are locked ONLY when the Operation Bulletin is APPROVED.
// Draft or Manager-Reviewed bulletins hold zero locks (and release any legacy non-approved locks).
func syncOBLocksForBulletinV62(
	ctx context.Context,
	tx *sql.Tx,
	tenant string,
	rec operationBulletinRecord,
	windowFrom, windowTo string,
	materialLines []obMaterialLockInputV62,
	actor string,
) error {
	if tx == nil || strings.TrimSpace(rec.ID) == "" {
		return nil
	}
	if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_sync_ob_locks_v62`); spErr != nil {
		return nil
	}
	if !strings.EqualFold(rec.Status, "APPROVED") {
		_, _ = tx.ExecContext(ctx, `
			DELETE FROM ob_resource_locks_v62
			WHERE tenant_id=$1 AND bulletin_id=$2 AND status='ACTIVE'`,
			tenant, rec.ID)
		_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_sync_ob_locks_v62`)
		return nil
	}
	lockTier := "HARD_LOCK"
	now := time.Now()
	if strings.TrimSpace(windowFrom) == "" {
		windowFrom = now.Format("2006-01-02")
	}
	if strings.TrimSpace(windowTo) == "" {
		windowTo = now.AddDate(0, 0, 14).Format("2006-01-02")
	}

	// Preserve existing pre-cut gate approvals and issued_qty on active locks for this bulletin
	type existingLockState struct {
		issuedQty  float64
		rejectQty  float64
		labDipOK   bool
		trimCardOK bool
		ppSampleOK bool
	}
	existing := map[string]existingLockState{}
	rows, qErr := tx.QueryContext(ctx, `
		SELECT resource_type, resource_key, issued_qty::double precision, reject_replenish_qty::double precision,
		       pre_cut_lab_dip_ok, pre_cut_trim_card_ok, pre_cut_pp_sample_ok
		FROM ob_resource_locks_v62
		WHERE tenant_id=$1 AND bulletin_id=$2`, tenant, rec.ID)
	if qErr != nil {
		// Migration 0024 may not be applied in isolated unit test DBs
		_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_sync_ob_locks_v62`)
		_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_sync_ob_locks_v62`)
		return nil
	}
	for rows.Next() {
		var rt, rk string
		var st existingLockState
		if rows.Scan(&rt, &rk, &st.issuedQty, &st.rejectQty, &st.labDipOK, &st.trimCardOK, &st.ppSampleOK) == nil {
			existing[rt+"|"+rk] = st
		}
	}
	rows.Close()

	// Release stale MACHINE/SKILL locks for this bulletin before re-upserting current OB counts
	_, _ = tx.ExecContext(ctx, `
		UPDATE ob_resource_locks_v62
		SET status='RELEASED', updated_at=clock_timestamp()
		WHERE tenant_id=$1 AND bulletin_id=$2 AND resource_type IN ('MACHINE','SKILL') AND status='ACTIVE'`,
		tenant, rec.ID)

	upsertLock := func(resType, resKey, resLabel, uom string, plannedQty, wastagePct, sampleQty float64) error {
		st := existing[resType+"|"+resKey]
		gross := roundTo3(plannedQty*(1.0+wastagePct/100.0) + math.Max(0, sampleQty) + st.rejectQty)
		_, err := tx.ExecContext(ctx, `
			INSERT INTO ob_resource_locks_v62 (
				tenant_id, bulletin_id, style_code, po_number, buyer,
				resource_type, resource_key, resource_label, uom,
				planned_qty, wastage_pct, reject_replenish_qty, locked_qty, issued_qty,
				lock_tier, status, window_from, window_to,
				pre_cut_lab_dip_ok, pre_cut_trim_card_ok, pre_cut_pp_sample_ok, updated_by, updated_at
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,'ACTIVE',$16::date,$17::date,$18,$19,$20,$21,clock_timestamp())
			ON CONFLICT (tenant_id, bulletin_id, resource_type, resource_key) DO UPDATE SET
				style_code=EXCLUDED.style_code,
				po_number=EXCLUDED.po_number,
				buyer=EXCLUDED.buyer,
				resource_label=EXCLUDED.resource_label,
				uom=EXCLUDED.uom,
				planned_qty=EXCLUDED.planned_qty,
				wastage_pct=EXCLUDED.wastage_pct,
				locked_qty=EXCLUDED.locked_qty,
				lock_tier=EXCLUDED.lock_tier,
				status='ACTIVE',
				window_from=EXCLUDED.window_from,
				window_to=EXCLUDED.window_to,
				updated_by=EXCLUDED.updated_by,
				updated_at=clock_timestamp()`,
			tenant, rec.ID, rec.StyleCode, rec.PONumber, rec.Buyer,
			resType, resKey, resLabel, uom,
			roundTo3(plannedQty), roundTo2(wastagePct), roundTo3(st.rejectQty), gross, roundTo3(st.issuedQty),
			lockTier, windowFrom, windowTo,
			st.labDipOK, st.trimCardOK, st.ppSampleOK, actor)
		return err
	}

	// 1. Machine Locks (exact 1:1 IE machine types)
	for _, m := range rec.Summary.MachinerySummary {
		if m.NoOfMachines > 0 {
			reqInt := math.Ceil(m.NoOfMachines - 1e-9)
			if err := upsertLock("MACHINE", m.MachineType, m.MachineType+" Sewing Machine", "machines", reqInt, 0, 0); err != nil {
				_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_sync_ob_locks_v62`)
				_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_sync_ob_locks_v62`)
				return err
			}
		}
	}

	// 2. Skill & Workforce Role Locks
	skillWS := map[string]float64{}
	for _, op := range rec.Operations {
		mt := normalizeIEMachineType(op.MachineType)
		switch mt {
		case "HELPER":
			skillWS["HELPER"] += op.NoOfWS
		case "I-TABLE":
			skillWS["I-TABLE"] += op.NoOfWS
		case "CHECKER":
			skillWS["CHECKER"] += op.NoOfWS
		default:
			g := strings.ToUpper(strings.TrimSpace(op.SkillGrade))
			if g != "A" && g != "B" && g != "C" {
				g = "B"
			}
			skillWS["SKILL_"+g] += op.NoOfWS
		}
	}
	skillLabels := map[string]string{
		"SKILL_A": "Grade A Operators (Critical Ops)",
		"SKILL_B": "Grade B Operators (Standard Ops)",
		"SKILL_C": "Grade C Operators (Basic Ops)",
		"HELPER":  "Production Helpers & Trimmers",
		"I-TABLE": "Press Men / Underpressing",
		"CHECKER": "Inline & Endline QC Checkers",
	}
	for k, ws := range skillWS {
		if ws > 0 {
			if err := upsertLock("SKILL", k, skillLabels[k], "workers", math.Ceil(ws-1e-9), 0, 0); err != nil {
				_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_sync_ob_locks_v62`)
				_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_sync_ob_locks_v62`)
				return err
			}
		}
	}

	// 3. Upgrade any existing MATERIAL locks on this bulletin to match current lockTier (SOFT -> HARD on approve!)
	_, _ = tx.ExecContext(ctx, `
		UPDATE ob_resource_locks_v62
		SET lock_tier=$3, window_from=$4::date, window_to=$5::date, updated_by=$6, updated_at=clock_timestamp()
		WHERE tenant_id=$1 AND bulletin_id=$2 AND resource_type='MATERIAL' AND status='ACTIVE'`,
		tenant, rec.ID, lockTier, windowFrom, windowTo, actor)

	// 4. Upsert any explicit Material BOM lock lines passed in
	for _, ml := range materialLines {
		sku := strings.ToUpper(strings.TrimSpace(ml.SKUCode))
		if sku == "" || ml.PlannedQty <= 0 {
			continue
		}
		uom := strings.TrimSpace(ml.UOM)
		if uom == "" {
			uom = "pcs"
		}
		lbl := strings.TrimSpace(ml.Label)
		if lbl == "" {
			lbl = sku
		}
		if err := upsertLock("MATERIAL", sku, lbl, uom, ml.PlannedQty, ml.WastagePct, ml.SampleQty); err != nil {
			_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_sync_ob_locks_v62`)
			_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_sync_ob_locks_v62`)
			return err
		}
	}

	appendInventoryLedgerEventV62(ctx, tx, tenant, lockTier, "", "", rec.ID, rec.StyleCode, rec.PONumber,
		0, "", "FACTORY_OWNED", "MANUAL_COUNT", "", actor,
		fmt.Sprintf("Synced OB %s (%s) resource locks across materials, machines & skills", rec.StyleCode, lockTier),
		map[string]any{"status": rec.Status, "window_from": windowFrom, "window_to": windowTo})

	_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_sync_ob_locks_v62`)
	return nil
}

type obMaterialLockInputV62 struct {
	SKUCode    string  `json:"sku_code"`
	Label      string  `json:"label,omitempty"`
	UOM        string  `json:"uom,omitempty"`
	PlannedQty float64 `json:"planned_qty"`
	WastagePct float64 `json:"wastage_pct"`
	SampleQty  float64 `json:"sample_qty,omitempty"`
}

func loadWorkerSkillCounts(ctx context.Context, tx *sql.Tx, tenant string) map[string]int {
	counts := map[string]int{}
	if tx == nil {
		return counts
	}
	if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_worker_skills_v62`); spErr != nil {
		return counts
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT UPPER(COALESCE(skill_grade,'B')), UPPER(COALESCE(role,'OPERATOR')), COUNT(*)::int
		FROM workers
		WHERE tenant_id=$1 AND UPPER(COALESCE(status,'ACTIVE')) NOT IN ('INACTIVE','TERMINATED','LEFT')
		GROUP BY 1, 2`, tenant)
	if err == nil {
		for rows.Next() {
			var grade, role string
			var cnt int
			if rows.Scan(&grade, &role, &cnt) == nil {
				switch {
				case strings.Contains(role, "CHECK") || strings.Contains(role, "QC"):
					counts["CHECKER"] += cnt
				case strings.Contains(role, "PRESS") || strings.Contains(role, "IRON"):
					counts["I-TABLE"] += cnt
				case strings.Contains(role, "HELP") || strings.Contains(role, "TRIM"):
					counts["HELPER"] += cnt
				default:
					if grade != "A" && grade != "B" && grade != "C" {
						grade = "B"
					}
					counts["SKILL_"+grade] += cnt
				}
			}
		}
		rows.Close()
	} else {
		_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_worker_skills_v62`)
	}
	_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_worker_skills_v62`)
	return counts
}

// syncLotRFIDTagV62 keeps Module 03 Fabric/Trim lots bidirectionally wired to the
// reusable Physical RFID Ledger (rfid_tag_lifecycle_v56 + rfid_movement_events_v60).
// Respects Manager's Prerogative: MANUAL_COUNT releases any previously mapped EPC back to UNUSED.
func syncLotRFIDTagV62(ctx context.Context, tx *sql.Tx, tenant string, lot inventoryLotV62, category, prevEPC, actor string) {
	if tx == nil {
		return
	}
	if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_sync_lot_rfid_v62`); spErr != nil {
		return
	}
	epc := strings.ToUpper(strings.TrimSpace(lot.RFIDEPC))
	prev := strings.ToUpper(strings.TrimSpace(prevEPC))
	shouldRelease := lot.TrackingMode == "MANUAL_COUNT" || lot.QCStatus == "REJECTED_RTV" || lot.QCStatus == "SCRAP" || lot.RemainingQty <= 0

	releaseEPC := func(code, reason string) {
		if code == "" {
			return
		}
		_, _ = tx.ExecContext(ctx, `
			UPDATE rfid_tag_lifecycle_v56
			SET status='UNUSED', target_type='', target_id='', qty=0, zone='RFID_POOL',
			    notes=$3, updated_at=clock_timestamp()
			WHERE tenant_id=$1 AND epc_hex=$2`, tenant, code, reason)
		_, _ = tx.ExecContext(ctx, `
			INSERT INTO rfid_movement_events_v60 (
				tenant_id, epc_hex, event_type, from_status, to_status, target_type, target_id,
				po_number, zone, qty, uom, tracking_mode, actor_id, reason
			) VALUES ($1,$2,'RETURN_UNUSED','MAPPED','UNUSED','',$3,$4,'RFID_POOL',0,$5,'MANUAL_COUNT',$6,$7)`,
			tenant, code, lot.LotCode, lot.SupplierPONo, lot.UOM, actor, reason)
	}

	if prev != "" && (prev != epc || shouldRelease) {
		releaseEPC(prev, fmt.Sprintf("Released reusable EPC from lot %s (%s / %s)", lot.LotCode, lot.TrackingMode, lot.QCStatus))
	}
	if !shouldRelease && lot.TrackingMode == "RFID_TAGGED" && epc != "" {
		targetType := "TRIM"
		zone := "TRIM_STORE"
		if normalizeInventoryCategory(category) == "FABRIC" {
			targetType = "ROLL"
			zone = "FABRIC_STORE"
		}
		_, _ = tx.ExecContext(ctx, `
			INSERT INTO rfid_tag_lifecycle_v56 (
				tenant_id, epc_hex, tag_type, reusable, human_code, status,
				target_type, target_id, po_number, style_code, color_code, size_code,
				qty, uom, zone, tracking_mode, parents, cycles, notes, last_seen_at, updated_at
			) VALUES ($1,$2,'UHF_STICKER',true,$3,'MAPPED',$4,$5,$6,'',$7,'',$8,$9,$10,'BUNDLE_ALONE','[]'::jsonb,1,$11,clock_timestamp(),clock_timestamp())
			ON CONFLICT (tenant_id, epc_hex) DO UPDATE SET
				status='MAPPED', target_type=EXCLUDED.target_type, target_id=EXCLUDED.target_id,
				po_number=EXCLUDED.po_number, color_code=EXCLUDED.color_code,
				qty=EXCLUDED.qty, uom=EXCLUDED.uom, zone=EXCLUDED.zone,
				cycles=CASE WHEN rfid_tag_lifecycle_v56.target_id<>EXCLUDED.target_id THEN rfid_tag_lifecycle_v56.cycles+1 ELSE rfid_tag_lifecycle_v56.cycles END,
				notes=EXCLUDED.notes, last_seen_at=clock_timestamp(), updated_at=clock_timestamp()`,
			tenant, epc, lot.LotCode, targetType, lot.LotCode, lot.SupplierPONo, lot.ShadeBand,
			roundTo3(lot.RemainingQty), strings.ToUpper(lot.UOM), zone,
			fmt.Sprintf("Mapped from Module 03 Store Lot %s (%s · %s)", lot.LotCode, lot.SKUCode, lot.OwnershipType))
		_, _ = tx.ExecContext(ctx, `
			INSERT INTO rfid_movement_events_v60 (
				tenant_id, epc_hex, event_type, from_status, to_status, target_type, target_id,
				po_number, zone, qty, uom, tracking_mode, actor_id, reason
			) VALUES ($1,$2,'MAP','UNUSED','MAPPED',$3,$4,$5,$6,$7,$8,'BUNDLE_ALONE',$9,$10)`,
			tenant, epc, targetType, lot.LotCode, lot.SupplierPONo, zone, roundTo3(lot.RemainingQty),
			strings.ToUpper(lot.UOM), actor, fmt.Sprintf("Mapped %s lot %s in Module 03", lot.SKUCode, lot.LotCode))
	}
	_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_sync_lot_rfid_v62`)
}

// ensureActiveOBsSyncedV62 auto-backfills HARD_LOCK rows ONLY for APPROVED Operation Bulletins
// (latest approved version per style/PO) that do not yet have active locks in v62.
func ensureActiveOBsSyncedV62(ctx context.Context, tx *sql.Tx, tenant string) {
	if tx == nil {
		return
	}
	if _, spErr := tx.ExecContext(ctx, `SAVEPOINT sp_ensure_obs_v62`); spErr != nil {
		return
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT DISTINCT ON (style_code, po_number)
		       id::text, style_code, po_number, version_no, status,
		       buyer, ref_no, size_range, description, fabric,
		       shift_minutes, target_efficiency_pct::double precision, planned_target_per_day,
		       operations, summary,
		       prepared_by, reviewed_by, reviewed_at,
		       approved_by, approved_at, approval_note, approval_digest,
		       created_at, updated_at
		FROM operation_bulletins_v59 b
		WHERE b.tenant_id=$1
		  AND UPPER(b.status) = 'APPROVED'
		  AND NOT EXISTS (
			SELECT 1 FROM ob_resource_locks_v62 l
			WHERE l.tenant_id=$1 AND l.bulletin_id=b.id::text
		  )
		ORDER BY style_code, po_number, version_no DESC`, tenant)
	if err != nil {
		_, _ = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT sp_ensure_obs_v62`)
		_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_ensure_obs_v62`)
		return
	}
	toSync := []operationBulletinRecord{}
	for rows.Next() {
		if rec, sErr := scanOperationBulletinRow(rows); sErr == nil {
			toSync = append(toSync, rec)
		}
	}
	rows.Close()
	if len(toSync) > 0 {
		owned := loadOwnedMachinesRoster(ctx, tx, tenant)
		for _, rec := range toSync {
			ops, sum := computeOperationBulletin(rec.Operations, rec.ShiftMinutes, rec.TargetEfficiencyPct, rec.PlannedTargetPerDay, owned)
			rec.Operations = ops
			rec.Summary = sum
			_ = syncOBLocksForBulletinV62(ctx, tx, tenant, rec, "", "", nil, "auto_sync")
		}
	}
	_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_ensure_obs_v62`)
}

// buildStoresControlTowerData computes the live unified Fabric + Trim inventory balance sheet,
// multi-vendor options, awaited supplier POs (ETA), buyer-supplied segregation report,
// and real-time Soft-Lock vs. Hard-Lock capacity pools across Materials, Machines & Skills.
func buildStoresControlTowerData(ctx context.Context, tx *sql.Tx, tenant string) (map[string]any, error) {
	ensureActiveOBsSyncedV62(ctx, tx, tenant)
	items := map[string]inventoryItemV62{}
	itemRows, err := tx.QueryContext(ctx, `
		SELECT id::text, sku_code, name, category, uom,
		       default_wastage_pct::double precision, min_usable_remnant::double precision,
		       hs_code, default_ownership, notes, active
		FROM inventory_items_v62
		WHERE tenant_id=$1 AND active=true
		ORDER BY category ASC, sku_code ASC`, tenant)
	if err != nil {
		return nil, err
	}
	for itemRows.Next() {
		var it inventoryItemV62
		if itemRows.Scan(&it.ID, &it.SKUCode, &it.Name, &it.Category, &it.UOM,
			&it.DefaultWastagePct, &it.MinUsableRemnant, &it.HSCode, &it.DefaultOwnership, &it.Notes, &it.Active) == nil {
			items[it.SKUCode] = it
		}
	}
	itemRows.Close()

	vendorsBySKU := map[string][]materialVendorOptV62{}
	vRows, err := tx.QueryContext(ctx, `
		SELECT id::text, sku_code, vendor_name, vendor_code, unit_cost::double precision,
		       currency, fx_rate_to_usd::double precision, moq::double precision, lead_time_days,
		       payment_terms, incoterms, country_of_origin, quality_rating, preferred_rank, compliance_certs, active
		FROM material_vendor_options_v62
		WHERE tenant_id=$1 AND active=true
		ORDER BY sku_code ASC, preferred_rank ASC, unit_cost ASC`, tenant)
	if err == nil {
		for vRows.Next() {
			var v materialVendorOptV62
			if vRows.Scan(&v.ID, &v.SKUCode, &v.VendorName, &v.VendorCode, &v.UnitCost,
				&v.Currency, &v.FXRateToUSD, &v.MOQ, &v.LeadTimeDays,
				&v.PaymentTerms, &v.Incoterms, &v.CountryOfOrigin, &v.QualityRating, &v.PreferredRank, &v.ComplianceCerts, &v.Active) == nil {
				vendorsBySKU[v.SKUCode] = append(vendorsBySKU[v.SKUCode], v)
			}
		}
		vRows.Close()
	}

	lotsBySKU := map[string][]inventoryLotV62{}
	buyerSuppliedMap := map[string]*buyerSuppliedRowV62{}
	lRows, err := tx.QueryContext(ctx, `
		SELECT id::text, lot_code, sku_code, vendor_name, supplier_po_no, shade_band, color_code,
		       usable_width_mm, received_qty::double precision, remaining_qty::double precision, uom,
		       unit_cost::double precision, currency, fx_rate_to_usd::double precision,
		       declared_customs_value::double precision, ownership_type, owner_buyer,
		       qc_status, qc_four_point_score::double precision, tracking_mode, rfid_epc,
		       bin_location, warehouse_unit, is_remnant, mill_country_of_origin, compliance_certs, notes
		FROM inventory_lots_v62
		WHERE tenant_id=$1
		ORDER BY created_at DESC`, tenant)
	if err == nil {
		for lRows.Next() {
			var l inventoryLotV62
			if lRows.Scan(&l.ID, &l.LotCode, &l.SKUCode, &l.VendorName, &l.SupplierPONo, &l.ShadeBand, &l.ColorCode,
				&l.UsableWidthMM, &l.ReceivedQty, &l.RemainingQty, &l.UOM,
				&l.UnitCost, &l.Currency, &l.FXRateToUSD, &l.DeclaredCustomsValue,
				&l.OwnershipType, &l.OwnerBuyer, &l.QCStatus, &l.QCFourPointScore,
				&l.TrackingMode, &l.RFIDEPC, &l.BinLocation, &l.WarehouseUnit, &l.IsRemnant,
				&l.MillCountryOfOrigin, &l.ComplianceCerts, &l.Notes) == nil {
				lotsBySKU[l.SKUCode] = append(lotsBySKU[l.SKUCode], l)
				if _, exists := items[l.SKUCode]; !exists {
					items[l.SKUCode] = inventoryItemV62{
						SKUCode: l.SKUCode, Name: l.SKUCode, Category: "OTHER", UOM: l.UOM,
						DefaultWastagePct: 3, MinUsableRemnant: 3, DefaultOwnership: l.OwnershipType, Active: true,
					}
				}
				if isBuyerSuppliedOwnership(l.OwnershipType) {
					key := l.OwnershipType + "|" + l.OwnerBuyer + "|" + l.SKUCode
					bs, ok := buyerSuppliedMap[key]
					if !ok {
						bs = &buyerSuppliedRowV62{
							OwnershipType: l.OwnershipType, OwnerBuyer: l.OwnerBuyer, SKUCode: l.SKUCode, UOM: l.UOM,
						}
						buyerSuppliedMap[key] = bs
					}
					bs.TotalReceivedQty += l.ReceivedQty
					bs.RemainingOnHandQty += l.RemainingQty
					bs.ConsumedQty += math.Max(0, l.ReceivedQty-l.RemainingQty)
					bs.DeclaredCustomsUSD += l.DeclaredCustomsValue
					bs.LotCount++
				}
			}
		}
		lRows.Close()
	}

	posBySKU := map[string][]supplierPOV62{}
	allPOs := []supplierPOV62{}
	pRows, err := tx.QueryContext(ctx, `
		SELECT id::text, supplier_po_no, supplier_name, sku_code, ownership_type,
		       ordered_qty::double precision, received_qty::double precision, uom,
		       unit_cost::double precision, currency, fx_rate_to_usd::double precision,
		       COALESCE(to_char(eta_date, 'YYYY-MM-DD'), ''), status,
		       linked_bulletin_id, linked_po_number, supersedes_po_id, shade_approval_required, notes
		FROM supplier_purchase_orders_v62
		WHERE tenant_id=$1
		ORDER BY eta_date ASC NULLS LAST, created_at DESC`, tenant)
	if err == nil {
		for pRows.Next() {
			var po supplierPOV62
			if pRows.Scan(&po.ID, &po.SupplierPONo, &po.SupplierName, &po.SKUCode, &po.OwnershipType,
				&po.OrderedQty, &po.ReceivedQty, &po.UOM, &po.UnitCost, &po.Currency, &po.FXRateToUSD,
				&po.ETADate, &po.Status, &po.LinkedBulletinID, &po.LinkedPONumber, &po.SupersedesPOID,
				&po.ShadeApprovalRequired, &po.Notes) == nil {
				po.PendingQty = roundTo3(math.Max(0, po.OrderedQty-po.ReceivedQty))
				allPOs = append(allPOs, po)
				if po.Status == "ORDERED" || po.Status == "IN_TRANSIT" || po.Status == "PARTIAL" || po.Status == "DELAYED" {
					posBySKU[po.SKUCode] = append(posBySKU[po.SKUCode], po)
				}
				if _, exists := items[po.SKUCode]; !exists {
					items[po.SKUCode] = inventoryItemV62{
						SKUCode: po.SKUCode, Name: po.SKUCode, Category: "OTHER", UOM: po.UOM,
						DefaultWastagePct: 3, MinUsableRemnant: 3, DefaultOwnership: po.OwnershipType, Active: true,
					}
				}
			}
		}
		pRows.Close()
	}

	matLocksBySKU := map[string][]obResourceLockV62{}
	machLocksByKey := map[string][]obResourceLockV62{}
	skillLocksByKey := map[string][]obResourceLockV62{}
	obCommitMap := map[string]*obCommitmentSummaryV62{}

	lkRows, err := tx.QueryContext(ctx, `
		SELECT id::text, bulletin_id, style_code, po_number, buyer, resource_type, resource_key, resource_label, uom,
		       planned_qty::double precision, wastage_pct::double precision, reject_replenish_qty::double precision,
		       locked_qty::double precision, issued_qty::double precision, lock_tier, status,
		       to_char(window_from, 'YYYY-MM-DD'), to_char(window_to, 'YYYY-MM-DD'),
		       contended, contended_note, pre_cut_lab_dip_ok, pre_cut_trim_card_ok, pre_cut_pp_sample_ok
		FROM ob_resource_locks_v62
		WHERE tenant_id=$1 AND status='ACTIVE'
		ORDER BY lock_tier ASC, window_from ASC, style_code ASC`, tenant)
	if err == nil {
		for lkRows.Next() {
			var lk obResourceLockV62
			if lkRows.Scan(&lk.ID, &lk.BulletinID, &lk.StyleCode, &lk.PONumber, &lk.Buyer,
				&lk.ResourceType, &lk.ResourceKey, &lk.ResourceLabel, &lk.UOM,
				&lk.PlannedQty, &lk.WastagePct, &lk.RejectReplenishQty, &lk.LockedQty, &lk.IssuedQty,
				&lk.LockTier, &lk.Status, &lk.WindowFrom, &lk.WindowTo,
				&lk.Contended, &lk.ContendedNote, &lk.PreCutLabDipOK, &lk.PreCutTrimCardOK, &lk.PreCutPPSampleOK) == nil {
				lk.RemainingLockQty = roundTo3(math.Max(0, lk.LockedQty-lk.IssuedQty))
				com, ok := obCommitMap[lk.BulletinID]
				if !ok {
					com = &obCommitmentSummaryV62{
						BulletinID: lk.BulletinID, StyleCode: lk.StyleCode, PONumber: lk.PONumber,
						Buyer: lk.Buyer, LockTier: lk.LockTier, WindowFrom: lk.WindowFrom, WindowTo: lk.WindowTo,
						MaterialLocks: []obResourceLockV62{}, MachineLocks: []obResourceLockV62{}, SkillLocks: []obResourceLockV62{},
						PreCutLabDipOK: lk.PreCutLabDipOK, PreCutTrimCardOK: lk.PreCutTrimCardOK, PreCutPPSampleOK: lk.PreCutPPSampleOK,
					}
					com.PreCutReady = com.PreCutLabDipOK && com.PreCutTrimCardOK && com.PreCutPPSampleOK
					obCommitMap[lk.BulletinID] = com
				}
				switch lk.ResourceType {
				case "MATERIAL":
					matLocksBySKU[lk.ResourceKey] = append(matLocksBySKU[lk.ResourceKey], lk)
					com.MaterialLocks = append(com.MaterialLocks, lk)
					if _, exists := items[lk.ResourceKey]; !exists {
						items[lk.ResourceKey] = inventoryItemV62{
							SKUCode: lk.ResourceKey, Name: lk.ResourceLabel, Category: "OTHER", UOM: lk.UOM,
							DefaultWastagePct: lk.WastagePct, MinUsableRemnant: 3, DefaultOwnership: "FACTORY_OWNED", Active: true,
						}
					}
				case "MACHINE":
					machLocksByKey[lk.ResourceKey] = append(machLocksByKey[lk.ResourceKey], lk)
					com.MachineLocks = append(com.MachineLocks, lk)
				case "SKILL":
					skillLocksByKey[lk.ResourceKey] = append(skillLocksByKey[lk.ResourceKey], lk)
					com.SkillLocks = append(com.SkillLocks, lk)
				}
			}
		}
		lkRows.Close()
	}

	// Build unified SKU Balance Sheet (Fabric + All Trims)
	skuKeys := make([]string, 0, len(items))
	for k := range items {
		skuKeys = append(skuKeys, k)
	}
	sort.Slice(skuKeys, func(i, j int) bool {
		a, b := items[skuKeys[i]], items[skuKeys[j]]
		if a.Category != b.Category {
			if a.Category == "FABRIC" {
				return true
			}
			if b.Category == "FABRIC" {
				return false
			}
			return a.Category < b.Category
		}
		return a.SKUCode < b.SKUCode
	})

	invBalance := make([]skuBalanceRowV62, 0, len(skuKeys))
	for _, sku := range skuKeys {
		it := items[sku]
		row := skuBalanceRowV62{
			SKUCode:           it.SKUCode,
			Name:              it.Name,
			Category:          it.Category,
			UOM:               it.UOM,
			DefaultWastagePct: it.DefaultWastagePct,
			MinUsableRemnant:  it.MinUsableRemnant,
			HSCode:            it.HSCode,
			DefaultOwnership:  it.DefaultOwnership,
			OBAllocations:     matLocksBySKU[sku],
			AwaitedOrders:     posBySKU[sku],
			VendorOptions:     vendorsBySKU[sku],
			Lots:              lotsBySKU[sku],
		}
		if row.OBAllocations == nil {
			row.OBAllocations = []obResourceLockV62{}
		}
		if row.AwaitedOrders == nil {
			row.AwaitedOrders = []supplierPOV62{}
		}
		if row.VendorOptions == nil {
			row.VendorOptions = []materialVendorOptV62{}
		}
		if row.Lots == nil {
			row.Lots = []inventoryLotV62{}
		}

		var weightedCostSum, weightedQtySum float64
		for _, l := range row.Lots {
			if l.TrackingMode == "RFID_TAGGED" {
				row.RFIDTaggedLots++
			} else {
				row.ManualCountLots++
			}
			switch l.QCStatus {
			case "ACCEPTED", "CONDITIONAL_PASS":
				row.UsableOnHandQty += l.RemainingQty
				if isBuyerSuppliedOwnership(l.OwnershipType) {
					row.BuyerSuppliedQty += l.RemainingQty
				} else {
					row.FactoryOwnedQty += l.RemainingQty
					usdCost := l.UnitCost * l.FXRateToUSD
					if usdCost > 0 && l.RemainingQty > 0 {
						weightedCostSum += usdCost * l.RemainingQty
						weightedQtySum += l.RemainingQty
					}
				}
				if l.IsRemnant {
					row.RemnantQty += l.RemainingQty
				}
			case "PENDING_QC", "QUARANTINED":
				row.QuarantinedQty += l.RemainingQty
			}
		}
		if weightedQtySum > 0 {
			row.WeightedUnitCostUSD = roundTo3(weightedCostSum / weightedQtySum)
		} else if len(row.VendorOptions) > 0 {
			row.WeightedUnitCostUSD = roundTo3(row.VendorOptions[0].UnitCost * row.VendorOptions[0].FXRateToUSD)
		}

		earliestOBStart := ""
		for i := range row.OBAllocations {
			lk := &row.OBAllocations[i]
			if lk.LockTier == "HARD_LOCK" {
				row.HardLockedQty += lk.RemainingLockQty
			} else {
				row.SoftLockedQty += lk.RemainingLockQty
			}
			if lk.WindowFrom != "" && (earliestOBStart == "" || lk.WindowFrom < earliestOBStart) {
				earliestOBStart = lk.WindowFrom
			}
		}
		for _, po := range row.AwaitedOrders {
			row.AwaitedETAQty += po.PendingQty
			if po.ETADate != "" && (row.EarliestETA == "" || po.ETADate < row.EarliestETA) {
				row.EarliestETA = po.ETADate
			}
		}

		row.UsableOnHandQty = roundTo3(row.UsableOnHandQty)
		row.FactoryOwnedQty = roundTo3(row.FactoryOwnedQty)
		row.BuyerSuppliedQty = roundTo3(row.BuyerSuppliedQty)
		row.QuarantinedQty = roundTo3(row.QuarantinedQty)
		row.RemnantQty = roundTo3(row.RemnantQty)
		row.HardLockedQty = roundTo3(row.HardLockedQty)
		row.SoftLockedQty = roundTo3(row.SoftLockedQty)
		row.FreeExcessQty = roundTo3(row.UsableOnHandQty - row.HardLockedQty)
		row.FreeAfterSoftQty = roundTo3(row.UsableOnHandQty - row.HardLockedQty - row.SoftLockedQty)
		row.AwaitedETAQty = roundTo3(row.AwaitedETAQty)
		row.NetBalanceAfterETA = roundTo3(row.FreeAfterSoftQty + row.AwaitedETAQty)

		// Mark Soft-Lock contention when hard locks already exhaust stock
		if row.FreeAfterSoftQty < 0 && row.SoftLockedQty > 0 {
			for i := range row.OBAllocations {
				if row.OBAllocations[i].LockTier == "SOFT_LOCK" {
					row.OBAllocations[i].Contended = true
					row.OBAllocations[i].ContendedNote = fmt.Sprintf("Short %.2f %s after higher-priority Hard-Locks", -row.FreeAfterSoftQty, row.UOM)
					if com := obCommitMap[row.OBAllocations[i].BulletinID]; com != nil {
						com.ContendedCount++
					}
				}
			}
		}

		switch {
		case row.FreeAfterSoftQty >= 0:
			row.ReadinessStatus = "READY"
		case row.NetBalanceAfterETA >= 0:
			if earliestOBStart != "" && row.EarliestETA != "" && row.EarliestETA > earliestOBStart {
				row.ReadinessStatus = "LATE_ETA_RISK"
			} else {
				row.ReadinessStatus = "COVERED_BY_ETA"
			}
		default:
			row.ReadinessStatus = "SHORTAGE"
		}
		invBalance = append(invBalance, row)
	}

	// Build Machine Capacity Pool (Owned vs Hard-Locked vs Soft-Locked vs Free)
	ownedMachines := loadOwnedMachinesRoster(ctx, tx, tenant)
	machKeysSet := map[string]bool{}
	for k := range machLocksByKey {
		machKeysSet[k] = true
	}
	for _, mt := range standardIEMachineTypes {
		if lookupOwnedMachineCount(mt, ownedMachines) > 0 {
			machKeysSet[mt] = true
		}
	}
	machKeys := make([]string, 0, len(machKeysSet))
	for k := range machKeysSet {
		machKeys = append(machKeys, k)
	}
	sort.Strings(machKeys)
	machinePool := make([]capacityPoolRowV62, 0, len(machKeys))
	for _, mt := range machKeys {
		owned := lookupOwnedMachineCount(mt, ownedMachines)
		allocs := machLocksByKey[mt]
		if allocs == nil {
			allocs = []obResourceLockV62{}
		}
		var hardQ, softQ float64
		for _, a := range allocs {
			if a.LockTier == "HARD_LOCK" {
				hardQ += a.LockedQty
			} else {
				softQ += a.LockedQty
			}
		}
		freeHard := roundTo2(float64(owned) - hardQ)
		freeSoft := roundTo2(float64(owned) - hardQ - softQ)
		contended := freeSoft < 0 && softQ > 0
		if contended {
			for _, a := range allocs {
				if a.LockTier == "SOFT_LOCK" {
					if com := obCommitMap[a.BulletinID]; com != nil {
						com.ContendedCount++
					}
				}
			}
		}
		machinePool = append(machinePool, capacityPoolRowV62{
			ResourceType: "MACHINE", ResourceKey: mt, ResourceLabel: mt,
			OwnedCount: owned, HardLockedQty: roundTo2(hardQ), SoftLockedQty: roundTo2(softQ),
			FreeAfterHard: freeHard, FreeAfterSoft: freeSoft, Contended: contended, Allocations: allocs,
		})
	}

	// Build Skill / Workforce Capacity Pool
	ownedSkills := loadWorkerSkillCounts(ctx, tx, tenant)
	skillOrder := []struct{ k, lbl string }{
		{"SKILL_A", "Grade A Sewing Operators"},
		{"SKILL_B", "Grade B Sewing Operators"},
		{"SKILL_C", "Grade C Sewing Operators"},
		{"HELPER", "Helpers & Trimmers"},
		{"I-TABLE", "Press Men / Underpressing"},
		{"CHECKER", "Inline & Endline QC Checkers"},
	}
	skillPool := make([]capacityPoolRowV62, 0, len(skillOrder))
	for _, s := range skillOrder {
		owned := ownedSkills[s.k]
		allocs := skillLocksByKey[s.k]
		if allocs == nil {
			allocs = []obResourceLockV62{}
		}
		var hardQ, softQ float64
		for _, a := range allocs {
			if a.LockTier == "HARD_LOCK" {
				hardQ += a.LockedQty
			} else {
				softQ += a.LockedQty
			}
		}
		freeHard := roundTo2(float64(owned) - hardQ)
		freeSoft := roundTo2(float64(owned) - hardQ - softQ)
		contended := freeSoft < 0 && softQ > 0
		if contended {
			for _, a := range allocs {
				if a.LockTier == "SOFT_LOCK" {
					if com := obCommitMap[a.BulletinID]; com != nil {
						com.ContendedCount++
					}
				}
			}
		}
		skillPool = append(skillPool, capacityPoolRowV62{
			ResourceType: "SKILL", ResourceKey: s.k, ResourceLabel: s.lbl,
			OwnedCount: owned, HardLockedQty: roundTo2(hardQ), SoftLockedQty: roundTo2(softQ),
			FreeAfterHard: freeHard, FreeAfterSoft: freeSoft, Contended: contended, Allocations: allocs,
		})
	}

	commitments := make([]obCommitmentSummaryV62, 0, len(obCommitMap))
	for _, c := range obCommitMap {
		commitments = append(commitments, *c)
	}
	sort.Slice(commitments, func(i, j int) bool {
		if commitments[i].LockTier != commitments[j].LockTier {
			return commitments[i].LockTier == "HARD_LOCK"
		}
		return commitments[i].WindowFrom < commitments[j].WindowFrom
	})

	buyerSupplied := make([]buyerSuppliedRowV62, 0, len(buyerSuppliedMap))
	for _, bs := range buyerSuppliedMap {
		bs.TotalReceivedQty = roundTo3(bs.TotalReceivedQty)
		bs.RemainingOnHandQty = roundTo3(bs.RemainingOnHandQty)
		bs.ConsumedQty = roundTo3(bs.ConsumedQty)
		bs.DeclaredCustomsUSD = roundTo2(bs.DeclaredCustomsUSD)
		buyerSupplied = append(buyerSupplied, *bs)
	}
	sort.Slice(buyerSupplied, func(i, j int) bool {
		return buyerSupplied[i].OwnerBuyer+buyerSupplied[i].SKUCode < buyerSupplied[j].OwnerBuyer+buyerSupplied[j].SKUCode
	})

	return map[string]any{
		"inventory_balance":     invBalance,
		"machine_pool":          machinePool,
		"skill_pool":            skillPool,
		"ob_commitments":        commitments,
		"buyer_supplied_report": buyerSupplied,
		"purchase_orders":       allPOs,
		"summary": map[string]any{
			"total_skus":            len(invBalance),
			"shortage_skus":         countSKUStatus(invBalance, "SHORTAGE"),
			"late_eta_skus":         countSKUStatus(invBalance, "LATE_ETA_RISK"),
			"covered_by_eta_skus":   countSKUStatus(invBalance, "COVERED_BY_ETA"),
			"active_ob_commitments": len(commitments),
			"open_supplier_pos":     countOpenPOs(allPOs),
			"buyer_supplied_skus":   len(buyerSupplied),
		},
	}, nil
}

func countSKUStatus(rows []skuBalanceRowV62, status string) int {
	n := 0
	for _, r := range rows {
		if r.ReadinessStatus == status {
			n++
		}
	}
	return n
}

func countOpenPOs(pos []supplierPOV62) int {
	n := 0
	for _, p := range pos {
		if p.Status == "ORDERED" || p.Status == "IN_TRANSIT" || p.Status == "PARTIAL" || p.Status == "DELAYED" {
			n++
		}
	}
	return n
}

// ==================== HTTP HANDLERS (v62) ====================

func (s *EdgeServer) handleStoresControlTowerV62(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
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

	data, err := buildStoresControlTowerData(ctx, tx, tenant)
	if err != nil {
		http.Error(w, "Failed to load unified stores control tower (apply migration 0024): "+err.Error(), http.StatusServiceUnavailable)
		return
	}
	data["can_approve"] = isCEOOrApprover(r)
	data["current_actor"] = resolveOperatorID(r, "dev")
	_ = tx.Commit()
	docJSON(w, http.StatusOK, data)
}

func (s *EdgeServer) handleStoresItemsV62(w http.ResponseWriter, r *http.Request) {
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
	var req inventoryItemV62
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	req.SKUCode = strings.ToUpper(strings.TrimSpace(req.SKUCode))
	req.Name = strings.TrimSpace(req.Name)
	if req.SKUCode == "" || req.Name == "" {
		http.Error(w, "sku_code and name are required", http.StatusBadRequest)
		return
	}
	req.Category = normalizeInventoryCategory(req.Category)
	if strings.TrimSpace(req.UOM) == "" {
		if req.Category == "FABRIC" || req.Category == "INTERLINING" || req.Category == "ELASTIC_TAPE" {
			req.UOM = "m"
		} else {
			req.UOM = "pcs"
		}
	}
	if req.DefaultWastagePct < 0 {
		req.DefaultWastagePct = 3
	}
	req.DefaultOwnership = normalizeOwnershipType(req.DefaultOwnership)
	actor := resolveOperatorID(r, "dev")

	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	if err := tx.QueryRowContext(ctx, `
		INSERT INTO inventory_items_v62 (
			tenant_id, sku_code, name, category, uom,
			default_wastage_pct, min_usable_remnant, hs_code, default_ownership, notes, active, updated_by, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,true,$11,clock_timestamp())
		ON CONFLICT (tenant_id, sku_code) DO UPDATE SET
			name=EXCLUDED.name, category=EXCLUDED.category, uom=EXCLUDED.uom,
			default_wastage_pct=EXCLUDED.default_wastage_pct, min_usable_remnant=EXCLUDED.min_usable_remnant,
			hs_code=EXCLUDED.hs_code, default_ownership=EXCLUDED.default_ownership,
			notes=EXCLUDED.notes, active=true, updated_by=EXCLUDED.updated_by, updated_at=clock_timestamp()
		RETURNING id::text`,
		tenant, req.SKUCode, req.Name, req.Category, req.UOM,
		roundTo2(req.DefaultWastagePct), roundTo3(req.MinUsableRemnant), strings.TrimSpace(req.HSCode),
		req.DefaultOwnership, strings.TrimSpace(req.Notes), actor).Scan(&req.ID); err != nil {
		http.Error(w, "Failed to save inventory SKU: "+err.Error(), http.StatusServiceUnavailable)
		return
	}

	for idx, v := range req.VendorOptions {
		vName := strings.TrimSpace(v.VendorName)
		if vName == "" {
			continue
		}
		if v.Currency == "" {
			v.Currency = "USD"
		}
		if v.FXRateToUSD <= 0 {
			v.FXRateToUSD = 1.0
		}
		if v.PreferredRank <= 0 {
			v.PreferredRank = idx + 1
		}
		if v.QualityRating == "" {
			v.QualityRating = "A"
		}
		_, _ = tx.ExecContext(ctx, `
			INSERT INTO material_vendor_options_v62 (
				tenant_id, sku_code, vendor_name, vendor_code, unit_cost, currency, fx_rate_to_usd,
				moq, lead_time_days, payment_terms, incoterms, country_of_origin, quality_rating,
				preferred_rank, compliance_certs, active, updated_at
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,true,clock_timestamp())
			ON CONFLICT (tenant_id, sku_code, vendor_name) DO UPDATE SET
				vendor_code=EXCLUDED.vendor_code, unit_cost=EXCLUDED.unit_cost, currency=EXCLUDED.currency,
				fx_rate_to_usd=EXCLUDED.fx_rate_to_usd, moq=EXCLUDED.moq, lead_time_days=EXCLUDED.lead_time_days,
				payment_terms=EXCLUDED.payment_terms, incoterms=EXCLUDED.incoterms,
				country_of_origin=EXCLUDED.country_of_origin, quality_rating=EXCLUDED.quality_rating,
				preferred_rank=EXCLUDED.preferred_rank, compliance_certs=EXCLUDED.compliance_certs,
				active=true, updated_at=clock_timestamp()`,
			tenant, req.SKUCode, vName, strings.TrimSpace(v.VendorCode), v.UnitCost, strings.ToUpper(v.Currency),
			v.FXRateToUSD, v.MOQ, v.LeadTimeDays, strings.TrimSpace(v.PaymentTerms), strings.TrimSpace(v.Incoterms),
			strings.TrimSpace(v.CountryOfOrigin), strings.ToUpper(v.QualityRating), v.PreferredRank, strings.TrimSpace(v.ComplianceCerts))
	}

	if err := tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusOK, map[string]any{"item": req})
}

func (s *EdgeServer) handleStoresLotsV62(w http.ResponseWriter, r *http.Request) {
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
	var req struct {
		inventoryLotV62
		Action       string `json:"action,omitempty"` // upsert | toggle_tracking
		ItemName     string `json:"item_name,omitempty"`
		ItemCategory string `json:"item_category,omitempty"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	actor := resolveOperatorID(r, "dev")
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	// 1-Click Manager's Prerogative Toggle: RFID_TAGGED <-> MANUAL_COUNT
	if strings.EqualFold(req.Action, "toggle_tracking") {
		lotCode := strings.ToUpper(strings.TrimSpace(req.LotCode))
		if lotCode == "" {
			http.Error(w, "lot_code is required", http.StatusBadRequest)
			return
		}
		var lot inventoryLotV62
		var cat string
		if err := tx.QueryRowContext(ctx, `
			SELECT l.id::text, l.lot_code, l.sku_code, l.supplier_po_no, l.shade_band,
			       l.remaining_qty::double precision, l.uom, l.ownership_type, l.qc_status,
			       l.tracking_mode, l.rfid_epc, COALESCE(i.category,'OTHER')
			FROM inventory_lots_v62 l
			LEFT JOIN inventory_items_v62 i ON i.tenant_id=l.tenant_id AND i.sku_code=l.sku_code
			WHERE l.tenant_id=$1 AND l.lot_code=$2`, tenant, lotCode).Scan(
			&lot.ID, &lot.LotCode, &lot.SKUCode, &lot.SupplierPONo, &lot.ShadeBand,
			&lot.RemainingQty, &lot.UOM, &lot.OwnershipType, &lot.QCStatus,
			&lot.TrackingMode, &lot.RFIDEPC, &cat); err != nil {
			http.Error(w, "Lot not found", http.StatusNotFound)
			return
		}
		prevEPC := lot.RFIDEPC
		nextMode := normalizeTrackingMode(req.TrackingMode, req.RFIDEPC)
		nextEPC := strings.ToUpper(strings.TrimSpace(req.RFIDEPC))
		if nextMode == "MANUAL_COUNT" {
			nextEPC = ""
		} else if nextEPC == "" {
			nextEPC = prevEPC
		}
		if nextMode == "RFID_TAGGED" && nextEPC == "" {
			http.Error(w, "rfid_epc is required when switching lot to RFID_TAGGED", http.StatusBadRequest)
			return
		}
		lot.TrackingMode = nextMode
		lot.RFIDEPC = nextEPC
		_, _ = tx.ExecContext(ctx, `
			UPDATE inventory_lots_v62
			SET tracking_mode=$3, rfid_epc=$4, updated_by=$5, updated_at=clock_timestamp()
			WHERE tenant_id=$1 AND lot_code=$2`, tenant, lotCode, nextMode, nextEPC, actor)
		syncLotRFIDTagV62(ctx, tx, tenant, lot, cat, prevEPC, actor)
		evHash := appendInventoryLedgerEventV62(ctx, tx, tenant, "TRACKING_MODE_CHANGED", lot.SKUCode, lot.LotCode, "", "", lot.SupplierPONo,
			0, lot.UOM, lot.OwnershipType, nextMode, nextEPC, actor,
			fmt.Sprintf("Switched lot %s tracking mode to %s", lot.LotCode, nextMode), map[string]any{"prev_epc": prevEPC, "new_epc": nextEPC})
		if err := tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusServiceUnavailable)
			return
		}
		docJSON(w, http.StatusOK, map[string]any{"lot": lot, "event_hash": evHash})
		return
	}

	req.SKUCode = strings.ToUpper(strings.TrimSpace(req.SKUCode))
	if req.SKUCode == "" {
		http.Error(w, "sku_code is required", http.StatusBadRequest)
		return
	}
	req.LotCode = strings.ToUpper(strings.TrimSpace(req.LotCode))
	if req.LotCode == "" {
		req.LotCode = fmt.Sprintf("LOT-%s-%d", req.SKUCode, time.Now().Unix()%100000)
	}
	if req.UOM == "" {
		req.UOM = "m"
	}
	if req.Currency == "" {
		req.Currency = "USD"
	}
	if req.FXRateToUSD <= 0 {
		req.FXRateToUSD = 1.0
	}
	req.OwnershipType = normalizeOwnershipType(req.OwnershipType)
	req.TrackingMode = normalizeTrackingMode(req.TrackingMode, req.RFIDEPC)
	if req.QCStatus == "" {
		req.QCStatus = "ACCEPTED"
	}
	req.QCStatus = strings.ToUpper(strings.TrimSpace(req.QCStatus))
	if req.BinLocation == "" {
		req.BinLocation = "MAIN-STORE"
	}
	if req.WarehouseUnit == "" {
		req.WarehouseUnit = "UNIT-01"
	}
	if req.RemainingQty <= 0 && req.ReceivedQty > 0 {
		req.RemainingQty = req.ReceivedQty
	}
	if req.ReceivedQty <= 0 && req.RemainingQty > 0 {
		req.ReceivedQty = req.RemainingQty
	}

	var prevEPC string
	_ = tx.QueryRowContext(ctx, `SELECT COALESCE(rfid_epc,'') FROM inventory_lots_v62 WHERE tenant_id=$1 AND lot_code=$2`, tenant, req.LotCode).Scan(&prevEPC)

	// Ensure master SKU exists
	cat := normalizeInventoryCategory(req.ItemCategory)
	itemName := strings.TrimSpace(req.ItemName)
	if itemName == "" {
		itemName = req.SKUCode
	}
	_, _ = tx.ExecContext(ctx, `
		INSERT INTO inventory_items_v62 (tenant_id, sku_code, name, category, uom, default_ownership, updated_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (tenant_id, sku_code) DO NOTHING`,
		tenant, req.SKUCode, itemName, cat, req.UOM, req.OwnershipType, actor)

	// Enforce minimum remnant scrap threshold when receiving/marking remnants
	var minRemnant float64
	_ = tx.QueryRowContext(ctx, `SELECT min_usable_remnant::double precision FROM inventory_items_v62 WHERE tenant_id=$1 AND sku_code=$2`, tenant, req.SKUCode).Scan(&minRemnant)
	if req.IsRemnant && minRemnant > 0 && req.RemainingQty > 0 && req.RemainingQty < minRemnant {
		req.QCStatus = "SCRAP"
	}

	if err := tx.QueryRowContext(ctx, `
		INSERT INTO inventory_lots_v62 (
			tenant_id, lot_code, sku_code, vendor_name, supplier_po_no, shade_band, color_code,
			usable_width_mm, received_qty, remaining_qty, uom, unit_cost, currency, fx_rate_to_usd,
			declared_customs_value, ownership_type, owner_buyer, qc_status, qc_four_point_score,
			tracking_mode, rfid_epc, bin_location, warehouse_unit, is_remnant,
			mill_country_of_origin, compliance_certs, notes, updated_by, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,clock_timestamp())
		ON CONFLICT (tenant_id, lot_code) DO UPDATE SET
			vendor_name=EXCLUDED.vendor_name, supplier_po_no=EXCLUDED.supplier_po_no,
			shade_band=EXCLUDED.shade_band, color_code=EXCLUDED.color_code,
			usable_width_mm=EXCLUDED.usable_width_mm, remaining_qty=EXCLUDED.remaining_qty,
			unit_cost=EXCLUDED.unit_cost, currency=EXCLUDED.currency, fx_rate_to_usd=EXCLUDED.fx_rate_to_usd,
			declared_customs_value=EXCLUDED.declared_customs_value, ownership_type=EXCLUDED.ownership_type,
			owner_buyer=EXCLUDED.owner_buyer, qc_status=EXCLUDED.qc_status,
			qc_four_point_score=EXCLUDED.qc_four_point_score, tracking_mode=EXCLUDED.tracking_mode,
			rfid_epc=EXCLUDED.rfid_epc, bin_location=EXCLUDED.bin_location, warehouse_unit=EXCLUDED.warehouse_unit,
			is_remnant=EXCLUDED.is_remnant, mill_country_of_origin=EXCLUDED.mill_country_of_origin,
			compliance_certs=EXCLUDED.compliance_certs, notes=EXCLUDED.notes,
			updated_by=EXCLUDED.updated_by, updated_at=clock_timestamp()
		RETURNING id::text`,
		tenant, req.LotCode, req.SKUCode, strings.TrimSpace(req.VendorName), strings.TrimSpace(req.SupplierPONo),
		strings.TrimSpace(req.ShadeBand), strings.TrimSpace(req.ColorCode), req.UsableWidthMM,
		roundTo3(req.ReceivedQty), roundTo3(req.RemainingQty), req.UOM, req.UnitCost, strings.ToUpper(req.Currency),
		req.FXRateToUSD, roundTo2(req.DeclaredCustomsValue), req.OwnershipType, strings.TrimSpace(req.OwnerBuyer),
		req.QCStatus, roundTo2(req.QCFourPointScore), req.TrackingMode, strings.ToUpper(strings.TrimSpace(req.RFIDEPC)),
		strings.TrimSpace(req.BinLocation), strings.TrimSpace(req.WarehouseUnit), req.IsRemnant,
		strings.TrimSpace(req.MillCountryOfOrigin), strings.TrimSpace(req.ComplianceCerts), strings.TrimSpace(req.Notes), actor).Scan(&req.ID); err != nil {
		http.Error(w, "Failed to save inventory lot: "+err.Error(), http.StatusServiceUnavailable)
		return
	}

	syncLotRFIDTagV62(ctx, tx, tenant, req.inventoryLotV62, cat, prevEPC, actor)

	evHash := appendInventoryLedgerEventV62(ctx, tx, tenant, "LOT_RECEIPT_UPSERT", req.SKUCode, req.LotCode, "", "", req.SupplierPONo,
		req.RemainingQty, req.UOM, req.OwnershipType, req.TrackingMode, req.RFIDEPC, actor,
		fmt.Sprintf("Received/updated lot %s (%s · %s · %s)", req.LotCode, req.OwnershipType, req.TrackingMode, req.QCStatus),
		map[string]any{"vendor": req.VendorName, "shade_band": req.ShadeBand, "unit_cost": req.UnitCost, "currency": req.Currency, "qc_status": req.QCStatus})

	if err := tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusOK, map[string]any{"lot": req.inventoryLotV62, "event_hash": evHash})
}

func (s *EdgeServer) handleStoresPurchaseOrdersV62(w http.ResponseWriter, r *http.Request) {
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
	var req struct {
		supplierPOV62
		Action       string  `json:"action,omitempty"` // upsert | receive
		ReceiveQty   float64 `json:"receive_qty,omitempty"`
		LotCode      string  `json:"lot_code,omitempty"`
		TrackingMode string  `json:"tracking_mode,omitempty"`
		RFIDEPC      string  `json:"rfid_epc,omitempty"`
		ShadeBand    string  `json:"shade_band,omitempty"`
		BinLocation  string  `json:"bin_location,omitempty"`
		ItemName     string  `json:"item_name,omitempty"`
		ItemCategory string  `json:"item_category,omitempty"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	actor := resolveOperatorID(r, "dev")
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	if strings.EqualFold(req.Action, "receive") && strings.TrimSpace(req.ID) != "" {
		var po supplierPOV62
		if err := tx.QueryRowContext(ctx, `
			SELECT id::text, supplier_po_no, supplier_name, sku_code, ownership_type,
			       ordered_qty::double precision, received_qty::double precision, uom,
			       unit_cost::double precision, currency, fx_rate_to_usd::double precision
			FROM supplier_purchase_orders_v62
			WHERE tenant_id=$1 AND id=$2::uuid`, tenant, req.ID).Scan(
			&po.ID, &po.SupplierPONo, &po.SupplierName, &po.SKUCode, &po.OwnershipType,
			&po.OrderedQty, &po.ReceivedQty, &po.UOM, &po.UnitCost, &po.Currency, &po.FXRateToUSD); err != nil {
			http.Error(w, "Supplier PO not found", http.StatusNotFound)
			return
		}
		recQty := req.ReceiveQty
		if recQty <= 0 {
			recQty = math.Max(0, po.OrderedQty-po.ReceivedQty)
		}
		if recQty <= 0 {
			http.Error(w, "Nothing remaining to receive on this supplier PO", http.StatusBadRequest)
			return
		}
		newRec := roundTo3(po.ReceivedQty + recQty)
		nextStatus := "PARTIAL"
		if newRec >= po.OrderedQty-1e-6 {
			nextStatus = "RECEIVED"
		}
		_, err = tx.ExecContext(ctx, `
			UPDATE supplier_purchase_orders_v62
			SET received_qty=$3, status=$4, updated_by=$5, updated_at=clock_timestamp()
			WHERE tenant_id=$1 AND id=$2::uuid`, tenant, po.ID, newRec, nextStatus, actor)
		if err != nil {
			http.Error(w, "Failed to update supplier PO", http.StatusServiceUnavailable)
			return
		}
		lotCode := strings.ToUpper(strings.TrimSpace(req.LotCode))
		if lotCode == "" {
			lotCode = fmt.Sprintf("LOT-%s-%d", po.SupplierPONo, time.Now().Unix()%10000)
		}
		tMode := normalizeTrackingMode(req.TrackingMode, req.RFIDEPC)
		binLoc := strings.TrimSpace(req.BinLocation)
		if binLoc == "" {
			binLoc = "MAIN-STORE"
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO inventory_lots_v62 (
				tenant_id, lot_code, sku_code, vendor_name, supplier_po_no, shade_band,
				received_qty, remaining_qty, uom, unit_cost, currency, fx_rate_to_usd,
				ownership_type, qc_status, tracking_mode, rfid_epc, bin_location, updated_by
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$7,$8,$9,$10,$11,$12,'ACCEPTED',$13,$14,$15,$16)`,
			tenant, lotCode, po.SKUCode, po.SupplierName, po.SupplierPONo, strings.TrimSpace(req.ShadeBand),
			roundTo3(recQty), po.UOM, po.UnitCost, po.Currency, po.FXRateToUSD,
			po.OwnershipType, tMode, strings.ToUpper(strings.TrimSpace(req.RFIDEPC)), binLoc, actor)
		if err != nil {
			http.Error(w, "Failed to create received lot: "+err.Error(), http.StatusServiceUnavailable)
			return
		}
		if tMode == "RFID_TAGGED" && strings.TrimSpace(req.RFIDEPC) != "" {
			syncLotRFIDTagV62(ctx, tx, tenant, inventoryLotV62{
				LotCode: lotCode, SKUCode: po.SKUCode, SupplierPONo: po.SupplierPONo,
				ShadeBand: strings.TrimSpace(req.ShadeBand), RemainingQty: roundTo3(recQty), UOM: po.UOM,
				OwnershipType: po.OwnershipType, QCStatus: "ACCEPTED", TrackingMode: tMode,
				RFIDEPC: strings.ToUpper(strings.TrimSpace(req.RFIDEPC)),
			}, req.ItemCategory, "", actor)
		}
		evHash := appendInventoryLedgerEventV62(ctx, tx, tenant, "PO_RECEIVED_INTO_STORE", po.SKUCode, lotCode, "", "", po.SupplierPONo,
			recQty, po.UOM, po.OwnershipType, tMode, req.RFIDEPC, actor,
			fmt.Sprintf("Received %.2f %s from %s (%s)", recQty, po.UOM, po.SupplierName, po.SupplierPONo),
			map[string]any{"po_status": nextStatus, "unit_cost": po.UnitCost, "currency": po.Currency})
		if err := tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusServiceUnavailable)
			return
		}
		docJSON(w, http.StatusOK, map[string]any{"status": nextStatus, "lot_code": lotCode, "received_qty": recQty, "event_hash": evHash})
		return
	}

	req.SupplierPONo = strings.ToUpper(strings.TrimSpace(req.SupplierPONo))
	req.SupplierName = strings.TrimSpace(req.SupplierName)
	req.SKUCode = strings.ToUpper(strings.TrimSpace(req.SKUCode))
	if req.SupplierPONo == "" || req.SupplierName == "" || req.SKUCode == "" || req.OrderedQty <= 0 {
		http.Error(w, "supplier_po_no, supplier_name, sku_code, and positive ordered_qty are required", http.StatusBadRequest)
		return
	}
	if req.UOM == "" {
		req.UOM = "m"
	}
	if req.Currency == "" {
		req.Currency = "USD"
	}
	if req.FXRateToUSD <= 0 {
		req.FXRateToUSD = 1.0
	}
	req.OwnershipType = normalizeOwnershipType(req.OwnershipType)
	if req.Status == "" {
		req.Status = "ORDERED"
	}
	req.Status = strings.ToUpper(strings.TrimSpace(req.Status))

	// Ensure master SKU exists
	cat := normalizeInventoryCategory(req.ItemCategory)
	itemName := strings.TrimSpace(req.ItemName)
	if itemName == "" {
		itemName = req.SKUCode
	}
	_, _ = tx.ExecContext(ctx, `
		INSERT INTO inventory_items_v62 (tenant_id, sku_code, name, category, uom, default_ownership, updated_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (tenant_id, sku_code) DO NOTHING`,
		tenant, req.SKUCode, itemName, cat, req.UOM, req.OwnershipType, actor)

	var etaVal any
	if strings.TrimSpace(req.ETADate) != "" {
		etaVal = strings.TrimSpace(req.ETADate)
	}
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO supplier_purchase_orders_v62 (
			tenant_id, supplier_po_no, supplier_name, sku_code, ownership_type,
			ordered_qty, received_qty, uom, unit_cost, currency, fx_rate_to_usd,
			eta_date, status, linked_bulletin_id, linked_po_number, supersedes_po_id,
			shade_approval_required, notes, updated_by, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12::date,$13,$14,$15,$16,$17,$18,$19,clock_timestamp())
		ON CONFLICT (tenant_id, supplier_po_no, sku_code) DO UPDATE SET
			supplier_name=EXCLUDED.supplier_name, ownership_type=EXCLUDED.ownership_type,
			ordered_qty=EXCLUDED.ordered_qty, uom=EXCLUDED.uom, unit_cost=EXCLUDED.unit_cost,
			currency=EXCLUDED.currency, fx_rate_to_usd=EXCLUDED.fx_rate_to_usd,
			eta_date=EXCLUDED.eta_date, status=EXCLUDED.status,
			linked_bulletin_id=EXCLUDED.linked_bulletin_id, linked_po_number=EXCLUDED.linked_po_number,
			shade_approval_required=EXCLUDED.shade_approval_required, notes=EXCLUDED.notes,
			updated_by=EXCLUDED.updated_by, updated_at=clock_timestamp()
		RETURNING id::text`,
		tenant, req.SupplierPONo, req.SupplierName, req.SKUCode, req.OwnershipType,
		roundTo3(req.OrderedQty), roundTo3(req.ReceivedQty), req.UOM, req.UnitCost,
		strings.ToUpper(req.Currency), req.FXRateToUSD, etaVal, req.Status,
		strings.TrimSpace(req.LinkedBulletinID), strings.TrimSpace(req.LinkedPONumber),
		strings.TrimSpace(req.SupersedesPOID), req.ShadeApprovalRequired, strings.TrimSpace(req.Notes), actor).Scan(&req.ID); err != nil {
		http.Error(w, "Failed to save supplier PO: "+err.Error(), http.StatusServiceUnavailable)
		return
	}
	if err := tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusOK, map[string]any{"purchase_order": req.supplierPOV62})
}

func (s *EdgeServer) handleStoresLocksV62(w http.ResponseWriter, r *http.Request) {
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
	var req struct {
		Action        string                   `json:"action"` // sync | release | issue | precut_gates
		BulletinID    string                   `json:"bulletin_id"`
		WindowFrom    string                   `json:"window_from,omitempty"`
		WindowTo      string                   `json:"window_to,omitempty"`
		MaterialLines []obMaterialLockInputV62 `json:"material_lines,omitempty"`
		SKUCode       string                   `json:"sku_code,omitempty"`
		LotCode       string                   `json:"lot_code,omitempty"`
		IssueQty      float64                  `json:"issue_qty,omitempty"`
		OverrideGate  bool                     `json:"override_gate,omitempty"`
		Reason        string                   `json:"reason,omitempty"`
		LabDipOK      *bool                    `json:"pre_cut_lab_dip_ok,omitempty"`
		TrimCardOK    *bool                    `json:"pre_cut_trim_card_ok,omitempty"`
		PPSampleOK    *bool                    `json:"pre_cut_pp_sample_ok,omitempty"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action == "" {
		action = "sync"
	}
	if strings.TrimSpace(req.BulletinID) == "" {
		http.Error(w, "bulletin_id is required", http.StatusBadRequest)
		return
	}
	actor := resolveOperatorID(r, "dev")
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	switch action {
	case "release":
		_, err = tx.ExecContext(ctx, `
			UPDATE ob_resource_locks_v62
			SET status='RELEASED', updated_by=$3, updated_at=clock_timestamp()
			WHERE tenant_id=$1 AND bulletin_id=$2 AND status='ACTIVE'`, tenant, req.BulletinID, actor)
		if err != nil {
			http.Error(w, "Failed to release OB locks", http.StatusServiceUnavailable)
			return
		}
		appendInventoryLedgerEventV62(ctx, tx, tenant, "OB_LOCKS_RELEASED", "", "", req.BulletinID, "", "",
			0, "", "FACTORY_OWNED", "MANUAL_COUNT", "", actor,
			firstNonEmptyStr(req.Reason, "Released OB resource locks back to free pool"), nil)
		if err := tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusServiceUnavailable)
			return
		}
		docJSON(w, http.StatusOK, map[string]any{"status": "RELEASED", "bulletin_id": req.BulletinID})
		return

	case "precut_gates":
		lab := req.LabDipOK != nil && *req.LabDipOK
		trim := req.TrimCardOK != nil && *req.TrimCardOK
		pp := req.PPSampleOK != nil && *req.PPSampleOK
		_, err = tx.ExecContext(ctx, `
			UPDATE ob_resource_locks_v62
			SET pre_cut_lab_dip_ok=$3, pre_cut_trim_card_ok=$4, pre_cut_pp_sample_ok=$5,
			    updated_by=$6, updated_at=clock_timestamp()
			WHERE tenant_id=$1 AND bulletin_id=$2 AND status='ACTIVE'`,
			tenant, req.BulletinID, lab, trim, pp, actor)
		if err != nil {
			http.Error(w, "Failed to update pre-cut approval gates", http.StatusServiceUnavailable)
			return
		}
		appendInventoryLedgerEventV62(ctx, tx, tenant, "PRECUT_GATES_UPDATED", "", "", req.BulletinID, "", "",
			0, "", "FACTORY_OWNED", "MANUAL_COUNT", "", actor, "Updated Pre-Cut Lab-Dip/Trim-Card/PP approval gates",
			map[string]any{"lab_dip": lab, "trim_card": trim, "pp_sample": pp})
		if err := tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusServiceUnavailable)
			return
		}
		docJSON(w, http.StatusOK, map[string]any{"pre_cut_ready": lab && trim && pp})
		return

	case "issue":
		sku := strings.ToUpper(strings.TrimSpace(req.SKUCode))
		lotCode := strings.ToUpper(strings.TrimSpace(req.LotCode))
		if sku == "" || req.IssueQty <= 0 {
			http.Error(w, "sku_code and positive issue_qty are required", http.StatusBadRequest)
			return
		}
		var lockTier, styleCode, poNum, uom string
		var labOK, trimOK, ppOK bool
		if err := tx.QueryRowContext(ctx, `
			SELECT lock_tier, style_code, po_number, uom, pre_cut_lab_dip_ok, pre_cut_trim_card_ok, pre_cut_pp_sample_ok
			FROM ob_resource_locks_v62
			WHERE tenant_id=$1 AND bulletin_id=$2 AND resource_type='MATERIAL' AND resource_key=$3 AND status='ACTIVE'`,
			tenant, req.BulletinID, sku).Scan(&lockTier, &styleCode, &poNum, &uom, &labOK, &trimOK, &ppOK); err != nil {
			http.Error(w, "No active material lock found for this OB & SKU", http.StatusNotFound)
			return
		}
		if (!labOK || !trimOK || !ppOK) && !req.OverrideGate {
			http.Error(w, "PRE_CUT_GATE_BLOCKED: Lab-Dip, Trim Card, and PP Sample approvals must be cleared before issuing material (or pass override_gate with reason).", http.StatusConflict)
			return
		}
		if req.OverrideGate && strings.TrimSpace(req.Reason) == "" {
			http.Error(w, "reason is required when overriding Pre-Cut approval gate", http.StatusBadRequest)
			return
		}
		// Deduct from specific lot or FIFO accepted lot
		var chosenLot, ownership, trackMode, epc string
		var remQty float64
		if lotCode != "" {
			err = tx.QueryRowContext(ctx, `
				SELECT lot_code, remaining_qty::double precision, ownership_type, tracking_mode, rfid_epc
				FROM inventory_lots_v62
				WHERE tenant_id=$1 AND lot_code=$2 AND sku_code=$3 AND qc_status IN ('ACCEPTED','CONDITIONAL_PASS')
				FOR UPDATE`,
				tenant, lotCode, sku).Scan(&chosenLot, &remQty, &ownership, &trackMode, &epc)
		} else {
			err = tx.QueryRowContext(ctx, `
				SELECT lot_code, remaining_qty::double precision, ownership_type, tracking_mode, rfid_epc
				FROM inventory_lots_v62
				WHERE tenant_id=$1 AND sku_code=$2 AND qc_status IN ('ACCEPTED','CONDITIONAL_PASS') AND remaining_qty >= $3
				ORDER BY created_at ASC LIMIT 1
				FOR UPDATE`,
				tenant, sku, req.IssueQty).Scan(&chosenLot, &remQty, &ownership, &trackMode, &epc)
		}
		if err != nil {
			http.Error(w, "No accepted store lot with sufficient quantity available for issuance", http.StatusConflict)
			return
		}
		if remQty < req.IssueQty-1e-6 {
			http.Error(w, fmt.Sprintf("Lot %s only has %.3f remaining (requested %.3f)", chosenLot, remQty, req.IssueQty), http.StatusConflict)
			return
		}
		newRem := roundTo3(remQty - req.IssueQty)
		var minRem float64
		_ = tx.QueryRowContext(ctx, `SELECT min_usable_remnant::double precision FROM inventory_items_v62 WHERE tenant_id=$1 AND sku_code=$2`, tenant, sku).Scan(&minRem)
		nextQC := "ACCEPTED"
		isRem := newRem > 0
		if newRem > 0 && minRem > 0 && newRem < minRem {
			nextQC = "SCRAP"
		}
		if _, err = tx.ExecContext(ctx, `
			UPDATE inventory_lots_v62
			SET remaining_qty=$3, is_remnant=$4, qc_status=CASE WHEN $5='SCRAP' THEN 'SCRAP' ELSE qc_status END,
			    updated_by=$6, updated_at=clock_timestamp()
			WHERE tenant_id=$1 AND lot_code=$2`,
			tenant, chosenLot, newRem, isRem, nextQC, actor); err != nil {
			http.Error(w, "Failed to deduct store lot quantity", http.StatusServiceUnavailable)
			return
		}
		if _, err = tx.ExecContext(ctx, `
			UPDATE ob_resource_locks_v62
			SET issued_qty=issued_qty+$4, updated_by=$5, updated_at=clock_timestamp()
			WHERE tenant_id=$1 AND bulletin_id=$2 AND resource_type='MATERIAL' AND resource_key=$3`,
			tenant, req.BulletinID, sku, roundTo3(req.IssueQty), actor); err != nil {
			http.Error(w, "Failed to update OB lock issued quantity", http.StatusServiceUnavailable)
			return
		}
		if epc != "" && (newRem <= 0 || nextQC == "SCRAP") {
			syncLotRFIDTagV62(ctx, tx, tenant, inventoryLotV62{
				LotCode: chosenLot, SKUCode: sku, RemainingQty: newRem, UOM: uom,
				OwnershipType: ownership, QCStatus: nextQC, TrackingMode: trackMode, RFIDEPC: epc,
			}, "", epc, actor)
		}

		evHash := appendInventoryLedgerEventV62(ctx, tx, tenant, "ISSUE_TO_FLOOR", sku, chosenLot, req.BulletinID, styleCode, poNum,
			-req.IssueQty, uom, ownership, trackMode, epc, actor,
			firstNonEmptyStr(req.Reason, fmt.Sprintf("Issued %.2f %s from lot %s to OB %s", req.IssueQty, uom, chosenLot, styleCode)),
			map[string]any{"remaining_in_lot": newRem, "auto_scrap_remnant": nextQC == "SCRAP", "override_gate": req.OverrideGate})
		if err := tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusServiceUnavailable)
			return
		}
		docJSON(w, http.StatusOK, map[string]any{
			"issued_qty":         roundTo3(req.IssueQty),
			"lot_code":           chosenLot,
			"remaining_in_lot":   newRem,
			"auto_scrap_remnant": nextQC == "SCRAP",
			"event_hash":         evHash,
		})
		return

	default: // sync
		rec, qErr := scanOperationBulletinRow(tx.QueryRowContext(ctx, `
			SELECT id::text, style_code, po_number, version_no, status,
			       buyer, ref_no, size_range, description, fabric,
			       shift_minutes, target_efficiency_pct::double precision, planned_target_per_day,
			       operations, summary,
			       prepared_by, reviewed_by, reviewed_at,
			       approved_by, approved_at, approval_note, approval_digest,
			       created_at, updated_at
			FROM operation_bulletins_v59
			WHERE tenant_id=$1 AND id=$2::uuid`, tenant, req.BulletinID))
		if qErr != nil {
			http.Error(w, "Operation bulletin not found", http.StatusNotFound)
			return
		}
		owned := loadOwnedMachinesRoster(ctx, tx, tenant)
		ops, sum := computeOperationBulletin(rec.Operations, rec.ShiftMinutes, rec.TargetEfficiencyPct, rec.PlannedTargetPerDay, owned)
		rec.Operations = ops
		rec.Summary = sum
		if err := syncOBLocksForBulletinV62(ctx, tx, tenant, rec, req.WindowFrom, req.WindowTo, req.MaterialLines, actor); err != nil {
			http.Error(w, "Failed to sync OB resource locks: "+err.Error(), http.StatusServiceUnavailable)
			return
		}
		if err := tx.Commit(); err != nil {
			http.Error(w, "Commit failed", http.StatusServiceUnavailable)
			return
		}
		if !strings.EqualFold(rec.Status, "APPROVED") {
			docJSON(w, http.StatusOK, map[string]any{"status": "UNLOCKED_DRAFT", "lock_tier": "NONE", "bulletin_id": rec.ID})
			return
		}
		docJSON(w, http.StatusOK, map[string]any{"status": "SYNCED", "lock_tier": "HARD_LOCK", "bulletin_id": rec.ID})
	}
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
