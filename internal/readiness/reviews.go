package readiness

import (
	"fmt"
	"strings"
	"time"
)

// Review is a recurring reconciliation of one source population.
type Review struct {
	Activity string   `json:"activity"`
	Owner    string   `json:"owner"`
	Cadence  string   `json:"cadence"`
	Windows  []Window `json:"windows"`
}

// Window describes an inclusive source interval. A missing count differs from zero.
type Window struct {
	Start      string   `json:"start"`
	End        string   `json:"end"`
	Source     string   `json:"source"`
	Population *int     `json:"population"`
	Reconciled bool     `json:"reconciled"`
	Target     *int     `json:"target"`
	Samples    []string `json:"samples"`
	Reviewed   string   `json:"reviewed"`
}

var streams = []label{
	{"joiners", "Joiner access"}, {"leavers", "Leaver access"},
	{"changes", "Change approvals"}, {"training", "Training"},
	{"incidents", "Incidents"}, {"restores", "Restores"}, {"suppliers", "Supplier oversight"},
}

var months = map[string]int{"monthly": 1, "quarterly": 3, "annually": 12}

func (in *Input) validateReviews(v *validator) {
	v.count("reviews", len(in.Reviews))
	seen := map[string]bool{}
	for i, r := range in.Reviews {
		p := fmt.Sprintf("reviews[%d].", i)
		if title(streams, r.Activity) == "" || seen[r.Activity] {
			v.fail(p+"activity", "unknown or repeated activity")
		}
		seen[r.Activity] = true
		v.text(p+"owner", r.Owner, false)
		if months[r.Cadence] == 0 {
			v.fail(p+"cadence", "must be monthly, quarterly or annually")
		}
		v.count(p+"windows", len(r.Windows))
		if v.err == nil && in.Objective.Type == ReviewPeriod && len(r.expected(in.Objective)) > maxItems {
			v.fail(p+"cadence", "more than 200 expected windows")
		}
		for j, w := range r.Windows {
			q := fmt.Sprintf("%swindows[%d].", p, j)
			v.date(q+"start", w.Start, true)
			v.date(q+"end", w.End, true)
			if w.End < w.Start {
				v.fail(q+"end", "must be on or after start")
			}
			v.date(q+"reviewed", w.Reviewed, false)
			v.text(q+"source", w.Source, false)
			if w.Population != nil && *w.Population < 0 {
				v.fail(q+"population", "cannot be negative")
			}
			if w.Target != nil && *w.Target < 1 {
				v.fail(q+"target", "must be positive")
			}
			v.count(q+"samples", len(w.Samples))
			for k, ref := range w.Samples {
				v.text(fmt.Sprintf("%ssamples[%d]", q, k), ref, true)
			}
		}
	}
}

type interval struct{ start, end string }

// expected clips calendar windows to the objective, including partial months.
func (r Review) expected(o Objective) []interval {
	start, _ := time.Parse(dateForm, o.PeriodStart)
	end, _ := time.Parse(dateForm, o.PeriodEnd)
	step := months[r.Cadence]
	var spans []interval
	for !start.After(end) && len(spans) <= maxItems {
		month := int(start.Month()) - 1
		next := time.Date(start.Year(), time.Month(month-month%step+step+1), 1, 0, 0, 0, 0, time.UTC)
		last := next.AddDate(0, 0, -1)
		if last.After(end) {
			last = end
		}
		spans = append(spans, interval{start.Format(dateForm), last.Format(dateForm)})
		start = next
	}
	return spans
}

func (g *gaps) suggest(owner, due, action string) {
	if owner == "" {
		owner = "Service owner (proposed)"
	}
	g.followup = append(g.followup, Task{Owner: owner, Title: action, Due: due})
}

func writeReviews(b *strings.Builder, g *gaps, in *Input) {
	b.WriteString("\n## Recurring evidence and population coverage\n\n")
	o := in.Objective
	if o.Type != ReviewPeriod {
		b.WriteString("No period selected. Recurring operation and source populations were not assessed.\n")
		return
	}
	b.WriteString("First-party counts and sample references only. Source completeness and sample selection were not independently checked. Each review is due at window end.\n")
	byActivity := map[string]Review{}
	for _, r := range in.Reviews {
		byActivity[r.Activity] = r
	}
	for _, s := range streams {
		r, ok := byActivity[s.key]
		if !ok {
			fmt.Fprintf(b, "\n- %s — unknown cadence and coverage\n", s.title)
			g.coverage = append(g.coverage, s.title+" has no review schedule.")
			g.suggest("", o.AsOf, "Set an owner, cadence and source for "+s.title)
			continue
		}
		fmt.Fprintf(b, "\n### %s · %s · %s\n\n", s.title, r.Cadence, owner(g, "Review", s.title, r.Owner))
		if r.Owner == "" {
			g.suggest("", o.AsOf, "Assign a review owner for "+s.title)
		}
		r.writeWindows(b, g, o, s.title)
	}
}

