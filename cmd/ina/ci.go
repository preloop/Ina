package main

import (
	"fmt"
	"io"
	"strings"

	"ina.sh/ina/internal/report"
)

type ciGate struct {
	markdown bool
	output   io.Writer
	manifest report.Manifest
}

func ciStatus(manifest report.Manifest) int {
	if !manifest.Complete {
		return 3
	}
	if manifest.Summary.Failed > 0 {
		return 1
	}
	for _, result := range manifest.Results {
		if result.Mandatory && result.Status == "unknown" {
			return 6
		}
	}
	return 0
}

// Only fixed labels and counts belong in a comment. Keep evidence, signed pack
// instructions and operator declarations in the private report.
func (gate ciGate) writeSummary(exit int) int {
	outcomes := [...]string{
		"Gate clear", "Recorded failure", "Setup failed", "Incomplete evaluation",
		"PDF output failed", "Report output failed", "Mandatory evidence unknown",
	}
	var text strings.Builder
	fmt.Fprintf(&text, "### Ina CI — %s (exit %d)\n\n", outcomes[exit], exit)
	m := gate.manifest
	if len(m.Results) == 0 {
		text.WriteString("No controls evaluated.\n")
	} else {
		s := m.Summary
		fmt.Fprintf(&text, "%d passed · %d failed · %d unknown · %d excluded\n\n",
			s.Passed, s.Failed, s.Unknown, s.Excluded)
		text.WriteString("| Control | Mandatory | Status |\n| --- | --- | --- |\n")
		for _, result := range m.Results {
			// The pack verifier accepts only the built-in IDs.
			required := "No"
			if result.Mandatory {
				required = "Yes"
			}
			fmt.Fprintf(&text, "| %s | %s | %s |\n", result.ID, required, result.Status)
		}
	}
	text.WriteString("\nFirst-party, offline inventory of fixed checkout paths. No independent review, pipeline execution or deployment checks. Pack freshness unknown.\n")
	if _, err := io.WriteString(gate.output, text.String()); err != nil {
		return 5
	}
	return exit
}
