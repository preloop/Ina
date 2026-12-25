package extfindings

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"ina.sh/ina/internal/engagement"
)

const history = "findings.jsonl"

// Tracked is a finding with its current handling state. Number is the neutral
// reference used in a disclosure.
type Tracked struct {
	Finding
	Number      int
	Delivery    string
	Owner       string
	Due         string
	Dispute     string
	Retest      string
	LastOutcome string
	LastRetest  string
	Decisions   []Decision
	testedTo    string
	targets     []string // What a retest must be authorized for.
}

// Status values, in the order documents list them.
var Statuses = []string{"Open", "Disputed", "Retest scheduled", "Closed", "Withdrawn"}

// Status derives one label. Only a signed decision can lead to the last two.
func (t *Tracked) Status() string {
	switch {
	case t.LastOutcome == Closed:
		return "Closed"
	case t.LastOutcome == Withdrawn:
		return "Withdrawn"
	case t.Dispute != "":
		return "Disputed"
	case t.Retest != "":
		return "Retest scheduled"
	}
	return "Open"
}

func (t *Tracked) settled() bool { return t.LastOutcome == Closed || t.LastOutcome == Withdrawn }

// digest covers what the provider reported, never later handling notes.
func (t *Tracked) digest() string { return engagement.Digest(engagement.Canonical(&t.Finding)) }

// Received is one verified delivery.
type Received struct {
	Delivery
	Notes    []string
	Findings int
}

// State is the result of replaying a findings history.
type State struct {
	Auth       *engagement.State
	Deliveries []Received
	Findings   []*Tracked

	entries []engagement.Entry
	heads   []string
	// Consecutive entries usually refer to the same authorization state.
	authHead string
	authAt   *engagement.State
}

// stored keeps the signed statement and the exact report bytes, so replaying
// the history repeats the original verification.
type stored struct {
	Signed engagement.Envelope `json:"signed"`
	Report []byte              `json:"report"`
}

