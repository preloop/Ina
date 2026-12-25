// Package buyer renders an offline reading view of a public assurance run,
// organized by the questions a buyer asks about account isolation,
// permissions, credential handling and execution controls.
//
// The view is first-party evidence tied to one revision. A passing suite
// applies to its selected cases and is never presented as production assurance.
package buyer

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

//go:embed report.html
var page string

//go:embed questions.css
var stylesheet string

var layout = template.Must(template.New("report").Funcs(template.FuncMap{
	"inlineCSS": func() template.CSS { return template.CSS(stylesheet) },
}).Parse(page))

// Hosted renders the same report with a separate same-origin stylesheet.
func Hosted(payload []byte) ([]byte, []byte, error) {
	view, err := Build(payload)
	if err != nil {
		return nil, nil, err
	}
	view.Hosted = true
	var html strings.Builder
	if err := layout.Execute(&html, view); err != nil {
		return nil, nil, err
	}
	return []byte(html.String()), []byte(stylesheet), nil
}

// run is the subset of the public assurance run format used by this view.
// The optional assessment covers repository controls and stays with the
// signed assurance report.
type run struct {
	Public      *bool    `json:"public"`
	Repo        string   `json:"repo"`
	SHA         string   `json:"sha"`
	CheckedAt   string   `json:"checked_at"`
	Steps       []step   `json:"steps"`
	Findings    []string `json:"findings"`
	Limitations []string `json:"limitations"`
}

type step struct {
	Name    string `json:"name"`
	Command string `json:"command"`
	Status  string `json:"status"`
	Output  string `json:"output"`
}

type suite struct {
	Name, Selector string
	// Covers says what the selected cases exercise. Open says what they leave
	// for other evidence.
	Covers, Open string
}

type question struct {
	Title, Ask string
	Suites     []suite
	// Next is evidence the test suites cannot supply, whatever their result.
	Next string
}

var questions = []question{
	{
		Title: "Account isolation",
		Ask:   "Can one account read or change another account's data?",
		Suites: []suite{
			{"account isolation", "tests/security/test_account_scoped_lookups.py",
				"account-scoped reads and writes for selected records, including cross-account denials",
				"Other APIs, data stores and deployment boundaries outside the selected lookups."},
		},
		Next: "Tenant boundary evidence from the deployed service, such as an independent test of the running system.",
	},
	{
		Title: "Permissions",
		Ask:   "Who can change approvals and write to shared sessions?",
		Suites: []suite{
			{"approval permissions", "tests/security/test_approval_bypass_permission_gate.py",
				"permission checks for listing and changing approval overrides, with and without the authorization plugin",
				"Behavior is permissive when no authorizer is installed. Confirm the authorizer and roles that are in effect."},
			{"session write permissions", "tests/endpoints/test_session_write_permissions.py",
				"saved search sharing and access to session submission and replay handlers by role",
				"Authorization inside the downstream execution service."},
		},
		Next: "The roles, role assignments and authorizer configured in the environment you will use.",
	},
	{
		Title: "Credential handling",
		Ask:   "Are stored credentials masked in responses and removed from recorded data?",
		Suites: []suite{
			{"mcp credential masking", "tests/endpoints/test_mcp_server_secret_redaction.py",
				"masking in server reads, policy snapshots and rollback diffs",
				"Credential storage, rotation and other response or logging paths."},
			{"gateway text redaction", "tests/services/test_gateway_text_redaction.py",
				"pattern-based masking against synthetic credential strings",
				"Credential formats outside the fixture set, and whether every output path invokes the scrubber."},
			{"sensitive data redaction", "tests/services/test_sensitive_data_redaction.py",
				"configured redaction rules applied before selected records are stored",
				"Other data types and storage paths, and the rules deployed in a live installation."},
		},
		Next: "How credentials are stored, encrypted and rotated in the deployed service, and who can read them.",
	},
	{
		Title: "Execution controls",
		Ask:   "What stops an action from running without permission or approval?",
		Suites: []suite{
			{"execution controls", "tests/endpoints/test_control_permissions.py",
				"permission checks before side effects for selected desktop, agent and execution actions",
				"Control surfaces outside the selected routes, and deployed permissions."},
			{"flow approval policy", "tests/services/test_flow_approval_policy.py",
				"default and explicit approval decisions, and grants bound to session, account and execution lifetime",
				"The policies and grants configured in a live installation."},
			{"external approvals", "tests/services/test_external_approval_boundaries.py",
				"handoff URL validation, bounded webhook input and redaction of selected result fields",
				"Partner-side authorization, delivery and behavior with a live external provider."},
		},
		Next: "The approval policies configured for your workspace and a record of them being enforced on real executions.",
	},
}

