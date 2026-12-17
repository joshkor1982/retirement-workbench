package main

// SkillBridge: the DoD program that lets you train or intern with a civilian
// employer during your last 180 days of service. This tab finds programs,
// tracks leads, walks the approval packet, and drafts the request
// memorandum as a PDF.
//
// The official catalog (skillbridge.mil) sits behind a bot check, so the app
// opens it for you rather than reading it. Requirements differ by
// installation; every checklist item says to confirm with your Career Skills
// Program (CSP) office.

import (
	"bytes"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

type SBLead struct {
	ID       int    `json:"id"`
	Company  string `json:"company"`
	Program  string `json:"program"`
	Location string `json:"location"`
	URL      string `json:"url"`
	Status   string `json:"status"` // found | contacted | applied | accepted | approved
	Notes    string `json:"notes"`
	Added    string `json:"added"`
}

// SBPlan is the program you are applying for; it fills the memo.
type SBPlan struct {
	Company   string `json:"company"`
	Program   string `json:"program"`
	Location  string `json:"location"`
	Start     string `json:"start"` // YYYY-MM-DD
	End       string `json:"end"`
	Depart    string `json:"depart,omitempty"`     // the day you sign out of your unit
	PTDYDays  int    `json:"ptdy_days,omitempty"`  // permissive TDY after signing out
	LeavePlan int    `json:"leave_plan,omitempty"` // terminal leave days you plan to burn
	ClearDays int    `json:"clear_days,omitempty"` // business days of installation clearing before sign-out
	Hours     string `json:"hours"`
	Duties    string `json:"duties"`
	POC       string `json:"poc"` // partner point of contact: name, email, phone
	Unit      string `json:"unit"`
	Address   string `json:"address"`
	Office    string `json:"office"` // office symbol
	Commander string `json:"commander"`
	Rank      string `json:"rank"` // your rank, for the signature block
	Contact   string `json:"contact"`
}

var sbFlow = []string{"found", "contacted", "applied", "accepted", "approved"}

var sbChecklist = []parItem{
	{Key: "sb-eligible", Title: "Confirm You Are Eligible",
		Detail: "SkillBridge runs in your last 180 days of service. Ask your installation CSP office about local rules, flags, and deadlines before you commit to a partner."},
	{Key: "sb-partner", Title: "Partner Is an Authorized SkillBridge Organization",
		Detail: "Find the company on skillbridge.mil. Programs outside the official list cannot be approved."},
	{Key: "sb-stp", Title: "Retirement Date Correct in IPPS-A",
		Detail: "The CSP absence pulls your date from the Soldier Talent Profile, and the 180 day window is computed from it. If it is wrong, fix it with a PAR first."},
	{Key: "sb-2648", Title: "DD Form 2648 (Pre-Separation Counseling) Complete",
		Detail: "Most offices will not start a SkillBridge packet until counseling is on file, and the completed Capstone is a required upload on the CSP PAR."},
	{Key: "sb-brief", Title: "Mandatory CSP Briefing Attended",
		Detail: "An installation requirement before the packet moves. Book it through the TAP or CSP office."},
	{Key: "sb-accept", Title: "Letter of Acceptance From the Partner",
		Detail: "On company letterhead, naming you, the program, the dates, and the location."},
	{Key: "sb-plan", Title: "Training Plan",
		Detail: "What you will learn, the schedule and hours, and who supervises you. The partner usually provides it."},
	{Key: "sb-memo", Title: "Request Memorandum",
		Detail: "Fill in Your Program below, then download the memo, sign it, and add it to the packet."},
	{Key: "sb-leave", Title: "Leave, PTDY, and Clearing Planned Around the Dates",
		Detail: "Your SkillBridge dates, PTDY, terminal leave, and clearing must not overlap in ways your unit cannot support."},
	{Key: "sb-command", Title: "Commander Concurrence and Approval Authority",
		Detail: "Approval is strictly tied to rank and program length: CAT I (E-1 to E-5) up to 120 days, the first field grade commander. CAT II (E-6, E-7, WO1 to CW3, O-1 to O-3) up to 90 days, the first O-6. CAT III (E-8, E-9, CW4, CW5, O-4 and up) up to 60 days, the first General Officer.", Optional: false},
	{Key: "sb-par", Title: "CSP PAR Submitted in IPPS-A",
		Detail: "Create a Personnel Action Request: action Admin Records Corrections, reason Other, type CSP. The More Information section needs the program type, dates, location, your CAT, in person or virtual, and the timeline from CSP start until terminal leave starts.",
		Sub:    []string{"Upload: CSP cover sheet", "Upload: Soldier Participation memo (IMCOM Form 45)", "Upload: commander's verification application", "Upload: acceptance letter", "Upload: approved retirement memo", "Upload: DD 2648 Capstone", "Individual internship only: SJA legal review memo", "Submit to your installation's UDL (user distribution list)"}},
	{Key: "sb-agreement", Title: "Participation Agreement Signed",
		Detail: "Any agreement or acknowledgment your installation requires, signed by you and, where required, the partner. An individual internship (one not on the approved Army list) also needs the SJA legal review memo attached.", Optional: true},
	{Key: "sb-paid", Title: "Administrative Absence (PAID) Submitted",
		Detail: "After the packet is approved: in IPPS-A, entry type Absences, absence type 05 Administrative, reason Career Skill Pg, begin and end on the program dates. Attach the approved CSP packet and your updated DD 93, SGLV, and PRR. Required when the program is more than 50 miles from your duty station, and remote counts; within 50 miles you are present for duty."},
	{Key: "sb-submit", Title: "Packet Submitted and Approval Tracked",
		Detail: "Turn in the packet as your CSP office directs, and follow it weekly until you have signed approval."},
	{Key: "sb-outcome", Title: "Outcome Reported at Conclusion",
		Detail: "At the end of the program, tell the approval authority and TAP how it went: the job offer or placement. This closes out the CSP record."},
}

type sbView struct {
	Plan          SBPlan
	PlanSuggested bool // the plan below is a suggestion, not saved yet
	Days          int  // to start; -1 unknown
	Length        int  // program days
	WindowOpen    string
	Cat           string // rank group: I, II, III
	MaxDays       int    // allowed program length for the rank group
	Authority     string // who approves at that rank group
	Timeline      []sbMilestone
	Warnings      []string
}

// sbCategory maps a rank to its CSP rank group: the allowed program length
// and the approval authority are strictly tied to it. Unknown ranks get the
// most senior (most restrictive) group.
func sbCategory(rank string) (cat string, maxDays int, authority string) {
	r := strings.ToUpper(strings.TrimSpace(rank))
	cat1 := map[string]bool{"PVT": true, "PV2": true, "PFC": true, "SPC": true, "CPL": true, "SGT": true,
		"E-1": true, "E-2": true, "E-3": true, "E-4": true, "E-5": true}
	cat2 := map[string]bool{"SSG": true, "SFC": true, "WO1": true, "CW2": true, "CW3": true,
		"2LT": true, "1LT": true, "CPT": true, "E-6": true, "E-7": true, "O-1": true, "O-2": true, "O-3": true}
	switch {
	case cat1[r]:
		return "I", 120, "the first field grade commander (O-4 or O-5)"
	case cat2[r]:
		return "II", 90, "the first O-6 commander in the chain"
	default:
		return "III", 60, "the first General Officer"
	}
}

// sbSuggest works the program dates back from the day you leave: the
// program ends the day before you sign out (the saved departure date when
// set, else PTDY plus planned terminal leave back from retirement, else
// banked leave back from retirement), runs the full allowed length for the
// rank group, and never starts before the 180 day window opens.
func sbSuggest(st State, maxDays int) (start, end, depart time.Time, ok bool) {
	rd, err := parseDay(st.Settings.RetirementDate)
	if err != nil {
		return start, end, depart, false
	}
	p := st.SkillBridge
	switch {
	case p != nil && p.Depart != "":
		if d, err := parseDay(p.Depart); err == nil {
			depart = d
		}
	case p != nil && p.PTDYDays+p.LeavePlan > 0:
		depart = rd.AddDate(0, 0, -(p.PTDYDays + p.LeavePlan))
	}
	if depart.IsZero() {
		depart = rd.AddDate(0, 0, -int(st.Settings.LeaveDays))
	}
	end = depart.AddDate(0, 0, -1)
	if p != nil && p.ClearDays > 0 {
		first, _ := clearingWindow(depart, p.ClearDays)
		end = first.AddDate(0, 0, -1)
	}
	start = end.AddDate(0, 0, -(maxDays - 1))
	if open := rd.AddDate(0, 0, -180); start.Before(open) {
		start = open
	}
	return start, end, depart, true
}

// prevBusiness returns the latest weekday on or before d. Weekends only;
// federal holidays are not modeled.
func prevBusiness(d time.Time) time.Time {
	for d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
		d = d.AddDate(0, 0, -1)
	}
	return d
}

