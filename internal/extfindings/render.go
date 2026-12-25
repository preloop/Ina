package extfindings

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"ina.sh/ina/internal/engagement"
)

const day = "2006-01-02"

// ErrNothing is returned when no signed delivery exists to describe.
var ErrNothing = errors.New("no signed delivery is recorded, so there are no independent results to describe")

// CheckTime refuses a view dated before the latest history entry.
func (s *State) CheckTime(now time.Time) error {
	last := s.Auth.Entries[len(s.Auth.Entries)-1].At
	if n := len(s.entries); n > 0 && s.entries[n-1].At > last {
		last = s.entries[n-1].At
	}
	if engagement.Stamp(now) < last {
		return errors.New("the requested time is before the latest history entry")
	}
	return nil
}

func (s *State) retest(t *Tracked, now time.Time) string {
	switch {
	case t.settled():
		return "Not pending"
	case t.Retest == "":
		return "Not scheduled"
	case t.Retest < now.UTC().Format(day):
		return "Overdue since " + t.Retest
	case !s.Auth.Covered(t.Retest, t.Retest, t.targets...):
		return t.Retest + ", authorization missing"
	}
	return t.Retest
}

// List is the private working view. It includes provider text.
func (s *State) List(now time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Private findings for %s as of %s\n", s.Auth.Record.ID, engagement.Stamp(now))
	for _, d := range s.Deliveries {
		fmt.Fprintf(&b, "\n%s  signed delivery, %s, tested %s to %s, %d finding(s)\n    Method: %s\n",
			d.ID, d.Format, d.TestedFrom, d.TestedTo, d.Findings, d.Methodology.Standard)
		for _, n := range d.Limitations {
			fmt.Fprintf(&b, "    Limitation stated by the provider: %s\n", n)
		}
		for _, n := range d.Notes {
			fmt.Fprintf(&b, "    Note: %s\n", n)
		}
	}
	if len(s.Deliveries) == 0 {
		b.WriteString("\nNo signed delivery is recorded. Results are unknown.\n")
	}
	for _, t := range s.Findings {
		owner, due := t.Owner, t.Due
		if owner == "" {
			owner = "unassigned"
		}
		if due == "" {
			due = "none"
		}
		fmt.Fprintf(&b, "\n%s  (reference %d) %s\n    %s | %s | target %s\n", t.ID, t.Number, t.Title, t.Status(), t.Severity, t.Target)
		if t.Basis != "" {
			fmt.Fprintf(&b, "    Severity %s\n", t.Basis)
		}
		fmt.Fprintf(&b, "    Remediation owner: %s, due %s | Retest: %s\n", owner, due, s.retest(t, now))
		if t.Dispute != "" {
			fmt.Fprintf(&b, "    Disputed by the owner: %s\n", t.Dispute)
		}
		for _, d := range t.Decisions {
			fmt.Fprintf(&b, "    Signed decision %s: %s. %s\n", d.SignedAt, d.Outcome, d.Reason)
		}
	}
	return b.String()
}

// facts are the approved words, dates and totals that may leave the workspace.
type facts struct {
	provider, scope, exclusions, methods, dates, coverage string
	digests, limits                                       []string
	counts                                                map[string]map[string]int
}

