// Author: Sunil Jain, CyberinQ LLC
// Operation Bulletin PO-Extracted Styles API (v71)
// Returns styles extracted from Buyer POs (order_intakes_v5 + buyer_work_drafts_v56 + operation_bulletins_v59)
// so the OB Product Type / Style dropdown is driven directly by the PO & Tech Pack.
package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

type obPOStyleItemV71 struct {
	PONumber     string   `json:"po_number"`
	StyleCode    string   `json:"style_code"`
	Buyer        string   `json:"buyer,omitempty"`
	Description  string   `json:"description,omitempty"`
	ProductType  string   `json:"product_type"`
	OrderedQty   int64    `json:"ordered_qty"`
	Colors       []string `json:"colors,omitempty"`
	SizeRange    string   `json:"size_range,omitempty"`
	Fabric       string   `json:"fabric,omitempty"`
	DeliveryDate string   `json:"delivery_date,omitempty"`
	Source       string   `json:"source"`
}

func inferProductTypeFromTextV71(desc, styleCode string) string {
	s := strings.ToLower(strings.TrimSpace(desc + " " + styleCode))
	switch {
	case strings.Contains(s, "denim") || strings.Contains(s, "jean") || strings.Contains(s, "5-pocket"):
		return "DENIM_5POCKET"
	case strings.Contains(s, "trouser") || strings.Contains(s, "pant") || strings.Contains(s, "chino") ||
		strings.Contains(s, "twill") || strings.Contains(s, "slim-ff") || strings.Contains(s, "bottom") || strings.Contains(s, "slack"):
		return "TROUSER_TAILORED"
	case strings.Contains(s, "jacket") || strings.Contains(s, "coat") || strings.Contains(s, "hoodie") || strings.Contains(s, "outerwear"):
		return "OUTERWEAR_JACKET"
	case strings.Contains(s, "polo") || strings.Contains(s, "tee") || strings.Contains(s, "t-shirt") || strings.Contains(s, "knit"):
		return "KNIT_TOP"
	case strings.Contains(s, "dress") || strings.Contains(s, "skirt"):
		return "DRESS_SKIRT"
	case strings.Contains(s, "shirt") || strings.Contains(s, "blouse"):
		return "WOVEN_SHIRT"
	default:
		return ""
	}
}

