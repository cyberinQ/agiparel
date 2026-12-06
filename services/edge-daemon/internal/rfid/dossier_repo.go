// Author: Sunil Jain, CyberinQ LLC
// Domain repository for v51 PO+Style dossiers, live RFID tag pool, supplier roll sheets,
// RTLS sightings, and the 17-stage RFID factory experiment.
// All methods accept an active tenant-scoped *sql.Tx to preserve PostgreSQL RLS.
package rfid

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	pkgrfid "github.com/cyberinq/agiparel/services/edge-daemon/pkg/rfid"
)

var (
	ErrTagNotFound       = errors.New("rfid: tag not enrolled in pool")
	ErrTagNotUnused      = errors.New("rfid: tag is not UNUSED")
	ErrUnsupportedAction = errors.New("rfid: unsupported tag pool action")
)

type DossierLinkDTO struct {
	DocumentID  string    `json:"document_id"`
	Filename    string    `json:"filename"`
	Format      string    `json:"format"`
	Status      string    `json:"status"`
	DocRole     string    `json:"doc_role"`
	SubAssembly string    `json:"sub_assembly,omitempty"`
	LinkedAt    time.Time `json:"linked_at"`
}

type StyleDossierDTO struct {
	ID               string           `json:"id"`
	PONumber         string           `json:"po_number"`
	StyleCode        string           `json:"style_code"`
	BuyerName        string           `json:"buyer_name"`
	AnchorDocumentID string           `json:"anchor_document_id,omitempty"`
	LockedMachines   []string         `json:"locked_machines"`
	LockedWorkers    []string         `json:"locked_workers"`
	SubAssemblies    []string         `json:"sub_assemblies"`
	RFIDStageBudget  map[string]int   `json:"rfid_stage_budget"`
	LockDays         int              `json:"lock_days"`
	Notes            string           `json:"notes"`
	UpdatedAt        time.Time        `json:"updated_at"`
	Documents        []DossierLinkDTO `json:"documents"`
}

type DossierDocLinkInput struct {
	DocumentID  string
	DocRole     string
	SubAssembly string
}

type UpsertDossierInput struct {
	PONumber         string
	StyleCode        string
	BuyerName        string
	AnchorDocumentID *string
	LockedMachines   []string
	LockedWorkers    []string
	SubAssemblies    []string
	RFIDStageBudget  map[string]int
	LockDays         int
	Notes            string
	Links            []DossierDocLinkInput
}

type TagPoolActionInput struct {
	Action       string
	EPCHex       string
	NFCUID       string
	HumanCode    string
	TagClass     string
	TargetType   string
	TargetID     string
	PONumber     string
	StyleCode    string
	BulletinCode string
	OpStage      string
	ZoneCode     string
	StationID    string
	BatteryMV    int
}

type SupplierRollInput struct {
	SerialNo          string
	SupplierCode      string
	MaterialSKU       string
	FabricDescription string
	Content           string
	GSM               int
	Construction      string
	ColorCode         string
	DeclaredWidthMM   int
	DeclaredLengthMM  int64
	ShadeBand         string
}

type RTLSSightingInput struct {
	GatewayID  string
	ReaderMode string
	EPCHex     string
	ZoneCode   string
	RackBin    string
	StationID  string
	RSSIDBm    int
	BatteryMV  int
}

type ExperimentInput struct {
	PONumber     string
	StyleCode    string
	BulletinCode string
	ColorCode    string
	RollCount    int
	BundleCount  int
	CartonCount  int
}

type ExperimentResult struct {
	SupplierSheetRolls  int
	MappedLiveRollTags  int
	RollsRecycledUnused int
	EndbitRollsRetained int
	BundlesCycled       int
	RTLSMovableAssets   int
	GarmentsSGTIN96     int
	CartonsDispatched   int
	SampleSGTIN96EPCs   []string
}

func nonEmpty(val, fallback string) string {
	if strings.TrimSpace(val) != "" {
		return strings.TrimSpace(val)
	}
	return fallback
}

