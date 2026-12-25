package local

import (
	"slices"
	"strings"
	"testing"
	"time"

	"ina.sh/ina/internal/agentcfg"
	"ina.sh/ina/internal/catalog"
	"ina.sh/ina/internal/control"
	v2 "ina.sh/ina/internal/controlv2"
	"ina.sh/ina/internal/governance"
	"ina.sh/ina/internal/review"
	"ina.sh/ina/internal/scanners"
)

var now = time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)

func find(t *testing.T, r Report, id string) Row {
	t.Helper()
	for _, x := range r.Results {
		if x.ID == id {
			return x
		}
	}
	t.Fatal("missing row", id)
	return Row{}
}

func TestMappingAndCounts(t *testing.T) {
	in := Input{Collected: now, Inventory: &agentcfg.Inventory{}, Scan: []control.Result{}}
	for _, s := range []string{"ci-tests", "action-pinning", "workflow-permissions", "review-ownership", "security-testing", "guide-links", "response-policy", "release-attestation", "recovery-rehearsal", "gomod-locks", "gomod-updates"} {
		in.Review = append(in.Review, review.Finding{ID: s, Status: "pass", Evidence: "local signal"})
	}
	for name := range toolIDs {
		in.Scanners = append(in.Scanners, scanners.Result{Tool: name, Status: "unknown", Detail: "not installed"})
	}
	r, err := Evaluate(in, now)
	if err != nil || r.Manual != 23 || r.Unsupported != 10 || r.Applicable != 22 || r.Decided != 11 || len(kinds) != 23 {
		t.Fatal("adapter counts", err, r.Manual, r.Unsupported, r.Applicable, r.Decided)
	}
	c, err := catalog.Load()
	if err != nil || len(c.Controls) != len(r.Results) || c.Version != "1.1.0" {
		t.Fatal("catalog mismatch")
	}
	for _, row := range r.Results {
		entry, ok := c.Get(row.ID)
		if !ok || row.Owner == "" || row.Limit == "" || row.Action == "" || row.Behavior != "unobserved" {
			t.Fatal(row.ID)
		}
		if entry.Check == catalog.Manual && (row.Status != "unknown" || row.Applicability != "manual") {
			t.Fatal("manual control inferred", row.ID)
		}
		if row.Status == "pass" && len(row.Evidence) == 0 {
			t.Fatal("empty pass")
		}
	}
	for _, id := range toolIDs {
		if find(t, r, id).Status != "unknown" {
			t.Fatal(id)
		}
	}
	in.Review = append(in.Review, review.Finding{ID: "npm-locks", Status: "gap", Evidence: "missing lock"}, review.Finding{ID: "pip-updates", Status: "unknown", Evidence: "skipped input"})
	r, err = Evaluate(in, now)
	if err != nil || find(t, r, "SUP-01").Status != "fail" || find(t, r, "SUP-02").Status != "unknown" {
		t.Fatal("weaker evidence hid gap or unknown")
	}
}

func TestSampleIsSeparateAndExpires(t *testing.T) {
	const rev = "0123456789abcdef0123456789abcdef01234567"
	for _, name := range []string{"demo", "incomplete"} {
		receipt, err := governance.Evaluate("../../../testdata/governance/"+name+".json", rev, "sample", now)
		if err != nil {
			t.Fatal(err)
		}
		in := Input{Collected: now, Revision: rev, Sample: &receipt, Inventory: &agentcfg.Inventory{}}
		r, err := Evaluate(in, now)
		if err != nil {
			t.Fatal(err)
		}
		row := find(t, r, "AIG-14")
		if (row.Status == "pass") != (name == "demo") || !strings.Contains(row.Behavior, "synthetic") || find(t, r, "AIG-10").Status != "unknown" {
			t.Fatal("sample scope")
		}
		r, err = Evaluate(in, now.Add(8*24*time.Hour))
		if err != nil || find(t, r, "AIG-14").Status != "unknown" {
			t.Fatal("expired sample")
		}
	}
}

func TestExceptionDoesNotReplaceEvidence(t *testing.T) {
	in := Input{Collected: now, Inventory: &agentcfg.Inventory{Files: []agentcfg.File{{Harness: "Claude Code", Signals: []agentcfg.Signal{{ID: "AIG-06", Status: "fail", Detail: "bypass"}}}}}}
	ex := v2.Exception{ControlID: "AIG-06", Approver: "role-1", Reason: "migration", GrantedAt: now, ExpiresAt: now.Add(time.Hour)}
	in.Policy = Policy{Owners: map[string]string{"AIG-06": "team-2"}, Exceptions: []v2.Exception{ex}}
	r, err := Evaluate(in, now)
	if err != nil {
		t.Fatal(err)
	}
	row := find(t, r, "AIG-06")
	if row.Owner != "team-2" || row.Status != "fail" || row.Outcome.Status != v2.AcceptedRisk || row.Outcome.Underlying != v2.Failed ||
		row.Outcome.Exception == nil || !slices.Contains(row.Evidence, "fail /  / bypass") {
		t.Fatal("exception hid failure")
	}
	r, err = Evaluate(in, ex.ExpiresAt)
	if err != nil || find(t, r, "AIG-06").Outcome.Status != v2.Failed {
		t.Fatal("expiry")
	}
	in.Policy.Exceptions[0].ExpiresAt = now.Add(91 * 24 * time.Hour)
	if _, err := Evaluate(in, now); err == nil {
		t.Fatal("long exception")
	}
	in.Policy = Policy{Owners: map[string]string{"AIG-06": "arbitrary private text"}}
	if _, err := Evaluate(in, now); err == nil {
		t.Fatal("free text owner")
	}
}

func TestExcludedPathsAndEvidenceRequired(t *testing.T) {
	r, err := Evaluate(Input{Collected: now, Scan: []control.Result{
		{ID: "lock", Status: "excluded", Reason: "declared dependency-free"},
		{ID: "ci", Status: "pass"},
	}}, now)
	if err != nil || r.Applicable != 4 || r.Decided != 0 {
		t.Fatal("exclusions or missing evidence")
	}
	lock := find(t, r, "SUP-01")
	if lock.Status != "excluded" || lock.Outcome.Status != v2.NotApplicable ||
		!strings.Contains(strings.Join(lock.Evidence, " "), "frontend/") {
		t.Fatal("missing excluded paths")
	}
}
