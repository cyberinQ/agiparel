// Author: Sunil Jain, CyberinQ LLC
// Operation Bulletin Developer Guidelines (Dec 13, 2026) Compliance Engine (v69):
// 1. Working calendar & planned end-time calculator (multi-line sub-plans, breaks, OT, weekly offs, holidays, start-up hrs)
// 2. Multi-operation operator capacity (1st/2nd/3rd op efficiency decay) & Green/Amber/Red balance tiers
// 3. Date-time resource clash detection (Provisional Hold & Firm Block) + Line next-free-slot calendar
// 4. Side-by-side change comparison for Production Manager approval of approved-bulletin revisions
package main

import (
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"
)

type obTimeWindowV69 struct {
	Start string `json:"start"` // HH:MM (24h)
	End   string `json:"end"`   // HH:MM (24h)
}

type obDayOverrideV69 struct {
	Date         string            `json:"date"` // YYYY-MM-DD
	Shifts       []obTimeWindowV69 `json:"shifts,omitempty"`
	Breaks       []obTimeWindowV69 `json:"breaks,omitempty"`
	OvertimeMins int               `json:"overtime_mins,omitempty"`
	IsOff        bool              `json:"is_off,omitempty"`
}

type obOpAssignInputV69 struct {
	OperatorID     string  `json:"operator_id"`
	OperationOrder int     `json:"operation_order"` // 1=Primary, 2=2nd op, 3=3rd op
	EfficiencyPct  float64 `json:"efficiency_pct"`
	TimeSharePct   float64 `json:"time_share_pct"` // 0..100 (defaults 100 for primary)
}

type obOpBalanceInputV69 struct {
	OperationID       string               `json:"operation_id"`
	DesiredSAM        float64              `json:"desired_sam"`
	BestSAMAchieved   float64              `json:"best_sam_achieved,omitempty"`
	AverageSAM        float64              `json:"average_sam,omitempty"`
	Assignments       []obOpAssignInputV69 `json:"assignments"`
	SecondOpFactorPct float64              `json:"second_op_factor_pct,omitempty"` // default 90
	ThirdOpFactorPct  float64              `json:"third_op_factor_pct,omitempty"`  // default 80
	GreenMinPct       float64              `json:"green_min_pct,omitempty"`        // default 100
	AmberMinPct       float64              `json:"amber_min_pct,omitempty"`        // default 90
}

type obOpBalanceResultV69 struct {
	OperationID        string  `json:"operation_id"`
	PlanningSAM        float64 `json:"planning_sam"`
	TheoreticalOps     float64 `json:"theoretical_ops"`
	TargetPerHour      float64 `json:"target_per_hour"`
	AssignedCapPerHour float64 `json:"assigned_cap_per_hour"`
	BalancePct         float64 `json:"balance_pct"`
	BalanceColor       string  `json:"balance_color"` // GREEN | AMBER | RED
}

type obShiftRangeOverrideV71 struct {
	FromDate     string `json:"from_date"`
	ToDate       string `json:"to_date"`
	ShiftsPerDay int    `json:"shifts_per_day"`
}

type obLinePlanInputV69 struct {
	LineID              string                    `json:"line_id"`
	OrderQty            int                       `json:"order_qty"`
	CutAllowancePct     float64                   `json:"cut_allowance_pct"`
	TargetPerDay        int                       `json:"target_per_day"`
	StartupHours        float64                   `json:"startup_hours"`
	LineAvailableFrom   string                    `json:"line_available_from"` // YYYY-MM-DDTHH:MM or RFC3339
	DeliveryDate        string                    `json:"delivery_date,omitempty"`
	Shifts              []obTimeWindowV69         `json:"shifts"`
	Breaks              []obTimeWindowV69         `json:"breaks,omitempty"`
	WeeklyOffDays       []string                  `json:"weekly_off_days,omitempty"` // e.g. ["Sunday"]
	WeeklyOffConfigured bool                      `json:"weekly_off_configured,omitempty"`
	Holidays            []string                  `json:"holidays,omitempty"` // YYYY-MM-DD
	DayOverrides        []obDayOverrideV69        `json:"day_overrides,omitempty"`
	ShiftsPerDay        int                       `json:"shifts_per_day,omitempty"`
	ShiftOverrides      []obShiftRangeOverrideV71 `json:"shift_overrides,omitempty"`
	Operations          []obOpBalanceInputV69     `json:"operations,omitempty"`
}

