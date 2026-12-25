package controlv2

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)

func ctl(id string) Control {
	return Control{ID: id, Owner: "team-a", Remediation: "fix it", MaxAge: 24 * time.Hour}
}

func obs(id string, r Result, at time.Time) Observation {
	return Observation{ControlID: id, Result: r, Source: Source{"synthetic", "rev1"}, ObservedAt: at}
}

func one(t *testing.T, in Input, now time.Time) Outcome {
	t.Helper()
	out, err := Evaluate(in, now)
	if err != nil {
		t.Fatal(err)
	}
	return out[0]
}

func TestMissingAndStaleCannotPass(t *testing.T) {
	c := ctl("repo.lock@v1")
	if o := one(t, Input{Controls: []Control{c}}, t0); o.Status != Unknown {
		t.Fatalf("missing: %+v", o)
	}
	in := Input{Controls: []Control{c}, Observations: []Observation{obs(c.ID, ResultPass, t0)}}
	if o := one(t, in, t0.Add(24*time.Hour-time.Nanosecond)); o.Status != Verified {
		t.Fatalf("just fresh: %+v", o)
	}
	if o := one(t, in, t0.Add(24*time.Hour)); o.Status != Unknown || o.Reason != "observation stale" {
		t.Fatalf("at boundary: %+v", o)
	}
	in.Observations[0].ExpiresAt = t0.Add(time.Hour)
	if o := one(t, in, t0.Add(time.Hour)); o.Status != Unknown {
		t.Fatalf("explicit expiry: %+v", o)
	}
}

func TestConflictWorstWins(t *testing.T) {
	c := ctl("repo.ci@v2")
	in := Input{Controls: []Control{c}, Observations: []Observation{
		obs(c.ID, ResultPass, t0), obs(c.ID, ResultFail, t0.Add(-time.Hour)), obs(c.ID, ResultPartial, t0),
	}}
	o := one(t, in, t0)
	if o.Status != Failed || !o.Conflict || o.Evidence.Result != ResultFail {
		t.Fatalf("%+v", o)
	}
}

func TestExceptionPreservesFailureAndExpires(t *testing.T) {
	c := ctl("repo.policy@v1")
	ex := Exception{ControlID: c.ID, Reason: "vendor fix pending", Approver: "approver-1",
		GrantedAt: t0, ExpiresAt: t0.Add(7 * 24 * time.Hour)}
	in := Input{Controls: []Control{c}, Exceptions: []Exception{ex},
		Observations: []Observation{obs(c.ID, ResultFail, t0)}}
	o := one(t, in, t0)
	if o.Status != AcceptedRisk || o.Underlying != Failed || o.Exception == nil || o.Remediation == "" {
		t.Fatalf("%+v", o)
	}
	in.Observations[0].ObservedAt = ex.ExpiresAt.Add(-time.Hour)
	if o := one(t, in, ex.ExpiresAt); o.Status != Failed {
		t.Fatalf("expired exception still applied: %+v", o)
	}
	in.Observations = nil
	if o := one(t, in, t0.Add(-time.Nanosecond)); o.Status != Unknown {
		t.Fatalf("not yet granted: %+v", o)
	}
}

func TestNotApplicable(t *testing.T) {
	c := ctl("host.firewall@v1")
	c.AppliesTo = []string{"linux"}
	if o := one(t, Input{Platform: "darwin", Controls: []Control{c}}, t0); o.Status != NotApplicable {
		t.Fatalf("%+v", o)
	}
}

func TestInvalidInputs(t *testing.T) {
	c := ctl("repo.lock@v1")
	cases := map[string]Input{
		"bad id":         {Controls: []Control{ctl("Lock")}},
		"duplicate":      {Controls: []Control{c, c}},
		"no owner":       {Controls: []Control{{ID: "a.b@v1", MaxAge: time.Hour}}},
		"future obs":     {Controls: []Control{c}, Observations: []Observation{obs(c.ID, ResultPass, t0.Add(time.Second))}},
		"unknown result": {Controls: []Control{c}, Observations: []Observation{obs(c.ID, "ok", t0)}},
		"no revision":    {Controls: []Control{c}, Observations: []Observation{{ControlID: c.ID, Result: ResultPass, Source: Source{Provider: "x"}, ObservedAt: t0}}},
		"orphan obs":     {Controls: []Control{c}, Observations: []Observation{obs("x.y@v1", ResultPass, t0)}},
		"no approver":    {Controls: []Control{c}, Exceptions: []Exception{{ControlID: c.ID, Reason: "r", GrantedAt: t0, ExpiresAt: t0.Add(time.Hour)}}},
		"unbounded":      {Controls: []Control{c}, Exceptions: []Exception{{ControlID: c.ID, Reason: "r", Approver: "a", GrantedAt: t0, ExpiresAt: t0.Add(MaxExceptionLifetime + 1)}}},
		"no expiry":      {Controls: []Control{c}, Exceptions: []Exception{{ControlID: c.ID, Reason: "r", Approver: "a", GrantedAt: t0}}},
	}
	for name, in := range cases {
		if _, err := Evaluate(in, t0); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestDeterministicJSON(t *testing.T) {
	a, b := ctl("z.last@v1"), ctl("a.first@v1")
	in := Input{Controls: []Control{a, b}, Observations: []Observation{obs(b.ID, ResultPass, t0)}}
	first, _ := Evaluate(in, t0)
	in.Controls = []Control{b, a}
	second, _ := Evaluate(in, t0)
	j1, _ := json.Marshal(first)
	j2, _ := json.Marshal(second)
	if string(j1) != string(j2) {
		t.Fatalf("nondeterministic:\n%s\n%s", j1, j2)
	}
	want := `[{"control_id":"a.first@v1","status":"verified","underlying":"verified","reason":"observed pass","owner":"team-a","evidence":{"control_id":"a.first@v1","result":"pass","source":{"provider":"synthetic","revision":"rev1"},"observed_at":"2026-01-10T12:00:00Z"}},` +
		`{"control_id":"z.last@v1","status":"unknown","underlying":"unknown","reason":"no observation","owner":"team-a","remediation":"fix it"}]`
	if string(j1) != want || strings.Contains(string(j1), "expires_at") {
		t.Fatalf("got %s", j1)
	}
}
