// Package catalog publishes an original, versioned catalog of foundational
// controls. Entries reference ASVS 5.0 chapters and Trust Services Criteria
// by identifier only. A reference is a mapping, never proof of verification:
// a control is only verified by evidence collected for it.
package catalog

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
)

//go:embed catalog.json
var raw []byte

// Check modes.
const (
	Manual    = "manual"
	Automated = "automated"
)

// Control is one catalog entry. IDs are stable across catalog versions.
type Control struct {
	ID             string   `json:"id"`
	Domain         string   `json:"domain"`
	Title          string   `json:"title"`
	Objective      string   `json:"objective"`
	Scope          string   `json:"scope"`
	Check          string   `json:"check"`
	Frequency      string   `json:"frequency"`
	OwnerRole      string   `json:"owner_role"`
	Evidence       []string `json:"evidence"`
	Limitations    string   `json:"limitations"`
	ReviewerAction string   `json:"reviewer_action"`
	Remediation    string   `json:"remediation"`
	References     []string `json:"references"`
}

// Catalog is a versioned set of controls.
type Catalog struct {
	Version  string    `json:"version"`
	Controls []Control `json:"controls"`
}

// Result is the adapter contract for consumers such as a control engine.
// Status is "pass", "fail" or "unknown". Evidence lists digests or links the
// consumer collected; an empty list can never yield "pass".
type Result struct {
	ControlID string
	Status    string
	Evidence  []string
}

// Adapter is the small contract other packages implement to evaluate catalog
// controls without this package depending on them.
type Adapter interface {
	Evaluate(Control) Result
}

var (
	idPattern  = regexp.MustCompile(`^[A-Z]{3}-\d{2}$`)
	refPattern = regexp.MustCompile(
		`^(ASVS-5\.0:V(1[0-7]|[1-9])|TSC:(CC[1-9]\.\d{1,2}|A1\.[1-3]|C1\.[12]|PI1\.[1-5]|P[1-8]\.\d))$`)
	domains = []string{"identity", "change", "data", "supply", "availability",
		"incident", "ai", "vendor"}
)

// Load parses and validates the embedded catalog.
func Load() (Catalog, error) { return Parse(raw) }

// Parse decodes a catalog document and validates it.
func Parse(data []byte) (Catalog, error) {
	var c Catalog
	if err := json.Unmarshal(data, &c); err != nil {
		return c, fmt.Errorf("catalog: %w", err)
	}
	return c, c.Validate()
}

// Validate checks the schema, unique IDs and reference identifiers.
func (c Catalog) Validate() error {
	if c.Version == "" || len(c.Controls) == 0 {
		return fmt.Errorf("catalog: version and controls are required")
	}
	seen := map[string]bool{}
	for _, x := range c.Controls {
		if !idPattern.MatchString(x.ID) {
			return fmt.Errorf("catalog: bad id %q", x.ID)
		}
		if seen[x.ID] {
			return fmt.Errorf("catalog: duplicate id %s", x.ID)
		}
		seen[x.ID] = true
		if !slices.Contains(domains, x.Domain) {
			return fmt.Errorf("catalog: %s: unknown domain %q", x.ID, x.Domain)
		}
		if x.Check != Manual && x.Check != Automated {
			return fmt.Errorf("catalog: %s: check must be manual or automated", x.ID)
		}
		for name, v := range map[string]string{"title": x.Title, "objective": x.Objective,
			"scope": x.Scope, "frequency": x.Frequency, "owner_role": x.OwnerRole,
			"limitations": x.Limitations, "reviewer_action": x.ReviewerAction,
			"remediation": x.Remediation} {
			if v == "" {
				return fmt.Errorf("catalog: %s: %s is required", x.ID, name)
			}
		}
		if len(x.Evidence) == 0 || len(x.References) == 0 {
			return fmt.Errorf("catalog: %s: evidence and references are required", x.ID)
		}
		for _, r := range x.References {
			if !refPattern.MatchString(r) {
				return fmt.Errorf("catalog: %s: bad reference %q", x.ID, r)
			}
		}
	}
	return nil
}

// Get returns the control with the given ID.
func (c Catalog) Get(id string) (Control, bool) {
	i := slices.IndexFunc(c.Controls, func(x Control) bool { return x.ID == id })
	if i < 0 {
		return Control{}, false
	}
	return c.Controls[i], true
}

// Domain returns the controls in one domain, in catalog order.
func (c Catalog) Domain(name string) []Control {
	var out []Control
	for _, x := range c.Controls {
		if x.Domain == name {
			out = append(out, x)
		}
	}
	return out
}

// Evaluate runs an adapter over every control. A "pass" without evidence is
// downgraded to "unknown", so a mapping alone never counts as verification.
func (c Catalog) Evaluate(a Adapter) []Result {
	out := make([]Result, 0, len(c.Controls))
	for _, x := range c.Controls {
		r := a.Evaluate(x)
		r.ControlID = x.ID
		if r.Status != "pass" && r.Status != "fail" || r.Status == "pass" && len(r.Evidence) == 0 {
			r.Status = "unknown"
		}
		out = append(out, r)
	}
	return out
}
