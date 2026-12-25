package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCIMarkdownOffline(t *testing.T) {
	setup(t)
	root := t.TempDir()
	traffic := new(capture)
	putFile(t, filepath.Join(root, "SECURITY.md"), "private-marker @everyone | <details>")
	putFile(t, filepath.Join(root, ".gitlab-ci.yml"), "checks:\n  stage: test\n")
	check := func(want int, need string, extra ...string) {
		t.Helper()
		var out bytes.Buffer
		parent := t.TempDir()
		revision := strings.Repeat("a", 40)
		args := []string{"ci", root, "--markdown", "--revision", revision, "--out", parent}
		got := execute(append(args, extra...), nil, &out, traffic)
		if got != want || !strings.HasPrefix(out.String(), "### Ina CI") || !strings.Contains(out.String(), need) {
			t.Fatalf("exit %d, want %d with %q\n%s", got, want, need, &out)
		}
		for _, private := range []string{root, parent, revision, "private-marker", "@everyone", "Next (", "ina-ci.txt"} {
			if strings.Contains(out.String(), private) {
				t.Fatal("private detail in summary")
			}
		}
		if len(traffic.requests) != 0 {
			t.Fatal("offline gate made a request")
		}
		files, _ := filepath.Glob(filepath.Join(parent, "ina-*", "project-1", "manifest.json"))
		if len(files) != 1 {
			t.Fatal("missing private manifest")
		}
	}

	check(6, "| ci | Yes | unknown |")
	record := filepath.Join(root, "ina-ci.txt")
	putFile(t, record, "checks-configured\nfail\n")
	check(1, "| ci | Yes | fail |")
	check(3, "No controls evaluated", "--pin", "99")
	putFile(t, record, "checks-configured\npass\n")
	putFile(t, filepath.Join(root, "ina-provenance.txt"), "revision "+strings.Repeat("a", 40)+"\nartifact-sha256 "+strings.Repeat("b", 64)+"\n")
	check(0, "3 passed · 0 failed · 1 unknown · 1 excluded", "--dependency-free")
	if err := os.Symlink("missing", filepath.Join(root, "ina-restore.txt")); err != nil {
		t.Fatal(err)
	}
	check(3, "Incomplete evaluation")
	if got := execute([]string{"scan", root, "--markdown"}, nil, io.Discard, traffic); got != 2 {
		t.Fatal("scan accepted CI-only option")
	}
}

type failingOutput struct{}

func (failingOutput) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestCIMarkdownOutputErrors(t *testing.T) {
	gate := ciGate{output: failingOutput{}}
	if gate.writeSummary(0) != 5 {
		t.Fatal("summary write failure ignored")
	}
	for _, exit := range []int{4, 5} {
		var out bytes.Buffer
		gate.output = &out
		if gate.writeSummary(exit) != exit || !strings.Contains(out.String(), "output failed") {
			t.Fatal("lost report output failure")
		}
	}
}