type obLinePlanResultV69 struct {
	LineID             string                 `json:"line_id"`
	PlannedCutQty      int                    `json:"planned_cut_qty"`
	WorkingHoursPerDay float64                `json:"working_hours_per_day"`
	TargetPerHour      float64                `json:"target_per_hour"`
	TotalPlannedHours  int                    `json:"total_planned_hours"`
	PlannedStart       string                 `json:"planned_start"`
	PlannedEnd         string                 `json:"planned_end"`
	MeetsDeliveryDate  *bool                  `json:"meets_delivery_date,omitempty"`
	Operations         []obOpBalanceResultV69 `json:"operations,omitempty"`
}

type obMultiLinePlanResultV69 struct {
	TotalOrderQty     int                   `json:"total_order_qty"`
	TotalPlannedCut   int                   `json:"total_planned_cut_qty"`
	TotalPlannedHours int                   `json:"total_planned_hours"`
	EarliestStart     string                `json:"earliest_start"`
	LatestEnd         string                `json:"latest_end"`
	LinePlans         []obLinePlanResultV69 `json:"line_plans"`
}

func parseHHMMV69(raw string) (int, error) {
	parts := strings.Split(strings.TrimSpace(raw), ":")
	if len(parts) != 2 {
		return 0, fmt.Errorf("invalid HH:MM time %q", raw)
	}
	var h, m int
	if _, err := fmt.Sscanf(parts[0]+":"+parts[1], "%d:%d", &h, &m); err != nil || h < 0 || h > 24 || m < 0 || m > 59 {
		return 0, fmt.Errorf("invalid HH:MM time %q", raw)
	}
	return h*60 + m, nil
}

func computeDayWorkingIntervalsV69(shifts, breaks []obTimeWindowV69, overtimeMins int) ([][2]int, int, error) {
	type span struct{ s, e int }
	if len(shifts) == 0 {
		shifts = []obTimeWindowV69{{Start: "09:00", End: "17:30"}}
	}
	rawShifts := make([]span, 0, len(shifts))
	for _, sh := range shifts {
		s, err := parseHHMMV69(sh.Start)
		if err != nil {
			return nil, 0, err
		}
		e, err := parseHHMMV69(sh.End)
		if err != nil {
			return nil, 0, err
		}
		if e > s {
			rawShifts = append(rawShifts, span{s, e})
		}
	}
	sort.Slice(rawShifts, func(i, j int) bool { return rawShifts[i].s < rawShifts[j].s })
	if overtimeMins > 0 && len(rawShifts) > 0 {
		rawShifts[len(rawShifts)-1].e = minIntV69(1440, rawShifts[len(rawShifts)-1].e+overtimeMins)
	}

	rawBreaks := make([]span, 0, len(breaks))
	for _, br := range breaks {
		s, err := parseHHMMV69(br.Start)
		if err != nil {
			return nil, 0, err
		}
		e, err := parseHHMMV69(br.End)
		if err != nil {
			return nil, 0, err
		}
		if e > s {
			rawBreaks = append(rawBreaks, span{s, e})
		}
	}

	active := rawShifts
	for _, br := range rawBreaks {
		next := make([]span, 0, len(active))
		for _, a := range active {
			if br.e <= a.s || br.s >= a.e {
				next = append(next, a)
				continue
			}
			if br.s > a.s {
				next = append(next, span{a.s, br.s})
			}
			if br.e < a.e {
				next = append(next, span{br.e, a.e})
			}
		}
		active = next
	}

	intervals := make([][2]int, 0, len(active))
	totalMins := 0
	for _, a := range active {
		if a.e > a.s {
			intervals = append(intervals, [2]int{a.s, a.e})
			totalMins += a.e - a.s
		}
	}
	return intervals, totalMins, nil
}

