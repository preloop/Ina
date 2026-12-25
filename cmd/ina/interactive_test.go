package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"ina.sh/ina/internal/review"
)

func TestInteractiveShareRoundTrip(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	root := filepath.Join(t.TempDir(), "orbit")
	if err := exec.Command("git", "init", "-q", "--template=", root).Run(); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	const marker = "synthetic-local-only"
	if err := os.Mkdir("ui", 0700); err != nil {
		t.Fatal(err)
	}
	for file, body := range map[string]string{
		"SECURITY.md":     "Report privately. " + marker,
		"TESTING.md":      "[Plan](docs/TEST_COVERAGE_PLAN.md)",
		"go.mod":          "module example.invalid/orbit\nrequire example.invalid/sample v1.0.0\n",
		"ui/package.json": "{}",
	} {
		if err := os.WriteFile(file, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name, answers string
		send, listed  bool
	}{
		{"default", "\n", false, false},
		{"cancel", "y\ny\n\n", false, false},
		{"unlisted", "y\n\ny\n", true, false},
		{"listed", "y\ny\ny\n", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("CODEX_HOME", home)
			var out bytes.Buffer
			// The hosted service is a synthetic stand-in that returns one receipt.
			var body []byte
			sent := false
			transport := shareTransport(func(req *http.Request) *http.Response {
				data, err := io.ReadAll(req.Body)
				if sent || err != nil || req.Method != "POST" || req.URL.String() != sharesURL ||
					req.Header.Get("Content-Type") != "application/json" || req.Header.Get("Authorization") != "" {
					t.Fatal("unexpected share request")
				}
				sent, body = true, data
				return response(201, exampleReceipt)
			})
			if start(strings.NewReader("1\n1\n"+tc.answers), &out, transport) != 0 || sent != tc.send || strings.Contains(out.String(), marker) {
				t.Fatal("unexpected interactive result")
			}
			for _, private := range []string{"ui/package.json", "TESTING.md", "docs/TEST_COVERAGE_PLAN.md", "TESTING.md → docs/TEST_COVERAGE_PLAN.md"} {
				if !strings.Contains(out.String(), private) {
					t.Error("missing local evidence", private)
				}
				for _, name := range []string{"review.json", "review.html", "screenshot.html"} {
					matches, _ := filepath.Glob(filepath.Join(home, ".ina-review-*", name))
					if len(matches) != 1 {
						t.Fatal(name)
					}
					data, err := os.ReadFile(matches[0])
					if bytes.Contains(data, []byte("showing 0 of 0")) ||
						bytes.Contains(data, []byte("Private ·")) != (name == "review.html") {
						t.Fatal("incorrect private label", name)
					}
					if err != nil || !bytes.Contains(data, []byte("Missing targets: 1")) || bytes.Contains(data, []byte(private)) != (name == "review.html") {
						t.Fatal("incorrect evidence visibility", name)
					}
				}
			}
			if !sent {
				return
			}
			if strings.Contains(out.String(), "synthetic-only") {
				t.Fatal("printed deletion credential")
			}
			files, _ := filepath.Glob(filepath.Join(home, ".ina-review-*", "delete_token"))
			if len(files) != 1 {
				t.Fatal("missing private receipt")
			}
			token, err := os.ReadFile(files[0])
			if err != nil || string(token) != "synthetic-only" {
				t.Fatal("invalid receipt")
			}
			var upload struct {
				Record review.Record `json:"record"`
				Listed *bool         `json:"listed"`
			}
			decoder := json.NewDecoder(bytes.NewReader(body))
			decoder.DisallowUnknownFields()
			if decoder.Decode(&upload) != nil || upload.Listed == nil || *upload.Listed != tc.listed {
				t.Fatal("listing mismatch")
			}
			if upload.Record.Repo != "orbit" || !strings.Contains(string(body), "Missing targets: 1") || !strings.Contains(out.String(), string(body)) {
				t.Fatal("upload differs from the preview")
			}
			for _, private := range []string{marker, "package.json", "TEST_COVERAGE_PLAN", "synthetic-only"} {
				if strings.Contains(string(body), private) {
					t.Fatal("private evidence uploaded", private)
				}
			}
			if !strings.Contains(out.String(), "Revoke with DELETE "+sharesURL+"/demo") {
				t.Fatal("missing revocation instructions")
			}
		})
	}
}