// clearingWindow returns the first and last day of n business days of
// installation clearing that finish before the sign-out day.
func clearingWindow(depart time.Time, n int) (first, last time.Time) {
	last = prevBusiness(depart.AddDate(0, 0, -1))
	first = last
	for i := 1; i < n; i++ {
		first = prevBusiness(first.AddDate(0, 0, -1))
	}
	return first, last
}

type sbMilestone struct {
	Due   time.Time
	Start time.Time // nonzero = a date range, not a point
	Past  bool
	Title string
	Notes string
}

// sbTimeline derives the dated CSP milestones from the retirement date, the
// banked leave, and the program dates (the saved plan's when set, else the
// suggestion). The lead times and packet mechanics come from the
// installation CSP briefing: confirm each one with your CSP office.
func sbTimeline(st State) []sbMilestone {
	rd, err := parseDay(st.Settings.RetirementDate)
	if err != nil {
		return nil
	}
	apply, program, rank := "Apply to your SkillBridge program", "SkillBridge program", ""
	if st.SkillBridge != nil {
		if c := strings.TrimSpace(st.SkillBridge.Company); c != "" {
			apply, program = "Apply to "+c+" SkillBridge", "SkillBridge at "+c
		}
		rank = st.SkillBridge.Rank
	}
	cat, maxDays, authority := sbCategory(rank)
	start, end, depart, _ := sbSuggest(st, maxDays)
	ptdy, leavePlan, clear := 0, 0, 0
	if st.SkillBridge != nil {
		if s, err := parseDay(st.SkillBridge.Start); err == nil {
			start = s
		}
		if e, err := parseDay(st.SkillBridge.End); err == nil {
			end = e
		}
		ptdy, leavePlan, clear = st.SkillBridge.PTDYDays, st.SkillBridge.LeavePlan, st.SkillBridge.ClearDays
	}
	at := func(d time.Time, title, notes string) sbMilestone {
		return sbMilestone{Due: d, Title: title, Notes: notes}
	}
	ms := []sbMilestone{
		at(rd.AddDate(0, 0, -365), "Start TAP and get DD 2648 going",
			"Pre-separation counseling must begin by the one year mark, and the completed Capstone DD 2648 is a required upload on the CSP packet."),
		at(rd.AddDate(0, 0, -358), "Verify your retirement date in IPPS-A",
			"The CSP absence pulls your date from the Soldier Talent Profile. If it is wrong there, fix it with a PAR before the packet moves."),
		at(rd.AddDate(0, 0, -300), "Submit your retirement request",
			"The approved retirement memo is the first required upload on the CSP PAR."),
		at(start.AddDate(0, 0, -120), apply,
			"Apply early and name your "+fmt.Sprint(maxDays)+" day window. The acceptance letter gates the rest of the packet."),
		at(start.AddDate(0, 0, -100), "Attend the mandatory CSP briefing",
			"Installation requirement before the packet moves. Book it through the TAP or CSP office."),
		at(start.AddDate(0, 0, -75), "Acceptance letter in hand",
			"On company letterhead: your name, the program, the dates, the location."),
		at(start.AddDate(0, 0, -70), "Update DD 93, SGLV, and PRR",
			"All three attach to the administrative absence request alongside the approved packet."),
		at(start.AddDate(0, 0, -60), "Submit the CSP PAR in IPPS-A",
			"Action Admin Records Corrections, reason Other, type CSP. Upload the cover sheet, IMCOM Form 45, the commander verification, the acceptance letter, the approved retirement memo, and DD 2648, then submit to your installation's UDL. A CAT "+cat+" program needs "+authority+", so give the approval that runway."),
		at(rd.AddDate(0, 0, -180), "CSP window opens",
			"The hard start rule: a program cannot start earlier than 180 days before your retirement date."),
		at(start.AddDate(0, 0, -30), "Submit the administrative absence (PAID)",
			"Absence type 05 Administrative, reason Career Skill Pg, begin and end on the program dates. Required when the program runs more than 50 miles from your duty station, and remote counts."),
		{Due: end, Start: start, Title: program,
			Notes: fmt.Sprintf("%d days on full pay and allowances. The program must finish before clearing and sign-out.", daysBetween(start, end)+1)},
	}
	if clear > 0 {
		first, last := clearingWindow(depart, clear)
		ms = append(ms, sbMilestone{Due: last, Start: first, Title: "Clear the installation",
			Notes: fmt.Sprintf("%d business days of final out-processing before you sign out. Weekends are skipped; holidays are not counted, so pad if one lands in the window.", clear)})
	}
	if ptdy > 0 || leavePlan > 0 {
		ms = append(ms,
			at(depart, "Sign out: report the outcome, start PTDY",
				fmt.Sprintf("Tell the approval authority and TAP how the program ended, including the job offer. %d days of PTDY run from here.", ptdy)),
			at(depart.AddDate(0, 0, ptdy), "Terminal leave starts",
				fmt.Sprintf("%d days of terminal leave, through to retirement.", leavePlan)))
	} else {
		ms = append(ms, at(depart, "Report the outcome, start terminal leave",
			"Tell the approval authority and TAP how it ended, including the job offer. Terminal leave runs from here to retirement."))
	}
	sort.SliceStable(ms, func(i, j int) bool { return ms[i].Due.Before(ms[j].Due) })
	today := localDay(time.Now())
	for i := range ms {
		ms[i].Past = ms[i].Due.Before(today)
	}
	return ms
}

