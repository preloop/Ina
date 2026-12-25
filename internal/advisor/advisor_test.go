package advisor

import (
	"bufio"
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
	"time"
)

const sample = `[{"id":"artifact-signing","status":"unknown"},{"id":"dependency-lock","status":"gap"},{"id":"basic-tests","status":"pass"},{"id":"release-check","status":"gap"}]`

func TestBuiltinTranscript(t *testing.T) {
	var output strings.Builder
	d := discovery{
		installed: func(string) bool { return false },
		hardware: func() hardwareInfo {
			return hardwareInfo{os: "darwin", arch: "arm64", gpu: "Apple silicon", unified: 24 << 30}
		},
	}
	selection, err := choose(terminal{bufio.NewReader(strings.NewReader("1\n")), &output}, d)
	if err != nil || selection.Harness != "builtin" || selection.Model != "none" {
		t.Fatalf("selection = %+v, %v", selection, err)
	}
	got, err := selection.Explain(t.Context(), []byte(sample))
	want := "Supplied control results: 1 passed, 2 gaps, 1 unknown.\n" +
		"Passed checks: basic-tests.\nActions in priority order:\n" +
		"1. Address the reported gap in dependency-lock, then rerun that check.\n" +
		"2. Address the reported gap in release-check, then rerun that check.\n" +
		"3. Verify artifact-signing and rerun that check with the evidence needed to determine its state."
	if err != nil || got != want {
		t.Fatalf("explanation = %q, %v", got, err)
	}
	t.Logf("\n%s1\n%s", output.String(), got)
}

func TestOllamaTranscript(t *testing.T) {
	var output strings.Builder
	d, calls := mockDiscovery(t, map[string]string{
		"/api/tags": `{"models":[{"name":"example:cloud"},{"name":"alias:latest","remote_host":"https://example.invalid"},{"name":"unsafe\nname"},{"name":"qwen4:35b-a3b"}]}`,
		"/api/show": `{"model_info":{"general.architecture":"synthetic"}}`,
		"/api/generate": `{"done":true,"model":"qwen4:35b-a3b","response":"{\"priority\":[\"release-check\",\"dependency-lock\",\"artifact-signing\"]}",` +
			`"thinking":"arbitrary output that must not be shown"}`,
	})
	input := &transcriptInput{lines: []string{"\n", "y\n", "\n", "y\n", "n\n"}, out: &output}
	selection, err := choose(terminal{bufio.NewReader(input), &output}, d)
	if err != nil || selection.Harness != "ollama" || selection.Model != defaultModel {
		t.Fatalf("selection = %+v, %v", selection, err)
	}
	if !slices.Equal(*calls, []string{"GET /api/version", "GET /api/tags", "GET /api/ps", "POST /api/show"}) {
		t.Fatalf("calls before inference consent = %v", *calls)
	}
	got, err := selection.Explain(t.Context(), []byte(sample))
	if err != nil || !strings.Contains(got, "1. Address the reported gap in release-check") {
		t.Fatalf("explanation = %q, %v", got, err)
	}
	transcript := output.String()
	if !strings.Contains(transcript, "Choose an advisor [2]") || !strings.Contains(transcript, "Choose a model [1]") ||
		!strings.Contains(transcript, "Codex cached model list") || !strings.Contains(transcript, "Claude detected") {
		t.Fatalf("missing discovery output: %s", transcript)
	}
	for _, forbidden := range []string{"arbitrary output", "example:cloud", "alias:latest", "unsafe"} {
		if strings.Contains(transcript+got, forbidden) {
			t.Fatalf("unapproved content %q reached output", forbidden)
		}
	}
	if !slices.Equal(*calls, []string{"GET /api/version", "GET /api/tags", "GET /api/ps", "POST /api/show", "POST /api/show", "POST /api/generate"}) {
		t.Fatalf("calls = %v", *calls)
	}
	if result, err := selection.Explain(t.Context(), []byte(sample)); err == nil || result != "" || len(*calls) != 6 {
		t.Fatalf("second inference without consent = %q, %v, %v", result, err, *calls)
	}
	t.Logf("\n%s\n%s", transcript, got)
}

type transcriptInput struct {
	lines []string
	out   io.Writer
}

