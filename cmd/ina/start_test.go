package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ina.sh/ina/internal/review"
)

func marker(t *testing.T, root string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
}

func TestWizardDiscovery(t *testing.T) {
	base := setup(t)
	marker(t, base)
	for _, path := range []string{
		"vendor/a", "node_modules/b", "dist", "target", ".git/internal",
		"build", "nested/app", strings.Repeat("x/", maxDepth+1),
	} {
		marker(t, filepath.Join(base, path))
	}
	sub := filepath.Join(base, "nested")
	gitfile := []byte("gitdir: ../.git/modules/nested")
	if err := os.WriteFile(filepath.Join(sub, ".git"), gitfile, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(sub, filepath.Join(base, "alias")); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	roots := discover(base, &out)
	if !slices.Equal(roots, []string{base, sub, filepath.Join(sub, "app")}) ||
		!strings.Contains(out.String(), "1 symlinks") ||
		!strings.Contains(out.String(), "1 beyond depth") {
		t.Fatal(roots, out.String())
	}
	chosen, ok := selectRoots("3, 1,3", roots)
	if !ok || !slices.Equal(chosen, []string{roots[2], base}) {
		t.Fatal(chosen)
	}
	if _, ok := selectRoots("1,4", roots); ok {
		t.Fatal("accepted invalid index")
	}
	for range maxProjects {
		d, err := os.MkdirTemp(base, "repo")
		if err != nil {
			t.Fatal(err)
		}
		marker(t, d)
	}
	if len(discover(base, &out)) != maxProjects ||
		!strings.Contains(out.String(), "limit") {
		t.Fatal("missing limit")
	}
}

func TestStartDispatch(t *testing.T) {
	base := setup(t)
	t.Chdir(base)
	marker(t, base)
	for _, tc := range []struct {
		args []string
		want string
		code int
	}{
		{nil, "ina scan", 0}, {[]string{"start"}, "Projects (", 0},
		{[]string{"start", "--help"}, "ina scan", 0},
		{[]string{"start", "all"}, "ina scan", 2},
	} {
		var out bytes.Buffer
		code := execute(tc.args, strings.NewReader("cancel\n"), &out, new(capture))
		if code != tc.code || !strings.Contains(out.String(), tc.want) {
			t.Fatal(code, out.String())
		}
	}
}

func exampleRecord() review.Record {
	return review.Record{
		Repo: "demo", SHA: "unknown", Dirty: "no", Time: "2026-01-01T00:00:00Z",
		Harness: "builtin", Model: "none",
		Findings: []review.Finding{{
			ID: "test-policy", Status: "gap",
			Evidence: "No policy found.", Action: "Add a policy.",
		}},
	}
}

type shareTransport func(*http.Request) *http.Response

func (f shareTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req), nil
}

const exampleReceipt = `{"url":"https://ina.sh/r/demo",
    "badge":"https://ina.sh/r/demo/badge.svg",
    "delete_token":"synthetic-only"}`