func buildSBView(st State) sbView {
	v := sbView{Days: -1}
	if st.SkillBridge != nil {
		v.Plan = *st.SkillBridge
	}
	v.Cat, v.MaxDays, v.Authority = sbCategory(v.Plan.Rank)
	if strings.TrimSpace(v.Plan.Company) == "" && strings.TrimSpace(v.Plan.Start) == "" {
		// Nothing saved yet: suggest dates. The program is yours to choose.
		if s, e, _, ok := sbSuggest(st, v.MaxDays); ok {
			v.PlanSuggested = true
			v.Plan.Start = s.Format("2006-01-02")
			v.Plan.End = e.Format("2006-01-02")
		}
	}
	start, sErr := parseDay(v.Plan.Start)
	end, eErr := parseDay(v.Plan.End)
	if sErr == nil {
		v.Days = daysBetween(localDay(time.Now()), start)
	}
	if sErr == nil && eErr == nil {
		v.Length = daysBetween(start, end) + 1
		if v.Length > 180 {
			v.Warnings = append(v.Warnings, fmt.Sprintf("The program runs %d days. SkillBridge allows up to 180.", v.Length))
		} else if v.Length > v.MaxDays {
			v.Warnings = append(v.Warnings, fmt.Sprintf("The program runs %d days, but your rank group (CAT %s) allows %d and %s approves.", v.Length, v.Cat, v.MaxDays, v.Authority))
		}
		if !end.After(start) {
			v.Warnings = append(v.Warnings, "The end date is not after the start date.")
		}
	}
	if rd, err := parseDay(st.Settings.RetirementDate); err == nil {
		open := rd.AddDate(0, 0, -180)
		v.WindowOpen = open.Format("Jan 2, 2006")
		if sErr == nil && start.Before(open) {
			v.Warnings = append(v.Warnings, "The start date is more than 180 days before your retirement date ("+v.WindowOpen+" is the earliest).")
		}
		if eErr == nil && end.After(rd) {
			v.Warnings = append(v.Warnings, "The program ends after your retirement date.")
		}
		if sErr == nil && eErr == nil && v.Length > 0 && v.Length < v.MaxDays && start.Equal(open) {
			v.Warnings = append(v.Warnings, fmt.Sprintf("Only %d of your %d allowed days fit: the window opens %s and the program must end %s. Signing out later is the only way to get more.", v.Length, v.MaxDays, open.Format("Jan 2, 2006"), end.Format("Jan 2, 2006")))
		}
		if d, err := parseDay(v.Plan.Depart); err == nil {
			if eErr == nil && !end.Before(d) {
				v.Warnings = append(v.Warnings, "The program ends on or after the day you sign out ("+d.Format("Jan 2, 2006")+").")
			}
			if v.Plan.ClearDays > 0 && eErr == nil {
				if first, _ := clearingWindow(d, v.Plan.ClearDays); !end.Before(first) {
					v.Warnings = append(v.Warnings, fmt.Sprintf("The program overlaps clearing: %d business days of clearing start %s, so the program must end %s.", v.Plan.ClearDays, first.Format("Jan 2, 2006"), first.AddDate(0, 0, -1).Format("Jan 2, 2006")))
				}
			}
			if n := v.Plan.PTDYDays + v.Plan.LeavePlan; n > 0 {
				coveredEnd := d.AddDate(0, 0, n-1)
				if gap := daysBetween(coveredEnd, rd.AddDate(0, 0, -1)); gap > 0 {
					v.Warnings = append(v.Warnings, fmt.Sprintf(
						"Signing out %s with %d PTDY and %d terminal leave days covers you through %s, %d days short of retirement. You need %d leave days to sign out that day, or sign out on %s.",
						d.Format("Jan 2, 2006"), v.Plan.PTDYDays, v.Plan.LeavePlan, coveredEnd.Format("Jan 2, 2006"),
						gap, v.Plan.LeavePlan+gap, d.AddDate(0, 0, gap).Format("Jan 2, 2006")))
				} else if gap < 0 {
					v.Warnings = append(v.Warnings, fmt.Sprintf(
						"Signing out %s with %d PTDY and %d terminal leave days runs %d days past your retirement date.",
						d.Format("Jan 2, 2006"), v.Plan.PTDYDays, v.Plan.LeavePlan, -gap))
				}
			}
		} else if eErr == nil && st.Settings.LeaveDays > 0 && v.Plan.PTDYDays+v.Plan.LeavePlan == 0 {
			tl := rd.AddDate(0, 0, -int(st.Settings.LeaveDays))
			if end.After(tl.AddDate(0, 0, -1)) {
				v.Warnings = append(v.Warnings, fmt.Sprintf("The program ends after %s, but your %d banked leave days put terminal leave there.", tl.AddDate(0, 0, -1).Format("Jan 2, 2006"), int(st.Settings.LeaveDays)))
			}
		}
	}
	v.Timeline = sbTimeline(st)
	return v
}