func EnsureV51Schema(ctx context.Context, tx *sql.Tx) error {
	var hasStyleCol bool
	_ = tx.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM information_schema.columns
			WHERE table_schema='public' AND table_name='rfid_live_tag_pool_v51' AND column_name='bulletin_code'
		)`).Scan(&hasStyleCol)
	if hasStyleCol {
		return nil
	}
	ddl := `
	DROP TABLE IF EXISTS public.document_po_dossier_links_v51 CASCADE;
	DROP TABLE IF EXISTS public.document_po_dossiers_v51 CASCADE;
	DROP TABLE IF EXISTS public.store_supplier_roll_sheets_v51 CASCADE;
	DROP TABLE IF EXISTS public.rfid_live_tag_pool_v51 CASCADE;
	DROP TABLE IF EXISTS public.rfid_live_tag_events_v51 CASCADE;
	DROP TABLE IF EXISTS public.rfid_rtls_sightings_v51 CASCADE;

	CREATE TABLE public.document_po_dossiers_v51 (
		id uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
		tenant_id varchar(64) NOT NULL,
		po_number varchar(64) NOT NULL,
		style_code varchar(64) NOT NULL DEFAULT 'DEFAULT_STYLE',
		buyer_name varchar(128) NOT NULL DEFAULT '',
		anchor_document_id varchar(36),
		locked_machines jsonb NOT NULL DEFAULT '[]'::jsonb,
		locked_workers jsonb NOT NULL DEFAULT '[]'::jsonb,
		sub_assemblies jsonb NOT NULL DEFAULT '[]'::jsonb,
		rfid_stage_budget jsonb NOT NULL DEFAULT '{}'::jsonb,
		lock_days integer NOT NULL DEFAULT 0,
		notes text NOT NULL DEFAULT '',
		created_by varchar(64) NOT NULL DEFAULT 'dev',
		created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
		updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
		UNIQUE (tenant_id, po_number, style_code),
		UNIQUE (tenant_id, id)
	);
	CREATE TABLE public.document_po_dossier_links_v51 (
		id uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
		tenant_id varchar(64) NOT NULL,
		dossier_id uuid NOT NULL,
		document_id varchar(36) NOT NULL,
		doc_role varchar(40) NOT NULL,
		sub_assembly varchar(128) NOT NULL DEFAULT '',
		linked_by varchar(64) NOT NULL DEFAULT 'dev',
		linked_at timestamptz NOT NULL DEFAULT clock_timestamp(),
		UNIQUE (tenant_id, dossier_id, document_id, doc_role),
		FOREIGN KEY (tenant_id, dossier_id) REFERENCES public.document_po_dossiers_v51(tenant_id, id) ON DELETE CASCADE
	);
	CREATE TABLE public.store_supplier_roll_sheets_v51 (
		id uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
		tenant_id varchar(64) NOT NULL,
		plant_id varchar(64) NOT NULL DEFAULT 'PLANT_DEFAULT',
		po_number varchar(64) NOT NULL DEFAULT 'GENERAL_STOCK',
		allocated_po_number varchar(64) NOT NULL DEFAULT '',
		allocated_style_code varchar(64) NOT NULL DEFAULT '',
		allocated_bulletin_id varchar(64) NOT NULL DEFAULT '',
		serial_no varchar(64) NOT NULL,
		supplier_code varchar(64) NOT NULL,
		material_sku varchar(128) NOT NULL,
		fabric_description varchar(255) NOT NULL DEFAULT '',
		content varchar(255) NOT NULL DEFAULT '',
		gsm integer NOT NULL DEFAULT 0,
		construction varchar(128) NOT NULL DEFAULT '',
		color_code varchar(64) NOT NULL,
		declared_width_mm integer NOT NULL,
		declared_length_mm bigint NOT NULL,
		shade_band varchar(32) NOT NULL,
		actual_width_mm integer,
		actual_length_mm bigint,
		defect_points integer NOT NULL DEFAULT 0,
		inspection_status varchar(16) NOT NULL DEFAULT 'PENDING',
		mapped_epc_hex varchar(96),
		grn_number varchar(64),
		grn_posted_at timestamptz,
		zone_location varchar(64) NOT NULL DEFAULT 'RECEIVING_DOCK',
		balance_length_mm bigint NOT NULL,
		source_document_id varchar(36),
		recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
		UNIQUE (tenant_id, serial_no)
	);
	CREATE TABLE public.rfid_live_tag_pool_v51 (
		tenant_id varchar(64) NOT NULL,
		epc_hex varchar(96) NOT NULL,
		nfc_uid varchar(64) NOT NULL DEFAULT '',
		human_code varchar(64) NOT NULL,
		tag_class varchar(24) NOT NULL DEFAULT 'DUAL_UHF_NFC',
		status varchar(24) NOT NULL DEFAULT 'UNUSED',
		battery_mv integer NOT NULL DEFAULT 3000,
		target_type varchar(24),
		target_id varchar(128),
		po_number varchar(64) NOT NULL DEFAULT '',
		style_code varchar(64) NOT NULL DEFAULT '',
		bulletin_code varchar(64) NOT NULL DEFAULT '',
		op_stage varchar(64) NOT NULL DEFAULT '',
		current_zone varchar(64) NOT NULL DEFAULT 'TAG_STOCK_BIN',
		current_station varchar(64) NOT NULL DEFAULT '',
		reuse_count integer NOT NULL DEFAULT 0,
		last_seen_at timestamptz NOT NULL DEFAULT clock_timestamp(),
		updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
		PRIMARY KEY (tenant_id, epc_hex),
		UNIQUE (tenant_id, human_code)
	);
	CREATE TABLE public.rfid_live_tag_events_v51 (
		id uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
		tenant_id varchar(64) NOT NULL,
		plant_id varchar(64) NOT NULL DEFAULT 'PLANT_DEFAULT',
		epc_hex varchar(96) NOT NULL,
		action varchar(24) NOT NULL,
		stage_no integer NOT NULL DEFAULT 0,
		stage_name varchar(64) NOT NULL DEFAULT '',
		target_type varchar(24) NOT NULL DEFAULT '',
		target_id varchar(128) NOT NULL DEFAULT '',
		po_number varchar(64) NOT NULL DEFAULT '',
		style_code varchar(64) NOT NULL DEFAULT '',
		bulletin_code varchar(64) NOT NULL DEFAULT '',
		gateway_id varchar(64) NOT NULL DEFAULT '',
		station_id varchar(64) NOT NULL DEFAULT '',
		zone_code varchar(64) NOT NULL DEFAULT '',
		rssi_dbm integer,
		actor_subject varchar(128) NOT NULL DEFAULT 'system',
		detail jsonb NOT NULL DEFAULT '{}'::jsonb,
		recorded_at timestamptz NOT NULL DEFAULT clock_timestamp()
	);
	CREATE TABLE public.rfid_rtls_sightings_v51 (
		id uuid PRIMARY KEY DEFAULT public.uuid_generate_v4(),
		tenant_id varchar(64) NOT NULL,
		plant_id varchar(64) NOT NULL DEFAULT 'PLANT_DEFAULT',
		gateway_id varchar(64) NOT NULL,
		reader_mode varchar(16) NOT NULL DEFAULT 'UHF_REMOTE',
		epc_hex varchar(96) NOT NULL,
		zone_code varchar(64) NOT NULL,
		rack_bin varchar(64) NOT NULL DEFAULT '',
		station_id varchar(64) NOT NULL DEFAULT '',
		rssi_dbm integer NOT NULL DEFAULT -55,
		battery_mv integer,
		observed_at timestamptz NOT NULL DEFAULT clock_timestamp()
	);`
	_, err := tx.ExecContext(ctx, ddl)
	return err
}

func ListDossiers(ctx context.Context, tx *sql.Tx, tenant, poFilter, styleFilter string) ([]StyleDossierDTO, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id::text, po_number, style_code, buyer_name, COALESCE(anchor_document_id,''),
		       locked_machines, locked_workers, sub_assemblies, rfid_stage_budget, lock_days, notes, updated_at
		FROM document_po_dossiers_v51
		WHERE tenant_id=$1 AND ($2='' OR po_number=$2) AND ($3='' OR style_code=$3)
		ORDER BY po_number ASC, style_code ASC LIMIT 150`, tenant, poFilter, styleFilter)
	if err != nil {
		return nil, err
	}
	dossiers := []StyleDossierDTO{}
	byID := map[string]*StyleDossierDTO{}
	for rows.Next() {
		var d StyleDossierDTO
		var rawMach, rawWork, rawSub, rawBudget []byte
		if err = rows.Scan(&d.ID, &d.PONumber, &d.StyleCode, &d.BuyerName, &d.AnchorDocumentID,
			&rawMach, &rawWork, &rawSub, &rawBudget, &d.LockDays, &d.Notes, &d.UpdatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		_ = json.Unmarshal(rawMach, &d.LockedMachines)
		_ = json.Unmarshal(rawWork, &d.LockedWorkers)
		_ = json.Unmarshal(rawSub, &d.SubAssemblies)
		_ = json.Unmarshal(rawBudget, &d.RFIDStageBudget)
		if d.LockedMachines == nil {
			d.LockedMachines = []string{}
		}
		if d.LockedWorkers == nil {
			d.LockedWorkers = []string{}
		}
		if d.SubAssemblies == nil {
			d.SubAssemblies = []string{}
		}
		if d.RFIDStageBudget == nil {
			d.RFIDStageBudget = map[string]int{}
		}
		d.Documents = []DossierLinkDTO{}
		dossiers = append(dossiers, d)
	}
	rows.Close()
	for i := range dossiers {
		byID[dossiers[i].ID] = &dossiers[i]
	}

	linkRows, err := tx.QueryContext(ctx, `
		SELECT l.dossier_id::text, l.document_id, COALESCE(s.filename, l.document_id), COALESCE(s.format,''), COALESCE(j.status,'EXTRACTED'), l.doc_role, l.sub_assembly, l.linked_at
		FROM document_po_dossier_links_v51 l
		LEFT JOIN document_sources_v65 s ON s.tenant_id=l.tenant_id AND s.id=l.document_id
		LEFT JOIN document_jobs_v65 j ON j.tenant_id=l.tenant_id AND j.document_id=l.document_id
		WHERE l.tenant_id=$1
		ORDER BY CASE l.doc_role
			WHEN 'ANCHOR_PO' THEN 1
			WHEN 'TECH_PACK' THEN 2
			WHEN 'OPERATION_BULLETIN' THEN 3
			WHEN 'MACHINE_ROSTER' THEN 4
			WHEN 'WORKER_SKILL_MATRIX' THEN 5
			WHEN 'MATERIAL_ROLL_SHEET' THEN 6
			WHEN 'PACKING_SHIPPING_BULLETIN' THEN 7
			ELSE 8 END, l.linked_at ASC`, tenant)
	if err == nil {
		for linkRows.Next() {
			var dID string
			var lk DossierLinkDTO
			if linkRows.Scan(&dID, &lk.DocumentID, &lk.Filename, &lk.Format, &lk.Status, &lk.DocRole, &lk.SubAssembly, &lk.LinkedAt) == nil {
				if parent := byID[dID]; parent != nil {
					parent.Documents = append(parent.Documents, lk)
				}
			}
		}
		linkRows.Close()
	}
	return dossiers, nil
}

