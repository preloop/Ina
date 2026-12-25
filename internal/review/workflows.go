package review

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	testCommand     = regexp.MustCompile(`^(?:go test|npm (?:run )?(?:test|ci:test)|yarn test|pnpm (?:run )?test|(?:python3? -m )?(?:pytest|unittest)|cargo test|make test|bundle exec (?:rake test|rspec)|(?:\./)?gradlew test|mvn (?:test|verify)|dotnet test|composer test|bun test)(?:\s|$)`)
	securityCommand = regexp.MustCompile(`^(?:govulncheck|gosec|npm audit|pip-audit|cargo audit|bandit|semgrep ci|trivy fs)(?:\s|$)`)
	trigger         = regexp.MustCompile(`\b(?:push|pull_request|merge_group)\b`)
	release         = regexp.MustCompile(`\b(?:release|tags)\b`)
	actionPin       = regexp.MustCompile(`^[\w.-]+/[\w./-]+@[0-9a-fA-F]{40}$`)
	attester        = regexp.MustCompile(`^actions/attest(?:-build-provenance)?@(?:v[1-9][0-9.]*|[0-9a-fA-F]{40})$`)
)

func clean(raw string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(raw), "#")
	return strings.TrimSpace(line)
}

type workflow struct {
	test, security, attest, restricted bool
	actions, pins                      int
}

func (w *workflow) command(s string) {
	s = strings.Trim(strings.TrimSpace(s), `"'`)
	if contains(s, "||", ";", "|", " & ", "--passWithNoTests", "--if-present") {
		return
	}
	w.test = w.test || testCommand.MatchString(s)
	w.security = w.security || securityCommand.MatchString(s)
}

// Inspect a conservative subset of block YAML. Only count commands under
// run/script, and never evaluate expressions, includes or shell syntax.
func inspect(body string, github bool) workflow {
	var w workflow
	var section string
	var event, ship, steps, soft, write, read, attestStep bool
	block, stepIndent := -1, -1
	for raw := range strings.Lines(body) {
		line := clean(raw)
		if line == "" {
			continue
		}
		indent := len(raw) - len(strings.TrimLeft(raw, " "))
		if block >= 0 && indent > block {
			w.command(strings.TrimPrefix(line, "- "))
			continue
		}
		block = -1
		item := strings.HasPrefix(line, "- ")
		if item {
			line = strings.TrimSpace(line[2:])
		}
		k, v := pair(line)
		k = strings.Trim(k, `"'`)
		if indent == 0 && !item {
			section = k
			steps = false
		}
		if !github {
			if k == "allow_failure" && v != "false" {
				soft = true
			}
			if k == "script" && indent > 0 {
				block = indent
				w.command(v)
			}
			continue
		}
		switch section {
		case "on":
			event = event || trigger.MatchString(line)
			ship = ship || release.MatchString(line)
		case "permissions":
			if indent == 0 {
				read = v == "{}" || v == "read-all" || (strings.HasPrefix(v, "{") && strings.Contains(v, ": read"))
			}
			if indent > 0 && (v == "read" || v == "none") {
				read = true
			}
			if strings.Contains(v, "write") {
				write = true
			}
		case "jobs":
			if item || indent <= stepIndent {
				attestStep = false
			}
			if k == "permissions" && v != "" && v != "{}" && v != "read-all" {
				write = true
			}
			if v == "write" {
				write = true
			}
			if (k == "continue-on-error" && v != "false") || (k == "if" && v == "false") {
				soft = true
			}
			if k == "steps" {
				stepIndent = indent
				steps = true
				continue
			}
			if indent <= stepIndent && !item {
				steps = false
			}
			if k == "run" && steps {
				block = indent
				if item {
					block += 2
				}
				w.command(v)
			}
			if k == "uses" && !strings.HasPrefix(v, "./") && !strings.HasPrefix(v, "$/.github/") {
				w.actions++
				if actionPin.MatchString(v) {
					w.pins++
				}
				if steps && attester.MatchString(v) {
					attestStep = true
				}
				if strings.HasPrefix(v, "github/codeql-action/analyze@") {
					w.security = true
				}
			}
			if attestStep && (k == "subject-path" || k == "subject-digest") && v != "" {
				w.attest = true
			}
		}
	}
	w.test = w.test && !soft && (!github || event)
	w.security = w.security && !soft
	w.attest = w.attest && ship && !soft
	w.restricted = read && !write
	return w
}

func (p *project) workflows(r *Record) workflow {
	var summary workflow
	files, github, restricted, gates := 0, 0, 0, 0
	for file, body := range p.files {
		if category(file) != "ci" {
			continue
		}
		files++
		gh := file != ".gitlab-ci.yml"
		w := inspect(body, gh)
		if gh {
			github++
			if w.restricted {
				restricted++
			}
		}
		if w.test {
			gates++
		}
		summary.actions += w.actions
		summary.pins += w.pins
		summary.security = summary.security || w.security
		summary.attest = summary.attest || w.attest
	}
	p.add(r, "ci", "ci-tests", gates > 0, true,
		fmt.Sprintf(
			"Recognized change-triggered GitHub or GitLab test scripts "+
				"without explicit failure allowances in %d of %d CI files. "+
				"Required checks were not verified.", gates, files),
		"Run the test suite on each proposed change and require a "+
			"passing result before merge to catch regressions.")
	p.add(r, "ci", "action-pinning", summary.pins == summary.actions, summary.actions > 0,
		fmt.Sprintf(
			"Full commit pins on %d of %d external GitHub uses "+
				"declarations. Publisher identity was not verified.", summary.pins, summary.actions),
		"Review each external action's origin and pin its full commit "+
			"ID so moving tags cannot change the build.")
	p.add(r, "ci", "workflow-permissions", restricted == github, github > 0,
		fmt.Sprintf(
			"Explicit read-only or empty permission defaults without "+
				"observed write grants in %d of %d GitHub workflows. "+
				"Effective permissions were not queried.", restricted, github),
		"Default workflow permissions to contents read or none. "+
			"Isolate necessary write grants to individual jobs to limit "+
			"unintended changes.")
	return summary
}