// sbTimelineSeed replaces the SkillBridge rows on the master Timeline with
// the current milestone dates, so pressing it again after a date change is
// safe.
func (s *Server) sbTimelineSeed(w http.ResponseWriter, r *http.Request) {
	_ = s.store.mutate(func(st *State) {
		kept := st.Todos[:0]
		for _, t := range st.Todos {
			if t.Phase != sbPhase {
				kept = append(kept, t)
			}
		}
		st.Todos = kept
		for _, m := range sbTimeline(*st) {
			td := Todo{ID: st.id(), Title: m.Title, Notes: m.Notes,
				Due: m.Due.Format("2006-01-02"), Source: "timeline", Phase: sbPhase}
			if !m.Start.IsZero() {
				td.Start = m.Start.Format("2006-01-02")
			}
			st.Todos = append(st.Todos, td)
		}
	})
	flash(w, "ok", "The SkillBridge milestones are on your Timeline.")
	http.Redirect(w, r, "/skillbridge#timeline", http.StatusSeeOther)
}

const sbPhase = "SkillBridge · CSP"

func sbLinkRows(jq jobQuery) []jobLinkRow {
	e := url.QueryEscape
	q := strings.TrimSpace("SkillBridge " + jq.Q)
	official := []jobLink{
		{"SkillBridge Opportunities", "https://skillbridge.mil/opportunities.htm", "official catalog"},
		{"SkillBridge Locations Map", "https://skillbridge.mil/locations.htm", "official"},
		{"Hiring Our Heroes Fellowships", "https://www.hiringourheroes.org/career-services/fellowships/", "12-week corporate fellowship"},
		{"Army Career Skills Program", "https://home.army.mil/imcom/index.php/customers/career-skills-program", "Army's SkillBridge"},
	}
	rows := []jobLinkRow{{"Official programs", official}}
	if jq.Q == "" {
		return rows
	}
	loc := firstNonEmpty(jq.Zip, jq.Where)
	var boards []jobLink
	if jq.Mode == "remote" {
		boards = []jobLink{
			{"LinkedIn", "https://www.linkedin.com/jobs/search/?keywords=" + e(q) + "&location=United%20States&f_WT=2", ""},
			{"Indeed", "https://www.indeed.com/jobs?q=" + e(q) + "&l=Remote", ""},
			{"Google Jobs", "https://www.google.com/search?ibp=htl;jobs&q=" + e("remote "+q), ""},
		}
	} else if loc == "" {
		boards = []jobLink{
			{"LinkedIn", "https://www.linkedin.com/jobs/search/?keywords=" + e(q) + "&location=United%20States", ""},
			{"Indeed", "https://www.indeed.com/jobs?q=" + e(q) + "&l=United+States", ""},
			{"Google Jobs", "https://www.google.com/search?ibp=htl;jobs&q=" + e(q), ""},
		}
	} else {
		r := fmt.Sprint(jq.Radius)
		boards = []jobLink{
			{"LinkedIn", "https://www.linkedin.com/jobs/search/?keywords=" + e(q) + "&location=" + e(loc) + "&distance=" + r, ""},
			{"Indeed", "https://www.indeed.com/jobs?q=" + e(q) + "&l=" + e(loc) + "&radius=" + r, ""},
			{"Google Jobs", "https://www.google.com/search?ibp=htl;jobs&q=" + e(q+" near "+loc), ""},
		}
	}
	return append(rows, jobLinkRow{`Job boards: "` + q + `"`, boards})
}

