package review

import (
	"bytes"
	"io"
	"os"
	"path"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxFile    = 512 << 10
	maxBytes   = 8 << 20
	maxEntries = 50000
	maxDepth   = 24
)

type node struct {
	name string
	mode os.FileMode
}

type project struct {
	files   map[string]string
	nodes   map[string]node
	missing map[string]bool
	partial bool
	entries int
	used    map[string]int
}

func inventory(root *os.Root) *project {
	p := &project{files: map[string]string{}, missing: map[string]bool{}, used: map[string]int{}}
	p.nodes = make(map[string]node)
	p.walk(root, ".", 0)
	return p
}

func (p *project) walk(root *os.Root, dir string, depth int) {
	if depth > maxDepth {
		p.partial = true
		return
	}
	d, err := root.Open(dir)
	if err != nil {
		p.partial = true
		return
	}
	defer d.Close()
	for {
		entries, err := d.ReadDir(64)
		for _, entry := range entries {
			p.entries++
			if p.entries > maxEntries {
				p.partial = true
				return
			}
			name := entry.Name()
			file := path.Join(dir, name)
			// A case mismatch is ambiguous across filesystems. Leave skipped
			// directories opaque until we know the walk can enter them.
			key := strings.ToLower(file)
			if _, exists := p.nodes[key]; exists {
				p.nodes[key] = node{mode: os.ModeIrregular}
			} else if entry.IsDir() {
				p.nodes[key] = node{file, os.ModeIrregular}
			} else {
				p.nodes[key] = node{file, entry.Type()}
			}
			if entry.Type()&os.ModeSymlink != 0 {
				switch file {
				case ".github":
					p.missing["guide-links"] = true
					for _, group := range []string{"owners", "ci", "policy", "updates"} {
						p.missing[group] = true
					}
				case ".github/workflows":
					p.missing["ci"] = true
				case "docs":
					p.missing["guide-links"] = true
					p.missing["docs"] = true
					p.missing["policy"] = true
					p.missing["owners"] = true
				}
			}
			if entry.IsDir() {
				switch name {
				case "fixture", "fixtures", "tests", "test", "testdata", "examples", "example", "samples", "sample",
					".git", "node_modules", "vendor", ".venv", "venv", "dist", "target", "build", "__pycache__", ".cache":
					continue
				}
				if _, err := root.Lstat(file + "/.git"); err == nil {
					continue
				} else if !os.IsNotExist(err) {
					p.partial = true
					continue
				}
				if p.nodes[key].name == file {
					p.nodes[key] = node{file, os.ModeDir}
				}
				p.walk(root, file, depth+1)
				continue
			}
			group := category(file)
			if group == "" {
				continue
			}
			data, ok := p.read(root, file, group)
			if !ok {
				p.missing[group] = true
				if guide(file) {
					p.missing["guide-links"] = true
				}
				continue
			}
			p.files[file] = data
		}
		if err == io.EOF {
			return
		}
		if err != nil {
			p.partial = true
			return
		}
	}
}

func (p *project) read(root *os.Root, file, group string) (string, bool) {
	info, err := root.Lstat(file)
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	if lockEcosystems[path.Base(file)] != "" || strings.HasSuffix("/"+file, "/requirements/runtime.txt") {
		return "", info.Size() > 0
	}
	remaining := maxBytes - p.used[group]
	if info.Size() > maxFile || info.Size() > int64(remaining) {
		return "", false
	}
	f, err := root.Open(file)
	if err != nil {
		return "", false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, int64(min(maxFile, remaining))+1))
	p.used[group] += len(data)
	if err != nil || len(data) > maxFile || len(data) > remaining || bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		return "", false
	}
	return string(data), true
}

func category(file string) string {
	switch file {
	case "CODEOWNERS", ".github/CODEOWNERS", "docs/CODEOWNERS", ".gitlab/CODEOWNERS":
		return "owners"
	case ".github/dependabot.yml", ".github/dependabot.yaml", "renovate.json", ".github/renovate.json", ".renovaterc.json":
		return "updates"
	case ".gitlab-ci.yml":
		return "ci"
	}
	if path.Dir(file) == ".github/workflows" && (path.Ext(file) == ".yml" || path.Ext(file) == ".yaml") {
		return "ci"
	}
	if strings.HasSuffix("/"+file, "/requirements/runtime.txt") {
		return "pip-locks"
	}
	name := path.Base(file)
	if eco, ok := manifests[name]; ok {
		return eco
	}
	if eco, ok := lockEcosystems[name]; ok {
		return eco + "-locks"
	}
	name = strings.ToLower(name)
	if name == "security.md" && (file == path.Base(file) || path.Dir(file) == ".github" || path.Dir(file) == "docs") {
		return "policy"
	}
	if strings.HasSuffix(name, ".md") || strings.HasSuffix(name, ".txt") {
		for _, word := range []string{"readme", "security", "testing", "rehears", "recovery", "restore", "backup", "continuity", "runbook", "release", "provenance", "attest", "drill", "resilience", "rollback"} {
			if strings.Contains(name, word) {
				return "docs"
			}
		}
	}
	return ""
}

// Inspect returns only the local review signals, without Git or private locations.
func Inspect(root *os.Root, now time.Time) []Finding {
	var record Record
	inventory(root).assess(&record, now)
	return record.Findings
}
