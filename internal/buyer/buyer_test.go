package buyer

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func render(t *testing.T, name string) (View, string) {
	t.Helper()
	payload, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	view, err := Build(payload)
	if err != nil {
		t.Fatal(err)
	}
	var page bytes.Buffer
	if err := Render(&page, payload); err != nil {
		t.Fatal(err)
	}
	return view, page.String()
}

func answer(t *testing.T, view View, title string) Answer {
	t.Helper()
	for _, item := range view.Questions {
		if item.Title == title {
			return item
		}
	}
	t.Fatalf("no answer for %q", title)
	return Answer{}
}

func contains(items []string, text string) bool {
	return strings.Contains(strings.Join(items, "\n"), text)
}

func TestCompleteRunGroupsSuitesByBuyerQuestion(t *testing.T) {
	view, page := render(t, "complete.json")
	if view.Recorded != 9 || view.Expected != 9 || view.Counts["passed"] != 9 {
		t.Fatalf("recorded %d of %d, counts %v", view.Recorded, view.Expected, view.Counts)
	}
	want := map[string]int{"Account isolation": 1, "Permissions": 2, "Credential handling": 3, "Execution controls": 3}
	for title, records := range want {
		item := answer(t, view, title)
		if len(item.Records) != records || item.Verdict != "Observed in selected tests" {
			t.Errorf("%s: %d records, verdict %q", title, len(item.Records), item.Verdict)
		}
		if len(item.Observations) != records || len(item.Unknowns) != 0 || len(item.Needed) != records+1 {
			t.Errorf("%s: observations %v unknowns %v needed %v", title, item.Observations, item.Unknowns, item.Needed)
		}
	}
	// The display suffix on a suite name still maps, and unrelated suites stay out of the questions.
	if !contains(answer(t, view, "Account isolation").Observations, "4 selected cases passed at this revision") {
		t.Error("account isolation observation lacks the case count")
	}
	if len(view.Other) != 1 || view.Other[0].Name != "ci health signatures" {
		t.Errorf("other checks: %+v", view.Other)
	}
	for _, text := range []string{
		"0123456789abcdef0123456789abcdef01234567",
		`<time datetime="2026-01-15T10:30:00Z">2026-01-15T10:30:00Z</time>`,
		"9 of 9 expected",
		`<details id="record-1">`,
		"tests/security/test_account_scoped_lookups.py::test_case_0 PASSED",
	} {
		if !strings.Contains(page, text) {
			t.Errorf("page lacks %q", text)
		}
	}
}

func TestFirstPartyLabelAndNoAssuranceClaim(t *testing.T) {
	for _, name := range []string{"complete.json", "gaps.json"} {
		view, page := render(t, name)
		for _, text := range []string{
			"<strong>First-party evidence.</strong>",
			"not an independent audit",
			"not production assurance",
		} {
			if !strings.Contains(strings.Join(strings.Fields(page), " "), text) {
				t.Errorf("%s: page lacks %q", name, text)
			}
		}
		// Generated wording must never upgrade a test result to a guarantee.
		var generated []string
		for _, item := range view.Questions {
			generated = append(generated, item.Verdict)
			generated = append(generated, item.Observations...)
		}
		lower := strings.ToLower(strings.Join(generated, "\n"))
		for _, claim := range []string{"secure", "assur", "guarantee", "verified", "compliant", "safe", "production"} {
			if strings.Contains(lower, claim) {
				t.Errorf("%s: generated wording contains %q", name, claim)
			}
		}
	}
}

func TestMissingSuitesAreUnknown(t *testing.T) {
	view, page := render(t, "gaps.json")
	if view.Recorded != 4 || view.Expected != 9 {
		t.Fatalf("recorded %d of %d", view.Recorded, view.Expected)
	}
	permissions := answer(t, view, "Permissions")
	if permissions.Verdict != "No evidence in this run" || len(permissions.Observations) != 0 || len(permissions.Unknowns) != 2 {
		t.Errorf("permissions: %+v", permissions)
	}
	if !contains(permissions.Needed, "A transcript of tests/endpoints/test_session_write_permissions.py at this revision.") {
		t.Errorf("permissions needed: %v", permissions.Needed)
	}
	credentials := answer(t, view, "Credential handling")
	if credentials.Verdict != "Evidence incomplete" || !contains(credentials.Unknowns, "“gateway text redaction” suite has no record") {
		t.Errorf("credentials: %+v", credentials)
	}
	if !strings.Contains(page, "Nothing was observed for this question in this run.") {
		t.Error("page lacks the empty observation text")
	}
}

func TestSkippedCasesAndMocksAreUnknown(t *testing.T) {
	view, _ := render(t, "gaps.json")
	isolation := answer(t, view, "Account isolation")
	if isolation.Verdict != "Observed in selected tests, with open items" || isolation.Tone != "open" {
		t.Errorf("verdict %q tone %q", isolation.Verdict, isolation.Tone)
	}
	if !contains(isolation.Observations, "2 selected cases passed") ||
		!contains(isolation.Unknowns, "1 case was skipped, deselected or expected to fail") {
		t.Errorf("isolation: %+v", isolation)
	}
	if isolation.Records[0].Cases != "2 passed, 0 failed, 1 not run" {
		t.Errorf("cases %q", isolation.Records[0].Cases)
	}
	if !contains(answer(t, view, "Credential handling").Unknowns, "“mcp credential masking”: the transcript refers to mocks") {
		t.Error("mock use is not listed as unknown")
	}
}

