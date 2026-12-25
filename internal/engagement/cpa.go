// Package engagement records the scope and signed authorization of an outside
// assessment and prepares offline CPA readiness examples. It runs no test.
package engagement

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"ina.sh/ina/internal/readiness"
)

// BuyerDemo summarizes the mock worksheet without copying its free text.
func BuyerDemo() (string, error) {
	in, err := readiness.Parse(readiness.Demo)
	if err != nil {
		return "", err
	}
	return buyerSummary(in), nil
}

func buyerSummary(in *readiness.Input) string {
	var unassigned, open, overdue, undated int
	for _, control := range in.Controls {
		if control.Owner == "" {
			unassigned++
		}
	}
	for _, task := range in.Tasks {
		if task.Done {
			continue
		}
		open++
		switch {
		case task.Due == "":
			undated++
		case task.Due < in.Objective.AsOf:
			overdue++
		}
	}

	// Scope wording is specific to the example. Only validated calendar dates
	// and counts from the worksheet can enter this draft.
	o := in.Objective
	return fmt.Sprintf(`# Buyer summary of SOC 2 readiness

**Synthetic example · First-party · Draft for approval**

The fictional service operator prepared this summary as of %s.
It covers the parcel tracking service from %s through %s.
The marketing site and office IT are outside the boundary.

## What management recorded

| Worksheet item | Count |
| --- | ---: |
| Controls listed | %d |
| Controls without an assigned owner | %d |
| Open tasks | %d |
| Open tasks past due | %d |
| Open tasks without a due date | %d |

Management included security, availability and confidentiality. The worksheet
lists no control for confidentiality. Coverage of that category remains unknown.

## What a buyer can conclude

These counts describe management's paperwork. Whether the controls operated
throughout the period remains unknown. No independent CPA opinion is included.
Ask for the current scope and outstanding evidence before relying on this draft.
`, o.AsOf, o.PeriodStart, o.PeriodEnd, len(in.Controls), unassigned, open,
		overdue, undated)
}

// The private table needs only simple role and task labels from the demo.
var demoLabel = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9 -]*$`)

// HandoffDemo writes a cover note for the mock worksheet. The readiness
// command owns the supporting material and no attachment is included here.
func HandoffDemo() (string, error) {
	in, err := readiness.Parse(readiness.Demo)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	o := in.Objective
	fmt.Fprintf(&b, `# Private CPA readiness handoff

**Synthetic example · First-party · Hold for approval**

The fictional service operator prepared this note for a CPA readiness
discussion as of %s. No firm has been selected. Independence review
and permission to disclose are pending. No examination or opinion is included.

## Scope proposed by management

- Review period from %s through %s.
- Tracking API, web console and production database. Exclude the marketing
  site and office IT.
- Security, availability and confidentiality. No confidentiality control
  appears in the worksheet. Coverage remains unknown.

## Open work for management

| Request | Owner | Due | Timing |
| --- | --- | --- | --- |
`, o.AsOf, o.PeriodStart, o.PeriodEnd)
	for _, task := range in.Tasks {
		if task.Done {
			continue
		}
		if !demoLabel.MatchString(task.Title) ||
			(task.Owner != "" && !demoLabel.MatchString(task.Owner)) {
			return "", errors.New("unexpected label in the synthetic worksheet")
		}
		owner, due, timing := task.Owner, task.Due, "Upcoming"
		if owner == "" {
			owner = "Unassigned"
		}
		switch {
		case due == "":
			due, timing = "Missing", "Unknown"
		case due < o.AsOf:
			timing = "Late"
		case due == o.AsOf:
			timing = "Due today"
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", task.Title, owner, due, timing)
	}
	b.WriteString(`
## Questions for the CPA

1. What records would establish release approvals during the review period?
2. Which design applied before the backup procedure received approval in July?
3. What additional material is needed for confidentiality and vendor oversight?

## Material to prepare separately

Use the ` + "`ina readiness`" + ` command for the auditor evidence package. Reconcile
the system boundary, control owners, design approvals, dated operating records,
exceptions and missing items against the recipient's request. Keep records
outside the period clearly marked. This cover note contains no evidence files.

## Handling

Keep the draft with management. Confirm independence and confidentiality
terms before release. Obtain separate permission for contact, then approve
the exact files, recipient, transfer channel and expiry before any transfer.
Restrict access to the named reviewers. At expiry revoke access, delete
working copies and record deletion or any required retention hold.
`)
	return b.String(), nil
}
