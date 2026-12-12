// Author: Sunil Jain, CyberinQ LLC
// Minimalistic, high-accuracy decision & execution helpers for:
// #2 Fabric relaxation timer check (Cut-SOP-2 §3.4)
// #5 Bundle dispute & cut-stock reversal (Cut-SOP-2 §8)
// #6 Open-quote stock contention indicator (Costing PRD C2)
// #7 Quote capacity hold auto-expiry (Costing PRD D2)
package main

import (
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"
)

type relaxationCheckRequestV68 struct {
	LotID           string `json:"lot_id"`
	FabricType      string `json:"fabric_type"` // KNIT | STRETCH | WOVEN
	UnrolledAt      string `json:"unrolled_at"` // RFC3339 or YYYY-MM-DDTHH:MM
	RelaxationHours int    `json:"relaxation_hours"`
	Now             string `json:"now,omitempty"`
}

type relaxationCheckResultV68 struct {
	LotID            string `json:"lot_id"`
	Status           string `json:"status"` // READY | HOLDING
	RemainingMinutes int    `json:"remaining_minutes"`
	ReadyAt          string `json:"ready_at"`
	ActionHint       string `json:"action_hint"`
}

func parseFlexibleTimeV68(raw string) (time.Time, error) {
	s := strings.TrimSpace(raw)
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid timestamp %q", raw)
}

func evaluateFabricRelaxationV68(req relaxationCheckRequestV68) (relaxationCheckResultV68, error) {
	unrolled, err := parseFlexibleTimeV68(req.UnrolledAt)
	if err != nil {
		return relaxationCheckResultV68{}, err
	}
	now := time.Now().UTC()
	if strings.TrimSpace(req.Now) != "" {
		if parsed, e := parseFlexibleTimeV68(req.Now); e == nil {
			now = parsed
		}
	}
	hrs := req.RelaxationHours
	if hrs <= 0 {
		if strings.EqualFold(strings.TrimSpace(req.FabricType), "WOVEN") {
			hrs = 0
		} else {
			hrs = 24
		}
	}
	readyAt := unrolled.Add(time.Duration(hrs) * time.Hour)
	remMin := int(math.Ceil(readyAt.Sub(now).Minutes()))
	if remMin <= 0 {
		return relaxationCheckResultV68{
			LotID:            strings.TrimSpace(req.LotID),
			Status:           "READY",
			RemainingMinutes: 0,
			ReadyAt:          readyAt.Format(time.RFC3339),
			ActionHint:       "Clear to spread on cutting table.",
		}, nil
	}
	return relaxationCheckResultV68{
		LotID:            strings.TrimSpace(req.LotID),
		Status:           "HOLDING",
		RemainingMinutes: remMin,
		ReadyAt:          readyAt.Format(time.RFC3339),
		ActionHint:       fmt.Sprintf("Hold spreading for %d min (until %s) to prevent post-cut shrinkage.", remMin, readyAt.Format("15:04 UTC")),
	}, nil
}

type bundleDisputeRequestV68 struct {
	BundleID      string `json:"bundle_id"`
	LineID        string `json:"line_id"`
	BundleQty     int    `json:"bundle_qty"`
	CurrentCutStk int    `json:"current_line_cut_stock"`
	ReasonCode    string `json:"reason_code"` // SHADE_MISMATCH | MISSING_PART | SHORT_COUNT | DAMAGED_PANEL
	Note          string `json:"note,omitempty"`
}

type bundleDisputeResultV68 struct {
	BundleID          string `json:"bundle_id"`
	LineID            string `json:"line_id"`
	ReversedQty       int    `json:"reversed_qty"`
	UpdatedLineCutStk int    `json:"updated_line_cut_stock"`
	RouteToCutting    bool   `json:"route_to_cutting"`
	ReasonCode        string `json:"reason_code"`
}

func evaluateBundleDisputeV68(req bundleDisputeRequestV68) (bundleDisputeResultV68, error) {
	if strings.TrimSpace(req.BundleID) == "" || req.BundleQty <= 0 {
		return bundleDisputeResultV68{}, fmt.Errorf("bundle_id and positive bundle_qty are required")
	}
	rev := req.BundleQty
	nextStk := req.CurrentCutStk - rev
	if nextStk < 0 {
		nextStk = 0
	}
	rc := strings.ToUpper(strings.TrimSpace(req.ReasonCode))
	if rc == "" {
		rc = "BUNDLE_DISPUTE"
	}
	return bundleDisputeResultV68{
		BundleID:          strings.TrimSpace(req.BundleID),
		LineID:            strings.TrimSpace(req.LineID),
		ReversedQty:       rev,
		UpdatedLineCutStk: nextStk,
		RouteToCutting:    true,
		ReasonCode:        rc,
	}, nil
}

