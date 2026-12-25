package readiness

import (
	"fmt"
	"strings"
	"time"
)

const notice = "Private first-party working document. It restates what the input file declares and lists the " +
	"gaps visible in it. Nothing here was verified, and it is not an audit, an attestation or a " +
	"conclusion about meeting any standard. Review it before sharing; it describes internal " +
	"systems, owners and vendors."

type gaps struct {
	owners, design, period, coverage, overdue, other []string
	followup                                         []Task
}

// Render writes the report as Markdown. The same input always produces the
// same bytes.
func Render(in *Input) string {
	body, g := assess(in)
	var b strings.Builder
	b.WriteString(body)
	if len(g.followup) > 0 {
		b.WriteString("\n## Suggested owner tasks\n\n")
		for _, t := range g.followup {
			fmt.Fprintf(&b, "- %s · %s · due %s\n", esc(t.Owner), esc(t.Title), t.Due)
		}
	}
	g.write(&b, in.Objective)
	writeKey(&b, in)
	return b.String()
}

func assess(in *Input) (string, gaps) {
	var b strings.Builder
	var g gaps
	o := in.Objective
	review := o.Type == ReviewPeriod

	fmt.Fprintf(&b, "# SOC 2 readiness worksheet: %s\n\n%s\n\n", esc(in.Service.Name), notice)

	b.WriteString("## Scope\n\n")
	if in.Organization != "" {
		fmt.Fprintf(&b, "- Organization: %s\n", esc(in.Organization))
	}
	fmt.Fprintf(&b, "- Service: %s\n", esc(in.Service.Name))
	if in.Service.Boundary == "" {
		b.WriteString("- Boundary: not described\n")
		g.other = append(g.other, "The service boundary is not described.")
	} else {
		fmt.Fprintf(&b, "- Boundary: %s\n", esc(in.Service.Boundary))
	}
	if review {
		fmt.Fprintf(&b, "- Objective: review period %s to %s, described as of %s. "+
			"Controls need a documented design and dated operating evidence inside the period.\n",
			o.PeriodStart, o.PeriodEnd, o.AsOf)
	} else {
		fmt.Fprintf(&b, "- Objective: point in time, as of %s. Controls need a documented design; "+
			"operating evidence is listed for context only.\n", o.AsOf)
	}
	b.WriteString("- Categories: Security (baseline)")
	for _, c := range in.OptionalCategories {
		fmt.Fprintf(&b, ", %s (optional)", title(categories, c))
		if !hasCategory(in.Controls, c) {
			g.other = append(g.other, fmt.Sprintf("Optional category %s is in scope but no control is recorded for it.", title(categories, c)))
		}
	}
	b.WriteString("\n\n## Systems\n\n")
	if len(in.Systems) == 0 {
		b.WriteString("No systems recorded.\n")
		g.other = append(g.other, "No systems are recorded inside the boundary.")
	}
	for _, s := range in.Systems {
		fmt.Fprintf(&b, "- %s%s. Owner: %s\n", esc(s.Name), dash(s.Description), owner(&g, "System", s.Name, s.Owner))
	}

	b.WriteString("\n## Vendors\n\n")
	if len(in.Vendors) == 0 {
		b.WriteString("No vendors recorded.\n")
	}
	for _, s := range in.Vendors {
		status := "no dated review"
		switch why := o.outside(s.Reviewed); {
		case s.Reviewed == "":
			g.other = append(g.other, fmt.Sprintf("Vendor %s has no dated review.", esc(s.Name)))
		case why != "":
			status = fmt.Sprintf("%s, %s", s.Reviewed, why)
			g.period = append(g.period, fmt.Sprintf("Vendor %s: review dated %s is %s.", esc(s.Name), s.Reviewed, why))
		default:
			status = s.Reviewed
		}
		fmt.Fprintf(&b, "- %s%s. Owner: %s. Review: %s\n", esc(s.Name), dash(s.Service), owner(&g, "Vendor", s.Name, s.Owner), status)
	}

	b.WriteString("\n## Controls\n")
	for _, a := range areas {
		n := 0
		for _, c := range in.Controls {
			if c.Area != a.key {
				continue
			}
			if n == 0 {
				fmt.Fprintf(&b, "\n### %s\n\n", a.title)
			}
			n++
			control(&b, &g, o, c)
		}
		if n == 0 && a.key != "other" {
			fmt.Fprintf(&b, "\n### %s\n\nNo control recorded.\n", a.title)
			g.other = append(g.other, fmt.Sprintf("No control is recorded for %s.", strings.ToLower(a.title)))
		}
	}

	b.WriteString("\n## Tasks\n\n")
	if len(in.Tasks) == 0 {
		b.WriteString("No tasks recorded.\n")
	}
	for _, t := range in.Tasks {
		status := "open, due " + t.Due
		switch {
		case t.Done:
			status = "done"
		case t.Due == "":
			status = "open, no due date"
			g.other = append(g.other, fmt.Sprintf("Task %s has no due date.", esc(t.Title)))
		case t.Due < o.AsOf:
			late := fmt.Sprintf("due %s, %s overdue as of %s", t.Due, days(t.Due, o.AsOf), o.AsOf)
			status = "open, " + late
			g.overdue = append(g.overdue, fmt.Sprintf("Task %s: %s.", esc(t.Title), late))
		}
		who := "not recorded"
		if t.Owner != "" || !t.Done {
			who = owner(&g, "Task", t.Title, t.Owner)
		}
		fmt.Fprintf(&b, "- %s. Owner: %s. Status: %s\n", esc(t.Title), who, status)
	}

	writeReviews(&b, &g, in)
	if len(in.Changes)+len(in.Exceptions) > 0 {
		writeChanges(&b, in)
		writeExceptions(&b, in, &g)
	}
	return b.String(), g
}

