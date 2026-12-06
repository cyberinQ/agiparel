// Batch 08B: a signed-issued-material backed cutting spread report.
// A development operator can capture *reported* evidence; it never releases
// material, mints an RFID scan, or asserts cutting completed.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/cyberinq/agiparel/services/edge-daemon/internal/cutting"
)

const cutSpreadHold = "REPORTED_PENDING_INDEPENDENT_VERIFICATION"

func (s *EdgeServer) handleCuttingSpreads(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/v1/cutting/spreads" {
		http.NotFound(w, r)
		return
	}
	tenant, e := intakeTenant()
	if e != nil || s.db == nil {
		http.Error(w, "Cutting operator/database unavailable", 503)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	switch r.Method {
	case http.MethodGet:
		draftID := r.URL.Query().Get("draft_id")
		if draftID != "" && !cutDraftUUID.MatchString(draftID) {
			docJSON(w, 400, map[string]string{"error": "ERR_CUT_DRAFT_ID"})
			return
		}
		result, e := s.readCuttingSpreads(ctx, tenant, draftID)
		if e != nil {
			http.Error(w, "Cutting evidence unavailable", 503)
			return
		}
		docJSON(w, 200, result)
	case http.MethodPost:
		if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			http.Error(w, "Expected application/json", 415)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		var v cutSpreadInput
		if e = dec.Decode(&v); e != nil {
			docJSON(w, 400, map[string]string{"error": "ERR_CUT_SPREAD_JSON"})
			return
		}
		var extra any
		if dec.Decode(&extra) != io.EOF {
			docJSON(w, 400, map[string]string{"error": "ERR_CUT_SPREAD_EXTRA_JSON"})
			return
		}
		if e = validateCutSpread(v); e != nil {
			docJSON(w, 400, map[string]string{"error": e.Error()})
			return
		}
		var receipt cutSpreadReceipt
		var replay bool
		receipt, replay, e = s.saveCuttingSpread(ctx, tenant, v)
		if e != nil {
			code := e.Error()
			status := 409
			if code == "ERR_CUT_DRAFT_NOT_FOUND" {
				status = 404
			}
			if !strings.HasPrefix(code, "ERR_CUT_") {
				code = "ERR_CUT_SPREAD_DATABASE"
				status = 503
			}
			docJSON(w, status, map[string]string{"error": code})
			return
		}
		status := 201
		if replay {
			status = 200
		}
		docJSON(w, status, map[string]any{"spread": receipt, "replayed": replay, "authority": "EVIDENCE_ONLY_NOT_RELEASED"})
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "Method not allowed", 405)
	}
}

func loadCutDraftForSpread(ctx context.Context, tx *sql.Tx, tenant, draftID string) (cutDraftReport, error) {
	raw, sha, e := cutting.LoadLaySnapshot(ctx, tx, tenant, draftID)
	if e != nil {
		return cutDraftReport{}, e
	}
	return decodeCutSnapshot(raw, sha)
}

