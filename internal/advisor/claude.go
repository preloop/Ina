package advisor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	claudeBudget  = "0.05"
	claudeTimeout = 45 * time.Second
)

type claudeSession struct {
	mu    sync.Mutex
	ui    terminal
	cli   claudeCLI
	model string
}

type claudeCLI struct {
	path, home string
	binary     os.FileInfo
	// product names the tool in errors. Empty means Claude Code.
	product string
	// overrides are the environment prefixes that would change the account
	// or the address the tool uses. Empty means those of Claude Code.
	overrides []string
}

func (c claudeCLI) name() string {
	if c.product == "" {
		return "Claude Code"
	}
	return c.product
}

func findClaude() *claudeCLI {
	account, err := user.Current()
	if err != nil || !filepath.IsAbs(account.HomeDir) {
		return nil
	}
	return findClaudeForHome(account.HomeDir)
}

func findClaudeForHome(dir string) *claudeCLI {
	home, err := filepath.EvalSymlinks(dir)
	if err != nil || !trustedClaudePath(home, true) {
		return nil
	}
	for _, path := range []string{filepath.Join(home, ".local", "bin", "claude"), "/usr/local/bin/claude"} {
		if cli := installedClaude(path, home); cli != nil {
			return cli
		}
	}
	return nil
}

func installedClaude(path, home string) *claudeCLI {
	if !filepath.IsAbs(path) {
		return nil
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil || !trustedClaudePath(dir, true) {
		return nil
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil || !trustedClaudePath(path, false) {
		return nil
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&0111 == 0 {
		return nil
	}
	return &claudeCLI{path: path, home: home, binary: info}
}

// darwinAdmin is the group ID of admin on macOS.
const darwinAdmin = 80

const homebrew = "/opt/homebrew"

// Trust the system and the invoking account's installation, including the
// resolved symlink target. Reject executables and working directories in Git
// worktrees and directories writable by other users, except system temp roots.
func trustedClaudePath(path string, directory bool) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	uid := uint32(os.Getuid())
	for {
		info, err := os.Lstat(path)
		if err != nil || info.IsDir() != directory || (!directory && !info.Mode().IsRegular()) {
			return false
		}
		stat := info.Sys().(*syscall.Stat_t)
		owner, writable := stat.Uid, info.Mode().Perm()&0022
		// On macOS members of the admin group can become root, and Homebrew
		// lets that group write its directories.
		if directory && runtime.GOOS == "darwin" && stat.Gid == darwinAdmin {
			writable &^= 0020
		}
		if (owner != 0 && owner != uid) ||
			(writable != 0 && !(directory && owner == 0 && info.Mode()&os.ModeSticky != 0)) {
			return false
		}
		// Homebrew keeps its own prefix as a Git checkout.
		if directory && path != homebrew {
			if _, err := os.Lstat(filepath.Join(path, ".git")); !errors.Is(err, os.ErrNotExist) {
				return false
			}
		}
		parent := filepath.Dir(path)
		if parent == path {
			return true
		}
		path, directory = parent, true
	}
}

var claudeModel = regexp.MustCompile(
	`^(sonnet|opus|haiku|claude-(sonnet|opus|haiku|[0-9]+)([.-][a-z0-9]+)*)$`,
)

const claudeNotice = "Claude Code uses your HOME and native account. The CLI may send metadata. " +
	"Managed settings and hooks may apply.\n"

func chooseClaude(ui terminal, cli claudeCLI) (Selection, error) {
	model, err := ui.ask("Claude model ID or alias (sonnet, opus, haiku, or blank to go back): ")
	if err != nil {
		return Selection{}, err
	}
	if model == "" {
		return Selection{}, errBack
	}
	if !safeModel(model) || !claudeModel.MatchString(model) {
		return Selection{}, backWithMessage(ui, "Enter a valid Claude model ID or alias.\n")
	}
	ok, err := ui.confirm(claudeNotice + "Run local Claude Code --help with empty input to check restrictions and budget support?")
	if err != nil {
		return Selection{}, err
	}
	if !ok {
		return Selection{}, backWithMessage(ui, "Claude Code capabilities check declined.\n")
	}
	help, err := cli.run(context.Background(), 5*time.Second, 64<<10, "", "--help")
	if err != nil {
		return Selection{}, backWithMessage(ui, fmt.Sprintf("Claude Code capabilities check failed (%s).\n", err))
	}
	if !claudeSupports(help, claudeRankingArgs(model)) {
		return Selection{}, backWithMessage(ui, "Claude Code could not confirm the required restrictions and budget flag.\n")
	}
	return Selection{Harness: "claude", Model: model, claude: &claudeSession{
		ui: ui, cli: cli, model: model,
	}}, nil
}

func claudeRankingArgs(model string) []string {
	// Restricted mode ignores user, project and local settings. Safe mode
	// also excludes CLAUDE.md and customizations. Managed policy still applies.
	return []string{
		"-p", "--restricted", "--safe-mode", "--strict-mcp-config",
		"--mcp-config", `{"mcpServers":{}}`, "--tools", "", "--disable-slash-commands",
		"--permission-prompts", "none", "--no-session-persistence",
		"--max-budget-usd", claudeBudget, "--output-format", "text",
		"--model", model,
	}
}

func claudeSupports(help string, args []string) bool {
	flags := make(map[string]bool)
	for _, line := range strings.Split(help, "\n") {
		// Ignore wrapped descriptions that happen to start with a flag.
		if !strings.HasPrefix(line, "  -") {
			continue
		}
		line = strings.TrimSpace(line)
		for _, field := range strings.Fields(line) {
			flags[strings.TrimSuffix(field, ",")] = true
			if !strings.HasSuffix(field, ",") {
				break
			}
		}
	}
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") && !flags[arg] {
			return false
		}
	}
	return true
}

