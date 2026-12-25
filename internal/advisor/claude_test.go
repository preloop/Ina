package advisor

import (
	"bufio"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const fakeClaudeHelp = `Usage: claude [options]
  -p, --print                   Print a response
  --restricted                  Apply restricted mode
  --safe-mode                   Disable customizations
  --permission-prompts <target> Deny prompts
  --strict-mcp-config           Use only explicitly supplied MCP configuration
  --mcp-config <config>         Supply MCP configuration
  --tools <tools>               Set tools
  --disable-slash-commands      Disable slash commands
  --no-session-persistence      Disable persistence
  --max-budget-usd <amount>     Set CLI budget
  --output-format <format>      Select output format
  --model <model>               Select model
`

const fakeClaudeRanking = `{"priority":["release-check","dependency-lock","artifact-signing"]}`

func TestClaudeTranscript(t *testing.T) {
	cli, files := fakeClaude(t, fakeClaudeHelp, "printf '%s' '"+fakeClaudeRanking+"'")
	d, _ := mockDiscovery(t, nil)
	d.claude = cli
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{".git", ".claude", "CLAUDE.md", ".mcp.json"} {
		if err := os.WriteFile(filepath.Join(repo, name), []byte("synthetic workspace data"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(repo)
	t.Setenv("PATH", repo)
	t.Setenv("ADVISOR_TEST_SECRET", "synthetic ambient data")
	var output strings.Builder
	input := &transcriptInput{lines: []string{"4\n", "claude-sonnet-4-5\n", "y\n", "y\n", "n\n"}, out: &output}
	s, err := choose(terminal{bufio.NewReader(input), &output}, d)
	if err != nil || s.Harness != "claude" || s.Model != "claude-sonnet-4-5" {
		t.Fatalf("Claude selection failed: %v", err)
	}
	if !strings.Contains(output.String(), claudeNotice+"Run local Claude Code --help") {
		t.Fatal("missing account disclosure before consent")
	}
	if got := readFixture(t, files, "calls"); got != "help\n" {
		t.Fatalf("calls before inference consent = %q", got)
	}
	tampered := s
	tampered.Model = "sonnet"
	if got, err := tampered.Explain(t.Context(), []byte(sample)); err == nil || got != "" {
		t.Fatalf("modified selection = %q, %v", got, err)
	}
	if got, err := s.Explain(t.Context(), []byte(`[{"id":"a","status":"gap","evidence":"synthetic"}]`)); err == nil || got != "" {
		t.Fatalf("extra evidence accepted = %q, %v", got, err)
	}
	result, err := s.Explain(t.Context(), []byte(sample))
	want := "Supplied control results: 1 passed, 2 gaps, 1 unknown.\n" +
		"Passed checks: basic-tests.\nActions in priority order:\n" +
		"1. Address the reported gap in release-check, then rerun that check.\n" +
		"2. Address the reported gap in dependency-lock, then rerun that check.\n" +
		"3. Verify artifact-signing and rerun that check with the evidence needed to determine its state."
	if err != nil || result != want {
		t.Fatalf("result = %q, %v", result, err)
	}
	const wantArgs = "-p\n--restricted\n--safe-mode\n--strict-mcp-config\n--mcp-config\n" +
		"{\"mcpServers\":{}}\n--tools\n\n--disable-slash-commands\n--permission-prompts\nnone\n--no-session-persistence\n" +
		"--max-budget-usd\n0.05\n--output-format\ntext\n--model\nclaude-sonnet-4-5\n"
	if got := readFixture(t, files, "args"); got != wantArgs {
		t.Fatalf("CLI argv = %q", got)
	}
	prompt := readFixture(t, files, "prompt")
	if !strings.HasSuffix(prompt, "Control results:\n"+sample) || strings.Contains(prompt, repo) {
		t.Fatalf("unexpected prompt: %q", prompt)
	}
	dirs := strings.Fields(readFixture(t, files, "dirs"))
	if len(dirs) != 2 || dirs[0] == dirs[1] {
		t.Fatalf("invocations did not use unique working directories: %v", dirs)
	}
	for _, dir := range dirs {
		if !filepath.IsAbs(dir) || strings.HasPrefix(dir, repo+string(filepath.Separator)) {
			t.Fatalf("unexpected working directory %q", dir)
		}
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("working directory survived: %v", err)
		}
	}
	if strings.Contains(output.String()+result, "synthetic stderr") {
		t.Fatal("CLI stderr reached the terminal")
	}
	if err := output.WriteByte('\n'); err != nil {
		t.Fatal(err)
	}
	output.WriteString(result + "\n\n")
	if got, err := s.Explain(t.Context(), []byte(sample)); err == nil || err.Error() != "Claude Code inference declined" || got != "" {
		t.Fatalf("second inference without consent = %q, %v", got, err)
	}
	if got := readFixture(t, files, "calls"); got != "help\ninference\n" {
		t.Fatalf("calls = %q", got)
	}
	if strings.Count(output.String(), claudeNotice) != 3 ||
		strings.Count(output.String(), "The resolved ID is unverified") != 2 {
		t.Fatal("missing per-run disclosures")
	}
	t.Logf("\n%s", output.String())
}

func TestClaudeRefusalAndUnsupportedCLI(t *testing.T) {
	for _, tc := range []struct {
		name, input, help, message string
		helpRan                    bool
	}{
		{"decline help", "4\nsonnet\nn\n1\n", fakeClaudeHelp, "capabilities check declined", false},
		{"reject flag as model", "4\n--bare\n1\n", fakeClaudeHelp, "valid Claude model ID or alias", false},
		{"reject model path", "4\nmodel/name\n1\n", fakeClaudeHelp, "valid Claude model ID or alias", false},
		{"reject sensitive label", "4\nclaude-opus-sk-syntheticlabel\n1\n", fakeClaudeHelp, "valid Claude model ID or alias", false},
		{"reject command", "4\n/model sonnet\n1\n", fakeClaudeHelp, "valid Claude model ID or alias", false},
		{"reject unknown alias", "4\nother\n1\n", fakeClaudeHelp, "valid Claude model ID or alias", false},
		{"unsupported safe mode", "4\nsonnet\ny\n1\n", strings.Replace(fakeClaudeHelp, "--safe-mode", "--other", 1), "could not confirm", true},
		{"unsupported strict MCP", "4\nsonnet\ny\n1\n", strings.Replace(fakeClaudeHelp, "--strict-mcp-config", "--other", 1), "could not confirm", true},
		{"reject long model", "4\n" + strings.Repeat("x", 65) + "\n1\n", fakeClaudeHelp, "valid Claude model ID or alias", false},
		{"unsupported restriction", "4\nsonnet\ny\n1\n", strings.Replace(fakeClaudeHelp, "--restricted ", "--restricted-mode ", 1) +
			"  --other                   Mentions --restricted in documentation\n                                        --restricted is missing\n", "could not confirm", true},
		{"unsupported budget", "4\nsonnet\ny\n1\n", strings.Replace(fakeClaudeHelp, "--max-budget-usd", "--other-budget", 1), "could not confirm", true},
		{"unsupported tools switch", "4\nsonnet\ny\n1\n", strings.Replace(fakeClaudeHelp, "--tools ", "--tool-list ", 1), "could not confirm", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cli, files := fakeClaude(t, tc.help, "exit 1")
			d, _ := mockDiscovery(t, nil)
			d.claude = cli
			var out strings.Builder
			s, err := choose(terminal{bufio.NewReader(strings.NewReader(tc.input)), &out}, d)
			if err != nil || s.Harness != "builtin" || !strings.Contains(out.String(), tc.message) {
				t.Fatalf("selection = %s, %v, output = %q", s.Harness, err, out.String())
			}
			calls := readFixture(t, files, "calls")
			if (tc.helpRan && calls != "help\n") || (!tc.helpRan && calls != "") {
				t.Fatalf("calls = %q", calls)
			}
		})
	}
}

func TestClaudeRejectsBadResponses(t *testing.T) {
	for _, tc := range []struct {
		name, reply, wantError string
	}{
		{"refusal", "printf 'synthetic refusal'", "invalid control priorities"},
		{"invented control", "printf '%s' '{\"priority\":[\"invented\"]}'", "invalid control priorities"},
		{"wrong ordering", "printf '%s' '{\"priority\":[\"artifact-signing\",\"release-check\",\"dependency-lock\"]}'", "invalid control priorities"},
		{"trailing prose", "printf '%s' '" + fakeClaudeRanking + " synthetic data'", "invalid control priorities"},
		{"exit failure", "printf '%s' '" + fakeClaudeRanking + "'; exit 1", "command failed"},
		{"oversized", "printf '%17000s' x", "output limit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cli, files := fakeClaude(t, fakeClaudeHelp, tc.reply)
			var out strings.Builder
			s, err := chooseClaude(terminal{bufio.NewReader(strings.NewReader("sonnet\ny\ny\n")), &out}, *cli)
			if err != nil || s.Model != "sonnet" {
				t.Fatalf("requested alias = %q, %v", s.Model, err)
			}
			result, err := s.Explain(t.Context(), []byte(sample))
			if err == nil || !strings.Contains(err.Error(), tc.wantError) || strings.Contains(err.Error(), "synthetic") || result != "" {
				t.Fatalf("result = %q, %v", result, err)
			}
			if got := readFixture(t, files, "args"); !strings.HasSuffix(got, "\n--model\nsonnet\n") {
				t.Fatalf("alias was changed: %q", got)
			}
		})
	}
}

func TestClaudeDeadline(t *testing.T) {
	cli, _ := fakeClaude(t, fakeClaudeHelp, "exec /bin/sleep 5")
	got, err := cli.run(t.Context(), time.Second/4, 1024, "", "-p")
	if got != "" || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("command result = %q, %v", got, err)
	}
}

