package governance

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const demo = "../../testdata/governance/demo.json"

func TestDecisionGaps(t *testing.T) {
	data, err := os.ReadFile(demo)
	if err != nil {
		t.Fatal(err)
	}
	good, err := parse(data)
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*sample){
		"no hold":       func(s *sample) { s.Hold = event{} },
		"no approval":   func(s *sample) { s.Approval = event{} },
		"no release":    func(s *sample) { s.Release = event{} },
		"revision":      func(s *sample) { s.Approval.Revision = "policy-3" },
		"agent":         func(s *sample) { s.Hold.Agent = "actor-3" },
		"scope":         func(s *sample) { s.Release.Scope = "test-2" },
		"commit":        func(s *sample) { s.Approval.Commit = "" },
		"assignment":    func(s *sample) { s.Hold.Dataset = "data-4" },
		"tool":          func(s *sample) { s.Release.Tool = s.Policy.ReadTool },
		"operation":     func(s *sample) { s.Approval.Operation = "read" },
		"denied":        func(s *sample) { s.Approval.Decision = "deny" },
		"self":          func(s *sample) { s.Approval.Actor = s.Hold.Actor },
		"anonymous":     func(s *sample) { s.Approval.Actor = "" },
		"swapped actor": func(s *sample) { s.Release.Actor = s.Approval.Actor },
		"request":       func(s *sample) { s.Release.Request = "req-3" },
		"reused":        func(s *sample) { s.Read.Request = s.Hold.Request },
		"missing time":  func(s *sample) { s.Approval.At = "" },
		"late":          func(s *sample) { s.Approval.At = "2026-12-01T10:05:00Z" },
		"tie":           func(s *sample) { s.Hold.At = s.Approval.At },
	} {
		s := good
		change(&s)
		if r, w := s.gaps(); r != "" || w == "" {
			t.Errorf("%s: unexpected gaps %q %q", name, r, w)
		}
	}
	for _, read := range []event{{}, good.Release, good.Read} {
		s := good
		s.Read = read
		s.Read.Dataset = "data-4"
		if r, _ := s.gaps(); r == "" {
			t.Error("unmatched read")
		}
	}
}

func TestRejectAmbiguousOrUntrustedInput(t *testing.T) {
	data, err := os.ReadFile(demo)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		string(data) + "{}",
		strings.Replace(string(data), "true", "false", 1),
		strings.Replace(string(data), "synthetic", "production", 1),
		strings.Replace(string(data), "policy-2", "", 1),
		strings.Replace(string(data), "require_approval", "allow", 1),
		strings.Replace(string(data), "tool-1", "https://example.invalid", 1),
		strings.Replace(string(data), "{", `{"raw":"marker",`, 1),
		strings.Replace(string(data), "{", `{"source":"test",`, 1),
		strings.Replace(string(data), "{", `{"Source":"test",`, 1),
		strings.Replace(string(data), `"approval":`, `"approval":null,"approval":`, 1),
	} {
		if _, err := parse([]byte(bad)); err == nil || strings.Contains(err.Error(), "marker") {
			t.Fatal("unsafe input handling")
		}
	}
}

func TestPrivateReport(t *testing.T) {
	for file, want := range map[string]string{demo: "matched", "../../testdata/governance/incomplete.json": "incomplete"} {
		path := filepath.Join(t.TempDir(), "report.html")
		args := []string{"-input", file, "-out", path}
		var out bytes.Buffer
		if err := Run(args, &out); err != nil {
			t.Fatal(err)
		}
		if out.String() != "Synthetic demonstration · assigned read matched · approval-gated write "+want+"\n" {
			t.Fatal(out.String())
		}
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatal("expected private file")
		}
		data, err := os.ReadFile(path)
		html := string(data)
		if err != nil || !strings.Contains(html, "Synthetic demonstration") || !strings.Contains(html, "default-src 'none'") || strings.Contains(html, "approved the same request") != (want == "matched") {
			t.Fatal("unexpected report")
		}
		if Run(args, &out) == nil {
			t.Fatal("overwrote report")
		}
	}
}

func TestSameSecondDecisions(t *testing.T) {
	data, err := os.ReadFile(demo)
	if err != nil {
		t.Fatal(err)
	}
	s, err := parse(data)
	if err != nil {
		t.Fatal(err)
	}
	const second = "2026-12-01T10:01:00"
	s.Hold.At = second + ".123Z"
	s.Approval.At = second + ".123001Z"
	s.Release.At = second + ".123001001Z"
	if _, gap := s.gaps(); gap != "" {
		t.Fatal(gap)
	}
	for _, suffix := range []string{".123000Z", ".122999Z", ".123001001Z", ".1230010001Z", ".1230001+00:00", ",1230001Z"} {
		s.Approval.At = second + suffix
		if _, gap := s.gaps(); gap == "" {
			t.Errorf("accepted approval %s", suffix)
		}
	}
}
