// Package extfindings keeps an outside provider's findings in the private
// engagement workspace and tracks them through retest. Every delivery and every
// closing decision must carry the provider's signature. The package runs no
// test and never reads Ina's own check results.
package extfindings

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"ina.sh/ina/internal/engagement"
)

// Accepted report formats.
const (
	FormatJSON  = "ina-findings-v1"
	FormatSARIF = "sarif-2.1.0"
)

// MaxReportBytes bounds one delivered report.
const MaxReportBytes = 4 << 20

const maxFindings = 1000

// Severities, highest first. Unrated means the report gave no usable rating.
var Severities = []string{"critical", "high", "medium", "low", "informational", "unrated"}

// Finding is one reported issue as the provider described it. It is private.
type Finding struct {
	ID             string     `json:"id"`
	Title          string     `json:"title"`
	Severity       string     `json:"severity"`
	Target         string     `json:"target"`
	Location       string     `json:"location,omitempty"`
	Description    string     `json:"description"`
	Recommendation string     `json:"recommendation,omitempty"`
	Evidence       []Evidence `json:"evidence"`
	// Basis says where a severity came from when the provider did not state it.
	Basis string `json:"-"`
}

// Evidence refers to a file the provider holds. The file is never copied in.
type Evidence struct {
	Label  string `json:"label"`
	SHA256 string `json:"sha256"`
}

var (
	findingID = regexp.MustCompile(`^[A-Z][A-Z0-9]{0,15}(-[A-Z0-9]{1,15}){1,4}$`)
	sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

func checkEvidence(v *engagement.Validator, field string, items []Evidence, least int) {
	v.Count(field, len(items), least)
	for i, e := range items {
		p := fmt.Sprintf("%s[%d].", field, i)
		v.Label(p+"label", e.Label, true)
		if !sha256Hex.MatchString(e.SHA256) {
			v.Fail(p+"sha256", "must be a lowercase SHA-256 digest")
		}
	}
}

// parseReport reads a delivered report. Notes are fixed sentences about what
// the import could not carry over.
func parseReport(d *Delivery, data []byte) ([]Finding, []string, error) {
	if len(data) > MaxReportBytes {
		return nil, nil, errors.New("report is larger than 4 MiB")
	}
	if d.Format == FormatSARIF {
		return parseSARIF(d, data)
	}
	var in struct {
		Version    int       `json:"version"`
		Engagement string    `json:"engagement"`
		Provider   string    `json:"provider"`
		Findings   []Finding `json:"findings"`
	}
	if err := engagement.DecodeFile(data, &in); err != nil {
		return nil, nil, err
	}
	v := &engagement.Validator{}
	if in.Version != 1 {
		v.Fail("version", "must be 1")
	}
	if in.Engagement != d.Engagement {
		v.Fail("engagement", "does not match the signed delivery")
	}
	if in.Provider != d.Provider {
		v.Fail("provider", "does not match the signed delivery")
	}
	if in.Findings == nil {
		v.Fail("findings", "is required; use an empty list to report none")
	}
	if len(in.Findings) > maxFindings {
		v.Fail("findings", "has more than 1000 entries")
	}
	seen := map[string]bool{}
	for i, f := range in.Findings {
		p := fmt.Sprintf("findings[%d].", i)
		if !findingID.MatchString(f.ID) || seen[f.ID] {
			v.Fail(p+"id", "must be unique and look like F-1")
		}
		seen[f.ID] = true
		v.Label(p+"title", f.Title, true)
		if !slices.Contains(Severities, f.Severity) {
			v.Fail(p+"severity", "must be "+strings.Join(Severities, ", "))
		}
		if !slices.Contains(d.Covered, f.Target) {
			v.Fail(p+"target", "must be a target the signed delivery covers")
		}
		v.Label(p+"location", f.Location, false)
		v.Prose(p+"description", f.Description, true)
		v.Prose(p+"recommendation", f.Recommendation, false)
		checkEvidence(v, p+"evidence", f.Evidence, 1)
	}
	return in.Findings, nil, v.Err
}
