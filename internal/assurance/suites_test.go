package assurance

import (
	"bytes"
	"strings"
	"testing"
)

func TestBuildReportSuiteCoverage(t *testing.T) {
	report := run{Repo: "preloop/preloop", SHA: strings.Repeat("a", 40), CheckedAt: "2026-01-02T03:04:05Z"}
	questions := map[string]bool{}
	for name, topic := range suiteTopics {
		questions[topic.Question] = true
		report.Steps = append(report.Steps, step{
			Name: name + " · 2 tests", Command: "python -m pytest -v " + topic.Selector,
			Status: "passed", Output: "Synthetic result.",
		})
	}
	if len(questions) != 11 || questions[""] {
		t.Fatal("expected 11 distinct assurance questions")
	}
	report.Steps = append(report.Steps, step{
		Name: "Account isolation", Command: "pytest tests/test_different.py", Status: "unknown",
	})

	view := buildReport(report)
	expectedCounts := []int{2, 4, 4, 1, 1}
	if len(view.Coverage) != len(expectedCounts) {
		t.Fatalf("got %d coverage themes", len(view.Coverage))
	}
	for i, group := range view.Coverage {
		if len(group.Steps) != expectedCounts[i] {
			t.Errorf("%s contains %d suites, want %d", group.Title, len(group.Steps), expectedCounts[i])
		}
		for _, suite := range group.Steps {
			if i < len(expectedCounts)-1 && (suite.Question == "" || suite.Exercises == "" || suite.Limit == "") {
				t.Errorf("missing assurance context for %s", suite.Name)
			}
			if i == len(expectedCounts)-1 && suite.Question != "" {
				t.Errorf("unrecognized command received assurance context: %s", suite.Name)
			}
		}
	}

	var html bytes.Buffer
	if err := pageTemplate.Execute(&html, view); err != nil {
		t.Fatal(err)
	}
	for question := range questions {
		if !strings.Contains(html.String(), question) {
			t.Errorf("missing rendered question %q", question)
		}
	}
	if strings.Count(html.String(), "<details>") != 12 {
		t.Fatal("all suite transcripts must be available")
	}
}

func TestPublicTranscriptRecognizesOnlyDocumentedFixtureLabels(t *testing.T) {
	const selector = "tests/services/test_gateway_text_redaction.py"
	const prefix = selector + "::test_redaction_rules["
	const result = "] PASSED [ 50%]"
	const contact = "example@example.invalid"
	pemHeader := "-----BEGIN " + "PRIVATE KEY-----"
	pemFooter := "-----END " + "PRIVATE KEY-----"
	valid := prefix + contact + result
	stub := prefix + pemHeader + `\nFIXTURE\n` + pemFooter + result
	for _, test := range []struct {
		name, output string
		want         bool
	}{
		{"known example label", valid, true},
		{"short escaped PEM fixture", stub, true},
		{"captured output", valid + "\nCaptured " + contact, false},
		{"different case", strings.Replace(valid, "test_redaction_rules", "test_other", 1), false},
		{"unexpected suffix", valid + " " + contact, false},
		{"actual PEM block", pemHeader + "\n" + strings.Repeat("Z", 35) + "\n" + pemFooter, false},
		{"long escaped PEM in label", prefix + pemHeader + `\n` + strings.Repeat("Z", 35) + `\n` + pemFooter + result, false},
		{"local home path in label", prefix + "read /home/fixture/file" + result, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := publicTranscript(step{Name: "Gateway text redaction", Command: "pytest " + selector, Output: test.output})
			if result != test.want {
				t.Errorf("publicTranscript = %t, want %t", result, test.want)
			}
		})
	}
}