func (g gaps) write(b *strings.Builder, o Objective) {
	b.WriteString("\n## Gaps to work on\n")
	section(b, "Missing owners", g.owners)
	section(b, "Design and operating evidence", g.design)
	section(b, "Out-of-period evidence", g.period)
	if o.Type == ReviewPeriod {
		section(b, "Population and review gaps", g.coverage)
	}
	section(b, "Overdue tasks", g.overdue)
	section(b, "Other gaps", g.other)
	b.WriteString("\nAn empty list means the input shows no gap of that kind. It does not mean a control works.\n")
}

func control(b *strings.Builder, g *gaps, o Objective, c Control) {
	name := "Control " + esc(c.ID)
	fmt.Fprintf(b, "- %s: %s (%s)\n", esc(c.ID), esc(c.Description), title(categories, c.Category))
	fmt.Fprintf(b, "  - Owner: %s\n", owner(g, "Control", c.ID, c.Owner))

	designed := c.Design.Document != ""
	doc, approved := esc(c.Design.Document), c.Design.Approved
	switch {
	case !designed:
		b.WriteString("  - Design: not documented\n")
	case approved == "":
		fmt.Fprintf(b, "  - Design: documented in %s, approval undated\n", doc)
		g.design = append(g.design, name+": the design document has no approval date.")
	case approved > o.AsOf:
		fmt.Fprintf(b, "  - Design: documented in %s, approved %s, after the as-of date\n", doc, approved)
		g.period = append(g.period, fmt.Sprintf("%s: design approval dated %s is after the as-of date.", name, approved))
	case o.Type == ReviewPeriod && approved > o.PeriodEnd:
		fmt.Fprintf(b, "  - Design: documented in %s, approved %s, after the review period ended\n", doc, approved)
		g.period = append(g.period, fmt.Sprintf("%s: design approval dated %s is after the review period ended.", name, approved))
	case o.Type == ReviewPeriod && approved > o.PeriodStart:
		fmt.Fprintf(b, "  - Design: documented in %s, approved %s, after the review period started\n", doc, approved)
		g.period = append(g.period, fmt.Sprintf("%s: design approval dated %s does not cover the start of the review period.", name, approved))
	default:
		fmt.Fprintf(b, "  - Design: documented in %s, approved %s\n", doc, approved)
	}

	if designed {
		fmt.Fprintf(b, "  - Policy or procedure — %s\n", confirmation(c.Design.HumanConfirmed))
		if !c.Design.HumanConfirmed {
			g.design = append(g.design, name+": design needs human confirmation.")
			g.suggest(c.Owner, o.AsOf, "Confirm the design for "+c.ID)
		}
	}
	in, outside := 0, 0
	var lines []string
	for _, e := range c.Evidence {
		line := fmt.Sprintf("    - %s %s", e.Date, esc(e.Description))
		if e.Reference != "" {
			line += " (" + esc(e.Reference) + ")"
		}
		if e.Kind == "policy" || e.Kind == "interview" {
			line += " · " + e.Kind + " — " + confirmation(e.HumanConfirmed)
			if !e.HumanConfirmed {
				g.design = append(g.design, fmt.Sprintf("%s: %s dated %s needs human confirmation.", name, e.Kind, e.Date))
				g.suggest(c.Owner, o.AsOf, fmt.Sprintf("Confirm the %s for %s dated %s", e.Kind, c.ID, e.Date))
			}
		}
		if why := o.outside(e.Date); why != "" {
			line += ": " + why
			outside++
			g.period = append(g.period, fmt.Sprintf("%s: evidence dated %s is %s.", name, e.Date, why))
		} else if !e.operating() {
			line += " · context only"
		} else {
			in++
		}
		lines = append(lines, line)
	}
	where := "on or before the as-of date"
	if o.Type == ReviewPeriod {
		where = "inside the review period"
	}
	fmt.Fprintf(b, "  - Operating evidence: %d dated %s %s, %d outside\n", in, plural(in, "record"), where, outside)
	for _, l := range lines {
		b.WriteString(l + "\n")
	}

	needEvidence := o.Type == ReviewPeriod && in == 0
	switch {
	case !designed && needEvidence:
		g.design = append(g.design, name+": no documented design and no dated operating evidence inside the review period.")
	case !designed && in > 0:
		g.design = append(g.design, name+": operating evidence is recorded but the design is not documented.")
	case !designed:
		g.design = append(g.design, name+": the design is not documented.")
	case needEvidence:
		g.design = append(g.design, name+": the design is documented but there is no dated operating evidence inside the review period.")
	}
}

