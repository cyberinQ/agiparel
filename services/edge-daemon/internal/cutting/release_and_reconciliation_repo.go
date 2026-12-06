// Author: Sunil Jain, CyberinQ LLC
// Domain repository for cutting-to-sewing dual-witness releases and F3.2 part/consumption reconciliation.
// All methods accept an active tenant-scoped *sql.Tx to preserve PostgreSQL RLS.
package cutting

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type ReleaseEntryRow struct {
	LabelCode      string `json:"label_code"`
	EPCHex         string `json:"epc_hex"`
	HumanProofID   string `json:"human_proof_id"`
	ReaderGateway  string `json:"reader_gateway"`
	ReaderEventID  string `json:"reader_event_id"`
	ReaderEventSHA string `json:"reader_event_sha256"`
}

type ReleaseIssueRow struct {
	IssueID     string `json:"issue_id"`
	RollID      string `json:"roll_id"`
	AllocatedMM int64  `json:"allocated_mm"`
}

type ReleaseEvidenceData struct {
	DraftID         string
	SnapshotSHA     string
	ConsumptionMM   int64
	BundleCount     int
	Released        bool
	HumanWitnessed  int
	GatewayReported int
	Entries         []ReleaseEntryRow
	Issues          []ReleaseIssueRow
	IssueCount      int
	AttributedMM    int64
	ForeignPlant    int
}

type ReleaseStatusCounts struct {
	SpreadID        string
	Expected        int
	HumanWitnessed  int
	GatewayReported int
	Matched         int
	Released        int
}

type ReleaseInsert struct {
	PlantID       string
	SpreadID      string
	DraftID       string
	EvidenceSHA   string
	SupSubject    string
	QualSubject   string
	SupProofID    string
	QualProofID   string
	SupAssertSHA  string
	QualAssertSHA string
	BundleCount   int
}

