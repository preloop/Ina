package main

import (
	"path/filepath"

	"ina.sh/ina/internal/agent"
	"ina.sh/ina/internal/pack"
)

const reviewPrompt = `Review only the structured Ina evidence summary below in an offline session.
Use only these fields. A pass records evidence presence or a declaration.
An unknown means the inventory could not determine the result.
Choose up to five distinct follow-ups, prioritizing failed or unknown controls with evidence.
Return only a JSON array with objects containing exactly Control, Evidence and Action.
Copy Control and nonempty Evidence from the same item. Choose Action from Actions.
Skip items without an evidence ID. Return [] if there is no useful cited follow-up.

Evidence summary (JSON):
`

func writeReview(folder string, request agent.Request) error {
	data := request.JSON()
	if err := pack.Atomic(filepath.Join(folder, "review-request.json"), data); err != nil {
		return err
	}
	return pack.Atomic(filepath.Join(folder, "review-prompt.txt"), append([]byte(reviewPrompt), data...))
}