func confirmation(confirmed bool) string {
	if confirmed {
		return "human confirmation recorded"
	}
	return "human confirmation missing"
}

func (e Evidence) operating() bool {
	return e.Kind != "policy" && (e.Kind != "interview" || e.HumanConfirmed)
}

// outside explains why a date falls outside the objective's window, or
// returns "" when it is inside or absent.
func (o Objective) outside(date string) string {
	switch {
	case date == "":
		return ""
	case date > o.AsOf:
		return "dated after the as-of date"
	case o.Type == ReviewPeriod && (date < o.PeriodStart || date > o.PeriodEnd):
		return "outside the review period"
	}
	return ""
}

func hasCategory(cs []Control, key string) bool {
	for _, c := range cs {
		if c.Category == key {
			return true
		}
	}
	return false
}

func owner(g *gaps, kind, name, who string) string {
	if who == "" {
		g.owners = append(g.owners, fmt.Sprintf("%s %s has no owner.", kind, esc(name)))
		return "not recorded"
	}
	return esc(who)
}

func section(b *strings.Builder, heading string, items []string) {
	fmt.Fprintf(b, "\n### %s (%d)\n\n", heading, len(items))
	if len(items) == 0 {
		b.WriteString("None found in the input.\n")
	}
	for _, it := range items {
		b.WriteString("- " + it + "\n")
	}
}

func dash(s string) string {
	if s == "" {
		return ""
	}
	return ": " + esc(strings.TrimRight(s, "."))
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

func days(from, to string) string {
	a, _ := time.Parse(dateForm, from)
	b, _ := time.Parse(dateForm, to)
	n := int(b.Sub(a).Hours() / 24)
	return fmt.Sprintf("%d %s", n, plural(n, "day"))
}

var escaper = strings.NewReplacer(
	`\`, `\\`, "`", "\\`", "*", `\*`, "_", `\_`, "[", `\[`, "]", `\]`,
	"<", `\<`, ">", `\>`, "|", `\|`, "#", `\#`, "&", `\&`, "!", `\!`,
)

// esc keeps input text from being read as Markdown or HTML.
func esc(s string) string { return escaper.Replace(s) }
