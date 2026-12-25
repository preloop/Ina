package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGovernancePrivateOutput(t *testing.T) {
	dir := t.TempDir()
	input, path := filepath.Join(dir, "input.json"), filepath.Join(dir, "report.html")
	data, err := os.ReadFile("../../testdata/governance/demo.json")
	if err != nil {
		t.Fatal(err)
	}
	// An unmatched decision must never be copied into the report.
	data = bytes.ReplaceAll(data, []byte("actor-2"), []byte("https://example.invalid/marker"))
	if err := os.WriteFile(input, data, 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	args := []string{"governance", "-input", input, "-out", path}
	if run(args, strings.NewReader(""), &out) != 0 {
		t.Fatal("command failed")
	}
	html, err := os.ReadFile(path)
	if err != nil || !bytes.Contains(html, []byte("Incomplete")) ||
		bytes.Contains(html, []byte("marker")) || strings.Contains(out.String(), "marker") {
		t.Fatal("expected a redacted incomplete report")
	}
}