func (s *State) facts() (facts, error) {
	if len(s.Deliveries) == 0 {
		return facts{}, ErrNothing
	}
	r := s.Auth.Record
	f := facts{provider: "Name withheld. No permission to name the provider is recorded",
		scope: engagement.Escape(r.BuyerWording.Scope), exclusions: engagement.Escape(r.BuyerWording.Exclusions),
		counts: map[string]map[string]int{}}
	if r.Provider.NamingPermission != "" {
		f.provider = engagement.Escape(r.Provider.Organization)
	}
	var methods, dates, covered []string
	incomplete, uncovered, stated := 0, 0, 0
	for _, d := range s.Deliveries {
		if m := engagement.Escape(d.Methodology.Standard); !slices.Contains(methods, m) {
			methods = append(methods, m)
		}
		dates = append(dates, d.TestedFrom+" through "+d.TestedTo)
		for _, id := range d.Covered {
			if !slices.Contains(covered, id) {
				covered = append(covered, id)
			}
		}
		f.digests = append(f.digests, fmt.Sprintf("Delivery %s, SHA-256 `%s`", d.ID, d.ReportSHA256))
		stated += len(d.Limitations)
		if len(d.Notes) > 0 {
			incomplete++
		}
		if !s.Auth.Covered(d.TestedFrom, d.TestedTo) {
			uncovered++
		}
	}
	slices.Sort(dates)
	f.methods, f.dates = strings.Join(methods, "; "), strings.Join(slices.Compact(dates), "; ")
	inScope := 0
	for _, t := range r.Scope {
		if slices.Contains(covered, t.ID) {
			inScope++
		}
	}
	f.coverage = fmt.Sprintf("%d of %d targets in the current scope", inScope, len(r.Scope))
	if missing := len(r.Scope) - inScope; missing > 0 {
		f.limits = append(f.limits, fmt.Sprintf("%d target(s) in scope have no delivered result. Their state is unknown.", missing))
	}
	f.limits = append(f.limits, fmt.Sprintf("The provider stated %d limitation(s) in its signed deliveries. Ask the owner for their text.", stated))
	if incomplete > 0 {
		f.limits = append(f.limits, fmt.Sprintf("%d delivery(s) carried import notes, such as incomplete tool runs or undecided results. Ask the owner for them.", incomplete))
	}
	if uncovered > 0 {
		f.limits = append(f.limits, fmt.Sprintf("The authorization for %d delivery(s) was later revoked for the testing dates.", uncovered))
	}
	for _, t := range s.Findings {
		if f.counts[t.Severity] == nil {
			f.counts[t.Severity] = map[string]int{}
		}
		f.counts[t.Severity][t.Status()]++
	}
	return f, nil
}

func (f facts) table(b *strings.Builder) {
	b.WriteString("| Severity | " + strings.Join(Statuses, " | ") + " | Total |\n| --- |" +
		strings.Repeat(" ---: |", len(Statuses)+1) + "\n")
	totals := make([]int, len(Statuses)+1)
	row := func(name string, cells []int) {
		b.WriteString("| " + name + " |")
		for _, n := range cells {
			fmt.Fprintf(b, " %d |", n)
		}
		b.WriteString("\n")
	}
	for _, severity := range Severities {
		cells := make([]int, len(Statuses)+1)
		for i, status := range Statuses {
			n := f.counts[severity][status]
			cells[i] = n
			cells[len(Statuses)] += n
			totals[i] += n
			totals[len(Statuses)] += n
		}
		row(strings.ToUpper(severity[:1])+severity[1:], cells)
	}
	row("All", totals)
}

func (f facts) about(b *strings.Builder) {
	fmt.Fprintf(b, `| Item | Recorded |
| --- | --- |
| Provider | %s |
| Scope | %s |
| Outside the scope | %s |
| Testing dates | %s |
| Method named by the provider | %s |
| Coverage | %s |
`, f.provider, f.scope, f.exclusions, f.dates, f.methods, f.coverage)
}

func bullets(b *strings.Builder, items []string) {
	for _, item := range items {
		b.WriteString("- " + item + "\n")
	}
}

// label marks demo output as synthetic.
func label(synthetic bool, rest string) string {
	if synthetic {
		return "**Synthetic example · " + rest + "**"
	}
	return "**" + rest + "**"
}

