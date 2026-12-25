package assurance

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// assessment mirrors the public review.Record wire format.
type assessment struct {
	Repo     string    `json:"repo"`
	SHA      string    `json:"sha"`
	Dirty    string    `json:"dirty"`
	Time     string    `json:"time"`
	Harness  string    `json:"harness"`
	Model    string    `json:"model"`
	Findings []finding `json:"findings"`
}

type finding struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Evidence string `json:"evidence"`
	Action   string `json:"action"`
}

var (
	assessmentCommit = regexp.MustCompile(`^[a-f0-9]{40}([a-f0-9]{24})?$`)
	modelIdentifier  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}(:[a-zA-Z0-9][a-zA-Z0-9._-]{0,31})?$`)
	findingID        = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

	// These patterns catch recognizable private material before writing any artifact.
	// Semantic redaction, including customer names in prose, requires review of the exact input.
	restrictedMaterial = `(?i)-----BEGIN [A-Z ]*PRIVATE KEY-----|(^|[\s"'(=])(/(Users|home|root|private|var/folders|mnt)/|[a-z]:\\users\\)`
	privateText        = regexp.MustCompile(restrictedMaterial +
		`|\b(gh[pousr]_[a-z0-9]{20,}|github_pat_[a-z0-9_]{20,}|glpat-[a-z0-9_-]{20,}|sk-[a-z0-9_-]{20,}|(AKIA|ASIA)[A-Z0-9]{16}|eyJ[a-z0-9_-]+\.[a-z0-9_-]+\.[a-z0-9_-]+)\b` +
		`|\bbearer[ \t]+[a-z0-9_.+/=-]{12,}|\b(password|secret|api[_-]?key|access[_-]?token|client[_-]?secret)["']?\s*[:=]\s*["']?[^\s"']{4,}` +
		`|[a-z0-9._%+-]+@[a-z0-9-]+(\.[a-z0-9-]+)+|https?://[^/\s@]+@|https?://([a-z0-9-]+\.)*(internal|local|corp)([:/\s]|$)`)
	restrictedTranscript = regexp.MustCompile(restrictedMaterial)
	nonPublicAssessment  = regexp.MustCompile(`(?i)(^|[\s"'(=])(/[^\s]|~[/\\]|\.{2}[/\\]|[a-z]:[/\\])|/\.\./|://` +
		`|(^|[\s(])([a-z0-9-]+\.)+(internal|local|corp)([\s.):]|$)|[<>\x60{}\\]` +
		`|(\b(system|developer|user)[ _-]+prompt|\b(model|assistant)[ _-]+(output|response)|\bcustomer[ _-]+(name|id|email|address))\s*[:=]`)
)

func parseAssessment(raw []byte, repo, sha string) (*assessment, error) {
	var record assessment
	var findings []json.RawMessage
	if !decodeObject(raw, map[string]any{
		"repo": &record.Repo, "sha": &record.SHA, "dirty": &record.Dirty,
		"time": &record.Time, "harness": &record.Harness, "model": &record.Model,
		"findings": &findings,
	}) {
		return nil, errors.New("assessment must match the public review schema")
	}
	if record.Repo != repo || record.SHA != sha || !assessmentCommit.MatchString(record.SHA) {
		return nil, errors.New("assessment must match the run repository and full lowercase commit SHA")
	}
	if record.Dirty != "no" && record.Dirty != "yes" && record.Dirty != "unknown" {
		return nil, errors.New("assessment dirty must be no, yes, or unknown")
	}
	if _, err := time.Parse(time.RFC3339, record.Time); err != nil ||
		!timePattern.MatchString(record.Time) ||
		!(strings.HasSuffix(record.Time, "Z") || strings.HasSuffix(record.Time, "+00:00")) {
		return nil, errors.New("assessment time must be RFC3339 in UTC")
	}
	switch record.Harness {
	case "builtin", "ollama", "local", "codex", "claude":
	default:
		return nil, errors.New("assessment harness must be builtin, ollama, local, codex, or claude")
	}
	if !modelIdentifier.MatchString(record.Model) || len(record.Model) > 64 || privateText.MatchString(record.Model) {
		return nil, errors.New("assessment model must be a short public identifier")
	}

	ids := make(map[string]bool, len(findings))
	record.Findings = make([]finding, 0, len(findings))
	for i, raw := range findings {
		var item finding
		if !decodeObject(raw, map[string]any{
			"id": &item.ID, "status": &item.Status, "evidence": &item.Evidence, "action": &item.Action,
		}) || !findingID.MatchString(item.ID) || ids[item.ID] || privateText.MatchString(item.ID) {
			return nil, fmt.Errorf("assessment finding %d must match the public finding schema and have a unique ID", i+1)
		}
		switch item.Status {
		case "pass", "gap", "unknown":
		default:
			return nil, fmt.Errorf("assessment finding %d status must be pass, gap, or unknown", i+1)
		}
		if !publicFindingText(item.Evidence) || !publicFindingText(item.Action) {
			return nil, fmt.Errorf("assessment finding %d evidence and action must be public single-line plain language of at most 300 bytes", i+1)
		}
		ids[item.ID] = true
		record.Findings = append(record.Findings, item)
	}
	return &record, nil
}

func publicFindingText(value string) bool {
	for _, char := range value {
		if unicode.IsControl(char) || unicode.Is(unicode.Cf, char) ||
			(unicode.IsSpace(char) && char != ' ') {
			return false
		}
	}
	return len(value) <= 300 && !privateText.MatchString(value) && !nonPublicAssessment.MatchString(value)
}
