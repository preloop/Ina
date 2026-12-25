package advisor

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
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
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	models, err := (ollamaServer{base: localOllama, client: d.client}).models(ctx)
	status := strings.Join(models, ", ")
	switch {
	case err != nil:
		status = "model list unavailable"
	case len(models) == 0:
		status = "no eligible installed models"
	}
	lines = append(lines, fmt.Sprintf("Ollama %s: %s", localOllama, status))
	lines = append(lines, compatibility(h, err == nil, models)...)
	return strings.Join(lines, "\n"), err == nil
}
