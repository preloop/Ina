package review

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func gitFixture(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=/usr/bin:/bin", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_ALLOW_PROTOCOL=", "GIT_AUTHOR_NAME=Fixture", "GIT_AUTHOR_EMAIL=test@example.invalid", "GIT_COMMITTER_NAME=Fixture", "GIT_COMMITTER_EMAIL=test@example.invalid"}
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(args[0], err)
	}
	return strings.TrimSpace(string(out))
}

func put(t *testing.T, root, file, data string) {
	t.Helper()
	name := filepath.Join(root, file)
	if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(data), 0644); err != nil {
		t.Fatal(err)
	}
}

func repo(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "sample")
	if err := os.Mkdir(root, 0755); err != nil {
		t.Fatal(err)
	}
	gitFixture(t, root, "init", "-q")
	return root
}

func assess(t *testing.T, dir string) Record {
	t.Helper()
	r, err := Assess(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !valid(r) || r.Harness != "builtin" || r.Model != "none" {
		t.Fatalf("invalid record %+v", r)
	}
	for i := 1; i < len(r.Findings); i++ {
		if rank(r.Findings[i-1].Status) > rank(r.Findings[i].Status) {
			t.Fatal("out of order")
		}
	}
	return r
}

func expect(t *testing.T, r Record, id, status string) string {
	t.Helper()
	for _, f := range r.Findings {
		if f.ID == id {
			if f.Status != status {
				t.Errorf("%s want %s, got %+v", id, status, f)
			}
			return f.Evidence
		}
	}
	t.Fatal("missing", id)
	return ""
}

func TestCheckout(t *testing.T) {
	if _, err := Assess(t.TempDir()); err == nil {
		t.Fatal("accepted non-repository")
	}
	root := repo(t)
	r := assess(t, root)
	if r.SHA != "unknown" || r.Dirty != "unknown" {
		t.Fatal(r.SHA, r.Dirty)
	}
	expect(t, r, "dependency-coverage", "unknown")
	expect(t, r, "ci-tests", "gap")
	expect(t, r, "workflow-permissions", "unknown")
	put(t, root, "sub/readme.md", "sample")
	gitFixture(t, root, "add", ".")
	gitFixture(t, root, "commit", "-qm", "Synthetic fixture")
	sha := gitFixture(t, root, "rev-parse", "HEAD")
	linked := filepath.Join(filepath.Dir(root), "linked")
	gitFixture(t, root, "worktree", "add", "--detach", "-q", linked, sha)
	for _, dir := range []string{linked, root} {
		r := assess(t, filepath.Join(dir, "sub"))
		if r.Repo != filepath.Base(dir) || r.SHA != sha || r.Dirty != "no" {
			t.Fatalf("unexpected %s %s %s", r.Repo, r.SHA, r.Dirty)
		}
	}
	put(t, root, "sub/readme.md", "changed")
	if assess(t, root).Dirty != "yes" {
		t.Fatal("missed edit")
	}
	gitFixture(t, root, "add", ".")
	if assess(t, root).Dirty != "yes" {
		t.Fatal("missed staged change")
	}
	put(t, linked, "local.txt", "untracked")
	if assess(t, linked).Dirty != "yes" {
		t.Fatal("missed new file")
	}
}

func TestSignals(t *testing.T) {
	root := repo(t)
	date := time.Now().UTC().Format(time.DateOnly)
	for file, body := range map[string]string{
		".github/CODEOWNERS":        "* @sample/team",
		"SECURITY.md":               "Report privately to sample@example.invalid. We respond within 2 business days. Supported versions include the latest release.",
		"docs/recovery.md":          date + " Backup restore drill passed.",
		"docs/testing.md":           "Weekly security checks have a triage owner. [Plan](plan.md)",
		"docs/plan.md":              "Test plan",
		"go.mod":                    "module example.invalid/sample\nrequire example.invalid/lib v1.0.0",
		"go.sum":                    strings.Repeat("x", maxFile+1),
		"pyproject.toml":            "[project]\ndependencies = ['sample']",
		"requirements/runtime.txt":  strings.Repeat("x", maxFile+1),
		"tests/data/pyproject.toml": "sample",
		"environments/universal/fixtures/rust/Cargo.toml": "sample",
		"examples/package.json":                           "{}",
		".github/dependabot.yml": `version: 2
updates:
  - package-ecosystem: pip
    directory: "/"
    exclude-paths:
      - "examples"
    schedule:
      interval: "weekly"
  - package-ecosystem: gomod
    directory: /
    schedule:
      interval: daily`,
		".github/workflows/build.yml": `on: [pull_request, release]
permissions:
  contents: read
jobs:
  verify:
    steps:
      - uses: ./.github/actions/local
      - uses: $/.github/actions/local
      - run: |
          go test ./...
      - uses: actions/attest-build-provenance@aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
        with:
          subject-path: dist/app`,
	} {
		put(t, root, file, body)
	}
	r := assess(t, root)
	if len(r.Findings) != 13 {
		t.Fatalf("unexpected findings %+v", r.Findings)
	}
	for _, f := range r.Findings {
		if f.Status != "pass" {
			t.Error(f)
		}
	}
	for _, id := range []string{"action-pinning", "pip-updates", "pip-locks"} {
		if !strings.Contains(expect(t, r, id, "pass"), "1 of 1") {
			t.Error(id)
		}
	}
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"repo", "sha", "dirty", "time", "harness", "model", "findings", "id", "status", "evidence", "action"} {
		if !strings.Contains(string(data), `"`+key+`":`) {
			t.Error(key)
		}
	}
	if strings.Contains(string(data), "example.invalid") {
		t.Fatal("source in record")
	}
}