func minIntV69(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func computeOpBalanceV69(in obOpBalanceInputV69, targetPerHour float64) obOpBalanceResultV69 {
	planSAM := in.BestSAMAchieved
	if planSAM <= 0 {
		planSAM = in.DesiredSAM
	}
	planSAM = math.Round(planSAM*100) / 100
	secFactor := in.SecondOpFactorPct
	if secFactor <= 0 {
		secFactor = 90.0
	}
	thirdFactor := in.ThirdOpFactorPct
	if thirdFactor <= 0 {
		thirdFactor = 80.0
	}
	greenMin := in.GreenMinPct
	if greenMin <= 0 {
		greenMin = 100.0
	}
	amberMin := in.AmberMinPct
	if amberMin <= 0 {
		amberMin = 90.0
	}

	theo := 0.0
	if planSAM > 0 && targetPerHour > 0 {
		theo = math.Round(((targetPerHour*planSAM)/60.0)*100) / 100
	}
	assignedCap := 0.0
	if planSAM > 0 {
		basePerHr := 60.0 / planSAM
		for _, a := range in.Assignments {
			eff := a.EfficiencyPct
			if eff <= 0 {
				eff = 100.0
			}
			share := a.TimeSharePct
			if share <= 0 {
				share = 100.0
			}
			orderFactor := 1.0
			switch a.OperationOrder {
			case 2:
				orderFactor = secFactor / 100.0
			case 3:
				orderFactor = thirdFactor / 100.0
			}
			effUsed := (eff / 100.0) * orderFactor
			assignedCap += basePerHr * effUsed * (share / 100.0)
		}
	}
	assignedCap = math.Round(assignedCap*100) / 100
	balPct := 0.0
	if targetPerHour > 0 {
		balPct = math.Round((assignedCap/targetPerHour)*1000) / 10
	}
	color := "RED"
	if balPct >= greenMin {
		color = "GREEN"
	} else if balPct >= amberMin {
		color = "AMBER"
	}
	return obOpBalanceResultV69{
		OperationID:        strings.TrimSpace(in.OperationID),
		PlanningSAM:        planSAM,
		TheoreticalOps:     theo,
		TargetPerHour:      math.Round(targetPerHour*100) / 100,
		AssignedCapPerHour: assignedCap,
		BalancePct:         balPct,
		BalanceColor:       color,
	}
}

func buildMultiShiftDayIntervalsV71(stdMins int, shiftsPerDay int) [][2]int {
	if stdMins <= 0 {
		stdMins = 480
	}
	if shiftsPerDay <= 1 {
		if stdMins >= 300 {
			end2 := 810 + (stdMins - 240)
			if end2 > 1440 {
				end2 = 1440
			}
			return [][2]int{{540, 780}, {810, end2}}
		}
		end := 540 + stdMins
		if end > 1440 {
			end = 1440
		}
		return [][2]int{{540, end}}
	}
	if shiftsPerDay == 2 {
		start := 360
		if start+2*stdMins > 1440 {
			start = 0
		}
		end1 := start + stdMins
		if end1 > 1440 {
			end1 = 1440
		}
		end2 := start + 2*stdMins
		if end2 > 1440 {
			end2 = 1440
		}
		out := make([][2]int, 0, 2)
		if end1 > start {
			out = append(out, [2]int{start, end1})
		}
		if end2 > end1 {
			out = append(out, [2]int{end1, end2})
		}
		return out
	}
	out := make([][2]int, 0, 3)
	for i := 0; i < 3; i++ {
		s := i * stdMins
		e := (i + 1) * stdMins
		if s >= 1440 {
			break
		}
		if e > 1440 {
			e = 1440
		}
		if e > s {
			out = append(out, [2]int{s, e})
		}
	}
	return out
}

func computeLinePlanV69(in obLinePlanInputV69) (obLinePlanResultV69, error) {
	if in.OrderQty <= 0 || in.TargetPerDay <= 0 {
		return obLinePlanResultV69{}, fmt.Errorf("order_qty and target_per_day must be positive")
	}
	start, err := parseFlexibleTimeV68(in.LineAvailableFrom)
	if err != nil {
		return obLinePlanResultV69{}, fmt.Errorf("invalid line_available_from: %w", err)
	}
	stdIntervals, stdMins, err := computeDayWorkingIntervalsV69(in.Shifts, in.Breaks, 0)
	if err != nil || stdMins <= 0 {
		return obLinePlanResultV69{}, fmt.Errorf("invalid shift/break schedule: %v", err)
	}

	plannedCut := int(math.Ceil(float64(in.OrderQty)*(1.0+math.Max(0, in.CutAllowancePct)/100.0) - 1e-9))
	workHrsDay := math.Round((float64(stdMins)/60.0)*100) / 100
	targetHr := math.Round((float64(in.TargetPerDay)/workHrsDay)*100) / 100
	prodHrs := (float64(plannedCut) / float64(in.TargetPerDay)) * workHrsDay
	totalPlannedHrs := int(math.Ceil(prodHrs + math.Max(0, in.StartupHours) - 1e-9))

	offWeekdays := map[string]bool{}
	for _, d := range in.WeeklyOffDays {
		offWeekdays[strings.ToLower(strings.TrimSpace(d))] = true
	}
	holidays := map[string]bool{}
	for _, h := range in.Holidays {
		if len(strings.TrimSpace(h)) >= 10 {
			holidays[strings.TrimSpace(h)[:10]] = true
		}
	}
	overrides := map[string]obDayOverrideV69{}
	for _, ov := range in.DayOverrides {
		if len(strings.TrimSpace(ov.Date)) >= 10 {
			overrides[strings.TrimSpace(ov.Date)[:10]] = ov
		}
	}

	remMins := totalPlannedHrs * 60
	curDay := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, time.UTC)
	startMinOfDay := start.Hour()*60 + start.Minute()
	plannedEnd := start

	for dayStep := 0; dayStep < 1095 && remMins > 0; dayStep++ {
		dateKey := curDay.Format("2006-01-02")
		ov, hasOv := overrides[dateKey]
		isOff := offWeekdays[strings.ToLower(curDay.Weekday().String())] || holidays[dateKey]
		if hasOv {
			isOff = ov.IsOff
		}
		if !isOff {
			dayIntervals := stdIntervals
			if hasOv && (len(ov.Shifts) > 0 || len(ov.Breaks) > 0 || ov.OvertimeMins != 0) {
				sh := ov.Shifts
				if len(sh) == 0 {
					sh = in.Shifts
				}
				br := ov.Breaks
				if len(br) == 0 {
					br = in.Breaks
				}
				dayIntervals, _, _ = computeDayWorkingIntervalsV69(sh, br, ov.OvertimeMins)
			} else if !hasOv {
				dayShiftCount := in.ShiftsPerDay
				for _, sr := range in.ShiftOverrides {
					f := strings.TrimSpace(sr.FromDate)
					t := strings.TrimSpace(sr.ToDate)
					if len(f) >= 10 && len(t) >= 10 && dateKey >= f[:10] && dateKey <= t[:10] && sr.ShiftsPerDay > 0 {
						dayShiftCount = sr.ShiftsPerDay
					}
				}
				if dayShiftCount >= 2 {
					dayIntervals = buildMultiShiftDayIntervalsV71(stdMins, dayShiftCount)
				}
			}
			for _, iv := range dayIntervals {
				sMin, eMin := iv[0], iv[1]
				if dayStep == 0 {
					if eMin <= startMinOfDay {
						continue
					}
					if sMin < startMinOfDay {
						sMin = startMinOfDay
					}
				}
				avail := eMin - sMin
				if avail <= 0 {
					continue
				}
				if remMins <= avail {
					endMin := sMin + remMins
					plannedEnd = curDay.Add(time.Duration(endMin) * time.Minute)
					remMins = 0
					break
				}
				remMins -= avail
			}
		}
		curDay = curDay.AddDate(0, 0, 1)
	}

	opsOut := make([]obOpBalanceResultV69, 0, len(in.Operations))
	for _, op := range in.Operations {
		opsOut = append(opsOut, computeOpBalanceV69(op, targetHr))
	}

	res := obLinePlanResultV69{
		LineID:             strings.TrimSpace(in.LineID),
		PlannedCutQty:      plannedCut,
		WorkingHoursPerDay: workHrsDay,
		TargetPerHour:      targetHr,
		TotalPlannedHours:  totalPlannedHrs,
		PlannedStart:       start.Format("2006-01-02T15:04"),
		PlannedEnd:         plannedEnd.Format("2006-01-02T15:04"),
		Operations:         opsOut,
	}
	if len(strings.TrimSpace(in.DeliveryDate)) >= 10 {
		if deliv, e := time.Parse("2006-01-02", strings.TrimSpace(in.DeliveryDate)[:10]); e == nil {
			meets := !plannedEnd.After(deliv.Add(24 * time.Hour))
			res.MeetsDeliveryDate = &meets
		}
	}
	return res, nil
}