func UpsertDossier(ctx context.Context, tx *sql.Tx, tenant string, in UpsertDossierInput) (string, int, error) {
	bMach, _ := json.Marshal(in.LockedMachines)
	bWork, _ := json.Marshal(in.LockedWorkers)
	bSub, _ := json.Marshal(in.SubAssemblies)
	bRfid, _ := json.Marshal(in.RFIDStageBudget)

	var dossierID string
	err := tx.QueryRowContext(ctx, `
		INSERT INTO document_po_dossiers_v51 (
			tenant_id, po_number, style_code, buyer_name, anchor_document_id,
			locked_machines, locked_workers, sub_assemblies, rfid_stage_budget, lock_days, notes, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7::jsonb, $8::jsonb, $9::jsonb, $10, $11, clock_timestamp())
		ON CONFLICT (tenant_id, po_number, style_code) DO UPDATE SET
			buyer_name = CASE WHEN EXCLUDED.buyer_name <> '' THEN EXCLUDED.buyer_name ELSE document_po_dossiers_v51.buyer_name END,
			anchor_document_id = COALESCE(EXCLUDED.anchor_document_id, document_po_dossiers_v51.anchor_document_id),
			locked_machines = CASE WHEN jsonb_array_length(EXCLUDED.locked_machines) > 0 THEN EXCLUDED.locked_machines ELSE document_po_dossiers_v51.locked_machines END,
			locked_workers = CASE WHEN jsonb_array_length(EXCLUDED.locked_workers) > 0 THEN EXCLUDED.locked_workers ELSE document_po_dossiers_v51.locked_workers END,
			sub_assemblies = CASE WHEN jsonb_array_length(EXCLUDED.sub_assemblies) > 0 THEN EXCLUDED.sub_assemblies ELSE document_po_dossiers_v51.sub_assemblies END,
			rfid_stage_budget = EXCLUDED.rfid_stage_budget,
			lock_days = EXCLUDED.lock_days,
			notes = CASE WHEN EXCLUDED.notes <> '' THEN EXCLUDED.notes ELSE document_po_dossiers_v51.notes END,
			updated_at = clock_timestamp()
		RETURNING id::text`,
		tenant, in.PONumber, in.StyleCode, in.BuyerName, in.AnchorDocumentID,
		string(bMach), string(bWork), string(bSub), string(bRfid), in.LockDays, in.Notes).Scan(&dossierID)
	if err != nil {
		return "", 0, err
	}
	linked := 0
	for _, lk := range in.Links {
		if _, err = tx.ExecContext(ctx, `
			INSERT INTO document_po_dossier_links_v51 (tenant_id, dossier_id, document_id, doc_role, sub_assembly)
			VALUES ($1, $2::uuid, $3, $4, $5)
			ON CONFLICT (tenant_id, dossier_id, document_id, doc_role) DO UPDATE SET
				sub_assembly = EXCLUDED.sub_assembly,
				linked_at = clock_timestamp()`,
			tenant, dossierID, lk.DocumentID, lk.DocRole, lk.SubAssembly); err == nil {
			linked++
		}
	}
	return dossierID, linked, nil
}

