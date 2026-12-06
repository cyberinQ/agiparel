// Author: Sunil Jain, CyberinQ LLC
// Repository methods for assigned OB, piece scanouts, workstation stoppages, skill matrix, challans, and roll tags.
package commercial

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

type AssignedOBOpInput struct {
	OperationID  string
	OperationSeq int
	SAM          float64
	TargetQty    int
	OperatorID   string
	OperatorName string
	MachineID    string
	MachineNo    string
	MachineName  string
	BlockFrom    string
	BlockTo      string
}

type PublishAssignedOBInput struct {
	UnitID       string
	POID         string
	OBID         string
	OBVersion    int
	ChangedBy    string
	ChangerRole  string
	ChangeReason string
	Operations   []AssignedOBOpInput
}

func ListAssignedOB(ctx context.Context, tx *sql.Tx, tenant, poID string) ([]map[string]any, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id::text, unit_id, po_id, ob_id, ob_version, plan_version, operation_id, operation_seq,
		       sam::double precision, target_qty, completed_qty, operator_id, operator_name,
		       machine_id, machine_no, machine_name, block_from::text, block_to::text,
		       status, changed_by, changer_role, change_reason, changed_at
		FROM ob_assignments_v52
		WHERE tenant_id=$1 AND ($2='' OR po_id=$2) AND status='ASSIGNED'
		ORDER BY po_id ASC, operation_seq ASC`, tenant, poID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, unit, po, obID, opID, empID, empName, mID, mNo, mName, bFrom, bTo, status, chgBy, role, reason string
		var obVer, planVer, opSeq, tgt, comp int
		var sam float64
		var chgAt time.Time
		if err = rows.Scan(&id, &unit, &po, &obID, &obVer, &planVer, &opID, &opSeq, &sam, &tgt, &comp,
			&empID, &empName, &mID, &mNo, &mName, &bFrom, &bTo, &status, &chgBy, &role, &reason, &chgAt); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{
			"id": id, "unit_id": unit, "po_id": po, "ob_id": obID, "ob_version": obVer,
			"plan_version": planVer, "operation_id": opID, "operation_seq": opSeq,
			"sam": sam, "target_qty": tgt, "completed_qty": comp,
			"operator_id": empID, "operator_name": empName,
			"machine_id": mID, "machine_no": mNo, "machine_name": mName,
			"block_from": bFrom, "block_to": bTo, "status": status,
			"changed_by": chgBy, "changer_role": role, "change_reason": reason, "changed_at": chgAt,
		})
	}
	return out, rows.Err()
}

func PublishAssignedOB(ctx context.Context, tx *sql.Tx, tenant string, in PublishAssignedOBInput) (int, error) {
	var curPlanVer int
	if err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(MAX(plan_version), 0) FROM ob_assignments_v52
		WHERE tenant_id=$1 AND po_id=$2`, tenant, in.POID).Scan(&curPlanVer); err != nil {
		return 0, err
	}
	nextPlanVer := curPlanVer + 1
	if _, err := tx.ExecContext(ctx, `
		UPDATE ob_assignments_v52 SET status='SUPERSEDED'
		WHERE tenant_id=$1 AND po_id=$2 AND status='ASSIGNED'`, tenant, in.POID); err != nil {
		return 0, err
	}
	for _, op := range in.Operations {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO ob_assignments_v52 (
				tenant_id, unit_id, po_id, ob_id, ob_version, plan_version,
				operation_id, operation_seq, sam, target_qty,
				operator_id, operator_name, machine_id, machine_no, machine_name,
				block_from, block_to, status, changed_by, changer_role, change_reason
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16::date,$17::date,'ASSIGNED',$18,$19,$20)`,
			tenant, in.UnitID, in.POID, in.OBID, in.OBVersion, nextPlanVer,
			op.OperationID, op.OperationSeq, op.SAM, op.TargetQty,
			op.OperatorID, op.OperatorName, op.MachineID, op.MachineNo, op.MachineName,
			op.BlockFrom, op.BlockTo, in.ChangedBy, in.ChangerRole, in.ChangeReason); err != nil {
			return 0, err
		}
	}
	return nextPlanVer, nil
}

func RecordAssignedOBScanout(ctx context.Context, tx *sql.Tx, tenant, poID, opID string, delta int) (string, int, int, error) {
	var status string
	var comp, tgt int
	err := tx.QueryRowContext(ctx, `
		UPDATE ob_assignments_v52
		SET completed_qty = completed_qty + $4
		WHERE tenant_id=$1 AND po_id=$2 AND operation_id=$3 AND status='ASSIGNED'
		RETURNING status, completed_qty, target_qty`,
		tenant, poID, opID, delta).Scan(&status, &comp, &tgt)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, 0, ErrNotFound
	}
	return status, comp, tgt, err
}

func LogWorkstationStoppage(ctx context.Context, tx *sql.Tx, tenant, plantID, lineID, stationID, operatorID, operationID, category string) (string, error) {
	var id string
	err := tx.QueryRowContext(ctx, `
		INSERT INTO workstation_stoppages_v52 (
			tenant_id, plant_id, line_id, station_id, operator_id, operation_id,
			category, started_at, supervisor_alerted_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,clock_timestamp(),clock_timestamp())
		RETURNING id::text`,
		tenant, nonEmptyOr(plantID, "PLANT_DEFAULT"), lineID, stationID,
		operatorID, operationID, strings.ToUpper(category)).Scan(&id)
	return id, err
}

func LoadOperatorSkillMatrix(ctx context.Context, tx *sql.Tx, tenant string) ([]map[string]any, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT a.operator_id, a.operator_name, a.operation_id,
		       SUM(a.completed_qty)::int AS pieces,
		       SUM(a.completed_qty * a.sam)::double precision AS earned_min,
		       COALESCE((
		           SELECT COUNT(*) FROM operator_defect_ledger_v52 d
		           WHERE d.tenant_id=a.tenant_id AND d.responsible_operator_id=a.operator_id
		             AND d.operation_id=a.operation_id
		       ), 0)::int AS defects,
		       COALESCE((
		           SELECT COUNT(*) FROM operator_defect_ledger_v52 d
		           WHERE d.tenant_id=a.tenant_id AND d.responsible_operator_id=a.operator_id
		             AND d.operation_id=a.operation_id AND d.status='OPEN'
		       ), 0)::int AS open_alterations
		FROM ob_assignments_v52 a
		WHERE a.tenant_id=$1
		GROUP BY a.tenant_id, a.operator_id, a.operator_name, a.operation_id
		ORDER BY a.operator_id, a.operation_id`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	matrix := []map[string]any{}
	for rows.Next() {
		var opID, opName, operation string
		var pcs, defects, openAlt int
		var earnedMin float64
		if err = rows.Scan(&opID, &opName, &operation, &pcs, &earnedMin, &defects, &openAlt); err != nil {
			return nil, err
		}
		dhu := 0.0
		if pcs > 0 {
			dhu = (float64(defects) / float64(pcs)) * 100.0
		}
		matrix = append(matrix, map[string]any{
			"operator_id": opID, "operator_name": opName, "operation_id": operation,
			"pieces_completed": pcs, "earned_sam_minutes": earnedMin,
			"dhu": dhu, "open_alterations": openAlt,
		})
	}
	return matrix, rows.Err()
}

