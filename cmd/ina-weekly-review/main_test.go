package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const currentJSON = `{
  "service": "preloop",
  "week": "2026-12-14",
  "as_of": "2026-12-22T06:00:00Z",
  "artifact_verified": true,
  "controls": [
    {"id": "stale", "status": "stale"},
    {"id": "reopened", "status": "exception"},
    {"id": "new", "status": "unknown"},
    {"id": "reassessed", "status": "met"},
    {"id": "open", "status": "exception"}
  ]
}`

const previousJSON = `{
  "service": "preloop",
  "week": "2026-12-07",
  "as_of": "2026-12-15T06:00:00Z",
  "artifact_verified": true,
  "controls": [
    {"id": "open", "status": "exception"},
    {"id": "removed", "status": "exception"},
    {"id": "reassessed", "status": "exception"},
    {"id": "reopened", "status": "met"},
    {"id": "stale", "status": "met"}
  ]
}`

func TestReviewComparison(t *testing.T) {
	path := writePrevious(t, previousJSON)
	got, first := runReview(t, currentJSON, "-previous", path)
	_, second := runReview(t, currentJSON, "-previous", path)
	if first != second {
		t.Fatal("review changed when rerun with identical inputs")
	}
	reordered := strings.Replace(currentJSON,
		`{"id": "stale", "status": "stale"},`, "", 1)
	reordered = strings.Replace(reordered,
		`{"id": "open", "status": "exception"}`,
		`{"id": "open", "status": "exception"}, {"id": "stale", "status": "stale"}`, 1)
	_, reorderedResult := runReview(t, reordered, "-previous", path)
	if first != reorderedResult {
		t.Fatal("review changed when controls were reordered")
	}
	if got.Service != "preloop" || got.Week != "2026-12-14" || !got.ArtifactVerified {
		t.Fatalf("unexpected report header: %+v", got)
	}
	if got.Counts != (counts{Met: 1, Exception: 2, Unknown: 1, Stale: 1}) {
		t.Errorf("counts = %+v", got.Counts)
	}
	if c := got.Coverage; c.Denominator != 6 || c.CurrentCovered != 3 ||
		c.PreviousCovered == nil || *c.PreviousCovered != 5 ||
		!reflect.DeepEqual(c.NewControls, []string{"new"}) ||
		!reflect.DeepEqual(c.RemovedControls, []string{"removed"}) {
		t.Errorf("coverage = %+v", c)
	}
	wantDrafts := []remediationDraft{
		{"preloop:open", "open", "open", "", true, exception, false},
		{"preloop:reassessed", "reassessed", "pending_reassessment", "", true, met, true},
		{"preloop:removed", "removed", "pending_reassessment", "", true, "", false},
		{"preloop:reopened", "reopened", "open", "", false, exception, false},
	}
	if len(got.RemediationDrafts) != len(wantDrafts) {
		t.Fatalf("drafts = %+v", got.RemediationDrafts)
	}
	for i, draft := range got.RemediationDrafts {
		if draft.Action == "" {
			t.Errorf("draft %s has no action", draft.Key)
		}
		draft.Action = ""
		if draft != wantDrafts[i] {
			t.Errorf("draft = %+v, want %+v", draft, wantDrafts[i])
		}
	}
	wantRequests := []evidenceRequest{{"new", "missing"}, {"removed", "removed"}, {"stale", "stale"}}
	if !reflect.DeepEqual(got.EvidenceRequests, wantRequests) {
		t.Errorf("evidence requests = %+v", got.EvidenceRequests)
	}
	wantRegressions := []regression{
		{"control_coverage_lost", "removed", exception, ""},
		{"control_no_longer_met", "reopened", met, exception},
		{"control_no_longer_met", "stale", met, stale},
	}
	if !reflect.DeepEqual(got.Regressions, wantRegressions) {
		t.Errorf("regressions = %+v", got.Regressions)
	}
	if got.SuggestedImprovement == nil || got.SuggestedImprovement.Rationale == "" ||
		got.SuggestedImprovement.Test == "" || got.SuggestedImprovement.ExpectedResult == "" {
		t.Errorf("incomplete improvement: %+v", got.SuggestedImprovement)
	}
	_, withoutPrevious := runReview(t, previousJSON)
	if !strings.Contains(withoutPrevious, `"key":"preloop:reassessed"`) {
		t.Fatal("reassessment changed the original exception key")
	}
}

func TestReviewReopeningRetainsKey(t *testing.T) {
	reopened := strings.Replace(currentJSON, `"status": "met"`, `"status": "exception"`, 1)
	reopened = strings.Replace(reopened, "2026-12-14", "2026-12-21", 1)
	reopened = strings.Replace(reopened, "2026-12-22", "2026-12-29", 1)
	got, _ := runReview(t, reopened, "-previous", writePrevious(t, currentJSON))
	for _, draft := range got.RemediationDrafts {
		if draft.Key == "preloop:reassessed" {
			if draft.State != "open" || draft.ClosureReviewEligible {
				t.Fatalf("returning exception did not reopen: %+v", draft)
			}
			return
		}
	}
	t.Fatal("returning exception did not use the original key")
}