func ListTagPool(ctx context.Context, tx *sql.Tx, tenant, poFilter, styleFilter string) (map[string]int, []map[string]any, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT epc_hex, nfc_uid, human_code, tag_class, status, battery_mv,
		       COALESCE(target_type,''), COALESCE(target_id,''), po_number, style_code, bulletin_code, op_stage,
		       current_zone, current_station, reuse_count, last_seen_at
		FROM rfid_live_tag_pool_v51
		WHERE tenant_id=$1
		  AND ($2='' OR po_number=$2 OR po_number='GENERAL_STOCK' OR po_number='')
		  AND ($3='' OR style_code=$3 OR style_code='')
		ORDER BY status ASC, human_code ASC LIMIT 300`, tenant, poFilter, styleFilter)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	tags := []map[string]any{}
	counts := map[string]int{"UNUSED": 0, "MAPPED": 0, "RELEASED": 0, "FAULTY_LOW_BATTERY": 0}
	for rows.Next() {
		var epc, nfc, code, tClass, status, tType, tID, po, st, bul, stg, zone, station string
		var batt, reuse int
		var seen time.Time
		if rows.Scan(&epc, &nfc, &code, &tClass, &status, &batt, &tType, &tID, &po, &st, &bul, &stg, &zone, &station, &reuse, &seen) == nil {
			counts[status]++
			tags = append(tags, map[string]any{
				"epc_hex": epc, "nfc_uid": nfc, "human_code": code, "tag_class": tClass,
				"status": status, "battery_mv": batt, "target_type": tType, "target_id": tID,
				"po_number": po, "style_code": st, "bulletin_code": bul, "op_stage": stg,
				"current_zone": zone, "current_station": station,
				"reuse_count": reuse, "last_seen_at": seen,
			})
		}
	}
	return counts, tags, nil
}

func ApplyTagPoolAction(ctx context.Context, tx *sql.Tx, tenant string, in TagPoolActionInput) (string, error) {
	var err error
	switch in.Action {
	case "ENROLL":
		tagClass := nonEmpty(in.TagClass, "DUAL_UHF_NFC")
		humanCode := in.HumanCode
		if humanCode == "" {
			humanCode = "FOB-" + in.EPCHex[len(in.EPCHex)-6:]
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO rfid_live_tag_pool_v51 (tenant_id, epc_hex, nfc_uid, human_code, tag_class, status, battery_mv, current_zone)
			VALUES ($1, $2, $3, $4, $5, 'UNUSED', $6, 'TAG_STOCK_BIN')
			ON CONFLICT (tenant_id, epc_hex) DO UPDATE SET
				nfc_uid = EXCLUDED.nfc_uid,
				battery_mv = EXCLUDED.battery_mv,
				updated_at = clock_timestamp()`,
			tenant, in.EPCHex, strings.ToUpper(strings.TrimSpace(in.NFCUID)), humanCode, tagClass, in.BatteryMV)
	case "MAP":
		var curStatus string
		err = tx.QueryRowContext(ctx, `SELECT status FROM rfid_live_tag_pool_v51 WHERE tenant_id=$1 AND epc_hex=$2 FOR UPDATE`, tenant, in.EPCHex).Scan(&curStatus)
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrTagNotFound
		}
		if err != nil {
			return "", err
		}
		if curStatus != "UNUSED" {
			return curStatus, ErrTagNotUnused
		}
		_, err = tx.ExecContext(ctx, `
			UPDATE rfid_live_tag_pool_v51
			SET status='MAPPED', target_type=$3, target_id=$4, po_number=$5, style_code=$6, bulletin_code=$7, op_stage=$8,
			    current_zone=$9, current_station=$10, updated_at=clock_timestamp(), last_seen_at=clock_timestamp()
			WHERE tenant_id=$1 AND epc_hex=$2`,
			tenant, in.EPCHex, in.TargetType, in.TargetID, nonEmpty(in.PONumber, "GENERAL_STOCK"),
			in.StyleCode, in.BulletinCode, in.OpStage, nonEmpty(in.ZoneCode, "INSPECTION_MAPPING"), in.StationID)
	case "ALLOCATE_PO":
		_, err = tx.ExecContext(ctx, `
			UPDATE rfid_live_tag_pool_v51
			SET po_number=$3, style_code=$4, bulletin_code=$5, op_stage=$6, updated_at=clock_timestamp()
			WHERE tenant_id=$1 AND epc_hex=$2`,
			tenant, in.EPCHex, in.PONumber, in.StyleCode, in.BulletinCode, in.OpStage)
		_, _ = tx.ExecContext(ctx, `
			UPDATE store_supplier_roll_sheets_v51
			SET allocated_po_number=$3, allocated_style_code=$4, allocated_bulletin_id=$5
			WHERE tenant_id=$1 AND mapped_epc_hex=$2`,
			tenant, in.EPCHex, in.PONumber, in.StyleCode, in.BulletinCode)
	case "RELEASE", "RETURN_TO_UNUSED":
		nextStatus := "RELEASED"
		nextZone := "CUTTING_RETURN_TRAY"
		if in.Action == "RETURN_TO_UNUSED" {
			nextStatus = "UNUSED"
			nextZone = "TAG_STOCK_BIN"
		}
		_, err = tx.ExecContext(ctx, `
			UPDATE rfid_live_tag_pool_v51
			SET status=$3,
			    target_type = CASE WHEN $3='UNUSED' THEN NULL ELSE target_type END,
			    target_id   = CASE WHEN $3='UNUSED' THEN NULL ELSE target_id END,
			    po_number   = CASE WHEN $3='UNUSED' THEN '' ELSE po_number END,
			    style_code  = CASE WHEN $3='UNUSED' THEN '' ELSE style_code END,
			    bulletin_code = CASE WHEN $3='UNUSED' THEN '' ELSE bulletin_code END,
			    op_stage    = CASE WHEN $3='UNUSED' THEN '' ELSE op_stage END,
			    current_zone=$4,
			    reuse_count = CASE WHEN $3='UNUSED' THEN reuse_count + 1 ELSE reuse_count END,
			    updated_at=clock_timestamp()
			WHERE tenant_id=$1 AND epc_hex=$2`, tenant, in.EPCHex, nextStatus, nextZone)
	case "MARK_FAULTY":
		_, err = tx.ExecContext(ctx, `
			UPDATE rfid_live_tag_pool_v51
			SET status='FAULTY_LOW_BATTERY', battery_mv=$3, current_zone='QUARANTINE_TRAY', updated_at=clock_timestamp()
			WHERE tenant_id=$1 AND epc_hex=$2`, tenant, in.EPCHex, in.BatteryMV)
	default:
		return "", ErrUnsupportedAction
	}
	if err != nil {
		return "", err
	}
	_, _ = tx.ExecContext(ctx, `
		INSERT INTO rfid_live_tag_events_v51 (tenant_id, epc_hex, action, target_type, target_id, po_number, style_code, bulletin_code, zone_code, station_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		tenant, in.EPCHex, in.Action, in.TargetType, in.TargetID, in.PONumber, in.StyleCode, in.BulletinCode, in.ZoneCode, in.StationID)
	return "", nil
}

func ListSupplierRollSheets(ctx context.Context, tx *sql.Tx, tenant, poFilter string) ([]map[string]any, map[string]int, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT po_number, allocated_po_number, allocated_style_code, allocated_bulletin_id,
		       serial_no, supplier_code, material_sku, fabric_description, content, gsm, construction,
		       color_code, declared_width_mm, declared_length_mm, shade_band,
		       COALESCE(actual_width_mm,0), COALESCE(actual_length_mm,0), defect_points,
		       inspection_status, COALESCE(mapped_epc_hex,''), COALESCE(grn_number,''), zone_location, balance_length_mm
		FROM store_supplier_roll_sheets_v51
		WHERE tenant_id=$1 AND ($2='' OR po_number=$2 OR allocated_po_number=$2 OR po_number='GENERAL_STOCK')
		ORDER BY serial_no ASC LIMIT 300`, tenant, poFilter)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	rolls := []map[string]any{}
	mappedCount, shortCount, claimCount := 0, 0, 0
	for rows.Next() {
		var poNum, allocPO, allocStyle, allocBul, serial, sup, sku, desc, content, constr, color, shade, status, epc, grn, zone string
		var gsm, decW, actW, pts int
		var decL, actL, balL int64
		if rows.Scan(&poNum, &allocPO, &allocStyle, &allocBul, &serial, &sup, &sku, &desc, &content, &gsm, &constr, &color, &decW, &decL, &shade, &actW, &actL, &pts, &status, &epc, &grn, &zone, &balL) == nil {
			if epc != "" {
				mappedCount++
			} else {
				shortCount++
			}
			if status == "CLAIM" {
				claimCount++
			}
			rolls = append(rolls, map[string]any{
				"po_number": poNum, "allocated_po_number": allocPO, "allocated_style_code": allocStyle, "allocated_bulletin_id": allocBul,
				"serial_no": serial, "supplier_code": sup, "material_sku": sku,
				"fabric_description": desc, "content": content, "gsm": gsm, "construction": constr,
				"color_code": color, "declared_width_mm": decW, "declared_length_mm": decL,
				"shade_band": shade, "actual_width_mm": actW, "actual_length_mm": actL,
				"defect_points": pts, "inspection_status": status, "mapped_epc_hex": epc,
				"grn_number": grn, "zone_location": zone, "balance_length_mm": balL,
			})
		}
	}
	recon := map[string]int{
		"sheet_total":   len(rolls),
		"mapped_grn":    mappedCount,
		"short_missing": shortCount,
		"claims":        claimCount,
	}
	return rolls, recon, nil
}

