package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
)

const (
	sampleFile     = "../../testdata/governance/demo.json"
	evidenceFile   = "../../testdata/governance/hosted.json"
	hostedSnapshot = `{"service":"demo","week":"2026-11-30","as_of":"2026-12-01T10:06:00Z","artifact_verified":true,"controls":[{"id":"hosted","status":"unknown"}]}`
)

func TestVersionOneBytes(t *testing.T) {
	got, raw := runReview(t, hostedSnapshot, "-governance", sampleFile, "-oss-sha", demoSHA)
	// Entire JSON line from the original evaluator, including key and final newline.
	const want = "271da347b06c8ecc1d9e215e762f059ad61d651d78477b52d6177f0f206969cb"
	if got.Governance.Key != "046827bf6bf62cb7927abe6e0e54175b00dd055a1329b5024346eb7984420813" ||
		fmt.Sprintf("%x", sha256.Sum256([]byte(raw))) != want {
		t.Fatal(raw)
	}
}

func TestHostedSampleOutsideWeeklyCounts(t *testing.T) {
	previous := strings.ReplaceAll(previousJSON, "2026-12-07", "2026-11-23")
	previous = strings.ReplaceAll(previous, "2026-12-15", "2026-11-24")
	current := strings.ReplaceAll(currentJSON, "2026-12-14", "2026-11-30")
	current = strings.ReplaceAll(current, "2026-12-22", "2026-12-02")
	args := []string{"-previous", writePrevious(t, previous)}
	base, _ := runReview(t, current, args...)
	for _, tc := range []struct {
		pin   string
		count int
		text  string
	}{
		{demoSHA, 1, "One hosted sample verified"},
		{strings.Repeat("a", 40), 0, "current revision"},
	} {
		got, raw := runReview(t, current, append(args, "-governance", sampleFile,
			"-hosted-evidence", evidenceFile, "-oss-sha", tc.pin)...)
		if got.VerifiedHostedSamples == nil || *got.VerifiedHostedSamples != tc.count ||
			got.Governance.HostedCoverage != (tc.count == 1) ||
			got.Governance.Snapshot != "hosted_sample" || got.Governance.DecisionMode != "scripted" ||
			!strings.Contains(got.SuggestedImprovement.Rationale, tc.text) ||
			strings.Contains(raw, "actor-") || strings.Contains(raw, "cred-") ||
			strings.Contains(raw, "redacted operational sample") {
			t.Fatal(raw)
		}
		got.Governance, got.VerifiedHostedSamples = nil, nil
		got.SuggestedImprovement = base.SuggestedImprovement
		if !reflect.DeepEqual(got, base) {
			t.Fatal("hosted sample altered weekly review")
		}
	}
}

func TestRequireHostedFlags(t *testing.T) {
	for _, args := range [][]string{
		{"-hosted-evidence", evidenceFile},
		{"-hosted-evidence", evidenceFile, "-governance", sampleFile},
		{"-hosted-evidence=", "-governance", sampleFile, "-oss-sha", demoSHA},
		{"-hosted-evidence", evidenceFile, "-governance", sampleFile, "-oss-sha", "short"},
	} {
		var out bytes.Buffer
		if run(args, strings.NewReader(hostedSnapshot), &out, io.Discard) == nil || out.Len() != 0 {
			t.Fatal("expected an error with no local fallback")
		}
	}
}
