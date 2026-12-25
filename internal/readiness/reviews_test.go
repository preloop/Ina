package readiness

import (
	"slices"
	"strings"
	"testing"
)

func TestRecurringDemo(t *testing.T) {
	got := render(t, Demo)
	for _, want := range []string{
		"2026-02-01 to 2026-02-28 — unknown coverage, missing window, missed review",
		"2026-03-01 to 2026-03-31 — no activity",
		"2026-04-01 to 2026-04-30 — unknown coverage, unknown population",
		"2026-05-01 to 2026-05-31 — unknown coverage, partial sample",
		"2026-06-01 to 2026-06-30 — unknown coverage, late evidence",
		"Identity lead · Reconcile Leaver access for 2026-01-01 to 2026-03-31 (unknown coverage, duplicate sample, partial sample) · due 2026-03-31",
		"Training · annually · People lead", "Change approvals · quarterly", "Incidents · quarterly", "Restores · quarterly", "Supplier oversight · annually",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s", want)
		}
	}
}

func TestCalendarWindows(t *testing.T) {
	o := Objective{PeriodStart: "2023-12-30", PeriodEnd: "2024-03-15"}
	for cadence, want := range map[string][]interval{
		"monthly":   {{"2023-12-30", "2023-12-31"}, {"2024-01-01", "2024-01-31"}, {"2024-02-01", "2024-02-29"}, {"2024-03-01", "2024-03-15"}},
		"quarterly": {{"2023-12-30", "2023-12-31"}, {"2024-01-01", "2024-03-15"}},
		"annually":  {{"2023-12-30", "2023-12-31"}, {"2024-01-01", "2024-03-15"}},
	} {
		if got := (Review{Cadence: cadence}).expected(o); !slices.Equal(got, want) {
			t.Errorf("%s: %v", cadence, got)
		}
	}
}

func TestZeroNeedsFullDatedSource(t *testing.T) {
	zero := 0
	o := Objective{Type: ReviewPeriod, PeriodStart: "2026-01-01", PeriodEnd: "2026-01-31", AsOf: "2026-02-01"}
	w := Window{Start: o.PeriodStart, End: o.PeriodEnd, Population: &zero, Reconciled: true, Source: "LOG", Reviewed: o.PeriodEnd}
	for reason, edit := range map[string]func(*Review){
		"no activity":            func(*Review) {},
		"unknown population":     func(r *Review) { r.Windows[0].Population = nil },
		"unknown coverage":       func(r *Review) { r.Windows[0].Source = "" },
		"duplicate windows":      func(r *Review) { r.Windows = append(r.Windows, w) },
		"future evidence":        func(r *Review) { r.Windows[0].Reviewed = "2026-02-02" },
		"missed review":          func(r *Review) { r.Windows[0].Reviewed = "" },
		"review before":          func(r *Review) { r.Windows[0].Reviewed = "2026-01-30" },
		"partial or overlapping": func(r *Review) { r.Windows[0].Start = "2026-01-02" },
		"exceeds population":     func(r *Review) { r.Windows[0].Samples = []string{"event"} },
		"Outside expected":       func(r *Review) { r.Windows[0].Start = "2025-12-31" },
	} {
		r := Review{Owner: "Ops", Cadence: "monthly", Windows: []Window{w}}
		edit(&r)
		var b strings.Builder
		var g gaps
		r.writeWindows(&b, &g, o, "Incidents")
		if !strings.Contains(b.String(), reason) || (reason == "no activity") != strings.Contains(b.String(), "no activity") || (reason == "no activity") != (len(g.followup) == 0) {
			t.Errorf("%s: %s", reason, b.String())
		}
	}
}

func TestAbsentScheduleAndUnfinishedPeriod(t *testing.T) {
	got := render(t, demo(t, func(in *Input) {
		in.Reviews = in.Reviews[:1]
		in.Objective.AsOf = "2026-01-31"
		in.Reviews[0].Windows = in.Reviews[0].Windows[:1]
	}))
	if strings.Contains(got, "missed review") || !strings.Contains(got, "not yet due") || !strings.Contains(got, "Training — unknown cadence") || !strings.Contains(got, "Set an owner, cadence and source for Training · due 2026-01-31") {
		t.Error("wrong cutoff or omitted stream")
	}
}

func TestReviewValidation(t *testing.T) {
	for _, edit := range []func(*Input){
		func(in *Input) { in.Reviews[0].Cadence = "other" },
		func(in *Input) { in.Reviews[0].Activity = "other" },
		func(in *Input) { in.Reviews[1] = in.Reviews[0] },
		func(in *Input) { in.Reviews[0].Windows[0].End = "2025-12-31" },
		func(in *Input) { *in.Reviews[0].Windows[0].Population = -1 },
		func(in *Input) { in.Reviews[0].Windows[0].Samples[0] = "https" + "://example.invalid" },
		func(in *Input) { in.Objective.PeriodEnd = "9999-12-31" },
		func(in *Input) { in.Controls[0].Evidence[0].Kind = "other" },
	} {
		if _, err := Parse(demo(t, edit)); err == nil {
			t.Fatal("invalid review accepted")
		}
	}
}

func TestHumanConfirmationIsExplicitAndPoliciesNeverShowOperation(t *testing.T) {
	for _, kind := range []string{"policy", "interview"} {
		for _, confirmed := range []bool{false, true} {
			got := render(t, demo(t, func(in *Input) {
				c := &in.Controls[1]
				c.Design.HumanConfirmed = false
				c.Evidence = []Evidence{{Kind: kind, Description: "Recorded", Date: "2026-02-01", HumanConfirmed: confirmed}}
			}))
			missing := strings.Contains(got, "Control CH-1: the design is documented but there is no dated operating evidence")
			if missing != (kind == "policy" || !confirmed) || strings.Contains(got, "Control CH-1: "+kind+" dated") == confirmed || !strings.Contains(got, "Control CH-1: design needs human confirmation") {
				t.Errorf("wrong confirmation handling for %s %t", kind, confirmed)
			}
		}
	}
}
