package review

import (
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"strings"
)

func guide(file string) bool {
	switch path.Dir(file) {
	case ".", "docs", ".github":
		name := path.Base(file)
		return strings.EqualFold(name, "TESTING.md") || strings.EqualFold(name, "SECURITY.md")
	}
	return false
}

// Only literal inline links to Markdown files. No URL decoding, route
// expansion, reference resolution or fragment validation.
var documentLink = regexp.MustCompile(`\[[^\[\]]+\]\(((?:\./)?[a-zA-Z0-9_./-]+\.[mM][dD])(?:#[a-zA-Z0-9_.-]+)?\)`)

func literalDocument(target string) bool {
	if !fs.ValidPath(target) || len(target) > 250 || strings.Count(target, "/") > maxDepth {
		return false
	}
	for part := range strings.SplitSeq(strings.ToLower(target), "/") {
		switch part {
		case "archive", "archives", "archived", "generated", "_site", "dist", "build", "target":
			return false
		}
		if strings.HasPrefix(part, ".") {
			return false
		}
	}
	return true
}

func guideTargets(body string, visit func(string)) {
	fence := ""
	comment := false
	for raw := range strings.Lines(body) {
		line := strings.TrimSpace(raw)
		if fence != "" {
			if strings.HasPrefix(line, fence) && strings.Trim(line, fence[:1]) == "" {
				fence = ""
			}
			continue
		}
		if comment || strings.Contains(line, "<!--") {
			comment = !strings.Contains(line, "-->")
			continue
		}
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			fence = line[:len(line)-len(strings.TrimLeft(line, line[:1]))]
			continue
		}
		if strings.HasPrefix(raw, "    ") || strings.HasPrefix(raw, "\t") ||
			strings.ContainsAny(line, "`\\<>") {
			continue
		}
		for _, m := range documentLink.FindAllStringSubmatchIndex(line, -1) {
			if m[0] > 0 && line[m[0]-1] == '!' {
				continue
			}
			target := strings.TrimPrefix(line[m[2]:m[3]], "./")
			if literalDocument(target) {
				visit(target)
			}
		}
	}
}

// Use only the original walk. A symlink, nested repository or skipped
// directory cannot establish either presence or absence.
func (p *project) document(file string) (exists, known bool) {
	for dir := path.Dir(file); dir != "."; dir = path.Dir(dir) {
		if n, ok := p.nodes[strings.ToLower(dir)]; ok && (n.name != dir || !n.mode.IsDir()) {
			return false, false
		}
	}
	n, ok := p.nodes[strings.ToLower(file)]
	return ok, !ok || n.name == file && n.mode.IsRegular()
}

func (p *project) guideLinks(r *Record) {
	const id = "guide-links"
	if p.partial {
		p.add(r, id, id, false, false, "Guide links could not be checked.",
			"Repeat the review with a complete checkout inventory.")
		return
	}
	checked := 0
	missing := Locations{Reason: "Guide and missing document"}
	uncertain := false
	for file, body := range p.files {
		if !guide(file) {
			continue
		}
		guideTargets(body, func(target string) {
			dest := path.Join(path.Dir(file), target)
			exists, known := p.document(dest)
			if !known {
				uncertain = true
				return
			}
			checked++
			if !exists {
				missing.add(file + " → " + dest)
			}
		})
	}
	noun := "links"
	if checked == 1 {
		noun = "link"
	}
	evidence := fmt.Sprintf("Checked %d relative Markdown %s in testing and security guides. "+
		"Missing targets: %d. Only file presence was checked.", checked, noun, missing.Total)
	if checked == 0 {
		evidence = "No supported relative Markdown links could be checked in testing or security guides."
	}
	if uncertain {
		evidence += " Some targets could not be resolved safely."
	}
	p.add(r, id, id, missing.Total == 0, missing.Total > 0 || checked > 0 && !uncertain, evidence,
		"Fix broken links or restore the referenced documents so readers can find the guidance.")
	p.locate(r, id, missing)
}
