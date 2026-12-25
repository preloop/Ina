package readiness

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"ina.sh/ina/internal/controlv2"
)

// Change is a declared change to the service or its controls.
type Change struct {
	Date      string `json:"date"`
	Kind      string `json:"kind"`
	ControlID string `json:"control_id"`
	Reference string `json:"reference"`
	Detail    string `json:"detail"`
}

// Exception records a decision. It never suppresses a finding.
type Exception struct {
	ControlID string `json:"control_id"`
	Reference string `json:"reference"`
	Reason    string `json:"reason"`
	Approver  string `json:"approver"`
	Granted   string `json:"granted"`
	Expires   string `json:"expires"`
}

func (in *Input) validateHistory(v *validator, ids map[string]bool) {
	v.count("changes", len(in.Changes))
	for i, c := range in.Changes {
		p := fmt.Sprintf("changes[%d].", i)
		v.date(p+"date", c.Date, true)
		if !slices.Contains([]string{"release", "system", "scope", "procedure", "provider", "control"}, c.Kind) {
			v.fail(p+"kind", "unknown change kind")
		}
		if c.ControlID != "" && !ids[c.ControlID] {
			v.fail(p+"control_id", "unknown control")
		}
		v.text(p+"reference", c.Reference, true)
		v.text(p+"detail", c.Detail, true)
	}
	v.count("exceptions", len(in.Exceptions))
	for i, x := range in.Exceptions {
		p := fmt.Sprintf("exceptions[%d].", i)
		if !ids[x.ControlID] {
			v.fail(p+"control_id", "unknown control")
		}
		v.text(p+"reference", x.Reference, true)
		v.text(p+"reason", x.Reason, true)
		v.text(p+"approver", x.Approver, true)
		v.date(p+"granted", x.Granted, true)
		v.date(p+"expires", x.Expires, true)
		start, _ := time.Parse(dateForm, x.Granted)
		end, _ := time.Parse(dateForm, x.Expires)
		if !end.After(start) || end.Sub(start) > controlv2.MaxExceptionLifetime {
			v.fail(p+"expires", "must be within 1 to 90 days after grant")
		}
	}
}

func writeChanges(b *strings.Builder, in *Input) {
	b.WriteString("\n## Change history\n\n")
	if len(in.Changes) == 0 {
		b.WriteString("No changes reported. Activity unknown.\n")
	}
	for _, c := range in.Changes {
		link := "service"
		if c.ControlID != "" {
			link = esc(c.ControlID)
		}
		fmt.Fprintf(b, "- %s%s · %s · %s · %s — %s\n", c.Date, dash(in.Objective.outside(c.Date)), c.Kind, link, esc(c.Reference), esc(c.Detail))
	}
}

func writeExceptions(b *strings.Builder, in *Input, g *gaps) {
	b.WriteString("\n## Exceptions\n\n")
	if len(in.Exceptions) == 0 {
		b.WriteString("No exceptions reported. Status unknown.\n")
	}
	for _, x := range in.Exceptions {
		status := "active as declared"
		switch {
		case x.Granted > in.Objective.AsOf:
			status = "future"
		case x.Expires <= in.Objective.AsOf:
			status = "expired"
			g.other = append(g.other, "Exception "+esc(x.Reference)+" expired on "+x.Expires+". Confirm remediation.")
			g.suggest(x.Approver, x.Expires, "Check resolution of exception "+x.Reference)
		}
		fmt.Fprintf(b, "- %s · %s · %s until %s (exclusive) · %s · approver %s — %s\n", esc(x.ControlID), esc(x.Reference), x.Granted, x.Expires, status, esc(x.Approver), esc(x.Reason))
	}
}
