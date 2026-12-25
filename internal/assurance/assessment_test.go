package assurance

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"

	"ina.sh/ina/internal/review"
)

const assessmentJSON = `{
  "repo": "preloop/preloop",
  "sha": "0123456789abcdef0123456789abcdef01234567",
  "dirty": "no",
  "time": "2026-01-03T03:04:05Z",
  "harness": "builtin",
  "model": "none",
  "findings": [
    {"id":"security-policy","status":"pass","evidence":"Synthetic policy includes a reporting channel.","action":""},
    {"id":"workflow-permissions","status":"gap","evidence":"Synthetic workflow declares write access.","action":"Scope write access to the release job."},
    {"id":"restore-rehearsal","status":"unknown","evidence":"No synthetic restore result was provided.","action":"Record the date and result of a rehearsal."}
  ]
}`

func assessedRun(record string) string {
	return strings.Replace(sampleRun, `"public": true,`, `"public": true, "assessment": `+record+",", 1)
}

func TestPublishAssessedRun(t *testing.T) {
	run := assessedRun(assessmentJSON)
	public, input, out, key := paths(t, run)
	if err := Publish(input, out, key, true); err != nil {
		t.Fatal(err)
	}
	payload := read(t, out, "run.json")
	sig := read(t, out, "run.sig")
	if !bytes.Equal(payload, []byte(run)) || !ed25519.Verify(public, payload, sig) {
		t.Fatal("assessment must be signed with the original input bytes")
	}
	modified := bytes.Replace(payload, []byte("Synthetic workflow"), []byte("Modified workflow"), 1)
	if ed25519.Verify(public, modified, sig) {
		t.Fatal("signature verified against a modified assessment")
	}

	html := string(read(t, out, "index.html"))
	previous := -1
	for _, fragment := range []string{
		`datetime="2026-01-02T03:04:05.123&#43;01:00"`, `datetime="2026-01-03T03:04:05Z"`,
		"builtin / none", "Synthetic workflow declares write access.", "Scope write access to the release job.",
		"No synthetic restore result was provided.", "Synthetic policy includes a reporting channel.",
		`id="steps"`, "Deterministic mode", "It uses no model",
	} {
		position := strings.Index(html, fragment)
		if position <= previous {
			t.Errorf("missing or misplaced report fragment %q", fragment)
		}
		previous = position
	}
}

func TestPublishRejectsInvalidAssessment(t *testing.T) {
	for _, test := range []struct {
		name, original, replacement string
	}{
		{"null assessment", assessmentJSON, "null"},
		{"array assessment", assessmentJSON, "[]"},
		{"unknown field", `"dirty": "no",`, `"dirty": "no", "customer": "private-fixture-marker",`},
		{"duplicate field", `"dirty": "no",`, `"dirty": "no", "dirty": "yes",`},
		{"case mismatch", `"dirty": "no",`, `"Dirty": "no",`},
		{"wrong type", `"dirty": "no",`, `"dirty": false,`},
		{"missing field", `"dirty": "no",`, ""},
		{"dirty status", `"dirty": "no"`, `"dirty": "false"`},
		{"repo mismatch", "preloop/preloop", "preloop"},
		{"commit mismatch", "0123456789abcdef0123456789abcdef01234567", strings.Repeat("a", 40)},
		{"commit unknown", "0123456789abcdef0123456789abcdef01234567", "unknown"},
		{"commit uppercase", "0123456789abcdef0123456789abcdef01234567", strings.Repeat("A", 40)},
		{"non-UTC time", "2026-01-03T03:04:05Z", "2026-01-03T03:04:05+01:00"},
		{"invalid time", "2026-01-03T03:04:05Z", "2026-13-03T03:04:05Z"},
		{"harness", "builtin", "private-fixture-marker"},
		{"model", `"model": "none"`, `"model": "/private-fixture-marker/model"`},
		{"finding duplicate field", `"status":"pass"`, `"status":"pass","status":"gap"`},
		{"finding unknown field", `"status":"pass"`, `"status":"pass","note":"private-fixture-marker"`},
		{"finding status", `"status":"pass"`, `"status":"passed"`},
		{"finding ID", "security-policy", "Security_policy"},
		{"finding ID duplicate", "restore-rehearsal", "security-policy"},
		{"null action", `"action":""`, `"action":null`},
		{"multiline", "Scope write access to the release job.", `Line one\nLine two`},
		{"bidi control", "Scope write access to the release job.", `Line one\u202e`},
		{"unicode separator", "Scope write access to the release job.", `Line one\u2028Line two`},
		{"over byte limit", "Scope write access to the release job.", strings.Repeat("é", 151)},
		{"private path", "Scope write access to the release job.", "Review /opt/private-fixture-marker/file."},
		{"parent path", "Scope write access to the release job.", "Review ../private-fixture-marker/file."},
		{"email", "Scope write access to the release job.", "Contact fixture@example.invalid."},
		{"secret assignment", "Scope write access to the release job.", "password=private-fixture-marker"},
		{"raw markup", "Scope write access to the release job.", "Open <script>fixture</script>."},
		{"prompt marker", "Scope write access to the release job.", "System prompt: private-fixture-marker"},
		{"model output marker", "Scope write access to the release job.", "Model response: private-fixture-marker"},
		{"customer detail", "Scope write access to the release job.", "Customer ID: private-fixture-marker"},
	} {
		t.Run(test.name, func(t *testing.T) {
			raw := assessedRun(strings.Replace(assessmentJSON, test.original, test.replacement, 1))
			_, input, out, key := paths(t, raw)
			reject(t, input, out, key, true)
		})
	}
	t.Run("duplicate assessment", func(t *testing.T) {
		raw := strings.Replace(assessedRun(assessmentJSON), `"public": true,`, `"public": true,"assessment": {},`, 1)
		_, input, out, key := paths(t, raw)
		reject(t, input, out, key, true)
	})
	t.Run("private transcript", func(t *testing.T) {
		raw := strings.Replace(assessedRun(assessmentJSON), `"output": ""`, `"output": "Opened /home/fixture/private-fixture-marker"`, 1)
		_, input, out, key := paths(t, raw)
		reject(t, input, out, key, true)
	})
}

