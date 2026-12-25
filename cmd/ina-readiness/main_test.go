package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ina.sh/ina/internal/readiness"
)

func runOut(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := run(args, &out)
	return out.String(), err
}

func TestStarterRoundTripsThroughReport(t *testing.T) {
	starter, err := runOut(t, "starter")
	if err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(t.TempDir(), "input.json")
	if err := os.WriteFile(input, []byte(starter), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := runOut(t, "report", "-input", input)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got, "# SOC 2 readiness worksheet: Your service\n") {
		t.Fatalf("unexpected report:\n%s", got)
	}
}

func TestDemoPrintsReportAndInput(t *testing.T) {
	got, err := runOut(t, "demo")
	if err != nil || !strings.Contains(got, "### Overdue tasks (2)") {
		t.Fatalf("demo: %v\n%s", err, got)
	}
	got, err = runOut(t, "demo", "-input")
	if err != nil || got != string(readiness.Demo) {
		t.Fatalf("demo -input: %v", err)
	}
}

func TestReportWritesPrivateFileWithoutOverwriting(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "input.json")
	if err := os.WriteFile(input, readiness.Demo, 0o600); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "report.md")
	stdout, err := runOut(t, "report", "-input", input, "-out", dest)
	if err != nil || stdout != "" {
		t.Fatalf("report: %v, stdout %q", err, stdout)
	}
	info, err := os.Stat(dest)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("report mode is %v", info.Mode().Perm())
	}
	first, _ := os.ReadFile(dest)
	if _, err := runOut(t, "report", "-input", input, "-out", dest); err == nil {
		t.Fatal("replaced an existing report")
	}
	if again, _ := os.ReadFile(dest); !bytes.Equal(first, again) {
		t.Fatal("existing report changed")
	}
}

func TestInvalidInputWritesNothingAndHidesPaths(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "synthetic-input-name.json")
	bad := strings.Replace(string(readiness.Demo), `"period_end": "2026-06-30"`, `"period_end": "2025-06-30"`, 1)
	if err := os.WriteFile(input, []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "report.md")
	_, err := runOut(t, "report", "-input", input, "-out", dest)
	if err == nil || err.Error() != "objective.period_end: must be after period_start" {
		t.Fatalf("got %v", err)
	}
	if _, statErr := os.Stat(dest); !os.IsNotExist(statErr) {
		t.Fatal("wrote a report for invalid input")
	}
	_, err = runOut(t, "report", "-input", filepath.Join(dir, "synthetic-absent-name.json"))
	if err == nil || strings.Contains(err.Error(), "synthetic") || strings.Contains(err.Error(), dir) {
		t.Fatalf("got %v", err)
	}
}

func TestUsageErrors(t *testing.T) {
	for _, args := range [][]string{nil, {"audit"}, {"starter", "x"}, {"report"}, {"report", "-input", "a", "b"}, {"demo", "-marker-flag"}} {
		_, err := runOut(t, args...)
		if err == nil || !strings.HasPrefix(err.Error(), "usage:") || strings.Contains(err.Error(), "marker") {
			t.Errorf("%v: got %v", args, err)
		}
	}
}
