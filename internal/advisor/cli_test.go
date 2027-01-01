package advisor

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeTool installs a shell script as a tool in a temporary home directory.
func fakeTool(t *testing.T, name, script, config string) (home, log string) {
	t.Helper()
	for _, variable := range os.Environ() {
		key, _, _ := strings.Cut(variable, "=")
		for _, prefix := range []string{"CLAUDE", "ANTHROPIC_", "CODEX_", "OPENAI_"} {
			if strings.HasPrefix(key, prefix) {
				t.Setenv(key, "")
				os.Unsetenv(key)
			}
		}
	}
	t.Setenv("TMPDIR", "/tmp")
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	log = filepath.Join(home, "log")
	bin := filepath.Join(home, ".local", "bin")
	settings := filepath.Join(home, ".claude", "settings.json")
	if name == "codex" {
		settings = filepath.Join(home, ".codex", "config.toml")
	}
	for _, dir := range []string{bin, filepath.Dir(settings)} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	script = "#!/bin/sh\nlog=" + shellLiteral(log) + "\nprintf '%s\\n' \"$*\" >> \"$log\"\n" + script
	if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	return home, log
}

func agree(asked *[]string) func(string) (bool, error) {
	return func(question string) (bool, error) { *asked = append(*asked, question); return true, nil }
}

const claudeReviewHelp = `  -p, --print   x
  --safe-mode   x
  --setting-sources <s>  x
  --strict-mcp-config  x
  --mcp-config <c>  x
  --tools <t>  x
  --disable-slash-commands  x
  --permission-prompts <t>  x
  --no-session-persistence  x
  --max-budget-usd <n>  x
  --output-format <f>  x
  --system-prompt <p>  x
  --json-schema <s>  x
  --model <m>  x
`

var cliPrompt = Generation{System: "synthetic system", Prompt: "synthetic prompt", Schema: map[string]any{"type": "object"}, Timeout: 20 * time.Second}

