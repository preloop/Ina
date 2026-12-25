package readiness

import (
	"fmt"
	"ina.sh/ina/internal/catalog"
	"slices"
	"strings"
)

// These are narrower, activity-specific suggestions than the catalog's
// domain references. Each has a common criterion even without optional scope.
type mapping struct {
	common, optional, why string
}

var crosswalk = map[string]mapping{
	"IAM-01": {"CC6.1", "", "A second factor makes a stolen admin password less useful."},
	"IAM-02": {"CC6.2", "", "Matching account changes to staffing records exposes lingering grants."},
	"IAM-03": {"CC6.3", "", "Owners can challenge privileges that a role no longer needs."},
	"IAM-04": {"CC6.1", "", "Named admin identities let reviewers trace privileged actions."},
	"IAM-05": {"CC6.1", "", "Expiring idle sessions limits reuse of unattended access."},
	"CHG-01": {"CC8.1", "", "A reviewer distinct from the author can challenge a release."},
	"CHG-02": {"CC8.1", "", "Merge gates tie the decision to recorded build results."},
	"CHG-03": {"CC8.1", "", "Versioned settings make production changes traceable."},
	"CHG-04": {"CC8.1", "", "Follow-up records bring emergency edits back into review."},
	"CHG-05": {"CC8.1", "A1.3", "A rehearsed rollback gives release owners a recovery path."},
	"CHG-06": {"CC8.1", "", "A default code owner gives every changed path a named reviewer."},
	"CHG-07": {"CC6.1", "", "Restricted default tokens limit what a compromised build job can change."},
	"CHG-08": {"CC7.1", "", "Scheduled checks surface new weaknesses between releases."},
	"CHG-09": {"CC8.1", "", "Working references keep the documented test procedure usable for reviewers."},
	"CHG-10": {"CC7.1", "", "A workflow scan flags pipeline settings that widen access."},
	"DAT-01": {"CC3.2", "C1.1", "Classifying stores identifies where sensitive records need safeguards."},
	"DAT-02": {"CC6.7", "C1.1", "TLS limits disclosure between service endpoints."},
	"DAT-03": {"CC6.1", "C1.1", "Managed keys limit who can read a copied database or backup."},
	"DAT-04": {"CC6.5", "C1.2 P4.3", "A disposal record helps trace removal of sensitive and personal data."},
	"DAT-05": {"CC6.1", "", "Checking commits for credentials helps limit unintended account access."},
	"SUP-01": {"CC8.1", "", "Lock files expose dependency changes to code review."},
	"SUP-02": {"CC7.1", "", "Regular triage identifies components that need updates."},
	"SUP-03": {"CC8.1", "", "Build records connect a release to its reviewed revision."},
	"SUP-04": {"CC8.1", "", "Pinned inputs limit unreviewed changes to a build."},
	"SUP-05": {"CC9.2", "", "Maintainer review surfaces reliance on unsupported packages."},
	"AVL-01": {"CC9.1", "A1.2", "Scheduled copies limit data loss after an outage."},
	"AVL-02": {"CC7.5", "A1.3", "A restore exercise can reveal unusable recovery copies."},
	"AVL-03": {"CC7.2", "A1.1", "Resource trends help teams anticipate saturation."},
	"AVL-04": {"CC7.2", "A1.2", "Probes route signs of an outage to the on-call team."},
	"AVL-05": {"CC9.1", "A1.2", "Agreed recovery targets guide contingency planning."},
	"AVL-06": {"CC7.5", "A1.3", "A dated rehearsal record shows that recovery was tried recently."},
	"INC-01": {"CC7.4", "", "Named responders know who coordinates a declared incident."},
	"INC-02": {"CC7.2", "", "Central logs make unusual privileged activity easier to spot."},
	"INC-03": {"CC7.3", "", "Retained logs allow investigation of earlier events."},
	"INC-04": {"CC7.4", "", "A tabletop exercise reveals unclear escalation steps."},
	"INC-05": {"CC7.5", "", "Follow-up actions capture lessons from service recovery."},
	"INC-06": {"CC7.3", "", "A published reporting route lets outside findings reach the team for evaluation."},
	"AIG-01": {"CC3.2", "PI1.1", "A model inventory gives owners context for defining expected results."},
	"AIG-02": {"CC6.7", "P6.1", "Approval records document why a provider receives personal inputs."},
	"AIG-03": {"CC5.1", "PI1.3", "A person can stop an incorrect model decision before it changes a record."},
	"AIG-04": {"CC8.1", "PI1.3", "Prompt review can catch edits that alter processing behavior."},
	"AIG-05": {"CC8.1", "PI1.4", "Release evaluations compare model outputs with expected results."},
	"AIG-06": {"CC6.3", "", "Bounded tool grants limit what an agent can change without review."},
	"AIG-07": {"CC6.7", "C1.1", "HTTPS limits disclosure of prompts and results sent to tool servers."},
	"AIG-08": {"CC6.1", "", "Referenced credentials keep secrets out of shared agent configuration."},
	"AIG-09": {"CC7.2", "", "A hook or gateway gives the team a point to observe agent actions."},
	"AIG-10": {"CC5.1", "PI1.3", "An approval prompt lets a person stop an agent action before it runs."},
	"AIG-11": {"CC5.1", "", "Written instructions state the rules each agent is expected to follow."},
	"AIG-12": {"CC5.1", "", "Resolvable references mean the agent receives the rules the team wrote."},
	"AIG-13": {"CC6.1", "", "A sandbox limits which files an agent session can read or change."},
	"AIG-14": {"CC5.1", "PI1.3", "A linked trace shows a held change released only after a distinct approval."},
	"VEN-01": {"CC9.2", "", "An inventory identifies external dependencies and their owners."},
	"VEN-02": {"CC9.2", "", "Intake review can identify unsuitable providers before onboarding."},
	"VEN-03": {"CC9.2", "", "Reviewing supplier reports can reveal excluded services or periods."},
	"VEN-04": {"CC9.2", "P6.4", "Contract terms clarify a processor’s duties for personal data."},
	"VEN-05": {"CC9.2", "C1.2", "Exit checks track supplier access removal and data disposal."},
}