func (s *Server) skillbridge(w http.ResponseWriter, r *http.Request) {
	st := s.store.snapshot()
	qv := r.URL.Query()
	jq := parseJobQuery(qv.Get("q"), qv.Get("zip"), qv.Get("radius"), qv.Get("mode"), "")
	var res jobResults
	if jq.Q != "" {
		sq := jq
		sq.Q = "SkillBridge " + jq.Q
		res = searchJobs(st.Settings, &sq)
	}
	s.page(w, "skillbridge", map[string]any{
		"SB": buildSBView(st), "JQ": jq, "Radii": []int{10, 25, 50, 100},
		"LinkRows": sbLinkRows(jq), "Hits": res.Hits, "Errs": res.Errs,
		"Leads": st.SBLeads, "Checklist": parCards(sbChecklist, st.PARDone, &parView{}),
		"HaveSearch": st.Settings.USAJobsKey != "" || (st.Settings.AdzunaID != "" && st.Settings.AdzunaKey != ""),
	})
}

func (s *Server) sbPlanSave(w http.ResponseWriter, r *http.Request) {
	f := func(k string) string { return strings.TrimSpace(r.FormValue(k)) }
	n := func(k string) int { v, _ := strconv.Atoi(f(k)); return max(v, 0) }
	p := SBPlan{Company: f("company"), Program: f("program"), Location: f("location"), Start: f("start"), End: f("end"),
		Depart: f("depart"), PTDYDays: n("ptdy_days"), LeavePlan: n("leave_plan"), ClearDays: n("clear_days"),
		Hours: f("hours"), Duties: f("duties"), POC: f("poc"), Unit: f("unit"), Address: f("address"),
		Office: f("office"), Commander: f("commander"), Rank: f("rank"), Contact: f("contact")}
	for _, d := range []string{p.Start, p.End, p.Depart} {
		if _, err := parseDay(d); d != "" && err != nil {
			flash(w, "err", "Use the date pickers for the dates.")
			http.Redirect(w, r, "/skillbridge#program", http.StatusSeeOther)
			return
		}
	}
	_ = s.store.mutate(func(st *State) { st.SkillBridge = &p })
	flash(w, "ok", "Program saved.")
	http.Redirect(w, r, "/skillbridge#program", http.StatusSeeOther)
}

