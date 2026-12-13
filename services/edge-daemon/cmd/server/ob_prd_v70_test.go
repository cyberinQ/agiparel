// Author: Sunil Jain, CyberinQ LLC
package main

import (
	"database/sql"
	"encoding/json"
	"testing"
	"time"
)

func TestOBSeparationOfDutiesV70(t *testing.T) {
	// Self-approval must always be blocked
	if err := checkOBSeparationOfDutiesV70("IE-01", "IE-01", "", "SUBMITTED"); err == nil {
		t.Fatalf("expected self-approval error when approver == preparedBy")
	}
	if err := checkOBSeparationOfDutiesV70("PM-01", "IE-01", "PM-01", "CHANGE_FOR_APPROVAL"); err == nil {
		t.Fatalf("expected self-approval error when approver == proposedBy")
	}
	// Distinct PM approving IE submission must succeed
	if err := checkOBSeparationOfDutiesV70("PM-01", "IE-01", "", "SUBMITTED"); err != nil {
		t.Fatalf("unexpected error for valid distinct approver: %v", err)
	}
}

func TestValidateIntraBulletinReaderUniquenessV70(t *testing.T) {
	// Same reader on two different workstations in one bulletin must fail
	dupOps := []operationBulletinOp{
		{OperationID: "OP-10", WorkstationID: "WS-01", OperatorID: "EMP-01", ReaderID: "RDR-01"},
		{OperationID: "OP-20", WorkstationID: "WS-02", OperatorID: "EMP-02", ReaderID: "RDR-01"},
	}
	if err := validateIntraBulletinReaderUniquenessV70(dupOps); err == nil {
		t.Fatalf("expected error when RDR-01 is assigned to two workstations in the same bulletin")
	}

	// Same operator sharing a reader across 1st and 2nd operation on the same workstation must succeed
	sharedOp := []operationBulletinOp{
		{OperationID: "OP-10", WorkstationID: "WS-01", OperatorID: "EMP-01", ReaderID: "RDR-01"},
		{OperationID: "OP-20", WorkstationID: "WS-01", OperatorID: "EMP-01", ReaderID: "RDR-01"},
	}
	if err := validateIntraBulletinReaderUniquenessV70(sharedOp); err != nil {
		t.Fatalf("unexpected error for same operator 1st/2nd op sharing reader: %v", err)
	}
}

func TestExtractBlocksForBulletinRowV70MultiLine(t *testing.T) {
	vf := time.Date(2027, 5, 10, 9, 0, 0, 0, time.UTC)
	vt := time.Date(2027, 5, 24, 17, 30, 0, 0, time.UTC)
	opsRaw, _ := json.Marshal([]operationBulletinOp{
		{OperationID: "OP-10", OperatorID: "EMP-01", MachineID: "MC-01", ReaderID: "RDR-01"},
	})
	lpRaw := []byte(`[
		{"line_id":"LINE-01","planned_start":"2027-05-10T09:00","planned_end":"2027-05-17T17:30"},
		{"line_id":"LINE-02","planned_start":"2027-05-11T09:00","planned_end":"2027-05-18T17:30"}
	]`)
	blocks := extractBlocksForBulletinRowV70("BUL-1", "ST-118", "PO-9", "APPROVED", "LINE-01", vf, vt, sql.NullTime{}, opsRaw, lpRaw)
	if len(blocks) != 2 {
		t.Fatalf("expected 2 multi-line resource blocks, got %d", len(blocks))
	}
	if blocks[0].LineID != "LINE-01" || blocks[1].LineID != "LINE-02" {
		t.Fatalf("unexpected line IDs: %+v", blocks)
	}
}

func TestXLSXRoundTripV70(t *testing.T) {
	xlsxBytes, err := buildMinimalXLSXV69("Lines", [][]string{
		{"line_id", "name", "workstation_count"},
		{"LINE-01", "Sewing Line 1", "36"},
	})
	if err != nil {
		t.Fatalf("buildMinimalXLSXV69 error: %v", err)
	}
	rows, err := parseXLSXRowsV70(xlsxBytes)
	if err != nil {
		t.Fatalf("parseXLSXRowsV70 error: %v", err)
	}
	if len(rows) != 2 || len(rows[1]) != 3 || rows[1][0] != "LINE-01" || rows[1][2] != "36" {
		t.Fatalf("unexpected parsed XLSX rows: %+v", rows)
	}
}