type ChallanInput struct {
	PlantID     string
	LotNumber   string
	Barcode     string
	VendorID    string
	ProcessCode string
	POID        string
	StyleID     string
	ColorCode   string
	SentQty     int
	TagsSent    int
	SLAHours    int
}

func CreateOutsideProcessChallan(ctx context.Context, tx *sql.Tx, tenant string, in ChallanInput) (string, error) {
	var id string
	err := tx.QueryRowContext(ctx, `
		INSERT INTO outside_process_challans_v52 (
			tenant_id, plant_id, lot_number, challan_barcode, vendor_id, process_code,
			po_id, style_id, color_code, sent_qty, tags_sent_count, agreed_turnaround_hours
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		RETURNING id::text`,
		tenant, nonEmptyOr(in.PlantID, "PLANT_DEFAULT"), in.LotNumber, in.Barcode, in.VendorID,
		in.ProcessCode, in.POID, in.StyleID, in.ColorCode, in.SentQty, in.TagsSent,
		nonZeroInt(in.SLAHours, 48)).Scan(&id)
	return id, err
}

func ReleaseRollTag(ctx context.Context, tx *sql.Tx, tenant, epc, reason string) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE roll_tag_mappings_v52
		SET released_at=clock_timestamp(), release_reason=$3
		WHERE tenant_id=$1 AND epc_hex=$2 AND released_at IS NULL`,
		tenant, epc, nonEmptyOr(reason, "COMPLETED_AND_RETURNED_TO_POOL"))
	return err
}

func MapRollTag(ctx context.Context, tx *sql.Tx, tenant, plantID, epc, tagType, targetType, targetID, actor string) (string, error) {
	var id string
	err := tx.QueryRowContext(ctx, `
		INSERT INTO roll_tag_mappings_v52 (
			tenant_id, plant_id, epc_hex, tag_type, target_type, target_id, mapped_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7)
		RETURNING id::text`,
		tenant, nonEmptyOr(plantID, "PLANT_DEFAULT"), epc,
		nonEmptyOr(strings.ToUpper(tagType), "ACTIVE"),
		nonEmptyOr(strings.ToUpper(targetType), "ROLL"),
		targetID, actor).Scan(&id)
	return id, err
}