func TestClaudeTrustAndWorkspace(t *testing.T) {
	cli, files := fakeClaude(t, fakeClaudeHelp, "exit 1")
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, ".git"), []byte("gitdir: synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(files, "claude-link")
	target := filepath.Join(repo, "claude")
	if err := os.WriteFile(target, []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if installedClaude(link, cli.home) != nil || installedClaude("claude", cli.home) != nil {
		t.Fatal("accepted a relative or repository executable")
	}

	workspace := t.TempDir()
	if err := os.WriteFile(filepath.Join(workspace, "CLAUDE.md"), []byte("synthetic workspace instructions"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", workspace)
	if _, err := cli.run(t.Context(), time.Second, 1024, "", "--help"); err == nil || !strings.Contains(err.Error(), "isolated") {
		t.Fatalf("workspace accepted as temp base: %v", err)
	}
	t.Setenv("CLAUDE_CODE_USE_BEDROCK", "1")
	if _, err := cli.run(t.Context(), time.Second, 1024, "", "--help"); err == nil || !strings.Contains(err.Error(), "environment overrides") {
		t.Fatalf("environment-based routing change was accepted: %v", err)
	}
	if err := os.Rename(cli.path, filepath.Join(files, "old-claude")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cli.path, []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := cli.run(t.Context(), time.Second, 1024, "", "--help"); err == nil || !strings.Contains(err.Error(), "installation changed") {
		t.Fatalf("replacement executable accepted: %v", err)
	}
	if got := readFixture(t, files, "calls"); got != "" {
		t.Fatalf("untrusted configuration launched a process: %q", got)
	}
}

func fakeClaude(t *testing.T, help, reply string) (*claudeCLI, string) {
	t.Helper()
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(name, "CLAUDE_") || strings.HasPrefix(name, "CLAUDECODE") || strings.HasPrefix(name, "ANTHROPIC_") {
			t.Setenv(name, "")
			if err := os.Unsetenv(name); err != nil {
				t.Fatal(err)
			}
		}
	}
	files := t.TempDir()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", t.TempDir())
	path := filepath.Join(files, "claude")
	script := `#!/bin/sh
set -eu
cwd=$(pwd -P)
[ -z "$(/bin/ls -A)" ]
[ "$cwd" = "$TMPDIR" ]
[ -z "${ADVISOR_TEST_SECRET+x}" ]
[ "$PATH" = "/usr/bin:/bin" ]
[ "$HOME" = ` + shellLiteral(home) + ` ]
cd ` + shellLiteral(files) + `
printf '%s\n' "$cwd" >> dirs
printf '%s\n' 'synthetic stderr' >&2
if [ "$#" -eq 1 ] && [ "$1" = "--help" ]; then
	printf '%s\n' help >> calls
	[ -z "$(/bin/cat)" ]
	printf '%s' ` + shellLiteral(help) + `
else
	printf '%s\n' inference >> calls
	printf '%s\n' "$@" > args
	/bin/cat > prompt
	` + reply + `
fi
`
	if err := os.WriteFile(path, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(files, "calls"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	cli := installedClaude(path, home)
	if cli == nil {
		t.Fatal("could not load synthetic Claude executable")
	}
	return cli, files
}

func shellLiteral(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

func readFixture(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestClaudeUserInstall(t *testing.T) {
	cli, _ := fakeClaude(t, fakeClaudeHelp, "exit 1")
	bin := filepath.Join(cli.home, ".local", "bin")
	versions := filepath.Join(cli.home, ".local", "share", "claude", "versions")
	for _, dir := range []string{bin, versions} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	target := filepath.Join(versions, "2.1.346")
	if err := os.Rename(cli.path, target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(bin, "claude")); err != nil {
		t.Fatal(err)
	}
	found := findClaudeForHome(cli.home)
	if found == nil || found.path != target || found.home != cli.home {
		t.Fatal("native install was not recognized")
	}
	t.Setenv("TMPDIR", "/tmp")
	if _, err := found.run(t.Context(), 5*time.Second, 64<<10, "", "--help"); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(versions, 0777); err != nil {
		t.Fatal(err)
	}
	if installedClaude(filepath.Join(bin, "claude"), cli.home) != nil {
		t.Fatal("accepted writable installation directory")
	}
}

func TestClaudeIncompleteConsent(t *testing.T) {
	for _, input := range []string{"sonnet\ny", "sonnet\ny\ny"} {
		cli, files := fakeClaude(t, fakeClaudeHelp, "exit 1")
		var output strings.Builder
		s, err := chooseClaude(terminal{bufio.NewReader(strings.NewReader(input)), &output}, *cli)
		want := ""
		if err == nil {
			want = "help\n"
			_, err = s.Explain(t.Context(), []byte(sample))
		}
		if err == nil || readFixture(t, files, "calls") != want {
			t.Fatal("incomplete consent authorized a command")
		}
	}
}