func (m mapping) criteria(selected []string) string {
	ids := []string{m.common}
	for _, id := range strings.Fields(m.optional) {
		prefix := strings.TrimRight(id, "0123456789.")
		category := map[string]string{"A": "availability", "C": "confidentiality", "PI": "processing_integrity", "P": "privacy"}[prefix]
		if slices.Contains(selected, category) {
			ids = append(ids, id)
		}
	}
	return strings.Join(ids, ", ")
}

func method(c catalog.Control) string {
	if c.Check == catalog.Manual {
		return "People or policy"
	}
	switch c.ID {
	case "CHG-01", "SUP-02", "INC-03":
		return "Tool + people or policy"
	}
	return "Tool evidence"
}

func writeCrosswalk(b *strings.Builder, in *Input) {
	cat, _ := catalog.Load() // Checked when parsing the worksheet.
	fmt.Fprintf(b, "## Applicability review · catalog %s\n\n", cat.Version)
	b.WriteString("First-party suggestions for selected categories only. Review every row. Tool evidence still needs review. The catalog covers only part of the criteria and cannot establish their fulfillment.\n\n")
	b.WriteString("| Catalog control | TSC | Why it matters | Needs | Decision and basis | Worksheet |\n|---|---|---|---|---|---|\n")
	decisions := map[string]Decision{}
	for _, d := range in.Applicability {
		decisions[d.CatalogID] = d
	}
	for _, c := range cat.Controls {
		m := crosswalk[c.ID]
		d := decisions[c.ID]
		verdict, link := "Review needed", "—"
		switch d.Decision {
		case "include":
			verdict = "Include"
			link = "Missing link"
			if d.ControlID != "" {
				link = esc(d.ControlID)
			}
		case "exclude":
			verdict = "Exclude"
		}
		fmt.Fprintf(b, "| %s %s | %s | %s | %s | %s%s | %s |\n", c.ID, c.Title, m.criteria(in.OptionalCategories), m.why, method(c), verdict, dash(d.Reason), link)
	}
}
