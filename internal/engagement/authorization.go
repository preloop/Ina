package engagement

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"time"
)

// Statement types. Contact and consent are separate approvals.
const (
	ContactType    = "ina.engagement.contact.v1"
	ConsentType    = "ina.engagement.consent.v1"
	RevocationType = "ina.engagement.revocation.v1"
)

const (
	history        = "authorization.jsonl"
	maxContactLife = 90 * 24 * time.Hour
)

// Statement is what the owner signs. A consent carries the whole record, so
// the signer reads the exact scope and any later change is a mismatch.
type Statement struct {
	Type       string  `json:"type"`
	Engagement string  `json:"engagement"`
	Provider   string  `json:"provider"`
	SignedBy   string  `json:"signed_by"`
	SignedAt   string  `json:"signed_at"`
	ExpiresAt  string  `json:"expires_at,omitempty"`
	Reason     string  `json:"reason"`
	Record     *Record `json:"record,omitempty"`
}

func (s *Statement) check() error {
	v := &Validator{}
	if s.Type != ContactType && s.Type != ConsentType && s.Type != RevocationType {
		v.Fail("type", "is not an engagement statement")
	}
	v.Label("engagement", s.Engagement, true)
	v.Label("provider", s.Provider, true)
	v.Label("signed_by", s.SignedBy, true)
	v.Label("reason", s.Reason, true)
	signed, ok := ParseStamp(s.SignedAt)
	if !ok {
		v.Fail("signed_at", "is required as a UTC timestamp")
	}
	if s.Type == RevocationType {
		if s.ExpiresAt != "" {
			v.Fail("expires_at", "does not apply to a revocation")
		}
	} else if expires, ok := ParseStamp(s.ExpiresAt); !ok {
		v.Fail("expires_at", "is required as a UTC timestamp")
	} else if !expires.After(signed) {
		v.Fail("expires_at", "must be after signed_at")
	}
	if (s.Type == ConsentType) != (s.Record != nil) {
		v.Fail("record", "is required in a consent and belongs nowhere else")
	}
	return v.Err
}

// ParseStatement decodes an unsigned statement so a signer can inspect it.
func ParseStatement(payload []byte) (*Statement, error) {
	var s Statement
	if err := DecodeStatement(payload, &s); err != nil {
		return nil, err
	}
	if err := s.check(); err != nil {
		return nil, err
	}
	if s.Record != nil {
		signed, _ := ParseStamp(s.SignedAt)
		if err := s.Record.validate(signed); err != nil {
			return nil, err
		}
	}
	return &s, nil
}

// period is a span in which one consent was in force. until is exclusive.
type period struct {
	from, until time.Time
	record      *Record // The terms the owner signed.
}

// State is the result of replaying an authorization history.
type State struct {
	Record  *Record
	Entries []Entry
	Heads   []string

	recordAt     time.Time
	contactUntil time.Time
	periods      []period
	ended        string    // Why the latest consent stopped early, if it did.
	revoked      bool      // A revocation has not been followed by a new contact approval.
	revocation   time.Time // When the latest revocation was recorded.
}

func (s *State) add(e Entry) error {
	at, ok := ParseStamp(e.At)
	if !ok || e.Authorization != "" {
		return errors.New("history entry is malformed")
	}
	if e.Kind == "record" {
		return s.addRecord(e, at)
	}
	if s.Record == nil {
		return errors.New("history must begin with a record")
	}
	var signed Envelope
	if !decodeCanonical(e.Data, &signed) {
		return errors.New("history entry is malformed")
	}
	var st Statement
	if err := signed.Open(s.Record.Owner.PublicKey, &st); err != nil {
		return err
	}
	if err := st.check(); err != nil {
		return err
	}
	return s.addStatement(e.Kind, st, at)
}

