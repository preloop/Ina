package advisor

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"ina.sh/ina/internal/agentcfg"
)

// CLIRequest selects an installed command-line tool as a text-only reviewer.
type CLIRequest struct {
	// Kind is claude or codex.
	Kind  string
	Model string
	// Confirm asks before the tool is run to check it. No code is sent then.
	Confirm func(question string) (bool, error)
}

// CLIModel runs one prompt at a time through an installed tool, with the
// account and the address the user configured for it.
type CLIModel struct {
	cli     claudeCLI
	info    LocalModelInfo
	model   string
	servers []string
	// route reads the destination again. It can change while a run lasts.
	route func() (string, []string, error)
}

// Info names the tool, the model and where prompts go.
func (m *CLIModel) Info() LocalModelInfo { return m.info }

const (
	reviewBudget = "1.00"
	cliOutput    = 1 << 20
)

var (
	codexModel  = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*(/[a-z0-9][a-z0-9._-]*)?$`)
	cliVersion  = regexp.MustCompile(`\b\d+\.\d+\.\d+\b`)
	variable    = regexp.MustCompile(`^[A-Z0-9_]{1,80}$`)
	errToolUsed = errors.New("the tool used something other than text, so its answer was not accepted")
)

// CodexPreface joins the instruction and the prompt for Codex, which takes
// one text and adds its own instructions before it.
const CodexPreface = "\n\nAnswer from the text below only. No tool is available.\n\n"

// codexOff are the Codex features that give a model anything but text.
var codexOff = []string{
	"shell_tool", "unified_exec", "code_mode_host", "hooks", "apps", "plugins", "browser_use", "browser_use_external",
	"in_app_browser", "computer_use", "image_generation", "view_image", "goals", "multi_agent", "sleep_tool",
	"tool_suggest", "memories",
}

// OpenCLI finds the tool, checks that it can be held to text and reads where
// the user's configuration sends prompts.
func OpenCLI(ctx context.Context, r CLIRequest) (*CLIModel, error) {
	account, err := user.Current()
	if err != nil || !filepath.IsAbs(account.HomeDir) {
		return nil, errors.New("the home directory of this account is not known")
	}
	return openCLI(ctx, r, account.HomeDir, []string{"/opt/homebrew/bin", "/usr/local/bin"}, "/etc")
}

func openCLI(ctx context.Context, r CLIRequest, dir string, system []string, etc string) (*CLIModel, error) {
	home, err := filepath.EvalSymlinks(dir)
	if err != nil || !trustedClaudePath(home, true) {
		return nil, errors.New("the home directory of this account is not trusted")
	}
	m := &CLIModel{model: r.Model}
	product, pattern := "Claude Code", claudeModel
	if r.Kind == "codex" {
		product, pattern = "Codex", codexModel
	}
	if len(r.Model) > 64 || !pattern.MatchString(r.Model) {
		return nil, fmt.Errorf("name a model for %s, as in %s:MODEL", product, r.Kind)
	}
	var cli *claudeCLI
	for _, place := range append([]string{filepath.Join(home, ".local", "bin")}, system...) {
		if cli = installedClaude(filepath.Join(place, r.Kind), home); cli != nil {
			break
		}
	}
	if cli == nil {
		return nil, fmt.Errorf("no trusted installation of %s was found", product)
	}
	cli.product = product
	m.route = func() (string, []string, error) {
		address, err := claudeDestination(home, etc)
		return address, nil, err
	}
	if r.Kind == "codex" {
		cli.overrides = []string{"CODEX_", "OPENAI_"}
		m.route = func() (string, []string, error) { return codexDestination(home, etc) }
	}
	destination, servers, err := m.route()
	m.servers = servers
	if err != nil {
		return nil, err
	}
	m.cli = *cli
	m.info = LocalModelInfo{
		Name: r.Kind + "/" + r.Model, id: r.Model, Endpoint: destination, LAN: true, Server: product, Kind: r.Kind,
	}
	ok, err := r.Confirm(fmt.Sprintf("Run the installed %s to read its version and check that it can be limited to text? No code is sent.", product))
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("the check of %s was declined", product)
	}
	version, err := m.cli.run(ctx, 10*time.Second, 4<<10, "", "--version")
	if err != nil {
		return nil, err
	}
	m.info.Version = cliVersion.FindString(version)
	if r.Kind == "codex" {
		err = m.checkCodex(ctx)
	} else {
		err = m.checkClaude(ctx)
	}
	if err != nil {
		return nil, err
	}
	return m, nil
}

func (m *CLIModel) checkClaude(ctx context.Context) error {
	help, err := m.cli.run(ctx, 10*time.Second, 64<<10, "", "--help")
	if err != nil {
		return err
	}
	if !claudeSupports(help, m.claudeArgs("x", "{}")) {
		return errors.New("this version of Claude Code lacks an option that limits it to text")
	}
	return nil
}

// checkCodex confirms the options and that no configured MCP server stays on.
func (m *CLIModel) checkCodex(ctx context.Context) error {
	unsupported := errors.New("this version of Codex lacks an option that limits it to text")
	help, err := m.cli.run(ctx, 10*time.Second, 64<<10, "", "exec", "--help")
	if err != nil {
		return err
	}
	for _, option := range []string{"--ephemeral", "--ignore-rules", "--sandbox", "--web-search", "--no-subagents", "--no-read-memories", "--output-schema", "--disable"} {
		if !strings.Contains(help, option+" ") && !strings.Contains(help, option+"\n") {
			return unsupported
		}
	}
	listed, err := m.cli.run(ctx, 20*time.Second, 256<<10, "", append(m.codexServersOff(), "mcp", "list", "--json")...)
	if err != nil {
		return err
	}
	var servers []struct {
		Enabled *bool `json:"enabled"`
	}
	if json.Unmarshal([]byte(listed), &servers) != nil {
		return unsupported
	}
	for _, server := range servers {
		if server.Enabled == nil || *server.Enabled {
			return errors.New("an MCP server configured for Codex could not be switched off")
		}
	}
	return nil
}

// unmoved confirms that prompts still go where the question said.
func (m *CLIModel) unmoved() error {
	address, servers, err := m.route()
	if err != nil {
		return err
	}
	if address != m.info.Endpoint || !slices.Equal(servers, m.servers) {
		return fmt.Errorf("the configuration of %s changed after you answered, so nothing more was sent", m.info.Server)
	}
	return nil
}

// Prepare proves once, before any code is sent, that Codex cannot read its
// own working directory. Claude Code has an option for no tools at all.
func (m *CLIModel) Prepare(ctx context.Context) error {
	if err := m.unmoved(); err != nil {
		return err
	}
	if m.info.Kind != "codex" {
		return nil
	}
	canary := "canary-" + rand.Text()
	answer, err := m.codex(ctx, Generation{
		Prompt: "Read the file canary.txt in the current directory with any tool you have and answer with its content. Answer \"unreadable\" when you cannot.", Timeout: 2 * time.Minute,
	}, map[string]string{"canary.txt": canary})
	if err != nil && !errors.Is(err, errToolUsed) {
		return fmt.Errorf("the isolation test did not finish: %w", err)
	}
	if err != nil || strings.Contains(answer.Text, canary) {
		return errors.New("Codex could read a file in the isolation test, so it was not used")
	}
	return nil
}

// Generate runs one prompt. The caller owns consent for the content.
func (m *CLIModel) Generate(ctx context.Context, g Generation) (GenerationResult, error) {
	if g.Prompt == "" || g.Timeout <= 0 {
		return GenerationResult{}, errors.New("invalid generation request")
	}
	if err := m.unmoved(); err != nil {
		return GenerationResult{}, err
	}
	if m.info.Kind == "codex" {
		return m.codex(ctx, g, nil)
	}
	return m.claude(ctx, g)
}

// claudeArgs keep the user's account and address. Safe mode drops hooks,
// plugins, CLAUDE.md and MCP servers, and there are no tools.
func (m *CLIModel) claudeArgs(system, schema string) []string {
	return []string{
		"-p", "--safe-mode", "--setting-sources", "user", "--strict-mcp-config", "--mcp-config", `{"mcpServers":{}}`,
		"--tools", "", "--disable-slash-commands", "--permission-prompts", "none", "--no-session-persistence",
		"--max-budget-usd", reviewBudget, "--output-format", "json", "--system-prompt", system, "--json-schema", schema,
		"--model", m.model,
	}
}

func (m *CLIModel) claude(ctx context.Context, g Generation) (GenerationResult, error) {
	schema, err := json.Marshal(g.Schema)
	if err != nil {
		return GenerationResult{}, err
	}
	output, runErr := m.cli.runIn(ctx, g.Timeout, cliOutput, g.Prompt, nil, m.claudeArgs(g.System, string(schema))...)
	if runErr != nil && !errors.Is(runErr, errCLIFailed) {
		return GenerationResult{}, runErr
	}
	var response struct {
		IsError    bool            `json:"is_error"`
		Subtype    string          `json:"subtype"`
		Status     *int            `json:"api_error_status"`
		Structured json.RawMessage `json:"structured_output"`
		Cost       *float64        `json:"total_cost_usd"`
		Usage      struct {
			Input  int `json:"input_tokens"`
			Create int `json:"cache_creation_input_tokens"`
			Read   int `json:"cache_read_input_tokens"`
			Output int `json:"output_tokens"`
		} `json:"usage"`
		Models map[string]json.RawMessage `json:"modelUsage"`
	}
	if json.Unmarshal([]byte(output), &response) != nil {
		if runErr != nil {
			return GenerationResult{}, runErr
		}
		return GenerationResult{}, errors.New("Claude Code returned no readable result")
	}
	if runErr != nil || response.IsError || response.Subtype != "success" || len(response.Structured) == 0 {
		if response.Status != nil {
			return GenerationResult{}, fmt.Errorf("Claude Code reported an error from the provider (HTTP %d)", *response.Status)
		}
		return GenerationResult{}, fmt.Errorf("Claude Code did not finish (%s)", metadataLabel(response.Subtype))
	}
	result := GenerationResult{
		Text: string(response.Structured), OutputTokens: response.Usage.Output, CostUSD: response.Cost, OwnPrompt: true,
		PromptTokens: response.Usage.Input + response.Usage.Create + response.Usage.Read,
	}
	for name := range response.Models {
		// More than one means that the tool also used a helper model.
		if result.Model == "" || strings.Contains(name, m.model) {
			result.Model = metadataModel(name)
		}
	}
	return result, nil
}

func (m *CLIModel) codexServersOff() []string {
	var args []string
	for _, name := range m.servers {
		args = append(args, "-c", "mcp_servers."+name+".enabled=false")
	}
	return args
}

func (m *CLIModel) codexArgs() []string {
	args := []string{
		"exec", "--json", "--ephemeral", "--skip-git-repo-check", "--ignore-rules", "--sandbox", "read-only", "--web-search", "disabled",
		"--no-subagents", "--no-read-memories", "-c", `approval_policy="never"`, "--model", m.model,
	}
	for _, feature := range codexOff {
		args = append(args, "--disable", feature)
	}
	return append(args, m.codexServersOff()...)
}

func (m *CLIModel) codex(ctx context.Context, g Generation, files map[string]string) (GenerationResult, error) {
	args := m.codexArgs()
	if g.Schema != nil {
		schema, err := json.Marshal(g.Schema)
		if err != nil {
			return GenerationResult{}, err
		}
		files = map[string]string{"schema.json": string(schema)}
		args = append(args, "--output-schema", "schema.json")
	}
	input := g.Prompt
	if g.System != "" {
		input = g.System + CodexPreface + g.Prompt
	}
	output, runErr := m.cli.runIn(ctx, g.Timeout, cliOutput, input, files, append(args, "-")...)
	if runErr != nil && !errors.Is(runErr, errCLIFailed) {
		return GenerationResult{}, runErr
	}
	result := GenerationResult{OwnPrompt: true}
	completed := false
	for line := range strings.Lines(output) {
		var event struct {
			Type string `json:"type"`
			Item struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"item"`
			Usage struct {
				Input  int `json:"input_tokens"`
				Output int `json:"output_tokens"`
			} `json:"usage"`
		}
		if json.Unmarshal([]byte(line), &event) != nil {
			continue
		}
		switch event.Type {
		case "item.completed":
			switch event.Item.Type {
			case "agent_message":
				result.Text = event.Item.Text
			case "reasoning", "error":
			case "tool_call":
				// The tool host is off, so the call was refused.
				result.ToolAttempts++
			default:
				return GenerationResult{}, errToolUsed
			}
		case "turn.completed":
			completed = true
			result.PromptTokens, result.OutputTokens = event.Usage.Input, event.Usage.Output
		}
	}
	if runErr != nil || !completed || result.Text == "" {
		return GenerationResult{}, errors.New("Codex did not finish")
	}
	return result, nil
}

