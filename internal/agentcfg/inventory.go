// Package agentcfg inventories configuration signals, never effective policy.
// Only fixed labels, ordinal positions, known enums and counts leave the parser.
package agentcfg

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"

	"ina.sh/ina/internal/control"
)

type Inventory struct {
	Scopes  []string `json:"scopes"`
	Files   []File   `json:"files"`
	Limited bool     `json:"limited,omitempty"`
	used    int
}

type File struct {
	Harness     string       `json:"harness"`
	Location    string       `json:"location"`
	Incomplete  bool         `json:"incomplete,omitempty"`
	Instruction bool         `json:"instruction,omitempty"`
	References  int          `json:"references,omitempty"`
	Missing     int          `json:"missing,omitempty"`
	Unresolved  int          `json:"unresolved,omitempty"`
	Settings    []string     `json:"settings,omitempty"`
	Credentials []Credential `json:"credentials,omitempty"`
	Signals     []Signal     `json:"signals,omitempty"`
}

type Credential struct {
	Field   string `json:"field"`
	Storage string `json:"storage"`
}

type Signal struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

func (f *File) signal(id string, ok bool, detail string) {
	if len(f.Signals) >= 512 {
		f.Incomplete = true
		return
	}
	status := "fail"
	if ok {
		status = "pass"
	}
	f.Signals = append(f.Signals, Signal{id, status, detail})
}

type source struct{ harness, name, kind string }

var common = []source{
	{"Claude Code", ".claude/settings.json", "claude"},
	{"Claude Code", ".claude/managed-settings.json", "claude"},
	{"Claude Code", ".claude.json", "claude"},
	{"Claude Code", ".claude/CLAUDE.md", "instructions"},
	{"Claude Code", ".claude/rules", "*.md"},
	{"Codex", ".codex/config.toml", "codex"},
	{"Codex", ".codex/AGENTS.md", "instructions"},
	{"Codex", ".codex/AGENTS.override.md", "instructions"},
	{"Cursor", ".cursor/mcp.json", "mcp"},
	{"Cursor", ".cursor/rules", "*.mdc"},
	{"Cursor", ".cursor/rules", "*.md"},
	{"GitHub Copilot", ".copilot/mcp-config.json", "mcp"},
	{"GitHub Copilot", ".copilot/copilot-instructions.md", "instructions"},
	{"MCP", ".mcp.json", "mcp"},
	{"MCP", "mcp.json", "mcp"},
}

var project = []source{
	{"Claude Code", ".claude/settings.local.json", "claude"},
	{"Claude Code", "CLAUDE.md", "instructions"},
	{"Claude Code", "CLAUDE.local.md", "instructions"},
	{"Codex", "AGENTS.md", "instructions"},
	{"Codex", "AGENTS.override.md", "instructions"},
	{"Cursor", ".cursorrules", "instructions"},
	{"GitHub Copilot", ".github/copilot-instructions.md", "instructions"},
	{"GitHub Copilot", ".github/instructions", "*.instructions.md"},
	{"GitHub Copilot", ".github/agents", "*.agent.md"},
	{"GitHub Copilot", ".vscode/mcp.json", "mcp"},
	{"MCP", ".mcp/config.json", "mcp"},
}

var user = []source{
	{"MCP", ".config/mcp/config.json", "mcp"},
	{"GitHub Copilot", ".config/Code/User/mcp.json", "mcp"},
	{"GitHub Copilot", "Library/Application Support/Code/User/mcp.json", "mcp"},
}

var managed = []source{
	{"Claude Code", "managed-settings.json", "claude"},
	{"Claude Code", "managed-settings.d", "*.json"},
	{"Claude Code", "CLAUDE.md", "instructions"},
}

// Inspect reads only checkout paths. The caller adds any wider scope after consent.
func Inspect(root *os.Root) Inventory {
	var inv Inventory
	inv.collect(root, "checkout", slices.Concat(common, project))
	return inv
}

func (inv *Inventory) AddUser(home, system string) {
	for _, scope := range []struct {
		dir, label string
		sources    []source
	}{
		{home, "user", slices.Concat(common, user)}, {system, "managed", managed},
	} {
		root, err := os.OpenRoot(scope.dir)
		if err != nil {
			if scope.label == "managed" && os.IsNotExist(err) {
				continue
			}
			inv.Files = append(inv.Files, File{Location: scope.label, Incomplete: true})
			continue
		}
		inv.collect(root, scope.label, scope.sources)
		root.Close()
	}
}

func (inv *Inventory) collect(root *os.Root, scope string, sources []source) {
	inv.Scopes = append(inv.Scopes, scope)
	for _, src := range sources {
		location := scope + "/" + src.name
		if !strings.HasPrefix(src.kind, "*") {
			inv.inspect(root, src, location)
			continue
		}
		names, ok := group(root, src.name, src.kind[1:])
		if !ok {
			inv.Files = append(inv.Files, File{Harness: src.harness, Location: location, Incomplete: true})
			continue
		}
		for i, name := range names {
			kind := "instructions"
			if src.kind == "*.json" {
				kind = "claude"
			}
			inv.inspect(root, source{src.harness, src.name + "/" + name, kind}, fmt.Sprintf("%s/%s #%d", location, src.kind, i+1))
		}
	}
}