func LoadReleaseEvidenceData(ctx context.Context, tx *sql.Tx, tenant, plant, spreadID string) (ReleaseEvidenceData, error) {
	out := ReleaseEvidenceData{
		Entries: []ReleaseEntryRow{},
		Issues:  []ReleaseIssueRow{},
	}
	var relCount int
	err := tx.QueryRowContext(ctx, `
		SELECT s.lay_draft_id::text, s.draft_snapshot_sha256, s.reported_consumption_mm,
		       (SELECT count(*)::int FROM cut_bundle_drafts_v8 b WHERE b.tenant_id=s.tenant_id AND b.lay_draft_id=s.lay_draft_id),
		       (SELECT count(*)::int FROM cut_sewing_releases_v8 x WHERE x.tenant_id=s.tenant_id AND x.spread_report_id=s.id)
		FROM cut_spread_reports_v8 s WHERE s.tenant_id=$1 AND s.id=$2::uuid`, tenant, spreadID).Scan(
		&out.DraftID, &out.SnapshotSHA, &out.ConsumptionMM, &out.BundleCount, &relCount)
	if err != nil {
		return out, err
	}
	out.Released = relCount != 0

	if err = tx.QueryRowContext(ctx, `
		SELECT count(*)::int FROM cut_bundle_scan_witnesses_v8
		WHERE tenant_id=$1 AND spread_report_id=$2::uuid AND plant_id=$3`, tenant, spreadID, plant).Scan(&out.HumanWitnessed); err != nil {
		return out, err
	}
	if err = tx.QueryRowContext(ctx, `
		SELECT count(*)::int FROM cut_reader_events_v8
		WHERE tenant_id=$1 AND spread_report_id=$2::uuid AND plant_id=$3`, tenant, spreadID, plant).Scan(&out.GatewayReported); err != nil {
		return out, err
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT b.label_code, w.epc_hex, w.scanner_proof_id, g.gateway_id, g.event_id, g.event_sha256
		FROM cut_bundle_drafts_v8 b
		JOIN cut_bundle_scan_witnesses_v8 w ON w.tenant_id=b.tenant_id AND w.lay_draft_id=b.lay_draft_id AND w.label_code=b.label_code AND w.plant_id=$3
		JOIN cut_reader_events_v8 g ON g.tenant_id=w.tenant_id AND g.spread_report_id=w.spread_report_id AND g.label_code=w.label_code AND g.epc_hex=w.epc_hex AND g.plant_id=$3
		JOIN cut_reader_gateways_v8 device ON device.tenant_id=g.tenant_id AND device.gateway_id=g.gateway_id AND device.enabled AND device.plant_id=$3
		WHERE b.tenant_id=$1 AND b.lay_draft_id=$2::uuid AND w.spread_report_id=$4::uuid
		ORDER BY b.label_code`, tenant, out.DraftID, plant, spreadID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var entry ReleaseEntryRow
		if err = rows.Scan(&entry.LabelCode, &entry.EPCHex, &entry.HumanProofID, &entry.ReaderGateway, &entry.ReaderEventID, &entry.ReaderEventSHA); err != nil {
			break
		}
		out.Entries = append(out.Entries, entry)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return out, err
	}

	if err = tx.QueryRowContext(ctx, `
		SELECT count(*)::int, COALESCE(sum(a.allocated_mm),0)::bigint,
		       count(*) FILTER(WHERE sr.plant_id<>$3)::int
		FROM cut_spread_issue_allocations_v8 a
		JOIN material_issues_v5 i ON i.tenant_id=a.tenant_id AND i.id=a.issue_id
		JOIN store_rolls sr ON sr.tenant_id=i.tenant_id AND sr.id=i.roll_id
		WHERE a.tenant_id=$1 AND a.spread_report_id=$2::uuid`, tenant, spreadID, plant).Scan(&out.IssueCount, &out.AttributedMM, &out.ForeignPlant); err != nil {
		return out, err
	}

	issueRows, err := tx.QueryContext(ctx, `
		SELECT a.issue_id::text, i.roll_id, a.allocated_mm
		FROM cut_spread_issue_allocations_v8 a
		JOIN material_issues_v5 i ON i.tenant_id=a.tenant_id AND i.id=a.issue_id
		WHERE a.tenant_id=$1 AND a.spread_report_id=$2::uuid
		ORDER BY a.issue_id::text`, tenant, spreadID)
	if err != nil {
		return out, err
	}
	for issueRows.Next() {
		var item ReleaseIssueRow
		if err = issueRows.Scan(&item.IssueID, &item.RollID, &item.AllocatedMM); err != nil {
			break
		}
		out.Issues = append(out.Issues, item)
	}
	if err == nil {
		err = issueRows.Err()
	}
	issueRows.Close()
	return out, err
}

func LoadReleaseStatusByDraft(ctx context.Context, tx *sql.Tx, tenant, draftID string) (ReleaseStatusCounts, error) {
	var out ReleaseStatusCounts
	err := tx.QueryRowContext(ctx, `
		SELECT id::text FROM cut_spread_reports_v8
		WHERE tenant_id=$1 AND lay_draft_id=$2::uuid`, tenant, draftID).Scan(&out.SpreadID)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrNotFound
	}
	if err != nil {
		return out, err
	}
	err = tx.QueryRowContext(ctx, `
		SELECT
			(SELECT count(*) FROM cut_bundle_drafts_v8 b WHERE b.tenant_id=s.tenant_id AND b.lay_draft_id=s.lay_draft_id),
			(SELECT count(*) FROM cut_bundle_scan_witnesses_v8 w WHERE w.tenant_id=s.tenant_id AND w.spread_report_id=s.id),
			(SELECT count(*) FROM cut_reader_events_v8 g WHERE g.tenant_id=s.tenant_id AND g.spread_report_id=s.id),
			(SELECT count(*) FROM cut_reader_events_v8 g JOIN cut_bundle_scan_witnesses_v8 w ON w.tenant_id=g.tenant_id AND w.spread_report_id=g.spread_report_id AND w.label_code=g.label_code AND w.epc_hex=g.epc_hex WHERE g.tenant_id=s.tenant_id AND g.spread_report_id=s.id),
			(SELECT count(*) FROM cut_sewing_releases_v8 x WHERE x.tenant_id=s.tenant_id AND x.spread_report_id=s.id)
		FROM cut_spread_reports_v8 s WHERE s.tenant_id=$1 AND s.id=$2::uuid`, tenant, out.SpreadID).Scan(
		&out.Expected, &out.HumanWitnessed, &out.GatewayReported, &out.Matched, &out.Released)
	return out, err
}

func InsertSewingRelease(ctx context.Context, tx *sql.Tx, tenant string, in ReleaseInsert) (string, time.Time, error) {
	var id string
	var created time.Time
	err := tx.QueryRowContext(ctx, `
		INSERT INTO cut_sewing_releases_v8
			(tenant_id, plant_id, spread_report_id, lay_draft_id, evidence_sha256,
			 supervisor_subject, quality_subject, supervisor_proof_id, quality_proof_id,
			 supervisor_assertion_sha256, quality_assertion_sha256, bundle_count)
		VALUES($1,$2,$3::uuid,$4::uuid,$5,$6,$7,$8,$9,$10,$11,$12)
		RETURNING id::text, created_at`,
		tenant, in.PlantID, in.SpreadID, in.DraftID, in.EvidenceSHA,
		in.SupSubject, in.QualSubject, in.SupProofID, in.QualProofID,
		in.SupAssertSHA, in.QualAssertSHA, in.BundleCount).Scan(&id, &created)
	return id, created, err
}

type F32CommandReplay struct {
	ID      string
	Hash    string
	SupSubj string
	QualSub string
}

func FindF32CommandReplay(ctx context.Context, tx *sql.Tx, tenant, action, commandID string) (F32CommandReplay, bool, error) {
	var table string
	switch action {
	case "RECONCILE":
		table = "cut_consumption_reconciliations_v19"
	case "ACCEPT_PART", "REJECT_PART":
		table = "cut_part_outcomes_v19"
	case "LINK_RECUT":
		table = "cut_recut_links_v19"
	default:
		return F32CommandReplay{}, false, errors.New("INVALID_F32_ACTION")
	}
	var r F32CommandReplay
	err := tx.QueryRowContext(ctx, `SELECT id::text,command_sha256,supervisor_subject,quality_subject FROM `+table+` WHERE tenant_id=$1 AND command_id=$2`,
		tenant, commandID).Scan(&r.ID, &r.Hash, &r.SupSubj, &r.QualSub)
	if errors.Is(err, sql.ErrNoRows) {
		return r, false, nil
	}
	if err != nil {
		return r, false, err
	}
	return r, true, nil
}

type F32EventInsert struct {
	PlantID           string
	Action            string
	ReleaseID         string
	SpreadID          string
	PartID            string
	ReplacementPartID string
	UsedPartMM        int64
	TrimWasteMM       int64
	DamagedMM         int64
	DefectCode        string
	CommandID         string
	CommandHash       string
	SupSubject        string
	QualSubject       string
	SupProofID        string
	QualProofID       string
	SupAssertSHA      string
	QualAssertSHA     string
	Note              string
}

func InsertF32Event(ctx context.Context, tx *sql.Tx, tenant string, in F32EventInsert) (string, error) {
	var id string
	var err error
	switch in.Action {
	case "RECONCILE":
		err = tx.QueryRowContext(ctx, `
			INSERT INTO cut_consumption_reconciliations_v19
				(tenant_id,plant_id,release_id,spread_report_id,used_part_mm,trim_waste_mm,damaged_mm,command_id,command_sha256,
				 supervisor_subject,quality_subject,supervisor_proof_id,quality_proof_id,supervisor_assertion_sha256,quality_assertion_sha256,note)
			VALUES($1,$2,$3::uuid,$4::uuid,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16) RETURNING id::text`,
			tenant, in.PlantID, in.ReleaseID, in.SpreadID, in.UsedPartMM, in.TrimWasteMM, in.DamagedMM,
			in.CommandID, in.CommandHash, in.SupSubject, in.QualSubject, in.SupProofID, in.QualProofID,
			in.SupAssertSHA, in.QualAssertSHA, in.Note).Scan(&id)
	case "ACCEPT_PART", "REJECT_PART":
		disposition := "ACCEPTED"
		var defect any
		if in.Action == "REJECT_PART" {
			disposition = "REJECTED"
			defect = in.DefectCode
		}
		err = tx.QueryRowContext(ctx, `
			INSERT INTO cut_part_outcomes_v19
				(tenant_id,plant_id,part_id,release_id,disposition,defect_code,command_id,command_sha256,
				 supervisor_subject,quality_subject,supervisor_proof_id,quality_proof_id,supervisor_assertion_sha256,quality_assertion_sha256,note)
			VALUES($1,$2,$3::uuid,$4::uuid,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15) RETURNING id::text`,
			tenant, in.PlantID, in.PartID, in.ReleaseID, disposition, defect,
			in.CommandID, in.CommandHash, in.SupSubject, in.QualSubject, in.SupProofID, in.QualProofID,
			in.SupAssertSHA, in.QualAssertSHA, in.Note).Scan(&id)
	case "LINK_RECUT":
		err = tx.QueryRowContext(ctx, `
			INSERT INTO cut_recut_links_v19
				(tenant_id,plant_id,release_id,original_part_id,replacement_part_id,command_id,command_sha256,
				 supervisor_subject,quality_subject,supervisor_proof_id,quality_proof_id,supervisor_assertion_sha256,quality_assertion_sha256,note)
			VALUES($1,$2,$3::uuid,$4::uuid,$5::uuid,$6,$7,$8,$9,$10,$11,$12,$13,$14) RETURNING id::text`,
			tenant, in.PlantID, in.ReleaseID, in.PartID, in.ReplacementPartID,
			in.CommandID, in.CommandHash, in.SupSubject, in.QualSubject, in.SupProofID, in.QualProofID,
			in.SupAssertSHA, in.QualAssertSHA, in.Note).Scan(&id)
	default:
		return "", errors.New("INVALID_F32_ACTION")
	}
	return id, err
}

func InsertF32ProofConsumption(ctx context.Context, tx *sql.Tx, tenant, proofID, entityType, entityID, actorSubject string) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO cut_proof_consumptions_v19(tenant_id,proof_id,entity_type,entity_id,actor_subject)
		VALUES($1,$2,$3,$4::uuid,$5)`, tenant, proofID, entityType, entityID, actorSubject)
	return err
}

