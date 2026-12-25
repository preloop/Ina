package advisor

import (
	"fmt"
	"slices"
)

// compatibility explains each layer of local model readiness separately:
// runtime reachability, model presence, estimated fit and execution.
func compatibility(h hardwareInfo, servers []connection) []string {
	runtime := "Runtime: no local model server reachable (offline or not running)"
	model := "Model: " + defaultModel + " presence unknown while no server is reachable"
	if len(servers) > 0 {
		runtime = fmt.Sprintf("Runtime: local model servers reachable: %d", len(servers))
		model = "Model: " + defaultModel + " not installed (no automatic download)"
		for _, c := range servers {
			if slices.Contains(c.models, defaultModel) {
				model = "Model: " + defaultModel + " installed on " + c.String()
				break
			}
		}
	}
	could, now := h.fits(publishedVariants[0])
	resources := fmt.Sprintf("Resources: estimate for %s (%s, %s): %s. With the memory free now: %s", defaultModel,
		publishedVariants[0].quant, gigabytes(publishedVariants[0].bytes), could.text, now.text)
	return []string{runtime, model, resources, "Execution: not confirmed, discovery never runs a model", "Fallback: the built-in advisor works offline"}
}
