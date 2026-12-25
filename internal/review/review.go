// Package review reports defensive control signals from local project files.
// Records are untrusted self-reports, even when every finding passes.
package review

// Record describes one checkout assessment.
type Record struct {
	Private  map[string]Locations `json:"-"`
	Repo     string               `json:"repo"`
	SHA      string               `json:"sha"`
	Dirty    string               `json:"dirty"`
	Time     string               `json:"time"`
	Harness  string               `json:"harness"`
	Model    string               `json:"model"`
	Findings []Finding            `json:"findings"`
}

// Finding describes one observed control and a recommended next step.
type Finding struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Evidence string `json:"evidence"`
	Action   string `json:"action"`
}

// add downgrades uncertain results when relevant inputs could not be read.
func (p *project) add(r *Record, group, id string, pass, applicable bool, evidence, action string) {
	status := "gap"
	if pass {
		status = "pass"
	}
	if !applicable {
		status = "unknown"
	}
	if p.partial || p.missing[group] {
		status = "unknown"
		evidence += " Coverage is incomplete because a scan limit or unreadable input prevented inspection."
	}
	r.Findings = append(r.Findings, Finding{id, status, evidence, action})
}