func ImportSupplierRollSheets(ctx context.Context, tx *sql.Tx, tenant, poNumber string, rolls []SupplierRollInput) int {
	po := nonEmpty(poNumber, "GENERAL_STOCK")
	imported := 0
	for _, rl := range rolls {
		if rl.SerialNo == "" || rl.DeclaredLengthMM <= 0 || rl.DeclaredWidthMM < 100 {
			continue
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO store_supplier_roll_sheets_v51 (
				tenant_id, po_number, serial_no, supplier_code, material_sku, fabric_description,
				content, gsm, construction, color_code, declared_width_mm, declared_length_mm,
				shade_band, balance_length_mm
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$12)
			ON CONFLICT (tenant_id, serial_no) DO NOTHING`,
			tenant, po, rl.SerialNo, rl.SupplierCode, rl.MaterialSKU, rl.FabricDescription,
			rl.Content, rl.GSM, rl.Construction, rl.ColorCode, rl.DeclaredWidthMM, rl.DeclaredLengthMM, rl.ShadeBand); err == nil {
			imported++
		}
	}
	return imported
}

func ListRTLSEvents(ctx context.Context, tx *sql.Tx, tenant, poFilter, styleFilter string) ([]map[string]any, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT stage_no, stage_name, epc_hex, action, target_type, target_id, po_number, style_code, bulletin_code, gateway_id, station_id, zone_code, COALESCE(rssi_dbm,-50), recorded_at
		FROM rfid_live_tag_events_v51
		WHERE tenant_id=$1
		  AND ($2='' OR po_number=$2 OR po_number='GENERAL_STOCK')
		  AND ($3='' OR style_code=$3 OR style_code='')
		ORDER BY recorded_at DESC LIMIT 200`, tenant, poFilter, styleFilter)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []map[string]any{}
	for rows.Next() {
		var stg, rssi int
		var stgName, epc, act, tType, tID, po, st, bul, gw, stn, zn string
		var rec time.Time
		if rows.Scan(&stg, &stgName, &epc, &act, &tType, &tID, &po, &st, &bul, &gw, &stn, &zn, &rssi, &rec) == nil {
			events = append(events, map[string]any{
				"stage_no": stg, "stage_name": stgName, "epc_hex": epc, "action": act,
				"target_type": tType, "target_id": tID, "po_number": po, "style_code": st, "bulletin_code": bul,
				"gateway_id": gw, "station_id": stn, "zone_code": zn, "rssi_dbm": rssi, "recorded_at": rec,
			})
		}
	}
	return events, nil
}

func RecordRTLSSighting(ctx context.Context, tx *sql.Tx, tenant string, in RTLSSightingInput) {
	_, _ = tx.ExecContext(ctx, `
		INSERT INTO rfid_rtls_sightings_v51 (tenant_id, gateway_id, reader_mode, epc_hex, zone_code, rack_bin, station_id, rssi_dbm, battery_mv)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NULLIF($9,0))`,
		tenant, nonEmpty(in.GatewayID, "GW-STORE-01"), nonEmpty(in.ReaderMode, "UHF_REMOTE"),
		in.EPCHex, in.ZoneCode, in.RackBin, in.StationID, in.RSSIDBm, in.BatteryMV)
	_, _ = tx.ExecContext(ctx, `
		UPDATE rfid_live_tag_pool_v51
		SET current_zone=$3, current_station=$4, last_seen_at=clock_timestamp(), updated_at=clock_timestamp()
		WHERE tenant_id=$1 AND epc_hex=$2`, tenant, in.EPCHex, in.ZoneCode, in.StationID)
	_, _ = tx.ExecContext(ctx, `
		UPDATE store_supplier_roll_sheets_v51
		SET zone_location=$3
		WHERE tenant_id=$1 AND mapped_epc_hex=$2`, tenant, in.EPCHex, nonEmpty(in.RackBin, in.ZoneCode))
}

func RunRFIDExperiment(ctx context.Context, tx *sql.Tx, tenant string, in ExperimentInput) ExperimentResult {
	makeEPC := func(prefix string, seq int) string {
		h := sha256.Sum256([]byte(fmt.Sprintf("%s:%s:%s:%s:%d", tenant, in.PONumber, in.StyleCode, prefix, seq)))
		return strings.ToUpper(prefix + hex.EncodeToString(h[:])[:24-len(prefix)])
	}
	recordStage := func(stageNo int, stageName, epc, action, tType, tID, poScope, stScope, bulScope, gw, stn, zone string, rssi int) {
		_, _ = tx.ExecContext(ctx, `
			INSERT INTO rfid_live_tag_events_v51 (
				tenant_id, epc_hex, action, stage_no, stage_name, target_type, target_id,
				po_number, style_code, bulletin_code, gateway_id, station_id, zone_code, rssi_dbm
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
			tenant, epc, action, stageNo, stageName, tType, tID, poScope, stScope, bulScope, gw, stn, zone, rssi)
	}

	for i := 1; i <= in.RollCount+1; i++ {
		serial := fmt.Sprintf("ROLL-%s-%04d", in.StyleCode, i)
		decLen := int64(150000)
		decWid := 1480
		shade := "A"
		if i > (in.RollCount+1)/2 {
			shade = "B"
		}
		_, _ = tx.ExecContext(ctx, `
			INSERT INTO store_supplier_roll_sheets_v51 (
				tenant_id, po_number, serial_no, supplier_code, material_sku, fabric_description,
				content, gsm, construction, color_code, declared_width_mm, declared_length_mm,
				shade_band, balance_length_mm
			) VALUES ($1,'GENERAL_STOCK',$2,'MEGCOU-8015553','60570-BISTRETCH-SS89','Bi-Stretch Twill Wicking','73% Poly 21% Rayon 6% Spandex',215,'Twill Woven',$3,$4,$5,$6,$5)
			ON CONFLICT (tenant_id, serial_no) DO UPDATE SET balance_length_mm=EXCLUDED.balance_length_mm`,
			tenant, serial, in.ColorCode, decWid, decLen, shade)

		if i == in.RollCount+1 {
			continue
		}
		epc := makeEPC("F0B100", i)
		nfc := fmt.Sprintf("04A1B2%08X", i)
		human := fmt.Sprintf("LIVE-ROLL-%03d", i)
		_, _ = tx.ExecContext(ctx, `
			INSERT INTO rfid_live_tag_pool_v51 (
				tenant_id, epc_hex, nfc_uid, human_code, tag_class, status, battery_mv,
				target_type, target_id, po_number, style_code, bulletin_code, op_stage, current_zone, current_station
			) VALUES ($1,$2,$3,$4,'LIVE_RTLS','MAPPED',3100,'ROLL',$5,'GENERAL_STOCK','','','STORE_INVENTORY','INSPECTION_BAY','INSP-TABLE-01')
			ON CONFLICT (tenant_id, epc_hex) DO UPDATE SET status='MAPPED', target_type='ROLL', target_id=$5, po_number='GENERAL_STOCK'`,
			tenant, epc, nfc, human, serial)
		recordStage(2, "Stage 2a · PO-Independent Store Roll Inspection & Live RFID Map", epc, "MAP", "ROLL", serial, "GENERAL_STOCK", "", "", "GW-INSP-01", "INSP-TABLE-01", "INSPECTION_BAY", -41)

		rackBin := fmt.Sprintf("RACK-A-BAY-%02d", (i%4)+1)
		actWid, actLen, pts, inspStatus := decWid, decLen, 4, "PASS"
		if i == in.RollCount {
			actWid = 1440
			actLen = 143000
			pts = 28
			inspStatus = "CLAIM"
		}
		grn := fmt.Sprintf("GRN-%s-%02d", in.StyleCode, i)
		_, _ = tx.ExecContext(ctx, `
			UPDATE store_supplier_roll_sheets_v51
			SET actual_width_mm=$3, actual_length_mm=$4, defect_points=$5, inspection_status=$6,
			    mapped_epc_hex=$7, grn_number=$8, grn_posted_at=clock_timestamp(),
			    allocated_po_number=$9, allocated_style_code=$10, allocated_bulletin_id=$11,
			    zone_location=$12, balance_length_mm=$4
			WHERE tenant_id=$1 AND serial_no=$2`,
			tenant, serial, actWid, actLen, pts, inspStatus, epc, grn, in.PONumber, in.StyleCode, in.BulletinCode, rackBin)
		_, _ = tx.ExecContext(ctx, `
			UPDATE rfid_live_tag_pool_v51
			SET po_number=$3, style_code=$4, bulletin_code=$5, op_stage='STAGE_3_STORE_ALLOCATED', current_zone=$6
			WHERE tenant_id=$1 AND epc_hex=$2`,
			tenant, epc, in.PONumber, in.StyleCode, in.BulletinCode, rackBin)
		recordStage(3, "Stage 3 · Store Roll Allocated to PO/Style/Bulletin & Relaxed", epc, "ALLOCATE_PO", "ROLL", serial, in.PONumber, in.StyleCode, in.BulletinCode, "GW-STORE-RTLS-01", "STORE-AISLE-A", rackBin, -46)

		if i < in.RollCount-1 {
			_, _ = tx.ExecContext(ctx, `
				UPDATE store_supplier_roll_sheets_v51 SET balance_length_mm=0, zone_location='CUTTING_CONSUMED'
				WHERE tenant_id=$1 AND serial_no=$2`, tenant, serial)
			_, _ = tx.ExecContext(ctx, `
				UPDATE rfid_live_tag_pool_v51
				SET status='UNUSED', target_type=NULL, target_id=NULL, po_number='', style_code='', bulletin_code='', op_stage='',
				    current_zone='TAG_STOCK_BIN', current_station='CUT-TABLE-01', reuse_count=reuse_count+1, updated_at=clock_timestamp()
				WHERE tenant_id=$1 AND epc_hex=$2`, tenant, epc)
			recordStage(4, "Stage 4 · Roll Consumed & Live Tag Recycled to Global UNUSED Pool", epc, "RETURN_TO_UNUSED", "ROLL", serial, in.PONumber, in.StyleCode, in.BulletinCode, "GW-CUT-01", "CUT-TABLE-01", "TAG_STOCK_BIN", -38)
		} else {
			_, _ = tx.ExecContext(ctx, `
				UPDATE store_supplier_roll_sheets_v51 SET balance_length_mm=18500, allocated_po_number='', zone_location='STORE_ENDBIT_RACK'
				WHERE tenant_id=$1 AND serial_no=$2`, tenant, serial)
			recordStage(4, "Stage 4 · Part-Roll End-Bit Returned to Store (Available for Next PO)", epc, "STAGE_DEPART", "ROLL", serial, "GENERAL_STOCK", in.StyleCode, in.BulletinCode, "GW-CUT-01", "CUT-TABLE-01", "STORE_ENDBIT_RACK", -44)
		}
	}

	sizes := []string{"30", "32", "34", "36", "38", "40", "42"}
	for b := 1; b <= in.BundleCount; b++ {
		sz := sizes[(b-1)%len(sizes)]
		bundleID := fmt.Sprintf("B-%s-%s-%s-%03d", in.PONumber, in.StyleCode, sz, b)
		epc := makeEPC("CB08F0", b)
		nfc := fmt.Sprintf("04C5D6%08X", b)
		human := fmt.Sprintf("FOB-%s-%03d", in.StyleCode, b)

		_, _ = tx.ExecContext(ctx, `
			INSERT INTO rfid_live_tag_pool_v51 (
				tenant_id, epc_hex, nfc_uid, human_code, tag_class, status, battery_mv,
				target_type, target_id, po_number, style_code, bulletin_code, op_stage, current_zone, current_station
			) VALUES ($1,$2,$3,$4,'DUAL_UHF_NFC','MAPPED',0,'BUNDLE',$5,$6,$7,$8,'SEWING_LINE','BUNDLING_DESK','BND-ENC-01')
			ON CONFLICT (tenant_id, epc_hex) DO UPDATE SET status='MAPPED', target_type='BUNDLE', target_id=$5, po_number=$6, style_code=$7, bulletin_code=$8`,
			tenant, epc, nfc, human, bundleID, in.PONumber, in.StyleCode, in.BulletinCode)

		recordStage(5, "Stage 5 · Bundling Desk RFID Encode ("+in.StyleCode+")", epc, "MAP", "BUNDLE", bundleID, in.PONumber, in.StyleCode, in.BulletinCode, "GW-BND-01", "BND-ENC-01", "BUNDLING_DESK", -32)
		recordStage(8, "Stage 8 · Sewing Station NFC Puck Tap (Sub-Assembly: Fly & Pocket)", epc, "STAGE_ARRIVE", "BUNDLE", bundleID, in.PONumber, in.StyleCode, in.BulletinCode, "NFC-PUCK-L14-S03", "L14-ST03-SNLS", "SEWING_LINE_14", -28)
		recordStage(8, "Stage 8 · Sewing Station NFC Puck Tap (Sub-Assembly: Waistband)", epc, "STAGE_ARRIVE", "BUNDLE", bundleID, in.PONumber, in.StyleCode, in.BulletinCode, "NFC-PUCK-L14-S09", "L14-ST09-WB", "SEWING_LINE_14", -29)
		recordStage(9, "Stage 9 · Inline & End-Line QC Table Reader", epc, "SCAN_SIGHTING", "BUNDLE", bundleID, in.PONumber, in.StyleCode, in.BulletinCode, "NFC-PUCK-L14-QC", "L14-QC-01", "INLINE_QC", -31)
		recordStage(12, "Stage 12 · Finishing Trim & Steam Press Portal", epc, "STAGE_ARRIVE", "BUNDLE", bundleID, in.PONumber, in.StyleCode, in.BulletinCode, "GW-FINISH-01", "FIN-PRESS-02", "FINISHING_FLOOR", -45)
		recordStage(13, "Stage 13 · Final AQL Pass & Bundle Fob Returned to Global UNUSED Pool", epc, "RETURN_TO_UNUSED", "BUNDLE", bundleID, in.PONumber, in.StyleCode, in.BulletinCode, "NFC-PUCK-AQL-01", "AQL-DESK-01", "TAG_STOCK_BIN", -30)

		_, _ = tx.ExecContext(ctx, `
			UPDATE rfid_live_tag_pool_v51
			SET status='UNUSED', target_type=NULL, target_id=NULL, po_number='', style_code='', bulletin_code='', op_stage='',
			    current_zone='TAG_STOCK_BIN', current_station='AQL-DESK-01', reuse_count=reuse_count+1, updated_at=clock_timestamp()
			WHERE tenant_id=$1 AND epc_hex=$2`, tenant, epc)
	}

	assets := []struct{ code, tType, zone string }{
		{"A-TROLLEY-01", "TROLLEY", "SEWING_TO_FINISHING_CORRIDOR"},
		{"A-SNLS-0311", "MACHINE", "SEWING_LINE_14_ST03"},
		{"A-WB-0902", "MACHINE", "SEWING_LINE_14_ST09"},
		{"A-FORKLIFT-01", "FORKLIFT", "DISPATCH_DOCK_BAY_1"},
	}
	for idx, a := range assets {
		epc := makeEPC("RT1500", idx+1)
		_, _ = tx.ExecContext(ctx, `
			INSERT INTO rfid_live_tag_pool_v51 (
				tenant_id, epc_hex, human_code, tag_class, status, battery_mv,
				target_type, target_id, po_number, style_code, bulletin_code, op_stage, current_zone
			) VALUES ($1,$2,$3,'LIVE_RTLS','MAPPED',2980,$4,$3,$5,$6,$7,'ASSET_LOCKED',$8)
			ON CONFLICT (tenant_id, epc_hex) DO UPDATE SET po_number=$5, style_code=$6, bulletin_code=$7, current_zone=$8`,
			tenant, epc, a.code, a.tType, in.PONumber, in.StyleCode, in.BulletinCode, a.zone)
		recordStage(11, "Stage 11 · Bulletin-Locked Machine/Trolley RTLS Telemetry", epc, "SCAN_SIGHTING", a.tType, a.code, in.PONumber, in.StyleCode, in.BulletinCode, "GW-CEILING-RTLS", a.code, a.zone, -52)
	}

	sgtinSamples := []string{}
	for c := 1; c <= in.CartonCount; c++ {
		cartonCode := fmt.Sprintf("SSCC-%s-%04d", in.StyleCode, c)
		cartonEPC := makeEPC("307400", c)
		for g := 1; g <= 4; g++ {
			serialNo := int64((c-1)*100 + g)
			sgtin, err := pkgrfid.EncodeSGTIN96("0614141", 3001, serialNo)
			if err != nil {
				sgtin = makeEPC("303400", int(serialNo))
			}
			if len(sgtinSamples) < 6 {
				sgtinSamples = append(sgtinSamples, sgtin)
			}
			garmentSerial := fmt.Sprintf("%s-%s-G-%04d", in.PONumber, in.StyleCode, serialNo)
			recordStage(14, "Stage 14 · Garment SGTIN-96 Hangtag & Polybag Encode", sgtin, "MAP", "GARMENT", garmentSerial, in.PONumber, in.StyleCode, in.BulletinCode, "PRINTER-ENC-01", "PACK-TAG-01", "POLYBAG_STATION", -33)
		}
		_, _ = tx.ExecContext(ctx, `
			INSERT INTO rfid_live_tag_pool_v51 (
				tenant_id, epc_hex, human_code, tag_class, status, battery_mv,
				target_type, target_id, po_number, style_code, bulletin_code, op_stage, current_zone, current_station
			) VALUES ($1,$2,$3,'SSCC96_CARTON','MAPPED',0,'CARTON',$3,$4,$5,$6,'DOCK_DISPATCH','DISPATCH_DOCK','DOCK-DOOR-01')
			ON CONFLICT (tenant_id, epc_hex) DO UPDATE SET current_zone='DISPATCH_DOCK'`,
			tenant, cartonEPC, cartonCode, in.PONumber, in.StyleCode, in.BulletinCode)
		recordStage(15, "Stage 15 · Carton UHF Tunnel Check (24 pcs)", cartonEPC, "STAGE_ARRIVE", "CARTON", cartonCode, in.PONumber, in.StyleCode, in.BulletinCode, "TUNNEL-PACK-01", "PACK-TUNNEL-01", "PACKING_LINE_1", -36)
		recordStage(17, "Stage 17 · Dispatch Dock Portal Scan & ASN Confirmation", cartonEPC, "STAGE_DEPART", "CARTON", cartonCode, in.PONumber, in.StyleCode, in.BulletinCode, "PORTAL-DOCK-01", "DOCK-DOOR-01", "CONTAINER_SEALED", -39)
	}

	return ExperimentResult{
		SupplierSheetRolls:  in.RollCount + 1,
		MappedLiveRollTags:  in.RollCount,
		RollsRecycledUnused: in.RollCount - 2,
		EndbitRollsRetained: 2,
		BundlesCycled:       in.BundleCount,
		RTLSMovableAssets:   len(assets),
		GarmentsSGTIN96:     in.CartonCount * 4,
		CartonsDispatched:   in.CartonCount,
		SampleSGTIN96EPCs:   sgtinSamples,
	}
}
