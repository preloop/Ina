package review

import (
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"strings"
)

var ecosystems = []string{"gomod", "npm", "pip", "cargo", "bundler", "composer"}
var manifests = map[string]string{
	"go.mod": "gomod", "package.json": "npm", "pyproject.toml": "pip", "Pipfile": "pip", "requirements.txt": "pip", "Cargo.toml": "cargo", "Gemfile": "bundler", "composer.json": "composer",
}
var locks = map[string][]string{
	"go.mod":         {"go.sum"},
	"package.json":   {"package-lock.json", "npm-shrinkwrap.json", "yarn.lock", "pnpm-lock.yaml", "bun.lock", "bun.lockb"},
	"Pipfile":        {"Pipfile.lock"},
	"pyproject.toml": {"requirements/runtime.txt", "uv.lock", "poetry.lock", "pdm.lock"},
	"Cargo.toml":     {"Cargo.lock"},
	"Gemfile":        {"Gemfile.lock"},
	"composer.json":  {"composer.lock"},
}

var lockEcosystems = func() map[string]string {
	result := map[string]string{}
	for manifest, names := range locks {
		for _, name := range names {
			result[name] = manifests[manifest]
		}
	}
	return result
}()
var exactRequirement = regexp.MustCompile(`^[\w.\[\],-]+==[a-zA-Z0-9.+-]+(?:\s|$)`)
var goRequire = regexp.MustCompile(`(?m)^\s*require\s+`)

func locked(files map[string]string, file string) bool {
	if path.Base(file) == "requirements.txt" {
		found := false
		for line := range strings.Lines(files[file]) {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			if !exactRequirement.MatchString(line) {
				return false
			}
			found = true
		}
		return found
	}
	for _, name := range locks[path.Base(file)] {
		if _, ok := files[path.Join(path.Dir(file), name)]; ok {
			return true
		}
	}
	return false
}

func pair(line string) (string, string) {
	key, val, _ := strings.Cut(strings.TrimSpace(line), ":")
	return strings.TrimSpace(key), strings.Trim(strings.TrimSpace(val), `"'`)
}

// Recognize simple Dependabot update blocks and broad Renovate presets.
// Service installation, inherited rules and workspace resolution are external.
func (p *project) schedules() (map[string]bool, bool, map[string]bool) {
	unresolved := map[string]bool{}
	scheduled := map[string]bool{}
	broad := false
	for file, body := range p.files {
		if category(file) != "updates" {
			continue
		}
		if strings.HasSuffix(file, ".json") {
			var config struct {
				Enabled         *bool
				Extends         []string
				EnabledManagers []string
				IgnorePaths     []string
				PackageRules    []json.RawMessage
			}
			if json.Unmarshal([]byte(body), &config) != nil {
				p.missing["updates"] = true
				continue
			}
			if config.Enabled != nil && !*config.Enabled {
				continue
			}
			if len(config.EnabledManagers)+len(config.IgnorePaths)+len(config.PackageRules) > 0 {
				p.missing["updates"] = true
				continue
			}
			for _, v := range config.Extends {
				broad = broad || v == "config:recommended" || v == "config:base"
			}
			continue
		}
		dependabotSchedules(body, scheduled, unresolved)
	}
	return scheduled, broad, unresolved
}

