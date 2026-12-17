// Author: Sunil Jain, CyberinQ LLC
// Operation Bulletin PRD v70: Real-Time Idempotent Reader Events (NFC Bundle, NFC Left/Right Join,
// UHF Single-Piece, Operator Card Start/Stop, Offline Batch Resend & Repeat-Tap Prevention),
// External Downtime Read-Only Bridge, Persistent SAM & Efficiency Feedback,
// Checker Manual-Tap Inspections & Operator Smart-Device Alteration Loop,
// Multi-Window DHU (Hour / Day / Bulletin), and Live Production Screen Feed.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"
)

type obReaderEventInputV70 struct {
	EventID         string `json:"event_id"`
	FactoryID       string `json:"factory_id,omitempty"`
	ReaderID        string `json:"reader_id"`
	WorkstationID   string `json:"workstation_id,omitempty"`
	OperatorID      string `json:"operator_id,omitempty"`
	OperatorCardID  string `json:"operator_card_id,omitempty"`
	TagID           string `json:"tag_id,omitempty"`
	SecondaryTagID  string `json:"secondary_tag_id,omitempty"` // Smaller part NFC tag for NFC_JOIN
	TagKind         string `json:"tag_kind,omitempty"`         // NFC_BUNDLE | UHF_PIECE | OPERATOR_CARD
	CardAction      string `json:"card_action,omitempty"`      // START | STOP (when TagKind == OPERATOR_CARD)
	BulletinID      string `json:"bulletin_id,omitempty"`
	LineID          string `json:"line_id,omitempty"`
	OperationID     string `json:"operation_id,omitempty"`
	Quantity        int    `json:"quantity,omitempty"`
	ReaderTimestamp string `json:"reader_timestamp,omitempty"`
}

type obReaderEventResultV70 struct {
	EventID                 string `json:"event_id"`
	EventKind               string `json:"event_kind"`
	DuplicateEventIDIgnored bool   `json:"duplicate_event_id_ignored,omitempty"`
	RepeatTapIgnored        bool   `json:"repeat_tap_ignored,omitempty"`
	UnassignedFlagged       bool   `json:"unassigned_flagged,omitempty"`
	JoinRejected            bool   `json:"join_rejected,omitempty"`
	ShortBundleFlagged      bool   `json:"short_bundle_flagged,omitempty"`
	SmallerTagReleased      string `json:"smaller_tag_released,omitempty"`
	CreditedQty             int    `json:"credited_qty"`
	BulletinID              string `json:"bulletin_id,omitempty"`
	OperationID             string `json:"operation_id,omitempty"`
	OperatorID              string `json:"operator_id,omitempty"`
	ClockSkewMs             int64  `json:"clock_skew_ms"`
	Reason                  string `json:"reason,omitempty"`
}

func queryExternalApprovedDowntimeMinsTxV70(ctx context.Context, tx *sql.Tx, tenant, factoryID, operatorID, lineID string, start, end time.Time) float64 {
	if tx == nil || !end.After(start) {
		return 0
	}
	var mins float64
	if _, spErr := tx.ExecContext(ctx, "SAVEPOINT sp_ext_dt_q_v70"); spErr == nil {
		_ = tx.QueryRowContext(ctx, `
			SELECT COALESCE(SUM(duration_minutes), 0)::double precision
			FROM public.ob_external_downtime_bridge_v70
			WHERE tenant_id=$1
			  AND factory_id=$2
			  AND approved=true
			  AND ($3='' OR UPPER(operator_id)=UPPER($3) OR operator_id='')
			  AND ($4='' OR UPPER(line_id)=UPPER($4) OR line_id='')
			  AND started_at < $6
			  AND COALESCE(ended_at, started_at + (duration_minutes || ' minutes')::interval) > $5`,
			tenant, normalizeFactoryIDV70(factoryID), strings.TrimSpace(operatorID), strings.TrimSpace(lineID), start, end).Scan(&mins)
		_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_ext_dt_q_v70")
	}
	return roundTo2(mins)
}

// updatePersistentSAMAndEfficiencyTxV70 updates ob_master_operations_v61 (average_sam & best_sam_achieved
// over >= min_steady_sam_minutes, never mutating desired_sam or frozen bulletin SAM) AND updates
// operator_efficiency_history_v65 + operator_efficiency_summary_v65 using the frozen bulletin SAM.
func updatePersistentSAMAndEfficiencyTxV70(
	ctx context.Context,
	tx *sql.Tx,
	tenant, factoryID, bulletinID, operationID, operatorID string,
	pieces int,
	netWorkedMinutes, frozenBulletinSAM float64,
) (obSAMFeedbackRespV69, error) {
	if pieces <= 0 || netWorkedMinutes <= 0 {
		return obSAMFeedbackRespV69{}, fmt.Errorf("pieces and netWorkedMinutes must be > 0")
	}
	fid := normalizeFactoryIDV70(factoryID)
	opCode := strings.ToUpper(strings.TrimSpace(operationID))
	optrID := strings.ToUpper(strings.TrimSpace(operatorID))

	var minSteady float64 = 60.0
	_ = tx.QueryRowContext(ctx, `
		SELECT COALESCE(min_steady_sam_minutes, 60.0)::double precision
		FROM public.ob_ie_settings_v70
		WHERE tenant_id=$1 AND factory_id=$2`, tenant, fid).Scan(&minSteady)
	if minSteady <= 0 {
		minSteady = 60.0
	}

	var curBest, curAvg, desSAM, prevTotalMin float64
	var priorSamples int
	var prevTotalPcs int64
	var mt string
	_ = tx.QueryRowContext(ctx, `
		SELECT COALESCE(best_sam_achieved, 0)::double precision,
		       COALESCE(average_sam, 0)::double precision,
		       COALESCE(desired_sam, base_sam)::double precision,
		       COALESCE(sam_sample_count, 0),
		       COALESCE(total_actual_minutes, 0)::double precision,
		       COALESCE(total_actual_pieces, 0),
		       COALESCE(machine_type, 'SNLS')
		FROM public.ob_master_operations_v61
		WHERE tenant_id=$1 AND COALESCE(factory_id, 'FAC-01')=$2 AND UPPER(op_code)=$3`,
		tenant, fid, opCode).Scan(&curBest, &curAvg, &desSAM, &priorSamples, &prevTotalMin, &prevTotalPcs, &mt)

	if frozenBulletinSAM <= 0 {
		if curBest > 0 {
			frozenBulletinSAM = curBest
		} else if desSAM > 0 {
			frozenBulletinSAM = desSAM
		} else {
			frozenBulletinSAM = roundTo2(netWorkedMinutes / float64(pieces))
		}
	}

	fb, err := computeSAMFeedbackV69(obSAMFeedbackReqV69{
		OperationID:       opCode,
		OperatorID:        optrID,
		PiecesCompleted:   pieces,
		MinutesWorked:     netWorkedMinutes,
		DowntimeMinutes:   0,
		FrozenBulletinSAM: frozenBulletinSAM,
		CurrentBestSAM:    curBest,
		CurrentAvgSAM:     curAvg,
		PriorSampleCount:  priorSamples,
		MinSteadyMinutes:  minSteady,
	})
	if err != nil {
		return fb, err
	}

	// PRD p. 16: Average SAM = total actual minutes / total actual pieces across recorded factory production
	newTotalMin := prevTotalMin + netWorkedMinutes
	newTotalPcs := prevTotalPcs + int64(pieces)
	if newTotalPcs > 0 && newTotalMin > 0 {
		fb.UpdatedAverageSAM = roundTo2(newTotalMin / float64(newTotalPcs))
	}

	// 1. Update Operation Master (average_sam & best_sam_achieved ONLY; desired_sam untouched!)
	if opCode != "" {
		_ = execWithSavepointV70(ctx, tx, "sp_upd_master_sam_v70", `
			UPDATE public.ob_master_operations_v61
			SET average_sam = $3,
			    best_sam_achieved = CASE WHEN $4 > 0 THEN $4 ELSE best_sam_achieved END,
			    sam_sample_count = COALESCE(sam_sample_count, 0) + 1,
			    total_actual_minutes = COALESCE(total_actual_minutes, 0) + $5,
			    total_actual_pieces = COALESCE(total_actual_pieces, 0) + $6,
			    updated_at = clock_timestamp()
			WHERE tenant_id = $1 AND COALESCE(factory_id, 'FAC-01') = $7 AND UPPER(op_code) = $2`,
			tenant, opCode, fb.UpdatedAverageSAM, fb.UpdatedBestSAM, netWorkedMinutes, pieces, fid)
	}

	// 2. Update Operator Efficiency History & Summary using frozen bulletin SAM
	if optrID != "" && frozenBulletinSAM > 0 {
		earnedMin := roundTo2(float64(pieces) * frozenBulletinSAM)
		shiftEff := math.Max(10.0, math.Min(200.0, fb.OperatorEfficiencyPct))
		var opName, empCode string
		_ = tx.QueryRowContext(ctx, `SELECT name, employee_code FROM public.workers WHERE tenant_id=$1 AND UPPER(id)=$2`, tenant, optrID).Scan(&opName, &empCode)
		if empCode == "" {
			empCode = optrID
		}
		if opName == "" {
			opName = optrID
		}
		var bulUUID any
		if cutDraftUUID.MatchString(strings.TrimSpace(bulletinID)) {
			bulUUID = strings.TrimSpace(bulletinID)
		}
		_ = execWithSavepointV70(ctx, tx, "sp_ins_eff_hist_v70", `
			INSERT INTO public.operator_efficiency_history_v65 (
				tenant_id, factory_id, bulletin_id, worker_id, employee_code, operator_name,
				operation_id, machine_type, shift_date, sam_minutes, pieces_completed,
				minutes_worked, earned_minutes, shift_eff_pct, source, recorded_by
			) VALUES ($1, $2, $3::uuid, $4, $5, $6, $7, $8, CURRENT_DATE, $9, $10, $11, $12, $13, 'RFID_SCAN', 'reader_engine_v70')`,
			tenant, fid, bulUUID, optrID, empCode, opName, opCode, mt, frozenBulletinSAM, pieces, netWorkedMinutes, earnedMin, shiftEff)

		_ = execWithSavepointV70(ctx, tx, "sp_ups_eff_sum_v70", `
			INSERT INTO public.operator_efficiency_summary_v65 (
				tenant_id, factory_id, worker_id, employee_code, operator_name, operation_key, machine_type,
				sample_count, total_pieces, total_earned_min, total_worked_min, current_eff_pct, last_shift_eff_pct, active, updated_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, 1, $8, $9, $10, $11, $11, true, clock_timestamp())
			ON CONFLICT (tenant_id, worker_id, operation_key) DO UPDATE SET
				sample_count = operator_efficiency_summary_v65.sample_count + 1,
				total_pieces = operator_efficiency_summary_v65.total_pieces + EXCLUDED.total_pieces,
				total_earned_min = operator_efficiency_summary_v65.total_earned_min + EXCLUDED.total_earned_min,
				total_worked_min = operator_efficiency_summary_v65.total_worked_min + EXCLUDED.total_worked_min,
				current_eff_pct = LEAST(200.0, GREATEST(10.0, ROUND(((operator_efficiency_summary_v65.total_earned_min + EXCLUDED.total_earned_min) / NULLIF(operator_efficiency_summary_v65.total_worked_min + EXCLUDED.total_worked_min, 0)) * 100.0, 1))),
				last_shift_eff_pct = EXCLUDED.last_shift_eff_pct,
				updated_at = clock_timestamp()`,
			tenant, fid, optrID, empCode, opName, opCode, mt, pieces, earnedMin, netWorkedMinutes, shiftEff)
	}

	return fb, nil
}

