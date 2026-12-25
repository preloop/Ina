package governance

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"time"
)

// Receipt describes a separate governance snapshot. Only validated metadata and
// fixed evaluator messages may cross into the weekly report.
type Receipt struct {
	Key                  string   `json:"key"`
	ControlID            string   `json:"control_id"`
	ControlVersion       string   `json:"control_version"`
	TestVersion          string   `json:"test_version"`
	EvaluatorVersion     string   `json:"evaluator_version"`
	Snapshot             string   `json:"snapshot"`
	Source               string   `json:"source"`
	Scope                string   `json:"scope"`
	SourceSHA            string   `json:"source_sha"`
	CurrentSHA           string   `json:"current_sha"`
	EvidenceSHA256       string   `json:"evidence_sha256"`
	ObservedFrom         string   `json:"observed_from,omitempty"`
	ObservedThrough      string   `json:"observed_through,omitempty"`
	ExpiresAt            string   `json:"expires_at,omitempty"`
	Status               string   `json:"status"`
	Reason               string   `json:"reason,omitempty"`
	HostedCoverage       bool     `json:"hosted_coverage"`
	InputSHA256          string   `json:"input_sha256,omitempty"`
	DecisionMode         string   `json:"decision_mode,omitempty"`
	DeploymentTiming     string   `json:"deployment_timing,omitempty"`
	DeploymentMethod     string   `json:"deployment_method,omitempty"`
	DeploymentObservedAt string   `json:"deployment_observed_at,omitempty"`
	ExecutionKind        string   `json:"execution_kind,omitempty"`
	ExecutedAt           string   `json:"executed_at,omitempty"`
	FinalEvent           string   `json:"final_event,omitempty"`
	Gaps                 []string `json:"gaps,omitempty"`
}

// Evaluate checks one local sample against the caller's revision and clock.
func Evaluate(path, currentSHA, service string, asOf time.Time) (Receipt, error) {
	if path == "" || !sha.MatchString(currentSHA) {
		return Receipt{}, errors.New("supply -governance FILE and -oss-sha with 40 lowercase hex digits")
	}
	data, err := readInput(path)
	if err != nil {
		return Receipt{}, err
	}
	s, err := parse(data)
	if err != nil {
		return Receipt{}, err
	}
	r := Receipt{
		ControlID: "scoped_read_approved_write", ControlVersion: s.Policy.Revision,
		TestVersion: "linked-decisions-v1", EvaluatorVersion: "weekly-governance-v1",
		Snapshot: "current_test", Source: s.Source, Scope: s.Policy.Scope,
		SourceSHA: s.Policy.Commit, CurrentSHA: currentSHA,
		EvidenceSHA256: fmt.Sprintf("%x", sha256.Sum256(data)),
		Status:         "needs_test",
	}
	r.Reason = r.check(s, asOf)
	if r.Reason == "" {
		r.Status = "matched"
	}
	r.setKey(service)
	return r, nil
}

// Keep changing review dates out of the key until the recommendation changes.
func (r *Receipt) setKey(service string) {
	key := sha256.New()
	for _, field := range []string{service, r.ControlID, r.ControlVersion, r.Scope,
		r.TestVersion, r.EvaluatorVersion, r.CurrentSHA, r.EvidenceSHA256, r.Status, r.Reason} {
		fmt.Fprintln(key, field)
	}
	if r.Snapshot == "hosted_sample" {
		fmt.Fprintln(key, r.Snapshot, r.InputSHA256)
		for _, gap := range r.Gaps {
			fmt.Fprintln(key, gap)
		}
	}
	r.Key = fmt.Sprintf("%x", key.Sum(nil))
}

func (r *Receipt) check(s sample, asOf time.Time) string {
	first, last := s.Read.timestamp(), s.Read.timestamp()
	for _, e := range []event{s.Hold, s.Approval, s.Release} {
		at := e.timestamp()
		if at.Before(first) {
			first = at
		}
		if at.After(last) {
			last = at
		}
	}
	expiry := first.Add(8 * 24 * time.Hour)
	if !first.IsZero() {
		r.ObservedFrom = first.Format(time.RFC3339Nano)
		r.ObservedThrough = last.Format(time.RFC3339Nano)
		r.ExpiresAt = expiry.Format(time.RFC3339Nano)
	}
	read, write := s.gaps()
	switch {
	case r.SourceSHA != r.CurrentSHA:
		return "The tested source revision differs from the current revision."
	case read != "":
		return read
	case write != "":
		return write
	case last.After(asOf):
		return "A decision occurs after the current snapshot as_of."
	case asOf.After(expiry):
		return "The oldest decision is more than eight days before as_of."
	}
	return ""
}