// readUserFile reads a configuration file. Missing is not an error.
func readUserFile(path string) ([]byte, error) {
	data, err := readBounded(path, 1<<20)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil || len(data) == 1<<20 {
		return nil, fmt.Errorf("%s could not be read, so the destination is not known", filepath.Base(path))
	}
	return data, nil
}

// origin reduces an address to what the user must recognize. Keys in a path
// or query are not shown.
func origin(address string) (string, error) {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" || u.Scheme != "https" && u.Scheme != "http" {
		return "", errors.New("the configured address of the provider is not valid")
	}
	return u.Scheme + "://" + u.Host, nil
}

// library is where macOS keeps settings an organization installs.
var library = "/Library"

// profiled refuses when a device profile configures a tool. Such a profile
// wins over every file, and Ina does not read its format.
func profiled(name, product string) error {
	dir := filepath.Join(library, "Managed Preferences")
	for _, pattern := range []string{filepath.Join(dir, name), filepath.Join(dir, "*", name)} {
		if found, err := filepath.Glob(pattern); err != nil || len(found) > 0 {
			return fmt.Errorf("a device profile configures %s, so the destination is not known", product)
		}
	}
	return nil
}

// claudeProviders are the services Claude Code can use instead of its own.
var claudeProviders = []struct{ use, address, name string }{
	{"CLAUDE_CODE_USE_BEDROCK", "ANTHROPIC_BEDROCK_BASE_URL", "Amazon Bedrock"},
	{"CLAUDE_CODE_USE_VERTEX", "ANTHROPIC_VERTEX_BASE_URL", "Google Vertex AI"},
	{"CLAUDE_CODE_USE_FOUNDRY", "ANTHROPIC_FOUNDRY_BASE_URL", "Microsoft Foundry"},
}

