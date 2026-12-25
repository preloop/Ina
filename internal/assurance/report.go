package assurance

import (
	"slices"
	"strings"
)

type reportView struct {
	run
	Counts           map[string]int
	AssessmentCounts map[string]int
	Outcomes         []outcome
	Coverage         []suiteGroup
}

type outcome struct {
	Title, Status string
	Groups        []controlGroup
}

type controlGroup struct {
	Title    string
	Findings []findingView
}

type findingView struct {
	finding
	Title, Impact string
}

type suiteGroup struct {
	Title string
	Steps []suiteView
}

type suiteView struct {
	step
	Question, Exercises, Limit string
}

type controlTopic struct {
	Title, Impact string
	Category      int
}

var controlCategories = []string{
	"Workflow permissions and release integrity",
	"Dependency maintenance",
	"Security verification",
	"Ownership and recovery",
	"Other controls",
}

func buildReport(report run) reportView {
	view := reportView{
		run:              report,
		Counts:           make(map[string]int),
		AssessmentCounts: make(map[string]int),
	}
	if report.Assessment != nil {
		for _, item := range report.Assessment.Findings {
			view.AssessmentCounts[item.Status]++
		}
		for _, result := range []outcome{
			{Title: "Control gaps", Status: "gap"},
			{Title: "Evidence still needed", Status: "unknown"},
			{Title: "Observed controls", Status: "pass"},
		} {
			var groups = make([]controlGroup, len(controlCategories))
			for _, item := range report.Assessment.Findings {
				if item.Status != result.Status {
					continue
				}
				topic := describeControl(item.ID)
				group := &groups[topic.Category]
				group.Title = controlCategories[topic.Category]
				group.Findings = append(group.Findings, findingView{item, topic.Title, topic.Impact})
			}
			for _, group := range groups {
				if len(group.Findings) > 0 {
					result.Groups = append(result.Groups, group)
				}
			}
			if len(result.Groups) > 0 {
				view.Outcomes = append(view.Outcomes, result)
			}
		}
	}
	groups := make([]suiteGroup, len(suiteThemes))
	for _, item := range report.Steps {
		view.Counts[item.Status]++
		suite := describeSuite(item)
		group := &groups[suite.Theme]
		group.Title = suiteThemes[suite.Theme]
		group.Steps = append(group.Steps, suiteView{item, suite.Question, suite.Exercises, suite.Limit})
	}
	for _, group := range groups {
		if len(group.Steps) > 0 {
			view.Coverage = append(view.Coverage, group)
		}
	}
	return view
}

func describeControl(id string) controlTopic {
	// The check IDs remain visible so readers can trace a finding to the signed record.
	words := strings.Split(id, "-")
	has := func(word string) bool { return slices.Contains(words, word) }
	title := strings.Join(words, " ")
	title = strings.ToUpper(title[:1]) + title[1:]
	switch {
	case (has("workflow") || has("workflows") || has("actions")) &&
		(has("permission") || has("permissions") || has("privilege")):
		return controlTopic{title, "Workflow permissions govern what automation can read or change.", 0}
	case has("pinning") || has("pins") || has("pinned"):
		return controlTopic{title, "Immutable references make the automation dependencies used by a workflow traceable.", 0}
	case has("attestation") || has("provenance"):
		return controlTopic{title, "Attestation evidence helps reviewers trace a release artifact to its build.", 0}
	case has("dependency") || has("dependencies") || has("lock") || has("lockfile") || has("lockfiles"):
		return controlTopic{title, "Dependency controls help make resolved versions reproducible and keep updates visible.", 1}
	case has("ci") || has("test") || has("tests") || has("testing"):
		return controlTopic{title, "Repeatable checks help reviewers catch regressions before relying on changes.", 2}
	case has("recovery") || has("restore"):
		return controlTopic{title, "Recovery evidence helps teams evaluate whether the documented procedure is usable.", 3}
	case has("ownership") || has("response") || has("policy") || has("disclosure"):
		return controlTopic{title, "Clear ownership and response instructions help route security reports to maintainers.", 3}
	default:
		return controlTopic{title, "Use the recorded observation to decide what additional evidence is needed for this control.", 4}
	}
}