func (s *State) addRecord(e Entry, at time.Time) error {
	var r Record
	if !decodeCanonical(e.Data, &r) {
		return errors.New("history entry is malformed")
	}
	if err := r.validate(at); err != nil {
		return err
	}
	if old := s.Record; old != nil {
		if r.ID != old.ID || r.Owner.Organization != old.Owner.Organization ||
			r.Owner.PublicKey != old.Owner.PublicKey ||
			r.Provider.Organization != old.Provider.Organization ||
			r.Provider.PublicKey != old.Provider.PublicKey {
			return errors.New("an amendment cannot change the id, a party or a key; start a new engagement")
		}
		if bytes.Equal(canonical(&r), canonical(old)) {
			return errors.New("the record has not changed")
		}
		s.end(at, "the record was amended")
	}
	s.Record, s.recordAt = &r, at
	return nil
}

func (s *State) end(at time.Time, why string) {
	for i := range s.periods {
		if s.periods[i].until.After(at) {
			s.periods[i].until, s.ended = at, why
		}
	}
}

func (s *State) addStatement(kind string, st Statement, at time.Time) error {
	if "ina.engagement."+kind+".v1" != st.Type {
		return errors.New("statement type does not match its history entry")
	}
	if st.Engagement != s.Record.ID {
		return errors.New("mismatched approval: it names another engagement")
	}
	if st.Provider != s.Record.Provider.Organization {
		return errors.New("mismatched approval: it names another provider")
	}
	if st.SignedBy != s.Record.Owner.Signatory {
		return errors.New("mismatched approval: it names another signatory")
	}
	signed, _ := ParseStamp(st.SignedAt)
	if signed.After(at) {
		return errors.New("signed_at is in the future")
	}
	if st.Type == RevocationType {
		// A backdated revocation still ends authority from the earlier time.
		s.end(signed, "consent was revoked")
		s.revoked, s.revocation = true, at
		return nil
	}
	expires, _ := ParseStamp(st.ExpiresAt)
	if !expires.After(at) {
		return errors.New("expired approval: expires_at has passed")
	}
	// Refusing anything signed up to the revocation stops replay of an old one.
	if !s.revocation.IsZero() && !signed.After(s.revocation) {
		return errors.New("revoked approval: it was signed before the latest revocation")
	}
	if st.Type == ContactType {
		if expires.Sub(signed) > maxContactLife {
			return errors.New("a contact approval may last at most 90 days")
		}
		s.contactUntil, s.revoked = expires, false
		return nil
	}
	if s.contactUntil.IsZero() || s.revoked {
		return errors.New("incomplete approval: record a separate contact approval first")
	}
	if !bytes.Equal(canonical(st.Record), canonical(s.Record)) {
		return errors.New("mismatched approval: its scope or terms differ from the record in force")
	}
	if signed.Before(s.recordAt) {
		return errors.New("mismatched approval: it was signed before the record in force")
	}
	if expires.After(s.Record.closes()) {
		return errors.New("consent may not outlast the last authorized day")
	}
	s.end(at, "a new consent replaced it")
	s.periods, s.ended = append(s.periods, period{at, expires, s.Record}), ""
	return nil
}

// Contact reports whether the owner's approval to contact the provider is in
// force.
func (s *State) Contact(now time.Time) (bool, string) {
	switch {
	case s.contactUntil.IsZero():
		return false, "no approval recorded"
	case s.revoked:
		return false, "revoked"
	case !now.Before(s.contactUntil):
		return false, "expired"
	}
	return true, "approved until " + Stamp(s.contactUntil)
}

// Testing reports whether a recorded consent covers this moment.
func (s *State) Testing(now time.Time) (bool, string) {
	if len(s.periods) == 0 {
		return false, "no consent recorded"
	}
	p := s.periods[len(s.periods)-1]
	if !now.Before(p.until) {
		if s.ended != "" {
			return false, s.ended + "; a new signed consent is required"
		}
		return false, "consent expired"
	}
	today := now.UTC().Format(dateForm)
	for _, w := range p.record.windows() {
		if w.contains(today, today) {
			return true, "consent in force until " + Stamp(p.until)
		}
	}
	for _, w := range p.record.windows() {
		if today < w.Start {
			return false, "consent recorded; the next window opens on " + w.Start
		}
	}
	return false, "outside every authorized window"
}