// View is the data rendered by the report template.
type View struct {
	Hosted                bool
	Repo, SHA, CheckedAt  string
	Questions             []Answer
	Other                 []Record
	Findings, Limitations []string
	Expected, Recorded    int
	Counts                map[string]int
}

// Answer is one buyer question with what the run does and does not show.
type Answer struct {
	Title, Ask, Verdict, Tone      string
	Observations, Unknowns, Needed []string
	Records                        []Record
}

// Record is one recorded step with its transcript for drill-down.
type Record struct {
	ID, Name, Command, Status, Cases, Output string
}

var (
	commit   = regexp.MustCompile(`^[a-fA-F0-9]{40}([a-fA-F0-9]{24})?$`)
	summary  = regexp.MustCompile(`(?m)^=+ (.*) in [0-9.]+s\b.*=+[ \t\r]*$`)
	tally    = regexp.MustCompile(`([0-9]{1,9}) (passed|failed|skipped|errors?|xfailed|xpassed|deselected)\b`)
	caseLine = regexp.MustCompile(`(?m)\b(PASSED|FAILED|SKIPPED|ERROR|XFAIL|XPASS)\b.*\[ *[0-9]{1,3}%\][ \t\r]*$`)
	doubles  = regexp.MustCompile(`(?i)mock|monkeypatch|stub|fake`)
)

// Render parses a public assurance run and writes a self-contained HTML page.
// Errors never echo the submitted text.
func Render(w io.Writer, payload []byte) error {
	view, err := Build(payload)
	if err != nil {
		return err
	}
	return layout.Execute(w, view)
}

// Build parses a public assurance run into the buyer view.
func Build(payload []byte) (View, error) {
	var input run
	if !utf8.Valid(payload) || json.Unmarshal(payload, &input) != nil {
		return View{}, errors.New("input must be a UTF-8 JSON assurance run")
	}
	if input.Public == nil || !*input.Public {
		return View{}, errors.New("input must declare public: true")
	}
	if input.Repo != "preloop/preloop" || !commit.MatchString(input.SHA) {
		return View{}, errors.New("input must identify preloop/preloop and a full hexadecimal commit SHA")
	}
	if _, err := time.Parse(time.RFC3339, input.CheckedAt); err != nil {
		return View{}, errors.New("checked_at must be an RFC3339 timestamp")
	}
	for i, item := range input.Steps {
		if item.Status != "passed" && item.Status != "failed" && item.Status != "unknown" {
			return View{}, fmt.Errorf("step %d status must be passed, failed, or unknown", i+1)
		}
	}

	view := View{
		Repo: input.Repo, SHA: strings.ToLower(input.SHA), CheckedAt: input.CheckedAt,
		Counts: map[string]int{},
	}
	for _, text := range input.Findings {
		view.Findings = append(view.Findings, clean(text))
	}
	for _, text := range input.Limitations {
		view.Limitations = append(view.Limitations, clean(text))
	}
	used := make([]bool, len(input.Steps))
	for _, topic := range questions {
		answer := Answer{Title: topic.Title, Ask: topic.Ask}
		var failed, incomplete bool
		for _, expected := range topic.Suites {
			view.Expected++
			found := false
			for i, item := range input.Steps {
				if used[i] || !matches(item, expected) {
					continue
				}
				used[i], found = true, true
				view.Counts[item.Status]++
				record := Record{
					ID: "record-" + strconv.Itoa(i+1), Name: clean(item.Name),
					Command: clean(item.Command), Status: item.Status, Output: clean(item.Output),
				}
				failed = failed || item.Status == "failed"
				incomplete = incomplete || item.Status == "unknown"
				record.Cases = observe(&answer, expected, item)
				answer.Records = append(answer.Records, record)
			}
			if found {
				view.Recorded++
				answer.Needed = append(answer.Needed, expected.Open)
				continue
			}
			incomplete = true
			answer.Unknowns = append(answer.Unknowns,
				fmt.Sprintf("The “%s” suite has no record in this run, so nothing was observed for it.", expected.Name))
			answer.Needed = append(answer.Needed,
				fmt.Sprintf("A transcript of %s at this revision.", expected.Selector))
		}
		answer.Needed = append(answer.Needed, topic.Next)
		switch {
		case failed:
			answer.Verdict, answer.Tone = "Failing cases recorded", "gap"
		case len(answer.Records) == 0:
			answer.Verdict, answer.Tone = "No evidence in this run", "unknown"
		case incomplete:
			answer.Verdict, answer.Tone = "Evidence incomplete", "unknown"
		case len(answer.Unknowns) > 0:
			answer.Verdict, answer.Tone = "Observed in selected tests, with open items", "open"
		default:
			answer.Verdict, answer.Tone = "Observed in selected tests", "observed"
		}
		view.Questions = append(view.Questions, answer)
	}
	for i, item := range input.Steps {
		if !used[i] {
			view.Other = append(view.Other, Record{
				ID: "record-" + strconv.Itoa(i+1), Name: clean(item.Name),
				Command: clean(item.Command), Status: item.Status, Output: clean(item.Output),
			})
		}
	}
	return view, nil
}

