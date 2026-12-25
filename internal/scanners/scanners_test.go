package scanners

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fake(t *testing.T, body string) func(string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "fake-tool")
	script := "#!/bin/sh\nset -eu\n" + `
test -z "${INA_PRIVATE-}"
test "$HOME" -ef "$PWD"
test "$PATH" = "/usr/bin:/bin"
echo hidden >&2
` + body + "\n"
	if os.WriteFile(bin, []byte(script), 0700) != nil {
		t.Fatal("synthetic tool")
	}
	return func(string) string { return bin }
}

func TestScannerAdapters(t *testing.T) {
	t.Setenv("INA_PRIVATE", "hidden")
	root := t.TempDir()
	dir := filepath.Join(root, ".github", "workflows")
	if os.MkdirAll(dir, 0700) != nil || os.WriteFile(filepath.Join(dir, "check.yml"), []byte("synthetic"), 0600) != nil {
		t.Fatal("fixture")
	}
	for _, tc := range []struct{ tool, script, status string }{
		{"gitleaks", `test "$1" = dir && test "$3" = defaults.toml || exit 1
test -s defaults.toml
echo hidden`, "pass"},
		{"gitleaks", "echo hidden; exit 23", "fail"},
		{"gitleaks", "exit 1", "unknown"},
		{"zizmor", `test "$1" = --offline && test "$2" = --strict-collection || exit 1
test -s defaults.yml
echo '[]'`, "pass"},
		{"zizmor", `echo '[{"ident":"hidden","desc":"hidden"}]'`, "fail"},
		{"zizmor", "echo null", "unknown"},
		{"zizmor", "echo '[{}]'", "unknown"},
		{"zizmor", "echo '[]'; exit 2", "unknown"},
		{"zizmor", "printf '%1100000s' ' '; echo '[]'", "unknown"},
		{"scorecard", `test "$1" = --repo=github.com/sample/demo
echo '{"repo":{"name":"github.com/sample/demo"},"checks":[{"name":"Branch-Protection","score":10,"reason":"hidden"}]}'`, "pass"},
		{"scorecard", `echo '{"repo":{"name":"github.com/sample/demo"},"checks":[{"name":"Branch-Protection","score":3}]}'`, "fail"},
		{"scorecard", `echo '{"repo":{"name":"github.com/sample/demo"},"checks":[{"name":"Branch-Protection","score":-1}]}'`, "unknown"},
		{"scorecard", `echo '{"repo":{"name":"github.com/sample/other"},"checks":[{"name":"Branch-Protection","score":10}]}'`, "unknown"},
	} {
		target := root
		if tc.tool == "scorecard" {
			target = "github.com/sample/demo"
		}
		got := run(t.Context(), tc.tool, target, fake(t, tc.script))
		if got.Status != tc.status || strings.Contains(got.Detail, "hidden") {
			t.Errorf("%s got %s want %s", tc.tool, got.Status, tc.status)
		}
	}
}

func TestNoImplicitExecution(t *testing.T) {
	root := t.TempDir()
	if result := run(t.Context(), "gitleaks", root, func(string) string { return "" }); result.Status != "unknown" {
		t.Fatal("missing tool")
	}
	if result := run(t.Context(), "zizmor", root, fake(t, "echo '[]'")); result.Status != "unknown" {
		t.Fatal("missing inputs")
	}
	if got := Scorecard(t.Context(), "github.com/sample/demo", false); got.Status != "unknown" {
		t.Fatal("missing consent")
	}
	for _, bad := range []string{"", "--arg", "https://example.invalid", "github.com/user/repo@ref", "github.com/user/..", "github.com/sample/demo\n"} {
		if PublicTarget(bad) {
			t.Fatal("invalid public target")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got := run(ctx, "gitleaks", root, fake(t, "exit 0")); got.Status != "unknown" {
		t.Fatal("canceled scanner")
	}
}