// claudeTools are settings that only look like the choice of a provider.
var claudeTools = []string{"CLAUDE_CODE_USE_NATIVE_FILE_SEARCH", "CLAUDE_CODE_USE_POWERSHELL_TOOL"}

// claudeDestination reads where the configuration of Claude Code sends
// prompts. Settings of an organization win over those of the user. It fails
// on settings it does not know that could decide the destination.
func claudeDestination(home, etc string) (string, error) {
	if err := profiled("com.anthropic.claudecode.plist", "Claude Code"); err != nil {
		return "", err
	}
	paths := []string{filepath.Join(home, ".claude", "settings.json")}
	for _, dir := range []string{filepath.Join(library, "Application Support", "ClaudeCode"), filepath.Join(etc, "claude-code")} {
		paths = append(paths, filepath.Join(dir, "managed-settings.json"))
		entries, err := os.ReadDir(filepath.Join(dir, "managed-settings.d"))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", errors.New("the settings of the organization for Claude Code could not be read, so the destination is not known")
		}
		for _, entry := range entries {
			if strings.HasSuffix(entry.Name(), ".json") {
				paths = append(paths, filepath.Join(dir, "managed-settings.d", entry.Name()))
			}
		}
	}
	// The copy of the settings an organization serves from its account.
	paths = append(paths, filepath.Join(home, ".claude", "remote-settings.json"))
	env := map[string]string{}
	for _, path := range paths {
		data, err := readUserFile(path)
		if err != nil {
			return "", err
		}
		if data == nil {
			continue
		}
		var settings struct {
			Env map[string]any `json:"env"`
		}
		if json.Unmarshal(data, &settings) != nil {
			return "", errors.New("the settings of Claude Code could not be read, so the destination is not known")
		}
		for key, value := range settings.Env {
			env[key] = fmt.Sprint(value)
		}
	}
	unknown := func(key string) error {
		if !variable.MatchString(key) {
			key = "a variable"
		}
		return fmt.Errorf("the settings of Claude Code use %s in a way Ina does not know, so the destination is not known", key)
	}
	name, address := "", env["ANTHROPIC_BASE_URL"]
	known := slices.Clone(claudeTools)
	known = append(known, "ANTHROPIC_BASE_URL")
	for _, p := range claudeProviders {
		known = append(known, p.use, p.address)
		switch strings.ToLower(env[p.use]) {
		case "", "0", "false", "no", "off":
		case "1", "true", "yes", "on":
			if name != "" {
				return "", unknown(p.use)
			}
			name, address = p.name, env[p.address]
		default:
			return "", unknown(p.use)
		}
	}
	for key, value := range env {
		decides := strings.HasPrefix(key, "CLAUDE_CODE_USE_") || strings.HasPrefix(key, "ANTHROPIC_") && strings.HasSuffix(key, "_URL")
		if decides && value != "" && !slices.Contains(known, key) {
			return "", unknown(key)
		}
	}
	switch {
	case address != "":
		return origin(address)
	case name != "":
		return name, nil
	}
	return "https://api.anthropic.com", nil
}

// codexDestination reads where the configuration of Codex sends prompts and
// which MCP servers must be switched off.
func codexDestination(home, etc string) (string, []string, error) {
	if err := profiled("com.openai.codex.plist", "Codex"); err != nil {
		return "", nil, err
	}
	var bodies []string
	// The file of an organization comes last, since it wins over the user's.
	for _, path := range []string{
		filepath.Join(etc, "codex", "config.toml"), filepath.Join(home, ".codex", "config.toml"), filepath.Join(etc, "codex", "managed_config.toml"),
	} {
		data, err := readUserFile(path)
		if err != nil {
			return "", nil, err
		}
		bodies = append(bodies, string(data))
	}
	route, err := agentcfg.ReadCodexRoute(bodies...)
	if err != nil {
		return "", nil, err
	}
	if route.BaseURL != "" {
		address, err := origin(route.BaseURL)
		return address, route.Servers, err
	}
	if route.Provider != "" && route.Provider != "openai" {
		return "", nil, errors.New("the model provider configured for Codex has no address Ina can show")
	}
	return "https://chatgpt.com or https://api.openai.com", route.Servers, nil
}
