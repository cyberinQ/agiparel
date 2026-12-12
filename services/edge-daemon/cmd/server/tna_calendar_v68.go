// Author: Sunil Jain, CyberinQ LLC
// Backward-Scheduled Time & Action (TNA) Critical Path Engine from Ex-Factory Date.
package main

import (
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"
)

type tnaRequestV68 struct {
	PONumber               string `json:"po_number"`
	StyleCode              string `json:"style_code"`
	ExFactoryDate          string `json:"ex_factory_date"` // YYYY-MM-DD
	OrderedQty             int    `json:"ordered_qty"`
	DailyLineTarget        int    `json:"daily_line_target"`
	LineCount              int    `json:"line_count"`
	FabricLeadBufferDays   int    `json:"fabric_lead_buffer_days"`
	TrimsLeadBufferDays    int    `json:"trims_lead_buffer_days"`
	CuttingBufferDays      int    `json:"cutting_buffer_days"`
	FinishingPackBufferDay int    `json:"finishing_packing_days"`
	AsOfDate               string `json:"as_of_date,omitempty"` // defaults to today
}

type tnaMilestoneV68 struct {
	Code       string `json:"code"`
	Name       string `json:"name"`
	OwnerRole  string `json:"owner_role"`
	TargetDate string `json:"target_date"`
	DaysToGo   int    `json:"days_to_go"`
	Status     string `json:"status"` // ON_TRACK | AT_RISK | LATE
}

type tnaPlanResultV68 struct {
	PONumber            string            `json:"po_number"`
	StyleCode           string            `json:"style_code"`
	ExFactoryDate       string            `json:"ex_factory_date"`
	EstimatedSewingDays int               `json:"estimated_sewing_days"`
	OverallStatus       string            `json:"overall_status"`
	Milestones          []tnaMilestoneV68 `json:"milestones"`
}

func computeBackwardTNAV68(req tnaRequestV68) (tnaPlanResultV68, error) {
	exStr := strings.TrimSpace(req.ExFactoryDate)
	if len(exStr) < 10 {
		return tnaPlanResultV68{}, fmt.Errorf("ex_factory_date (YYYY-MM-DD) is required")
	}
	exDate, err := time.Parse("2006-01-02", exStr[:10])
	if err != nil {
		return tnaPlanResultV68{}, fmt.Errorf("invalid ex_factory_date: %w", err)
	}
	asOf := time.Now().UTC().Truncate(24 * time.Hour)
	if len(strings.TrimSpace(req.AsOfDate)) >= 10 {
		if parsed, e := time.Parse("2006-01-02", strings.TrimSpace(req.AsOfDate)[:10]); e == nil {
			asOf = parsed
		}
	}

	lines := maxInt(1, req.LineCount)
	daily := req.DailyLineTarget
	if daily <= 0 {
		daily = 500
	}
	// 5-day learning curve ramp (40/55/68/80/90%) matching OB engine
	sewDays := 5
	if req.OrderedQty > 0 {
		full := float64(daily * lines)
		rem := float64(req.OrderedQty)
		ramp := []float64{0.40, 0.55, 0.68, 0.80, 0.90}
		d := 0
		for _, f := range ramp {
			out := full * f
			if rem <= out {
				d++
				rem = 0
				break
			}
			rem -= out
			d++
		}
		if rem > 0 {
			d += int(math.Ceil(rem / full))
		}
		sewDays = maxInt(1, d)
	}

	packDays := req.FinishingPackBufferDay
	if packDays <= 0 {
		packDays = 3
	}
	cutDays := req.CuttingBufferDays
	if cutDays <= 0 {
		cutDays = 3
	}
	fabBuf := req.FabricLeadBufferDays
	if fabBuf <= 0 {
		fabBuf = 7
	}
	trimBuf := req.TrimsLeadBufferDays
	if trimBuf <= 0 {
		trimBuf = 5
	}

	packStart := exDate.AddDate(0, 0, -packDays)
	sewEnd := packStart.AddDate(0, 0, -1)
	sewStart := sewEnd.AddDate(0, 0, -(sewDays - 1))
	cutStart := sewStart.AddDate(0, 0, -cutDays)
	fabInHouse := cutStart.AddDate(0, 0, -fabBuf)
	trimInHouse := cutStart.AddDate(0, 0, -trimBuf)
	ppApproval := cutStart.AddDate(0, 0, -10)

	mk := func(code, name, owner string, dt time.Time) tnaMilestoneV68 {
		daysToGo := int(math.Round(dt.Sub(asOf).Hours() / 24))
		st := "ON_TRACK"
		if daysToGo < 0 {
			st = "LATE"
		} else if daysToGo <= 3 {
			st = "AT_RISK"
		}
		return tnaMilestoneV68{
			Code:       code,
			Name:       name,
			OwnerRole:  owner,
			TargetDate: dt.Format("2006-01-02"),
			DaysToGo:   daysToGo,
			Status:     st,
		}
	}

	milestones := []tnaMilestoneV68{
		mk("PP_SAMPLE_LABDIP", "PP Sample, Lab-Dip & Trim Card Approval", "MERCHANDISER", ppApproval),
		mk("FABRIC_IN_HOUSE", "Fabric In-House & 4-Point QC", "STORES", fabInHouse),
		mk("TRIMS_IN_HOUSE", "Trims & Accessories In-House", "STORES", trimInHouse),
		mk("CUTTING_START", "Cutting Lay & Bundle Release", "CUTTING", cutStart),
		mk("SEWING_START", "Sewing Line Input Start", "PRODUCTION", sewStart),
		mk("SEWING_COMPLETE", "Sewing Output Complete", "PRODUCTION", sewEnd),
		mk("FINISHING_PACKING", "Finishing, AQL & Carton Packing", "PACKING", packStart),
		mk("EX_FACTORY", "Ex-Factory Shipment Handover", "DISPATCH", exDate),
	}

	overall := "ON_TRACK"
	for _, m := range milestones {
		if m.Status == "LATE" {
			overall = "LATE"
			break
		}
		if m.Status == "AT_RISK" {
			overall = "AT_RISK"
		}
	}

	return tnaPlanResultV68{
		PONumber:            strings.TrimSpace(req.PONumber),
		StyleCode:           strings.ToUpper(strings.TrimSpace(req.StyleCode)),
		ExFactoryDate:       exDate.Format("2006-01-02"),
		EstimatedSewingDays: sewDays,
		OverallStatus:       overall,
		Milestones:          milestones,
	}, nil
}

func (s *EdgeServer) handlePlanningTNAV68(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req tnaRequestV68
	if !candidateJSONBody(w, r, 32768, &req) {
		return
	}
	res, err := computeBackwardTNAV68(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	docJSON(w, http.StatusOK, res)
}