func (s *EdgeServer) saveCuttingSpread(ctx context.Context, tenant string, v cutSpreadInput) (cutSpreadReceipt, bool, error) {
	var zero cutSpreadReceipt
	if e := validateCutSpread(v); e != nil {
		return zero, false, e
	}
	tx, e := s.docTransaction(ctx, tenant)
	if e != nil {
		return zero, false, e
	}
	defer tx.Rollback()
	hdr, e := cutting.LoadDraftHeaderForSpread(ctx, tx, tenant, v.DraftID)
	if errors.Is(e, cutting.ErrNotFound) {
		return zero, false, errors.New("ERR_CUT_DRAFT_NOT_FOUND")
	}
	if e != nil {
		return zero, false, e
	}
	if _, e = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1),hashtext($2))`, tenant, "CUT08A:"+hdr.IntakeID); e != nil {
		return zero, false, e
	}
	if _, e = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1),hashtext($2))`, tenant, "CUT08B:ISSUE_ALLOCATIONS"); e != nil {
		return zero, false, e
	}
	hash := cutSpreadInputHash(v)
	replayRow, found, e := cutting.FindSpreadReplay(ctx, tx, tenant, v.RequestKey)
	if e != nil {
		return zero, false, e
	}
	if found {
		if replayRow.InputSHA256 != hash {
			return zero, false, errors.New("ERR_CUT_SPREAD_REQUEST_KEY_REUSE")
		}
		if e = tx.Commit(); e != nil {
			return zero, false, e
		}
		return cutSpreadReceipt{
			ReportID: replayRow.ReportID, DraftID: replayRow.DraftID, RequestKey: replayRow.RequestKey,
			ActualPlies: replayRow.ActualPlies, MeasuredMarkerLengthMM: replayRow.MeasuredMarkerLengthMM,
			ConsumptionMM: replayRow.ConsumptionMM, SnapshotSHA: replayRow.SnapshotSHA,
			State: replayRow.State, CreatedAt: replayRow.CreatedAt,
		}, true, nil
	}
	existing, e := cutting.CountSpreadReportsForDraft(ctx, tx, tenant, v.DraftID)
	if e != nil {
		return zero, false, e
	}
	if existing != 0 {
		return zero, false, errors.New("ERR_CUT_SPREAD_DRAFT_ALREADY_REPORTED")
	}
	draft, e := loadCutDraftForSpread(ctx, tx, tenant, v.DraftID)
	if e != nil {
		return zero, false, e
	}
	if draft.ReportedPlies != v.ActualPlies {
		return zero, false, errors.New("ERR_CUT_SPREAD_PLY_MISMATCH_REVISE_DRAFT")
	}
	latest, e := cutting.MaxLayDraftRevision(ctx, tx, tenant, hdr.IntakeID, hdr.CutNo)
	if e != nil {
		return zero, false, e
	}
	if latest != draft.Revision {
		return zero, false, errors.New("ERR_CUT_SPREAD_STALE_DRAFT")
	}
	sorted := normalizedCutSpread(v).Allocations
	allocInserts := make([]cutting.SpreadAllocationInsert, 0, len(sorted))
	for _, alloc := range sorted {
		matched, issueMM, previousMM, err := cutting.CheckIssueMatchAndAttribution(ctx, tx, tenant, alloc.IssueID, hdr.IntakeID, hdr.PONumber, hdr.CutNo, hdr.FabricSKU, hdr.ShadeBand)
		if err != nil {
			return zero, false, err
		}
		if !matched {
			return zero, false, errors.New("ERR_CUT_SPREAD_ISSUE_NOT_MATCHED")
		}
		if previousMM < 0 || previousMM > issueMM || alloc.AllocatedMM > issueMM-previousMM {
			return zero, false, errors.New("ERR_CUT_SPREAD_ISSUE_OVERATTRIBUTED")
		}
		allocInserts = append(allocInserts, cutting.SpreadAllocationInsert{IssueID: alloc.IssueID, AllocatedMM: alloc.AllocatedMM})
	}
	reportID, createdAt, e := cutting.InsertSpreadReportAndAllocations(ctx, tx, tenant, v.DraftID, v.RequestKey, hash, draft.SnapshotSHA256, v.ActualPlies, v.MeasuredMarkerLengthMM, v.ConsumptionMM, v.Note, allocInserts)
	if e != nil {
		return zero, false, e
	}
	if e = tx.Commit(); e != nil {
		return zero, false, e
	}
	return cutSpreadReceipt{
		ReportID: reportID, DraftID: v.DraftID, RequestKey: v.RequestKey,
		ActualPlies: v.ActualPlies, MeasuredMarkerLengthMM: v.MeasuredMarkerLengthMM,
		ConsumptionMM: v.ConsumptionMM, SnapshotSHA: draft.SnapshotSHA256,
		State: cutSpreadHold, CreatedAt: createdAt, Allocations: sorted, TotalBundles: draft.BundleCount,
	}, false, nil
}

func (s *EdgeServer) readCuttingSpreads(ctx context.Context, tenant, draftID string) (map[string]any, error) {
	tx, e := s.docTransaction(ctx, tenant)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	rows, e := cutting.ListSpreadReports(ctx, tx, tenant, draftID)
	if e != nil {
		return nil, e
	}
	out := make([]cutSpreadReceipt, 0, len(rows))
	for _, r := range rows {
		out = append(out, cutSpreadReceipt{
			ReportID: r.ReportID, DraftID: r.DraftID, RequestKey: r.RequestKey,
			ActualPlies: r.ActualPlies, MeasuredMarkerLengthMM: r.MeasuredMarkerLengthMM,
			ConsumptionMM: r.ConsumptionMM, SnapshotSHA: r.SnapshotSHA, State: r.State,
			CreatedAt: r.CreatedAt, ScannedBundles: r.ScannedBundles, TotalBundles: r.TotalBundles,
		})
	}
	issues := []cutEligibleIssue{}
	scans := []map[string]any{}
	if draftID != "" {
		draft, e := loadCutDraftForSpread(ctx, tx, tenant, draftID)
		if e != nil {
			return nil, e
		}
		eligRows, e := cutting.ListEligibleIssuesForSpread(ctx, tx, tenant, draft.IntakeID, draft.PONumber, draft.CutNo, draft.FabricSKU, draft.ShadeBand)
		if e != nil {
			return nil, e
		}
		for _, item := range eligRows {
			issues = append(issues, cutEligibleIssue{
				IssueID: item.IssueID, RollID: item.RollID, IssuedMM: item.IssuedMM,
				AlreadyAttributedMM: item.AlreadyAttributedMM, AvailableForAttributionMM: item.AvailableForAttributionMM,
			})
		}
		scans, e = cutting.ListBundleWitnessesForDraft(ctx, tx, tenant, draftID)
		if e != nil {
			return nil, e
		}
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	return map[string]any{"spreads": out, "matching_signed_issues": issues, "bundle_witnesses": scans, "authority": "OPERATOR_REPORTED_ONLY_NO_RELEASE", "hardware_rfid_proven": false}, nil
}