type F32BalanceData struct {
	ReleaseID           string
	SpreadID            string
	ConsumptionMM       int64
	HasClassification   bool
	UsedPartMM          int64
	TrimWasteMM         int64
	DamagedMM           int64
	ExpectedPartSlots   int64
	Reserved            int64
	Accepted            int64
	Rejected            int64
	Unresolved          int64
	Recuts              int64
	ReplacementAccepted int64
}

func LoadF32Balance(ctx context.Context, tx *sql.Tx, tenant, plantID, releaseID string) (F32BalanceData, error) {
	var out F32BalanceData
	var layID string
	err := tx.QueryRowContext(ctx, `
		SELECT r.id::text, r.spread_report_id::text, r.lay_draft_id::text, s.reported_consumption_mm
		FROM cut_sewing_releases_v8 r
		JOIN cut_spread_reports_v8 s ON s.tenant_id=r.tenant_id AND s.id=r.spread_report_id
		WHERE r.tenant_id=$1 AND r.plant_id=$2 AND r.id=$3::uuid`, tenant, plantID, releaseID).Scan(
		&out.ReleaseID, &out.SpreadID, &layID, &out.ConsumptionMM)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrNotFound
	}
	if err != nil {
		return out, err
	}

	var used, trim, damaged sql.NullInt64
	err = tx.QueryRowContext(ctx, `
		SELECT used_part_mm, trim_waste_mm, damaged_mm
		FROM cut_consumption_reconciliations_v19
		WHERE tenant_id=$1 AND release_id=$2::uuid`, tenant, out.ReleaseID).Scan(&used, &trim, &damaged)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	if used.Valid {
		out.HasClassification = true
		out.UsedPartMM, out.TrimWasteMM, out.DamagedMM = used.Int64, trim.Int64, damaged.Int64
	}

	if err = tx.QueryRowContext(ctx, `
		SELECT COALESCE(sum(piece_count),0)::bigint
		FROM cut_bundle_drafts_v8 WHERE tenant_id=$1 AND lay_draft_id=$2::uuid`, tenant, layID).Scan(&out.ExpectedPartSlots); err != nil {
		return out, err
	}

	err = tx.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM gen_cut_parts_v18 p JOIN gen_garments_v18 g ON g.tenant_id=p.tenant_id AND g.id=p.garment_id WHERE g.tenant_id=$1 AND g.release_id=$2::uuid),
		(SELECT count(*) FROM cut_part_outcomes_v19 WHERE tenant_id=$1 AND release_id=$2::uuid AND disposition='ACCEPTED'),
		(SELECT count(*) FROM cut_part_outcomes_v19 WHERE tenant_id=$1 AND release_id=$2::uuid AND disposition='REJECTED'),
		(SELECT count(*) FROM cut_part_outcomes_v19 o WHERE o.tenant_id=$1 AND o.release_id=$2::uuid AND o.disposition='REJECTED' AND NOT EXISTS
			(SELECT 1 FROM cut_recut_links_v19 x WHERE x.tenant_id=o.tenant_id AND x.original_part_id=o.part_id)),
		(SELECT count(*) FROM cut_recut_links_v19 WHERE tenant_id=$1 AND release_id=$2::uuid),
		(SELECT count(*) FROM cut_recut_links_v19 l JOIN cut_part_outcomes_v19 o ON o.tenant_id=l.tenant_id AND o.part_id=l.replacement_part_id AND o.disposition='ACCEPTED' WHERE l.tenant_id=$1 AND l.release_id=$2::uuid)`,
		tenant, out.ReleaseID).Scan(&out.Reserved, &out.Accepted, &out.Rejected, &out.Unresolved, &out.Recuts, &out.ReplacementAccepted)
	return out, err
}

type DefectCodeRow struct {
	Code        string `json:"code"`
	Description string `json:"description"`
}

func ListF32Defects(ctx context.Context, tx *sql.Tx, tenant, plantID, cursor string, limit int) ([]DefectCodeRow, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT code, description FROM cut_defect_codes_v19
		WHERE tenant_id=$1 AND plant_id=$2 AND enabled=true AND code>$3
		ORDER BY code LIMIT $4`, tenant, plantID, cursor, limit+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]DefectCodeRow, 0)
	for rows.Next() {
		var item DefectCodeRow
		if err = rows.Scan(&item.Code, &item.Description); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
