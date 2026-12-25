package extfindings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"ina.sh/ina/internal/engagement"
)

// unassigned marks a result whose target the log does not identify.
const unassigned = "unassigned"

// The subset of SARIF 2.1.0 that maps onto a finding.
type sarifLog struct {
	Version string     `json:"version"`
	Runs    []sarifRun `json:"runs"`
}

type sarifRun struct {
	Tool struct {
		Driver struct {
			Name  string      `json:"name"`
			Rules []sarifRule `json:"rules"`
		} `json:"driver"`
	} `json:"tool"`
	Invocations []struct {
		Successful *bool `json:"executionSuccessful"`
	} `json:"invocations"`
	External *struct {
		Results json.RawMessage `json:"results"`
	} `json:"externalPropertyFileReferences"`
	Results []sarifResult `json:"results"`
}

type sarifText struct {
	Text string `json:"text"`
	ID   string `json:"id"`
}

type sarifRule struct {
	ID       string               `json:"id"`
	Short    sarifText            `json:"shortDescription"`
	Help     sarifText            `json:"help"`
	Messages map[string]sarifText `json:"messageStrings"`
	Default  struct {
		Level string `json:"level"`
	} `json:"defaultConfiguration"`
	Properties struct {
		Severity json.RawMessage `json:"security-severity"`
	} `json:"properties"`
}

type sarifResult struct {
	RuleID    string `json:"ruleId"`
	RuleIndex *int   `json:"ruleIndex"`
	Rule      *struct {
		ID        string          `json:"id"`
		Index     *int            `json:"index"`
		Component json.RawMessage `json:"toolComponent"`
	} `json:"rule"`
	Kind      string    `json:"kind"`
	Level     string    `json:"level"`
	Baseline  string    `json:"baselineState"`
	Message   sarifText `json:"message"`
	Locations []struct {
		Physical struct {
			Artifact struct {
				URI string `json:"uri"`
			} `json:"artifactLocation"`
			Region struct {
				Line int `json:"startLine"`
			} `json:"region"`
		} `json:"physicalLocation"`
	} `json:"locations"`
	Suppressions []json.RawMessage `json:"suppressions"`
}

func parseSARIF(d *Delivery, data []byte) ([]Finding, []string, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	var log sarifLog
	if !utf8.Valid(data) || json.Unmarshal(data, &log) != nil || log.Version != "2.1.0" || len(log.Runs) == 0 {
		return nil, nil, errors.New("report is not a SARIF 2.1.0 log with at least one run")
	}
	findings := []Finding{}
	var omitted, undecided, suppressed, incomplete, withheld int
	for i, run := range log.Runs {
		if FirstPartyTool(run.Tool.Driver.Name) {
			return nil, nil, fmt.Errorf("runs[%d]: first-party Ina output cannot be imported as an independent finding", i)
		}
		if run.External != nil && len(run.External.Results) > 0 {
			return nil, nil, fmt.Errorf("runs[%d]: results are in external files, which are not read", i)
		}
		// SARIF uses a missing list for a run that produced no result set.
		if run.Results == nil {
			return nil, nil, fmt.Errorf("runs[%d]: results are missing, so nothing is known about this run", i)
		}
		for _, call := range run.Invocations {
			if call.Successful != nil && !*call.Successful {
				incomplete++
				break
			}
		}
		for _, r := range run.Results {
			if r.Baseline == "absent" {
				omitted++
				continue
			}
			switch r.Kind {
			case "", "fail":
			case "open", "review":
				undecided++
				continue
			default:
				omitted++
				continue
			}
			if len(r.Suppressions) > 0 {
				suppressed++
			}
			if len(findings) == maxFindings {
				return nil, nil, errors.New("report has more than 1000 findings")
			}
			rule := run.rule(r)
			f := Finding{ID: fmt.Sprintf("%s-%03d", d.ID, len(findings)+1), Target: unassigned,
				Evidence: []Evidence{{Label: "Delivered SARIF report", SHA256: d.ReportSHA256}}}
			if len(d.Covered) == 1 {
				f.Target = d.Covered[0]
			}
			f.Severity, f.Basis = severity(r, rule)
			message := r.Message.Text
			if message == "" {
				message = rule.Messages[r.Message.ID].Text
			}
			clean := func(s, fallback string, limit int) string {
				s, held := tidy(s, limit)
				if held {
					withheld++
				}
				if s == "" {
					return fallback
				}
				return s
			}
			f.Title = clean(rule.Short.Text, "", 200)
			if f.Title == "" {
				f.Title = clean(rule.ID, "Untitled result", 200)
			}
			f.Description = clean(message, "The report gave no message.", 2000)
			f.Recommendation = clean(rule.Help.Text, "", 2000)
			if len(r.Locations) > 0 {
				at := r.Locations[0].Physical
				f.Location = clean(at.Artifact.URI, "", 300)
				if f.Location != "" && at.Region.Line > 0 {
					f.Location += ":" + strconv.Itoa(at.Region.Line)
				}
			}
			findings = append(findings, f)
		}
	}
	var notes []string
	note := func(n int, text string) {
		if n > 0 {
			notes = append(notes, fmt.Sprintf("%d %s", n, text))
		}
	}
	note(incomplete, "SARIF run(s) reported an unsuccessful tool execution, so coverage is incomplete.")
	note(undecided, "SARIF result(s) marked open or review were not imported. Their outcome is unknown.")
	note(omitted, "SARIF result(s) that report no present problem were not imported.")
	note(suppressed, "SARIF result(s) were suppressed in the report and imported anyway.")
	note(withheld, "SARIF text field(s) were withheld because they resemble a credential.")
	return findings, notes, nil
}