type obResourceBlockV69 struct {
	BulletinID  string   `json:"bulletin_id"`
	StyleCode   string   `json:"style_code"`
	Status      string   `json:"status"` // DRAFT | SUBMITTED | RETURNED | APPROVED | IN_PRODUCTION | COMPLETED
	LineID      string   `json:"line_id"`
	Start       string   `json:"start"`
	End         string   `json:"end"`
	OperatorIDs []string `json:"operator_ids,omitempty"`
	MachineIDs  []string `json:"machine_ids,omitempty"`
	ReaderIDs   []string `json:"reader_ids,omitempty"`
}

type obResourceClashV69 struct {
	ResourceType     string `json:"resource_type"` // LINE | OPERATOR | MACHINE | READER
	ResourceID       string `json:"resource_id"`
	ClashBulletinID  string `json:"clash_bulletin_id"`
	ClashStyleCode   string `json:"clash_style_code"`
	ClashBlockLevel  string `json:"clash_block_level"` // PROVISIONAL_HOLD | FIRM_BLOCK
	ClashWindowStart string `json:"clash_window_start"`
	ClashWindowEnd   string `json:"clash_window_end"`
}

func blockLevelForStatusV69(status string) string {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "SUBMITTED", "MANAGER_REVIEWED", "RETURNED", "CHANGE_FOR_APPROVAL":
		return "PROVISIONAL_HOLD"
	case "APPROVED", "IN_PRODUCTION":
		return "FIRM_BLOCK"
	case "CHANGE_REJECTED", "COMPLETED", "CANCELLED", "WITHDRAWN", "SUPERSEDED", "DRAFT":
		return "NONE"
	default:
		return "NONE"
	}
}

