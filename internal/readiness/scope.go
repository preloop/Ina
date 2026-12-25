package readiness

import (
	"fmt"
	"slices"
	"strings"

	"ina.sh/ina/internal/catalog"
)

// Scope adds the narrative and the division of work to the service inventory.
type Scope struct {
	Delivery         string           `json:"delivery"`
	DataClasses      []string         `json:"data_classes"`
	Excluded         []string         `json:"excluded"`
	Commitments      string           `json:"commitments"`
	DataFlow         string           `json:"data_flow"`
	People           string           `json:"people"`
	Procedures       string           `json:"procedures"`
	Assumptions      string           `json:"assumptions"`
	Responsibilities []Responsibility `json:"responsibilities"`
}

type Responsibility struct {
	Party    string `json:"party"`
	Activity string `json:"activity"`
	Detail   string `json:"detail"`
}

type Decision struct {
	CatalogID string `json:"catalog_id"`
	Decision  string `json:"decision"`
	Reason    string `json:"reason"`
	ControlID string `json:"control_id"`
}

var parties = []string{"team", "customer", "provider"}
var activities = []string{"access", "changes", "training", "incidents", "recovery", "data", "infrastructure", "oversight"}
var kinds = []string{"api", "application", "database", "storage", "network", "identity", "monitoring", "other"}

func (in *Input) validateScope(v *validator, controls map[string]bool) {
	s := in.Scope
	if !slices.Contains([]string{"", "saas", "managed_service", "self_hosted", "other"}, s.Delivery) {
		v.fail("scope.delivery", "unknown delivery model")
	}
	validateChoices(v, "scope.data_classes", s.DataClasses, []string{"account", "transaction", "personal", "payment", "health", "telemetry", "other"})
	validateChoices(v, "scope.excluded", s.Excluded, []string{"marketing", "office_it", "development", "support", "customer_devices", "payments", "other"})
	v.text("scope.commitments", s.Commitments, false)
	v.text("scope.data_flow", s.DataFlow, false)
	v.text("scope.people", s.People, false)
	v.text("scope.procedures", s.Procedures, false)
	v.text("scope.assumptions", s.Assumptions, false)
	v.count("scope.responsibilities", len(s.Responsibilities))
	for i, r := range s.Responsibilities {
		p := fmt.Sprintf("scope.responsibilities[%d].", i)
		if !slices.Contains(parties, r.Party) {
			v.fail(p+"party", "must be team, customer or provider")
		}
		if !slices.Contains(activities, r.Activity) {
			v.fail(p+"activity", "unknown activity")
		}
		v.text(p+"detail", r.Detail, true)
	}
	for i, x := range in.Systems {
		if x.Kind != "" && !slices.Contains(kinds, x.Kind) {
			v.fail(fmt.Sprintf("systems[%d].kind", i), "unknown component kind")
		}
	}
	for i, x := range in.Vendors {
		p := fmt.Sprintf("vendors[%d].", i)
		if x.Method != "" && !slices.Contains([]string{"inclusive", "carve_out", "not_subservice"}, x.Method) {
			v.fail(p+"method", "must be inclusive, carve_out or not_subservice")
		}
		v.text(p+"boundary", x.Boundary, false)
	}
	cat, err := catalog.Load()
	if err != nil {
		v.fail("catalog", "could not load embedded controls")
		return
	}
	v.count("applicability", len(in.Applicability))
	seen := map[string]bool{}
	for i, d := range in.Applicability {
		p := fmt.Sprintf("applicability[%d].", i)
		if _, ok := cat.Get(d.CatalogID); !ok || seen[d.CatalogID] {
			v.fail(p+"catalog_id", "unknown or repeated catalog control")
		}
		seen[d.CatalogID] = true
		if d.Decision != "include" && d.Decision != "exclude" {
			v.fail(p+"decision", "must be include or exclude")
		}
		v.text(p+"reason", d.Reason, true)
		if d.ControlID != "" && (!controls[d.ControlID] || d.Decision != "include") {
			v.fail(p+"control_id", "must link an included row to a worksheet control")
		}
	}
}

func validateChoices(v *validator, field string, items, choices []string) {
	for i, x := range items {
		if !slices.Contains(choices, x) || slices.Contains(items[:i], x) {
			v.fail(field, "unknown or repeated selection")
			return
		}
	}
}

func known(value string) string {
	if value == "" {
		return "unknown"
	}
	return esc(value)
}

func objective(o Objective) string {
	if o.Type == ReviewPeriod {
		return fmt.Sprintf("%s to %s, as of %s", o.PeriodStart, o.PeriodEnd, o.AsOf)
	}
	return "as of " + o.AsOf
}

// Workbook assembles the editable system description with the selected mappings.
func Workbook(in *Input) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# SOC 2 scope workbook · %s\n\n%s\n\n", objective(in.Objective), notice)
	fmt.Fprintf(&b, "## System description\n\n- Organization and service — %s / %s\n", known(in.Organization), esc(in.Service.Name))
	s := in.Scope
	for _, f := range []label{
		{s.Delivery, "Delivery model"},
		{strings.Join(s.DataClasses, ", "), "Data classes"},
		{strings.Join(s.Excluded, ", "), "Excluded areas"},
		{in.Service.Boundary, "Inside and outside the boundary"},
		{s.Commitments, "Service commitments and requirements"},
		{s.DataFlow, "Data inputs, processing, storage and outputs"},
		{s.People, "People and roles"},
		{s.Procedures, "Operating procedures"},
		{s.Assumptions, "Assumptions to validate"},
	} {
		fmt.Fprintf(&b, "- %s — %s\n", f.title, known(f.key))
	}
	b.WriteString("\n### Systems inside the boundary\n\n")
	if len(in.Systems) == 0 {
		b.WriteString("No components recorded.\n")
	}
	for _, x := range in.Systems {
		fmt.Fprintf(&b, "- %s (%s) — %s · Owner — %s\n", esc(x.Name), known(x.Kind), known(x.Description), known(x.Owner))
	}
	b.WriteString("\n### Shared responsibilities\n\n")
	for _, party := range parties {
		found := false
		for _, r := range s.Responsibilities {
			if r.Party == party {
				fmt.Fprintf(&b, "- %s · %s — %s\n", party, r.Activity, esc(r.Detail))
				found = true
			}
		}
		if !found {
			fmt.Fprintf(&b, "- %s — unknown\n", party)
		}
	}
	b.WriteString("\n### Subservice organization boundaries\n\n")
	if len(in.Vendors) == 0 {
		b.WriteString("No dependencies recorded. Confirm the inventory.\n")
	}
	for _, v := range in.Vendors {
		fmt.Fprintf(&b, "- %s (%s) · %s — %s · Owner — %s\n", esc(v.Name), known(v.Service), known(strings.ReplaceAll(v.Method, "_", " ")), known(v.Boundary), known(v.Owner))
	}
	b.WriteString("\n### Category decisions\n\n- Security — baseline\n")
	for _, c := range categories[1:] {
		status := "outside scope"
		if slices.Contains(in.OptionalCategories, c.key) {
			status = "selected"
			if !hasCategory(in.Controls, c.key) {
				status += " · no worksheet control recorded"
			}
		}
		fmt.Fprintf(&b, "- %s — %s\n", c.title, status)
	}
	b.WriteString("\n")
	writeCrosswalk(&b, in)
	return b.String()
}