func TestParseAssessmentWireFormat(t *testing.T) {
	report, err := parseRun([]byte(assessedRun(assessmentJSON)))
	if err != nil {
		t.Fatal(err)
	}
	var expected, actual any
	wire, err := json.Marshal(report.Assessment)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(assessmentJSON), &expected); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(wire, &actual); err != nil {
		t.Fatal(err)
	}
	normalizedExpected, err := json.Marshal(expected)
	if err != nil {
		t.Fatal(err)
	}
	normalizedActual, err := json.Marshal(actual)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(normalizedExpected, normalizedActual) {
		t.Fatal("assessment wire fields differ")
	}

	raw := strings.ReplaceAll(assessedRun(assessmentJSON), "0123456789abcdef0123456789abcdef01234567", strings.Repeat("a", 64))
	raw = strings.Replace(raw, `"harness": "builtin"`, `"harness": "ollama"`, 1)
	raw = strings.Replace(raw, `"model": "none"`, `"model": "fixture-model:7b"`, 1)
	raw = strings.Replace(raw, "Scope write access to the release job.", "Set read-only permissions in .github/workflows/release.yml.", 1)
	if _, err := parseRun([]byte(raw)); err != nil {
		t.Fatalf("valid 64-digit revision, relative path or model identifier rejected: %v", err)
	}
}

func TestCheckoutToSignedRun(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir := t.TempDir()
	const marker = "synthetic-local-only"
	if err := os.WriteFile(dir+"/SECURITY.md", []byte(marker+" [Plan](private-plan.md)"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/package.json", []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q", "--template="}, {"add", "SECURITY.md", "package.json"}, {"-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "fixture"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
	}
	r, err := review.Assess(dir)
	if err != nil || r.Dirty != "no" || r.SHA == "unknown" {
		t.Fatal("expected pinned clean checkout")
	}
	// The publisher confirms the checkout identity independently.
	r.Repo = "preloop/preloop"
	record, err := json.Marshal(r)
	if err != nil || bytes.Contains(record, []byte(marker)) {
		t.Fatal("expected public control evidence")
	}
	run := strings.Replace(assessedRun(string(record)), "0123456789abcdef0123456789abcdef01234567", r.SHA, 1)
	public, input, out, key := paths(t, run)
	if err := Publish(input, out, key, true); err != nil {
		t.Fatal(err)
	}
	page := read(t, out, "index.html")
	for _, private := range []string{"private-plan.md", "package.json"} {
		if bytes.Contains(read(t, out, "run.json"), []byte(private)) || bytes.Contains(record, []byte(private)) || bytes.Contains(page, []byte(private)) {
			t.Fatal("published local evidence")
		}
	}
	if !bytes.Contains(page, []byte("Missing targets: 1")) || !ed25519.Verify(public, []byte(run), read(t, out, "run.sig")) || !bytes.Contains(page, []byte(r.Findings[0].ID)) {
		t.Fatal("expected signed checkout evidence")
	}
}