func (s *EdgeServer) handleOBPOStylesV70(w http.ResponseWriter, r *http.Request) {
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

	poFilter := strings.TrimSpace(r.URL.Query().Get("po"))
	seen := map[string]bool{}
	items := make([]obPOStyleItemV71, 0, 8)

	// 1. Authoritative promoted POs from order_intakes_v5 (+ color/size summary from order_intake_skus_v5)
	rows, qErr := tx.QueryContext(ctx, `
		SELECT i.id, i.po_number, i.style_code, i.ordered_qty
		FROM public.order_intakes_v5 i
		WHERE i.tenant_id=$1 AND i.is_current=true
		  AND ($2 = '' OR UPPER(i.po_number) = UPPER($2))
		ORDER BY i.captured_at DESC LIMIT 50`, tenant, poFilter)
	if qErr == nil {
		for rows.Next() {
			var intakeID, poNum, stCode string
			var qty int64
			if rows.Scan(&intakeID, &poNum, &stCode, &qty) == nil {
				key := strings.ToUpper(poNum + "|" + stCode)
				if seen[key] {
					continue
				}
				seen[key] = true
				var colors []string
				cRows, cErr := tx.QueryContext(ctx, `
					SELECT DISTINCT color_code FROM public.order_intake_skus_v5
					WHERE tenant_id=$1 AND intake_id=$2 AND COALESCE(color_code,'') <> ''
					ORDER BY color_code`, tenant, intakeID)
				if cErr == nil {
					for cRows.Next() {
						var c string
						if cRows.Scan(&c) == nil {
							colors = append(colors, c)
						}
					}
					cRows.Close()
				}
				items = append(items, obPOStyleItemV71{
					PONumber:    poNum,
					StyleCode:   stCode,
					ProductType: inferProductTypeFromTextV71("", stCode),
					OrderedQty:  qty,
					Colors:      colors,
					Source:      "order_intakes_v5",
				})
			}
		}
		rows.Close()
	}

	// 2. Saved Operation Bulletins for the PO (captures tech-pack description, buyer, fabric, size_range, qty)
	obRows, obErr := tx.QueryContext(ctx, `
		SELECT COALESCE(po_number,''), COALESCE(style_code,''), COALESCE(buyer,''),
		       COALESCE(description,''), COALESCE(product_type_id,''), COALESCE(order_qty,0),
		       COALESCE(size_range,''), COALESCE(fabric,''), COALESCE(delivery_date::text,'')
		FROM public.operation_bulletins_v59
		WHERE tenant_id=$1
		  AND ($2 = '' OR UPPER(po_number) = UPPER($2))
		  AND COALESCE(style_code,'') <> ''
		ORDER BY updated_at DESC LIMIT 50`, tenant, poFilter)
	if obErr == nil {
		for obRows.Next() {
			var poNum, stCode, buyer, desc, ptype, szRange, fab, deliv string
			var qty int64
			if obRows.Scan(&poNum, &stCode, &buyer, &desc, &ptype, &qty, &szRange, &fab, &deliv) == nil {
				key := strings.ToUpper(poNum + "|" + stCode)
				if ptype == "" {
					ptype = inferProductTypeFromTextV71(desc, stCode)
				}
				if seen[key] {
					for idx := range items {
						if strings.EqualFold(items[idx].PONumber, poNum) && strings.EqualFold(items[idx].StyleCode, stCode) {
							if items[idx].Description == "" {
								items[idx].Description = desc
							}
							if items[idx].Buyer == "" {
								items[idx].Buyer = buyer
							}
							if items[idx].ProductType == "" {
								items[idx].ProductType = ptype
							}
							if items[idx].SizeRange == "" {
								items[idx].SizeRange = szRange
							}
							if items[idx].Fabric == "" {
								items[idx].Fabric = fab
							}
							if items[idx].DeliveryDate == "" {
								items[idx].DeliveryDate = deliv
							}
						}
					}
					continue
				}
				seen[key] = true
				items = append(items, obPOStyleItemV71{
					PONumber:     poNum,
					StyleCode:    stCode,
					Buyer:        buyer,
					Description:  desc,
					ProductType:  ptype,
					OrderedQty:   qty,
					SizeRange:    szRange,
					Fabric:       fab,
					DeliveryDate: deliv,
					Source:       "operation_bulletins_v59",
				})
			}
		}
		obRows.Close()
	}

	// 3. Buyer work drafts (captures PO styles still in review before promotion)
	wdRows, wdErr := tx.QueryContext(ctx, `
		SELECT COALESCE(po_number,''), draft_payload
		FROM public.buyer_work_drafts_v56
		WHERE tenant_id=$1
		  AND ($2 = '' OR UPPER(po_number) = UPPER($2))
		ORDER BY updated_at DESC LIMIT 20`, tenant, poFilter)
	if wdErr == nil {
		for wdRows.Next() {
			var poNum string
			var raw []byte
			if wdRows.Scan(&poNum, &raw) == nil && len(raw) > 0 {
				var payload map[string]any
				if json.Unmarshal(raw, &payload) == nil {
					stCode, _ := payload["style_code"].(string)
					if stCode == "" {
						stCode, _ = payload["style"].(string)
					}
					desc, _ := payload["description"].(string)
					if desc == "" {
						desc, _ = payload["garment_description"].(string)
					}
					buyer, _ := payload["buyer"].(string)
					if stCode == "" {
						continue
					}
					key := strings.ToUpper(poNum + "|" + stCode)
					if seen[key] {
						continue
					}
					seen[key] = true
					var qty int64
					if qf, ok := payload["order_qty"].(float64); ok {
						qty = int64(qf)
					}
					items = append(items, obPOStyleItemV71{
						PONumber:    poNum,
						StyleCode:   stCode,
						Buyer:       buyer,
						Description: desc,
						ProductType: inferProductTypeFromTextV71(desc, stCode),
						OrderedQty:  qty,
						Source:      "buyer_work_drafts_v56",
					})
				}
			}
		}
		wdRows.Close()
	}

	_ = tx.Commit()
	docJSON(w, http.StatusOK, map[string]any{
		"po_number": poFilter,
		"items":     items,
	})
}
