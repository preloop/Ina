package assurance

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

type run struct {
	Repo, SHA, CheckedAt  string
	Steps                 []step
	Findings, Limitations []*string
	Assessment            *assessment
}

type step struct {
	Name, Command, Status, Output string
}

var (
	commitPattern = regexp.MustCompile(`^[a-fA-F0-9]{40}$`)
	timePattern   = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]+)?(Z|[+-]([01][0-9]|2[0-3]):[0-5][0-9])$`)
	surrogate     = regexp.MustCompile(`\\\\|\\u[dD][89a-fA-F][0-9a-fA-F]{2}`)
)

func parseRun(payload []byte) (run, error) {
	var report run
	var public bool
	var steps []json.RawMessage
	var review json.RawMessage
	if !utf8.Valid(payload) || !json.Valid(payload) || !validSurrogates(payload) || !decodeObject(payload, map[string]any{
		"public": &public, "repo": &report.Repo, "sha": &report.SHA,
		"checked_at": &report.CheckedAt, "steps": &steps,
		"findings": &report.Findings, "limitations": &report.Limitations,
		"assessment": &review,
	}, "assessment") {
		return run{}, errors.New("input must match the assurance run schema")
	}
	if !public {
		return run{}, errors.New("input must declare public: true")
	}
	if report.Repo != "preloop/preloop" ||
		(!commitPattern.MatchString(report.SHA) && (review == nil || !assessmentCommit.MatchString(report.SHA))) {
		return run{}, errors.New("input must identify preloop/preloop and a full hexadecimal commit SHA")
	}
	if _, err := time.Parse(time.RFC3339, report.CheckedAt); err != nil || !timePattern.MatchString(report.CheckedAt) {
		return run{}, errors.New("checked_at must be an RFC3339 timestamp")
	}
	for _, entries := range [][]*string{report.Findings, report.Limitations} {
		for _, entry := range entries {
			if entry == nil {
				return run{}, errors.New("findings and limitations must contain strings")
			}
			if privateText.MatchString(*entry) {
				return run{}, errors.New("findings and limitations must contain only public text")
			}
		}
	}
	for index, raw := range steps {
		var item step
		if !decodeObject(raw, map[string]any{
			"name": &item.Name, "command": &item.Command, "status": &item.Status, "output": &item.Output,
		}) {
			return run{}, fmt.Errorf("step %d must match the assurance step schema", index+1)
		}
		switch item.Status {
		case "passed", "failed", "unknown":
		default:
			return run{}, fmt.Errorf("step %d status must be passed, failed, or unknown", index+1)
		}
		if privateText.MatchString(item.Name) || privateText.MatchString(item.Command) || !publicTranscript(item) {
			return run{}, fmt.Errorf("step %d must contain only public text", index+1)
		}
		report.Steps = append(report.Steps, item)
	}
	if review != nil {
		var err error
		report.Assessment, err = parseAssessment(review, report.Repo, report.SHA)
		if err != nil {
			return run{}, err
		}
	}
	return report, nil
}

// JSON decoding would silently replace an unpaired UTF-16 surrogate with U+FFFD.
func validSurrogates(payload []byte) bool {
	for {
		match := surrogate.FindIndex(payload)
		if match == nil {
			return true
		}
		escape := payload[match[0]:match[1]]
		payload = payload[match[1]:]
		if len(escape) == 2 { // An escaped backslash.
			continue
		}
		if !strings.ContainsRune("89abAB", rune(escape[3])) {
			return false
		}
		if len(payload) < 6 || string(payload[:2]) != `\u` ||
			!strings.ContainsRune("dD", rune(payload[2])) || !strings.ContainsRune("cdefCDEF", rune(payload[3])) {
			return false
		}
		payload = payload[6:]
	}
}

// decodeObject accepts only the given fields, each at most once and non-null.
// Fields outside optional must be present.
// The caller supplies one syntactically valid JSON value.
func decodeObject(payload []byte, fields map[string]any, optional ...string) bool {
	decoder := json.NewDecoder(bytes.NewReader(payload))
	open, err := decoder.Token()
	if err != nil || open != json.Delim('{') {
		return false
	}
	for decoder.More() {
		token, err := decoder.Token()
		name, ok := token.(string)
		if err != nil || !ok || fields[name] == nil {
			return false
		}
		var value json.RawMessage
		if decoder.Decode(&value) != nil || bytes.Equal(value, []byte("null")) || json.Unmarshal(value, fields[name]) != nil {
			return false
		}
		delete(fields, name)
	}
	for _, name := range optional {
		delete(fields, name)
	}
	return len(fields) == 0
}
