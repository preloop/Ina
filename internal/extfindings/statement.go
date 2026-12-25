package extfindings

import (
	"errors"
	"fmt"
	"regexp"

	"ina.sh/ina/internal/engagement"
)

// Statement types the provider's reviewer signs.
const (
	DeliveryType = "ina.findings.delivery.v1"
	DecisionType = "ina.findings.decision.v1"
)

// Delivery binds a report file to an engagement, its method and its coverage.
type Delivery struct {
	Type         string      `json:"type"`
	ID           string      `json:"id"`
	Engagement   string      `json:"engagement"`
	Provider     string      `json:"provider"`
	Reviewer     string      `json:"reviewer"`
	Format       string      `json:"format"`
	ReportSHA256 string      `json:"report_sha256"`
	Methodology  Methodology `json:"methodology"`
	TestedFrom   string      `json:"tested_from"`
	TestedTo     string      `json:"tested_to"`
	Covered      []string    `json:"covered"`
	Limitations  []string    `json:"limitations"`
	SignedAt     string      `json:"signed_at"`
}

// Methodology names a public method. Standard can appear in shared documents.
// Summary stays private.
type Methodology struct {
	Standard string `json:"standard"`
	Summary  string `json:"summary"`
}

var (
	deliveryID = regexp.MustCompile(`^D-[0-9]{1,4}$`)
	standard   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 .:-]{0,79}$`)
)

func (d *Delivery) check() error {
	v := &engagement.Validator{}
	if d.Type != DeliveryType {
		v.Fail("type", "must be "+DeliveryType)
	}
	if !deliveryID.MatchString(d.ID) {
		v.Fail("id", "must look like D-1")
	}
	v.Label("engagement", d.Engagement, true)
	v.Label("provider", d.Provider, true)
	v.Label("reviewer", d.Reviewer, true)
	if d.Format != FormatJSON && d.Format != FormatSARIF {
		v.Fail("format", "must be "+FormatJSON+" or "+FormatSARIF)
	}
	if !sha256Hex.MatchString(d.ReportSHA256) {
		v.Fail("report_sha256", "must be a lowercase SHA-256 digest")
	}
	v.Label("methodology.standard", d.Methodology.Standard, true)
	if !standard.MatchString(d.Methodology.Standard) {
		v.Fail("methodology.standard", "must be a short public name such as OWASP WSTG 4.2")
	}
	v.Prose("methodology.summary", d.Methodology.Summary, true)
	v.Date("tested_from", d.TestedFrom)
	v.Date("tested_to", d.TestedTo)
	v.Count("covered", len(d.Covered), 1)
	seen := map[string]bool{}
	for i, id := range d.Covered {
		p := fmt.Sprintf("covered[%d]", i)
		v.Label(p, id, true)
		if seen[id] {
			v.Fail(p, "is listed twice")
		}
		seen[id] = true
	}
	v.Count("limitations", len(d.Limitations), 1)
	for i, s := range d.Limitations {
		v.Label(fmt.Sprintf("limitations[%d]", i), s, true)
	}
	signed, ok := engagement.ParseStamp(d.SignedAt)
	if !ok {
		v.Fail("signed_at", "is required as a UTC timestamp")
	} else if d.TestedTo > signed.Format("2006-01-02") {
		v.Fail("tested_to", "is after signed_at")
	}
	return v.Err
}

// Decision outcomes.
const (
	Closed    = "closed"
	StillOpen = "still_open"
	Upheld    = "dispute_upheld"
	Withdrawn = "withdrawn"
)

// Decision is the reviewer's ruling on one finding. Title and severity are
// repeated so the signer can read what the digest refers to.
type Decision struct {
	Type          string     `json:"type"`
	Engagement    string     `json:"engagement"`
	Provider      string     `json:"provider"`
	Reviewer      string     `json:"reviewer"`
	Finding       string     `json:"finding"`
	Title         string     `json:"title"`
	Severity      string     `json:"severity"`
	FindingSHA256 string     `json:"finding_sha256"`
	Outcome       string     `json:"outcome"`
	RetestedOn    string     `json:"retested_on,omitempty"`
	Reason        string     `json:"reason"`
	Evidence      []Evidence `json:"evidence"`
	SignedAt      string     `json:"signed_at"`
}

func (d *Decision) check() error {
	v := &engagement.Validator{}
	if d.Type != DecisionType {
		v.Fail("type", "must be "+DecisionType)
	}
	v.Label("engagement", d.Engagement, true)
	v.Label("provider", d.Provider, true)
	v.Label("reviewer", d.Reviewer, true)
	v.Label("finding", d.Finding, true)
	v.Label("title", d.Title, true)
	v.Label("severity", d.Severity, true)
	if !sha256Hex.MatchString(d.FindingSHA256) {
		v.Fail("finding_sha256", "must be a lowercase SHA-256 digest")
	}
	v.Label("reason", d.Reason, true)
	signed, ok := engagement.ParseStamp(d.SignedAt)
	if !ok {
		v.Fail("signed_at", "is required as a UTC timestamp")
	}
	switch d.Outcome {
	case Closed, StillOpen:
		v.Date("retested_on", d.RetestedOn)
		if ok && d.RetestedOn > signed.Format("2006-01-02") {
			v.Fail("retested_on", "is after signed_at")
		}
		checkEvidence(v, "evidence", d.Evidence, 1)
	case Upheld, Withdrawn:
		if d.RetestedOn != "" {
			v.Fail("retested_on", "applies only to closed and still_open")
		}
		checkEvidence(v, "evidence", d.Evidence, 0)
	default:
		v.Fail("outcome", "must be closed, still_open, dispute_upheld or withdrawn")
	}
	return v.Err
}

// CheckStatement decodes an unsigned provider statement so a signer can
// inspect it.
func CheckStatement(kind string, payload []byte) error {
	switch kind {
	case DeliveryType:
		var d Delivery
		if err := engagement.DecodeStatement(payload, &d); err != nil {
			return err
		}
		return d.check()
	case DecisionType:
		var d Decision
		if err := engagement.DecodeStatement(payload, &d); err != nil {
			return err
		}
		return d.check()
	}
	return errors.New("not a provider statement")
}
