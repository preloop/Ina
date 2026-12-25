package governance

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	hostedFile = "../../testdata/governance/hosted.json"
	pin        = "0123456789abcdef0123456789abcdef01234567"
	clock      = "2026-12-01T10:06:00Z"
)

func readFixture(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func tempRecord(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "evidence.json")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func encode(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func evaluateFixture(t *testing.T, file, revision, asOf string) Receipt {
	t.Helper()
	r, err := EvaluateHosted(demo, file, revision, "demo", timestamp(asOf))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func expectGap(t *testing.T, r Receipt, gap string) {
	t.Helper()
	if r.HostedCoverage || r.Status != "needs_evidence" || len(r.Gaps) == 0 ||
		r.Reason != r.Gaps[0] || !strings.Contains(strings.Join(r.Gaps, "\n"), gap) {
		t.Fatalf("expected gap %q, got %+v", gap, r)
	}
}

func TestHostedCases(t *testing.T) {
	var cases []struct {
		Name, Gap, Pin, Timing string
		AsOf                   string `json:"as_of"`
		Replace                map[string]json.RawMessage
	}
	if err := json.Unmarshal(readFixture(t, "../../testdata/governance/hosted-cases.json"), &cases); err != nil {
		t.Fatal(err)
	}
	var base map[string]json.RawMessage
	if err := json.Unmarshal(readFixture(t, hostedFile), &base); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			if tc.Pin == "" {
				tc.Pin = pin
			}
			if tc.AsOf == "" {
				tc.AsOf = clock
			}
			record := maps.Clone(base)
			maps.Copy(record, tc.Replace)
			file := tempRecord(t, encode(t, record))
			r := evaluateFixture(t, file, tc.Pin, tc.AsOf)
			if tc.Gap != "" {
				expectGap(t, r, tc.Gap)
			} else if !r.HostedCoverage || len(r.Gaps) != 0 || r.Status != "verified" ||
				r.Snapshot != "hosted_sample" || r.DecisionMode != "scripted" ||
				r.FinalEvent != "completion" || r.ExecutionKind != "original_call" {
				t.Fatalf("unexpected result %+v", r)
			}
			if tc.Timing == "after" {
				_, html := hostedReport(t, file)
				if r.DeploymentTiming != "after" || r.ObservedThrough != "2026-12-01T10:05:01.100000Z" ||
					!strings.Contains(html, "observed after the sample") {
					t.Fatal(html)
				}
			}
		})
	}
}

func TestHostedBindingsAndTime(t *testing.T) {
	r := evaluateFixture(t, hostedFile, pin, clock)
	if !r.HostedCoverage || r.DeploymentTiming != "during" ||
		r.ObservedFrom != "2026-12-01T09:59:59.900000Z" || r.ObservedThrough != "2026-12-01T10:05:00.000000Z" ||
		r.ExpiresAt != "2026-12-09T09:59:59.900000Z" ||
		r.EvidenceSHA256 != fmt.Sprintf("%x", sha256.Sum256(readFixture(t, hostedFile))) ||
		r.InputSHA256 != fmt.Sprintf("%x", sha256.Sum256(readFixture(t, demo))) {
		t.Fatal(r)
	}
	for _, when := range []string{r.ObservedThrough, r.ExpiresAt} {
		if next := evaluateFixture(t, hostedFile, pin, when); !next.HostedCoverage || next.Key != r.Key {
			t.Fatal(next)
		}
	}
	future := evaluateFixture(t, hostedFile, pin, "2026-12-01T10:04:59.999999999Z")
	expectGap(t, future, "after as_of")
	stale := evaluateFixture(t, hostedFile, pin, "2026-12-09T09:59:59.900000001Z")
	expectGap(t, stale, "eight days")
	other := tempRecord(t, append(readFixture(t, hostedFile), '\n'))
	if next := evaluateFixture(t, other, pin, clock); !next.HostedCoverage || next.Key == r.Key ||
		future.Key == r.Key || stale.Key == r.Key {
		t.Fatal("key did not bind evidence and outcome")
	}
	input := tempRecord(t, append(readFixture(t, demo), '\n'))
	mismatch, err := EvaluateHosted(input, hostedFile, pin, "demo", timestamp(clock))
	if err != nil {
		t.Fatal(err)
	}
	expectGap(t, mismatch, "input SHA-256")
}

