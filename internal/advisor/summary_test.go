package advisor

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiscoverSummary(t *testing.T) {
	d, _ := mockDiscovery(t, nil)
	d.installed = func(name string) bool { return name == "codex" || name == "gemini" }
	d.scan = func(context.Context) serverScan {
		return serverScan{
			ports: []string{"11434 (Ollama)"}, processes: processScan{total: 90, servers: make([]serverProcess, 1)},
			servers: []connection{{server: ollamaServer{base: localOllama}, product: productOllama, how: "standard port", models: []string{"tiny:latest"}, running: "tiny:latest"}},
			notes:   []string{"vLLM (process 7) runs without a listening address."},
		}
	}
	got, online := discoverSummary(d)
	want := `Agent CLIs: codex, gemini
Codex cache (unverified): cached-example
Hardware: darwin/arm64, GPU Apple silicon, unified RAM ~52.0 GiB available / 64.0 GiB total
Checked: 127.0.0.1 ports 11434 (Ollama)
Checked: 90 running processes, 1 of a known model server, and the addresses they listen on
Found: Ollama at http://127.0.0.1:11434 (standard port), eligible models (1): tiny:latest. Loaded: tiny:latest
Note: vLLM (process 7) runs without a listening address.
Runtime: local model servers reachable: 1
Model: qwen4:35b-a3b not installed (no automatic download)
Resources: estimate for qwen4:35b-a3b (Q4_K_M, 37.0 GB): fits on the GPU. With the memory free now: fits on the GPU
Execution: not confirmed, discovery never runs a model
Fallback: the built-in advisor works offline`
	if !online || got != want {
		t.Fatalf("inventory: %s", got)
	}
}

func TestInventoryUnavailable(t *testing.T) {
	d, _ := mockDiscovery(t, map[string]string{"/api/tags": strings.Repeat("x", 129<<10)})
	d.installed = func(string) bool { return false }
	d.hardware = func() hardwareInfo { return hardwareInfo{} }
	got, online := discoverSummary(d)
	if online || !strings.Contains(got, "unknown: system memory could not be read") || !strings.HasPrefix(got, "Agent CLIs: none detected\n") || !strings.Contains(got, "Found: no model server on this machine\nRuntime: no local model server reachable") {
		t.Fatal("unexpected fallback", got)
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
		input := bufio.NewReader(strings.NewReader("2\ny\np\nn\nn\n1\n"))
		sel, err := choose(terminal{input, &out}, d)
		if err != nil || sel.Harness != "builtin" || len(*calls) != 2 || !strings.Contains(out.String(), "p. Check capacity") || !strings.Contains(out.String(), "download declined") {
			t.Fatalf("%v %v %s", err, *calls, out.String())
		}
	}
}
