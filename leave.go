package main

// Leave: your balance today and what it grows into by terminal leave. Leave
// accrues 2.5 days a month; on 1 October anything over 60 days is lost
// (special leave accrual aside), so the projection applies that cap and
// warns before it bites.

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	leavePerMonth = 2.5
	leaveCap      = 60.0
)

type leaveView struct {
	Set        bool
	Balance    string // projected balance today, "62.5"
	Read       string // the LES reading it comes from, "63.5"
	AsOf       string // "Aug 31, 2026"
	Planned    string // ordinary leave still planned before terminal leave
	AtTerminal string // projected balance the day terminal leave starts, after planned leave
	Forfeit    string // days lost at an upcoming 1 October cap, "" if none
	TermDays   int    // terminal leave days in the plan (start through the day before retirement)
	Spare      string // left at retirement after that terminal leave: sell it or use it
	Short      string // days the balance falls short of the planned terminal leave
}

func fmtDays(d float64) string {
	return strconv.FormatFloat(d, 'f', -1, 64)
}

// halfDay rounds to the half day, like the LES.
func halfDay(d float64) float64 {
	if d < 0 {
		return -halfDay(-d)
	}
	return float64(int(d*2+0.5)) / 2
}

// parseLeaveDays accepts "42", "42.5", or "" (unset).
func parseLeaveDays(s string) (float64, bool, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false, nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < -30 || v > 200 {
		return 0, false, fmt.Errorf("leave balance must be a number of days, like 42.5")
	}
	return v, true, nil
}

type leaveLedger struct {
	Today      float64 // balance on the day "now"
	AtTerminal float64 // balance the day terminal leave starts, after planned leave
	Final      float64 // balance after the last day of service
	Forfeit    float64 // days lost at 1 October caps after "now"
}

// runLeaveLedger walks day by day from the day after asOf through lastDay
// (the day before retirement). It follows the LES: each month's 2.5 days are
// credited on its last day, so a month-end balance includes that month. On
// 1 October anything over 60 days is lost, before October earns anything.
// Planned ordinary leave is charged the day terminal leave starts, and from
// then on every calendar day is charged, weekends and holidays included,
// while the month-end accrual continues through retirement. A zero
// termStart means no terminal leave is planned.
func runLeaveLedger(balance float64, asOf, termStart, lastDay, now time.Time, planned float64) leaveLedger {
	asOf, lastDay, now = localDay(asOf), localDay(lastDay), localDay(now)
	if !termStart.IsZero() {
		termStart = localDay(termStart)
	}
	var r leaveLedger
	bal := balance
	r.Today, r.AtTerminal = bal, bal
	for d := asOf.AddDate(0, 0, 1); !d.After(lastDay); d = d.AddDate(0, 0, 1) {
		if d.Month() == time.October && d.Day() == 1 && bal > leaveCap {
			if d.After(now) {
				r.Forfeit += bal - leaveCap
			}
			bal = leaveCap
		}
		if !termStart.IsZero() {
			if d.Equal(termStart) {
				bal -= planned
				r.AtTerminal = bal
			}
			if !d.Before(termStart) {
				bal--
			}
		}
		if d.AddDate(0, 0, 1).Day() == 1 {
			bal += leavePerMonth
		}
		if d.Equal(now) {
			r.Today = bal
		}
	}
	if now.After(lastDay) {
		r.Today = bal
	}
	r.Final = bal
	return r
}

// buildLeaveView projects the LES balance to today, to the first day of
// terminal leave, and to retirement. Terminal leave runs from terminalStart
// through the day before the retirement date.
func buildLeaveView(st State, terminalStart string) leaveView {
	s := st.Settings
	if !s.LeaveSet {
		return leaveView{}
	}
	now := localDay(time.Now())
	asOf, err := parseDay(s.LeaveAsOf)
	if err != nil {
		asOf = now
	}
	v := leaveView{Set: true, Read: fmtDays(s.LeaveDays), AsOf: asOf.Format("Jan 2, 2006")}
	if s.LeavePlanned > 0 {
		v.Planned = fmtDays(s.LeavePlanned)
	}
	rd, rErr := parseDay(s.RetirementDate)
	ts, tErr := parseDay(terminalStart)
	if rErr != nil {
		v.Balance = fmtDays(halfDay(runLeaveLedger(s.LeaveDays, asOf, time.Time{}, now, now, 0).Today))
		return v
	}
	if tErr != nil || !ts.After(asOf) || !ts.Before(rd) {
		ts = time.Time{}
	}
	led := runLeaveLedger(s.LeaveDays, asOf, ts, rd.AddDate(0, 0, -1), now, s.LeavePlanned)
	v.Balance = fmtDays(halfDay(led.Today))
	if led.Forfeit > 0 {
		v.Forfeit = fmtDays(halfDay(led.Forfeit))
	}
	if !ts.IsZero() {
		v.TermDays = daysBetween(ts, rd)
		v.AtTerminal = fmtDays(halfDay(led.AtTerminal))
		if led.Final >= 0 {
			v.Spare = fmtDays(halfDay(led.Final))
		} else {
			v.Short = fmtDays(halfDay(-led.Final))
		}
	}
	return v
}

func leaveDigest(st State) string {
	if !st.Settings.LeaveSet {
		return "Leave balance: not entered\n"
	}
	out := fmt.Sprintf("Leave balance: %s days as of %s (LES reading)", fmtDays(st.Settings.LeaveDays), st.Settings.LeaveAsOf)
	if st.Settings.LeavePlanned > 0 {
		out += fmt.Sprintf("; %s days of ordinary leave planned before terminal leave", fmtDays(st.Settings.LeavePlanned))
	}
	return out + "\n"
}

func leaveTool() map[string]any {
	return tool("set_leave_balance", "Set the soldier's leave balance in days, as shown on the LES.", []string{"days"},
		map[string]any{"days": prop("string", "e.g. 42.5"), "as_of": prop("string", "YYYY-MM-DD, default today")})
}

func toolLeave(st *State, in map[string]any) string {
	v, ok, err := parseLeaveDays(toolStr(in, "days"))
	if err != nil || !ok {
		return "error: days must be a number like 42.5"
	}
	asOf := toolStr(in, "as_of")
	if _, err := parseDay(asOf); err != nil {
		asOf = time.Now().Format("2006-01-02")
	}
	st.Settings.LeaveDays, st.Settings.LeaveSet, st.Settings.LeaveAsOf = v, true, asOf
	return fmt.Sprintf("leave balance set to %s days as of %s", fmtDays(v), asOf)
}