func (r Review) writeWindows(b *strings.Builder, g *gaps, o Objective, name string) {
	// Index all submissions first so a repeated sample cannot count even in
	// the first interval. A source may legitimately span several intervals.
	frequency := map[string]int{}
	for _, w := range r.Windows {
		for _, id := range w.Samples {
			frequency[id]++
		}
	}
	matched := make([]bool, len(r.Windows))
	for _, span := range r.expected(o) {
		var rows []Window
		for i, w := range r.Windows {
			if w.Start >= span.start && w.Start <= span.end {
				matched[i] = true
				rows = append(rows, w)
			}
		}
		fmt.Fprintf(b, "- %s to %s — ", span.start, span.end)
		var issues []string
		switch len(rows) {
		case 0:
			issues = []string{"unknown coverage", "missing window"}
			if span.end <= o.AsOf {
				issues = append(issues, "missed review")
			} else {
				issues = append(issues, "not yet due")
			}
		case 1:
			issues = rows[0].issues(span, o.AsOf, frequency)
		default:
			issues = []string{"unknown coverage", "duplicate windows"}
		}
		if len(issues) > 0 {
			reason := strings.Join(issues, ", ")
			b.WriteString(reason + "\n")
			g.coverage = append(g.coverage, fmt.Sprintf("%s ending %s — %s.", name, span.end, reason))
			g.suggest(r.Owner, span.end, fmt.Sprintf("Reconcile %s for %s to %s (%s)", name, span.start, span.end, reason))
		} else if *rows[0].Population == 0 {
			b.WriteString("no activity\n")
		} else {
			b.WriteString("review recorded\n")
		}
		for _, w := range rows {
			w.write(b)
		}
	}
	for i, w := range r.Windows {
		if !matched[i] {
			b.WriteString("- Outside expected windows\n")
			w.write(b)
			g.coverage = append(g.coverage, name+" has a source starting outside the period on "+w.Start+".")
			g.suggest(r.Owner, o.AsOf, "Check out-of-period source for "+name+" starting "+w.Start)
		}
	}
}

func (w Window) target() int {
	if w.Target != nil {
		return *w.Target
	}
	if w.Population != nil {
		return *w.Population
	}
	return 0
}

func (w Window) issues(span interval, asOf string, frequency map[string]int) []string {
	var issues []string
	if w.Start != span.start || w.End != span.end {
		issues = append(issues, "partial or overlapping period")
	}
	if w.Population == nil || w.Source == "" || !w.Reconciled {
		issues = append(issues, "unknown population")
	}
	switch {
	case w.Reviewed == "" || w.Reviewed > asOf:
		if w.Reviewed != "" {
			issues = append(issues, "future evidence")
		}
		if span.end <= asOf {
			issues = append(issues, "missed review")
		} else {
			issues = append(issues, "not yet due")
		}
	case w.Reviewed < span.end:
		issues = append(issues, "review before window end")
	case w.Reviewed > span.end:
		issues = append(issues, "late evidence")
	}
	unique := map[string]bool{}
	duplicate := false
	for _, ref := range w.Samples {
		if frequency[ref] > 1 {
			duplicate = true
		}
		unique[ref] = true
	}
	if duplicate {
		issues = append(issues, "duplicate sample")
	}
	if w.Population != nil && (w.target() > *w.Population || len(unique) > *w.Population) {
		issues = append(issues, "sample or target exceeds population")
	}
	if len(unique) < w.target() {
		issues = append(issues, "partial sample")
	}
	if len(issues) > 0 {
		issues = append([]string{"unknown coverage"}, issues...)
	}
	return issues
}

func (w Window) write(b *strings.Builder) {
	count, target := "unknown", "unknown"
	if w.Population != nil {
		count = fmt.Sprint(*w.Population)
	}
	if w.Target != nil || w.Population != nil {
		target = fmt.Sprint(w.target())
	}
	fmt.Fprintf(b, "  - Source %s · %s to %s · population %s · reconciled %t · target %s · reviewed %s\n", known(w.Source), w.Start, w.End, count, w.Reconciled, target, known(w.Reviewed))
	if len(w.Samples) > 0 {
		fmt.Fprintf(b, "  - Submitted samples (%d) — %s\n", len(w.Samples), esc(strings.Join(w.Samples, ", ")))
	}
}