// POST (single or batch offline resend) & GET (recent events) /api/v1/ob/reader-events
func (s *EdgeServer) handleOBReaderEventsV70(w http.ResponseWriter, r *http.Request) {
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	ensureOBSchemaAndSeedV70(ctx, tx, tenant)
	defaultFactory := resolveRequestedFactoryIDV70(r, "")

	if r.Method == http.MethodGet {
		bulFilter := strings.TrimSpace(r.URL.Query().Get("bulletin_id"))
		var bulUUID any
		if cutDraftUUID.MatchString(bulFilter) {
			bulUUID = bulFilter
		}
		rows, qErr := tx.QueryContext(ctx, `
			SELECT event_id, reader_id, workstation_id, operator_id, tag_id, secondary_tag_id,
			       tag_kind, COALESCE(bulletin_id::text, ''), line_id, operation_id,
			       event_kind, quantity, reader_timestamp, server_timestamp, clock_skew_ms, reason
			FROM public.ob_reader_events_v70
			WHERE tenant_id=$1 AND factory_id=$2 AND ($3::uuid IS NULL OR bulletin_id=$3::uuid)
			ORDER BY server_timestamp DESC LIMIT 200`, tenant, defaultFactory, bulUUID)
		if qErr != nil {
			http.Error(w, "Failed to query reader events", http.StatusServiceUnavailable)
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var eid, rid, ws, opID, tid, tid2, tKind, bID, lid, opnID, eKind, reason string
			var qty int
			var rTS, sTS time.Time
			var skew int64
			if rows.Scan(&eid, &rid, &ws, &opID, &tid, &tid2, &tKind, &bID, &lid, &opnID, &eKind, &qty, &rTS, &sTS, &skew, &reason) == nil {
				items = append(items, map[string]any{
					"event_id": eid, "reader_id": rid, "workstation_id": ws, "operator_id": opID,
					"tag_id": tid, "secondary_tag_id": tid2, "tag_kind": tKind,
					"bulletin_id": bID, "line_id": lid, "operation_id": opnID,
					"event_kind": eKind, "quantity": qty,
					"reader_timestamp": rTS.UTC().Format(time.RFC3339),
					"server_timestamp": sTS.UTC().Format(time.RFC3339),
					"server_display":   formatOBDateDDMMYYYYV69(&sTS),
					"clock_skew_ms":    skew, "reason": reason,
				})
			}
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"count": len(items), "factory_id": defaultFactory, "events": items})
		return
	}

	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var payload struct {
		Events []obReaderEventInputV70 `json:"events"`
		obReaderEventInputV70
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&payload); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	batch := payload.Events
	if len(batch) == 0 && (strings.TrimSpace(payload.EventID) != "" || strings.TrimSpace(payload.ReaderID) != "") {
		batch = []obReaderEventInputV70{payload.obReaderEventInputV70}
	}
	if len(batch) == 0 {
		http.Error(w, "event_id and reader_id (or events array) are required", http.StatusBadRequest)
		return
	}

	results := make([]obReaderEventResultV70, 0, len(batch))
	serverNow := time.Now().UTC()

	for idx, ev := range batch {
		evID := strings.TrimSpace(ev.EventID)
		if evID == "" {
			evID = fmt.Sprintf("EV-%d-%d", serverNow.UnixNano(), idx)
		}
		fid := normalizeFactoryIDV70(nonEmptyOr(ev.FactoryID, defaultFactory))
		rdrID := strings.ToUpper(strings.TrimSpace(ev.ReaderID))
		if rdrID == "" {
			results = append(results, obReaderEventResultV70{EventID: evID, Reason: "reader_id is required"})
			continue
		}

		// 1. Offline-Resend Idempotency Check: exact event_id never processed twice
		var existingKind string
		var existingQty int
		if tx.QueryRowContext(ctx, `SELECT event_kind, quantity FROM public.ob_reader_events_v70 WHERE tenant_id=$1 AND event_id=$2`, tenant, evID).Scan(&existingKind, &existingQty) == nil {
			results = append(results, obReaderEventResultV70{
				EventID:                 evID,
				EventKind:               existingKind,
				DuplicateEventIDIgnored: true,
				CreditedQty:             existingQty,
				Reason:                  "Duplicate event_id already processed; ignored without double counting",
			})
			continue
		}

		readerTS := serverNow
		if strings.TrimSpace(ev.ReaderTimestamp) != "" {
			if parsedTS, pErr := time.Parse(time.RFC3339, strings.TrimSpace(ev.ReaderTimestamp)); pErr == nil {
				readerTS = parsedTS.UTC()
			} else if parsedTS2 := parseOBValidityTimeV67(ev.ReaderTimestamp); parsedTS2 != nil {
				readerTS = parsedTS2.UTC()
			}
		}
		skewMs := serverNow.Sub(readerTS).Milliseconds()

		// Resolve operator from RFID card if card tapped or supplied
		optrID := strings.ToUpper(strings.TrimSpace(ev.OperatorID))
		cardID := strings.TrimSpace(ev.OperatorCardID)
		if optrID == "" && cardID != "" {
			_ = tx.QueryRowContext(ctx, `SELECT UPPER(id) FROM public.workers WHERE tenant_id=$1 AND LOWER(rfid_card_id)=LOWER($2) LIMIT 1`, tenant, cardID).Scan(&optrID)
		}

		// Resolve active APPROVED / IN_PRODUCTION bulletin & assigned row for this reader
		bulID := strings.TrimSpace(ev.BulletinID)
		opnID := strings.ToUpper(strings.TrimSpace(ev.OperationID))
		lineID := strings.ToUpper(strings.TrimSpace(ev.LineID))
		wsID := strings.ToUpper(strings.TrimSpace(ev.WorkstationID))
		if bulID == "" || opnID == "" {
			var rBul sql.NullString
			var rStn, rOptr, rOpn string
			if tx.QueryRowContext(ctx, `
				SELECT COALESCE(bulletin_id::text, ''), station_id, COALESCE(operator_id, ''), operation_id
				FROM public.rfid_readers_v67
				WHERE tenant_id=$1 AND UPPER(reader_id)=$2`, tenant, rdrID).Scan(&rBul, &rStn, &rOptr, &rOpn) == nil {
				if bulID == "" && rBul.Valid {
					bulID = rBul.String
				}
				if wsID == "" {
					wsID = strings.ToUpper(strings.TrimSpace(rStn))
				}
				if optrID == "" && rOptr != "" {
					optrID = strings.ToUpper(strings.TrimSpace(rOptr))
				}
				if opnID == "" && rOpn != "" {
					opnID = strings.ToUpper(strings.TrimSpace(rOpn))
				}
			}
		}

		var bulStyle, bulStatus string
		var bulCutQty int
		var bulOps []operationBulletinOp
		if cutDraftUUID.MatchString(bulID) {
			var opsRaw []byte
			if tx.QueryRowContext(ctx, `
				SELECT style_code, status, COALESCE(line_id, 'LINE-01'), COALESCE(planned_cut_qty, order_qty, 0), operations
				FROM public.operation_bulletins_v59
				WHERE tenant_id=$1 AND id=$2::uuid`, tenant, bulID).Scan(&bulStyle, &bulStatus, &lineID, &bulCutQty, &opsRaw) == nil {
				_ = json.Unmarshal(opsRaw, &bulOps)
			}
		}

		// Match exact assigned operation row in the approved bulletin
		var matchedOp *operationBulletinOp
		if (bulStatus == "APPROVED" || bulStatus == "IN_PRODUCTION") && len(bulOps) > 0 {
			for i := range bulOps {
				row := &bulOps[i]
				rMatch := strings.EqualFold(strings.TrimSpace(row.ReaderID), rdrID)
				oMatch := opnID == "" || strings.EqualFold(strings.TrimSpace(row.OperationID), opnID)
				if rMatch && oMatch {
					matchedOp = row
					opnID = strings.ToUpper(strings.TrimSpace(row.OperationID))
					if optrID == "" {
						optrID = strings.ToUpper(strings.TrimSpace(row.OperatorID))
					}
					if wsID == "" {
						wsID = strings.ToUpper(strings.TrimSpace(nonEmptyOr(row.WorkstationID, row.MachineID)))
					}
					break
				}
			}
		}

		var bulUUID any
		if cutDraftUUID.MatchString(bulID) {
			bulUUID = bulID
		}

		tKind := strings.ToUpper(strings.TrimSpace(ev.TagKind))
		if tKind == "" {
			if strings.TrimSpace(ev.CardAction) != "" {
				tKind = "OPERATOR_CARD"
			} else if strings.HasPrefix(rdrID, "UHF") {
				tKind = "UHF_PIECE"
			} else {
				tKind = "NFC_BUNDLE"
			}
		}

		// 2. Operator RFID Card Start / Stop Work-Minute Session
		if tKind == "OPERATOR_CARD" {
			cAct := strings.ToUpper(strings.TrimSpace(ev.CardAction))
			if cAct != "STOP" {
				cAct = "START"
			}
			eKind := "CARD_" + cAct
			if optrID == "" {
				optrID = nonEmptyOr(cardID, "UNKNOWN_CARD")
			}
			sessionTS := serverNow
			if strings.TrimSpace(ev.ReaderTimestamp) != "" && !readerTS.IsZero() {
				sessionTS = readerTS
			}
			if cAct == "START" {
				// Close any dangling open session on this reader/operator first
				_, _ = tx.ExecContext(ctx, `
					UPDATE public.ob_operator_work_sessions_v70
					SET status='CLOSED', ended_at=$4, updated_at=clock_timestamp()
					WHERE tenant_id=$1 AND factory_id=$2 AND UPPER(operator_id)=$3 AND status='OPEN'`,
					tenant, fid, optrID, sessionTS)
				_, _ = tx.ExecContext(ctx, `
					INSERT INTO public.ob_operator_work_sessions_v70 (
						tenant_id, factory_id, operator_id, operator_card_id, reader_id, workstation_id,
						bulletin_id, line_id, operation_id, started_at, status
					) VALUES ($1, $2, $3, $4, $5, $6, $7::uuid, $8, $9, $10, 'OPEN')`,
					tenant, fid, optrID, cardID, rdrID, wsID, bulUUID, lineID, opnID, sessionTS)
			} else {
				var sessID, sessBulID string
				var startedAt time.Time
				var pcsCred int
				if tx.QueryRowContext(ctx, `
					SELECT id::text, COALESCE(bulletin_id::text, ''), started_at, pieces_credited
					FROM public.ob_operator_work_sessions_v70
					WHERE tenant_id=$1 AND factory_id=$2 AND UPPER(operator_id)=$3 AND status='OPEN'
					ORDER BY started_at DESC LIMIT 1`, tenant, fid, optrID).Scan(&sessID, &sessBulID, &startedAt, &pcsCred) == nil {
					grossMins := math.Max(1.0, sessionTS.Sub(startedAt).Minutes())
					breakMins := computeScheduledBreakOverlapMinsTxV71(ctx, tx, tenant, sessBulID, startedAt, sessionTS)
					extDT := queryExternalApprovedDowntimeMinsTxV70(ctx, tx, tenant, fid, optrID, lineID, startedAt, sessionTS)
					netMins := math.Max(0.5, roundTo2(grossMins-breakMins-extDT))
					_, _ = tx.ExecContext(ctx, `
						UPDATE public.ob_operator_work_sessions_v70
						SET ended_at=$3, break_minutes=$4, external_downtime_minutes=$5, net_worked_minutes=$6, status='CLOSED', updated_at=clock_timestamp()
						WHERE tenant_id=$1 AND id=$2::uuid`, tenant, sessID, sessionTS, breakMins, extDT, netMins)
					frozenSAM := 0.0
					if matchedOp != nil {
						frozenSAM = nonZeroFloatV70(matchedOp.PlanningSAM, matchedOp.SAM)
					}
					if frozenSAM <= 0 && sessBulID != "" && opnID != "" {
						frozenSAM = lookupFrozenBulletinOpSAMTxV71(ctx, tx, tenant, sessBulID, opnID)
					}
					if pcsCred > 0 && opnID != "" {
						_, _ = updatePersistentSAMAndEfficiencyTxV70(ctx, tx, tenant, fid, nonEmptyOr(bulID, sessBulID), opnID, optrID, pcsCred, netMins, frozenSAM)
					}
				}
			}
			_, _ = tx.ExecContext(ctx, `
				INSERT INTO public.ob_reader_events_v70 (
					tenant_id, factory_id, event_id, reader_id, workstation_id, operator_id, operator_card_id,
					tag_id, tag_kind, bulletin_id, line_id, operation_id, event_kind, quantity,
					reader_timestamp, server_timestamp, clock_skew_ms, reason
				) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'OPERATOR_CARD',$9::uuid,$10,$11,$12,0,$13,$14,$15,$16)`,
				tenant, fid, evID, rdrID, wsID, optrID, cardID, cardID, bulUUID, lineID, opnID, eKind, readerTS, serverNow, skewMs, "Operator RFID card "+cAct)
			results = append(results, obReaderEventResultV70{
				EventID: evID, EventKind: eKind, BulletinID: bulID, OperationID: opnID, OperatorID: optrID, ClockSkewMs: skewMs,
			})
			continue
		}

		// 3. Verify Approved Bulletin Assignment (PRD p. 14: unassigned taps are logged & flagged to IE, never credited!)
		if matchedOp == nil || (matchedOp.OperatorID != "" && optrID != "" && !strings.EqualFold(matchedOp.OperatorID, optrID)) {
			reason := fmt.Sprintf("Unassigned tap: reader=%s op=%s operator=%s does not match an active APPROVED bulletin assignment", rdrID, opnID, optrID)
			_, _ = tx.ExecContext(ctx, `
				INSERT INTO public.ob_reader_events_v70 (
					tenant_id, factory_id, event_id, reader_id, workstation_id, operator_id, operator_card_id,
					tag_id, secondary_tag_id, tag_kind, bulletin_id, line_id, operation_id,
					event_kind, quantity, reader_timestamp, server_timestamp, clock_skew_ms, reason
				) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::uuid,$12,$13,'UNASSIGNED_FLAGGED',0,$14,$15,$16,$17)`,
				tenant, fid, evID, rdrID, wsID, optrID, cardID, strings.ToUpper(strings.TrimSpace(ev.TagID)),
				strings.ToUpper(strings.TrimSpace(ev.SecondaryTagID)), tKind, bulUUID, lineID, opnID, readerTS, serverNow, skewMs, reason)
			createOBNotificationTxV70(ctx, tx, tenant, fid, OBRoleIE, "", "UNASSIGNED_TAP", "WARN", bulID,
				fmt.Sprintf("Unassigned Reader Tap: %s", rdrID), reason)
			results = append(results, obReaderEventResultV70{
				EventID: evID, EventKind: "UNASSIGNED_FLAGGED", UnassignedFlagged: true, CreditedQty: 0,
				BulletinID: bulID, OperationID: opnID, OperatorID: optrID, ClockSkewMs: skewMs, Reason: reason,
			})
			continue
		}

		tagID := strings.ToUpper(strings.TrimSpace(ev.TagID))
		secTagID := strings.ToUpper(strings.TrimSpace(ev.SecondaryTagID))
		if tagID == "" {
			results = append(results, obReaderEventResultV70{EventID: evID, Reason: "tag_id is required for piece/bundle scan"})
			continue
		}

		// 4. Repeat-Tap Guard: same (bulletin_id, tag_id, operation_id) is NEVER double credited,
		// while allowing reissued NFC tags to be scanned on future bulletins/bundles!
		var priorEventID string
		if tx.QueryRowContext(ctx, `
			SELECT event_id FROM public.ob_reader_events_v70
			WHERE tenant_id=$1 AND bulletin_id=$2::uuid AND tag_id=$3 AND operation_id=$4 AND event_kind IN ('PIECE_SCAN', 'JOIN_SCAN')
			LIMIT 1`, tenant, bulUUID, tagID, opnID).Scan(&priorEventID) == nil {
			reason := fmt.Sprintf("Repeat tap of tag %s at operation %s ignored (already credited by %s)", tagID, opnID, priorEventID)
			_, _ = tx.ExecContext(ctx, `
				INSERT INTO public.ob_reader_events_v70 (
					tenant_id, factory_id, event_id, reader_id, workstation_id, operator_id, operator_card_id,
					tag_id, secondary_tag_id, tag_kind, bulletin_id, line_id, operation_id,
					event_kind, quantity, reader_timestamp, server_timestamp, clock_skew_ms, reason
				) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::uuid,$12,$13,'REPEAT_IGNORED',0,$14,$15,$16,$17)`,
				tenant, fid, evID, rdrID, wsID, optrID, cardID, tagID, secTagID, tKind, bulUUID, lineID, opnID, readerTS, serverNow, skewMs, reason)
			results = append(results, obReaderEventResultV70{
				EventID: evID, EventKind: "REPEAT_IGNORED", RepeatTapIgnored: true, CreditedQty: 0,
				BulletinID: bulID, OperationID: opnID, OperatorID: optrID, ClockSkewMs: skewMs, Reason: reason,
			})
			continue
		}

		// Look up primary tag metadata from rfid_tag_lifecycle_v56
		var tagQty float64
		var tagStyle, tagPart, tagSide, tagFam, tagState string
		tagExists := tx.QueryRowContext(ctx, `
			SELECT COALESCE(qty, 0)::double precision, COALESCE(style_code, ''), COALESCE(part_code, ''),
			       COALESCE(part_side, 'NONE'), COALESCE(bundle_family_id, ''), COALESCE(tag_lifecycle_state, 'ACTIVE')
			FROM public.rfid_tag_lifecycle_v56
			WHERE tenant_id=$1 AND UPPER(epc_hex)=$2`, tenant, tagID).Scan(&tagQty, &tagStyle, &tagPart, &tagSide, &tagFam, &tagState) == nil

		creditQty := ev.Quantity
		if creditQty <= 0 {
			if tagExists && int(tagQty) > 0 {
				creditQty = int(tagQty)
			} else if tKind == "UHF_PIECE" {
				creditQty = 1
			} else {
				creditQty = 1
			}
		}

		eventKind := "PIECE_SCAN"
		smallerReleased := ""
		shortBundleFlagged := false

		// 5. NFC Bundle-to-Bundle Join Validation (PRD p. 14: Cutting allowed joins + Left/Right validation + smaller tag release!)
		isJoinOp := secTagID != "" || matchedOp.TrackBundleWithBundle
		if isJoinOp {
			if secTagID == "" {
				reason := fmt.Sprintf("Join operation %s requires two NFC tags (larger part tag_id + smaller part secondary_tag_id)", opnID)
				_, _ = tx.ExecContext(ctx, `
					INSERT INTO public.ob_reader_events_v70 (
						tenant_id, factory_id, event_id, reader_id, workstation_id, operator_id, operator_card_id,
						tag_id, tag_kind, bulletin_id, line_id, operation_id, event_kind, quantity,
						reader_timestamp, server_timestamp, clock_skew_ms, reason
					) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::uuid,$11,$12,'JOIN_REJECTED',0,$13,$14,$15,$16)`,
					tenant, fid, evID, rdrID, wsID, optrID, cardID, tagID, tKind, bulUUID, lineID, opnID, readerTS, serverNow, skewMs, reason)
				results = append(results, obReaderEventResultV70{EventID: evID, EventKind: "JOIN_REJECTED", JoinRejected: true, Reason: reason})
				continue
			}

			var secPart, secSide, secStyle string
			_ = tx.QueryRowContext(ctx, `
				SELECT COALESCE(style_code, ''), COALESCE(part_code, ''), COALESCE(part_side, 'NONE')
				FROM public.rfid_tag_lifecycle_v56
				WHERE tenant_id=$1 AND UPPER(epc_hex)=$2`, tenant, secTagID).Scan(&secStyle, &secPart, &secSide)

			// Reject Left + Right cross-side mismatch immediately!
			if (tagSide == "LEFT" && secSide == "RIGHT") || (tagSide == "RIGHT" && secSide == "LEFT") {
				reason := fmt.Sprintf("LEFT/RIGHT JOIN MISMATCH at %s: %s (%s %s) cannot join with %s (%s %s)", opnID, tagID, tagPart, tagSide, secTagID, secPart, secSide)
				_, _ = tx.ExecContext(ctx, `
					INSERT INTO public.ob_reader_events_v70 (
						tenant_id, factory_id, event_id, reader_id, workstation_id, operator_id, operator_card_id,
						tag_id, secondary_tag_id, tag_kind, bulletin_id, line_id, operation_id, event_kind, quantity,
						reader_timestamp, server_timestamp, clock_skew_ms, reason
					) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::uuid,$12,$13,'JOIN_REJECTED',0,$14,$15,$16,$17)`,
					tenant, fid, evID, rdrID, wsID, optrID, cardID, tagID, secTagID, tKind, bulUUID, lineID, opnID, readerTS, serverNow, skewMs, reason)
				createOBNotificationTxV70(ctx, tx, tenant, fid, OBRoleIE, "", "JOIN_MISMATCH", "CRITICAL", bulID, "Left/Right Part Join Rejected", reason)
				results = append(results, obReaderEventResultV70{EventID: evID, EventKind: "JOIN_REJECTED", JoinRejected: true, Reason: reason})
				continue
			}

			// If Cutting configured allowed joins for this style + operation, enforce exact part pair match!
			var ruleCount, matchCount int
			_ = tx.QueryRowContext(ctx, `
				SELECT COUNT(*) FROM public.ob_allowed_joins_v70
				WHERE tenant_id=$1 AND factory_id=$2 AND UPPER(style_code)=UPPER($3) AND UPPER(operation_id)=UPPER($4) AND active=true`,
				tenant, fid, bulStyle, opnID).Scan(&ruleCount)
			if ruleCount > 0 {
				_ = tx.QueryRowContext(ctx, `
					SELECT COUNT(*) FROM public.ob_allowed_joins_v70
					WHERE tenant_id=$1 AND factory_id=$2 AND UPPER(style_code)=UPPER($3) AND UPPER(operation_id)=UPPER($4) AND active=true
					  AND UPPER(larger_part_code)=UPPER($5)
					  AND (larger_part_side='NONE' OR UPPER(larger_part_side)=UPPER($6))
					  AND UPPER(smaller_part_code)=UPPER($7)
					  AND (smaller_part_side='NONE' OR UPPER(smaller_part_side)=UPPER($8))`,
					tenant, fid, bulStyle, opnID, tagPart, tagSide, secPart, secSide).Scan(&matchCount)
				if matchCount == 0 {
					reason := fmt.Sprintf("Disallowed part join at %s: (%s/%s + %s/%s) is not in Cutting allowed joins for style %s", opnID, tagPart, tagSide, secPart, secSide, bulStyle)
					_, _ = tx.ExecContext(ctx, `
						INSERT INTO public.ob_reader_events_v70 (
							tenant_id, factory_id, event_id, reader_id, workstation_id, operator_id, operator_card_id,
							tag_id, secondary_tag_id, tag_kind, bulletin_id, line_id, operation_id, event_kind, quantity,
							reader_timestamp, server_timestamp, clock_skew_ms, reason
						) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::uuid,$12,$13,'JOIN_REJECTED',0,$14,$15,$16,$17)`,
						tenant, fid, evID, rdrID, wsID, optrID, cardID, tagID, secTagID, tKind, bulUUID, lineID, opnID, readerTS, serverNow, skewMs, reason)
					createOBNotificationTxV70(ctx, tx, tenant, fid, OBRoleIE, "", "JOIN_MISMATCH", "CRITICAL", bulID, "Disallowed Bundle Join Rejected", reason)
					results = append(results, obReaderEventResultV70{EventID: evID, EventKind: "JOIN_REJECTED", JoinRejected: true, Reason: reason})
					continue
				}
			}

			eventKind = "JOIN_SCAN"
			// Release smaller part's NFC tag back to REUSABLE for Cutting Dept reissue!
			_, _ = tx.ExecContext(ctx, `
				UPDATE public.rfid_tag_lifecycle_v56
				SET tag_lifecycle_state='REUSABLE', status='REUSABLE', current_operation_id='', updated_at=clock_timestamp()
				WHERE tenant_id=$1 AND UPPER(epc_hex)=$2`, tenant, secTagID)
			smallerReleased = secTagID
		}

		// 6. UHF Single-Piece Bundle-Family Verification (traces short-bundle missed pieces down to exact garment tag!)
		if tKind == "UHF_PIECE" {
			creditQty = 1
			if tagExists && tagStyle != "" && bulStyle != "" && !strings.EqualFold(tagStyle, bulStyle) {
				shortBundleFlagged = true
				createOBNotificationTxV70(ctx, tx, tenant, fid, OBRoleIE, "", "SHORT_BUNDLE", "WARN", bulID,
					fmt.Sprintf("Garment Tag Family Mismatch: %s", tagID),
					fmt.Sprintf("UHF garment tag %s (mapped style %s, family %s) scanned on %s bulletin!", tagID, tagStyle, tagFam, bulStyle))
			} else if tagExists && tagFam != "" {
				var famJoinCount int
				_ = tx.QueryRowContext(ctx, `
					SELECT COUNT(*) FROM public.rfid_tag_lifecycle_v56
					WHERE tenant_id=$1 AND UPPER(bundle_family_id)=UPPER($2) AND tag_type IN ('NFC', 'NFC_BUNDLE')
					  AND jsonb_array_length(COALESCE(completed_operations, '[]'::jsonb)) > 0`,
					tenant, tagFam).Scan(&famJoinCount)
				if famJoinCount == 0 {
					shortBundleFlagged = true
					createOBNotificationTxV70(ctx, tx, tenant, fid, OBRoleIE, "", "SHORT_BUNDLE", "WARN", bulID,
						fmt.Sprintf("Short-Bundle / Unscanned Sub-Assembly Trace: %s", tagID),
						fmt.Sprintf("UHF garment tag %s (family %s) reached %s before sub-assembly NFC bundle completion.", tagID, tagFam, opnID))
				}
			}
		}

		// 7. Insert Credited Scan Event
		_, insErr := tx.ExecContext(ctx, `
			INSERT INTO public.ob_reader_events_v70 (
				tenant_id, factory_id, event_id, reader_id, workstation_id, operator_id, operator_card_id,
				tag_id, secondary_tag_id, tag_kind, bulletin_id, line_id, operation_id,
				event_kind, quantity, reader_timestamp, server_timestamp, clock_skew_ms, reason
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::uuid,$12,$13,$14,$15,$16,$17,$18,'CREDITED')`,
			tenant, fid, evID, rdrID, wsID, optrID, cardID, tagID, secTagID, tKind, bulUUID, lineID, opnID, eventKind, creditQty, readerTS, serverNow, skewMs)
		if insErr != nil {
			results = append(results, obReaderEventResultV70{EventID: evID, EventKind: "REPEAT_IGNORED", RepeatTapIgnored: true, Reason: insErr.Error()})
			continue
		}

		// 8. Update Tag's completed_operations & lifecycle state (mark UHF tag FINISHED after last operation)
		isLastOp := len(bulOps) > 0 && strings.EqualFold(bulOps[len(bulOps)-1].OperationID, opnID)
		nextTagState := "ACTIVE"
		if tKind == "UHF_PIECE" && isLastOp {
			nextTagState = "FINISHED"
		}
		_, _ = tx.ExecContext(ctx, `
			UPDATE public.rfid_tag_lifecycle_v56
			SET current_operation_id = $3,
			    current_reader_id = $4,
			    current_station_id = $5,
			    bulletin_id = $6::uuid,
			    completed_operations = COALESCE(completed_operations, '[]'::jsonb) || to_jsonb($3::text),
			    tag_lifecycle_state = $7,
			    status = $7,
			    last_seen_at = $8,
			    updated_at = clock_timestamp()
			WHERE tenant_id = $1 AND UPPER(epc_hex) = $2`,
			tenant, tagID, opnID, rdrID, wsID, bulUUID, nextTagState, serverNow)

		// Increment open operator work session's pieces_credited
		_, _ = tx.ExecContext(ctx, `
			UPDATE public.ob_operator_work_sessions_v70
			SET pieces_credited = pieces_credited + $4, updated_at = clock_timestamp()
			WHERE tenant_id=$1 AND factory_id=$2 AND UPPER(operator_id)=$3 AND status='OPEN'`,
			tenant, fid, optrID, creditQty)

		// Auto-promote APPROVED bulletin to IN_PRODUCTION on first valid piece scan
		if bulStatus == "APPROVED" && cutDraftUUID.MatchString(bulID) {
			_, _ = tx.ExecContext(ctx, `
				UPDATE public.operation_bulletins_v59
				SET status='IN_PRODUCTION', updated_at=clock_timestamp()
				WHERE tenant_id=$1 AND id=$2::uuid AND status='APPROVED'`, tenant, bulID)
			bulStatus = "IN_PRODUCTION"
		}

		// Check if line output on last operation reached planned_cut_qty -> prompt completion!
		if isLastOp && bulCutQty > 0 && cutDraftUUID.MatchString(bulID) {
			var cumLast int
			_ = tx.QueryRowContext(ctx, `
				SELECT COALESCE(SUM(quantity), 0)
				FROM public.ob_reader_events_v70
				WHERE tenant_id=$1 AND bulletin_id=$2::uuid AND UPPER(operation_id)=UPPER($3)
				  AND event_kind IN ('PIECE_SCAN', 'JOIN_SCAN')`, tenant, bulID, opnID).Scan(&cumLast)
			if cumLast >= bulCutQty {
				createOBNotificationTxV70(ctx, tx, tenant, fid, OBRoleIE, "", "COMPLETION_PROMPT", "INFO", bulID,
					fmt.Sprintf("Target Cut Qty Reached: %s (%d/%d pcs)", bulStyle, cumLast, bulCutQty),
					"Last-operation output has reached planned cut quantity. Mark bulletin COMPLETED to release line, operators, machines, and readers.")
			}
		}

		results = append(results, obReaderEventResultV70{
			EventID:            evID,
			EventKind:          eventKind,
			ShortBundleFlagged: shortBundleFlagged,
			SmallerTagReleased: smallerReleased,
			CreditedQty:        creditQty,
			BulletinID:         bulID,
			OperationID:        opnID,
			OperatorID:         optrID,
			ClockSkewMs:        skewMs,
		})
	}

	if err := tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusOK, map[string]any{"processed": len(results), "results": results})
}

