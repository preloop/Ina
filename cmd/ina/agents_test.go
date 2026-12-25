package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ina.sh/ina/internal/catalog/local"
)

func TestAgentReportsAndPolicy(t *testing.T) {
	dir, outDir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	putFile(t, filepath.Join(dir, ".mcp.json"), `{"mcpServers":{"hidden":{"url":"http://hidden.invalid","env":{"KEY":"hidden"}}}}`)
	putFile(t, filepath.Join(dir, "AGENTS.md"), "@absent.md")
	putFile(t, filepath.Join(dir, "package.json"), "{}")
	if err := os.Mkdir(filepath.Join(os.Getenv("HOME"), ".codex"), 0700); err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(os.Getenv("HOME"), ".codex/config.toml"), "sandbox_mode='danger-full-access'")
	now := time.Now().UTC()
	policy := putFile(t, filepath.Join(t.TempDir(), "policy.json"), `{"owners":{"AIG-08":"team-2"},"exceptions":[{"control_id":"AIG-08","approver":"role-1","reason":"temporary","granted_at":"`+now.Add(-time.Hour).Format(time.RFC3339)+`","expires_at":"`+now.Add(time.Hour).Format(time.RFC3339)+`"}]}`)
	var out, prompt bytes.Buffer
	if agents([]string{dir, "--json", "--repository", "--out", outDir, "--policy", policy}, nil, &out, &prompt) != 0 {
		t.Fatal("report failed")
	}
	var r local.Report
	if json.Unmarshal(out.Bytes(), &r) != nil || r.Applicable != 19 || !strings.Contains(prompt.String(), "Private reports") {
		t.Fatal("invalid output", r.Applicable)
	}
	for _, suffix := range []string{"html", "pdf", "json"} {
		files, _ := filepath.Glob(filepath.Join(outDir, "ina-*", "catalog."+suffix))
		if len(files) != 1 {
			t.Fatal("missing report")
		}
		data, err := os.ReadFile(files[0])
		if err != nil {
			t.Fatal(err)
		}
		for _, text := range []string{string(data), out.String()} {
			for _, s := range []string{"AIG-08", "inline", "accepted_risk", "team-2", "unobserved", "AIG-12", "SUP-01", "npm-locks"} {
				if !strings.Contains(text, s) {
					t.Fatal("missing", s, suffix)
				}
			}
			for _, s := range []string{"hidden", "danger-full-access", "absent.md", dir} {
				if strings.Contains(text, s) {
					t.Fatal("private text in report")
				}
			}
		}
	}
}

func TestConsentAndInvalidInputs(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	if err := os.Mkdir(filepath.Join(os.Getenv("HOME"), ".claude"), 0700); err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(os.Getenv("HOME"), ".claude/settings.json"), `{"bypassPermissions":true}`)
	var out, prompt bytes.Buffer
	for _, tc := range []struct {
		opts          []string
		reply, notice string
	}{
		{[]string{"--user"}, "no\n", "system-managed"},
		{[]string{"--user"}, "yes", "system-managed"},
		{[]string{"--scorecard", "github.com/sample/demo"}, "yes\n", ""},
		{[]string{"--network"}, "yes\n", ""},
		{[]string{"--network", "--scorecard", "github.com/sample/demo"}, "no\n", "connection metadata"},
		{[]string{"--policy", putFile(t, filepath.Join(dir, "bad.json"), `{"owners":{},"owners":{"AIG-06":"hidden"}}`)}, "", "Invalid"},
		{[]string{"--policy", putFile(t, filepath.Join(dir, "unsafe.json"), `{"owners":{"AIG-06":"hidden"}}`)}, "", "Cannot evaluate"},
	} {
		out.Reset()
		prompt.Reset()
		if agents(append([]string{dir}, tc.opts...), strings.NewReader(tc.reply), &out, &prompt) != 2 ||
			!strings.Contains(prompt.String(), tc.notice) || strings.Contains(out.String()+prompt.String(), "hidden") {
			t.Fatal("consent or redaction failed")
		}
	}
	out.Reset()
	if run([]string{"agents", dir}, nil, &out) != 0 || strings.Contains(out.String(), "user/.claude") || !strings.Contains(out.String(), "AIG-06 / unknown") {
		t.Fatal("default scope")
	}
}
