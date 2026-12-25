package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fixture = "../../internal/buyer/testdata/gaps.json"

func TestWritesReportToNewFileOnly(t *testing.T) {
	out := filepath.Join(t.TempDir(), "report.html")
	var stdout bytes.Buffer
	if err := run([]string{"-input", fixture, "-out", out}, &stdout); err != nil {
		t.Fatal(err)
	}
	page, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(page), "First-party evidence.") || stdout.Len() != 0 {
		t.Errorf("unexpected output: %d bytes in file, %d on stdout", len(page), stdout.Len())
	}
	if err := run([]string{"-input", fixture, "-out", out}, &stdout); err == nil {
		t.Error("replaced an existing file")
	}
}

func TestWritesReportToStandardOutput(t *testing.T) {
	var stdout bytes.Buffer
	if err := run([]string{"-input", fixture}, &stdout); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "Failing cases recorded") {
		t.Error("standard output lacks the report")
	}
}

func TestErrorsDoNotEchoArgumentsOrCreateOutput(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "private-marker.json")
	if err := os.WriteFile(bad, []byte(`{"public":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "report.html")
	for _, args := range [][]string{
		{},
		{"-private-marker"},
		{"-input", fixture, "private-marker"},
		{"-input", filepath.Join(dir, "private-marker-absent.json")},
		{"-input", bad, "-out", out},
	} {
		err := run(args, &bytes.Buffer{})
		if err == nil || strings.Contains(err.Error(), "private-marker") {
			t.Errorf("%v: error %v", args, err)
		}
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Error("output file created for rejected input")
	}
}
