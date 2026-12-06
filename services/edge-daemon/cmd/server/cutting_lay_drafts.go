// Batch 08A: append-only cutting lay plans and classic part x marker x ply
// draft genealogy. No material issue, physical cut proof, or RFID bind occurs.
package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/cyberinq/agiparel/services/edge-daemon/internal/cutting"
)

var cutDraftUUID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
var errCutInput = errors.New("CUT_INPUT_INVALID")

type cutOrderOption = cutting.OrderOption
type cutSourceSKU = cutting.SourceSKU

func (s *EdgeServer) handleCuttingLayDrafts(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/v1/cutting/lay-drafts" {
		http.NotFound(w, r)
		return
	}
	tenant, e := intakeTenant()
	if e != nil || s.db == nil {
		http.Error(w, "Cutting tenant/database unavailable", 503)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 18*time.Second)
	defer cancel()
	switch r.Method {
	case http.MethodGet:
		if sourceID := r.URL.Query().Get("intake_id"); sourceID != "" {
			if !passportID.MatchString(sourceID) || len(sourceID) > 40 {
				docJSON(w, 400, map[string]string{"error": "invalid buyer intake identifier"})
				return
			}
			source, err := s.readCutOrderSource(ctx, tenant, sourceID)
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					docJSON(w, 404, map[string]string{"error": "Buyer order not found"})
				} else {
					http.Error(w, "Source SKU matrix unavailable", 503)
				}
				return
			}
			docJSON(w, 200, source)
			return
		}
		if id := r.URL.Query().Get("draft_id"); id != "" && !cutDraftUUID.MatchString(id) {
			docJSON(w, 400, map[string]string{"error": "invalid cutting draft id"})
			return
		}
		orders, drafts, e := s.readCutDrafts(ctx, tenant, r.URL.Query().Get("draft_id"))
		if e != nil {
			http.Error(w, "Unable to load cutting draft ledger", 503)
			return
		}
		hasMore := len(drafts) > 60
		if hasMore {
			drafts = drafts[:60]
		}
		docJSON(w, 200, map[string]any{"orders": orders, "drafts": drafts, "has_more": hasMore, "authority": "DRAFT_ONLY", "rfid": "NO_PHYSICAL_BIND"})
	case http.MethodPost:
		if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			http.Error(w, "Expected application/json", 415)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		var v cutDraftInput
		if dec.Decode(&v) != nil {
			http.Error(w, "Invalid cutting draft JSON", 400)
			return
		}
		var extra any
		if dec.Decode(&extra) != io.EOF {
			http.Error(w, "Expected one JSON object", 400)
			return
		}
		if e = validateCutDraft(v); e != nil {
			docJSON(w, 400, map[string]string{"error": e.Error()})
			return
		}
		result, replayed, e := s.saveCutDraft(ctx, tenant, v)
		if e != nil {
			switch e.Error() {
			case "INTAKE_NOT_FOUND", "FABRIC_NOT_IN_BOM", "SKU_MATRIX_MISSING", "SKU_NOT_IN_BUYER_ORDER":
				docJSON(w, 422, map[string]string{"error": e.Error()})
			case "REQUEST_KEY_REUSE", "REVISION_CONFLICT", "OVERPLANNED_BUYER_SKU", "OVERPLANNED_BUYER_ORDER", "CUT_REVISION_FROZEN_BY_SPREAD_EVIDENCE":
				docJSON(w, 409, map[string]string{"error": e.Error()})
			default:
				http.Error(w, "Unable to save cutting draft", 503)
			}
			return
		}
		status := 201
		if replayed {
			status = 200
		}
		docJSON(w, status, map[string]any{"draft": result, "replayed": replayed, "authority": "DRAFT_ONLY"})
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "Method not allowed", 405)
	}
}

