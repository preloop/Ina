package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
)

const demoSHA = "0123456789abcdef0123456789abcdef01234567"

func fixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile("../../testdata/governance/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(data), "2026-12-01", "2026-12-21")
}

func TestSeparateCurrentReceipt(t *testing.T) {
	sample := fixture(t, "demo")
	args := []string{"-previous", writePrevious(t, previousJSON)}
	base, plain := runReview(t, currentJSON, args...)
	if strings.Contains(plain, "governance_receipt") {
		t.Fatal("optional field present without flags")
	}
	args = append(args, "-governance", writePrevious(t, sample), "-oss-sha", demoSHA)
	got, raw := runReview(t, currentJSON, args...)
	r := got.Governance
	if r == nil || r.Status != "matched" || r.HostedCoverage || r.Snapshot != "current_test" ||
		r.ObservedFrom != "2026-12-21T10:00:00Z" || r.ObservedThrough != "2026-12-21T10:03:00Z" ||
		r.ExpiresAt != "2026-12-29T10:00:00Z" || r.SourceSHA != demoSHA ||
		r.EvidenceSHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(sample))) ||
		r.TestVersion == "" || r.EvaluatorVersion == "" || len(r.Key) != 64 ||
		!strings.Contains(got.SuggestedImprovement.Action, "redacted operational sample") ||
		strings.Contains(raw, "actor-") {
		t.Fatal(raw)
	}
	got.Governance, got.SuggestedImprovement = nil, base.SuggestedImprovement
	if !reflect.DeepEqual(got, base) {
		t.Fatal("test evidence altered engine comparison or closure eligibility")
	}
	for _, tc := range []struct{ at, status string }{
		{"2026-12-21T10:03:00Z", "matched"},
		{"2026-12-29T10:00:00Z", "matched"},
		{"2026-12-29T10:00:00.000000001Z", "needs_test"},
		{"2026-12-21T10:02:59Z", "needs_test"},
	} {
		input := strings.Replace(currentJSON, "2026-12-22T06:00:00Z", tc.at, 1)
		next, _ := runReview(t, input, args...)
		if next.Governance.Status != tc.status || (next.Governance.Key == r.Key) != (tc.status == "matched") {
			t.Errorf("%s: %+v", tc.at, next.Governance)
		}
	}
	for _, changed := range []string{
		strings.ReplaceAll(sample, "policy-2", "policy-3"),
		strings.ReplaceAll(sample, "test-1", "test-2"),
	} {
		next, _ := runReview(t, currentJSON, "-governance", writePrevious(t, changed), "-oss-sha", demoSHA)
		if next.Governance.Status != "matched" || next.Governance.Key == r.Key {
			t.Fatal("new binding reused old recommendation")
		}
	}
}

func TestFreshTestRequests(t *testing.T) {
	s := fixture(t, "demo")
	var missing map[string]json.RawMessage
	if err := json.Unmarshal([]byte(s), &missing); err != nil {
		t.Fatal(err)
	}
	delete(missing, "read")
	data, err := json.Marshal(missing)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ sample, sha, reason string }{
		{s, strings.Repeat("a", 40), "revision"},
		{fixture(t, "incomplete"), demoSHA, "one request"},
		{strings.Replace(s, "10:02:00", "10:01:00", 1), demoSHA, "strict order"},
		{strings.Replace(s, "policy-2", "policy-3", 1), demoSHA, "matching the policy"},
		{strings.Replace(s, "actor-2", "private-string", 1), demoSHA, "distinct actor"},
		{string(data), demoSHA, "dated read"},
	} {
		got, raw := runReview(t, currentJSON, "-governance", writePrevious(t, tc.sample), "-oss-sha", tc.sha)
		if got.Governance.Status != "needs_test" || !strings.Contains(got.Governance.Reason, tc.reason) ||
			!strings.Contains(got.SuggestedImprovement.Action, "fresh") || strings.Contains(raw, "private-string") {
			t.Fatal(raw)
		}
	}
}

func TestInvalidReceiptInput(t *testing.T) {
	path := writePrevious(t, `{"private-string":true}`)
	for _, args := range [][]string{
		{"-oss-sha", demoSHA}, {"-governance", path}, {"-governance="},
		{"-governance", path, "-oss-sha", demoSHA},
		{"-governance", writePrevious(t, fixture(t, "demo")), "-oss-sha", "abc"},
	} {
		var out bytes.Buffer
		err := run(args, strings.NewReader(currentJSON), &out, io.Discard)
		if err == nil || out.Len() != 0 || strings.Contains(err.Error(), "private-string") {
			t.Fatal("expected bounded error and empty output")
		}
	}
}