// FirstPartyTool recognizes Ina's own output by its tool name.
func FirstPartyTool(name string) bool {
	word := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	})
	return len(word) > 0 && word[0] == "ina"
}

func (run *sarifRun) rule(r sarifResult) sarifRule {
	id, index := r.RuleID, r.RuleIndex
	if r.Rule != nil {
		if id == "" {
			id = r.Rule.ID
		}
		if index == nil {
			index = r.Rule.Index
		}
		if len(r.Rule.Component) > 0 {
			// The rule lives in an extension, so a driver index would mislead.
			return sarifRule{ID: id}
		}
	}
	rules := run.Tool.Driver.Rules
	if index != nil && *index >= 0 && *index < len(rules) {
		return rules[*index]
	}
	for _, rule := range rules {
		// A result may name a sub-rule such as "R1/a" of rule "R1".
		if id != "" && (rule.ID == id || strings.HasPrefix(id, rule.ID+"/") && rule.ID != "") {
			return rule
		}
	}
	return sarifRule{ID: id}
}

// severity prefers the numeric security-severity rule property. SARIF levels
// describe tool output, so mapping them is marked as Ina's reading.
func severity(r sarifResult, rule sarifRule) (string, string) {
	raw := strings.Trim(string(rule.Properties.Severity), `" `)
	if score, err := strconv.ParseFloat(raw, 64); err == nil && !math.IsNaN(score) && score >= 0 && score <= 10 {
		const basis = "from the security-severity score"
		switch {
		case score >= 9:
			return "critical", basis
		case score >= 7:
			return "high", basis
		case score >= 4:
			return "medium", basis
		case score > 0:
			return "low", basis
		}
		return "informational", basis
	}
	level := r.Level
	if level == "" {
		level = rule.Default.Level
	}
	const basis = "mapped from the SARIF level"
	switch level {
	case "error":
		return "high", basis
	case "warning":
		return "medium", basis
	case "note":
		return "low", basis
	case "none":
		return "informational", basis
	}
	return "unrated", "no usable rating in the report"
}

// tidy makes tool text a single inert line and withholds likely credentials.
// The delivered bytes stay in the private history.
func tidy(s string, limit int) (string, bool) {
	if engagement.CredentialLike(s) {
		return "[withheld: resembles a credential]", true
	}
	s = strings.Join(strings.Fields(s), " ")
	s = strings.Map(func(r rune) rune {
		if engagement.Unprintable(r) {
			return utf8.RuneError
		}
		return r
	}, s)
	if len(s) > limit {
		cut := limit
		for !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut] + "…"
	}
	return s, false
}