func (s *Server) sbLeadAdd(w http.ResponseWriter, r *http.Request) {
	company := strings.TrimSpace(r.FormValue("company"))
	if company == "" {
		flash(w, "err", "Give the lead a company name.")
	} else {
		_ = s.store.mutate(func(st *State) {
			st.SBLeads = append(st.SBLeads, SBLead{ID: st.id(), Company: company,
				Program: strings.TrimSpace(r.FormValue("program")), Location: strings.TrimSpace(r.FormValue("location")),
				URL: strings.TrimSpace(r.FormValue("url")), Notes: strings.TrimSpace(r.FormValue("notes")),
				Status: "found", Added: time.Now().Format("2006-01-02")})
		})
		flash(w, "ok", "Tracking "+company+".")
	}
	http.Redirect(w, r, "/skillbridge#leads", http.StatusSeeOther)
}

func (s *Server) sbLeadAdvance(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	_ = s.store.mutate(func(st *State) {
		for i := range st.SBLeads {
			if st.SBLeads[i].ID != id {
				continue
			}
			for n, v := range sbFlow {
				if v == st.SBLeads[i].Status && n < len(sbFlow)-1 {
					st.SBLeads[i].Status = sbFlow[n+1]
					break
				}
			}
		}
	})
	http.Redirect(w, r, "/skillbridge#leads", http.StatusSeeOther)
}

