package intake

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

// POCommercialHeader represents the buyer-agnostic canonical PO header.
type POCommercialHeader struct {
	BuyerOrg             string            `json:"buyer_org"`
	PODate               string            `json:"po_date,omitempty"`
	ExFactoryDate        string            `json:"ex_factory_date,omitempty"`
	ExPortDate           string            `json:"ex_port_date,omitempty"`
	ETAPortDate          string            `json:"eta_port_date,omitempty"`
	DeliveryDate         string            `json:"delivery_date,omitempty"`
	InWhseDate           string            `json:"in_whse_date,omitempty"`
	MABDDate             string            `json:"mabd_date,omitempty"`
	CancelDate           string            `json:"cancel_date,omitempty"`
	ValidFromDate        string            `json:"valid_from_date,omitempty"`
	Incoterms            string            `json:"incoterms,omitempty"`
	PaymentTerms         string            `json:"payment_terms,omitempty"`
	Currency             string            `json:"currency,omitempty"`
	ShipMode             string            `json:"ship_mode,omitempty"`
	PortOfExit           string            `json:"port_of_exit,omitempty"`
	PortOfEntry          string            `json:"port_of_entry,omitempty"`
	CountryOfOrigin      string            `json:"country_of_origin,omitempty"`
	HTSCode              string            `json:"hts_code,omitempty"`
	Season               string            `json:"season,omitempty"`
	ItemDescription      string            `json:"item_description,omitempty"`
	FabricRef            string            `json:"fabric_ref,omitempty"`
	FabricContent        string            `json:"fabric_content,omitempty"`
	FabricConstruction   string            `json:"fabric_construction,omitempty"`
	FabricGSM            float64           `json:"fabric_gsm,omitempty"`
	WashFinish           string            `json:"wash_finish,omitempty"`
	UnitCost             float64           `json:"unit_cost,omitempty"`
	MSRP                 float64           `json:"msrp,omitempty"`
	TotalOrderValue      float64           `json:"total_order_value,omitempty"`
	TotalCases           float64           `json:"total_cases,omitempty"`
	ShortageTolPct       float64           `json:"shortage_tol_pct,omitempty"`
	OverageTolPct        float64           `json:"overage_tol_pct,omitempty"`
	LatePenaltyPctPerDay float64           `json:"late_penalty_pct_per_day,omitempty"`
	ExtAttributes        map[string]any    `json:"ext_attributes,omitempty"`
	SourceLabels         map[string]string `json:"source_labels,omitempty"`
}

// POParty represents any supply-chain party (BUYER, VENDOR, FACTORY, AGENT, INVOICING_PARTY, FORWARDER, SHIP_TO).
type POParty struct {
	RoleType    string `json:"role_type"`
	PartyCode   string `json:"party_code,omitempty"`
	AltCode     string `json:"alt_code,omitempty"`
	Name        string `json:"name"`
	Address     string `json:"address,omitempty"`
	ContactName string `json:"contact_name,omitempty"`
	Phone       string `json:"phone,omitempty"`
	Email       string `json:"email,omitempty"`
	SourceLabel string `json:"source_label,omitempty"`
}

// POSupersetSKU represents an N-dimensional SKU + packing + pricing row.
type POSupersetSKU struct {
	LineNo          int     `json:"line_no"`
	ColorCode       string  `json:"color_code"`
	SizeCode        string  `json:"size_code"`
	DimCode         string  `json:"dim_code,omitempty"`
	PrepackCode     string  `json:"prepack_code,omitempty"`
	UPC             string  `json:"upc,omitempty"`
	PrepackUPC      string  `json:"prepack_upc,omitempty"`
	RatioPerPrepack int     `json:"ratio_per_prepack,omitempty"`
	PcsPerInner     int     `json:"pcs_per_inner,omitempty"`
	PcsPerCarton    int     `json:"pcs_per_carton,omitempty"`
	CasesQty        float64 `json:"cases_qty,omitempty"`
	OrderedQty      int64   `json:"ordered_qty"`
	UnitPrice       float64 `json:"unit_price,omitempty"`
	MSRP            float64 `json:"msrp,omitempty"`
	ShipDate        string  `json:"ship_date,omitempty"`
	ShipVia         string  `json:"ship_via,omitempty"`
}

