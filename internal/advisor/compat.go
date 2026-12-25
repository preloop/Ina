package advisor

import (
	"fmt"
	"slices"
)

// compatibility explains each layer of local model readiness separately:
// runtime reachability, model presence, observed memory and execution.
func compatibility(h hardwareInfo, reachable bool, models []string) []string {
	runtime := "Runtime: local Ollama unreachable (offline or not running)"
	model := "Model: " + defaultModel + " presence unknown while Ollama is unreachable"
	if reachable {
		runtime = "Runtime: local Ollama reachable"
		model = "Model: " + defaultModel + " not installed (no automatic download)"
		if slices.Contains(models, defaultModel) {
			model = "Model: " + defaultModel + " installed"
		}
	}
	resources := "Resources: available memory unknown. Model fit untested."
	if h.known && h.total() > 0 && h.available <= h.total() {
		resources = fmt.Sprintf("Resources: %.1f GiB available now. Model fit untested.", float64(h.available)/(1<<30))
	}
	fallback := "Fallback: the built-in advisor works offline"
	return []string{runtime, model, resources, "Execution: not confirmed, discovery never runs a model", fallback}
}
