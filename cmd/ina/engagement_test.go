package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEngagementCPADemo(t *testing.T) {
	for _, sample := range []struct{ audience, fixture string }{
		{"buyer", "buyer.md"}, {"handoff", "cpa-handoff.md"},
	} {
		t.Run(sample.audience, func(t *testing.T) {
			dir := t.TempDir()
			dest := filepath.Join(dir, "private-location.md")
			args := []string{"engagement", "cpa-demo", sample.audience, "-out", dest}
			var out bytes.Buffer
			if run(args, nil, &out) != 0 ||
				!strings.Contains(out.String(), "Nothing was sent.") {
				t.Fatal("expected a local draft")
			}
			info, err := os.Stat(dest)
			if err != nil || info.Mode().Perm() != 0o600 {
				t.Fatal("expected owner-only output")
			}
			want, err := os.ReadFile("../../internal/engagement/testdata/" + sample.fixture)
			if err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(dest)
			if err != nil || !bytes.Equal(got, want) {
				t.Fatal("unexpected draft for audience")
			}
			args[2] = "handoff"
			if run(args, nil, &out) != 1 {
				t.Fatal("existing destination accepted")
			}
			link := filepath.Join(dir, "private-location-link.md")
			if err := os.Symlink(dest, link); err != nil {
				t.Fatal(err)
			}
			args[4] = link
			if run(args, nil, &out) != 1 {
				t.Fatal("symlink destination accepted")
			}
			got, err = os.ReadFile(dest)
			if err != nil || !bytes.Equal(got, want) {
				t.Fatal("existing draft changed")
			}
			for _, private := range []string{"private-location", "Platform lead", "2026-07-15"} {
				if strings.Contains(out.String(), private) {
					t.Error("terminal output disclosed private content")
				}
			}
		})
	}
}

func TestEngagementCPADemoRejectsInput(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "private-location.md")
	for _, args := range [][]string{
		{"engagement"},
		{"engagement", "cpa-demo", "handoff"},
		{"engagement", "cpa-demo", "handoff", "-out", "-"},
		{"engagement", "cpa-demo", "private-location", "-out", dest},
		{"engagement", "cpa-demo", "buyer", "-input", dest},
		{"engagement", "cpa-demo", "buyer", "-out", dest, "-input", "private-location"},
	} {
		var out bytes.Buffer
		if run(args, nil, &out) != 2 || strings.Contains(out.String(), "private-location") {
			t.Fatal("expected usage without echoing arguments")
		}
	}
	if _, err := os.Lstat(dest); !os.IsNotExist(err) {
		t.Fatal("invalid arguments created output")
	}
}