func validRecord(t *testing.T) hostedEvidence {
	t.Helper()
	var e hostedEvidence
	if err := json.Unmarshal(readFixture(t, hostedFile), &e); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestHostedJoins(t *testing.T) {
	for _, tc := range []struct {
		name, gap string
		change    func(*hostedEvidence)
	}{
		{"version", "version 2", func(e *hostedEvidence) { e.Version = 1 }},
		{"image", "image digest", func(e *hostedEvidence) { e.Deployment.ImageDigest = "tag" }},
		{"source", "current revision", func(e *hostedEvidence) { e.Deployment.SourceSHA = strings.Repeat("a", 40) }},
		{"deployment time", "during or after", func(e *hostedEvidence) { e.Deployment.Timing = "after" }},
		{"method", "how", func(e *hostedEvidence) { e.Deployment.Method = "" }},
		{"credential", "credential", func(e *hostedEvidence) { e.Credential.Agent = "actor-3" }},
		{"assignment", "assignment", func(e *hostedEvidence) { e.Assignment.ID = "assignment-2" }},
		{"tools", "tool set", func(e *hostedEvidence) { e.ToolSet.WriteTool = "tool-4" }},
		{"before", "before selection", func(e *hostedEvidence) { e.Selection.Before = selection{} }},
		{"between", "between selection", func(e *hostedEvidence) { e.Selection.Between.RevisionDigest = e.Deployment.ImageDigest }},
		{"after", "after selection", func(e *hostedEvidence) { e.Selection.After.ToolSet = "set-4" }},
		{"order", "Bracket", func(e *hostedEvidence) { e.Selection.Between = e.Selection.After }},
		{"read audit", "distinct audit", func(e *hostedEvidence) { e.Read.Audit = e.Hold.Audit }},
		{"hold", "distinct request", func(e *hostedEvidence) { e.Hold.Request = "req-7" }},
		{"vote request", "approval vote", func(e *hostedEvidence) { e.Votes[0].Request = "req-1" }},
		{"vote mode", "scripted", func(e *hostedEvidence) { e.Votes[0].Scripted = nil }},
		{"vote time", "exact time", func(e *hostedEvidence) { e.Votes[0].At = e.Execution.At }},
		{"original audit", "original call", func(e *hostedEvidence) { e.Execution.Audit = "audit-9" }},
		{"event audit", "distinct audit", func(e *hostedEvidence) { e.Execution.Kind = "event" }},
		{"approved request", "approved request", func(e *hostedEvidence) { e.Execution.ApprovedRequest = "req-3" }},
		{"early", "follow", func(e *hostedEvidence) { e.Execution.At = e.Votes[0].At }},
		{"late", "Completion", func(e *hostedEvidence) { e.Execution.At = e.Declined.At }},
		{"missing kind", "final decision", func(e *hostedEvidence) { e.Execution.FinalEvent = "" }},
		{"receiver time", "receiver counts", func(e *hostedEvidence) { e.Receiver.ObservedAt = e.Votes[0].At }},
		{"marker", "markers", func(e *hostedEvidence) { e.Receiver.DeclinedMarker = e.Hold.Marker }},
		{"missing count", "before the vote", func(e *hostedEvidence) { e.Receiver.BeforeVoteCount = nil }},
		{"early count", "before the vote", func(e *hostedEvidence) { *e.Receiver.BeforeVoteCount = 1 }},
		{"missing decline count", "declined markers", func(e *hostedEvidence) { e.Receiver.DeclinedCount = nil }},
		{"refusal", "tool_not_in_set", func(e *hostedEvidence) { e.Refused.Reason = "denied" }},
		{"in set", "out-of-set", func(e *hostedEvidence) { e.Refused.Tool = e.ToolSet.ReadTool }},
		{"request reuse", "distinct request", func(e *hostedEvidence) { e.Declined.Request = e.Hold.Request }},
		{"decline", "terminal decline", func(e *hostedEvidence) { e.Declined.Terminal = "pending" }},
		{"missing execution flag", "without execution", func(e *hostedEvidence) { e.Declined.Executed = nil }},
		{"executed", "without execution", func(e *hostedEvidence) { *e.Declined.Executed = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := validRecord(t)
			tc.change(&e)
			r := evaluateFixture(t, tempRecord(t, encode(t, e)), pin, clock)
			expectGap(t, r, tc.gap)
		})
	}
}

func hostedReport(t *testing.T, file string) (string, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "out.html")
	args := []string{"-input", demo, "-hosted-evidence", file, "-oss-sha", pin, "-as-of", clock, "-out", path}
	var out bytes.Buffer
	if err := Run(args, &out); err != nil {
		t.Fatal(err)
	}
	return out.String(), string(readFixture(t, path))
}

