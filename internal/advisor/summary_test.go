package advisor

import (
	"bufio"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDiscoverSummary(t *testing.T) {
	t.Setenv("OLLAMA_HOST", "http://192.168.1.1")
	d, _ := mockDiscovery(t, nil)
	d.installed = func(name string) bool { return name == "codex" || name == "gemini" }
	calls := 0
	d.client.Transport = fakeTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		deadline, ok := r.Context().Deadline()
		if !ok || time.Until(deadline) > 500*time.Millisecond || r.URL.String() != "http://127.0.0.1:11434/api/tags" || r.Method != "GET" || r.Body != nil {
			t.Fatal("unexpected inventory request")
		}
		body := `{"models":[{"name":"tiny:latest"},{"name":"tiny:latest"},{"name":"unsafe\nlabel"},{"name":"alias","remote_model":"other"},{"name":"example:cloud"},{"name":"qwen4-cyber:latest"}]}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	got, online := discoverSummary(d)
	want := `Agent CLIs: codex, gemini
Codex cache (unverified): cached-example
Hardware: darwin/arm64, GPU Apple silicon, unified RAM ~52.0 GiB available / 64.0 GiB total
Ollama http://127.0.0.1:11434: tiny:latest
Runtime: local Ollama reachable
Model: qwen4:35b-a3b not installed (no automatic download)
Resources: 52.0 GiB available now. Model fit untested.
Execution: not confirmed, discovery never runs a model
Fallback: the built-in advisor works offline`
	if !online || got != want || calls != 1 {
		t.Fatalf("inventory (%d calls): %q", calls, got)
	}
}

func TestInventoryUnavailable(t *testing.T) {
	d, _ := mockDiscovery(t, map[string]string{"/api/tags": strings.Repeat("x", 129<<10)})
	d.installed = func(string) bool { return false }
	d.hardware = func() hardwareInfo { return hardwareInfo{} }
	got, online := discoverSummary(d)
	if online || !strings.Contains(got, "Resources: available memory unknown") || !strings.HasPrefix(got, "Agent CLIs: none detected\n") || !strings.Contains(got, "model list unavailable\nRuntime: local Ollama unreachable") {
		t.Fatal("unexpected fallback")
	}
}

func TestUnifiedMemory(t *testing.T) {
	const header = "Mach Virtual Memory Statistics: (page size of 16384 bytes)\n"
	const free = "Pages free: 2097152.\n"
	const inactive = "Pages inactive: 1048576.\n"
	h := hardwareInfo{unified: 64 << 30}
	h.available, h.known = macAvailable([]byte(header+free+inactive), h.unified)
	if !h.known || h.available != 48<<30 {
		t.Fatal(h)
	}
	for _, data := range []string{header + free, free + inactive, header + free + inactive + free, header + free + "Pages inactive: 3000000.", header + free + "Pages inactive: unknown"} {
		if _, ok := macAvailable([]byte(data), h.unified); ok {
			t.Fatal("accepted invalid counters")
		}
	}
}

func TestSingleGPUFit(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "card0", "device")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{"vendor": "0x1002", "mem_info_vram_total": "68719476736", "mem_info_vram_used": "17179869184"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var h hardwareInfo
	h.linuxGraphics(root, []byte("Busy, 81920, 20000\nUnknown, 98304, N/A"))
	if !h.known || h.available != 48<<30 || h.vram != 64<<30 {
		t.Fatal(h)
	}
	h = hardwareInfo{}
	h.linuxGraphics(t.TempDir(), []byte("A, 65536, 32768\nB, 65536, 40000\nC, 32768, 65536"))
	if !h.known || h.gpu != "B" || h.available != 40000<<20 {
		t.Fatal(h)
	}
}

func TestLocalDownloadIndependentOfMemory(t *testing.T) {
	for _, h := range []hardwareInfo{{}, {vram: 24 << 30, available: 20 << 30, known: true}, {unified: 128 << 30, available: 1 << 30, known: true}} {
		d, calls := mockDiscovery(t, map[string]string{"/api/tags": `{"models":[]}`})
		d.hardware = func() hardwareInfo { return h }
		var out strings.Builder
		input := bufio.NewReader(strings.NewReader("2\ny\np\nn\n1\n"))
		sel, err := choose(terminal{input, &out}, d)
		if err != nil || sel.Harness != "builtin" || len(*calls) != 1 || !strings.Contains(out.String(), "p. Download") || !strings.Contains(out.String(), "download declined") {
			t.Fatalf("%v %v %s", err, *calls, out.String())
		}
	}
}
