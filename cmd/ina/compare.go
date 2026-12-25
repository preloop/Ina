package main

import (
	"fmt"
	"io"
	"maps"
	"regexp"
	"strings"

	"ina.sh/ina/internal/control"
	"ina.sh/ina/internal/report"
)

var sha256Hex = regexp.MustCompile(`^[a-f0-9]{64}$`)

type inventory struct {
	report.Manifest
	Complete *bool
}

func loadInventory(path string) (inventory, bool) {
	var manifest inventory
	data, err := readInput(path, 256<<10)
	if err != nil || !decodeInput(data, &manifest) || manifest.Schema != 1 ||
		manifest.Complete == nil || manifest.Scope == "" || manifest.Evaluator == "" {
		return inventory{}, false
	}
	if !*manifest.Complete {
		return manifest, true
	}
	if manifest.Pack.Version < 1 || !sha256Hex.MatchString(manifest.Pack.Digest) ||
		len(manifest.Results) != len(control.IDs) {
		return inventory{}, false
	}
	results := make(map[string]control.Result, len(manifest.Results))
	for _, result := range manifest.Results {
		if _, exists := results[result.ID]; exists {
			return inventory{}, false
		}
		switch result.Status {
		case "pass", "fail", "unknown", "excluded":
		default:
			return inventory{}, false
		}
		seen := map[string]bool{}
		for _, evidence := range result.Evidence {
			if !control.ValidEvidenceID(result.ID, evidence.ID) ||
				seen[evidence.ID] || !sha256Hex.MatchString(evidence.Digest) {
				return inventory{}, false
			}
			seen[evidence.ID] = true
		}
		results[result.ID] = result
	}
	for i, id := range control.IDs {
		result, ok := results[id]
		if !ok {
			return inventory{}, false
		}
		manifest.Results[i] = result
	}
	return manifest, true
}

func compare(args []string, out io.Writer) int {
	if len(args) != 2 {
		fmt.Fprintln(out, "Usage: ina compare BEFORE_MANIFEST AFTER_MANIFEST")
		return 2
	}
	before, ok := loadInventory(args[0])
	if !ok {
		fmt.Fprintln(out, "BEFORE_MANIFEST must be a readable Ina schema 1 manifest.")
		return 2
	}
	after, ok := loadInventory(args[1])
	if !ok {
		fmt.Fprintln(out, "AFTER_MANIFEST must be a readable Ina schema 1 manifest.")
		return 2
	}
	if !*before.Complete || !*after.Complete {
		fmt.Fprintln(out, "Incomplete inventory. Re-run both scans to compare.")
		return 3
	}
	if before.Scope != after.Scope || before.Evaluator != after.Evaluator ||
		before.Pack.Version != after.Pack.Version || before.Pack.Digest != after.Pack.Digest {
		fmt.Fprintln(out, "Scope, evaluator or pack differs. Scan both revisions with matching settings.")
		return 3
	}
	for i, previous := range before.Results {
		if previous.Mandatory != after.Results[i].Mandatory {
			fmt.Fprintln(out, "Mandatory control flags differ. Scan both revisions with the same pack.")
			return 3
		}
	}

	regressions, changes := 0, 0
	for i, previous := range before.Results {
		current := after.Results[i]
		var details []string
		if previous.Status != current.Status {
			details = append(details, fmt.Sprintf("%s -> %s", previous.Status, current.Status))
		}
		if !maps.Equal(fingerprints(previous.Evidence), fingerprints(current.Evidence)) {
			details = append(details, "evidence changed")
		}
		if len(details) == 0 {
			continue
		}
		changes++
		if previous.Status != current.Status && (previous.Status == "pass" || current.Status == "fail" ||
			current.Status == "excluded" || previous.Status == "excluded" && current.Status == "unknown" && current.Mandatory) {
			regressions++
			details = append(details, "regression")
		}
		fmt.Fprintf(out, "%s: %s\n", current.ID, strings.Join(details, " | "))
	}
	fmt.Fprintf(out, "%d changed, %d regressed. Use manifests from the same project.\n", changes, regressions)
	if regressions > 0 {
		return 1
	}
	return 0
}

func fingerprints(evidence []control.Evidence) map[string]string {
	digests := make(map[string]string, len(evidence))
	for _, record := range evidence {
		digests[record.ID] = record.Digest
	}
	return digests
}