func checkResourceClashesV69(candidate obResourceBlockV69, existing []obResourceBlockV69) ([]obResourceClashV69, string, error) {
	cStart, err := parseFlexibleTimeV68(candidate.Start)
	if err != nil {
		return nil, "", err
	}
	cEnd, err := parseFlexibleTimeV68(candidate.End)
	if err != nil {
		return nil, "", err
	}
	if !cEnd.After(cStart) {
		return nil, "", fmt.Errorf("candidate end must be after start")
	}

	toSet := func(vals []string) map[string]bool {
		m := make(map[string]bool, len(vals))
		for _, v := range vals {
			if u := strings.ToUpper(strings.TrimSpace(v)); u != "" {
				m[u] = true
			}
		}
		return m
	}
	cOps := toSet(candidate.OperatorIDs)
	cMcs := toSet(candidate.MachineIDs)
	cRdrs := toSet(candidate.ReaderIDs)

	clashes := []obResourceClashV69{}
	nextFree := cStart

	for _, ex := range existing {
		// Ignore own earlier revisions and non-blocking statuses (DRAFT / COMPLETED / CANCELLED)
		if candidate.BulletinID != "" && strings.EqualFold(candidate.BulletinID, ex.BulletinID) {
			continue
		}
		lvl := blockLevelForStatusV69(ex.Status)
		if lvl == "NONE" {
			continue
		}
		eStart, e1 := parseFlexibleTimeV68(ex.Start)
		eEnd, e2 := parseFlexibleTimeV68(ex.End)
		if e1 != nil || e2 != nil {
			continue
		}
		if strings.EqualFold(candidate.LineID, ex.LineID) && eEnd.After(nextFree) {
			nextFree = eEnd
		}
		if !(cStart.Before(eEnd) && eStart.Before(cEnd)) {
			continue
		}
		if candidate.LineID != "" && strings.EqualFold(candidate.LineID, ex.LineID) {
			clashes = append(clashes, obResourceClashV69{
				ResourceType: "LINE", ResourceID: candidate.LineID,
				ClashBulletinID: ex.BulletinID, ClashStyleCode: ex.StyleCode,
				ClashBlockLevel: lvl, ClashWindowStart: ex.Start, ClashWindowEnd: ex.End,
			})
		}
		for _, id := range ex.OperatorIDs {
			if cOps[strings.ToUpper(strings.TrimSpace(id))] {
				clashes = append(clashes, obResourceClashV69{
					ResourceType: "OPERATOR", ResourceID: id,
					ClashBulletinID: ex.BulletinID, ClashStyleCode: ex.StyleCode,
					ClashBlockLevel: lvl, ClashWindowStart: ex.Start, ClashWindowEnd: ex.End,
				})
			}
		}
		for _, id := range ex.MachineIDs {
			if cMcs[strings.ToUpper(strings.TrimSpace(id))] {
				clashes = append(clashes, obResourceClashV69{
					ResourceType: "MACHINE", ResourceID: id,
					ClashBulletinID: ex.BulletinID, ClashStyleCode: ex.StyleCode,
					ClashBlockLevel: lvl, ClashWindowStart: ex.Start, ClashWindowEnd: ex.End,
				})
			}
		}
		for _, id := range ex.ReaderIDs {
			if cRdrs[strings.ToUpper(strings.TrimSpace(id))] {
				clashes = append(clashes, obResourceClashV69{
					ResourceType: "READER", ResourceID: id,
					ClashBulletinID: ex.BulletinID, ClashStyleCode: ex.StyleCode,
					ClashBlockLevel: lvl, ClashWindowStart: ex.Start, ClashWindowEnd: ex.End,
				})
			}
		}
	}
	return clashes, nextFree.Format("2006-01-02T15:04"), nil
}