func (i *transcriptInput) Read(p []byte) (int, error) {
	if len(i.lines) == 0 {
		return 0, io.EOF
	}
	line := i.lines[0]
	if len(p) < len(line) {
		return 0, io.ErrShortBuffer
	}
	i.lines = i.lines[1:]
	io.WriteString(i.out, line)
	return copy(p, line), nil
}

func TestConsentAndFailure(t *testing.T) {
	const (
		tiny     = `{"models":[{"name":"tiny:latest"}]}`
		tinyShow = `{"model_info":{"general.architecture":"tiny"}}`
		version  = "GET /api/version"
		tags     = "GET /api/tags"
		ps       = "GET /api/ps"
		show     = "POST /api/show"
		pull     = "POST /api/pull"
	)
	cases := []struct {
		name, input string
		responses   map[string]string
		calls       []string
		wantMenu    string
		wantError   string
	}{
		{"decline LAN discovery", "3\nhttp://192.168.10.20\nn\n1\n", nil, nil, "discovery declined", ""},
		{"reject plain HTTP to a public address", "3\nhttp://203.0.113.1\n1\n", nil, nil, "only to an address on a private network", ""},
		{"approve LAN listing only", "3\nhttp://192.168.10.20\ny\n1\nn\n", map[string]string{"/api/tags": tiny, "/api/show": tinyShow},
			[]string{version, tags, ps, show}, "192.168.10.20:11434", "inference declined"},
		{"decline local pull", "2\ny\np\nn\nn\n1\n", map[string]string{"/api/tags": `{"models":[]}`},
			[]string{version, tags}, "download declined", ""},
		{"approve local pull only", "2\ny\np\nn\ny\nn\n", map[string]string{"/api/tags": `{"models":[]}`, "/api/show": tinyShow,
			"/api/pull": "{\"status\":\"pulling\",\"total\":100,\"completed\":50}\n{\"status\":\"success\"}\n"},
			[]string{version, tags, pull, show}, "37.0 GB", "inference declined"},
		{"stop on malformed pull", "2\ny\np\nn\ny\n1\n", map[string]string{"/api/tags": `{"models":[]}`, "/api/pull": `{"error":"private text"}`},
			[]string{version, tags, pull}, "did not confirm the model download", ""},
		{"block remote alias", "2\ny\n1\n1\n", map[string]string{"/api/tags": tiny,
			"/api/show": `{"remote_model":"example","model_info":{"general.architecture":"example"}}`},
			[]string{version, tags, ps, show}, "did not confirm an installed local model", ""},
		{"reject invalid ranking", "2\ny\n1\ny\n", map[string]string{"/api/tags": tiny, "/api/show": tinyShow,
			"/api/generate": `{"done":true,"model":"tiny:latest","response":"{\"priority\":[\"invented\"]}"}`},
			[]string{version, tags, ps, show, show, "POST /api/generate"}, "for inference", "invalid control priorities"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var output strings.Builder
			d, calls := mockDiscovery(t, tc.responses)
			selection, err := choose(terminal{bufio.NewReader(strings.NewReader(tc.input)), &output}, d)
			var explanation string
			if err == nil && selection.Harness == "ollama" {
				explanation, err = selection.Explain(t.Context(), []byte(sample))
			}
			if tc.wantError == "" {
				if err != nil || selection.Harness != "builtin" {
					t.Fatalf("selection = %+v, %v", selection, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.wantError) || explanation != "" {
				t.Fatalf("explanation = %q, %v", explanation, err)
			}
			if !slices.Equal(*calls, tc.calls) || !strings.Contains(output.String(), tc.wantMenu) {
				t.Fatalf("calls = %v, output = %q", *calls, output.String())
			}
		})
	}
}

func TestEvidenceValidation(t *testing.T) {
	selection := Selection{Harness: "builtin", Model: "none"}
	for _, data := range []string{
		`null`, `{}`, `[] null`, `[null]`, `[{"id":"a","status":"pass","source":"placeholder"}]`,
		`[{"id":"a","status":"pass","id":"b"}]`, `[{"id":"a","status":"pass"},{"id":"a","status":"unknown"}]`,
		`[{"ID":"a","status":"pass"}]`, `[{"id":"a\n","status":"pass"}]`, `[{"id":"a","status":"other"}]`,
		`[{"id":null,"status":"pass"}]`, `[{"id":"a","status":true}]`, `[{"id":"a"}]`, `[` + strings.Repeat(" ", 25<<10) + `]`,
	} {
		if got, err := selection.Explain(t.Context(), []byte(data)); err == nil || got != "" {
			t.Fatalf("accepted invalid evidence (length %d)", len(data))
		}
	}
	if got, err := selection.Explain(t.Context(), []byte(`[]`)); err != nil || !strings.Contains(got, "undetermined") {
		t.Fatalf("empty evidence = %q, %v", got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := selection.Explain(ctx, []byte(sample)); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled explanation = %v", err)
	}
}

func TestEndpointAndTransportPolicy(t *testing.T) {
	for _, tc := range []struct {
		url  string
		lan  bool
		want string
	}{
		{"http://127.0.0.1:11434", false, "http://127.0.0.1:11434"},
		{"http://[::1]", false, "http://[::1]:11434"},
		{"http://[fd00::10]:8080", true, "http://[fd00::10]:8080"},
		{"http://172.31.0.12", true, "http://172.31.0.12:11434"},
		{"http://[::ffff:10.1.2.3]", true, "http://10.1.2.3:11434"},
		{"http://127.0.0.1:21434", true, "http://127.0.0.1:21434"}, // a tunnel
		{"https://10.0.0.1", true, "https://10.0.0.1:443"},
		{"https://models.example.test/v1/", true, "https://models.example.test:443"},
		{"https://203.0.113.9", true, "https://203.0.113.9:443"},
		{"http://ollama.example.test", true, "http://ollama.example.test:11434"}, // checked when dialed
		{"http://100.64.1.2", true, "http://100.64.1.2:11434"},
		{"https://169.254.169.254", true, ""}, {"https://127.0.0.1", false, ""},
		{"http://bad_host", true, ""}, {"http://0.0.0.0", true, ""}, {"ftp://10.0.0.1", true, ""},
		{"http://10.0.0.1", false, ""},
		{"http://172.32.0.1", true, ""}, {"http://169.254.169.254", true, ""},
		{"http://[fe80::1%25en0]", true, ""}, {"http://localhost", false, ""},
		{"http://sample@10.0.0.1", true, ""}, {"http://10.0.0.1/path", true, ""},
		{"http://10.0.0.1?query", true, ""}, {"http://10.0.0.1#", true, ""},
		{"http://10.0.0.1:65536", true, ""},
	} {
		got, err := parseEndpoint(tc.url, tc.lan)
		if got != tc.want || (err != nil) != (tc.want == "") {
			t.Errorf("endpoint %q = %q, %v; want %q", tc.url, got, err, tc.want)
		}
	}
	client := ollamaClient()
	if client.Transport.(*http.Transport).Proxy != nil ||
		!errors.Is(client.CheckRedirect(nil, nil), http.ErrUseLastResponse) {
		t.Fatal("transport allows a proxy or redirect")
	}
}

func TestOllamaBoundsAndRedactsResponses(t *testing.T) {
	for _, response := range []*http.Response{
		{StatusCode: http.StatusFound, Header: http.Header{"Location": {"http://203.0.113.1/"}}, Body: io.NopCloser(strings.NewReader("synthetic private data"))},
		{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(strings.Repeat("x", 129<<10)))},
		{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("synthetic private data"))},
	} {
		server := ollamaServer{base: "http://127.0.0.1:11434", client: ollamaClient()}
		server.client.Transport = fakeTransport(func(req *http.Request) (*http.Response, error) {
			if req.URL.Hostname() != "127.0.0.1" {
				t.Fatal("request followed a redirect")
			}
			return response, nil
		})
		if models, err := server.models(t.Context()); err == nil || len(models) != 0 ||
			strings.Contains(err.Error(), "synthetic private data") {
			t.Fatalf("models = %v, %v", models, err)
		}
	}
}

