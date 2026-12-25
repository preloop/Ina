package extfindings

import (
	"crypto/ed25519"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"ina.sh/ina/internal/engagement"
)

//go:embed testdata/report.json
var demoReport []byte

//go:embed testdata/report.sarif
var demoSARIF []byte

// demoKey derives a publicly known key, so nobody can mistake a demo signature
// for a real approval.
func demoKey(party string) ed25519.PrivateKey {
	seed := sha256.Sum256([]byte("ina synthetic demo " + party))
	return ed25519.NewKeyFromSeed(seed[:])
}

func at(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

// DemoTime is the date the demo documents describe.
var DemoTime = at("2026-07-24T09:00:00Z")

// Demo builds a synthetic workspace from intake to verified closure and writes
// its documents beside the two histories.
func Demo(dir string) (*State, error) {
	var r engagement.Record
	if err := json.Unmarshal(engagement.Starter, &r); err != nil {
		return nil, err
	}
	owner, reviewer := demoKey("owner"), demoKey("reviewer")
	r.Owner.PublicKey = engagement.EncodeKey(owner.Public().(ed25519.PublicKey))
	r.Provider.PublicKey = engagement.EncodeKey(reviewer.Public().(ed25519.PublicKey))
	if err := engagement.Init(dir, &r, at("2026-06-01T09:00:00Z")); err != nil {
		return nil, err
	}
	w, err := engagement.OpenWorkspace(dir)
	if err != nil {
		return nil, err
	}
	defer w.Close()

	approve := func(kind, reason, expires string, when time.Time) error {
		auth, err := w.Load()
		if err != nil {
			return err
		}
		payload, err := auth.Prepare(kind, reason, expires, when)
		if err != nil {
			return err
		}
		_, err = w.Apply(engagement.Seal(owner, payload), when)
		return err
	}
	deliver := func(d Delivery, report []byte, when time.Time) error {
		payload, err := PrepareDelivery(engagement.Canonical(&d), report, when)
		if err != nil {
			return err
		}
		_, err = Import(w, engagement.Seal(reviewer, payload), report, when)
		return err
	}
	decide := func(id, outcome, retested, reason string, when time.Time) error {
		s, err := Load(w)
		if err != nil {
			return err
		}
		var evidence []Evidence
		if retested != "" {
			evidence = []Evidence{{"RT-" + id + " retest transcript", engagement.Digest([]byte("synthetic retest " + id))}}
		}
		payload, err := s.PrepareDecision(id, outcome, retested, reason, evidence, when)
		if err != nil {
			return err
		}
		return Decide(w, engagement.Seal(reviewer, payload), when)
	}
	brief := func(when time.Time) error {
		auth, err := w.Load()
		if err != nil {
			return err
		}
		text, err := auth.Brief(when)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, "provider-brief.md"), []byte(text), 0o600)
	}
	amended := r
	amended.Exclusions = append([]string{"Payment provider sandbox"}, r.Exclusions...)
	first := Delivery{ID: "D-1", Engagement: r.ID, Provider: r.Provider.Organization,
		Reviewer: r.Provider.Reviewer, Format: FormatJSON,
		Methodology: Methodology{"OWASP WSTG 4.2", "Synthetic manual review of two staging targets with two test tenants."},
		TestedFrom:  "2026-06-15", TestedTo: "2026-06-24", Covered: []string{"T-1", "T-2"},
		Limitations: []string{"The database configuration review was not performed"}}
	second := first
	second.ID, second.Format, second.Covered = "D-2", FormatSARIF, []string{"T-2"}
	second.Methodology = Methodology{"OWASP WSTG 4.2", "Synthetic tool output reviewed by the lead reviewer."}
	second.Limitations = []string{"One result still needs a manual check"}

	for _, step := range []func() error{
		func() error {
			return approve("contact", "Ask for a proposal and scope questions", "2026-08-15", at("2026-06-02T09:00:00Z"))
		},
		func() error { return w.Amend(&amended, at("2026-06-08T09:00:00Z")) },
		func() error {
			return approve("consent", "Staging assessment and one retest", "2026-07-31", at("2026-06-09T09:00:00Z"))
		},
		func() error { return brief(at("2026-06-09T10:00:00Z")) },
		func() error { return deliver(first, demoReport, at("2026-06-29T09:00:00Z")) },
		func() error { return deliver(second, demoSARIF, at("2026-06-29T10:00:00Z")) },
		func() error { return Assign(w, "F-1", "API lead", "2026-07-17", at("2026-06-30T09:00:00Z")) },
		func() error { return Assign(w, "F-2", "Console lead", "2026-07-17", at("2026-06-30T09:01:00Z")) },
		func() error { return Assign(w, "F-3", "Console lead", "2026-07-24", at("2026-06-30T09:02:00Z")) },
		func() error { return Assign(w, "D-2-002", "Platform lead", "2026-07-28", at("2026-06-30T09:03:00Z")) },
		func() error {
			return Dispute(w, "F-3", "Seven days is the documented and accepted link lifetime", at("2026-07-01T09:00:00Z"))
		},
		func() error {
			return Dispute(w, "F-4", "The version string belongs to a test stub", at("2026-07-01T09:05:00Z"))
		},
		func() error {
			return decide("F-4", Withdrawn, "", "The component is a test stub that production does not use", at("2026-07-03T09:00:00Z"))
		},
		func() error { return Schedule(w, "F-1", "2026-07-21", at("2026-07-10T09:00:00Z")) },
		func() error { return Schedule(w, "F-2", "2026-07-21", at("2026-07-10T09:01:00Z")) },
		func() error {
			return decide("F-1", Closed, "2026-07-21", "The cross-tenant read is now refused", at("2026-07-22T09:00:00Z"))
		},
		func() error {
			return decide("F-2", StillOpen, "2026-07-21", "A copied session still works for five minutes", at("2026-07-22T09:10:00Z"))
		},
		func() error { return Schedule(w, "F-2", "2026-07-30", at("2026-07-23T09:00:00Z")) },
	} {
		if err := step(); err != nil {
			return nil, err
		}
	}
	s, err := Load(w)
	if err != nil {
		return nil, err
	}
	for name, render := range map[string]func(time.Time, bool) (string, error){
		"disclosure.md": s.Disclosure, "buyer-summary.md": s.BuyerSummary,
	} {
		text, err := render(DemoTime, true)
		if err != nil {
			return nil, err
		}
		if os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600) != nil {
			return nil, errors.New("could not write the demo documents")
		}
	}
	return s, nil
}
