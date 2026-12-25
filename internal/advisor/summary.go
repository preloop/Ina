package advisor

import (
	"context"
	"slices"
	"strings"
)

const localOllama = "http://127.0.0.1:11434"

// DiscoverSummary inventories local metadata without launching agents or running models.
func DiscoverSummary() (string, bool) {
	return discoverSummary(localDiscovery())
}

func discoverSummary(d discovery) (string, bool) {
	var agents []string
	for _, name := range []string{"claude", "codex", "gemini", "opencode", "aider", "copilot", "cursor-agent"} {
		if (name == "claude" && d.claude != nil) || d.installed(name) {
			agents = append(agents, name)
		}
	}
	if len(agents) == 0 {
		agents = append(agents, "none detected")
	}
	lines := []string{"Agent CLIs: " + strings.Join(agents, ", ")}
	if slices.Contains(agents, "codex") {
		if models := d.codexModels(); len(models) > 0 {
			lines = append(lines, "Codex cache (unverified): "+strings.Join(models, ", "))
		}
	}
	h := d.hardware()
	lines = append(lines, "Hardware: "+h.String())
	scan := d.scan(context.Background())
	lines = append(lines, strings.TrimSuffix(scan.report(), "\n"))
	lines = append(lines, compatibility(h, scan.servers)...)
	return strings.Join(lines, "\n"), len(scan.servers) > 0
}
