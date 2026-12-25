// Package readiness turns a local, self-reported JSON worksheet into a private
// SOC 2 readiness report. It reads no clock, network or repository and gives no
// assurance: the report restates the input and lists the gaps it can see.
package readiness

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"ina.sh/ina/internal/privacy"
)

// Version is the only input contract this package accepts.
const Version = 1

// MaxInputBytes bounds the input file.
const MaxInputBytes = 1 << 20

const (
	maxText  = 400
	maxItems = 200
	dateForm = "2006-01-02"
)

// Objective types.
const (
	PointInTime  = "point_in_time"
	ReviewPeriod = "review_period"
)

// Starter is a valid input with placeholders to replace.
//
//go:embed starter.json
var Starter []byte

// Demo is a synthetic input that exercises every kind of gap.
//
//go:embed demo.json
var Demo []byte

// Input is the version 1 worksheet.
type Input struct {
	Version            int         `json:"version"`
	Organization       string      `json:"organization"`
	Service            Service     `json:"service"`
	Objective          Objective   `json:"objective"`
	OptionalCategories []string    `json:"optional_categories"`
	Systems            []System    `json:"systems"`
	Vendors            []Vendor    `json:"vendors"`
	Controls           []Control   `json:"controls"`
	Tasks              []Task      `json:"tasks"`
	Scope              Scope       `json:"scope"`
	Applicability      []Decision  `json:"applicability"`
	Reviews            []Review    `json:"reviews"`
	Changes            []Change    `json:"changes"`
	Exceptions         []Exception `json:"exceptions"`
}

// Service names what the assessment covers.
type Service struct {
	Name     string `json:"name"`
	Boundary string `json:"boundary"`
}

// Objective selects a point-in-time or review-period assessment. AsOf is the
// date the worksheet describes; the report never reads the clock.
type Objective struct {
	Type        string `json:"type"`
	AsOf        string `json:"as_of"`
	PeriodStart string `json:"period_start"`
	PeriodEnd   string `json:"period_end"`
}

// System is a component inside the service boundary.
type System struct {
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Owner       string `json:"owner"`
}

// Vendor is a third party the service depends on.
type Vendor struct {
	Method   string `json:"method"`
	Boundary string `json:"boundary"`
	Name     string `json:"name"`
	Service  string `json:"service"`
	Owner    string `json:"owner"`
	Reviewed string `json:"reviewed"`
}

// Control is one activity, its documented design and its dated evidence.
type Control struct {
	ID          string     `json:"id"`
	Area        string     `json:"area"`
	Category    string     `json:"category"`
	Description string     `json:"description"`
	Owner       string     `json:"owner"`
	Design      Design     `json:"design"`
	Evidence    []Evidence `json:"evidence"`
}

// Design records where a control is written down and when it was approved.
type Design struct {
	HumanConfirmed bool   `json:"human_confirmed"`
	Document       string `json:"document"`
	Approved       string `json:"approved"`
}

// Evidence is one dated record that a control operated.
type Evidence struct {
	Kind           string `json:"kind"`
	HumanConfirmed bool   `json:"human_confirmed"`
	Date           string `json:"date"`
	Description    string `json:"description"`
	Reference      string `json:"reference"`
}

// Task is planned remediation work.
type Task struct {
	Title string `json:"title"`
	Owner string `json:"owner"`
	Due   string `json:"due"`
	Done  bool   `json:"done"`
}

type label struct{ key, title string }

var areas = []label{
	{"access_reviews", "Access reviews"},
	{"changes", "Changes"},
	{"incidents", "Incidents"},
	{"backups", "Backups"},
	{"vendor_reviews", "Vendor reviews"},
	{"other", "Other"},
}

var categories = []label{
	{"security", "Security"},
	{"availability", "Availability"},
	{"confidentiality", "Confidentiality"},
	{"processing_integrity", "Processing integrity"},
	{"privacy", "Privacy"},
}

func title(set []label, key string) string {
	for _, l := range set {
		if l.key == key {
			return l.title
		}
	}
	return ""
}

// Parse decodes and validates a worksheet. Errors name the field at fault and
// never repeat input values.
func Parse(data []byte) (*Input, error) {
	if len(data) > MaxInputBytes {
		return nil, errors.New("input is larger than 1 MiB")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var in Input
	if err := dec.Decode(&in); err != nil {
		return nil, errors.New("input is not JSON in the version 1 layout (see docs/readiness.md)")
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("input has content after the JSON object")
	}
	if err := in.validate(); err != nil {
		return nil, err
	}
	return &in, nil
}

type validator struct{ err error }

func (v *validator) fail(field, problem string) {
	if v.err == nil {
		v.err = fmt.Errorf("%s: %s", field, problem)
	}
}

func (v *validator) text(field, s string, required bool) {
	switch {
	case s == "" && required:
		v.fail(field, "is required")
	case strings.TrimSpace(s) != s:
		v.fail(field, "starts or ends with a space")
	case len(s) > maxText:
		v.fail(field, "is longer than 400 bytes")
	case !utf8.ValidString(s) || hasControl(s):
		v.fail(field, "contains control characters or invalid text")
	case privacy.Sensitive(s):
		v.fail(field, "looks like a credential, link or address; use a role or a short label")
	}
}

func hasControl(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return true
		}
	}
	return false
}

