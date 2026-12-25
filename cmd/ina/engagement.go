package main

import (
	"fmt"
	"io"
	"os"

	"ina.sh/ina/internal/engagement"
)

const engagementUsage = `Record an outside assessment (local files only; no test is run, nobody is contacted)
  ina engagement starter                     print a synthetic record to edit
  ina engagement init -record FILE -dir DIR  create a private workspace
  ina engagement amend -record FILE -dir DIR record new terms; ends any consent
  ina engagement prepare contact|consent -dir DIR -expires DATE -reason TEXT -out FILE
  ina engagement prepare revocation -dir DIR -reason TEXT -out FILE
  ina engagement sign -in FILE -key KEY.pem -out FILE [-confirm]
  ina engagement apply -in SIGNED -dir DIR   verify and record a signed approval
  ina engagement status -dir DIR [-as-of TIME]
  ina engagement history -dir DIR
  ina engagement brief -dir DIR -out FILE    private scope note for the provider
  ina engagement findings ...                see: ina engagement findings --help
  ina engagement demo -dir DIR               build a synthetic workspace

Synthetic SOC 2 readiness examples
  ina engagement cpa-demo buyer -out FILE
  ina engagement cpa-demo handoff -out FILE

Every -out names a new file. DATE is YYYY-MM-DD. TIME is like 2026-07-24T09:00:00Z.
Exits: 0 done, 1 refused, 2 usage, 3 testing is not authorized (status only).`

func runEngagement(args []string, out io.Writer) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(out, engagementUsage)
		return 0
	}
	if len(args) > 0 && args[0] != "cpa-demo" {
		return runEngagementRecord(args, out)
	}
	if len(args) != 4 || args[2] != "-out" ||
		args[3] == "" || args[3] == "-" {
		fmt.Fprintln(out, engagementUsage)
		return 2
	}
	var document, label string
	var err error
	switch args[1] {
	case "buyer":
		document, err = engagement.BuyerDemo()
		label = "buyer summary"
	case "handoff":
		document, err = engagement.HandoffDemo()
		label = "private CPA handoff"
	default:
		fmt.Fprintln(out, engagementUsage)
		return 2
	}
	if err != nil {
		fmt.Fprintln(out, "Could not prepare the synthetic readiness example.")
		return 1
	}
	f, err := os.OpenFile(args[3], os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		fmt.Fprintln(out, "Could not create the draft. Choose a new file.")
		return 1
	}
	_, writeErr := f.WriteString(document)
	if closeErr := f.Close(); writeErr != nil || closeErr != nil {
		fmt.Fprintln(out, "Could not finish the draft. Discard any partial file.")
		return 1
	}
	fmt.Fprintf(out, "Wrote synthetic %s locally. Nothing was sent.\n", label)
	return 0
}