// Only direct children of directories and schedule contribute to an update.
func dependabotSchedules(body string, scheduled, unresolved map[string]bool) {
	var updates, interval, disabled bool
	var eco, section string
	var dirs []string
	itemIndent, fieldIndent, childIndent := -1, -1, -1
	flush := func() {
		if eco != "" && interval && !disabled {
			for _, dir := range dirs {
				if !strings.HasPrefix(dir, "/") || strings.ContainsAny(dir, "*?[]{}$") {
					unresolved[eco] = true
					continue
				}
				scheduled[eco+":"+path.Clean(dir)] = true
			}
		}
		eco, section, dirs = "", "", nil
		interval, disabled = false, false
	}
	for raw := range strings.Lines(body) {
		line := clean(raw)
		if line == "" {
			continue
		}
		indent := len(raw) - len(strings.TrimLeft(raw, " "))
		item := strings.HasPrefix(line, "- ")
		if indent == 0 && !item {
			flush()
			updates = line == "updates:"
			itemIndent = -1
			continue
		}
		if !updates {
			continue
		}
		if item && (itemIndent < 0 || indent == itemIndent) {
			flush()
			itemIndent = indent
			first := strings.TrimSpace(line[1:])
			fieldIndent = indent + len(line) - len(first)
			line = first
		} else if itemIndent < 0 || indent < fieldIndent {
			continue
		} else if item || indent > fieldIndent {
			if childIndent < 0 {
				childIndent = indent
			}
			if indent != childIndent {
				continue
			}
			if section == "directories" && item {
				dirs = append(dirs, strings.Trim(strings.TrimSpace(line[1:]), `"'`))
			}
			if k, v := pair(line); section == "schedule" && k == "interval" {
				switch v {
				case "daily", "weekly", "monthly", "quarterly", "yearly":
					interval = true
				}
			}
			continue
		}
		k, v := pair(line)
		section, childIndent = k, -1
		switch k {
		case "package-ecosystem":
			eco = v
		case "directory":
			dirs = append(dirs, v)
		case "directories":
			if v != "" {
				// Flow sequences cannot be resolved by this block parser.
				dirs = append(dirs, "")
			}
		case "open-pull-requests-limit":
			disabled = v == "0"
		}
	}
	flush()
}

func (p *project) dependencies(r *Record) {
	scheduled, broad, unresolved := p.schedules()

	found := false
	for _, eco := range ecosystems {
		unscheduled := Locations{Reason: "No matching update schedule"}
		unlocked := Locations{Reason: "No matching lock, checksum or pin signal"}
		total, covered, pinned, standalone := 0, 0, 0, 0
		for file, body := range p.files {
			if manifests[path.Base(file)] != eco {
				continue
			}
			if eco == "gomod" && !goRequire.MatchString(body) && strings.HasPrefix(strings.TrimSpace(body), "module ") {
				standalone++
				continue
			}
			total++
			if broad || scheduled[eco+":"+path.Join("/", path.Dir(file))] {
				covered++
			} else {
				unscheduled.add(file)
			}
			if strings.TrimSpace(body) == "" || strings.HasSuffix(file, ".json") && !json.Valid([]byte(body)) {
				p.missing[eco] = true
			}

			if locked(p.files, file) {
				pinned++
			} else {
				unlocked.add(file)
			}
		}
		if total+standalone == 0 && !p.missing[eco] {
			continue
		}
		found = true
		p.missing[eco+"-updates"] = p.missing[eco] || p.missing["updates"]
		p.missing[eco+"-locks"] = p.missing[eco] || p.missing[eco+"-locks"]
		suffix := ""
		if standalone > 0 {
			suffix = fmt.Sprintf(" Modules without requirements excluded: %d.", standalone)
		}
		known := covered == total || !unresolved[eco]
		updateNote := suffix
		if !known {
			updateNote += " Some Dependabot directory expressions could not be resolved."
		}
		p.add(r, eco+"-updates", eco+"-updates", covered == total, total > 0 && known,
			fmt.Sprintf(
				"%s update declarations match %d of %d manifests by directory "+
					"or broad Renovate preset. Bot activity was not checked.", eco, covered, total)+updateNote,
			"Schedule updates for each "+eco+" manifest directory and review pending changes regularly to "+
				"reduce dependency drift.")
		if known {
			p.locate(r, eco+"-updates", unscheduled)
		}
		note := "Adjacent lockfiles or exact requirement pins"
		if eco == "gomod" {
			note = "Checksum files beside modules with require directives"
		}
		if eco == "pip" {
			note = "Lockfiles, runtime requirements files or exact pins"
		}
		p.add(r, eco+"-locks", eco+"-locks", pinned == total, total > 0,
			fmt.Sprintf(
				"%s for %s: %d of %d. Workspace inheritance, contents and "+
					"freshness were not verified.", note, eco, pinned, total)+suffix,
			"Commit the matching "+eco+" lock or checksum data and verify it during CI to make "+
				"dependency changes reviewable.")
		p.locate(r, eco+"-locks", unlocked)
	}
	if !found {
		p.add(r, "deps", "dependency-coverage", false, false,
			"No recognized Go, Node, Python, Rust, Ruby or PHP manifest "+
				"was readable.",
			"Identify the dependency manager and check its update "+
				"schedule and lock data for reproducible builds.")
	}
}