func TestFailedAndUnknownResults(t *testing.T) {
	view, _ := render(t, "gaps.json")
	execution := answer(t, view, "Execution controls")
	if execution.Verdict != "Failing cases recorded" || execution.Tone != "gap" {
		t.Errorf("verdict %q tone %q", execution.Verdict, execution.Tone)
	}
	if !contains(execution.Observations, "“execution controls”: recorded as failed with 1 failing case.") ||
		!contains(execution.Unknowns, "“flow approval policy”: the run recorded an unknown result") ||
		!contains(execution.Unknowns, "“flow approval policy”: the transcript has no recognizable pytest result lines") ||
		!contains(execution.Unknowns, "“external approvals” suite has no record") {
		t.Errorf("execution: %+v", execution)
	}
}

func TestPassedStatusContradictedByTranscript(t *testing.T) {
	payload := []byte(`{"public":true,"repo":"preloop/preloop","sha":"0123456789abcdef0123456789abcdef01234567",
		"checked_at":"2026-01-15T10:30:00Z","findings":[],"limitations":[],"steps":[{"name":"account isolation",
		"command":"pytest tests/security/test_account_scoped_lookups.py","status":"passed",
		"output":"===== 1 failed, 3 passed, 2 deselected, 1 xfailed, 1 error in 1.00s =====\n"}]}`)
	view, err := Build(payload)
	if err != nil {
		t.Fatal(err)
	}
	isolation := answer(t, view, "Account isolation")
	if !contains(isolation.Unknowns, "the recorded status is passed, but the transcript counts 3 passed and 2 failed") ||
		!contains(isolation.Unknowns, "3 cases were skipped") {
		t.Errorf("unknowns: %v", isolation.Unknowns)
	}
}

func TestSuiteNameWithoutItsSelectorIsNotMapped(t *testing.T) {
	payload := []byte(`{"public":true,"repo":"preloop/preloop","sha":"0123456789abcdef0123456789abcdef01234567",
		"checked_at":"2026-01-15T10:30:00Z","findings":[],"limitations":[],"steps":[{"name":"account isolation",
		"command":"pytest tests/other.py","status":"passed","output":"===== 1 passed in 1.00s =====\n"}]}`)
	view, err := Build(payload)
	if err != nil {
		t.Fatal(err)
	}
	if view.Recorded != 0 || len(view.Other) != 1 || answer(t, view, "Account isolation").Verdict != "No evidence in this run" {
		t.Errorf("view: %+v", view)
	}
}

func TestSafeRendering(t *testing.T) {
	_, page := render(t, "gaps.json")
	for _, text := range []string{"<script", "<img", "<b>", "\x1b", "‮", "onerror=alert(1)>"} {
		if strings.Contains(page, text) {
			t.Errorf("page contains unescaped %q", text)
		}
	}
	for _, text := range []string{
		"&lt;script&gt;alert(&#34;x&#34;)&lt;/script&gt;",
		"&lt;img src=x onerror=alert(1)&gt;",
		"lint &lt;b&gt;extra&lt;/b&gt;",
		"�[31mred",
	} {
		if !strings.Contains(page, text) {
			t.Errorf("page lacks escaped %q", text)
		}
	}
}

func TestPageIsSelfContained(t *testing.T) {
	for _, name := range []string{"complete.json", "gaps.json"} {
		_, page := render(t, name)
		// The gaps fixture carries markup as text; it must stay escaped.
		for _, text := range []string{"http://", "https://", "//", "<link", "<script", "<iframe", "<img", "<form", " src=\"", " href=", "url(", "@import"} {
			if strings.Contains(page, text) {
				t.Errorf("%s: page contains %q", name, text)
			}
		}
		if !strings.Contains(page, `content="default-src 'none'; style-src 'unsafe-inline'"`) {
			t.Errorf("%s: page lacks the content security policy", name)
		}
	}
}

func TestRejectedInputIsNotEchoed(t *testing.T) {
	const marker = "private-marker"
	base := `"repo":"preloop/preloop","sha":"0123456789abcdef0123456789abcdef01234567","checked_at":"2026-01-15T10:30:00Z","steps":[]`
	for name, payload := range map[string]string{
		"not json":      marker,
		"invalid utf-8": "{\"public\":true,\"x\":\"\xff\"}",
		"not public":    `{"public":false,` + base + `}`,
		"public absent": `{` + base + `}`,
		"other repo":    `{"public":true,"repo":"` + marker + `","sha":"0123456789abcdef0123456789abcdef01234567","checked_at":"2026-01-15T10:30:00Z"}`,
		"short sha":     `{"public":true,"repo":"preloop/preloop","sha":"` + marker + `","checked_at":"2026-01-15T10:30:00Z"}`,
		"bad time":      `{"public":true,"repo":"preloop/preloop","sha":"0123456789abcdef0123456789abcdef01234567","checked_at":"` + marker + `"}`,
		"bad status":    `{"public":true,` + strings.Replace(base, `[]`, `[{"name":"n","command":"c","status":"`+marker+`","output":""}]`, 1) + `}`,
	} {
		var page bytes.Buffer
		err := Render(&page, []byte(payload))
		if err == nil || page.Len() != 0 {
			t.Errorf("%s: accepted", name)
		} else if strings.Contains(err.Error(), marker) {
			t.Errorf("%s: error echoes input: %v", name, err)
		}
	}
}
