// Author: Sunil Jain, CyberinQ LLC
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

type billingPointAccountV73 struct {
	FactoryID           string    `json:"factory_id"`
	BalancePoints       int64     `json:"balance_points"`
	LowAlertThreshold   int64     `json:"low_alert_threshold"`
	GracePoints         int64     `json:"grace_points"`
	AutoRechargeEnabled bool      `json:"auto_recharge_enabled"`
	RechargePackPoints  int64     `json:"recharge_pack_points"`
	PerGarmentPoints    int       `json:"per_garment_points"`
	PerRFIDScanPoints   int       `json:"per_rfid_scan_points"`
	Status              string    `json:"status"`
	AdmissionAllowed    bool      `json:"admission_allowed"`
	UpdatedAt           time.Time `json:"updated_at"`
}

func resolveBillingFactoryIDV73(r *http.Request, bodyFactory string) string {
	f := strings.TrimSpace(strings.ToUpper(bodyFactory))
	if f == "" {
		f = strings.TrimSpace(strings.ToUpper(r.URL.Query().Get("factory_id")))
	}
	if f == "" {
		f = "FAC-01"
	}
	return f
}

func classifyPointsAccountStatusV73(balance, lowThreshold, grace int64) (status string, admissionAllowed bool) {
	switch {
	case grace > 0 && balance <= -grace:
		return "SUSPENDED", false
	case grace == 0 && balance <= 0:
		return "SUSPENDED", false
	case balance <= 0:
		return "GRACE_ACTIVE", true
	case balance <= lowThreshold:
		return "LOW_BALANCE", true
	default:
		return "ACTIVE", true
	}
}

