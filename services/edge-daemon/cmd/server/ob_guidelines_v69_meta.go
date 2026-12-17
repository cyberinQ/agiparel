// Author: Sunil Jain, CyberinQ LLC
// Batch 9: PostgreSQL persistence for OB v69 review_comment, calendar_plan, and multi-line line_plans.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

type obV69MetaRecord struct {
	BulletinID    string          `json:"bulletin_id"`
	ReviewComment string          `json:"review_comment,omitempty"`
	CalendarPlan  json.RawMessage `json:"calendar_plan,omitempty"`
	LinePlans     json.RawMessage `json:"line_plans,omitempty"`
	UpdatedAt     string          `json:"updated_at,omitempty"`
}

func ensureOBV69MetaTable(ctx context.Context, tx *sql.Tx) error {
	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT to_regclass('public.operation_bulletin_v69_meta') IS NOT NULL`).Scan(&exists); err == nil && exists {
		return nil
	}
	return execWithSavepointV70(ctx, tx, "sp_ensure_ob_v69_meta", `
		CREATE TABLE IF NOT EXISTS public.operation_bulletin_v69_meta (
			tenant_id      TEXT NOT NULL,
			bulletin_id    UUID NOT NULL,
			review_comment TEXT NOT NULL DEFAULT '',
			calendar_plan  JSONB NOT NULL DEFAULT '{}'::jsonb,
			line_plans     JSONB NOT NULL DEFAULT '[]'::jsonb,
			updated_at     TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
			PRIMARY KEY (tenant_id, bulletin_id)
		)`)
}

// normalizeOBV69MetaJSON ensures calendar_plan is a JSON object and line_plans is a JSON array.
func normalizeOBV69MetaJSON(raw json.RawMessage, expectedPrefix byte, fallback string) string {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" || !json.Valid([]byte(s)) || s[0] != expectedPrefix {
		return fallback
	}
	return s
}

func upsertOBV69MetaTx(ctx context.Context, tx *sql.Tx, tenant, bulletinID, reviewComment string, calPlan, linePlans json.RawMessage) error {
	if strings.TrimSpace(bulletinID) == "" {
		return nil
	}
	if err := ensureOBV69MetaTable(ctx, tx); err != nil {
		return err
	}
	calStr := normalizeOBV69MetaJSON(calPlan, '{', "{}")
	lpStr := normalizeOBV69MetaJSON(linePlans, '[', "[]")
	return execWithSavepointV70(ctx, tx, "sp_upsert_ob_v69_meta", `
		INSERT INTO public.operation_bulletin_v69_meta (tenant_id, bulletin_id, review_comment, calendar_plan, line_plans, updated_at)
		VALUES ($1, $2::uuid, $3, $4::jsonb, $5::jsonb, clock_timestamp())
		ON CONFLICT (tenant_id, bulletin_id) DO UPDATE SET
			review_comment = CASE WHEN EXCLUDED.review_comment <> '' THEN EXCLUDED.review_comment ELSE public.operation_bulletin_v69_meta.review_comment END,
			calendar_plan  = CASE WHEN EXCLUDED.calendar_plan <> '{}'::jsonb THEN EXCLUDED.calendar_plan ELSE public.operation_bulletin_v69_meta.calendar_plan END,
			line_plans     = CASE WHEN EXCLUDED.line_plans <> '[]'::jsonb THEN EXCLUDED.line_plans ELSE public.operation_bulletin_v69_meta.line_plans END,
			updated_at     = clock_timestamp()`,
		tenant, bulletinID, strings.TrimSpace(reviewComment), calStr, lpStr,
	)
}

func (s *EdgeServer) handleOBV69Meta(w http.ResponseWriter, r *http.Request) {
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	switch r.Method {
	case http.MethodGet:
		id := strings.TrimSpace(r.URL.Query().Get("bulletin_id"))
		if id == "" {
			http.Error(w, "bulletin_id query parameter is required", http.StatusBadRequest)
			return
		}
		tx, err := s.docTransaction(ctx, tenant)
		if err != nil {
			http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
			return
		}
		defer tx.Rollback()
		if err := ensureOBV69MetaTable(ctx, tx); err != nil {
			http.Error(w, "Failed to initialize v69 meta table", http.StatusServiceUnavailable)
			return
		}
		var rec obV69MetaRecord
		rec.BulletinID = id
		var calRaw, lpRaw []byte
		var upd time.Time
		qErr := tx.QueryRowContext(ctx, `
			SELECT review_comment, calendar_plan, line_plans, updated_at
			FROM public.operation_bulletin_v69_meta
			WHERE tenant_id=$1 AND bulletin_id=$2::uuid`, tenant, id).Scan(
			&rec.ReviewComment, &calRaw, &lpRaw, &upd,
		)
		_ = tx.Commit()
		if qErr == sql.ErrNoRows {
			rec.CalendarPlan = json.RawMessage(`{}`)
			rec.LinePlans = json.RawMessage(`[]`)
			docJSON(w, http.StatusOK, rec)
			return
		}
		if qErr != nil {
			http.Error(w, "Failed to load v69 metadata", http.StatusServiceUnavailable)
			return
		}
		rec.CalendarPlan = json.RawMessage(calRaw)
		rec.LinePlans = json.RawMessage(lpRaw)
		rec.UpdatedAt = upd.UTC().Format(time.RFC3339)
		docJSON(w, http.StatusOK, rec)

	case http.MethodPost:
		var req obV69MetaRecord
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
			return
		}
		req.BulletinID = strings.TrimSpace(req.BulletinID)
		if req.BulletinID == "" {
			http.Error(w, "bulletin_id is required", http.StatusBadRequest)
			return
		}
		tx, err := s.docTransaction(ctx, tenant)
		if err != nil {
			http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
			return
		}
		defer tx.Rollback()
		if err := upsertOBV69MetaTx(ctx, tx, tenant, req.BulletinID, req.ReviewComment, req.CalendarPlan, req.LinePlans); err != nil {
			http.Error(w, "Failed to save v69 metadata", http.StatusServiceUnavailable)
			return
		}
		if err := tx.Commit(); err != nil {
			http.Error(w, "Failed to commit v69 metadata", http.StatusServiceUnavailable)
			return
		}
		docJSON(w, http.StatusOK, map[string]any{"status": "saved", "bulletin_id": req.BulletinID})

	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}