type obChangeDiffResultV69 struct {
	DateChanged      bool     `json:"date_changed"`
	OldWindow        string   `json:"old_window"`
	NewWindow        string   `json:"new_window"`
	AddedOperators   []string `json:"added_operators"`
	RemovedOperators []string `json:"removed_operators"`
	AddedMachines    []string `json:"added_machines"`
	RemovedMachines  []string `json:"removed_machines"`
	AddedReaders     []string `json:"added_readers"`
	RemovedReaders   []string `json:"removed_readers"`
}

func diffStringSlicesV69(oldList, newList []string) (added, removed []string) {
	oMap, nMap := map[string]bool{}, map[string]bool{}
	for _, v := range oldList {
		if t := strings.TrimSpace(v); t != "" {
			oMap[t] = true
		}
	}
	for _, v := range newList {
		if t := strings.TrimSpace(v); t != "" {
			nMap[t] = true
		}
	}
	added, removed = []string{}, []string{}
	for k := range nMap {
		if !oMap[k] {
			added = append(added, k)
		}
	}
	for k := range oMap {
		if !nMap[k] {
			removed = append(removed, k)
		}
	}
	sort.Strings(added)
	sort.Strings(removed)
	return added, removed
}

func computeOBChangeDiffV69(approved, proposed obResourceBlockV69) obChangeDiffResultV69 {
	addOp, remOp := diffStringSlicesV69(approved.OperatorIDs, proposed.OperatorIDs)
	addMc, remMc := diffStringSlicesV69(approved.MachineIDs, proposed.MachineIDs)
	addRd, remRd := diffStringSlicesV69(approved.ReaderIDs, proposed.ReaderIDs)
	oldWin := approved.Start + " -> " + approved.End
	newWin := proposed.Start + " -> " + proposed.End
	return obChangeDiffResultV69{
		DateChanged:      oldWin != newWin,
		OldWindow:        oldWin,
		NewWindow:        newWin,
		AddedOperators:   addOp,
		RemovedOperators: remOp,
		AddedMachines:    addMc,
		RemovedMachines:  remMc,
		AddedReaders:     addRd,
		RemovedReaders:   remRd,
	}
}

func (s *EdgeServer) handleOBPlanCalcV69(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		LinePlans []obLinePlanInputV69 `json:"line_plans"`
	}
	if !candidateJSONBody(w, r, 131072, &req) {
		return
	}
	if len(req.LinePlans) == 0 {
		http.Error(w, "at least one line_plan is required", http.StatusBadRequest)
		return
	}
	out := obMultiLinePlanResultV69{LinePlans: make([]obLinePlanResultV69, 0, len(req.LinePlans))}
	for _, lp := range req.LinePlans {
		res, err := computeLinePlanV69(lp)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		out.TotalOrderQty += lp.OrderQty
		out.TotalPlannedCut += res.PlannedCutQty
		out.TotalPlannedHours += res.TotalPlannedHours
		if out.EarliestStart == "" || res.PlannedStart < out.EarliestStart {
			out.EarliestStart = res.PlannedStart
		}
		if out.LatestEnd == "" || res.PlannedEnd > out.LatestEnd {
			out.LatestEnd = res.PlannedEnd
		}
		out.LinePlans = append(out.LinePlans, res)
	}
	docJSON(w, http.StatusOK, out)
}

func (s *EdgeServer) handleOBCalendarCheckV69(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Candidate obResourceBlockV69   `json:"candidate"`
		Existing  []obResourceBlockV69 `json:"existing"`
	}
	if !candidateJSONBody(w, r, 131072, &req) {
		return
	}
	clashes, nextFree, err := checkResourceClashesV69(req.Candidate, req.Existing)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	docJSON(w, http.StatusOK, map[string]any{
		"has_clashes":    len(clashes) > 0,
		"clash_count":    len(clashes),
		"clashes":        clashes,
		"next_free_slot": nextFree,
	})
}

func (s *EdgeServer) handleOBChangeDiffV69(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Approved obResourceBlockV69 `json:"approved"`
		Proposed obResourceBlockV69 `json:"proposed"`
	}
	if !candidateJSONBody(w, r, 65536, &req) {
		return
	}
	docJSON(w, http.StatusOK, computeOBChangeDiffV69(req.Approved, req.Proposed))
}