type update struct {
	Finding string `json:"finding"`
	Owner   string `json:"owner,omitempty"`
	Due     string `json:"due,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Retest  string `json:"retest,omitempty"`
}

func (s *State) find(id string) (*Tracked, error) {
	for _, t := range s.Findings {
		if t.ID == id {
			return t, nil
		}
	}
	return nil, errors.New("no finding has that id")
}

func (s *State) add(e engagement.Entry) error {
	at, ok := engagement.ParseStamp(e.At)
	if !ok {
		return errors.New("history entry is malformed")
	}
	if s.authAt == nil || s.authHead != e.Authorization {
		past, err := s.Auth.At(e.Authorization)
		if err != nil {
			return err
		}
		s.authHead, s.authAt = e.Authorization, past
	}
	auth := s.authAt
	if e.Kind == "delivery" {
		var in stored
		if json.Unmarshal(e.Data, &in) != nil {
			return errors.New("history entry is malformed")
		}
		return s.addDelivery(auth, in, at)
	}
	if e.Kind == "decision" {
		var signed engagement.Envelope
		if json.Unmarshal(e.Data, &signed) != nil {
			return errors.New("history entry is malformed")
		}
		return s.addDecision(auth, signed, at)
	}
	var u update
	if json.Unmarshal(e.Data, &u) != nil {
		return errors.New("history entry is malformed")
	}
	return s.addUpdate(auth, e.Kind, u, at)
}

// identity checks that a signed provider statement belongs to this record.
func identity(auth *engagement.State, id, provider, reviewer, signedAt string, at time.Time) error {
	r := auth.Record
	switch signed, _ := engagement.ParseStamp(signedAt); {
	case id != r.ID:
		return errors.New("mismatched statement: it names another engagement")
	case provider != r.Provider.Organization:
		return errors.New("mismatched statement: it names another provider")
	case reviewer != r.Provider.Reviewer:
		return errors.New("mismatched statement: it names another reviewer")
	case signed.After(at):
		return errors.New("signed_at is in the future")
	}
	return nil
}

func (s *State) addDelivery(auth *engagement.State, in stored, at time.Time) error {
	var d Delivery
	if err := in.Signed.Open(auth.Record.Provider.PublicKey, &d); err != nil {
		return err
	}
	if err := d.check(); err != nil {
		return err
	}
	if err := identity(auth, d.Engagement, d.Provider, d.Reviewer, d.SignedAt, at); err != nil {
		return err
	}
	if engagement.Digest(in.Report) != d.ReportSHA256 {
		return errors.New("the report file does not match the signed delivery")
	}
	if !auth.Covered(d.TestedFrom, d.TestedTo) {
		return errors.New("the testing dates are not covered by one recorded consent and window; handle this with the emergency contacts, not as a routine import")
	}
	if !auth.Covered(d.TestedFrom, d.TestedTo, d.Covered...) {
		return errors.New("the delivery covers a target outside the scope the owner signed")
	}
	for _, old := range s.Deliveries {
		if old.ID == d.ID || old.ReportSHA256 == d.ReportSHA256 {
			return errors.New("this delivery was already imported")
		}
	}
	findings, notes, err := parseReport(&d, in.Report)
	if err != nil {
		return err
	}
	for _, f := range findings {
		if _, err := s.find(f.ID); err == nil {
			return errors.New("a finding id is already used by an earlier delivery")
		}
	}
	for _, f := range findings {
		targets := []string{f.Target}
		if f.Target == unassigned {
			targets = d.Covered
		}
		s.Findings = append(s.Findings, &Tracked{Finding: f, Number: len(s.Findings) + 1,
			Delivery: d.ID, testedTo: d.TestedTo, targets: targets})
	}
	s.Deliveries = append(s.Deliveries, Received{d, notes, len(findings)})
	return nil
}

func (s *State) addDecision(auth *engagement.State, signed engagement.Envelope, at time.Time) error {
	var d Decision
	if err := signed.Open(auth.Record.Provider.PublicKey, &d); err != nil {
		return err
	}
	if err := d.check(); err != nil {
		return err
	}
	if err := identity(auth, d.Engagement, d.Provider, d.Reviewer, d.SignedAt, at); err != nil {
		return err
	}
	t, err := s.find(d.Finding)
	if err != nil {
		return err
	}
	if d.FindingSHA256 != t.digest() || d.Title != t.Title || d.Severity != t.Severity {
		return errors.New("the decision refers to a different version of the finding")
	}
	if n := len(t.Decisions); n > 0 && d.SignedAt <= t.Decisions[n-1].SignedAt {
		return errors.New("the decision is not newer than the last one for this finding")
	}
	switch d.Outcome {
	case Closed, StillOpen:
		if d.RetestedOn < t.testedTo || d.RetestedOn < t.LastRetest {
			return errors.New("the retest date is before the last testing of this finding")
		}
		if !auth.Covered(d.RetestedOn, d.RetestedOn, t.targets...) {
			return errors.New("the retest date is not covered by a recorded consent and window for this target")
		}
		t.LastRetest, t.Retest = d.RetestedOn, ""
	case Upheld:
		if t.Dispute == "" {
			return errors.New("the finding is not disputed")
		}
	}
	if d.Outcome != StillOpen {
		t.Dispute = ""
	}
	if d.Outcome == Withdrawn {
		t.Retest = ""
	}
	t.LastOutcome, t.Decisions = d.Outcome, append(t.Decisions, d)
	return nil
}

func (s *State) addUpdate(auth *engagement.State, kind string, u update, at time.Time) error {
	t, err := s.find(u.Finding)
	if err != nil {
		return err
	}
	if t.settled() {
		return errors.New("the finding is settled; only a newer signed decision can change it")
	}
	v := &engagement.Validator{}
	switch kind {
	case "assignment":
		v.Label("owner", u.Owner, true)
		if u.Due != "" {
			v.Date("due", u.Due)
		}
		t.Owner, t.Due = u.Owner, u.Due
	case "dispute":
		v.Label("reason", u.Reason, true)
		if t.Dispute != "" {
			v.Fail("finding", "is already disputed")
		}
		t.Dispute = u.Reason
	case "retest":
		v.Date("date", u.Retest)
		if u.Retest < at.Format("2006-01-02") {
			v.Fail("date", "is in the past")
		}
		if v.Err == nil && !auth.Covered(u.Retest, u.Retest, t.targets...) {
			v.Fail("date", "is not covered by a recorded consent and window for this target")
		}
		t.Retest = u.Retest
	default:
		return errors.New("history entry is malformed")
	}
	return v.Err
}

// Load replays and re-verifies both histories in a workspace.
func Load(w *engagement.Workspace) (*State, error) {
	auth, err := w.Load()
	if err != nil {
		return nil, err
	}
	s := &State{Auth: auth}
	s.entries, s.heads, err = w.Read(history)
	if err != nil {
		return nil, err
	}
	for _, e := range s.entries {
		if err := s.add(e); err != nil {
			return nil, fmt.Errorf("findings history entry %d: %w", e.Seq, err)
		}
	}
	return s, nil
}

func record(w *engagement.Workspace, kind string, value any, now time.Time) (*State, error) {
	s, err := Load(w)
	if err != nil {
		return nil, err
	}
	e, err := engagement.NewEntry(s.entries, s.heads, kind, s.Auth.Head(), value, now)
	if err != nil {
		return nil, err
	}
	if err := s.add(e); err != nil {
		return nil, err
	}
	return s, w.Append(history, e)
}

// Import verifies a signed delivery and stores its report privately.
func Import(w *engagement.Workspace, signed engagement.Envelope, report []byte, now time.Time) (Received, error) {
	s, err := record(w, "delivery", stored{signed, report}, now)
	if err != nil {
		return Received{}, err
	}
	return s.Deliveries[len(s.Deliveries)-1], nil
}

// Assign names the role responsible for remediation.
func Assign(w *engagement.Workspace, id, owner, due string, now time.Time) error {
	_, err := record(w, "assignment", update{Finding: id, Owner: owner, Due: due}, now)
	return err
}

// Dispute records the owner's objection. The finding still counts as
// unresolved until the reviewer rules on it.
func Dispute(w *engagement.Workspace, id, reason string, now time.Time) error {
	_, err := record(w, "dispute", update{Finding: id, Reason: reason}, now)
	return err
}

// Schedule records a retest date inside an authorized window.
func Schedule(w *engagement.Workspace, id, date string, now time.Time) error {
	_, err := record(w, "retest", update{Finding: id, Retest: date}, now)
	return err
}

// Decide records the reviewer's signed ruling.
func Decide(w *engagement.Workspace, signed engagement.Envelope, now time.Time) error {
	_, err := record(w, "decision", signed, now)
	return err
}

// PrepareDelivery completes a delivery description for a report. The provider
// can run it without access to the owner's workspace.
func PrepareDelivery(meta, report []byte, now time.Time) ([]byte, error) {
	var d Delivery
	if err := engagement.DecodeFile(meta, &d); err != nil {
		return nil, err
	}
	d.Type, d.ReportSHA256, d.SignedAt = DeliveryType, engagement.Digest(report), engagement.Stamp(now)
	if err := d.check(); err != nil {
		return nil, err
	}
	if _, _, err := parseReport(&d, report); err != nil {
		return nil, err
	}
	return engagement.Canonical(&d), nil
}

// PrepareDecision fills in a ruling for the reviewer to inspect and sign.
func (s *State) PrepareDecision(id, outcome, retested, reason string, evidence []Evidence, now time.Time) ([]byte, error) {
	t, err := s.find(id)
	if err != nil {
		return nil, err
	}
	r := s.Auth.Record
	if evidence == nil {
		evidence = []Evidence{}
	}
	d := Decision{DecisionType, r.ID, r.Provider.Organization, r.Provider.Reviewer, t.ID,
		t.Title, t.Severity, t.digest(), outcome, retested, reason, evidence, engagement.Stamp(now)}
	if err := d.check(); err != nil {
		return nil, err
	}
	return engagement.Canonical(&d), nil
}

// Len is the number of history entries.
func (s *State) Len() int { return len(s.entries) }

// Head is the digest of the latest entry, or "none".
func (s *State) Head() string {
	if len(s.heads) == 0 {
		return "none"
	}
	return s.heads[len(s.heads)-1]
}
