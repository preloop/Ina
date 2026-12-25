package advisor

import (
	"strings"
	"testing"
)

func TestCompatibilityLayers(t *testing.T) {
	for _, tc := range []struct {
		name      string
		h         hardwareInfo
		reachable bool
		models    []string
		want      []string
	}{
		{"128 GiB unified under pressure", hardwareInfo{unified: 128 << 30, available: 20 << 30, known: true}, true, []string{defaultModel},
			[]string{"reachable", defaultModel + " installed", "20.0 GiB available now", "not confirmed", "built-in advisor"}},
		{"24 GiB discrete GPU", hardwareInfo{vram: 24 << 30, available: 23 << 30, known: true}, true, nil,
			[]string{"reachable", "not installed (no automatic download)", "23.0 GiB available now", "not confirmed", "built-in advisor"}},
		{"unavailable memory", hardwareInfo{unified: 64 << 30}, true, nil,
			[]string{"reachable", "not installed", "available memory unknown", "not confirmed", "built-in advisor"}},
		{"offline Ollama", hardwareInfo{unified: 64 << 30, available: 52 << 30, known: true}, false, nil,
			[]string{"unreachable", "presence unknown", "52.0 GiB available now", "not confirmed", "built-in advisor"}},
	} {
		got := compatibility(tc.h, tc.reachable, tc.models)
		joined := strings.Join(got, "\n")
		if len(got) != 5 || strings.Contains(strings.ToLower(joined), "insufficient") || strings.Contains(strings.ToLower(joined), "impossible") {
			t.Fatalf("%s: %q", tc.name, joined)
		}
		for i, want := range tc.want {
			if !strings.Contains(got[i], want) {
				t.Errorf("%s line %d: %q lacks %q", tc.name, i, got[i], want)
			}
		}
	}
}
