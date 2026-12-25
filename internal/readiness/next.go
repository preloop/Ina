package readiness

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// Next uses the same assessments as the detailed report and adds the
// unresolved scope decisions. No worksheet state is changed.
func Next(in *Input) string {
	_, g := assess(in)
	g.scopeWork(in)
	var b strings.Builder
	o := in.Objective
	fmt.Fprintf(&b, "# What next for %s?\n\nFirst-party SOC 2 readiness · %s\n\n", esc(in.Service.Name), objective(o))
	b.WriteString("This private plan covers the scope and records you declared. Ina did not inspect source systems or test controls. Agree scope with an independent CPA before relying on a sample plan.\n\n")
	b.WriteString("## What an independent examination still needs\n\n")
	b.WriteString("- **Type I** — A system description and management assertion for a specific date. Show how each control was designed and put in place at that date. The practitioner evaluates the description and design.\n")
	b.WriteString("- **Type II** — A description and assertion for the period, plus evidence that controls operated throughout it. Retain complete source populations, dated samples, changes and exceptions for independent testing. A single snapshot cannot show operation over a period.\n")
	if o.Type == PointInTime {
		b.WriteString("\nThis worksheet covers a date only. Choose a review period and record the recurring reviews to assess period gaps.\n")
	} else if o.PeriodEnd > o.AsOf {
		b.WriteString("\nThe period extends beyond this worksheet. Later operation is unknown.\n")
	}
	b.WriteString("\n## Owner tasks by due date\n\n")
	tasks := slices.Clone(g.followup)
	for _, t := range in.Tasks {
		if !t.Done {
			tasks = append(tasks, t)
		}
	}
	// Preserve the worksheet's missing due dates instead of inventing one.
	slices.SortStableFunc(tasks, func(a, b Task) int { return cmp.Compare(a.Due, b.Due) })
	if len(tasks) == 0 {
		b.WriteString("No open tasks recorded or suggested.\n")
	}
	for _, t := range tasks {
		due := "due " + t.Due
		if t.Due == "" {
			due = "due date missing"
		} else if t.Due < o.AsOf {
			due += " (overdue)"
		}
		fmt.Fprintf(&b, "- %s · %s · %s\n", due, known(t.Owner), esc(t.Title))
	}
	g.write(&b, o)
	return b.String()
}

func (g *gaps) scopeWork(in *Input) {
	due := in.Objective.AsOf
	add := func(owner, work string) {
		g.other = append(g.other, esc(work)+".")
		g.suggest(owner, due, work)
	}
	s := in.Scope
	var missing []string
	for _, f := range []label{{in.Service.Boundary, "boundary"}, {s.Commitments, "commitments"}, {s.DataFlow, "data flow"}, {s.People, "people"}, {s.Procedures, "procedures"}, {s.Assumptions, "assumptions"}} {
		if f.key == "" {
			missing = append(missing, f.title)
		}
	}
	if len(missing) > 0 {
		add("", "Complete the system description for "+strings.Join(missing, ", "))
	}
	for _, p := range parties {
		if !slices.ContainsFunc(s.Responsibilities, func(r Responsibility) bool { return r.Party == p }) {
			add("", "Review shared responsibilities for the "+p)
		}
	}
	for _, v := range in.Vendors {
		if v.Method == "" || v.Boundary == "" {
			add(v.Owner, "Clarify subservice treatment and boundaries for "+v.Name)
		}
	}
	undecided := len(crosswalk) - len(in.Applicability)
	if undecided > 0 {
		add("", fmt.Sprintf("Review applicability for %d undecided catalog controls in the workbook", undecided))
	}
	for _, d := range in.Applicability {
		if d.Decision == "include" && d.ControlID == "" {
			add("", "Link "+d.CatalogID+" to a worksheet control")
		}
	}
	for _, c := range in.OptionalCategories {
		if !hasCategory(in.Controls, c) {
			g.suggest("", due, "Identify controls for "+title(categories, c))
		}
	}
	if len(g.owners) > 0 {
		g.suggest("", due, "Assign the missing owners listed below")
	}
	for _, c := range in.Controls {
		if c.Design.Document == "" || c.Design.Approved == "" || c.Design.Approved > due || (in.Objective.Type == ReviewPeriod && c.Design.Approved > in.Objective.PeriodStart) {
			g.suggest(c.Owner, due, "Document the design and approval history for "+c.ID)
		}
		if in.Objective.Type == ReviewPeriod && !slices.ContainsFunc(c.Evidence, func(e Evidence) bool { return e.operating() && in.Objective.outside(e.Date) == "" }) {
			g.suggest(c.Owner, due, "Locate dated operating records or document the gap for "+c.ID)
		}
	}
}
