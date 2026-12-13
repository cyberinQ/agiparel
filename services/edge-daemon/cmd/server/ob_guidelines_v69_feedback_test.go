// Author: Sunil Jain, CyberinQ LLC
package main

import (
	"archive/zip"
	"bytes"
	"testing"
)

func TestComputeSAMFeedbackV69(t *testing.T) {
	// 1. Steady 60-min sample updates Best SAM and computes Operator Efficiency
	res, err := computeSAMFeedbackV69(obSAMFeedbackReqV69{
		OperationID:       "OP-10",
		OperatorID:        "EMP-01",
		PiecesCompleted:   80,
		MinutesWorked:     65,
		DowntimeMinutes:   5, // 60 effective minutes
		FrozenBulletinSAM: 0.80,
		CurrentBestSAM:    0.78,
		CurrentAvgSAM:     0.82,
		PriorSampleCount:  3,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.ActualSAM != 0.75 {
		t.Fatalf("expected actual SAM 0.75, got %.2f", res.ActualSAM)
	}
	if !res.BestSAMUpdated || res.UpdatedBestSAM != 0.75 {
		t.Fatalf("expected Best SAM updated to 0.75, got updated=%v val=%.2f", res.BestSAMUpdated, res.UpdatedBestSAM)
	}
	if res.OperatorEfficiencyPct != 106.7 {
		t.Fatalf("expected operator efficiency 106.7%%, got %.1f%%", res.OperatorEfficiencyPct)
	}

	// 2. Short 15-min burst must NOT distort Best SAM
	shortRes, err := computeSAMFeedbackV69(obSAMFeedbackReqV69{
		OperationID:      "OP-10",
		OperatorID:       "EMP-01",
		PiecesCompleted:  30,
		MinutesWorked:    15,
		CurrentBestSAM:   0.75,
		MinSteadyMinutes: 60,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if shortRes.BestSAMUpdated || shortRes.UpdatedBestSAM != 0.75 {
		t.Fatalf("short burst must not overwrite Best SAM: got updated=%v val=%.2f", shortRes.BestSAMUpdated, shortRes.UpdatedBestSAM)
	}
}

func TestEvaluateCheckerDHUV69(t *testing.T) {
	// 1. Proximity-only scan must be rejected
	if _, err := evaluateCheckerDHUV69(obCheckerDHUReqV69{
		ManualPassTap: false,
		PiecesChecked: 20,
	}); err == nil {
		t.Fatalf("expected error when ManualPassTap is false")
	}

	// 2. Manual Pass tap with defects & count mismatch never deducts operator credit
	res, err := evaluateCheckerDHUV69(obCheckerDHUReqV69{
		BulletinID:    "BUL-1",
		OperationID:   "OP-10",
		OperatorID:    "EMP-01",
		ManualPassTap: true,
		PiecesChecked: 19,
		TagPieceCount: 20,
		DefectsFound:  2,
		FaultType:     "SKIPPED_STITCH",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.ProductionCreditDeducted {
		t.Fatalf("returns must never reduce operator production credit")
	}
	if !res.AlterationOpened || !res.CountMismatch || res.CountDelta != -1 {
		t.Fatalf("expected alteration & count mismatch (-1), got %+v", res)
	}
	if res.DHUPct != 10.53 {
		t.Fatalf("expected DHU 10.53%%, got %.2f%%", res.DHUPct)
	}
}

func TestBuildMinimalXLSXV69(t *testing.T) {
	data, err := buildMinimalXLSXV69("OB", [][]string{
		{"Style", "ST-118"},
		{"Planning SAM", "0.80"},
	})
	if err != nil {
		t.Fatalf("buildMinimalXLSXV69 error: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("invalid xlsx zip archive: %v", err)
	}
	if len(zr.File) != 5 {
		t.Fatalf("expected 5 OOXML parts, got %d", len(zr.File))
	}
}