// matches follows the assurance report: the suite name, with an optional
// " · N tests" display suffix, and a pytest command selecting the suite file.
func matches(item step, expected suite) bool {
	name, _, _ := strings.Cut(item.Name, " · ")
	args := strings.Fields(item.Command)
	return strings.ToLower(strings.TrimSpace(name)) == expected.Name &&
		slices.Contains(args, "pytest") && slices.Contains(args, expected.Selector)
}

// observe adds what one recorded suite shows and leaves open, and returns a
// short case count for the drill-down heading.
func observe(answer *Answer, expected suite, item step) string {
	passed, failed, skipped, counted := count(item.Output)
	label := "“" + expected.Name + "”"
	unknown := func(format string, args ...any) {
		answer.Unknowns = append(answer.Unknowns, label+": "+fmt.Sprintf(format, args...))
	}
	switch item.Status {
	case "passed":
		cases := "the selected cases"
		if counted && passed > 0 {
			cases = plural(passed, "selected case")
		}
		answer.Observations = append(answer.Observations,
			fmt.Sprintf("%s: %s passed at this revision, covering %s.", label, cases, expected.Covers))
		if counted && (failed > 0 || passed == 0) {
			unknown("the recorded status is passed, but the transcript counts %d passed and %d failed.", passed, failed)
		}
	case "failed":
		detail := "failing cases"
		if counted && failed > 0 {
			detail = plural(failed, "failing case")
		}
		answer.Observations = append(answer.Observations,
			fmt.Sprintf("%s: recorded as failed with %s. Treat the covered behavior as an open gap at this revision.", label, detail))
	default:
		unknown("the run recorded an unknown result, so nothing was observed.")
	}
	if !counted {
		unknown("the transcript has no recognizable pytest result lines, so case counts are unverified.")
	}
	if skipped > 0 {
		unknown("%s skipped, deselected or expected to fail, and so supplied no evidence.", plural(skipped, "case was", "cases were"))
	}
	if doubles.MatchString(item.Command) || doubles.MatchString(item.Output) {
		unknown("the transcript refers to mocks or other test doubles. Behavior against the real dependency was not observed.")
	}
	if !counted {
		return "case counts unverified"
	}
	return fmt.Sprintf("%d passed, %d failed, %d not run", passed, failed, skipped)
}

// count reads the last pytest summary line, or falls back to verbose result
// lines. Errors count as failures. Skipped, deselected and expected-failure
// cases are reported together because none of them supplies evidence.
func count(output string) (passed, failed, skipped int, ok bool) {
	add := func(kind string, n int) {
		switch strings.ToLower(kind) {
		case "passed":
			passed += n
		case "failed", "error", "errors":
			failed += n
		default:
			skipped += n
		}
		ok = true
	}
	if lines := summary.FindAllStringSubmatch(output, -1); len(lines) > 0 {
		for _, part := range tally.FindAllStringSubmatch(lines[len(lines)-1][1], -1) {
			n, _ := strconv.Atoi(part[1])
			add(part[2], n)
		}
		if ok {
			return
		}
	}
	for _, line := range caseLine.FindAllStringSubmatch(output, -1) {
		add(line[1], 1)
	}
	return
}

func plural(n int, forms ...string) string {
	if n == 1 {
		return "1 " + forms[0]
	}
	if len(forms) > 1 {
		return strconv.Itoa(n) + " " + forms[1]
	}
	return strconv.Itoa(n) + " " + forms[0] + "s"
}

// clean keeps transcripts readable and inert: terminal control sequences and
// invisible format characters, including bidirectional overrides, are shown
// as U+FFFD. The template escapes HTML.
func clean(text string) string {
	return strings.Map(func(char rune) rune {
		switch {
		case char == '\n' || char == '\t':
			return char
		case char == '\r':
			return -1
		case unicode.IsControl(char) || unicode.Is(unicode.Cf, char):
			return unicode.ReplacementChar
		}
		return char
	}, text)
}