func nonZeroFloatV70(vals ...float64) float64 {
	for _, v := range vals {
		if v > 0 {
			return v
		}
	}
	return 0
}

// GET (read-only view of factory downtime app records) & POST (external app connector sync) /api/v1/ob/external-downtime
func (s *EdgeServer) handleOBExternalDowntimeBridgeV70(w http.ResponseWriter, r *http.Request) {
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	ensureOBSchemaAndSeedV70(ctx, tx, tenant)
	factoryID := resolveRequestedFactoryIDV70(r, "")

	switch r.Method {
	case http.MethodGet:
		rows, qErr := tx.QueryContext(ctx, `
			SELECT external_event_id, source_app, line_id, workstation_id, machine_id, operator_id,
			       reason_code, approved, started_at, ended_at, duration_minutes::double precision
			FROM public.ob_external_downtime_bridge_v70
			WHERE tenant_id=$1 AND factory_id=$2
			ORDER BY started_at DESC LIMIT 100`, tenant, factoryID)
		if qErr != nil {
			http.Error(w, "Failed to query external downtime bridge", http.StatusServiceUnavailable)
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var extID, src, lid, ws, mc, opID, reason string
			var app bool
			var st time.Time
			var en sql.NullTime
			var dur float64
			if rows.Scan(&extID, &src, &lid, &ws, &mc, &opID, &reason, &app, &st, &en, &dur) == nil {
				enDisp := ""
				if en.Valid {
					t := en.Time
					enDisp = formatOBDateDDMMYYYYV69(&t)
				}
				items = append(items, map[string]any{
					"external_event_id": extID, "source_app": src, "line_id": lid,
					"workstation_id": ws, "machine_id": mc, "operator_id": opID,
					"reason_code": reason, "approved": app,
					"started_display":  formatOBDateDDMMYYYYV69(&st),
					"ended_display":    enDisp,
					"duration_minutes": roundTo2(dur),
				})
			}
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{
			"bridge_mode": "READ_ONLY_EXTERNAL_CONNECTOR",
			"factory_id":  factoryID,
			"count":       len(items),
			"records":     items,
		})

	case http.MethodPost:
		// Connector ingestion endpoint for the factory's existing downtime application
		var req struct {
			ExternalEventID string  `json:"external_event_id"`
			SourceApp       string  `json:"source_app"`
			LineID          string  `json:"line_id"`
			WorkstationID   string  `json:"workstation_id"`
			MachineID       string  `json:"machine_id"`
			OperatorID      string  `json:"operator_id"`
			ReasonCode      string  `json:"reason_code"`
			Approved        bool    `json:"approved"`
			StartedAt       string  `json:"started_at"`
			DurationMinutes float64 `json:"duration_minutes"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.ExternalEventID) == "" || req.DurationMinutes <= 0 {
			http.Error(w, "external_event_id and positive duration_minutes are required", http.StatusBadRequest)
			return
		}
		stTime := time.Now().UTC().Add(-time.Duration(req.DurationMinutes) * time.Minute)
		if parsed := parseOBValidityTimeV67(req.StartedAt); parsed != nil {
			stTime = *parsed
		}
		enTime := stTime.Add(time.Duration(req.DurationMinutes * float64(time.Minute)))
		_, err := tx.ExecContext(ctx, `
			INSERT INTO public.ob_external_downtime_bridge_v70 (
				tenant_id, factory_id, external_event_id, source_app, line_id, workstation_id, machine_id,
				operator_id, reason_code, approved, started_at, ended_at, duration_minutes, synced_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, clock_timestamp())
			ON CONFLICT (tenant_id, external_event_id) DO UPDATE SET
				approved=EXCLUDED.approved, ended_at=EXCLUDED.ended_at, duration_minutes=EXCLUDED.duration_minutes, synced_at=clock_timestamp()`,
			tenant, factoryID, strings.TrimSpace(req.ExternalEventID), nonEmptyOr(req.SourceApp, "FACTORY_DOWNTIME_APP"),
			strings.ToUpper(strings.TrimSpace(req.LineID)), strings.ToUpper(strings.TrimSpace(req.WorkstationID)),
			strings.ToUpper(strings.TrimSpace(req.MachineID)), strings.ToUpper(strings.TrimSpace(req.OperatorID)),
			strings.TrimSpace(req.ReasonCode), req.Approved, stTime, enTime, roundTo2(req.DurationMinutes))
		if err != nil {
			http.Error(w, "Failed to sync external downtime record: "+err.Error(), http.StatusServiceUnavailable)
			return
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"status": "synced", "external_event_id": req.ExternalEventID})

	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// POST & GET /api/v1/ob/checker/inspect — Persistent Manual-Tap Checker Inspection & Alteration Creation
func (s *EdgeServer) handleOBCheckerInspectV70(w http.ResponseWriter, r *http.Request) {
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	ensureOBSchemaAndSeedV70(ctx, tx, tenant)
	factoryID := resolveRequestedFactoryIDV70(r, "")

	if r.Method == http.MethodGet {
		bulFilter := strings.TrimSpace(r.URL.Query().Get("bulletin_id"))
		var bulUUID any
		if cutDraftUUID.MatchString(bulFilter) {
			bulUUID = bulFilter
		}
		rows, qErr := tx.QueryContext(ctx, `
			SELECT id::text, COALESCE(bulletin_id::text, ''), line_id, operation_id, operator_id,
			       checker_id, checker_type, tag_id, pieces_checked, tag_piece_count,
			       count_mismatch, count_delta, defects_found, fault_type_id, dhu_pct::double precision, inspected_at
			FROM public.ob_checker_inspections_v70
			WHERE tenant_id=$1 AND factory_id=$2 AND ($3::uuid IS NULL OR bulletin_id=$3::uuid)
			ORDER BY inspected_at DESC LIMIT 100`, tenant, factoryID, bulUUID)
		if qErr != nil {
			http.Error(w, "Failed to load checker inspections", http.StatusServiceUnavailable)
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, bID, lid, opnID, optrID, chkID, chkType, tid, fltID string
			var pcs, tagPcs, delta, defs int
			var mismatch bool
			var dhu float64
			var ts time.Time
			if rows.Scan(&id, &bID, &lid, &opnID, &optrID, &chkID, &chkType, &tid, &pcs, &tagPcs, &mismatch, &delta, &defs, &fltID, &dhu, &ts) == nil {
				items = append(items, map[string]any{
					"id": id, "bulletin_id": bID, "line_id": lid, "operation_id": opnID, "operator_id": optrID,
					"checker_id": chkID, "checker_type": chkType, "tag_id": tid,
					"pieces_checked": pcs, "tag_piece_count": tagPcs,
					"count_mismatch": mismatch, "count_delta": delta,
					"defects_found": defs, "fault_type_id": fltID, "dhu_pct": dhu,
					"inspected_display": formatOBDateDDMMYYYYV69(&ts),
				})
			}
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"count": len(items), "inspections": items})
		return
	}

	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		BulletinID    string `json:"bulletin_id"`
		LineID        string `json:"line_id"`
		OperationID   string `json:"operation_id"`
		OperatorID    string `json:"operator_id"`
		CheckerID     string `json:"checker_id"`
		CheckerType   string `json:"checker_type"` // INLINE | ENDLINE
		TagID         string `json:"tag_id"`
		ManualPassTap bool   `json:"manual_pass_tap"`
		PiecesChecked int    `json:"pieces_checked"`
		TagPieceCount int    `json:"tag_piece_count"`
		DefectsFound  int    `json:"defects_found"`
		FaultTypeID   string `json:"fault_type_id"`
		Notes         string `json:"notes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}

	// Auto-lookup tag piece count from rfid_tag_lifecycle_v56 if tag_id provided and tag_piece_count omitted
	tagID := strings.ToUpper(strings.TrimSpace(req.TagID))
	if tagID != "" && req.TagPieceCount <= 0 {
		var tQty float64
		if tx.QueryRowContext(ctx, `SELECT COALESCE(qty, 0)::double precision FROM public.rfid_tag_lifecycle_v56 WHERE tenant_id=$1 AND UPPER(epc_hex)=$2`, tenant, tagID).Scan(&tQty) == nil && int(tQty) > 0 {
			req.TagPieceCount = int(tQty)
		}
	}

	eval, eErr := evaluateCheckerDHUV69(obCheckerDHUReqV69{
		BulletinID:    req.BulletinID,
		OperationID:   req.OperationID,
		OperatorID:    req.OperatorID,
		CheckerID:     req.CheckerID,
		CheckerType:   req.CheckerType,
		ManualPassTap: req.ManualPassTap,
		PiecesChecked: req.PiecesChecked,
		TagPieceCount: req.TagPieceCount,
		DefectsFound:  req.DefectsFound,
		FaultType:     req.FaultTypeID,
	})
	if eErr != nil {
		http.Error(w, eErr.Error(), http.StatusBadRequest)
		return
	}

	chkType := strings.ToUpper(strings.TrimSpace(req.CheckerType))
	if chkType != "ENDLINE" {
		chkType = "INLINE"
	}
	chkID := nonEmptyOr(strings.ToUpper(strings.TrimSpace(req.CheckerID)), "CHECKER-01")
	opnID := nonEmptyOr(strings.ToUpper(strings.TrimSpace(req.OperationID)), "OP-QC")
	optrID := strings.ToUpper(strings.TrimSpace(req.OperatorID))
	lid := nonEmptyOr(strings.ToUpper(strings.TrimSpace(req.LineID)), "LINE-01")
	fltID := strings.ToUpper(strings.TrimSpace(req.FaultTypeID))

	// Validate fault_type_id exists and applies to operation_id when defects_found > 0
	fltDesc := fltID
	if req.DefectsFound > 0 {
		if fltID == "" {
			http.Error(w, "ERR_FAULT_TYPE_REQUIRED: fault_type_id from Fault Type Master is required when defects_found > 0", http.StatusBadRequest)
			return
		}
		var opsCSV string
		if tx.QueryRowContext(ctx, `
			SELECT description, array_to_string(applicable_operations, ',')
			FROM public.ob_fault_types_v70
			WHERE tenant_id=$1 AND factory_id=$2 AND UPPER(fault_type_id)=$3 AND active=true`,
			tenant, factoryID, fltID).Scan(&fltDesc, &opsCSV) == nil {
			appOps := parseOBMasterTextArray(opsCSV)
			allowed := false
			for _, ao := range appOps {
				if strings.EqualFold(ao, "ALL") || strings.EqualFold(ao, opnID) {
					allowed = true
					break
				}
			}
			if !allowed {
				http.Error(w, fmt.Sprintf("ERR_FAULT_NOT_APPLICABLE: fault type %s does not apply to operation %s", fltID, opnID), http.StatusBadRequest)
				return
			}
		}
	}

	var bulUUID any
	if cutDraftUUID.MatchString(strings.TrimSpace(req.BulletinID)) {
		bulUUID = strings.TrimSpace(req.BulletinID)
	}

	var inspID string
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO public.ob_checker_inspections_v70 (
			tenant_id, factory_id, bulletin_id, line_id, operation_id, operator_id,
			checker_id, checker_type, tag_id, manual_pass_tap, pieces_checked, tag_piece_count,
			count_mismatch, count_delta, defects_found, fault_type_id, dhu_pct, notes
		) VALUES ($1,$2,$3::uuid,$4,$5,$6,$7,$8,$9,true,$10,$11,$12,$13,$14,$15,$16,$17)
		RETURNING id::text`,
		tenant, factoryID, bulUUID, lid, opnID, optrID, chkID, chkType, tagID,
		req.PiecesChecked, req.TagPieceCount, eval.CountMismatch, eval.CountDelta,
		req.DefectsFound, fltID, eval.DHUPct, strings.TrimSpace(req.Notes)).Scan(&inspID); err != nil {
		http.Error(w, "Failed to persist checker inspection: "+err.Error(), http.StatusServiceUnavailable)
		return
	}

	if eval.CountMismatch {
		createOBNotificationTxV70(ctx, tx, tenant, factoryID, OBRoleIE, "", "COUNT_MISMATCH", "CRITICAL", req.BulletinID,
			fmt.Sprintf("Checker Count Mismatch on %s (%s)", lid, opnID), eval.AlertMessage)
		createOBNotificationTxV70(ctx, tx, tenant, factoryID, OBRoleViewer, "", "COUNT_MISMATCH", "CRITICAL", req.BulletinID,
			fmt.Sprintf("Checker Count Mismatch on %s (%s)", lid, opnID), eval.AlertMessage)
	}

	var altID string
	if req.DefectsFound > 0 {
		if optrID == "" && tagID != "" && opnID != "" {
			// Trace responsible sewing operator from credited reader events for (tag_id, operation_id)
			var tracedOp string
			if tx.QueryRowContext(ctx, `
				SELECT operator_id FROM public.ob_reader_events_v70
				WHERE tenant_id=$1 AND tag_id=$2 AND operation_id=$3 AND event_kind IN ('PIECE_SCAN', 'JOIN_SCAN')
				  AND COALESCE(operator_id, '') <> ''
				ORDER BY server_timestamp DESC LIMIT 1`, tenant, tagID, opnID).Scan(&tracedOp) == nil && strings.TrimSpace(tracedOp) != "" {
				optrID = strings.TrimSpace(tracedOp)
			}
		}
		if optrID == "" {
			optrID = "UNASSIGNED_OP"
		}
		_ = tx.QueryRowContext(ctx, `
			INSERT INTO public.ob_alterations_v70 (
				tenant_id, factory_id, inspection_id, bulletin_id, line_id, operation_id,
				operator_id, checker_id, tag_id, fault_type_id, fault_description, defect_qty, status, notes
			) VALUES ($1,$2,$3::uuid,$4::uuid,$5,$6,$7,$8,$9,$10,$11,$12,'OPEN',$13)
			RETURNING id::text`,
			tenant, factoryID, inspID, bulUUID, lid, opnID, optrID, chkID, tagID, fltID, fltDesc, req.DefectsFound, strings.TrimSpace(req.Notes)).Scan(&altID)
	}

	if err := tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusServiceUnavailable)
		return
	}
	docJSON(w, http.StatusOK, map[string]any{
		"inspection_id":              inspID,
		"alteration_id":              altID,
		"dhu_pct":                    eval.DHUPct,
		"count_mismatch":             eval.CountMismatch,
		"count_delta":                eval.CountDelta,
		"alteration_opened":          eval.AlterationOpened,
		"production_credit_deducted": false,
		"alert_message":              eval.AlertMessage,
	})
}

// GET (operator smart-device alteration queue) & PATCH (operator hand_back / checker manual-tap close) /api/v1/ob/alterations
func (s *EdgeServer) handleOBAlterationsV70(w http.ResponseWriter, r *http.Request) {
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	ensureOBSchemaAndSeedV70(ctx, tx, tenant)
	factoryID := resolveRequestedFactoryIDV70(r, "")

	switch r.Method {
	case http.MethodGet:
		optrFilter := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("operator_id")))
		lineFilter := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("line_id")))
		statusFilter := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("status")))
		bulFilter := strings.TrimSpace(r.URL.Query().Get("bulletin_id"))
		var bulUUID any
		if cutDraftUUID.MatchString(bulFilter) {
			bulUUID = bulFilter
		}
		rows, qErr := tx.QueryContext(ctx, `
			SELECT id::text, COALESCE(bulletin_id::text, ''), line_id, operation_id, operator_id,
			       checker_id, tag_id, fault_type_id, fault_description, defect_qty, status,
			       opened_at, handed_back_at, closed_at
			FROM public.ob_alterations_v70
			WHERE tenant_id=$1 AND factory_id=$2
			  AND ($3='' OR UPPER(operator_id)=$3)
			  AND ($4='' OR UPPER(line_id)=$4)
			  AND ($5='' OR UPPER(status)=$5)
			  AND ($6::uuid IS NULL OR bulletin_id=$6::uuid)
			ORDER BY opened_at DESC LIMIT 200`,
			tenant, factoryID, optrFilter, lineFilter, statusFilter, bulUUID)
		if qErr != nil {
			http.Error(w, "Failed to query alterations", http.StatusServiceUnavailable)
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id, bID, lid, opnID, optrID, chkID, tid, fltID, fltDesc, st string
			var qty int
			var opAt time.Time
			var hbAt, clAt sql.NullTime
			if rows.Scan(&id, &bID, &lid, &opnID, &optrID, &chkID, &tid, &fltID, &fltDesc, &qty, &st, &opAt, &hbAt, &clAt) == nil {
				hbDisp, clDisp := "", ""
				if hbAt.Valid {
					t := hbAt.Time
					hbDisp = formatOBDateDDMMYYYYV69(&t)
				}
				if clAt.Valid {
					t := clAt.Time
					clDisp = formatOBDateDDMMYYYYV69(&t)
				}
				items = append(items, map[string]any{
					"id": id, "bulletin_id": bID, "line_id": lid, "operation_id": opnID,
					"operator_id": optrID, "checker_id": chkID, "tag_id": tid,
					"fault_type_id": fltID, "fault_description": fltDesc, "defect_qty": qty,
					"status": st, "opened_display": formatOBDateDDMMYYYYV69(&opAt),
					"handed_back_display": hbDisp, "closed_display": clDisp,
				})
			}
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"count": len(items), "alterations": items})

	case http.MethodPatch:
		var req struct {
			ID            string `json:"id"`
			Action        string `json:"action"` // hand_back | close
			CheckerID     string `json:"checker_id"`
			ManualPassTap bool   `json:"manual_pass_tap"`
			Notes         string `json:"notes"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !cutDraftUUID.MatchString(strings.TrimSpace(req.ID)) {
			http.Error(w, "valid alteration id UUID is required", http.StatusBadRequest)
			return
		}
		act := strings.ToLower(strings.TrimSpace(req.Action))
		if act == "hand_back" {
			_, _ = tx.ExecContext(ctx, `
				UPDATE public.ob_alterations_v70
				SET status='HANDED_BACK', handed_back_at=clock_timestamp(),
				    notes=CASE WHEN $3<>'' THEN $3 ELSE notes END
				WHERE tenant_id=$1 AND id=$2::uuid`, tenant, strings.TrimSpace(req.ID), strings.TrimSpace(req.Notes))
			_ = tx.Commit()
			docJSON(w, http.StatusOK, map[string]any{"status": "HANDED_BACK", "id": req.ID})
			return
		}
		if act == "close" {
			if !req.ManualPassTap {
				http.Error(w, "ERR_MANUAL_TAP_REQUIRED: Checker must confirm repaired piece closure with a manual Pass tap.", http.StatusBadRequest)
				return
			}
			_, _ = tx.ExecContext(ctx, `
				UPDATE public.ob_alterations_v70
				SET status='CLOSED', closed_at=clock_timestamp(),
				    closed_by_checker_id=$3, closed_manual_tap=true,
				    notes=CASE WHEN $4<>'' THEN $4 ELSE notes END
				WHERE tenant_id=$1 AND id=$2::uuid`,
				tenant, strings.TrimSpace(req.ID), nonEmptyOr(req.CheckerID, "CHECKER-01"), strings.TrimSpace(req.Notes))
			_ = tx.Commit()
			docJSON(w, http.StatusOK, map[string]any{"status": "CLOSED", "id": req.ID, "production_credit_deducted": false})
			return
		}
		http.Error(w, "action must be hand_back or close", http.StatusBadRequest)

	default:
		w.Header().Set("Allow", "GET, PATCH")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// GET /api/v1/ob/dhu?factory_id=FAC-01&bulletin_id=...&line_id=...
// PRD p. 15: Feeds DHU per operator, per operation, and per line for each HOUR, DAY, and BULLETIN.
func (s *EdgeServer) handleOBDHUSummaryV70(w http.ResponseWriter, r *http.Request) {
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
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	ensureOBSchemaAndSeedV70(ctx, tx, tenant)
	factoryID := resolveRequestedFactoryIDV70(r, "")
	bulFilter := strings.TrimSpace(r.URL.Query().Get("bulletin_id"))
	lineFilter := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("line_id")))
	var bulUUID any
	if cutDraftUUID.MatchString(bulFilter) {
		bulUUID = bulFilter
	}

	computeGroupedDHU := func(groupCol, windowSQL string) []map[string]any {
		q := fmt.Sprintf(`
			SELECT COALESCE(NULLIF(%s, ''), 'UNSPECIFIED') AS grp,
			       COALESCE(SUM(pieces_checked), 0),
			       COALESCE(SUM(defects_found), 0)
			FROM public.ob_checker_inspections_v70
			WHERE tenant_id=$1 AND factory_id=$2
			  AND ($3::uuid IS NULL OR bulletin_id=$3::uuid)
			  AND ($4='' OR UPPER(line_id)=$4)
			  %s
			GROUP BY grp
			ORDER BY grp ASC`, groupCol, windowSQL)
		rows, qErr := tx.QueryContext(ctx, q, tenant, factoryID, bulUUID, lineFilter)
		if qErr != nil {
			return []map[string]any{}
		}
		defer rows.Close()
		res := []map[string]any{}
		for rows.Next() {
			var grp string
			var pcs, defs int
			if rows.Scan(&grp, &pcs, &defs) == nil && pcs > 0 {
				res = append(res, map[string]any{
					"key":            grp,
					"pieces_checked": pcs,
					"defects_found":  defs,
					"dhu_pct":        roundTo2((float64(defs) / float64(pcs)) * 100.0),
				})
			}
		}
		return res
	}

	winHour := "AND inspected_at >= clock_timestamp() - interval '60 minutes'"
	winDay := "AND inspected_at >= date_trunc('day', clock_timestamp())"
	winBul := ""

	out := map[string]any{
		"factory_id":  factoryID,
		"bulletin_id": bulFilter,
		"line_id":     lineFilter,
		"hourly": map[string]any{
			"by_operator":  computeGroupedDHU("operator_id", winHour),
			"by_operation": computeGroupedDHU("operation_id", winHour),
			"by_line":      computeGroupedDHU("line_id", winHour),
		},
		"daily": map[string]any{
			"by_operator":  computeGroupedDHU("operator_id", winDay),
			"by_operation": computeGroupedDHU("operation_id", winDay),
			"by_line":      computeGroupedDHU("line_id", winDay),
		},
		"per_bulletin": map[string]any{
			"by_operator":  computeGroupedDHU("operator_id", winBul),
			"by_operation": computeGroupedDHU("operation_id", winBul),
			"by_line":      computeGroupedDHU("line_id", winBul),
		},
	}
	_ = tx.Commit()
	docJSON(w, http.StatusOK, out)
}

// GET /api/v1/ob/live-production?factory_id=FAC-01&line_id=...&bulletin_id=... (Screen 8 Live Production TV/Tablet/Phone Feed)
func (s *EdgeServer) handleOBLiveProductionV70(w http.ResponseWriter, r *http.Request) {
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
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	caller := resolveOBUserPrincipalV70(ctx, tx, r, tenant, "")
	factoryID := resolveRequestedFactoryIDV70(r, "")
	if !caller.HasFactoryAccess(factoryID) {
		http.Error(w, "ERR_FACTORY_FORBIDDEN: caller does not have access to factory "+factoryID, http.StatusForbidden)
		return
	}

	bulID := strings.TrimSpace(r.URL.Query().Get("bulletin_id"))
	lineID := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("line_id")))

	if !cutDraftUUID.MatchString(bulID) {
		// Auto-pick active IN_PRODUCTION or APPROVED bulletin on the requested line (or factory)
		_ = tx.QueryRowContext(ctx, `
			SELECT id::text
			FROM public.operation_bulletins_v59
			WHERE tenant_id=$1
			  AND COALESCE(factory_id, 'FAC-01')=$2
			  AND ($3='' OR UPPER(COALESCE(line_id, 'LINE-01'))=$3)
			  AND status IN ('IN_PRODUCTION', 'APPROVED')
			ORDER BY (CASE WHEN status='IN_PRODUCTION' THEN 0 ELSE 1 END) ASC, updated_at DESC
			LIMIT 1`, tenant, factoryID, lineID).Scan(&bulID)
	}

	if !cutDraftUUID.MatchString(bulID) {
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{
			"active":               false,
			"factory_id":           factoryID,
			"line_id":              lineID,
			"refresh_interval_sec": 30,
			"message":              "No APPROVED or IN_PRODUCTION bulletin currently active on this line.",
		})
		return
	}

	var bCode, st, po, status, lid string
	var ordQty, cutQty, tgtDay, shiftMin int
	var workHrs, tgtHr float64
	var vf, vt sql.NullTime
	var opsRaw []byte
	if err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(bulletin_code, ''), style_code, po_number, status, COALESCE(line_id, 'LINE-01'),
		       COALESCE(order_qty, 0), COALESCE(planned_cut_qty, 0), planned_target_per_day, shift_minutes,
		       COALESCE(working_hours_per_day, 8.0)::double precision, COALESCE(target_per_hour, 0)::double precision,
		       valid_from, valid_to, operations
		FROM public.operation_bulletins_v59
		WHERE tenant_id=$1 AND id=$2::uuid`, tenant, bulID).Scan(
		&bCode, &st, &po, &status, &lid, &ordQty, &cutQty, &tgtDay, &shiftMin, &workHrs, &tgtHr, &vf, &vt, &opsRaw,
	); err != nil {
		http.Error(w, "Bulletin not found", http.StatusNotFound)
		return
	}
	if cutQty <= 0 {
		cutQty = ordQty
	}
	if workHrs <= 0 {
		workHrs = 8.0
	}
	if tgtHr <= 0 && tgtDay > 0 {
		tgtHr = roundTo2(float64(tgtDay) / workHrs)
	}

	var ops []operationBulletinOp
	_ = json.Unmarshal(opsRaw, &ops)

	// Per-operation current-hour and cumulative scan counts
	hrQtyByOp := map[string]int{}
	cumQtyByOp := map[string]int{}
	eRows, eErr := tx.QueryContext(ctx, `
		SELECT UPPER(operation_id),
		       COALESCE(SUM(CASE WHEN server_timestamp >= clock_timestamp() - interval '60 minutes' THEN quantity ELSE 0 END), 0),
		       COALESCE(SUM(quantity), 0)
		FROM public.ob_reader_events_v70
		WHERE tenant_id=$1 AND bulletin_id=$2::uuid AND event_kind IN ('PIECE_SCAN', 'JOIN_SCAN')
		GROUP BY UPPER(operation_id)`, tenant, bulID)
	if eErr == nil {
		for eRows.Next() {
			var k string
			var hq, cq int
			if eRows.Scan(&k, &hq, &cq) == nil {
				hrQtyByOp[k] = hq
				cumQtyByOp[k] = cq
			}
		}
		_ = eRows.Close()
	}

	// Per-operation DHU & open alterations
	dhuByOp := map[string]float64{}
	var lineChecked, lineDefects int
	dRows, dErr := tx.QueryContext(ctx, `
		SELECT UPPER(operation_id), COALESCE(SUM(pieces_checked), 0), COALESCE(SUM(defects_found), 0)
		FROM public.ob_checker_inspections_v70
		WHERE tenant_id=$1 AND bulletin_id=$2::uuid
		GROUP BY UPPER(operation_id)`, tenant, bulID)
	if dErr == nil {
		for dRows.Next() {
			var k string
			var pcs, defs int
			if dRows.Scan(&k, &pcs, &defs) == nil && pcs > 0 {
				dhuByOp[k] = roundTo2((float64(defs) / float64(pcs)) * 100.0)
				lineChecked += pcs
				lineDefects += defs
			}
		}
		_ = dRows.Close()
	}

	openAltByOp := map[string]int{}
	totalOpenAlt := 0
	aRows, aErr := tx.QueryContext(ctx, `
		SELECT UPPER(operation_id), COUNT(*)
		FROM public.ob_alterations_v70
		WHERE tenant_id=$1 AND bulletin_id=$2::uuid AND status <> 'CLOSED'
		GROUP BY UPPER(operation_id)`, tenant, bulID)
	if aErr == nil {
		for aRows.Next() {
			var k string
			var c int
			if aRows.Scan(&k, &c) == nil {
				openAltByOp[k] = c
				totalOpenAlt += c
			}
		}
		_ = aRows.Close()
	}

	liveOps := make([]map[string]any, 0, len(ops))
	lastOpHr, lastOpCum := 0, 0
	belowTargetCount := 0
	for idx, op := range ops {
		key := strings.ToUpper(strings.TrimSpace(op.OperationID))
		hq := hrQtyByOp[key]
		cq := cumQtyByOp[key]
		opTgtHr := float64(op.TargetPerHr)
		if opTgtHr <= 0 {
			opTgtHr = tgtHr
		}
		below := opTgtHr > 0 && float64(hq) < opTgtHr
		if below {
			belowTargetCount++
		}
		if idx == len(ops)-1 {
			lastOpHr = hq
			lastOpCum = cq
		}
		liveOps = append(liveOps, map[string]any{
			"sl_no":             op.SlNo,
			"section":           op.Section,
			"operation_id":      op.OperationID,
			"description":       op.Description,
			"operator_id":       op.OperatorID,
			"workstation_id":    nonEmptyOr(op.WorkstationID, op.MachineID),
			"reader_id":         op.ReaderID,
			"target_per_hour":   roundTo1(opTgtHr),
			"current_hour_pcs":  hq,
			"cumulative_pcs":    cq,
			"below_target":      below,
			"dhu_pct":           dhuByOp[key],
			"open_alterations":  openAltByOp[key],
			"is_last_operation": idx == len(ops)-1,
		})
	}

	lineDHU := 0.0
	if lineChecked > 0 {
		lineDHU = roundTo2((float64(lineDefects) / float64(lineChecked)) * 100.0)
	}

	// Compute live forecast end date
	rateForForecast := float64(lastOpHr)
	if rateForForecast <= 0 {
		rateForForecast = nonZeroFloatV70(tgtHr, 100.0)
	}
	remQty := maxIntV70(0, cutQty-lastOpCum)
	forecastEnd := time.Now().UTC()
	if remQty > 0 {
		if lpRes, lpErr := computeLinePlanV69(obLinePlanInputV69{
			LineID:            lid,
			OrderQty:          remQty,
			TargetPerDay:      maxIntV70(1, int(math.Round(rateForForecast*workHrs))),
			LineAvailableFrom: time.Now().UTC().Format("2006-01-02T15:04"),
			WeeklyOffDays:     []string{"Sunday"},
			Holidays:          loadActiveFactoryHolidaysTxV70(ctx, tx, tenant, factoryID),
		}); lpErr == nil {
			if pe := parseOBValidityTimeV67(lpRes.PlannedEnd); pe != nil {
				forecastEnd = *pe
			}
		}
	}

	var vfPtr, vtPtr *time.Time
	overrun := false
	if vf.Valid {
		t := vf.Time
		vfPtr = &t
	}
	if vt.Valid {
		t := vt.Time
		vtPtr = &t
		overrun = forecastEnd.After(t.Add(15 * time.Minute))
	}
	nowUTC := time.Now().UTC()
	_ = tx.Commit()

	progPct := 0.0
	if cutQty > 0 {
		progPct = roundTo1((float64(lastOpCum) / float64(cutQty)) * 100.0)
	}

	docJSON(w, http.StatusOK, map[string]any{
		"active":                 true,
		"refresh_interval_sec":   30,
		"refreshed_at_display":   formatOBDateDDMMYYYYV69(&nowUTC),
		"factory_id":             factoryID,
		"bulletin_id":            bulID,
		"bulletin_code":          bCode,
		"style_code":             st,
		"po_number":              po,
		"status":                 status,
		"line_id":                lid,
		"planned_cut_qty":        cutQty,
		"target_per_day":         tgtDay,
		"target_per_hour":        roundTo1(tgtHr),
		"line_current_hour_pcs":  lastOpHr,
		"line_cumulative_pcs":    lastOpCum,
		"progress_pct":           progPct,
		"completion_ready":       cutQty > 0 && lastOpCum >= cutQty,
		"planned_start_display":  formatOBDateDDMMYYYYV69(vfPtr),
		"planned_end_display":    formatOBDateDDMMYYYYV69(vtPtr),
		"forecast_end_display":   formatOBDateDDMMYYYYV69(&forecastEnd),
		"overrun_detected":       overrun,
		"line_dhu_pct":           lineDHU,
		"open_alterations_count": totalOpenAlt,
		"below_target_ops_count": belowTargetCount,
		"operations":             liveOps,
	})
}

func computeScheduledBreakOverlapMinsV71(breaks []obTimeWindowV69, start, end time.Time) float64 {
	if len(breaks) == 0 || !end.After(start) {
		return 0
	}
	day := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, start.Location())
	endDay := time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, end.Location())
	total := 0.0
	for !day.After(endDay) {
		for _, br := range breaks {
			bStartMin, err1 := parseHHMMV69(br.Start)
			bEndMin, err2 := parseHHMMV69(br.End)
			if err1 != nil || err2 != nil || bEndMin <= bStartMin {
				continue
			}
			bStart := day.Add(time.Duration(bStartMin) * time.Minute)
			bEnd := day.Add(time.Duration(bEndMin) * time.Minute)
			if start.Before(bEnd) && bStart.Before(end) {
				ovStart := start
				if bStart.After(ovStart) {
					ovStart = bStart
				}
				ovEnd := end
				if bEnd.Before(ovEnd) {
					ovEnd = bEnd
				}
				if ovEnd.After(ovStart) {
					total += ovEnd.Sub(ovStart).Minutes()
				}
			}
		}
		day = day.AddDate(0, 0, 1)
	}
	return roundTo2(total)
}

func computeScheduledBreakOverlapMinsTxV71(ctx context.Context, tx *sql.Tx, tenant, bulletinID string, start, end time.Time) float64 {
	if tx == nil || !cutDraftUUID.MatchString(strings.TrimSpace(bulletinID)) || !end.After(start) {
		return 0
	}
	var calRaw []byte
	if _, spErr := tx.ExecContext(ctx, "SAVEPOINT sp_brk_ov_v71"); spErr == nil {
		_ = tx.QueryRowContext(ctx, `
			SELECT COALESCE(working_calendar, '{}'::jsonb)
			FROM public.operation_bulletins_v59
			WHERE tenant_id=$1 AND id=$2::uuid`, tenant, bulletinID).Scan(&calRaw)
		_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_brk_ov_v71")
	}
	if len(calRaw) == 0 {
		return 0
	}
	var cal obLinePlanInputV69
	if json.Unmarshal(calRaw, &cal) != nil || len(cal.Breaks) == 0 {
		return 0
	}
	return computeScheduledBreakOverlapMinsV71(cal.Breaks, start, end)
}

func lookupFrozenBulletinOpSAMTxV71(ctx context.Context, tx *sql.Tx, tenant, bulletinID, operationID string) float64 {
	if tx == nil || !cutDraftUUID.MatchString(strings.TrimSpace(bulletinID)) || strings.TrimSpace(operationID) == "" {
		return 0
	}
	var opsRaw []byte
	if _, spErr := tx.ExecContext(ctx, "SAVEPOINT sp_frz_sam_v71"); spErr == nil {
		_ = tx.QueryRowContext(ctx, `
			SELECT COALESCE(operations, '[]'::jsonb)
			FROM public.operation_bulletins_v59
			WHERE tenant_id=$1 AND id=$2::uuid`, tenant, bulletinID).Scan(&opsRaw)
		_, _ = tx.ExecContext(ctx, "RELEASE SAVEPOINT sp_frz_sam_v71")
	}
	var ops []operationBulletinOp
	if json.Unmarshal(opsRaw, &ops) == nil {
		for _, op := range ops {
			if strings.EqualFold(strings.TrimSpace(op.OperationID), strings.TrimSpace(operationID)) {
				return nonZeroFloatV70(op.PlanningSAM, op.SAM)
			}
		}
	}
	return 0
}