func ensureAndLockPointAccountV73(ctx context.Context, tx *sql.Tx, tenant, factoryID string, forUpdate bool) (billingPointAccountV73, error) {
	var acc billingPointAccountV73
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO public.billing_point_accounts_v73 (tenant_id, factory_id)
		VALUES ($1, $2)
		ON CONFLICT (tenant_id, factory_id) DO NOTHING`, tenant, factoryID); err != nil {
		return acc, err
	}
	q := `
		SELECT factory_id, balance_points, low_alert_threshold, grace_points,
		       auto_recharge_enabled, recharge_pack_points, per_garment_points,
		       per_rfid_scan_points, status, updated_at
		FROM public.billing_point_accounts_v73
		WHERE tenant_id = $1 AND factory_id = $2`
	if forUpdate {
		q += ` FOR UPDATE`
	}
	err := tx.QueryRowContext(ctx, q, tenant, factoryID).Scan(
		&acc.FactoryID, &acc.BalancePoints, &acc.LowAlertThreshold, &acc.GracePoints,
		&acc.AutoRechargeEnabled, &acc.RechargePackPoints, &acc.PerGarmentPoints,
		&acc.PerRFIDScanPoints, &acc.Status, &acc.UpdatedAt,
	)
	if err != nil {
		return acc, err
	}
	_, acc.AdmissionAllowed = classifyPointsAccountStatusV73(acc.BalancePoints, acc.LowAlertThreshold, acc.GracePoints)
	return acc, nil
}

func (s *EdgeServer) handleBillingPointsV73(w http.ResponseWriter, r *http.Request) {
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
	factoryID := resolveBillingFactoryIDV73(r, "")
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	acc, err := ensureAndLockPointAccountV73(ctx, tx, tenant, factoryID, false)
	if err != nil {
		http.Error(w, "Failed to load billing account", http.StatusInternalServerError)
		return
	}

	entries := []map[string]any{}
	if rows, qErr := tx.QueryContext(ctx, `
		SELECT id::text, idempotency_key, event_type, delta_points, balance_after, ref_type, ref_id, actor_id, created_at
		FROM public.billing_point_ledger_v73
		WHERE tenant_id = $1 AND factory_id = $2
		ORDER BY created_at DESC LIMIT 25`, tenant, factoryID); qErr == nil {
		defer rows.Close()
		for rows.Next() {
			var id, ikey, etype, rtype, rid, actor string
			var delta, after int64
			var ts time.Time
			if rows.Scan(&id, &ikey, &etype, &delta, &after, &rtype, &rid, &actor, &ts) == nil {
				entries = append(entries, map[string]any{
					"id": id, "idempotency_key": ikey, "event_type": etype,
					"delta_points": delta, "balance_after": after,
					"ref_type": rtype, "ref_id": rid, "actor_id": actor, "created_at": ts,
				})
			}
		}
	}

	alerts := []map[string]any{}
	if rows, qErr := tx.QueryContext(ctx, `
		SELECT id::text, alert_type, balance_points, threshold, created_at
		FROM public.billing_point_alerts_v73
		WHERE tenant_id = $1 AND factory_id = $2 AND acknowledged_at IS NULL
		ORDER BY created_at DESC LIMIT 10`, tenant, factoryID); qErr == nil {
		defer rows.Close()
		for rows.Next() {
			var id, atype string
			var bal, thr int64
			var ts time.Time
			if rows.Scan(&id, &atype, &bal, &thr, &ts) == nil {
				alerts = append(alerts, map[string]any{
					"id": id, "alert_type": atype, "balance_points": bal, "threshold": thr, "created_at": ts,
				})
			}
		}
	}

	_ = tx.Commit()
	docJSON(w, http.StatusOK, map[string]any{
		"account": acc,
		"ledger":  entries,
		"alerts":  alerts,
	})
}

func (s *EdgeServer) handleBillingPointsAdmissionV73(w http.ResponseWriter, r *http.Request) {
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
	factoryID := resolveBillingFactoryIDV73(r, "")
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	acc, err := ensureAndLockPointAccountV73(ctx, tx, tenant, factoryID, false)
	if err != nil {
		http.Error(w, "Failed to evaluate admission", http.StatusInternalServerError)
		return
	}
	_ = tx.Commit()
	docJSON(w, http.StatusOK, map[string]any{
		"factory_id":     acc.FactoryID,
		"allowed":        acc.AdmissionAllowed,
		"status":         acc.Status,
		"balance_points": acc.BalancePoints,
		"grace_points":   acc.GracePoints,
	})
}

func (s *EdgeServer) handleBillingPointsConsumeV73(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		FactoryID      string `json:"factory_id"`
		EventType      string `json:"event_type"`
		IdempotencyKey string `json:"idempotency_key"`
		Units          int64  `json:"units"`
		RefType        string `json:"ref_type"`
		RefID          string `json:"ref_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	req.IdempotencyKey = strings.TrimSpace(req.IdempotencyKey)
	req.EventType = strings.ToUpper(strings.TrimSpace(req.EventType))
	if req.IdempotencyKey == "" || req.Units <= 0 {
		http.Error(w, "idempotency_key and positive units are required", http.StatusBadRequest)
		return
	}
	if req.EventType != "CONSUME_PACKAGED_GARMENT" && req.EventType != "CONSUME_RFID_SCAN" {
		http.Error(w, "event_type must be CONSUME_PACKAGED_GARMENT or CONSUME_RFID_SCAN", http.StatusBadRequest)
		return
	}
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	factoryID := resolveBillingFactoryIDV73(r, req.FactoryID)
	actor, _, _ := r.BasicAuth()
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	acc, err := ensureAndLockPointAccountV73(ctx, tx, tenant, factoryID, true)
	if err != nil {
		http.Error(w, "Failed to lock billing account", http.StatusInternalServerError)
		return
	}

	// Idempotency check: never double-charge retries or repeat RFID taps.
	var prevAfter int64
	if err := tx.QueryRowContext(ctx, `
		SELECT balance_after FROM public.billing_point_ledger_v73
		WHERE tenant_id = $1 AND idempotency_key = $2`, tenant, req.IdempotencyKey).Scan(&prevAfter); err == nil {
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{
			"duplicate":      true,
			"deducted":       0,
			"balance_after":  prevAfter,
			"status":         acc.Status,
			"admission_open": acc.AdmissionAllowed,
		})
		return
	}

	rate := int64(acc.PerGarmentPoints)
	if req.EventType == "CONSUME_RFID_SCAN" {
		rate = int64(acc.PerRFIDScanPoints)
	}
	cost := rate * req.Units
	newBal := acc.BalancePoints - cost
	if cost > 0 && newBal < -acc.GracePoints {
		http.Error(w, "ERR_POINTS_EXHAUSTED: recharge prepaid points to continue", http.StatusPaymentRequired)
		return
	}
	newStatus, admissionOpen := classifyPointsAccountStatusV73(newBal, acc.LowAlertThreshold, acc.GracePoints)

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO public.billing_point_ledger_v73
			(tenant_id, factory_id, idempotency_key, event_type, delta_points, balance_after, ref_type, ref_id, actor_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		tenant, factoryID, req.IdempotencyKey, req.EventType, -cost, newBal, req.RefType, req.RefID, actor); err != nil {
		http.Error(w, "Failed to write ledger entry", http.StatusInternalServerError)
		return
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE public.billing_point_accounts_v73
		SET balance_points = $3, status = $4, updated_at = clock_timestamp()
		WHERE tenant_id = $1 AND factory_id = $2`, tenant, factoryID, newBal, newStatus); err != nil {
		http.Error(w, "Failed to update account balance", http.StatusInternalServerError)
		return
	}
	alertFired := ""
	if newStatus != acc.Status && (newStatus == "LOW_BALANCE" || newStatus == "GRACE_ACTIVE" || newStatus == "SUSPENDED") {
		alertType := newStatus
		if newStatus == "SUSPENDED" {
			alertType = "EXHAUSTED"
		}
		_, _ = tx.ExecContext(ctx, `
			INSERT INTO public.billing_point_alerts_v73 (tenant_id, factory_id, alert_type, balance_points, threshold)
			VALUES ($1, $2, $3, $4, $5)`, tenant, factoryID, alertType, newBal, acc.LowAlertThreshold)
		alertFired = alertType
	}
	if err := tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusInternalServerError)
		return
	}
	docJSON(w, http.StatusOK, map[string]any{
		"duplicate":      false,
		"deducted":       cost,
		"balance_after":  newBal,
		"status":         newStatus,
		"admission_open": admissionOpen,
		"alert_fired":    alertFired,
	})
}

func (s *EdgeServer) handleBillingPointsTopupV73(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !isCEOOrApprover(r) {
		http.Error(w, "ERR_FORBIDDEN: only approver/admin accounts can top up prepaid points", http.StatusForbidden)
		return
	}
	var req struct {
		FactoryID      string `json:"factory_id"`
		Points         int64  `json:"points"`
		IdempotencyKey string `json:"idempotency_key"`
		RefID          string `json:"ref_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	req.IdempotencyKey = strings.TrimSpace(req.IdempotencyKey)
	if req.IdempotencyKey == "" || req.Points <= 0 {
		http.Error(w, "idempotency_key and positive points are required", http.StatusBadRequest)
		return
	}
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	factoryID := resolveBillingFactoryIDV73(r, req.FactoryID)
	actor, _, _ := r.BasicAuth()
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	acc, err := ensureAndLockPointAccountV73(ctx, tx, tenant, factoryID, true)
	if err != nil {
		http.Error(w, "Failed to lock billing account", http.StatusInternalServerError)
		return
	}
	var prevAfter int64
	if err := tx.QueryRowContext(ctx, `
		SELECT balance_after FROM public.billing_point_ledger_v73
		WHERE tenant_id = $1 AND idempotency_key = $2`, tenant, req.IdempotencyKey).Scan(&prevAfter); err == nil {
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{
			"duplicate":     true,
			"balance_after": prevAfter,
			"status":        acc.Status,
		})
		return
	}
	newBal := acc.BalancePoints + req.Points
	newStatus, admissionOpen := classifyPointsAccountStatusV73(newBal, acc.LowAlertThreshold, acc.GracePoints)
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO public.billing_point_ledger_v73
			(tenant_id, factory_id, idempotency_key, event_type, delta_points, balance_after, ref_type, ref_id, actor_id)
		VALUES ($1, $2, $3, 'TOPUP_ADMIN', $4, $5, 'ADMIN_TOPUP', $6, $7)`,
		tenant, factoryID, req.IdempotencyKey, req.Points, newBal, req.RefID, actor); err != nil {
		http.Error(w, "Failed to record top-up", http.StatusInternalServerError)
		return
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE public.billing_point_accounts_v73
		SET balance_points = $3, status = $4, updated_at = clock_timestamp()
		WHERE tenant_id = $1 AND factory_id = $2`, tenant, factoryID, newBal, newStatus); err != nil {
		http.Error(w, "Failed to update balance", http.StatusInternalServerError)
		return
	}
	if newStatus == "ACTIVE" && acc.Status != "ACTIVE" {
		_, _ = tx.ExecContext(ctx, `
			INSERT INTO public.billing_point_alerts_v73 (tenant_id, factory_id, alert_type, balance_points, threshold)
			VALUES ($1, $2, 'RECHARGED', $3, $4)`, tenant, factoryID, newBal, acc.LowAlertThreshold)
	}
	if err := tx.Commit(); err != nil {
		http.Error(w, "Commit failed", http.StatusInternalServerError)
		return
	}
	docJSON(w, http.StatusOK, map[string]any{
		"duplicate":      false,
		"added":          req.Points,
		"balance_after":  newBal,
		"status":         newStatus,
		"admission_open": admissionOpen,
	})
}