func response(code int, body string) *http.Response {
	return &http.Response{
		StatusCode: code,
		Header:     http.Header{"Location": {"https://example.invalid/"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestWizardBatch(t *testing.T) {
	for _, harness := range []string{"ollama", "claude"} {
		t.Run(harness, func(t *testing.T) { testWizardBatch(t, harness) })
	}
}

func testWizardBatch(t *testing.T, harness string) {
	t.Helper()
	base := setup(t)
	marker(t, base)
	marker(t, filepath.Join(base, "nested"))
	home := os.Getenv("HOME")
	var out bytes.Buffer
	var choices, calls, posts int
	explain := func(ctx context.Context, data []byte) (string, error) {
		calls++
		if string(data) != `[{"id":"test-policy","status":"gap"}]` {
			t.Fatal("unexpected advisor payload")
		}
		if calls == 2 {
			return "discard", errors.New("private error")
		}
		return "local explanation", nil
	}
	w := wizard{
		in: bufio.NewReader(strings.NewReader("0\nall\nyes\n\ny\n\n")), out: &out,
		choose: func(*bufio.Reader, io.Writer) (guide, error) {
			choices++
			return guide{harness, "demo", explain}, nil
		},
		assess: func(root string) (review.Record, error) {
			r := exampleRecord()
			r.Private = map[string]review.Locations{"test-policy": {
				Reason: "Local evidence", Paths: []string{"private/manifest"}, Total: 1,
			}}
			if root != base {
				r.Repo = "nested"
			}
			return r, nil
		},
		render: func(r review.Record) ([]byte, error) { return []byte(r.Harness), nil },
		transport: shareTransport(func(req *http.Request) *http.Response {
			posts++
			data, err := io.ReadAll(req.Body)
			r := exampleRecord()
			r.Harness, r.Model = harness, "demo"
			record, _ := json.Marshal(r)
			if err != nil || req.URL.String() != "https://ina.sh/api/v1/shares" ||
				req.Method != "POST" ||
				req.Header.Get("Content-Type") != "application/json" ||
				string(data) != `{"record":`+string(record)+`,"listed":false}` ||
				!strings.Contains(out.String(), string(data)) {
				t.Fatal("preview or request mismatch")
			}
			return response(201, exampleReceipt)
		}),
	}
	if w.run(base) != 0 || choices != 1 || calls != 2 || posts != 1 {
		t.Fatal(choices, calls, posts)
	}
	for _, want := range []string{
		`"private/manifest"`, "Add a policy.", "unverified", "30 days", "bearer link",
		"Embedding this badge exposes the link",
		`href="https://ina.sh/r/demo" rel="noreferrer"`,
		`src="https://ina.sh/r/demo/badge.svg" referrerpolicy="no-referrer"`,
		"DELETE https://ina.sh/api/v1/shares/demo", "Authorization: Bearer",
	} {
		if !strings.Contains(out.String(), want) {
			t.Error("missing", want)
		}
	}
	privateText := []string{
		"synthetic-only", "local explanation", "private error", "discard",
	}
	for _, private := range privateText {
		if strings.Contains(out.String(), private) {
			t.Error("private text printed")
		}
	}
	dirs, err := os.ReadDir(home)
	if err != nil || len(dirs) != 2 {
		t.Fatal(err, len(dirs))
	}
	for _, entry := range dirs {
		dir := filepath.Join(home, entry.Name())
		check := func(name string, mode os.FileMode) {
			t.Helper()
			info, err := os.Stat(filepath.Join(dir, name))
			if err != nil || info.Mode().Perm() != mode {
				t.Fatal(name, err)
			}
		}
		check(".", 0700)
		check("review.json", 0600)
		check("review.html", 0600)
		check("screenshot.html", 0600)
		data, err := os.ReadFile(filepath.Join(dir, "review.json"))
		var r review.Record
		if err != nil || json.Unmarshal(data, &r) != nil {
			t.Fatal("record")
		}
		page, _ := os.ReadFile(filepath.Join(dir, "review.html"))
		if string(page) != r.Harness {
			t.Fatal("HTML attribution")
		}
		files, _ := os.ReadDir(dir)
		if r.Repo == "demo" {
			check("delete_token", 0600)
			check("explanation.txt", 0600)
			token, _ := os.ReadFile(filepath.Join(dir, "delete_token"))
			explanation, _ := os.ReadFile(filepath.Join(dir, "explanation.txt"))
			if string(token) != "synthetic-only" ||
				string(explanation) != "local explanation" ||
				r.Model != "demo" || r.Harness != harness {
				t.Fatal("private files or credit")
			}
		} else if len(files) != 6 || r.Model != "none" || r.Harness != "builtin" {
			t.Fatal("failed explanation credited")
		}
	}
}

func TestWizardConsent(t *testing.T) {
	cases := []string{"", "\n", "no\ny\ny\n", "yes\nyes\n\n", "y\ny\ny", "y\ny\ny\n"}
	for _, answers := range cases {
		var out bytes.Buffer
		posts := 0
		w := wizard{
			in: bufio.NewReader(strings.NewReader(answers)), out: &out,
			transport: shareTransport(func(req *http.Request) *http.Response {
				posts++
				data, _ := io.ReadAll(req.Body)
				if !strings.Contains(string(data), `"listed":true`) ||
					!strings.Contains(out.String(), string(data)) {
					t.Fatal("listing preview")
				}
				return response(201, exampleReceipt)
			})}
		if !w.offerShare(t.TempDir(), exampleRecord()) ||
			(posts == 1) != (answers == "y\ny\ny\n") {
			t.Fatal("consent mismatch")
		}
	}
}

func TestWizardRejectsInvalidShares(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
	}{
		{307, exampleReceipt}, {200, exampleReceipt}, {201, "{}"},
		{201, exampleReceipt + strings.Repeat(" ", 8192)},
		{201, strings.ReplaceAll(exampleReceipt, "ina.sh", "example.invalid")},
		{201, strings.ReplaceAll(exampleReceipt, "demo", "../demo")},
		{201, strings.Replace(exampleReceipt, "demo", "other", 1)},
		{201, strings.Replace(exampleReceipt, "synthetic-only", `bad\nvalue`, 1)},
		{201, strings.Replace(exampleReceipt, "{", `{"url":"duplicate",`, 1)},
	} {
		calls := 0
		transport := shareTransport(func(req *http.Request) *http.Response {
			calls++
			return response(tc.status, tc.body)
		})
		if _, ok := postShare(transport, nil); ok || calls != 1 {
			t.Fatal("accepted invalid receipt or followed redirect")
		}
	}
}

func builtinGuide(*bufio.Reader, io.Writer) (guide, error) {
	return guide{harness: "builtin", model: "none"}, nil
}

func TestWizardPrivateOnly(t *testing.T) {
	base := setup(t)
	marker(t, base)
	traffic := new(capture)
	var out bytes.Buffer
	w := wizard{
		in: bufio.NewReader(strings.NewReader("1\n\n")), out: &out,
		transport: traffic,
		choose:    builtinGuide,
		assess:    func(string) (review.Record, error) { return exampleRecord(), nil },
		render:    func(review.Record) ([]byte, error) { return []byte("page"), nil },
	}
	if w.run(base) != 0 || len(traffic.requests) != 0 {
		t.Fatal("offline review")
	}
	t.Setenv("HOME", base)
	w.in = bufio.NewReader(strings.NewReader("1\n"))
	if w.run(base) == 0 {
		t.Fatal("allowed report inside checkout")
	}
}

func TestWizardContinuesAfterFailure(t *testing.T) {
	base := setup(t)
	marker(t, base)
	marker(t, filepath.Join(base, "nested"))
	var out bytes.Buffer
	calls := 0
	w := wizard{
		in: bufio.NewReader(strings.NewReader("all\n")), out: &out,
		transport: new(capture),
		choose:    builtinGuide,
		assess: func(string) (review.Record, error) {
			calls++
			if calls == 1 {
				return review.Record{}, errors.New("private error")
			}
			return exampleRecord(), nil
		},
		render: func(review.Record) ([]byte, error) {
			return nil, errors.New("private error")
		},
	}
	if w.run(base) != 1 || calls != 2 ||
		strings.Contains(out.String(), "private error") ||
		strings.Contains(out.String(), "Prepare a share") {
		t.Fatal("failed project handling")
	}
}
