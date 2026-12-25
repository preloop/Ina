package report

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"ina.sh/ina/internal/catalog/local"
	"ina.sh/ina/internal/pack"
)

// CatalogSections is shared by the private terminal, HTML and PDF views.
// Keep out-of-scope controls visible without presenting them as evaluated.
func CatalogSections(c local.Report) []Section {
	lines := []string{fmt.Sprintf("Coverage %d/%d in scope   /   %d manual   /   %d without a local adapter", c.Decided, c.Applicable, c.Manual, c.Unsupported),
		"Coverage counts pass and fail. Unknown never counts as pass. Ages are measured at evaluation.",
		c.Limitations, c.Collected.UTC().Format(time.RFC3339) + "   /   revision " + c.Revision}
	sections := []Section{{Title: "Control catalog " + c.Version, Lines: append(lines, c.Scope...)}}
	if inv := c.Inventory; inv != nil {
		var files []string
		if inv.Limited {
			files = append(files, "Configuration inventory incomplete. Total size limit reached.")
		}
		for _, f := range inv.Files {
			label := f.Location + " / " + f.Harness
			if f.Incomplete {
				label += " / incomplete"
			}
			if f.Instruction {
				label += " / instructions"
			}
			if len(f.Settings) > 0 {
				label += " / " + strings.Join(f.Settings, ", ")
			}
			files = append(files, label)
			for _, credential := range f.Credentials {
				files = append(files, "Credential / "+credential.Field+" / "+credential.Storage)
			}
		}
		if len(files) == 0 {
			files = append(files, "No supported configuration files found.")
		}
		sections = append(sections, Section{"Agent configuration", files})
	}
	groups := map[string][]string{}
	for _, r := range c.Results {
		label := r.ID + " / " + r.Status + " / " + r.Title
		if r.Applicability != "in scope" && r.Applicability != "excluded" {
			groups[r.Applicability] = append(groups[r.Applicability], label+" / "+r.Owner)
			continue
		}
		lines := []string{r.Kind + " / " + r.Owner + " / age " + r.Age, "Behavior / " + r.Behavior}
		if e := r.Outcome.Exception; e != nil {
			lines = append(lines, fmt.Sprintf("accepted_risk / %s / %s / until %s", e.Approver, e.Reason, e.ExpiresAt.UTC().Format(time.RFC3339)))
		}
		lines = append(lines, r.Evidence...)
		lines = append(lines, r.Limit)
		if r.Status != "pass" && r.Status != "excluded" {
			lines = append(lines, "Next: "+r.Action)
		}
		sections = append(sections, Section{label, lines})
	}
	for _, group := range []string{"outside selected scope", "no local adapter", "manual"} {
		if rows := groups[group]; len(rows) > 0 {
			sections = append(sections, Section{"Unknown / " + group, rows})
		}
	}
	return sections
}

func catalogJSON(dir string, c local.Report) error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return pack.Atomic(filepath.Join(dir, "catalog.json"), append(data, '\n'))
}

// WriteCatalog emits private sibling files without changing shared records.
func WriteCatalog(dir string, c local.Report) error {
	if err := catalogJSON(dir, c); err != nil {
		return err
	}
	sections := CatalogSections(c)
	if err := pack.Atomic(filepath.Join(dir, "catalog.html"), HTML(sections)); err != nil {
		return err
	}
	return pack.Atomic(filepath.Join(dir, "catalog.pdf"), PDF(sections))
}