// POSupersetBOM represents a complete BOM line including cost and allowance.
type POSupersetBOM struct {
	LineNo         int     `json:"line_no"`
	MaterialSKU    string  `json:"material_sku"`
	Category       string  `json:"category"` // FABRIC | TRIM
	QtyPerGarment  float64 `json:"qty_per_garment"`
	UOM            string  `json:"uom"`
	Description    string  `json:"description,omitempty"`
	SupplierName   string  `json:"supplier_name,omitempty"`
	AllowanceValue float64 `json:"allowance_value,omitempty"`
	AllowanceMode  string  `json:"allowance_mode,omitempty"`
	ColorCode      string  `json:"color_code,omitempty"`
	UnitCost       float64 `json:"unit_cost,omitempty"`
	Currency       string  `json:"currency,omitempty"`
	LeadTimeDays   int     `json:"lead_time_days,omitempty"`
}

// PORequirement represents a sample, testing, carton-mark, RFID, or penalty gate.
type PORequirement struct {
	GateType     string         `json:"gate_type"`
	Title        string         `json:"title"`
	DueDate      string         `json:"due_date,omitempty"`
	RuleJSON     map[string]any `json:"rule_json,omitempty"`
	VerbatimText string         `json:"verbatim_text,omitempty"`
	SourceLabel  string         `json:"source_label,omitempty"`
}

// CustomFieldDef registers a user-added field for all future POs.
type CustomFieldDef struct {
	FieldKey    string `json:"field_key"`
	DisplayName string `json:"display_name"`
	Domain      string `json:"domain"`
	DataType    string `json:"data_type"`
}

// POApprovePayload is the verified HITL payload promoted to production on Approve & Publish.
type POApprovePayload struct {
	IntakeID       string             `json:"intake_id"`
	PONumber       string             `json:"po_number"`
	StyleCode      string             `json:"style_code"`
	OrderedQty     int64              `json:"ordered_qty"`
	Header         POCommercialHeader `json:"header"`
	Parties        []POParty          `json:"parties"`
	SKUs           []POSupersetSKU    `json:"skus"`
	BOM            []POSupersetBOM    `json:"bom"`
	Requirements   []PORequirement    `json:"requirements"`
	NewFields      []CustomFieldDef   `json:"new_fields,omitempty"`
	ApprovedBy     string             `json:"approved_by"`
	StagingDraftID string             `json:"staging_draft_id,omitempty"`
}

// POMathValidationReport captures deterministic pre-approval checks.
type POMathValidationReport struct {
	Valid     bool     `json:"valid"`
	SKUQtySum int64    `json:"sku_qty_sum"`
	HeaderQty int64    `json:"header_qty"`
	Errors    []string `json:"errors,omitempty"`
	Warnings  []string `json:"warnings,omitempty"`
}

// ValidatePOMath deterministically checks quantity, carton, and date invariants.
func ValidatePOMath(p POApprovePayload) POMathValidationReport {
	rep := POMathValidationReport{Valid: true, HeaderQty: p.OrderedQty}
	if strings.TrimSpace(p.PONumber) == "" {
		rep.Errors = append(rep.Errors, "po_number is required")
	}
	if strings.TrimSpace(p.StyleCode) == "" {
		rep.Errors = append(rep.Errors, "style_code is required")
	}
	if len(p.SKUs) == 0 {
		rep.Errors = append(rep.Errors, "at least one SKU line is required")
	}
	var sumQty int64
	for i, s := range p.SKUs {
		if s.OrderedQty <= 0 {
			rep.Errors = append(rep.Errors, fmt.Sprintf("SKU line %d has non-positive ordered_qty (%d)", i+1, s.OrderedQty))
		}
		sumQty += s.OrderedQty
		if s.PcsPerCarton > 0 && s.CasesQty > 0 {
			expected := float64(s.PcsPerCarton) * s.CasesQty
			if math.Abs(expected-float64(s.OrderedQty)) > 0.5 {
				rep.Warnings = append(rep.Warnings, fmt.Sprintf("SKU %s/%s: cases(%.2f)*pcs_per_carton(%d)=%.0f != qty(%d)", s.ColorCode, s.SizeCode, s.CasesQty, s.PcsPerCarton, expected, s.OrderedQty))
			}
		}
	}
	rep.SKUQtySum = sumQty
	if p.OrderedQty > 0 && sumQty != p.OrderedQty {
		rep.Errors = append(rep.Errors, fmt.Sprintf("SKU sum (%d) does not match PO ordered_qty (%d)", sumQty, p.OrderedQty))
	}
	if exF, ok1 := parseOptDate(p.Header.ExFactoryDate); ok1 {
		if del, ok2 := parseOptDate(p.Header.DeliveryDate); ok2 && exF.After(del) {
			rep.Errors = append(rep.Errors, fmt.Sprintf("ex_factory_date (%s) is after delivery_date (%s)", p.Header.ExFactoryDate, p.Header.DeliveryDate))
		}
		if canc, ok3 := parseOptDate(p.Header.CancelDate); ok3 && exF.After(canc) {
			rep.Errors = append(rep.Errors, fmt.Sprintf("ex_factory_date (%s) is after cancel_date (%s)", p.Header.ExFactoryDate, p.Header.CancelDate))
		}
	}
	if len(rep.Errors) > 0 {
		rep.Valid = false
	}
	return rep
}