// Disclosure is a per-finding view for a recipient under confidentiality
// terms. It carries no provider prose, target, location, role or reason.
func (s *State) Disclosure(now time.Time, synthetic bool) (string, error) {
	f, err := s.facts()
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, `# Redacted disclosure of independent findings

%s

The owner prepared this copy as of %s from deliveries the provider signed.
The provider has not signed this document. First-party checks are not included.

`, label(synthetic, "Independent findings, restated by the owner · Draft for approval"), now.UTC().Format(day))
	f.about(&b)
	b.WriteString("\n## Findings\n\n")
	if len(s.Findings) == 0 {
		b.WriteString("The deliveries reported no findings. That is not evidence that no weakness exists.\n")
	} else {
		b.WriteString("| Reference | Severity | Status | Retest | Last retest | Reviewer's last signed decision |\n| ---: | --- | --- | --- | --- | --- |\n")
		words := map[string]string{"": "None", Closed: "Closed after retest", StillOpen: "Still open after retest",
			Upheld: "Dispute rejected", Withdrawn: "Withdrawn by the reviewer"}
		for _, t := range s.Findings {
			last, decision := t.LastRetest, words[t.LastOutcome]
			if last == "" {
				last = "None"
			}
			if n := len(t.Decisions); n > 0 {
				decision += ", " + t.Decisions[n-1].SignedAt[:10]
			}
			fmt.Fprintf(&b, "| %d | %s | %s | %s | %s | %s |\n", t.Number, t.Severity, t.Status(),
				s.retest(t, now), last, decision)
		}
	}
	b.WriteString("\n## Withheld\n\nTitles, descriptions, affected targets and locations, recommendations,\nevidence references, remediation owners and dispute reasons are withheld.\nA disputed finding stays unresolved until the reviewer signs a decision.\n\n## Limits\n\n")
	bullets(&b, f.limits)
	b.WriteString("- Results describe the tested targets on the testing dates only.\n- Ina checked signatures, dates and digests. It did not repeat any test.\n\n## Confirm with the provider\n\n")
	bullets(&b, f.digests)
	return b.String(), nil
}

// BuyerSummary gives totals only.
func (s *State) BuyerSummary(now time.Time, synthetic bool) (string, error) {
	f, err := s.facts()
	if err != nil {
		return "", err
	}
	var scheduled, overdue, closed, failed, none int
	for _, t := range s.Findings {
		if t.LastOutcome == Closed {
			closed++
			continue
		}
		if t.settled() {
			continue
		}
		if t.LastRetest != "" {
			failed++
		}
		switch {
		case t.Retest == "" || t.Retest >= now.UTC().Format(day) && !s.Auth.Covered(t.Retest, t.Retest, t.targets...):
			none++
		case t.Retest < now.UTC().Format(day):
			overdue++
		default:
			scheduled++
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, `# Buyer summary of an independent security assessment

%s

The service owner prepared this summary as of %s. An outside provider did
the testing and signed the deliveries behind the counts. The provider has not
signed this summary. Ina ran no test and results from Ina's own checks are not
included.

## What was assessed

`, label(synthetic, "Independent results, summarized by the owner · Draft for approval"), now.UTC().Format(day))
	f.about(&b)
	b.WriteString("\n## Findings by severity and status\n\n")
	f.table(&b)
	fmt.Fprintf(&b, `
Closed means the provider's reviewer signed a decision after a retest.
Withdrawn means the reviewer signed a retraction. Every other status is
unresolved, including findings the owner disputes.

## Retest state

| Item | Count |
| --- | ---: |
| Closed on a signed retest decision | %d |
| Retested and still unresolved | %d |
| Unresolved with a retest scheduled | %d |
| Unresolved with a retest overdue | %d |
| Unresolved with no authorized retest date | %d |

## Limits

`, closed, failed, scheduled, overdue, none)
	bullets(&b, f.limits)
	b.WriteString(`- Results cover the tested targets on the testing dates. Later changes and
  anything outside the scope are unknown.
- A count of zero does not show that no weakness exists.
- This is not a certification, a SOC 2 examination or a CPA opinion.
- Ina verified signatures, dates and digests. It did not repeat any test or
  confirm the provider's qualifications.

## Confirm with the provider

Ask the provider to confirm these deliveries through contact details you
obtain yourself.

`)
	bullets(&b, f.digests)
	return b.String(), nil
}
