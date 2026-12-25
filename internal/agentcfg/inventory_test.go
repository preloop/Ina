package agentcfg

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func put(t *testing.T, dir, name, body string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if os.MkdirAll(filepath.Dir(p), 0700) != nil || os.WriteFile(p, []byte(body), 0600) != nil {
		t.Fatal("fixture")
	}
}

func inspect(t *testing.T, dir string) Inventory {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	return Inspect(root)
}

func contains(inv Inventory, id, status string) bool {
	return slices.ContainsFunc(inv.Signals(), func(s Signal) bool { return s.ID == id && s.Status == status })
}

func TestHarnessInventory(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		".claude/settings.json": `{"permissions":{"allow":["Bash(*)"],"defaultMode":"bypassPermissions"},"hooks":{"PreToolUse":[{"hooks":[{"type":"command","command":"hidden"}]}]},"env":{"ANTHROPIC_API_KEY":"hidden"},"hidden":"hidden"}`,
		"CLAUDE.md":             "@docs/plan.md\n[missing](hidden.md)\n",
		"docs/plan.md":          "hidden",
		".codex/config.toml": `approval_policy = "on-request" # hidden
sandbox_mode = 'workspace-write'
[model_providers.hidden]
base_url = "https://hidden.invalid"
env_key = "hidden"
[mcp_servers.hidden]
url = "https://hidden.invalid"
bearer_token_env_var = "hidden"`,
		"AGENTS.md":                "hidden",
		".cursor/rules/hidden.mdc": "hidden",
		".cursor/mcp.json":         `{"mcpServers":{"hidden":{"url":"http://hidden:hidden@hidden.invalid/?token=hidden","headers":{"Authorization":"Bearer ${env:hidden}"}}}}`,
		".github/instructions/hidden.instructions.md": "hidden",
		".vscode/mcp.json":                            `{"servers":{"hidden":{"command":"hidden","args":["--token=hidden"],"env":{"hidden":"${input:hidden}"}}}}`,
		".mcp.json":                                   `{"mcpServers":{"hidden":{"command":"hidden","args":["--api-key","hidden"]}}}`,
	} {
		put(t, dir, name, body)
	}
	inv := inspect(t, dir)
	if len(inv.Files) != 9 || !reflect.DeepEqual(inv, inspect(t, dir)) {
		t.Fatal("inconsistent inventory")
	}
	for _, f := range inv.Files {
		if f.Incomplete {
			t.Fatal(f.Location)
		}
	}
	data, _ := json.Marshal(inv)
	if strings.Contains(string(data), "hidden") {
		t.Fatal("untrusted text escaped")
	}
	if strings.Count(string(data), `"referenced"`) != 4 || strings.Count(string(data), `"inline"`) != 6 {
		t.Fatal("credential classification")
	}
	for id, status := range map[string]string{"AIG-06": "fail", "AIG-07": "fail", "AIG-08": "fail", "AIG-09": "pass", "AIG-10": "fail", "AIG-11": "pass", "AIG-12": "fail", "AIG-13": "pass"} {
		if !contains(inv, id, status) {
			t.Error(id, status)
		}
	}
}

func TestScopesAndRestrictedModes(t *testing.T) {
	dir, home, system := t.TempDir(), t.TempDir(), t.TempDir()
	put(t, dir, ".claude/settings.json", `{"permissions":{"allow":["Bash(go test:*)"],"defaultMode":"plan"},"env":{"ANTHROPIC_BASE_URL":"https://example.invalid"}}`)
	put(t, home, ".codex/config.toml", "approval_policy='never'\nsandbox_mode='danger-full-access'")
	put(t, system, "managed-settings.json", `{"dangerouslySkipPermissions":true}`)
	put(t, system, "managed-settings.d/hidden.json", `{"disableAllHooks":true}`)
	inv := inspect(t, dir)
	if len(inv.Files) != 1 || !contains(inv, "AIG-06", "pass") || !contains(inv, "AIG-11", "fail") || !contains(inv, "AIG-09", "pass") {
		t.Fatal("checkout scope")
	}
	inv.AddUser(home, system)
	if len(inv.Files) != 4 || !contains(inv, "AIG-06", "fail") || !contains(inv, "AIG-10", "fail") || !contains(inv, "AIG-13", "fail") || !contains(inv, "AIG-09", "fail") {
		t.Fatal("wider scope")
	}
}

func TestIncompleteAndUnsafe(t *testing.T) {
	for name, body := range map[string]string{
		"mcp.json":                        `{"servers":{},"servers":{}}`,
		".mcp.json":                       `{"mcpServers":null}`,
		".claude/settings.json":           `{"permissions":{"allow":false}}`,
		".claude/settings.local.json":     `{"permissions":{"defaultMode":"hidden"}}`,
		".codex/config.toml":              "approval_policy = 'never'\napproval_policy = 'on-request'",
		".cursor/mcp.json":                strings.Repeat("x", 1<<20+1),
		".github/copilot-instructions.md": "",
	} {
		dir := t.TempDir()
		put(t, dir, name, body)
		inv := inspect(t, dir)
		if len(inv.Files) != 1 || !inv.Files[0].Incomplete || !contains(inv, "AIG-07", "unknown") {
			t.Fatal(name)
		}
	}
	dir := t.TempDir()
	put(t, dir, "AGENTS.md", "@../escape.md @nested/note.md @link.md\n~~~\n@absent.md\n~~~\n")
	put(t, dir, "nested/.git", "hidden")
	put(t, dir, "other.md", "hidden")
	if os.Symlink("other.md", filepath.Join(dir, "link.md")) != nil ||
		os.Symlink("other.md", filepath.Join(dir, ".mcp.json")) != nil ||
		os.Link(filepath.Join(dir, "other.md"), filepath.Join(dir, "CLAUDE.md")) != nil {
		t.Fatal("fixture")
	}
	inv := inspect(t, dir)
	if len(inv.Files) != 3 || !inv.Files[0].Incomplete || !inv.Files[1].Incomplete ||
		inv.Files[2].Unresolved != 3 || inv.Files[2].Missing != 0 {
		t.Fatal("unsafe evidence accepted")
	}
}

func TestCodexTablesAndReferences(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, ".codex/config.toml", `model_instructions_file="docs/policy.md"
[mcp_servers.demo]
command = "hidden"
args = ['--token', '${HIDDEN}']
env = { API_KEY = "hidden" }
[mcp_servers.other]
url = "http://example.invalid"
[mcp_servers.other.http_headers]
Authorization = "hidden"`)
	put(t, dir, "docs/policy.md", "hidden")
	put(t, dir, "AGENTS.md", "[Policy](docs/policy.md#tests)")
	inv := inspect(t, dir)
	if inv.Files[0].Incomplete || len(inv.Files[0].Credentials) != 3 || !contains(inv, "AIG-07", "fail") ||
		!contains(inv, "AIG-12", "pass") || contains(inv, "AIG-12", "unknown") {
		t.Fatal("Codex configuration")
	}
}
