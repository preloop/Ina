package main

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"ina.sh/ina/internal/review"
)

func TestOneLocalRoot(t *testing.T) {
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	root := filepath.Join(t.TempDir(), "sample")
	var out bytes.Buffer
	for _, args := range [][]string{nil, {""}, {root, root}, {root}} {
		if err := run(args, &out); err == nil || out.Len() != 0 || strings.Contains(err.Error(), root) {
			t.Fatal("expected a generic error and empty stdout")
		}
	}
	for _, args := range [][]string{
		{"init", "-q", "--template=", root},
		{"-C", root, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "fixture", "--allow-empty"},
	} {
		if err := exec.Command("git", args...).Run(); err != nil {
			t.Fatal(err)
		}
	}
	if err := run([]string{root}, &out); err != nil {
		t.Fatal(err)
	}
	var record review.Record
	if err := json.Unmarshal(out.Bytes(), &record); err != nil {
		t.Fatal(err)
	}
	if record.Repo != "sample" || len(record.SHA) != 40 || record.Dirty != "no" ||
		record.Harness != "builtin" || record.Model != "none" || len(record.Findings) == 0 || strings.Contains(out.String(), root) {
		t.Fatal("expected one local assessment without absolute paths")
	}
}
