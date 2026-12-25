package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	v2 "ina.sh/ina/internal/controlv2"
	"ina.sh/ina/internal/privacy"
)

const controlsUsage = "ina controls check -input FILE"

// Use the CLI's duplicate and depth checks as well as a strict typed decode.
func strictFile(path string, limit int64, dst any) bool {
	body, err := readInput(path, limit)
	if err != nil || !decodeInput(body, new(any)) || bytes.Equal(bytes.TrimSpace(body), []byte("null")) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(body))
	d.DisallowUnknownFields()
	return d.Decode(dst) == nil && d.Decode(new(any)) == io.EOF
}

var ownerLabel = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9 _.-]{0,47}$`)

func controls(args []string, out io.Writer, now time.Time) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(out, controlsUsage)
		return 0
	}
	if len(args) != 3 || args[0] != "check" || args[1] != "-input" && args[1] != "--input" {
		fmt.Fprintln(out, controlsUsage)
		return 2
	}
	var in v2.Input
	if !strictFile(args[2], 1<<20, &in) || len(in.Controls) == 0 {
		fmt.Fprintln(out, "Invalid control-v2 file. Supply a nonempty control set.")
		return 2
	}
	outcomes, err := v2.Evaluate(in, now)
	if err != nil {
		fmt.Fprintln(out, "Invalid controls, observations or exceptions.")
		return 2
	}

	ages := map[string]time.Duration{}
	last := map[string]time.Time{}
	for _, c := range in.Controls {
		if !ownerLabel.MatchString(c.Owner) || privacy.Sensitive(c.Owner) || privacy.Sensitive(strings.Replace(c.ID, "@", "", 1)) {
			fmt.Fprintln(out, "Use short public control IDs and owner aliases.")
			return 2
		}
		ages[c.ID] = c.MaxAge
	}
	expiry := func(o v2.Observation) time.Time {
		end := o.ObservedAt.Add(ages[o.ControlID])
		if !o.ExpiresAt.IsZero() && o.ExpiresAt.Before(end) {
			return o.ExpiresAt
		}
		return end
	}
	for _, o := range in.Observations {
		if end := expiry(o); end.After(last[o.ControlID]) {
			last[o.ControlID] = end
		}
	}
	fmt.Fprintln(out, "First-party input only. No live behavior or independent evidence checked.")
	for _, o := range outcomes {
		status := string(o.Underlying)
		expires := "unknown"
		if o.Evidence != nil {
			expires = expiry(*o.Evidence).UTC().Format(time.RFC3339Nano)
		}
		switch o.Underlying {
		case v2.Verified:
			status = "pass"
		case v2.Failed:
			status = "fail"
		case v2.Unknown:
			if end := last[o.ControlID]; !end.IsZero() && !end.After(now) {
				status, expires = "expired", end.UTC().Format(time.RFC3339Nano)
			}
		}
		if e := o.Exception; e != nil {
			status = "excepted / underlying=" + status + " / exception_expires=" + e.ExpiresAt.UTC().Format(time.RFC3339Nano)
		}
		if _, err := fmt.Fprintf(out, "%s / %s / owner=%s / evidence_expires=%s\n", o.ControlID, status, o.Owner, expires); err != nil {
			return 5
		}
	}
	return 0
}
