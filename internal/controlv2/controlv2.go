// Package controlv2 evaluates versioned controls against dated observations and
// time-bounded exceptions at an injected time. It performs no I/O.
package controlv2

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Status is the evaluated state of one control.
type Status string

// Evaluated states.
const (
	Verified      Status = "verified"
	Failed        Status = "failed"
	Partial       Status = "partial"
	Unknown       Status = "unknown"
	NotApplicable Status = "not_applicable"
	AcceptedRisk  Status = "accepted_risk"
)

// Result is what a single observation reported.
type Result string

// Observation results.
const (
	ResultPass    Result = "pass"
	ResultFail    Result = "fail"
	ResultPartial Result = "partial"
	ResultUnknown Result = "unknown"
)

// MaxExceptionLifetime bounds how long any exception may last.
const MaxExceptionLifetime = 90 * 24 * time.Hour

var idPattern = regexp.MustCompile(`^[a-z][a-z0-9]*(\.[a-z][a-z0-9_]*)+@v[1-9][0-9]*$`)

// Control describes one check. ID is stable and versioned, e.g. "repo.lockfile@v1".
type Control struct {
	ID          string        `json:"id"`
	Title       string        `json:"title"`
	Owner       string        `json:"owner"`
	Remediation string        `json:"remediation"`
	AppliesTo   []string      `json:"applies_to,omitempty"` // platforms; empty means all
	MaxAge      time.Duration `json:"max_age"`              // observation freshness window
}

// Source records where an observation came from.
type Source struct {
	Provider string `json:"provider"`
	Revision string `json:"revision"`
}

// Observation is one dated result for a control.
type Observation struct {
	ControlID  string    `json:"control_id"`
	Result     Result    `json:"result"`
	Source     Source    `json:"source"`
	ObservedAt time.Time `json:"observed_at"`
	ExpiresAt  time.Time `json:"expires_at,omitzero"`
	Detail     string    `json:"detail,omitempty"`
}

