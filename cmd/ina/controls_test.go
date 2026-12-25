package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestControlsCheck(t *testing.T) {
	const path = "../../testdata/controls/demo.json"
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	var out bytes.Buffer
	if controls([]string{"check", "-input", path}, &out, now) != 0 {
		t.Fatal("valid input rejected")
	}
	for _, s := range []string{"approval@v1 / pass / owner=team-1 / evidence_expires=2026-12-26", "policy@v1 / fail", "scope@v1 / unknown", "history@v1 / expired / owner=team-4 / evidence_expires=2026-12-21", "excepted / underlying=fail / exception_expires=2027-01-02"} {
		if !strings.Contains(out.String(), s) {
			t.Error(s)
		}
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"{}", "null", string(body) + "{}", strings.Replace(string(body), `"platform"`, `"PLATFORM":"x","platform"`, 1),
		strings.Replace(string(body), `"title"`, `"extra"`, 1), strings.Replace(string(body), "team-1", "hidden\u001b", 1),
		strings.Replace(string(body), "2027-01-02", "2028-01-02", 1), strings.Replace(string(body), `"pass"`, `"hidden"`, 1)} {
		tmp := putFile(t, filepath.Join(t.TempDir(), "input.json"), bad)
		out.Reset()
		if controls([]string{"check", "--input", tmp}, &out, now) == 0 || strings.Contains(out.String(), "hidden") || strings.Contains(out.String(), "owner=") {
			t.Fatal("invalid input or partial output")
		}
	}
}
