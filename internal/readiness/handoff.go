package readiness

import (
	"fmt"
	"slices"
	"strings"
)

const handoffNotice = "First-party SOC 2 readiness only. This index covers declared metadata. Names, narratives and raw records are withheld. No independent examination or source verification occurred. Request originals through an approved channel.\n\n"

// Handoff builds an allowlisted snapshot. Parse here so callers cannot bypass
// the enum, date and reference checks by constructing an Input themselves.
func Handoff(data []byte) (map[string]string, error) {
	in, err := Parse(data)
	if err != nil {
		return nil, err
	}
	public, _ := redact(in)
	var changes, exceptions, populations strings.Builder
	var g gaps
	writeChanges(&changes, public)
	writeExceptions(&exceptions, public, &g)
	writeReviews(&populations, &g, public)
	intro := handoffNotice + "Objective · " + objective(in.Objective) + "\n"
	return map[string]string{
		"workbook.md":       handoffNotice + Workbook(public),
		"change-history.md": intro + changes.String(),
		"exceptions.md":     intro + exceptions.String(),
		"populations.md":    intro + populations.String(),
		"evidence-index.md": intro + evidenceIndex(public),
	}, nil
}

// Assign aliases in worksheet order. Within a package the same reference
// connects a sample, evidence item, change or exception without disclosing it.
type aliases map[string]string

func (a aliases) id(prefix, value string) string {
	if value == "" {
		return ""
	}
	if _, ok := a[value]; !ok {
		a[value] = fmt.Sprintf("%s-%03d", prefix, len(a)+1)
	}
	return a[value]
}

func withheld(value string) string {
	if value == "" {
		return ""
	}
	return "recorded (redacted)"
}

func redact(in *Input) (*Input, []aliases) {
	roles, controls, refs := aliases{}, aliases{}, aliases{}
	s := in.Scope
	out := &Input{
		Service:   Service{Name: "Service-001", Boundary: withheld(in.Service.Boundary)},
		Objective: in.Objective, OptionalCategories: in.OptionalCategories, Organization: withheld(in.Organization),
		Scope: Scope{Delivery: s.Delivery, DataClasses: s.DataClasses, Excluded: s.Excluded, Commitments: withheld(s.Commitments), DataFlow: withheld(s.DataFlow), People: withheld(s.People), Procedures: withheld(s.Procedures), Assumptions: withheld(s.Assumptions)},
	}
	for _, r := range s.Responsibilities {
		out.Scope.Responsibilities = append(out.Scope.Responsibilities, Responsibility{Party: r.Party, Activity: r.Activity, Detail: withheld(r.Detail)})
	}
	for i, x := range in.Systems {
		out.Systems = append(out.Systems, System{Name: fmt.Sprintf("System-%03d", i+1), Kind: x.Kind, Owner: roles.id("Role", x.Owner), Description: withheld(x.Description)})
	}
	for i, x := range in.Vendors {
		out.Vendors = append(out.Vendors, Vendor{Name: fmt.Sprintf("Provider-%03d", i+1), Service: withheld(x.Service), Method: x.Method, Owner: roles.id("Role", x.Owner), Boundary: withheld(x.Boundary)})
	}
	for _, c := range in.Controls {
		item := Control{ID: controls.id("Item", c.ID), Category: c.Category, Area: c.Area, Owner: roles.id("Role", c.Owner),
			Design: Design{Document: refs.id("Ref", c.Design.Document), Approved: c.Design.Approved, HumanConfirmed: c.Design.HumanConfirmed}}
		for _, e := range c.Evidence {
			item.Evidence = append(item.Evidence, Evidence{Date: e.Date, Kind: e.Kind, Reference: refs.id("Ref", e.Reference), HumanConfirmed: e.HumanConfirmed})
		}
		out.Controls = append(out.Controls, item)
	}
	for _, d := range in.Applicability {
		out.Applicability = append(out.Applicability, Decision{CatalogID: d.CatalogID, Decision: d.Decision, ControlID: controls[d.ControlID], Reason: withheld(d.Reason)})
	}
	for _, r := range in.Reviews {
		review := Review{Activity: r.Activity, Owner: roles.id("Role", r.Owner), Cadence: r.Cadence}
		for _, w := range r.Windows {
			row := Window{Start: w.Start, End: w.End, Reviewed: w.Reviewed, Source: refs.id("Ref", w.Source), Population: w.Population, Target: w.Target, Reconciled: w.Reconciled}
			for _, ref := range w.Samples {
				row.Samples = append(row.Samples, refs.id("Ref", ref))
			}
			review.Windows = append(review.Windows, row)
		}
		out.Reviews = append(out.Reviews, review)
	}
	for _, c := range in.Changes {
		out.Changes = append(out.Changes, Change{Date: c.Date, Kind: c.Kind, ControlID: controls[c.ControlID], Reference: refs.id("Ref", c.Reference), Detail: withheld(c.Detail)})
	}
	for _, x := range in.Exceptions {
		out.Exceptions = append(out.Exceptions, Exception{ControlID: controls[x.ControlID], Reference: refs.id("Ref", x.Reference), Reason: withheld(x.Reason), Approver: roles.id("Role", x.Approver), Granted: x.Granted, Expires: x.Expires})
	}
	return out, []aliases{controls, roles, refs}
}

// Keep this key in the private worksheet only. Roles and evidence can repeat.
func writeKey(b *strings.Builder, in *Input) {
	_, groups := redact(in)
	b.WriteString("\n## Private package lookup\n\nKeep this key with this worksheet revision. Never send it with the ZIP. System and provider numbers follow input order.\n")
	for _, group := range groups {
		var rows []string
		for local, id := range group {
			rows = append(rows, "- "+id+" — "+esc(local)+"\n")
		}
		slices.Sort(rows)
		b.WriteString("\n")
		b.WriteString(strings.Join(rows, ""))
	}
}

func evidenceIndex(in *Input) string {
	var b strings.Builder
	var g gaps
	b.WriteString("\n## Evidence index\n\n")
	if len(in.Controls) == 0 {
		b.WriteString("No worksheet controls recorded. Evidence unknown.\n")
	}
	for _, c := range in.Controls {
		c.Description = title(areas, c.Area)
		for i, e := range c.Evidence {
			c.Evidence[i].Description = "record"
			if e.Reference == "" {
				c.Evidence[i].Reference = "missing reference"
			}
		}
		control(&b, &g, in.Objective, c)
	}
	section(&b, "Missing owners", g.owners)
	section(&b, "Design and operating evidence gaps", g.design)
	section(&b, "Out-of-period records", g.period)
	return b.String()
}