// Exception accepts the risk of a non-verified control for a bounded time.
type Exception struct {
	ControlID string    `json:"control_id"`
	Reason    string    `json:"reason"`
	Approver  string    `json:"approver"`
	GrantedAt time.Time `json:"granted_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Outcome is the evaluated result for one control.
type Outcome struct {
	ControlID   string       `json:"control_id"`
	Status      Status       `json:"status"`
	Underlying  Status       `json:"underlying"`
	Reason      string       `json:"reason"`
	Owner       string       `json:"owner"`
	Remediation string       `json:"remediation,omitempty"`
	Conflict    bool         `json:"conflict,omitempty"`
	Evidence    *Observation `json:"evidence,omitempty"`
	Exception   *Exception   `json:"exception,omitempty"`
}

// Input bundles everything Evaluate needs.
type Input struct {
	Platform     string
	Controls     []Control
	Observations []Observation
	Exceptions   []Exception
}

// Validate reports every structural problem in the input.
func (in Input) Validate(now time.Time) error {
	var errs []error
	known := map[string]bool{}
	for _, c := range in.Controls {
		switch {
		case !idPattern.MatchString(c.ID):
			errs = append(errs, fmt.Errorf("control %q: id must look like ns.name@vN", c.ID))
		case known[c.ID]:
			errs = append(errs, fmt.Errorf("control %q: duplicate id", c.ID))
		}
		if strings.TrimSpace(c.Owner) == "" {
			errs = append(errs, fmt.Errorf("control %q: owner required", c.ID))
		}
		if c.MaxAge <= 0 {
			errs = append(errs, fmt.Errorf("control %q: max_age must be positive", c.ID))
		}
		known[c.ID] = true
	}
	for i, o := range in.Observations {
		p := fmt.Sprintf("observation %d (%s)", i, o.ControlID)
		if !known[o.ControlID] {
			errs = append(errs, fmt.Errorf("%s: unknown control", p))
		}
		switch o.Result {
		case ResultPass, ResultFail, ResultPartial, ResultUnknown:
		default:
			errs = append(errs, fmt.Errorf("%s: invalid result %q", p, o.Result))
		}
		if o.Source.Provider == "" || o.Source.Revision == "" {
			errs = append(errs, fmt.Errorf("%s: source provider and revision required", p))
		}
		if o.ObservedAt.IsZero() || o.ObservedAt.After(now) {
			errs = append(errs, fmt.Errorf("%s: observed_at missing or in the future", p))
		}
		if !o.ExpiresAt.IsZero() && !o.ExpiresAt.After(o.ObservedAt) {
			errs = append(errs, fmt.Errorf("%s: expires_at must follow observed_at", p))
		}
	}
	for i, e := range in.Exceptions {
		p := fmt.Sprintf("exception %d (%s)", i, e.ControlID)
		if !known[e.ControlID] {
			errs = append(errs, fmt.Errorf("%s: unknown control", p))
		}
		if strings.TrimSpace(e.Reason) == "" || strings.TrimSpace(e.Approver) == "" {
			errs = append(errs, fmt.Errorf("%s: reason and approver required", p))
		}
		life := e.ExpiresAt.Sub(e.GrantedAt)
		if e.GrantedAt.IsZero() || life <= 0 || life > MaxExceptionLifetime {
			errs = append(errs, fmt.Errorf("%s: lifetime must be within (0, %s]", p, MaxExceptionLifetime))
		}
	}
	return errors.Join(errs...)
}

// Evaluate validates the input and returns one outcome per control, sorted by ID.
// An observation is fresh when now < ObservedAt+MaxAge and now < ExpiresAt (if set).
// Missing or stale observations yield unknown and never pass. Among fresh
// observations the worst result wins (fail > partial > unknown > pass) and
// disagreement sets Conflict. An exception active at now (GrantedAt <= now <
// ExpiresAt) turns a failed, partial or unknown outcome into accepted_risk while
// Underlying keeps the original status.
func Evaluate(in Input, now time.Time) ([]Outcome, error) {
	if err := in.Validate(now); err != nil {
		return nil, err
	}
	byControl := map[string][]Observation{}
	for _, o := range in.Observations {
		byControl[o.ControlID] = append(byControl[o.ControlID], o)
	}
	out := make([]Outcome, 0, len(in.Controls))
	for _, c := range in.Controls {
		oc := Outcome{ControlID: c.ID, Owner: c.Owner}
		if !applies(c, in.Platform) {
			oc.Status, oc.Underlying, oc.Reason = NotApplicable, NotApplicable, "not applicable to platform "+in.Platform
			out = append(out, oc)
			continue
		}
		oc.Underlying, oc.Reason, oc.Conflict, oc.Evidence = judge(c, byControl[c.ID], now)
		oc.Status = oc.Underlying
		if oc.Status != Verified {
			oc.Remediation = c.Remediation
			if ex := activeException(in.Exceptions, c.ID, now); ex != nil {
				oc.Status, oc.Exception = AcceptedRisk, ex
				oc.Reason += "; risk accepted until " + ex.ExpiresAt.UTC().Format(time.RFC3339)
			}
		}
		out = append(out, oc)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ControlID < out[j].ControlID })
	return out, nil
}

func applies(c Control, platform string) bool {
	if len(c.AppliesTo) == 0 {
		return true
	}
	for _, p := range c.AppliesTo {
		if p == platform {
			return true
		}
	}
	return false
}

var rank = map[Result]int{ResultPass: 0, ResultUnknown: 1, ResultPartial: 2, ResultFail: 3}
var statusOf = map[Result]Status{ResultPass: Verified, ResultUnknown: Unknown, ResultPartial: Partial, ResultFail: Failed}

func judge(c Control, obs []Observation, now time.Time) (Status, string, bool, *Observation) {
	if len(obs) == 0 {
		return Unknown, "no observation", false, nil
	}
	var worst *Observation
	seen := map[Result]bool{}
	for i := range obs {
		o := obs[i]
		if !now.Before(o.ObservedAt.Add(c.MaxAge)) || (!o.ExpiresAt.IsZero() && !now.Before(o.ExpiresAt)) {
			continue
		}
		seen[o.Result] = true
		if worst == nil || rank[o.Result] > rank[worst.Result] ||
			(rank[o.Result] == rank[worst.Result] && o.ObservedAt.After(worst.ObservedAt)) {
			worst = &o
		}
	}
	if worst == nil {
		return Unknown, "observation stale", false, nil
	}
	conflict := len(seen) > 1
	reason := "observed " + string(worst.Result)
	if conflict {
		reason += " (conflicting fresh observations, worst kept)"
	}
	return statusOf[worst.Result], reason, conflict, worst
}

func activeException(exs []Exception, id string, now time.Time) *Exception {
	var best *Exception
	for i := range exs {
		e := exs[i]
		if e.ControlID == id && !now.Before(e.GrantedAt) && now.Before(e.ExpiresAt) {
			if best == nil || e.ExpiresAt.After(best.ExpiresAt) {
				best = &e
			}
		}
	}
	return best
}