// A link, nested worktree or special file cannot prove absence.
func lookup(root *os.Root, name string, directory bool) (bool, error) {
	if !fs.ValidPath(name) || name == "." {
		return false, os.ErrInvalid
	}
	current := "."
	for part := range strings.SplitSeq(name, "/") {
		current = path.Join(current, part)
		info, err := root.Lstat(current)
		if os.IsNotExist(err) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if current == name && !directory {
			if !info.Mode().IsRegular() || info.Sys().(*syscall.Stat_t).Nlink != 1 {
				return false, os.ErrInvalid
			}
		} else {
			if !info.IsDir() {
				return false, os.ErrInvalid
			}
			if _, err := root.Lstat(current + "/.git"); !os.IsNotExist(err) {
				return false, os.ErrInvalid
			}
		}
	}
	return true, nil
}

func group(root *os.Root, dir, suffix string) ([]string, bool) {
	if ok, err := lookup(root, dir, true); !ok {
		return nil, err == nil
	}
	d, err := root.Open(dir)
	if err != nil {
		return nil, false
	}
	defer d.Close()
	entries, err := d.ReadDir(129)
	if err != nil && err != io.EOF || len(entries) > 128 {
		return nil, false
	}
	var names []string
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), suffix) {
			names = append(names, entry.Name())
		}
	}
	slices.Sort(names)
	return names, true
}

func (inv *Inventory) inspect(root *os.Root, src source, location string) {
	if inv.used >= 8<<20 {
		inv.Limited = true
		return
	}
	body, err := control.ReadEvidence(root, src.name)
	if err == nil && body == nil {
		return
	}
	f := File{Harness: src.harness, Location: location}
	inv.used += len(body)
	if err != nil || inv.used > 8<<20 || len(bytes.TrimSpace(body)) == 0 || !utf8.Valid(body) || bytes.IndexByte(body, 0) >= 0 {
		f.Incomplete = true
	} else {
		switch src.kind {
		case "instructions":
			f.Instruction = true
			f.references(root, path.Dir(src.name), string(body))
		case "codex":
			f.codex(root, string(body))
		default:
			f.settings(body, src.kind == "claude")
		}
	}
	inv.Files = append(inv.Files, f)
}

var reference = regexp.MustCompile(`(?:^|[ \t])@([^ \t\r\n]+)|\[[^\[\]]*\]\(([^)]+)\)`)
var localName = regexp.MustCompile(`^[a-zA-Z0-9_./-]{1,250}$`)

func (f *File) references(root *os.Root, dir, text string) {
	fence := ""
	for raw := range strings.Lines(text) {
		line := strings.TrimSpace(raw)
		if fence != "" {
			if strings.HasPrefix(line, fence) {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(line, "~~~") || strings.HasPrefix(line, "```") {
			fence = line[:3]
			continue
		}
		if strings.Contains(line, "`") || strings.HasPrefix(raw, "    ") {
			continue
		}
		for _, m := range reference.FindAllStringSubmatch(line, 257) {
			target, _, _ := strings.Cut(m[1]+m[2], "#")
			if target == "" || strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") {
				continue
			}
			f.checkTarget(root, dir, target)
			if f.References >= 256 {
				f.Unresolved++
				return
			}
		}
	}
}

func (f *File) checkTarget(root *os.Root, dir, target string) {
	f.References++
	target = strings.TrimPrefix(target, "./")
	if !localName.MatchString(target) || !fs.ValidPath(target) || strings.Count(target, "/") > 24 || slices.Contains(strings.Split(target, "/"), ".git") {
		f.Unresolved++
		return
	}
	exists, err := lookup(root, path.Join(dir, target), false)
	if err != nil {
		f.Unresolved++
	} else if !exists {
		f.Missing++
	}
}

// Signals returns scoped configuration checks. An incomplete snapshot blocks
// positive conclusions while preserving explicit adverse evidence.
func (inv Inventory) Signals() []Signal {
	var results []Signal
	present := map[string]bool{}
	instructions := map[string]bool{}
	incomplete := inv.Limited
	for _, f := range inv.Files {
		incomplete = incomplete || f.Incomplete
		if f.Harness != "" && f.Harness != "MCP" {
			present[f.Harness] = true
			instructions[f.Harness] = instructions[f.Harness] || f.Instruction
		}
		for _, s := range f.Signals {
			s.Detail = f.Location + " / " + s.Detail
			results = append(results, s)
		}
		if f.References > 0 {
			status := "pass"
			if f.Missing > 0 {
				status = "fail"
			} else if f.Unresolved > 0 {
				status = "unknown"
			}
			results = append(results, Signal{"AIG-12", status, fmt.Sprintf("%s / references %d, missing %d, unresolved %d", f.Location, f.References, f.Missing, f.Unresolved)})
		}
		if len(f.Credentials) > 0 || slices.ContainsFunc(f.Signals, func(s Signal) bool { return s.ID == "AIG-07" }) ||
			slices.ContainsFunc(f.Settings, func(s string) bool { return strings.HasSuffix(s, " stdio") }) {
			status := "pass"
			for _, credential := range f.Credentials {
				if credential.Storage == "inline" {
					status = "fail"
				}
			}
			results = append(results, Signal{"AIG-08", status, f.Location + " / credential fields"})
		}
	}
	for _, h := range []string{"Claude Code", "Codex", "Cursor", "GitHub Copilot"} {
		if !present[h] {
			continue
		}
		status := "fail"
		if instructions[h] {
			status = "pass"
		} else if incomplete {
			status = "unknown"
		}
		results = append(results, Signal{"AIG-11", status, h + " instructions"})
	}
	if incomplete {
		for _, s := range []string{"AIG-06", "AIG-07", "AIG-08", "AIG-09", "AIG-10", "AIG-11", "AIG-12", "AIG-13"} {
			results = append(results, Signal{s, "unknown", "Incomplete configuration inventory"})
		}
	}
	return results
}