func TestPartialCoverage(t *testing.T) {
	root := repo(t)
	put(t, root, "SECURITY.md", "Report at sample@example.invalid")
	put(t, root, "CODEOWNERS", "# * @sample")
	put(t, root, "docs/recovery.md", "2001-01-01 restore drill passed")
	put(t, root, "package.json", "{}")
	put(t, root, "web/package.json", "{}")
	put(t, root, "web/yarn.lock", "sample")
	put(t, root, ".github/dependabot.yml", "updates:\n  - package-ecosystem: npm\n    directory: /\n    schedule:\n      interval: weekly")
	put(t, root, ".github/workflows/ci.yml", `on: push
permissions: write-all
jobs:
  test:
    steps:
      - uses: sample/setup@v1
      - run: echo go test
      # - run: go test
      - run: go test ./... || true`)
	r := assess(t, root)
	for _, id := range []string{"review-ownership", "response-policy", "ci-tests", "workflow-permissions", "action-pinning", "release-attestation", "security-testing", "recovery-rehearsal"} {
		expect(t, r, id, "gap")
	}
	for _, id := range []string{"npm-updates", "npm-locks"} {
		if !strings.Contains(expect(t, r, id, "gap"), "1 of 2") {
			t.Error(id)
		}
	}
}

func TestLimitsAndIsolation(t *testing.T) {
	root := repo(t)
	put(t, root, ".gitlab-ci.yml", "test:\n  script:\n    - npm test")
	put(t, root, "docs/recovery.md", strings.Repeat("x", maxFile+1))
	put(t, root, "go.mod", "module sample")
	put(t, root, "inner/.git/HEAD", "sample")
	put(t, root, "inner/package.json", "{}")
	put(t, root, strings.Repeat("sub/", 15)+"Cargo.toml", "[package]")
	if err := os.Symlink(filepath.Join(t.TempDir(), "policy"), filepath.Join(root, "SECURITY.md")); err != nil {
		t.Fatal(err)
	}
	r := assess(t, root)
	expect(t, r, "response-policy", "unknown")
	expect(t, r, "recovery-rehearsal", "unknown")
	expect(t, r, "ci-tests", "pass")
	expect(t, r, "gomod-locks", "unknown")
	expect(t, r, "cargo-locks", "gap")
	for _, f := range r.Findings {
		if strings.HasPrefix(f.ID, "npm-") {
			t.Fatal("crossed repository boundary")
		}
	}
}

func TestHTML(t *testing.T) {
	r := assess(t, repo(t))
	r.Findings[0].Action = "Check <sample> & verify"
	data, err := HTML(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"&lt;sample&gt; &amp; verify", "Content-Security-Policy", r.Time, "Untrusted self-report"} {
		if !strings.Contains(string(data), s) {
			t.Error(s)
		}
	}
	for _, value := range []string{"bad\nline", "bad\x1b", "bad\u202e", strings.Repeat("é", 151)} {
		r.Findings[0].Action = value
		if _, err := HTML(r); err == nil {
			t.Error("accepted invalid text")
		}
	}
}

func TestGroupBudgets(t *testing.T) {
	root := repo(t)
	for i := range 18 {
		put(t, root, string(rune('a'+i))+"/README.md", strings.Repeat("x", maxFile))
	}
	put(t, root, ".github/workflows/test.yml", "on: push\npermissions: {}\njobs:\n  unit:\n    steps:\n      - run: go test ./...")
	put(t, root, "go.mod", "module sample\nrequire example.invalid/sample v1.0.0")
	put(t, root, "package.json", "{}")
	put(t, root, "renovate.json", `{"extends":["config:recommended"]}`)
	put(t, root, "package-lock.json", strings.Repeat("x", maxFile+1))
	r := assess(t, root)
	expect(t, r, "ci-tests", "pass")
	expect(t, r, "recovery-rehearsal", "unknown")
	expect(t, r, "npm-locks", "pass")
	expect(t, r, "gomod-updates", "pass")
	expect(t, r, "gomod-locks", "gap")
}

func TestWorkflowBoundaries(t *testing.T) {
	for _, s := range []string{
		"permissions:\njobs:",
		"permissions: write-all",
		"permissions: read-all\njobs:\n  build:\n    permissions:\n      contents: write",
	} {
		if inspect(s, true).restricted {
			t.Error("counted unconfirmed read-only permissions")
		}
	}
	body := `on: release
jobs:
  publish:
    steps:
      - uses: actions/attest@v2
      - uses: sample/publish@v1
        with:
          subject-path: dist/app
      - run: go test ./...`
	if w := inspect(body, true); w.attest || w.test {
		t.Error("unrelated attestation input or release-only tests")
	}
	if inspect("test:\n  script: npm test\n  allow_failure: true", false).test {
		t.Error("optional test")
	}
}

func TestSensitiveBasename(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ghp_synthetic")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	gitFixture(t, dir, "init", "-q")
	r, err := Assess(dir)
	if err != nil || r.Repo != "local" {
		t.Fatal("expected a generic repository label")
	}
}