func (s *EdgeServer) readCutOrderSource(ctx context.Context, tenant, id string) (map[string]any, error) {
	tx, e := s.docTransaction(ctx, tenant)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	o, skus, fabrics, e := cutting.LoadOrderSourceForCut(ctx, tx, tenant, id)
	if e != nil {
		return nil, e
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	return map[string]any{"order": o, "skus": skus, "fabric_skus": fabrics, "authority": "SOURCE_FACTS_ONLY"}, nil
}

func cutSnapshotHash(v cutDraftReport) string {
	v.SnapshotSHA256 = ""
	b, _ := json.Marshal(v)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func decodeCutSnapshot(raw []byte, storedHash string) (cutDraftReport, error) {
	var v cutDraftReport
	if e := json.Unmarshal(raw, &v); e != nil {
		return v, e
	}
	if cutSnapshotHash(v) != storedHash {
		return cutDraftReport{}, errors.New("ERR_CUT_SNAPSHOT_INTEGRITY")
	}
	return v, nil
}

func (s *EdgeServer) readCutDrafts(ctx context.Context, tenant, id string) ([]cutOrderOption, []cutDraftReport, error) {
	if id != "" && !cutDraftUUID.MatchString(id) {
		return nil, nil, errCutInput
	}
	tx, e := s.docTransaction(ctx, tenant)
	if e != nil {
		return nil, nil, e
	}
	defer tx.Rollback()
	orders := []cutOrderOption{}
	if id == "" {
		orders, e = cutting.ListProposedOrdersForCut(ctx, tx, tenant)
		if e != nil {
			return nil, nil, e
		}
	}
	snaps, e := cutting.ListLayDraftSnapshots(ctx, tx, tenant, id)
	if e != nil {
		return nil, nil, e
	}
	out := make([]cutDraftReport, 0, len(snaps))
	for _, sn := range snaps {
		report, decErr := decodeCutSnapshot(sn.Raw, sn.SHA)
		if decErr != nil {
			return nil, nil, decErr
		}
		if id == "" {
			report.Bundles = nil
		}
		out = append(out, report)
	}
	if e = tx.Commit(); e != nil {
		return nil, nil, e
	}
	return orders, out, nil
}

func (s *EdgeServer) saveCutDraft(ctx context.Context, tenant string, v cutDraftInput) (cutDraftReport, bool, error) {
	var empty cutDraftReport
	if e := validateCutDraft(v); e != nil {
		return empty, false, e
	}
	tx, e := s.docTransaction(ctx, tenant)
	if e != nil {
		return empty, false, e
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1),hashtext($2))`, tenant, "CUT08A:"+v.IntakeID); e != nil {
		return empty, false, e
	}
	inputHash := cutInputHash(v)
	raw, savedSHA, oldHash, found, e := cutting.FindLayDraftReplay(ctx, tx, tenant, v.RequestKey)
	if e != nil {
		return empty, false, e
	}
	if found {
		if inputHash != oldHash {
			return empty, false, errors.New("REQUEST_KEY_REUSE")
		}
		result, x := decodeCutSnapshot(raw, savedSHA)
		if x != nil {
			return empty, false, x
		}
		if x = tx.Commit(); x != nil {
			return empty, false, x
		}
		return result, true, nil
	}
	po, orderHash, status, totalQty, e := cutting.LoadIntakeHeaderForCut(ctx, tx, tenant, v.IntakeID)
	if errors.Is(e, cutting.ErrNotFound) {
		return empty, false, errors.New("INTAKE_NOT_FOUND")
	}
	if e != nil {
		return empty, false, e
	}
	if status != "PROPOSED" || totalQty <= 0 {
		return empty, false, errors.New("INTAKE_NOT_FOUND")
	}
	hasFab, e := cutting.HasFabricInBOM(ctx, tx, tenant, v.IntakeID, v.FabricSKU)
	if e != nil {
		return empty, false, e
	}
	if !hasFab {
		return empty, false, errors.New("FABRIC_NOT_IN_BOM")
	}
	lastRev, e := cutting.MaxLayDraftRevision(ctx, tx, tenant, v.IntakeID, v.CutNo)
	if e != nil {
		return empty, false, e
	}
	if lastRev != v.ExpectedRevision {
		return empty, false, errors.New("REVISION_CONFLICT")
	}
	if lastRev > 0 {
		reported, err := cutting.CountSpreadReportsForCut(ctx, tx, tenant, v.IntakeID, v.CutNo)
		if err != nil {
			return empty, false, err
		}
		if reported > 0 {
			return empty, false, errors.New("CUT_REVISION_FROZEN_BY_SPREAD_EVIDENCE")
		}
	}
	nextRev := lastRev + 1
	bundles, e := buildCutBundles(tenant, v, nextRev)
	if e != nil {
		return empty, false, e
	}
	skuAllowed, e := cutting.LoadIntakeSKUQuantities(ctx, tx, tenant, v.IntakeID)
	if e != nil {
		return empty, false, e
	}
	skuAllowed, totalQty, _, e = resolveSOP2CutLimits(ctx, tx, tenant, v.IntakeID, skuAllowed, totalQty)
	if e != nil {
		return empty, false, e
	}
	previous, e := cutting.LoadOtherCutsPlannedBySKU(ctx, tx, tenant, v.IntakeID, v.CutNo)
	if e != nil {
		return empty, false, e
	}
	proposed := cutCounts(v.Positions, v.ReportedPlies)
	if e = checkCutQuantities(skuAllowed, previous, proposed); e != nil {
		return empty, false, e
	}
	if e = checkCutTotal(totalQty, previous, proposed); e != nil {
		return empty, false, e
	}
	verifiedIssues, issuedMM, e := cutting.LoadVerifiedIssueStats(ctx, tx, tenant, v.IntakeID, po, v.CutNo, v.FabricSKU, v.ShadeBand)
	if e != nil {
		return empty, false, e
	}
	report := cutDraftReport{
		IntakeID: v.IntakeID, PONumber: po, CutNo: v.CutNo, Revision: nextRev, MarkerCode: v.MarkerCode,
		FabricSKU: v.FabricSKU, ShadeBand: v.ShadeBand, MarkerLengthMM: v.MarkerLengthMM,
		UsableWidthMM: v.UsableWidthMM, ReportedPlies: v.ReportedPlies, BundlePlyGroupSize: v.BundlePlyGroupSize,
		PlannedGarments: len(v.Positions) * v.ReportedPlies, PositionCount: len(v.Positions),
		BundleCount: len(bundles), SourceOrderSHA256: orderHash,
		State: "PROPOSED_HOLD", Authority: "NO_CUTTING_RELEASE",
		IssuedLengthMM: issuedMM, VerifiedIssueCount: verifiedIssues,
		Warning: "Operator-entered ply counts and printable bundle labels are DRAFT only. No machine vision, physical RFID scans, consumption confirmation, or signed cutting release is implied.",
		Note:    v.Note, Bundles: bundles,
	}
	for _, b := range bundles {
		report.PlannedParts += b.PieceCount
	}
	id, createdAt, e := cutting.InsertLayDraftHeader(ctx, tx, tenant, cutting.LayDraftInsert{
		IntakeID: v.IntakeID, CutNo: v.CutNo, Revision: nextRev, RequestKey: v.RequestKey,
		InputSHA256: inputHash, SourceOrderSHA256: orderHash, MarkerCode: v.MarkerCode,
		FabricSKU: v.FabricSKU, ShadeBand: v.ShadeBand, MarkerLengthMM: v.MarkerLengthMM,
		UsableWidthMM: v.UsableWidthMM, ReportedPlies: v.ReportedPlies,
		BundlePlyGroupSize: v.BundlePlyGroupSize, PlannedGarments: report.PlannedGarments, ReviewNote: v.Note,
	})
	if e != nil {
		return empty, false, e
	}
	report.DraftID = id
	report.CreatedAt = createdAt.UTC().Format(time.RFC3339Nano)
	report.SnapshotSHA256 = cutSnapshotHash(report)
	serialized, e := json.Marshal(report)
	if e != nil {
		return empty, false, e
	}
	posInserts := make([]cutting.LayPositionInsert, 0, len(v.Positions))
	for _, p := range v.Positions {
		posInserts = append(posInserts, cutting.LayPositionInsert{Position: p.Position, ColorCode: p.ColorCode, SizeCode: p.SizeCode})
	}
	bundleInserts := make([]cutting.BundleDraftInsert, 0, len(bundles))
	for _, b := range bundles {
		bundleInserts = append(bundleInserts, cutting.BundleDraftInsert{
			LabelCode: b.LabelCode, Position: b.Position, ColorCode: b.ColorCode, SizeCode: b.SizeCode,
			PartCode: b.PartCode, PiecesPerGarment: b.PiecesPerGarment, PlyGroup: b.PlyGroup,
			PlyStart: b.PlyStart, PlyEnd: b.PlyEnd, PieceCount: b.PieceCount,
		})
	}
	if e = cutting.InsertLayDraftDetails(ctx, tx, tenant, id, string(serialized), report.SnapshotSHA256, posInserts, bundleInserts); e != nil {
		return empty, false, e
	}
	if e = tx.Commit(); e != nil {
		return empty, false, e
	}
	return report, false, nil
}