func TestReviewRequiresLaterWeekAndVerifiedArtifactForClosureReview(t *testing.T) {
	for name, current := range map[string]string{
		"unverified": strings.Replace(currentJSON, "true", "false", 1),
		"same week":  strings.Replace(currentJSON, "2026-12-14", "2026-12-07", 1),
	} {
		t.Run(name, func(t *testing.T) {
			got, _ := runReview(t, current, "-previous", writePrevious(t, previousJSON))
			for _, draft := range got.RemediationDrafts {
				if draft.ClosureReviewEligible {
					t.Fatalf("unexpected closure eligibility: %+v", draft)
				}
			}
			if name == "unverified" {
				if len(got.Regressions) == 0 || got.Regressions[0].Kind != "artifact_verification_lost" {
					t.Errorf("regressions = %+v", got.Regressions)
				}
				if got.SuggestedImprovement == nil ||
					got.SuggestedImprovement.Action != "Verify artifact identity in the next engine run." {
					t.Errorf("suggested improvement = %+v", got.SuggestedImprovement)
				}
			}
		})
	}
}

func TestFirstReviewAndEmptyControls(t *testing.T) {
	input := `{"service":"preloop","week":"2026-12-14","as_of":"2026-12-22T06:00:00Z","artifact_verified":true,"controls":[]}`
	got, raw := runReview(t, input)
	if got.Coverage.Denominator != 0 || got.Coverage.PreviousCovered != nil || got.SuggestedImprovement != nil {
		t.Fatalf("unexpected first report: %+v", got)
	}
	for _, key := range []string{"new_controls", "removed_controls", "remediation_drafts", "evidence_requests", "regressions"} {
		if !strings.Contains(raw, `"`+key+`":[]`) {
			t.Errorf("%s must be an empty array: %s", key, raw)
		}
	}
}

func TestReviewRejectsInvalidInput(t *testing.T) {
	for name, input := range map[string]string{
		"empty":                  "",
		"array":                  "[]",
		"trailing JSON":          currentJSON + " {}",
		"trailing junk":          currentJSON + " junk",
		"missing fields":         `{"service":"preloop"}`,
		"case variant":           strings.Replace(currentJSON, `"service"`, `"Service"`, 1),
		"duplicate key":          strings.Replace(currentJSON, `"service":`, `"service":"another","service":`, 1),
		"extra key":              strings.Replace(currentJSON, `"service":`, `"additional":false,"service":`, 1),
		"invalid service":        strings.Replace(currentJSON, "preloop", "../unknown", 1),
		"invalid week":           strings.Replace(currentJSON, "2026-12-14", "2026-12-15", 1),
		"invalid timestamp":      strings.Replace(currentJSON, "06:00:00Z", "06:00:00+01:00", 1),
		"noncanonical timestamp": strings.Replace(currentJSON, "06:00:00Z", "06:00:00,1Z", 1),
		"null boolean":           strings.Replace(currentJSON, "true", "null", 1),
		"non-boolean":            strings.Replace(currentJSON, "true", "1", 1),
		"null controls":          currentJSON[:strings.Index(currentJSON, "[")] + "null}",
		"null control":           strings.Replace(currentJSON, `{"id": "stale", "status": "stale"}`, "null", 1),
		"invalid control id":     strings.Replace(currentJSON, `"id": "stale"`, `"id": "é"`, 1),
		"invalid status":         strings.Replace(currentJSON, `"status": "stale"`, `"status": "pending"`, 1),
		"duplicate control id":   strings.Replace(currentJSON, `"id": "new"`, `"id": "stale"`, 1),
		"duplicate control key":  strings.Replace(currentJSON, `"id": "new"`, `"id":"other","id":"new"`, 1),
		"extra control key":      strings.Replace(currentJSON, `"id": "new"`, `"id":"new","notes":"arbitrary"`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			if err := run(nil, strings.NewReader(input), &out, io.Discard); err == nil || out.Len() != 0 {
				t.Fatalf("expected rejection with empty stdout, got %v and %q", err, out.String())
			}
		})
	}
}

func TestReviewRejectsInvalidPreviousInput(t *testing.T) {
	for name, input := range map[string]string{
		"other service": strings.Replace(previousJSON, "preloop", "another", 1),
		"future week":   strings.Replace(previousJSON, "2026-12-07", "2026-12-21", 1),
		"future as_of":  strings.Replace(previousJSON, "2026-12-15", "2026-12-29", 1),
		"invalid shape": "{}",
	} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			err := run([]string{"-previous", writePrevious(t, input)}, strings.NewReader(currentJSON), &out, io.Discard)
			if err == nil || out.Len() != 0 {
				t.Fatalf("expected rejection with empty stdout, got %v and %q", err, out.String())
			}
		})
	}
}

func writePrevious(t *testing.T, input string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "previous.json")
	if err := os.WriteFile(path, []byte(input), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func runReview(t *testing.T, input string, args ...string) (report, string) {
	t.Helper()
	var out bytes.Buffer
	if err := run(args, strings.NewReader(input), &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	var result report
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return result, out.String()
}