func (s *Server) sbLeadDelete(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	_ = s.store.mutate(func(st *State) {
		st.SBLeads = deleteByID(st.SBLeads, id, func(l SBLead) int { return l.ID })
	})
	http.Redirect(w, r, "/skillbridge#leads", http.StatusSeeOther)
}

// sbMemoData fills the memo template.
func (s *Server) sbMemoData() map[string]any {
	st := s.store.snapshot()
	v := buildSBView(st)
	day := func(d string) string {
		if t, err := parseDay(d); err == nil {
			return t.Format("2 January 2006")
		}
		return "____________"
	}
	blank := func(x, alt string) string {
		if strings.TrimSpace(x) == "" {
			return alt
		}
		return x
	}
	p := v.Plan
	return map[string]any{
		"P": p, "Name": blank(st.Settings.Name, "YOUR NAME"),
		"NameUpper": strings.ToUpper(stripRank(blank(st.Settings.Name, "Your Name"), p.Rank)),
		"Branch":    blank(st.Settings.Branch, "Army"),
		"Today":     time.Now().Format("2 January 2006"),
		"Start":     day(p.Start), "End": day(p.End), "Length": v.Length,
		"Retire":  day(st.Settings.RetirementDate),
		"Company": blank(p.Company, "____________"), "Program": blank(p.Program, "____________"),
		"Location": blank(p.Location, "____________"), "Unit": blank(p.Unit, "____________"),
		"Commander": blank(p.Commander, "Commander, "+blank(p.Unit, "____________")),
		"Office":    blank(p.Office, "OFFICE SYMBOL"),
	}
}

func (s *Server) sbMemoPrint(w http.ResponseWriter, r *http.Request) {
	data := s.sbMemoData()
	data["Manual"] = r.URL.Query().Get("manual") == "1"
	var buf bytes.Buffer
	if err := s.tmpl.ExecuteTemplate(&buf, "sb_memo.html", data); err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = buf.WriteTo(w)
}

func (s *Server) sbMemoPDF(w http.ResponseWriter, r *http.Request) {
	pdf, err := printToPDF(r.Context(), "http://"+r.Host+"/skillbridge/memo")
	if err != nil {
		http.Redirect(w, r, "/skillbridge/memo?manual=1", http.StatusSeeOther)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `attachment; filename="SkillBridge_Request_Memo.pdf"`)
	_, _ = w.Write(pdf)
}

// stripRank drops a leading rank from a name ("SFC John Doe" with rank SFC),
// so the signature block does not print the rank twice.
func stripRank(name, rank string) string {
	if rank != "" && len(name) > len(rank) && strings.EqualFold(name[:len(rank)], rank) && name[len(rank)] == ' ' {
		return strings.TrimSpace(name[len(rank):])
	}
	return name
}