func (s *claudeSession) explain(ctx context.Context, results []controlResult) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ok, err := s.ui.confirm(fmt.Sprintf(
		claudeNotice+
			"Requested model: %s. Reports record the request. The resolved ID is unverified.\n"+
			"Ina sends a fixed ranking prompt with %d control IDs and states to the provider. "+
			"Tools and MCP are disabled. CLI budget threshold USD %s, timeout %s.\n"+
			"Allow one billed Claude Code run?",
		s.model, len(results), claudeBudget, claudeTimeout,
	))
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("Claude Code inference declined")
	}
	response, err := s.cli.run(ctx, claudeTimeout, 16<<10, rankingPrompt(results), claudeRankingArgs(s.model)...)
	if err != nil {
		return nil, err
	}
	priorities, err := parsePriorities(response, results)
	if err != nil {
		return nil, errors.New("Claude Code returned invalid control priorities")
	}
	return priorities, nil
}

func (c claudeCLI) run(ctx context.Context, timeout time.Duration, limit int, input string, args ...string) (string, error) {
	output, err := c.runIn(ctx, timeout, limit, input, nil, args...)
	if err != nil {
		return "", err
	}
	return output, nil
}

// errCLIFailed means that the tool ran and reported a failure. Its output is
// returned with it, because both tools explain failures there.
var errCLIFailed = errors.New("command failed")

// runIn runs the tool in a new empty directory that holds only files.
func (c claudeCLI) runIn(ctx context.Context, timeout time.Duration, limit int, input string, files map[string]string, args ...string) (string, error) {
	name := c.name()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !trustedClaudePath(c.path, false) || !trustedClaudePath(c.home, true) {
		return "", errors.New(name + " installation is no longer trusted")
	}
	info, err := os.Lstat(c.path)
	if err != nil || !os.SameFile(info, c.binary) || info.Size() != c.binary.Size() || info.ModTime() != c.binary.ModTime() {
		return "", errors.New(name + " installation changed")
	}
	prefixes := c.overrides
	if len(prefixes) == 0 {
		prefixes = []string{"CLAUDE_", "CLAUDECODE", "ANTHROPIC_"}
	}
	// Fail closed if removing environment-based Claude configuration could
	// change the account, routing or managed behavior selected by the operator.
	for _, entry := range os.Environ() {
		variable, _, _ := strings.Cut(entry, "=")
		for _, prefix := range prefixes {
			if strings.HasPrefix(variable, prefix) {
				return "", errors.New(name + " environment overrides are unsupported")
			}
		}
	}
	base, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil || !trustedClaudePath(base, true) || hasClaudeWorkspaceConfig(base) {
		return "", errors.New("could not verify the isolated " + name + " directory")
	}
	work, err := os.MkdirTemp(base, "ina-claude-")
	if err != nil {
		return "", errors.New("could not create an isolated " + name + " directory")
	}
	defer os.RemoveAll(work)
	for file, content := range files {
		if err := os.WriteFile(filepath.Join(work, file), []byte(content), 0600); err != nil {
			return "", errors.New("could not create an isolated " + name + " directory")
		}
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.path, args...)
	cmd.Dir = work
	cmd.Env = []string{"HOME=" + c.home, "TMPDIR=" + work, "PATH=/usr/bin:/bin", "LANG=C", "LC_ALL=C"}
	cmd.Stdin = strings.NewReader(input)
	var output bytes.Buffer
	cmd.Stdout = claudeOutput{buffer: &output, limit: limit, stop: cancel}
	// Leave stderr connected to the null device.
	cmd.WaitDelay = time.Second
	err = cmd.Run()
	if output.Len() > limit {
		return "", errors.New(name + " response exceeded the output limit")
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return output.String(), fmt.Errorf("%s %w", name, errCLIFailed)
	}
	return output.String(), nil
}

func hasClaudeWorkspaceConfig(dir string) bool {
	for {
		for _, name := range []string{".claude", ".mcp.json", "CLAUDE.md", "CLAUDE.local.md", ".codex", "AGENTS.md", "AGENTS.override.md"} {
			if _, err := os.Lstat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
				return true
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

type claudeOutput struct {
	buffer *bytes.Buffer
	limit  int
	stop   context.CancelFunc
}

func (o claudeOutput) Write(p []byte) (int, error) {
	if len(p) > o.limit-o.buffer.Len() {
		n, _ := o.buffer.Write(p[:o.limit-o.buffer.Len()+1])
		o.stop()
		return n, errors.New("Claude Code output limit exceeded")
	}
	return o.buffer.Write(p)
}

// TrustedExecutable resolves a named tool using the same installation and
// ownership checks as Claude Code. Never consult the checkout or PATH.
func TrustedExecutable(name string) string {
	if name == "" || filepath.Base(name) != name {
		return ""
	}
	account, err := user.Current()
	if err != nil || !filepath.IsAbs(account.HomeDir) {
		return ""
	}
	home, err := filepath.EvalSymlinks(account.HomeDir)
	if err != nil || !trustedClaudePath(home, true) {
		return ""
	}
	for _, dir := range []string{filepath.Join(home, ".local", "bin"), "/usr/local/bin"} {
		if cli := installedClaude(filepath.Join(dir, name), home); cli != nil {
			return cli.path
		}
	}
	return ""
}