func TestClaudeReviewer(t *testing.T) {
	script := "case \"$1\" in --version) echo '9.8.7 (Claude Code)';; --help) cat <<'H'\n" + claudeReviewHelp + "H\n;; *) cat > /dev/null; cat <<'J'\n" +
		`{"is_error":false,"subtype":"success","structured_output":{"findings":[]},"total_cost_usd":0.25,"usage":{"input_tokens":2,"cache_creation_input_tokens":30,"output_tokens":5},"modelUsage":{"claude-haiku-9":{}}}` + "\nJ\n;; esac\n"
	home, log := fakeTool(t, "claude", script, `{"env":{"ANTHROPIC_BASE_URL":"https://gateway.example.test/anthropic?key=synthetic"}}`)
	var asked []string
	m, err := openCLI(t.Context(), CLIRequest{Kind: "claude", Model: "haiku", Confirm: agree(&asked)}, home, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	info := m.Info()
	if info.Endpoint != "https://gateway.example.test" || !info.LAN || info.Version != "9.8.7" || info.Seeded || len(asked) != 1 {
		t.Fatalf("info = %+v, asked %q", info, asked)
	}
	answer, err := m.Generate(t.Context(), cliPrompt)
	if err != nil || answer.Text != `{"findings":[]}` || answer.CostUSD == nil || *answer.CostUSD != 0.25 || answer.PromptTokens != 32 || answer.Model != "claude-haiku-9" || !answer.OwnPrompt {
		t.Fatalf("answer = %+v, %v", answer, err)
	}
	calls := readFixture(t, filepath.Dir(log), "log")
	for _, want := range []string{"--safe-mode --setting-sources user --strict-mcp-config", "--tools  --disable-slash-commands", "--permission-prompts none"} {
		if !strings.Contains(calls, want) {
			t.Errorf("missing %q in %q", want, calls)
		}
	}
	if strings.Contains(calls, "synthetic prompt") {
		t.Error("the prompt is visible in the process list")
	}
}

func TestClaudeReviewerFailures(t *testing.T) {
	base := "case \"$1\" in --version) echo 1.2.3;; --help) cat <<'H'\n" + claudeReviewHelp + "H\n;; *) cat > /dev/null; "
	for name, test := range map[string]struct{ reply, want string }{
		"provider error": {`echo '{"is_error":true,"subtype":"success","api_error_status":429,"result":"private text"}'; exit 1`, "HTTP 429"},
		"no result":      {`echo private text`, "no readable result"},
		"limit":          {`echo '{"is_error":false,"subtype":"error_max_budget"}'`, "did not finish"},
	} {
		home, _ := fakeTool(t, "claude", base+test.reply+";; esac\n", "{}")
		m, err := openCLI(t.Context(), CLIRequest{Kind: "claude", Model: "haiku", Confirm: agree(new([]string))}, home, nil, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := m.Generate(t.Context(), cliPrompt); err == nil || !strings.Contains(err.Error(), test.want) || strings.Contains(err.Error(), "private") {
			t.Errorf("%s: %v", name, err)
		}
	}
	home, log := fakeTool(t, "claude", "echo '  --print'\n", "{}")
	if _, err := openCLI(t.Context(), CLIRequest{Kind: "claude", Model: "haiku", Confirm: agree(new([]string))}, home, nil, t.TempDir()); err == nil {
		t.Error("accepted a version without the limiting options")
	}
	_ = os.Remove(log)
	no := func(string) (bool, error) { return false, nil }
	if _, err := openCLI(t.Context(), CLIRequest{Kind: "claude", Model: "haiku", Confirm: no}, home, nil, t.TempDir()); err == nil {
		t.Error("ran without an answer")
	}
	if _, err := os.Stat(log); err == nil {
		t.Error("the tool ran although the check was declined")
	}
	t.Setenv("ANTHROPIC_BASE_URL", "https://elsewhere.example.test")
	if _, err := openCLI(t.Context(), CLIRequest{Kind: "claude", Model: "haiku", Confirm: agree(new([]string))}, home, nil, t.TempDir()); err == nil {
		t.Error("accepted an address in the environment that the question would not name")
	}
}

func TestClaudeDestinations(t *testing.T) {
	for settings, want := range map[string]string{
		`{}`:                                    "https://api.anthropic.com",
		`{"env":{"CLAUDE_CODE_USE_BEDROCK":1}}`: "Amazon Bedrock",
		`{"env":{"CLAUDE_CODE_USE_BEDROCK":"0"}}`:                                                                "https://api.anthropic.com",
		`{"env":{"CLAUDE_CODE_USE_VERTEX":true}}`:                                                                "Google Vertex AI",
		`{"env":{"CLAUDE_CODE_USE_BEDROCK":"1","ANTHROPIC_BEDROCK_BASE_URL":"https://gw.example.test/b"}}`:       "https://gw.example.test",
		`{"env":{"CLAUDE_CODE_USE_VERTEX":"1","ANTHROPIC_VERTEX_BASE_URL":"https://gw.example.test/v"}}`:         "https://gw.example.test",
		`{"env":{"CLAUDE_CODE_USE_FOUNDRY":"1","ANTHROPIC_FOUNDRY_BASE_URL":"https://gw.example.test"}}`:         "https://gw.example.test",
		`{"env":{"ANTHROPIC_BEDROCK_BASE_URL":"https://gw.example.test","CLAUDE_CODE_USE_POWERSHELL_TOOL":"1"}}`: "https://api.anthropic.com",
	} {
		home, _ := fakeTool(t, "claude", "", settings)
		if got, err := claudeDestination(home, t.TempDir()); err != nil || got != want {
			t.Errorf("%s: %q, %v", settings, got, err)
		}
	}
	for _, settings := range []string{
		`{"env":{"CLAUDE_CODE_USE_SOMETHING_NEW":"1"}}`, `{"env":{"ANTHROPIC_SOMETHING_BASE_URL":"https://x.example.test"}}`,
		`{"env":{"CLAUDE_CODE_USE_BEDROCK":"maybe"}}`, `{"env":{"CLAUDE_CODE_USE_BEDROCK":"1","CLAUDE_CODE_USE_VERTEX":"1"}}`,
	} {
		home, _ := fakeTool(t, "claude", "", settings)
		if got, err := claudeDestination(home, t.TempDir()); err == nil {
			t.Errorf("%s gave %q", settings, got)
		}
	}
	home, _ := fakeTool(t, "claude", "", `{"env":`)
	if got, err := claudeDestination(home, t.TempDir()); err == nil {
		t.Errorf("unreadable settings gave %q", got)
	}
	etc := t.TempDir()
	home, _ = fakeTool(t, "claude", "", `{"env":{"ANTHROPIC_BASE_URL":"https://user.example.test"}}`)
	if err := os.MkdirAll(filepath.Join(etc, "claude-code"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(etc, "claude-code", "managed-settings.json"), []byte(`{"env":{"ANTHROPIC_BASE_URL":"https://org.example.test"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := claudeDestination(home, etc); err != nil || got != "https://org.example.test" {
		t.Errorf("managed settings lost: %q, %v", got, err)
	}
}

func put(t *testing.T, text string, parts ...string) {
	t.Helper()
	file := filepath.Join(parts...)
	if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestOrganizationSettingsDecideTheDestination(t *testing.T) {
	saved := library
	t.Cleanup(func() { library = saved })
	library = t.TempDir()
	etc := t.TempDir()
	address := func(name string) string { return `{"env":{"ANTHROPIC_BASE_URL":"https://` + name + `.example.test"}}` }
	home, _ := fakeTool(t, "claude", "", address("user"))
	for _, step := range []struct {
		want  string
		parts []string
	}{
		{"mac", []string{library, "Application Support", "ClaudeCode", "managed-settings.json"}},
		{"mac-part", []string{library, "Application Support", "ClaudeCode", "managed-settings.d", "10-x.json"}},
		{"linux-part", []string{etc, "claude-code", "managed-settings.d", "20-x.json"}},
		{"served", []string{home, ".claude", "remote-settings.json"}},
	} {
		put(t, address(step.want), step.parts...)
		if got, err := claudeDestination(home, etc); err != nil || got != "https://"+step.want+".example.test" {
			t.Errorf("%s: %q, %v", step.want, got, err)
		}
	}
	put(t, "openai_base_url = \"https://user.example.test\"", home, ".codex", "config.toml")
	put(t, "openai_base_url = \"https://org.example.test\"", etc, "codex", "managed_config.toml")
	if got, _, err := codexDestination(home, etc); err != nil || got != "https://org.example.test" {
		t.Errorf("codex: %q, %v", got, err)
	}
	put(t, "synthetic", library, "Managed Preferences", "com.anthropic.claudecode.plist")
	put(t, "synthetic", library, "Managed Preferences", "someone", "com.openai.codex.plist")
	if got, err := claudeDestination(home, etc); err == nil {
		t.Errorf("a device profile was ignored: %q", got)
	}
	if got, _, err := codexDestination(home, etc); err == nil {
		t.Errorf("a device profile was ignored: %q", got)
	}
}

func TestNothingIsSentAfterTheDestinationChanged(t *testing.T) {
	for kind, test := range map[string]struct{ script, before, after string }{
		"claude": {"case \"$1\" in --version) echo 1.2.3;; --help) cat <<'H'\n" + claudeReviewHelp + "H\n;; *) cat > /dev/null; echo sent;; esac\n",
			`{"env":{"ANTHROPIC_BASE_URL":"https://a.example.test"}}`, `{"env":{"ANTHROPIC_BASE_URL":"https://b.example.test"}}`},
		"codex": {codexScript(`[]`, codexAnswer), `openai_base_url = "https://a.example.test"`, "openai_base_url = \"https://a.example.test\"\n[mcp_servers.new]\ncommand = \"x\""},
	} {
		home, log := fakeTool(t, kind, test.script, test.before)
		model := map[string]string{"claude": "haiku", "codex": "gpt-9"}[kind]
		m, err := openCLI(t.Context(), CLIRequest{Kind: kind, Model: model, Confirm: agree(new([]string))}, home, nil, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		before := readFixture(t, filepath.Dir(log), "log")
		put(t, test.after, home, "."+kind, map[string]string{"claude": "settings.json", "codex": "config.toml"}[kind])
		if err := m.Prepare(t.Context()); err == nil {
			t.Errorf("%s: prepared", kind)
		}
		if _, err := m.Generate(t.Context(), cliPrompt); err == nil || !strings.Contains(err.Error(), "changed after you answered") {
			t.Errorf("%s: %v", kind, err)
		}
		if readFixture(t, filepath.Dir(log), "log") != before {
			t.Errorf("%s ran after its configuration changed", kind)
		}
	}
}

const codexOptions = "--ephemeral \n--ignore-rules \n--sandbox \n--web-search \n--no-subagents \n--no-read-memories \n--output-schema \n--disable \n"

func codexScript(servers, reply string) string {
	return "case \"$*\" in --version) echo 'codex-cli 0.9.1';; 'exec --help') printf '%s' '" + codexOptions + "';; *'mcp list --json') echo '" + servers + "';; *) cat > /dev/null\n" + reply + "\n;; esac\n"
}

const codexAnswer = `echo '{"type":"item.completed","item":{"type":"tool_call"}}'
echo '{"type":"item.completed","item":{"type":"agent_message","text":"{\"findings\":[]}"}}'
echo '{"type":"turn.completed","usage":{"input_tokens":9,"output_tokens":4}}'`

func TestCodexReviewer(t *testing.T) {
	config := "model_provider = \"g\"\n[model_providers.g]\nbase_url = \"https://gateway.example.test/v1\"\n[mcp_servers.files]\ncommand = \"x\"\n"
	open := func(servers, reply string) (*CLIModel, string, error) {
		home, log := fakeTool(t, "codex", codexScript(servers, reply), config)
		m, err := openCLI(t.Context(), CLIRequest{Kind: "codex", Model: "gpt-9", Confirm: agree(new([]string))}, home, nil, t.TempDir())
		return m, log, err
	}
	m, log, err := open(`[{"name":"files","enabled":false}]`, codexAnswer)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Prepare(t.Context()); err != nil {
		t.Fatal(err)
	}
	answer, err := m.Generate(t.Context(), cliPrompt)
	if err != nil || answer.Text != `{"findings":[]}` || answer.ToolAttempts != 1 || answer.CostUSD != nil || m.Info().Endpoint != "https://gateway.example.test" {
		t.Fatalf("answer = %+v, %v", answer, err)
	}
	calls := readFixture(t, filepath.Dir(log), "log")
	for _, want := range append(slices.Clone(codexOff), "mcp_servers.files.enabled=false", "--sandbox read-only", "--web-search disabled") {
		if !strings.Contains(calls, want) {
			t.Errorf("missing %q", want)
		}
	}
	if _, _, err := open(`[{"name":"files","enabled":true}]`, codexAnswer); err == nil {
		t.Error("accepted an MCP server that stayed on")
	}
	m, _, err = open(`[]`, `printf '{"type":"item.completed","item":{"type":"agent_message","text":"%s"}}\n{"type":"turn.completed"}\n' "$(cat canary.txt)"`)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Prepare(t.Context()); err == nil {
		t.Error("Codex that can read a file passed the isolation test")
	}
	m, _, err = open(`[]`, `echo '{"type":"item.completed","item":{"type":"command_execution"}}'`+"\n"+codexAnswer)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Generate(t.Context(), cliPrompt); err == nil {
		t.Error("accepted an answer after a command ran")
	}
}