func (v *validator) date(field, s string, required bool) {
	if s == "" {
		if required {
			v.fail(field, "is required (YYYY-MM-DD)")
		}
		return
	}
	if t, err := time.Parse(dateForm, s); err != nil || t.Format(dateForm) != s {
		v.fail(field, "is not a calendar date in YYYY-MM-DD form")
	}
}

func (v *validator) count(field string, n int) {
	if n > maxItems {
		v.fail(field, "has more than 200 entries")
	}
}

func (in *Input) validate() error {
	v := &validator{}
	if in.Version != Version {
		v.fail("version", "must be 1")
	}
	v.text("organization", in.Organization, false)
	v.text("service.name", in.Service.Name, true)
	v.text("service.boundary", in.Service.Boundary, false)
	in.Objective.validate(v)

	selected := map[string]bool{"security": true}
	v.count("optional_categories", len(in.OptionalCategories))
	for i, c := range in.OptionalCategories {
		field := fmt.Sprintf("optional_categories[%d]", i)
		switch {
		case c == "security":
			v.fail(field, "security is always in scope; list only optional categories")
		case title(categories, c) == "":
			v.fail(field, "must be availability, confidentiality, processing_integrity or privacy")
		case selected[c]:
			v.fail(field, "is listed twice")
		}
		selected[c] = true
	}

	v.count("systems", len(in.Systems))
	for i, s := range in.Systems {
		p := fmt.Sprintf("systems[%d].", i)
		v.text(p+"name", s.Name, true)
		v.text(p+"description", s.Description, false)
		v.text(p+"owner", s.Owner, false)
	}
	v.count("vendors", len(in.Vendors))
	for i, s := range in.Vendors {
		p := fmt.Sprintf("vendors[%d].", i)
		v.text(p+"name", s.Name, true)
		v.text(p+"service", s.Service, false)
		v.text(p+"owner", s.Owner, false)
		v.date(p+"reviewed", s.Reviewed, false)
	}
	v.count("controls", len(in.Controls))
	ids := map[string]bool{}
	for i := range in.Controls {
		c := &in.Controls[i]
		p := fmt.Sprintf("controls[%d].", i)
		v.text(p+"id", c.ID, true)
		if ids[c.ID] {
			v.fail(p+"id", "is used by an earlier control")
		}
		ids[c.ID] = true
		if title(areas, c.Area) == "" {
			v.fail(p+"area", "must be access_reviews, changes, incidents, backups, vendor_reviews or other")
		}
		if c.Category == "" {
			c.Category = "security"
		}
		if !selected[c.Category] {
			v.fail(p+"category", "must be security or a category listed in optional_categories")
		}
		v.text(p+"description", c.Description, true)
		v.text(p+"owner", c.Owner, false)
		v.text(p+"design.document", c.Design.Document, false)
		v.date(p+"design.approved", c.Design.Approved, false)
		if c.Design.Document == "" && c.Design.Approved != "" {
			v.fail(p+"design.approved", "needs design.document")
		}
		v.count(p+"evidence", len(c.Evidence))
		for j, e := range c.Evidence {
			q := fmt.Sprintf("%sevidence[%d].", p, j)
			switch e.Kind {
			case "", "record", "policy", "interview":
			default:
				v.fail(q+"kind", "must be record, policy or interview")
			}
			v.date(q+"date", e.Date, true)
			v.text(q+"description", e.Description, true)
			v.text(q+"reference", e.Reference, false)
		}
	}
	v.count("tasks", len(in.Tasks))
	for i, t := range in.Tasks {
		p := fmt.Sprintf("tasks[%d].", i)
		v.text(p+"title", t.Title, true)
		v.text(p+"owner", t.Owner, false)
		v.date(p+"due", t.Due, false)
	}
	in.validateScope(v, ids)
	in.validateReviews(v)
	in.validateHistory(v, ids)
	return v.err
}

func (o Objective) validate(v *validator) {
	v.date("objective.as_of", o.AsOf, true)
	switch o.Type {
	case PointInTime:
		if o.PeriodStart != "" || o.PeriodEnd != "" {
			v.fail("objective", "a point_in_time objective has no period_start or period_end")
		}
	case ReviewPeriod:
		v.date("objective.period_start", o.PeriodStart, true)
		v.date("objective.period_end", o.PeriodEnd, true)
		// Validated dates share one fixed-width form, so they order as text.
		if v.err == nil && o.PeriodStart >= o.PeriodEnd {
			v.fail("objective.period_end", "must be after period_start")
		}
	default:
		v.fail("objective.type", "must be point_in_time or review_period")
	}
}
