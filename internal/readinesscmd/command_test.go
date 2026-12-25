package readinesscmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadinessPath(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		var b bytes.Buffer
		if err := Run(args, &b); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	input := filepath.Join(dir, "input.json")
	if err := os.WriteFile(input, []byte(run("demo", "-input")), 0o600); err != nil {
		t.Fatal(err)
	}
	for command, marker := range map[string]string{"workbook": "Applicability review", "report": "no activity", "next": "Type II"} {
		out := filepath.Join(dir, command+".md")
		run(command, "-input", input, "-out", out)
		body, err := os.ReadFile(out)
		if err != nil || !strings.Contains(string(body), marker) || run(command, "-input", input) != string(body) {
			t.Errorf("different output for %s", command)
		}
		if err := Run([]string{command, "-input", input, "-out", out}, &bytes.Buffer{}); err == nil {
			t.Errorf("%s overwrote file", command)
		}
	}
	zip := filepath.Join(dir, "review.zip")
	run("export", "-input", input, "-out", zip, "-recipient", "reviewer-001", "-expires", "2099-01-01")
	if !strings.Contains(run("verify", "-input", zip, "-recipient", "reviewer-001"), "First-party readiness only") {
		t.Fatal("missing boundary")
	}
	for _, args := range [][]string{
		{"verify", "-input", zip, "-recipient", "reviewer-002"},
		{"verify", "-input", zip, "-recipient", "reviewer-001", "-expires", "2099-01-02"},
		{"export", "-input", input, "-out", zip, "-recipient", "private-marker", "-expires", "2099-01-01"},
		{"export", "-input", input, "-recipient", "reviewer-001"},
		{"next", "-input", filepath.Join(dir, "private-marker")},
	} {
		var b bytes.Buffer
		if err := Run(args, &b); err == nil || strings.Contains(err.Error(), "private-marker") || strings.Contains(err.Error(), dir) || b.Len() != 0 {
			t.Fatal("invalid command accepted or echoed arguments")
		}
	}
}
