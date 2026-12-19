package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"log"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/cyberinq/agiparel/services/edge-daemon/internal/intake"
)

// GET  /api/v1/po-staging         -> list IN_REVIEW staging drafts (or ?id=<uuid> for one)
// POST /api/v1/po-staging         -> upsert an IN_REVIEW staging draft + deterministic math report
func (s *EdgeServer) handlePOStagingV72(w http.ResponseWriter, r *http.Request) {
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

	switch r.Method {
	case http.MethodGet:
		idQ := strings.TrimSpace(r.URL.Query().Get("id"))
		statusQ := strings.TrimSpace(r.URL.Query().Get("status"))
		if statusQ == "" {
			statusQ = "IN_REVIEW"
		}
		if idQ != "" {
			var row struct {
				ID               string          `json:"id"`
				SourceDocumentID string          `json:"source_document_id"`
				PONumber         string          `json:"po_number"`
				StyleCode        string          `json:"style_code"`
				BuyerOrg         string          `json:"buyer_org"`
				Status           string          `json:"status"`
				Payload          json.RawMessage `json:"payload"`
				MathReport       json.RawMessage `json:"math_report"`
				UpdatedBy        string          `json:"updated_by"`
				UpdatedAt        time.Time       `json:"updated_at"`
				ApprovedIntakeID sql.NullString  `json:"-"`
			}
			var rawPayload, rawMath []byte
			qErr := tx.QueryRowContext(ctx, `
				SELECT id::text, source_document_id, po_number, style_code, buyer_org, status,
				       payload, math_report, updated_by, updated_at, approved_intake_id
				  FROM public.po_staging_drafts_v72
				 WHERE tenant_id = $1 AND id = $2::uuid
			`, tenant, idQ).Scan(
				&row.ID, &row.SourceDocumentID, &row.PONumber, &row.StyleCode, &row.BuyerOrg,
				&row.Status, &rawPayload, &rawMath, &row.UpdatedBy, &row.UpdatedAt, &row.ApprovedIntakeID,
			)
			if errors.Is(qErr, sql.ErrNoRows) {
				docJSON(w, http.StatusNotFound, map[string]any{"error": "staging draft not found"})
				return
			}
			if qErr != nil {
				docJSON(w, http.StatusInternalServerError, map[string]any{"error": qErr.Error()})
				return
			}
			row.Payload = rawPayload
			row.MathReport = rawMath
			_ = tx.Commit()
			docJSON(w, http.StatusOK, map[string]any{
				"draft":              row,
				"approved_intake_id": row.ApprovedIntakeID.String,
			})
			return
		}

		poFilter := strings.TrimSpace(r.URL.Query().Get("po_number"))
		styleFilter := strings.TrimSpace(r.URL.Query().Get("style_code"))
		rows, qErr := tx.QueryContext(ctx, `
			SELECT id::text, source_document_id, po_number, style_code, buyer_org, status,
			       math_report, updated_by, updated_at
			  FROM public.po_staging_drafts_v72
			 WHERE tenant_id = $1 AND status = $2
			   AND ($3 = '' OR UPPER(po_number) = UPPER($3))
			   AND ($4 = '' OR UPPER(style_code) = UPPER($4))
			 ORDER BY updated_at DESC
			 LIMIT 100
		`, tenant, statusQ, poFilter, styleFilter)
		if qErr != nil {
			docJSON(w, http.StatusInternalServerError, map[string]any{"error": qErr.Error()})
			return
		}
		defer rows.Close()
		list := make([]map[string]any, 0)
		for rows.Next() {
			var id, srcDoc, poNum, styleCode, buyerOrg, st, updBy string
			var rawMath []byte
			var updAt time.Time
			if err := rows.Scan(&id, &srcDoc, &poNum, &styleCode, &buyerOrg, &st, &rawMath, &updBy, &updAt); err != nil {
				continue
			}
			list = append(list, map[string]any{
				"id":                 id,
				"source_document_id": srcDoc,
				"po_number":          poNum,
				"style_code":         styleCode,
				"buyer_org":          buyerOrg,
				"status":             st,
				"math_report":        json.RawMessage(rawMath),
				"updated_by":         updBy,
				"updated_at":         updAt,
			})
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"drafts": list})

	case http.MethodPost:
		var req struct {
			ID               string                  `json:"id,omitempty"`
			SourceDocumentID string                  `json:"source_document_id,omitempty"`
			Status           string                  `json:"status,omitempty"`
			UpdatedBy        string                  `json:"updated_by,omitempty"`
			Payload          intake.POApprovePayload `json:"payload"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			docJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON payload"})
			return
		}
		mathRep := intake.ValidatePOMath(req.Payload)
		payloadBytes, _ := json.Marshal(req.Payload)
		mathBytes, _ := json.Marshal(mathRep)
		targetStatus := strings.ToUpper(strings.TrimSpace(req.Status))
		if targetStatus != "SUBMITTED" {
			targetStatus = "IN_REVIEW"
		}
		if targetStatus == "SUBMITTED" && !mathRep.Valid {
			docJSON(w, http.StatusUnprocessableEntity, map[string]any{
				"error":       "Cannot submit for approval: " + strings.Join(mathRep.Errors, "; "),
				"math_report": mathRep,
			})
			return
		}
		actor := strings.TrimSpace(req.UpdatedBy)
		if actor == "" {
			actor = strings.TrimSpace(r.Header.Get("X-Agiparel-Actor"))
		}
		if actor == "" {
			actor = "dev1"
		}

		var savedID string
		if strings.TrimSpace(req.ID) != "" {
			err = tx.QueryRowContext(ctx, `
				UPDATE public.po_staging_drafts_v72
				   SET source_document_id = $3,
				       po_number = $4,
				       style_code = $5,
				       buyer_org = $6,
				       payload = $7::jsonb,
				       math_report = $8::jsonb,
				       updated_by = $9,
				       updated_at = now()
				 WHERE tenant_id = $1 AND id = $2::uuid AND status = 'IN_REVIEW'
				 RETURNING id::text
			`, tenant, req.ID, req.SourceDocumentID, req.Payload.PONumber, req.Payload.StyleCode,
				req.Payload.Header.BuyerOrg, string(payloadBytes), string(mathBytes), actor).Scan(&savedID)
		} else {
			err = tx.QueryRowContext(ctx, `
				INSERT INTO public.po_staging_drafts_v72 (
					tenant_id, source_document_id, po_number, style_code, buyer_org,
					status, payload, math_report, updated_by, updated_at
				) VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8::jsonb, $9, now())
				RETURNING id::text
			`, tenant, req.SourceDocumentID, req.Payload.PONumber, req.Payload.StyleCode,
				req.Payload.Header.BuyerOrg, targetStatus, string(payloadBytes), string(mathBytes), actor).Scan(&savedID)
		}
		if err != nil {
			docJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		if err := tx.Commit(); err != nil {
			docJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		docJSON(w, http.StatusOK, map[string]any{
			"id":          savedID,
			"status":      targetStatus,
			"updated_by":  actor,
			"math_report": mathRep,
		})

	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// POST /api/v1/po-staging/approve -> atomically publish verified PO to canonical tables + registries
func (s *EdgeServer) handlePOStagingApproveV72(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	tenant, err := intakeTenant()
	if err != nil || s.db == nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	var payload intake.POApprovePayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		docJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON payload"})
		return
	}
	mathRep := intake.ValidatePOMath(payload)
	if strings.TrimSpace(payload.StagingDraftID) == "" {
		docJSON(w, http.StatusPreconditionRequired, map[string]any{
			"error": "Two-step gate: Click '1. Submit for Approval' first before approving and publishing.",
		})
		return
	}
	if !mathRep.Valid {
		docJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"error":       "PO math validation failed",
			"math_report": mathRep,
		})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	tx, err := s.docTransaction(ctx, tenant)
	if err != nil {
		http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()

	if strings.TrimSpace(payload.ApprovedBy) == "" {
		payload.ApprovedBy = strings.TrimSpace(r.Header.Get("X-Agiparel-Actor"))
		if payload.ApprovedBy == "" {
			payload.ApprovedBy = "dev1"
		}
	}
	if strings.TrimSpace(payload.IntakeID) == "" {
		_ = tx.QueryRowContext(ctx, `
			SELECT id FROM public.order_intakes_v5
			 WHERE tenant_id = $1 AND po_number = $2 AND style_code = $3 AND is_current = true
			 LIMIT 1
		`, tenant, strings.TrimSpace(payload.PONumber), strings.TrimSpace(payload.StyleCode)).Scan(&payload.IntakeID)
	}
	if strings.TrimSpace(payload.IntakeID) == "" {
		h := sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%s|%d", tenant, payload.PONumber, payload.StyleCode, time.Now().UnixNano())))
		shaHex := hex.EncodeToString(h[:])
		payload.IntakeID = "po72_" + shaHex[:24]
		qty := mathRep.SKUQtySum
		if qty <= 0 {
			qty = 1
		}
		if _, insErr := tx.ExecContext(ctx, `
			INSERT INTO public.order_intakes_v5 (
				id, tenant_id, po_number, style_code, ordered_qty, source_sha256,
				po_filename, bom_filename, po_original, bom_original, status, is_current
			) VALUES ($1,$2,$3,$4,$5,$6,'module02_po.json','module02_techpack.json','{}'::bytea,'{}'::bytea,'IN_REVIEW',true)
		`, payload.IntakeID, tenant, strings.TrimSpace(payload.PONumber), strings.TrimSpace(payload.StyleCode), qty, shaHex); insErr != nil {
			docJSON(w, http.StatusInternalServerError, map[string]any{"error": "auto-anchor intake failed: " + insErr.Error()})
			return
		}
	}
	digest, err := intake.ApproveAndPublishPOTx(ctx, tx, tenant, payload)
	if err != nil {
		log.Printf("[po-approve-v72] tenant=%s po=%s err=%v", tenant, payload.PONumber, err)
		msg := "Could not publish this order. Please check the order quantities and dates and try again."
		if strings.Contains(err.Error(), "math validation failed") {
			msg = strings.TrimPrefix(err.Error(), "PO math validation failed: ")
		} else if strings.Contains(err.Error(), "23514") || strings.Contains(err.Error(), "qty_per_garment_check") {
			msg = "One or more BOM lines in Step 2 have a Qty/pc of 0. Enter a positive Qty/pc for each material before publishing."
		} else if strings.Contains(err.Error(), "23505") || strings.Contains(err.Error(), "duplicate key") {
			msg = "Duplicate color/size row detected in the order matrix. Please check Step 3 (Matrix & Packing) for duplicate lines."
		} else if strings.Contains(err.Error(), "permission denied") || strings.Contains(err.Error(), "42501") {
			msg = "Order publish failed due to a database permission error. Please contact your administrator."
		}
		docJSON(w, http.StatusBadRequest, map[string]any{"error": msg})
		return
	}
	if err := tx.Commit(); err != nil {
		docJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	docJSON(w, http.StatusOK, map[string]any{
		"status":          "APPROVED",
		"intake_id":       payload.IntakeID,
		"approval_digest": digest,
		"math_report":     mathRep,
	})
}

// GET/POST /api/v1/po-field-registry -> list or register canonical/custom fields for all future POs
func (s *EdgeServer) handlePOFieldRegistryV72(w http.ResponseWriter, r *http.Request) {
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

	switch r.Method {
	case http.MethodGet:
		rows, qErr := tx.QueryContext(ctx, `
			SELECT field_key, display_name, domain, data_type, is_core, created_by, created_at
			  FROM public.po_field_registry_v72
			 WHERE tenant_id = $1
			 ORDER BY is_core DESC, domain ASC, field_key ASC
		`, tenant)
		if qErr != nil {
			docJSON(w, http.StatusInternalServerError, map[string]any{"error": qErr.Error()})
			return
		}
		defer rows.Close()
		fields := make([]map[string]any, 0)
		for rows.Next() {
			var fk, dn, dom, dt, cb string
			var core bool
			var ca time.Time
			if err := rows.Scan(&fk, &dn, &dom, &dt, &core, &cb, &ca); err != nil {
				continue
			}
			fields = append(fields, map[string]any{
				"field_key":    fk,
				"display_name": dn,
				"domain":       dom,
				"data_type":    dt,
				"is_core":      core,
				"created_by":   cb,
				"created_at":   ca,
			})
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"fields": fields})

	case http.MethodPost:
		var req struct {
			FieldKey    string `json:"field_key"`
			DisplayName string `json:"display_name"`
			Domain      string `json:"domain"`
			DataType    string `json:"data_type"`
			CreatedBy   string `json:"created_by"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			docJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON"})
			return
		}
		req.FieldKey = strings.TrimSpace(req.FieldKey)
		req.DisplayName = strings.TrimSpace(req.DisplayName)
		if req.FieldKey == "" || req.DisplayName == "" {
			docJSON(w, http.StatusBadRequest, map[string]any{"error": "field_key and display_name are required"})
			return
		}
		if strings.TrimSpace(req.Domain) == "" {
			req.Domain = "HEADER"
		}
		if strings.TrimSpace(req.DataType) == "" {
			req.DataType = "TEXT"
		}
		if strings.TrimSpace(req.CreatedBy) == "" {
			req.CreatedBy = "user"
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO public.po_field_registry_v72 (tenant_id, field_key, display_name, domain, data_type, is_core, created_by)
			VALUES ($1, $2, $3, $4, $5, false, $6)
			ON CONFLICT (tenant_id, field_key) DO UPDATE SET
				display_name = EXCLUDED.display_name,
				domain = EXCLUDED.domain,
				data_type = EXCLUDED.data_type
		`, tenant, req.FieldKey, req.DisplayName, req.Domain, req.DataType, req.CreatedBy)
		if err != nil {
			docJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"status": "saved", "field_key": req.FieldKey})

	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// GET/POST /api/v1/term-aliases -> list or upsert colloquial-to-canonical terminology mappings
func (s *EdgeServer) handleTermAliasesV72(w http.ResponseWriter, r *http.Request) {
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

	switch r.Method {
	case http.MethodGet:
		scopeQ := strings.TrimSpace(r.URL.Query().Get("scope_org"))
		var rows *sql.Rows
		var qErr error
		if scopeQ != "" {
			rows, qErr = tx.QueryContext(ctx, `
				SELECT id, scope_org, canonical_field, colloquial_label, usage_count, verified_by, updated_at
				  FROM public.term_aliases_v72
				 WHERE tenant_id = $1 AND (scope_org = $2 OR scope_org = '*')
				 ORDER BY usage_count DESC, canonical_field ASC
			`, tenant, scopeQ)
		} else {
			rows, qErr = tx.QueryContext(ctx, `
				SELECT id, scope_org, canonical_field, colloquial_label, usage_count, verified_by, updated_at
				  FROM public.term_aliases_v72
				 WHERE tenant_id = $1
				 ORDER BY usage_count DESC, canonical_field ASC
				 LIMIT 500
			`, tenant)
		}
		if qErr != nil {
			docJSON(w, http.StatusInternalServerError, map[string]any{"error": qErr.Error()})
			return
		}
		defer rows.Close()
		aliases := make([]map[string]any, 0)
		for rows.Next() {
			var id int64
			var scope, canon, col, ver string
			var cnt int
			var upd time.Time
			if err := rows.Scan(&id, &scope, &canon, &col, &cnt, &ver, &upd); err != nil {
				continue
			}
			aliases = append(aliases, map[string]any{
				"id":               id,
				"scope_org":        scope,
				"canonical_field":  canon,
				"colloquial_label": col,
				"usage_count":      cnt,
				"verified_by":      ver,
				"updated_at":       upd,
			})
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"aliases": aliases})

	case http.MethodPost:
		var req struct {
			ScopeOrg        string `json:"scope_org"`
			CanonicalField  string `json:"canonical_field"`
			ColloquialLabel string `json:"colloquial_label"`
			VerifiedBy      string `json:"verified_by"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			docJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON"})
			return
		}
		req.CanonicalField = strings.TrimSpace(req.CanonicalField)
		req.ColloquialLabel = strings.TrimSpace(req.ColloquialLabel)
		if req.CanonicalField == "" || req.ColloquialLabel == "" {
			docJSON(w, http.StatusBadRequest, map[string]any{"error": "canonical_field and colloquial_label are required"})
			return
		}
		if strings.TrimSpace(req.ScopeOrg) == "" {
			req.ScopeOrg = "*"
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO public.term_aliases_v72 (tenant_id, scope_org, canonical_field, colloquial_label, usage_count, verified_by, updated_at)
			VALUES ($1, $2, $3, $4, 1, $5, now())
			ON CONFLICT (tenant_id, scope_org, canonical_field, colloquial_label) DO UPDATE SET
				usage_count = public.term_aliases_v72.usage_count + 1,
				verified_by = EXCLUDED.verified_by,
				updated_at = now()
		`, tenant, req.ScopeOrg, req.CanonicalField, req.ColloquialLabel, strings.TrimSpace(req.VerifiedBy))
		if err != nil {
			docJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"status": "saved"})

	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// GET /api/v1/po-staging/approved -> list current APPROVED POs (or ?intake_id=... for full canonical payload)
func (s *EdgeServer) handlePOApprovedListV72(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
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

	intakeID := strings.TrimSpace(r.URL.Query().Get("intake_id"))
	if intakeID != "" {
		var p intake.POApprovePayload
		p.IntakeID = intakeID
		if qErr := tx.QueryRowContext(ctx, `
			SELECT po_number, style_code, ordered_qty, COALESCE(approved_by,'')
			  FROM public.order_intakes_v5
			 WHERE tenant_id = $1 AND id = $2
		`, tenant, intakeID).Scan(&p.PONumber, &p.StyleCode, &p.OrderedQty, &p.ApprovedBy); qErr != nil {
			docJSON(w, http.StatusNotFound, map[string]any{"error": "intake not found"})
			return
		}
		var extRaw, lblRaw []byte
		var poDate, exF, delD, cancD sql.NullString
		_ = tx.QueryRowContext(ctx, `
			SELECT buyer_org, to_char(po_date,'YYYY-MM-DD'), to_char(ex_factory_date,'YYYY-MM-DD'),
			       to_char(delivery_date,'YYYY-MM-DD'), to_char(cancel_date,'YYYY-MM-DD'),
			       incoterms, currency, hts_code, unit_cost, msrp,
			       shortage_tol_pct, overage_tol_pct, late_penalty_pct_per_day,
			       fabric_content, ext_attributes, source_labels
			  FROM public.po_commercial_headers_v72
			 WHERE tenant_id = $1 AND intake_id = $2
		`, tenant, intakeID).Scan(
			&p.Header.BuyerOrg, &poDate, &exF, &delD, &cancD,
			&p.Header.Incoterms, &p.Header.Currency, &p.Header.HTSCode, &p.Header.UnitCost, &p.Header.MSRP,
			&p.Header.ShortageTolPct, &p.Header.OverageTolPct, &p.Header.LatePenaltyPctPerDay,
			&p.Header.FabricContent, &extRaw, &lblRaw,
		)
		p.Header.PODate = poDate.String
		p.Header.ExFactoryDate = exF.String
		p.Header.DeliveryDate = delD.String
		p.Header.CancelDate = cancD.String
		_ = json.Unmarshal(extRaw, &p.Header.ExtAttributes)
		_ = json.Unmarshal(lblRaw, &p.Header.SourceLabels)

		rows, qErr := tx.QueryContext(ctx, `
			SELECT line_no, color_code, size_code, COALESCE(dim_code,''), COALESCE(prepack_code,''),
			       COALESCE(upc,''), COALESCE(prepack_upc,''), pcs_per_carton, cases_qty, ordered_qty, unit_price
			  FROM public.order_intake_skus_v5
			 WHERE tenant_id = $1 AND intake_id = $2
			 ORDER BY line_no ASC
		`, tenant, intakeID)
		if qErr == nil {
			defer rows.Close()
			for rows.Next() {
				var sku intake.POSupersetSKU
				if rows.Scan(&sku.LineNo, &sku.ColorCode, &sku.SizeCode, &sku.DimCode, &sku.PrepackCode,
					&sku.UPC, &sku.PrepackUPC, &sku.PcsPerCarton, &sku.CasesQty, &sku.OrderedQty, &sku.UnitPrice) == nil {
					p.SKUs = append(p.SKUs, sku)
				}
			}
		}
		_ = tx.Commit()
		docJSON(w, http.StatusOK, map[string]any{"payload": p})
		return
	}

	rows, qErr := tx.QueryContext(ctx, `
		SELECT id, po_number, style_code, ordered_qty, status, version_no, captured_at
		  FROM public.order_intakes_v5
		 WHERE tenant_id = $1 AND is_current = true
		 ORDER BY captured_at DESC
		 LIMIT 100
	`, tenant)
	if qErr != nil {
		docJSON(w, http.StatusInternalServerError, map[string]any{"error": qErr.Error()})
		return
	}
	defer rows.Close()
	list := make([]map[string]any, 0)
	for rows.Next() {
		var id, po, st, status string
		var qty int64
		var ver int
		var capAt time.Time
		if rows.Scan(&id, &po, &st, &qty, &status, &ver, &capAt) == nil {
			list = append(list, map[string]any{
				"intake_id":   id,
				"po_number":   po,
				"style_code":  st,
				"ordered_qty": qty,
				"status":      status,
				"version_no":  ver,
				"captured_at": capAt,
			})
		}
	}
	_ = tx.Commit()
	docJSON(w, http.StatusOK, map[string]any{"intakes": list})
}
