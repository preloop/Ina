package advisor

import (
	"strings"
	"testing"
)

func TestCompatibilityLayers(t *testing.T) {
	ollama := []connection{{server: ollamaServer{base: localOllama}, product: productOllama, models: []string{defaultModel}}}
	empty := []connection{{server: ollamaServer{base: localOllama}, product: productOllama}}
	for _, tc := range []struct {
		name    string
		h       hardwareInfo
		servers []connection
		want    []string
	}{
		{"128 GiB unified under pressure", hardwareInfo{unified: 128 << 30, memory: 128 << 30, available: 20 << 30, known: true}, ollama,
			[]string{"reachable: 1", defaultModel + " installed on Ollama", "fits on the GPU. With the memory free now: will not fit, about", "not confirmed", "built-in advisor"}},
		{"24 GiB discrete GPU", hardwareInfo{gpu: "GPU", vram: 24 << 30, available: 23 << 30, known: true, memory: 94 << 30, memoryFree: 60 << 30}, empty,
			[]string{"reachable: 1", "not installed (no automatic download)", "partial offload, about 64% on the GPU", "not confirmed", "built-in advisor"}},
		{"unavailable memory", hardwareInfo{unified: 64 << 30}, empty,
			[]string{"reachable: 1", "not installed", "With the memory free now: unknown: free memory could not be read", "not confirmed", "built-in advisor"}},
		{"offline", hardwareInfo{unified: 64 << 30, available: 52 << 30, known: true}, nil,
			[]string{"no local model server", "presence unknown", "fits on the GPU", "not confirmed", "built-in advisor"}},
	} {
		got := compatibility(tc.h, tc.servers)
		if joined := strings.ToLower(strings.Join(got, "\n")); len(got) != 5 || strings.Contains(joined, "impossible") {
			t.Fatalf("%s: %q", tc.name, joined)
		}
		for i, want := range tc.want {
			if !strings.Contains(got[i], want) {
				t.Errorf("%s line %d: %q lacks %q", tc.name, i, got[i], want)
			}
		}
	}
}
