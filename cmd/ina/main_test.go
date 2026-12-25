package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"ina.sh/ina/internal/report"
)

func setup(test *testing.T) string {
	test.Helper()
	test.Setenv("HOME", test.TempDir())
	test.Setenv("XDG_CACHE_HOME", test.TempDir())
	test.Setenv("PATH", test.TempDir())
	return test.TempDir()
}

type capture struct{ requests []*http.Request }

func (traffic *capture) RoundTrip(req *http.Request) (*http.Response, error) {
	traffic.requests = append(traffic.requests, req)
	return &http.Response{StatusCode: 304, Body: http.NoBody}, nil
}

func TestConsent(test *testing.T) {
	dest := setup(test)
	traffic := new(capture)
	var output bytes.Buffer
	for _, action := range []string{"status", "on", "off"} {
		output.Reset()
		if execute([]string{"telemetry", action}, nil, &output, traffic) != 0 || strings.Contains(output.String(), "true") != (action == "on") {
			test.Fatal(action)
		}
		args := []string{"scan", "../../testdata/incomplete", "--yes", "--agent", "codex", "--data", "local", "--budget", "0", "--offline", "--out", dest}
		if execute(args, nil, &output, traffic) != 0 || !strings.Contains(output.String(), "Outbound: none") || len(traffic.requests) != 0 {
			test.Fatal("offline")
		}
		if execute(append(args, "--refresh", "https://example.invalid/manifest"), nil, &output, traffic) != 2 || len(traffic.requests) != 0 {
			test.Fatal("contradictory policy")
		}
		args = append(args[:9], "--out", dest)
		if execute(args, nil, &output, traffic) != 0 || len(traffic.requests) != 0 {
			test.Fatal("default traffic")
		}
	}
	if execute([]string{"scan", "../../testdata/incomplete", "--yes", "--agent", "none", "--data", "local", "--budget", "0", "--refresh", "https://example.invalid/manifest"}, nil, &output, traffic) != 0 || len(traffic.requests) != 1 {
		test.Fatal("explicit update")
	}
	request := traffic.requests[0]
	if request.Body != nil || request.Method != "GET" || len(request.Header) != 1 || request.Header.Get("If-None-Match") == "" {
		test.Fatal("unexpected data")
	}
	if run([]string{"scan", ".", "--yes"}, nil, &output) != 2 || run([]string{"scan", "."}, strings.NewReader("yes\n"), &output) != 2 {
		test.Fatal("consent bypass")
	}
}

func TestMultiRoot(test *testing.T) {
	dest := setup(test)
	var output bytes.Buffer
	root := test.TempDir()
	os.WriteFile(filepath.Join(root, ".env"), []byte("private-marker"), 0600)
	os.Symlink(".env", filepath.Join(root, "SECURITY.md"))
	args := []string{"scan", root, root, "../../testdata/incomplete", "../../testdata/contradictory", "--offline", "--yes", "--agent", "none", "--data", "local", "--budget", "0", "--out", dest}
	if run(append(args, "--plan"), nil, &output) != 0 {
		test.Fatal("plan")
	}
	if entries, _ := os.ReadDir(dest); len(entries) != 0 {
		test.Fatal("side effect")
	}
	if run(args, nil, &output) != 3 {
		test.Fatal("unsafe evidence")
	}
	files, _ := filepath.Glob(filepath.Join(dest, "ina-*", "project-*", "manifest.json"))
	if len(files) != 3 {
		test.Fatal(len(files))
	}
	for index, path := range files {
		var manifest report.Manifest
		data, err := os.ReadFile(path)
		if err != nil || json.Unmarshal(data, &manifest) != nil || manifest.Complete != (index != 0) || strings.Contains(string(data), "private-marker") || strings.Contains(string(data), root) || manifest.Pack.Freshness != "unknown" {
			test.Fatal(index)
		}
		if index == 2 && manifest.Summary.Failed != 1 {
			test.Fatal("lost failure")
		}
	}
}

func TestExchange(test *testing.T) {
	setup(test)
	var previous report.Manifest
	for index, mode := range []string{"--export-review", "--import-review"} {
		dest := test.TempDir()
		args := []string{"scan", "../../testdata/incomplete", "--yes", "--agent", "none", "--data", "local", "--budget", "0", "--out", dest, mode}
		var output bytes.Buffer
		if run(args, strings.NewReader(`[{"Control":"ci","Evidence":"ci-1","Action":"confirm-scope"}]`), &output) != 0 {
			test.Fatal("exchange")
		}
		files, _ := filepath.Glob(filepath.Join(dest, "ina-*", "project-1", "manifest.json"))
		if len(files) != 1 {
			test.Fatal("missing report")
		}
		data, _ := os.ReadFile(files[0])
		var manifest report.Manifest
		if json.Unmarshal(data, &manifest) != nil {
			test.Fatal("json")
		}
		if index == 0 {
			previous = manifest
			request, err := os.ReadFile(filepath.Join(filepath.Dir(files[0]), "review-request.json"))
			if err != nil || strings.Contains(string(request), manifest.Results[1].Evidence[0].Digest) {
				test.Fatal("redaction")
			}
			prompt, err := os.ReadFile(filepath.Join(filepath.Dir(files[0]), "review-prompt.txt"))
			if err != nil || string(prompt) != reviewPrompt+string(request) ||
				strings.Contains(string(prompt), "SECURITY.md") ||
				strings.Contains(string(prompt), manifest.Results[1].Evidence[0].Digest) {
				test.Fatal("prompt must contain only fixed instructions and the redacted summary")
			}
		} else if !reflect.DeepEqual(previous.Results, manifest.Results) || !reflect.DeepEqual(previous.Summary, manifest.Summary) || len(manifest.Suggestions) != 1 {
			test.Fatal("agent influenced scores")
		}
	}
}