// Covered reports whether one consent and one window covered every day in an
// inclusive range, with every given target in the scope the owner signed.
// Later amendments are unsigned and cannot widen it. The day consent is recorded counts. The day it ends early
// does not, because the record cannot show which came first.
func (s *State) Covered(from, to string, targets ...string) bool {
	if !validDate(from) || !validDate(to) || to < from {
		return false
	}
	last := Window{from, to}.after()
	for _, p := range s.periods {
		if p.from.Format(dateForm) > from || last.After(p.until) ||
			slices.ContainsFunc(targets, func(id string) bool { return !p.record.inScope(id) }) {
			continue
		}
		for _, w := range p.record.windows() {
			if w.contains(from, to) {
				return true
			}
		}
	}
	return false
}

// At replays the history up to the entry with the given digest.
func (s *State) At(head string) (*State, error) {
	for i := range s.Heads {
		if s.Heads[i] == head {
			return replay(s.Entries[:i+1], s.Heads[:i+1])
		}
	}
	return nil, errors.New("findings refer to an authorization history that is not present")
}

// Head is the digest of the latest entry. Keep a copy elsewhere: a local chain
// cannot show that its newest entries were removed.
func (s *State) Head() string {
	if len(s.Heads) == 0 {
		return ""
	}
	return s.Heads[len(s.Heads)-1]
}

func replay(entries []Entry, heads []string) (*State, error) {
	s := &State{Entries: entries, Heads: heads}
	for _, e := range entries {
		if err := s.add(e); err != nil {
			return nil, fmt.Errorf("authorization history entry %d: %w", e.Seq, err)
		}
	}
	return s, nil
}

// Load replays and re-verifies the authorization history.
func (w *Workspace) Load() (*State, error) {
	entries, heads, err := w.Read(history)
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, errors.New("the workspace has no engagement record")
	}
	return replay(entries, heads)
}

// Init creates a workspace from a validated record.
func Init(dir string, record *Record, now time.Time) error {
	e, err := NewEntry(nil, nil, "record", "", record, now)
	if err != nil {
		return err
	}
	if err := (&State{}).add(e); err != nil {
		return err
	}
	w, err := CreateWorkspace(dir)
	if err != nil {
		return err
	}
	defer w.Close()
	return w.Append(history, e)
}

func (w *Workspace) record(kind string, value any, now time.Time) error {
	s, err := w.Load()
	if err != nil {
		return err
	}
	e, err := NewEntry(s.Entries, s.Heads, kind, "", value, now)
	if err != nil {
		return err
	}
	if err := s.add(e); err != nil {
		return err
	}
	return w.Append(history, e)
}

// Amend records changed terms. Any consent in force ends.
func (w *Workspace) Amend(record *Record, now time.Time) error {
	return w.record("record", record, now)
}

// Apply verifies a signed statement and records it. Refused statements leave
// the history unchanged.
func (w *Workspace) Apply(signed Envelope, now time.Time) (string, error) {
	var st Statement
	if err := DecodeStatement(signed.Payload, &st); err != nil {
		return "", err
	}
	kinds := map[string]string{ContactType: "contact", ConsentType: "consent", RevocationType: "revocation"}
	kind := kinds[st.Type]
	if kind == "" {
		return "", errors.New("not an engagement approval")
	}
	return kind, w.record(kind, signed, now)
}

// Prepare writes the statement the owner would sign.
func (s *State) Prepare(kind, reason, expires string, now time.Time) ([]byte, error) {
	st := Statement{Type: "ina.engagement." + kind + ".v1", Engagement: s.Record.ID,
		Provider: s.Record.Provider.Organization, SignedBy: s.Record.Owner.Signatory,
		SignedAt: Stamp(now), Reason: reason}
	if kind != "revocation" {
		if !validDate(expires) {
			return nil, errors.New("give the last valid day as YYYY-MM-DD")
		}
		st.ExpiresAt = Stamp(Window{End: expires}.after())
	}
	if kind == "consent" {
		st.Record = s.Record
	}
	payload := canonical(&st)
	if _, err := ParseStatement(payload); err != nil {
		return nil, err
	}
	return payload, nil
}