type quoteContentionItemV68 struct {
	SKUCode         string  `json:"sku_code"`
	AvailableQty    float64 `json:"available_qty"`
	RequestedQty    float64 `json:"requested_qty"`
	OpenQuoteDemand float64 `json:"open_quote_demand"`
	OpenQuoteCount  int     `json:"open_quote_count"`
	ShortfallQty    float64 `json:"shortfall_qty"`
	ContendedBadge  string  `json:"contention_badge,omitempty"`
}

func evaluateQuoteContentionV68(items []quoteContentionItemV68) []quoteContentionItemV68 {
	out := make([]quoteContentionItemV68, 0, len(items))
	for _, it := range items {
		freeAfterQuotes := it.AvailableQty - it.OpenQuoteDemand
		shortfall := math.Max(0, math.Round((it.RequestedQty-freeAfterQuotes)*1000)/1000)
		if it.OpenQuoteCount > 0 {
			it.ContendedBadge = fmt.Sprintf("+%d open quote(s)", it.OpenQuoteCount)
		}
		it.ShortfallQty = shortfall
		out = append(out, it)
	}
	return out
}

type capacityHoldCheckV68 struct {
	HoldID      string `json:"hold_id"`
	LineID      string `json:"line_id"`
	HeldMinutes int    `json:"held_minutes"`
	HoldUntil   string `json:"hold_until"`
	Now         string `json:"now,omitempty"`
}

type capacityHoldStatusV68 struct {
	HoldID           string `json:"hold_id"`
	Active           bool   `json:"active"`
	EffectiveMinutes int    `json:"effective_minutes"`
	State            string `json:"state"` // HELD | EXPIRED_RELEASED
}

func evaluateCapacityHoldExpiryV68(req capacityHoldCheckV68) (capacityHoldStatusV68, error) {
	until, err := parseFlexibleTimeV68(req.HoldUntil)
	if err != nil {
		return capacityHoldStatusV68{}, err
	}
	now := time.Now().UTC()
	if strings.TrimSpace(req.Now) != "" {
		if parsed, e := parseFlexibleTimeV68(req.Now); e == nil {
			now = parsed
		}
	}
	if !now.After(until) && req.HeldMinutes > 0 {
		return capacityHoldStatusV68{
			HoldID:           strings.TrimSpace(req.HoldID),
			Active:           true,
			EffectiveMinutes: req.HeldMinutes,
			State:            "HELD",
		}, nil
	}
	return capacityHoldStatusV68{
		HoldID:           strings.TrimSpace(req.HoldID),
		Active:           false,
		EffectiveMinutes: 0,
		State:            "EXPIRED_RELEASED",
	}, nil
}

func (s *EdgeServer) handleRelaxationCheckV68(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req relaxationCheckRequestV68
	if !candidateJSONBody(w, r, 16384, &req) {
		return
	}
	res, err := evaluateFabricRelaxationV68(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	docJSON(w, http.StatusOK, res)
}

func (s *EdgeServer) handleBundleDisputeV68(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req bundleDisputeRequestV68
	if !candidateJSONBody(w, r, 16384, &req) {
		return
	}
	res, err := evaluateBundleDisputeV68(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	docJSON(w, http.StatusOK, res)
}

func (s *EdgeServer) handleQuoteContentionV68(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Items []quoteContentionItemV68 `json:"items"`
	}
	if !candidateJSONBody(w, r, 32768, &req) {
		return
	}
	docJSON(w, http.StatusOK, map[string]any{"items": evaluateQuoteContentionV68(req.Items)})
}

func (s *EdgeServer) handleCapacityHoldCheckV68(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req capacityHoldCheckV68
	if !candidateJSONBody(w, r, 16384, &req) {
		return
	}
	res, err := evaluateCapacityHoldExpiryV68(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	docJSON(w, http.StatusOK, res)
}