func TestHostedReport(t *testing.T) {
	out, html := hostedReport(t, hostedFile)
	if !strings.Contains(out, "scripted") || !strings.Contains(html, "No explicit release") ||
		!strings.Contains(html, "population coverage") || !strings.Contains(html, ".120000Z") {
		t.Fatal(html)
	}
	e := validRecord(t)
	e.Execution.Kind, e.Execution.Audit = "event", "audit-6"
	e.Execution.FinalEvent, e.Execution.At = "release", "2026-12-01T10:03:00.000000001Z"
	*e.Votes[0].Scripted = false
	out, html = hostedReport(t, tempRecord(t, encode(t, e)))
	if !strings.Contains(out, "attended") || !strings.Contains(html, "Explicit release") ||
		!strings.Contains(html, "recorded separately") || !strings.Contains(html, ".000000001Z") {
		t.Fatal(html)
	}
	e.Execution.At = "2026-12-01T10:02:59Z"
	e.Read.Credential = "private-string"
	e.Receiver.ApprovedCount = nil
	out, html = hostedReport(t, tempRecord(t, encode(t, e)))
	if !strings.Contains(out, "incomplete") || strings.Contains(html+out, "private-string") ||
		!strings.Contains(html, "cannot precede an explicit release") ||
		!strings.Contains(html, "scoped credential") || !strings.Contains(html, "exactly one approved") ||
		strings.Contains(html, "One sample verified") {
		t.Fatal(html)
	}
}

func TestHostedRejectAmbiguity(t *testing.T) {
	data := string(readFixture(t, hostedFile))
	for _, bad := range []string{
		"null", data + "{}", strings.Replace(data, "scripted", "Scripted", 1),
		strings.Replace(data, `"scripted": true`, `"scripted":false,"scripted":true`, 1),
		strings.Replace(data, `"before_vote_count": 0`, `"before_vote_count":"0"`, 1),
		strings.Replace(data, "{", `{"raw":"private-string",`, 1),
	} {
		r := evaluateFixture(t, tempRecord(t, []byte(bad)), pin, clock)
		expectGap(t, r, "format")
		if bytes.Contains(encode(t, r), []byte("private-string")) {
			t.Fatal("unvalidated value in receipt")
		}
	}
}

func TestHostedRechecksBoundDecisions(t *testing.T) {
	s, err := parse(readFixture(t, demo))
	if err != nil {
		t.Fatal(err)
	}
	s.Source = "test"
	s.Hold.At = "2026-12-01T10:01:59.999999999Z"
	s.Approval.At = "2026-12-01T10:02:00.000000Z"
	s.Release.At = "2026-12-01T10:02:00.000000001Z"
	e := validRecord(t)
	e.Votes[0].At, e.Execution.At = s.Approval.At, s.Release.At
	check := func() Receipt {
		t.Helper()
		data := encode(t, s)
		e.InputSHA256 = fmt.Sprintf("%x", sha256.Sum256(data))
		r, err := EvaluateHosted(tempRecord(t, data), tempRecord(t, encode(t, e)), pin, "demo", timestamp(clock))
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := check(); !r.HostedCoverage || r.ExecutedAt != s.Release.At {
		t.Fatal(r)
	}
	s.Release.Request = "req-7"
	expectGap(t, check(), "one request")
	s.Approval.Actor = "untrusted-value"
	r := check()
	expectGap(t, r, "distinct actor")
	if bytes.Contains(encode(t, r), []byte("untrusted-value")) {
		t.Fatal("unvalidated decision in receipt")
	}
	s.Sanitized = false
	expectGap(t, check(), "sanitized")
}

func TestHostedReportFlags(t *testing.T) {
	dir := t.TempDir()
	base := []string{"-input", demo, "-out", filepath.Join(dir, "report.html")}
	for _, args := range [][]string{
		{"-hosted-evidence", hostedFile},
		{"-hosted-evidence=", "-oss-sha", pin},
		{"-hosted-evidence", hostedFile, "-oss-sha", pin, "-as-of", "2026-12-01"},
		{"-oss-sha", pin},
	} {
		var out bytes.Buffer
		if Run(append(base, args...), &out) == nil || out.Len() != 0 {
			t.Fatal("expected an error with no local fallback")
		}
	}
}