func TestCodexCacheAndHardwareMetadata(t *testing.T) {
	cache := t.TempDir()
	path := filepath.Join(cache, "models_cache.json")
	const data = `{"models":[{"slug":"shown-model","visibility":"list"},{"slug":"hidden-model","visibility":"hide"},{"slug":"bad\u001b[0m","visibility":"list"}]}`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := readCodexModels(cache); !slices.Equal(got, []string{"shown-model"}) {
		t.Fatalf("cached models = %v", got)
	}
	linked := t.TempDir()
	if err := os.Symlink(path, filepath.Join(linked, "models_cache.json")); err != nil {
		t.Fatal(err)
	}
	if got := readCodexModels(linked); len(got) != 0 {
		t.Fatalf("followed symlink to cache: %v", got)
	}
	gpu, size := macGraphics([]byte(`{"SPDisplaysDataType":[{"sppci_model":"bad\u001b[0m","spdisplays_vram":"64 GB"},{"sppci_model":"Synthetic GPU","spdisplays_vram":"8 GB"}]}`))
	if gpu != "Synthetic GPU" || size != 8<<30 {
		t.Fatalf("graphics = %q, %d", gpu, size)
	}
}

type fakeTransport func(*http.Request) (*http.Response, error)

func (f fakeTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func mockDiscovery(t *testing.T, responses map[string]string) (discovery, *[]string) {
	t.Helper()
	var calls []string
	client := &http.Client{Transport: fakeTransport(func(req *http.Request) (*http.Response, error) {
		calls = append(calls, req.Method+" "+req.URL.Path)
		deadline, hasDeadline := req.Context().Deadline()
		if !hasDeadline || time.Until(deadline) > pullLimit {
			t.Fatal("request lacks a bounded deadline")
		}
		if req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" {
			t.Fatal("request unexpectedly contains credentials")
		}
		if req.Body != nil {
			defer req.Body.Close()
			var fields map[string]json.RawMessage
			if err := json.NewDecoder(req.Body).Decode(&fields); err != nil {
				t.Fatal(err)
			}
			if len(fields["tools"]) != 0 {
				t.Fatal("request offers tools")
			}
			if req.URL.Path == "/api/generate" {
				var prompt string
				if json.Unmarshal(fields["prompt"], &prompt) != nil || !strings.HasSuffix(prompt, "\n"+sample) {
					t.Fatalf("unexpected inference data: %s", fields["prompt"])
				}
			}
		}
		body, ok := responses[req.URL.Path]
		if !ok && req.URL.Path == "/api/version" {
			body, ok = `{"version":"0.0.1"}`, true
		}
		if !ok && req.URL.Path == "/api/ps" {
			body, ok = `{"models":[]}`, true
		}
		if !ok {
			t.Fatalf("unexpected request: %s %s", req.Method, req.URL.Path)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	return discovery{
		installed:   func(string) bool { return true },
		codexModels: func() []string { return []string{"cached-example"} },
		hardware: func() hardwareInfo {
			return hardwareInfo{os: "darwin", arch: "arm64", gpu: "Apple silicon", unified: 64 << 30, available: 52 << 30, known: true}
		},
		client: client,
		scan: func(ctx context.Context) serverScan {
			var s serverScan
			if c, err := connectTo(ctx, client, localOllama, productOllama); err == nil {
				c.how = "standard port"
				s.servers = []connection{c}
			}
			return s
		},
		remote: func(bool) *http.Client { return client },
		disk:   func() diskInfo { return diskInfo{path: "/models", free: 200e9, known: true} },
		lookup: func(context.Context) ([]variant, error) { return nil, errors.New("offline") },
	}, &calls
}

func TestModelLabelPrivacy(t *testing.T) {
	if safeModel("ghp_synthetic") || safeModel("sk-synthetic-only") || !safeModel("qwen4:35b-a3b") {
		t.Fatal("unexpected model label screening")
	}
}

func TestPathOnlyCLIsAreDiscoveryOnly(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("HOME", dir)
	t.Setenv("CODEX_HOME", dir)
	t.Setenv("MARKER", filepath.Join(dir, "called"))
	for _, name := range []string{"claude", "codex"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n: > \"$MARKER\"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	var output strings.Builder
	d, _ := mockDiscovery(t, nil)
	d.installed = harnessInstalled
	sel, err := choose(terminal{bufio.NewReader(strings.NewReader("4\n1\n")), &output}, d)
	if err != nil || sel.Harness != "builtin" || !strings.Contains(output.String(), "Claude detected") || !strings.Contains(output.String(), "Codex detected") {
		t.Fatal("expected discovery without selection")
	}
	if _, err := os.Stat(os.Getenv("MARKER")); !os.IsNotExist(err) {
		t.Fatal("discovery launched a CLI")
	}
}