func parseOptDate(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{"2006-01-02", "01/02/2006", "1/2/2006", "02-Jan-2006"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func nullableDate(s string) any {
	if t, ok := parseOptDate(s); ok {
		return t.Format("2006-01-02")
	}
	return nil
}

// ApproveAndPublishPOTx atomically commits a human-verified PO into all canonical superset tables,
// promotes newly added fields to po_field_registry_v72, and records colloquial source_labels into term_aliases_v72.
func ApproveAndPublishPOTx(ctx context.Context, tx *sql.Tx, tenantID string, p POApprovePayload) (string, error) {
	if strings.TrimSpace(tenantID) == "" || strings.TrimSpace(p.IntakeID) == "" {
		return "", errors.New("tenant_id and intake_id are required")
	}
	if strings.TrimSpace(p.ApprovedBy) == "" {
		return "", errors.New("approved_by is required for HITL publish")
	}
	rep := ValidatePOMath(p)
	if !rep.Valid {
		return "", fmt.Errorf("PO math validation failed: %s", strings.Join(rep.Errors, "; "))
	}

	raw, _ := json.Marshal(p)
	sum := sha256.Sum256(raw)
	digest := hex.EncodeToString(sum[:])

	// 1. Mark order_intakes_v5 APPROVED
	if _, err := tx.ExecContext(ctx, `
		UPDATE public.order_intakes_v5
		   SET status = 'APPROVED',
		       ordered_qty = $3,
		       approved_by = $4,
		       approved_at = now(),
		       approval_digest = $5
		 WHERE tenant_id = $1 AND id = $2
	`, tenantID, p.IntakeID, rep.SKUQtySum, p.ApprovedBy, digest); err != nil {
		return "", fmt.Errorf("approve order_intakes_v5: %w", err)
	}

	// 2. Upsert po_commercial_headers_v72
	extJSON, _ := json.Marshal(p.Header.ExtAttributes)
	lblJSON, _ := json.Marshal(p.Header.SourceLabels)
	cur := strings.TrimSpace(p.Header.Currency)
	if cur == "" {
		cur = "USD"
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO public.po_commercial_headers_v72 (
			tenant_id, intake_id, buyer_org,
			po_date, ex_factory_date, ex_port_date, eta_port_date,
			delivery_date, in_whse_date, mabd_date, cancel_date, valid_from_date,
			incoterms, payment_terms, currency, ship_mode,
			port_of_exit, port_of_entry, country_of_origin, hts_code,
			season, item_description, fabric_ref, fabric_content, fabric_construction,
			fabric_gsm, wash_finish, unit_cost, msrp, total_order_value, total_cases,
			shortage_tol_pct, overage_tol_pct, late_penalty_pct_per_day,
			ext_attributes, source_labels, updated_at
		) VALUES (
			$1, $2, $3,
			$4, $5, $6, $7,
			$8, $9, $10, $11, $12,
			$13, $14, $15, $16,
			$17, $18, $19, $20,
			$21, $22, $23, $24, $25,
			$26, $27, $28, $29, $30, $31,
			$32, $33, $34,
			$35::jsonb, $36::jsonb, now()
		)
		ON CONFLICT (tenant_id, intake_id) DO UPDATE SET
			buyer_org = EXCLUDED.buyer_org,
			po_date = EXCLUDED.po_date,
			ex_factory_date = EXCLUDED.ex_factory_date,
			ex_port_date = EXCLUDED.ex_port_date,
			eta_port_date = EXCLUDED.eta_port_date,
			delivery_date = EXCLUDED.delivery_date,
			in_whse_date = EXCLUDED.in_whse_date,
			mabd_date = EXCLUDED.mabd_date,
			cancel_date = EXCLUDED.cancel_date,
			valid_from_date = EXCLUDED.valid_from_date,
			incoterms = EXCLUDED.incoterms,
			payment_terms = EXCLUDED.payment_terms,
			currency = EXCLUDED.currency,
			ship_mode = EXCLUDED.ship_mode,
			port_of_exit = EXCLUDED.port_of_exit,
			port_of_entry = EXCLUDED.port_of_entry,
			country_of_origin = EXCLUDED.country_of_origin,
			hts_code = EXCLUDED.hts_code,
			season = EXCLUDED.season,
			item_description = EXCLUDED.item_description,
			fabric_ref = EXCLUDED.fabric_ref,
			fabric_content = EXCLUDED.fabric_content,
			fabric_construction = EXCLUDED.fabric_construction,
			fabric_gsm = EXCLUDED.fabric_gsm,
			wash_finish = EXCLUDED.wash_finish,
			unit_cost = EXCLUDED.unit_cost,
			msrp = EXCLUDED.msrp,
			total_order_value = EXCLUDED.total_order_value,
			total_cases = EXCLUDED.total_cases,
			shortage_tol_pct = EXCLUDED.shortage_tol_pct,
			overage_tol_pct = EXCLUDED.overage_tol_pct,
			late_penalty_pct_per_day = EXCLUDED.late_penalty_pct_per_day,
			ext_attributes = EXCLUDED.ext_attributes,
			source_labels = EXCLUDED.source_labels,
			updated_at = now()
	`,
		tenantID, p.IntakeID, strings.TrimSpace(p.Header.BuyerOrg),
		nullableDate(p.Header.PODate), nullableDate(p.Header.ExFactoryDate),
		nullableDate(p.Header.ExPortDate), nullableDate(p.Header.ETAPortDate),
		nullableDate(p.Header.DeliveryDate), nullableDate(p.Header.InWhseDate),
		nullableDate(p.Header.MABDDate), nullableDate(p.Header.CancelDate),
		nullableDate(p.Header.ValidFromDate),
		p.Header.Incoterms, p.Header.PaymentTerms, cur, p.Header.ShipMode,
		p.Header.PortOfExit, p.Header.PortOfEntry, p.Header.CountryOfOrigin, p.Header.HTSCode,
		p.Header.Season, p.Header.ItemDescription, p.Header.FabricRef, p.Header.FabricContent, p.Header.FabricConstruction,
		p.Header.FabricGSM, p.Header.WashFinish, p.Header.UnitCost, p.Header.MSRP, p.Header.TotalOrderValue, p.Header.TotalCases,
		p.Header.ShortageTolPct, p.Header.OverageTolPct, p.Header.LatePenaltyPctPerDay,
		string(extJSON), string(lblJSON),
	); err != nil {
		return "", fmt.Errorf("upsert po_commercial_headers_v72: %w", err)
	}

	// 3. Replace N-dimensional SKUs
	if _, err := tx.ExecContext(ctx, `DELETE FROM public.order_intake_skus_v5 WHERE tenant_id = $1 AND intake_id = $2`, tenantID, p.IntakeID); err != nil {
		return "", fmt.Errorf("clear order_intake_skus_v5: %w", err)
	}
	for i, s := range p.SKUs {
		lineNo := s.LineNo
		if lineNo <= 0 {
			lineNo = i + 1
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO public.order_intake_skus_v5 (
				tenant_id, intake_id, line_no, color_code, size_code, dim_code, prepack_code,
				upc, prepack_upc, ratio_per_prepack, pcs_per_inner, pcs_per_carton,
				cases_qty, ordered_qty, unit_price, msrp, ship_date, ship_via
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18)
		`,
			tenantID, p.IntakeID, lineNo, s.ColorCode, s.SizeCode, s.DimCode, s.PrepackCode,
			s.UPC, s.PrepackUPC, s.RatioPerPrepack, s.PcsPerInner, s.PcsPerCarton,
			s.CasesQty, s.OrderedQty, s.UnitPrice, s.MSRP, nullableDate(s.ShipDate), s.ShipVia,
		); err != nil {
			return "", fmt.Errorf("insert sku line %d: %w", lineNo, err)
		}
	}

	// 4. Replace BOM lines (including description, supplier, allowance, unit_cost)
	if len(p.BOM) > 0 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM public.order_intake_bom_v5 WHERE tenant_id = $1 AND intake_id = $2`, tenantID, p.IntakeID); err != nil {
			return "", fmt.Errorf("clear order_intake_bom_v5: %w", err)
		}
		for i, b := range p.BOM {
			lineNo := b.LineNo
			if lineNo <= 0 {
				lineNo = i + 1
			}
			mode := strings.TrimSpace(b.AllowanceMode)
			if mode == "" {
				mode = "PCT"
			}
			bCur := strings.TrimSpace(b.Currency)
			if bCur == "" {
				bCur = "USD"
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO public.order_intake_bom_v5 (
					tenant_id, intake_id, line_no, material_sku, category, qty_per_garment, uom,
					description, supplier_name, allowance_value, allowance_mode, color_code,
					unit_cost, currency, lead_time_days
				) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
			`,
				tenantID, p.IntakeID, lineNo, b.MaterialSKU, b.Category, b.QtyPerGarment, b.UOM,
				b.Description, b.SupplierName, b.AllowanceValue, mode, b.ColorCode,
				b.UnitCost, bCur, b.LeadTimeDays,
			); err != nil {
				return "", fmt.Errorf("insert bom line %d: %w", lineNo, err)
			}
		}
	}

	// 5. Replace Parties
	if _, err := tx.ExecContext(ctx, `DELETE FROM public.po_parties_v72 WHERE tenant_id = $1 AND intake_id = $2`, tenantID, p.IntakeID); err != nil {
		return "", fmt.Errorf("clear po_parties_v72: %w", err)
	}
	for _, pt := range p.Parties {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO public.po_parties_v72 (
				tenant_id, intake_id, role_type, party_code, alt_code, name, address, contact_name, phone, email, source_label
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		`, tenantID, p.IntakeID, pt.RoleType, pt.PartyCode, pt.AltCode, pt.Name, pt.Address, pt.ContactName, pt.Phone, pt.Email, pt.SourceLabel); err != nil {
			return "", fmt.Errorf("insert party %s: %w", pt.RoleType, err)
		}
	}

	// 6. Replace Operational/Compliance Requirements
	if _, err := tx.ExecContext(ctx, `DELETE FROM public.po_requirements_v72 WHERE tenant_id = $1 AND intake_id = $2`, tenantID, p.IntakeID); err != nil {
		return "", fmt.Errorf("clear po_requirements_v72: %w", err)
	}
	for _, rq := range p.Requirements {
		rj, _ := json.Marshal(rq.RuleJSON)
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO public.po_requirements_v72 (
				tenant_id, intake_id, gate_type, title, due_date, rule_json, verbatim_text, source_label
			) VALUES ($1,$2,$3,$4,$5,$6::jsonb,$7,$8)
		`, tenantID, p.IntakeID, rq.GateType, rq.Title, nullableDate(rq.DueDate), string(rj), rq.VerbatimText, rq.SourceLabel); err != nil {
			return "", fmt.Errorf("insert requirement %s: %w", rq.GateType, err)
		}
	}

	// 7. Self-Evolve: register newly added custom fields for all future POs
	for _, nf := range p.NewFields {
		if strings.TrimSpace(nf.FieldKey) == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO public.po_field_registry_v72 (tenant_id, field_key, display_name, domain, data_type, is_core, created_by)
			VALUES ($1, $2, $3, $4, $5, false, $6)
			ON CONFLICT (tenant_id, field_key) DO NOTHING
		`, tenantID, nf.FieldKey, nf.DisplayName, nf.Domain, nf.DataType, p.ApprovedBy); err != nil {
			return "", fmt.Errorf("register custom field %s: %w", nf.FieldKey, err)
		}
	}

	// 8. Self-Learn: promote verified colloquial source_labels into term_aliases_v72
	scopeOrg := strings.TrimSpace(p.Header.BuyerOrg)
	if scopeOrg == "" {
		scopeOrg = "*"
	}
	for canonKey, colLabel := range p.Header.SourceLabels {
		canonKey = strings.TrimSpace(canonKey)
		colLabel = strings.TrimSpace(colLabel)
		if canonKey == "" || colLabel == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO public.term_aliases_v72 (tenant_id, scope_org, canonical_field, colloquial_label, usage_count, verified_by, updated_at)
			VALUES ($1, $2, $3, $4, 1, $5, now())
			ON CONFLICT (tenant_id, scope_org, canonical_field, colloquial_label) DO UPDATE SET
				usage_count = public.term_aliases_v72.usage_count + 1,
				verified_by = EXCLUDED.verified_by,
				updated_at = now()
		`, tenantID, scopeOrg, canonKey, colLabel, p.ApprovedBy); err != nil {
			return "", fmt.Errorf("upsert term_alias %s->%s: %w", colLabel, canonKey, err)
		}
	}

	// 9. Mark staging draft APPROVED if provided
	if strings.TrimSpace(p.StagingDraftID) != "" {
		if _, err := tx.ExecContext(ctx, `
			UPDATE public.po_staging_drafts_v72
			   SET status = 'APPROVED', approved_intake_id = $3, updated_by = $4, updated_at = now()
			 WHERE tenant_id = $1 AND id = $2::uuid
		`, tenantID, p.StagingDraftID, p.IntakeID, p.ApprovedBy); err != nil {
			return "", fmt.Errorf("mark staging draft approved: %w", err)
		}
	}

	return digest, nil
}
