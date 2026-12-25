package extfindings

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ina.sh/ina/internal/engagement"
)

// demo builds the synthetic workspace, which already holds a closure, a
// dispute, a withdrawal and a failed retest.
func demo(t *testing.T) (*engagement.Workspace, *State, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "workspace")
	if _, err := Demo(dir); err != nil {
		t.Fatal(err)
	}
	w, err := engagement.OpenWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(w.Close)
	return w, load(t, w), dir
}

func load(t *testing.T, w *engagement.Workspace) *State {
	t.Helper()
	s, err := Load(w)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func status(t *testing.T, w *engagement.Workspace, id string) string {
	t.Helper()
	f, err := load(t, w).find(id)
	if err != nil {
		t.Fatal(err)
	}
	return f.Status()
}

func wantError(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got %v, want %q", err, want)
	}
}

func ruling(t *testing.T, w *engagement.Workspace, signer, id, outcome, retested string, when time.Time, edit func(*Decision)) error {
	t.Helper()
	d := Decision{Type: DecisionType, Evidence: []Evidence{}}
	s := load(t, w)
	f, err := s.find(id)
	if err != nil {
		t.Fatal(err)
	}
	r := s.Auth.Record
	d.Engagement, d.Provider, d.Reviewer = r.ID, r.Provider.Organization, r.Provider.Reviewer
	d.Finding, d.Title, d.Severity, d.FindingSHA256 = f.ID, f.Title, f.Severity, f.digest()
	d.Outcome, d.RetestedOn, d.Reason, d.SignedAt = outcome, retested, "Synthetic ruling", engagement.Stamp(when)
	if retested != "" {
		d.Evidence = []Evidence{{"RT-1", strings.Repeat("a", 64)}}
	}
	if edit != nil {
		edit(&d)
	}
	return Decide(w, engagement.Seal(demoKey(signer), engagement.Canonical(&d)), when)
}

func TestDemoDocuments(t *testing.T) {
	t.Parallel()
	_, s, dir := demo(t)
	for _, name := range []string{"disclosure.md", "buyer-summary.md", "provider-brief.md"} {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		golden := filepath.Join("testdata", name)
		if os.Getenv("INA_UPDATE_SAMPLES") == "1" {
			if err := os.WriteFile(golden, got, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		want, err := os.ReadFile(golden)
		if err != nil || string(got) != string(want) {
			t.Errorf("%s changed; regenerate with INA_UPDATE_SAMPLES=1 and review it", name)
		}
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s is not owner-only", name)
		}
	}
	got := map[string]string{}
	for _, f := range s.Findings {
		got[f.ID] = f.Status()
	}
	for id, want := range map[string]string{"F-1": "Closed", "F-2": "Retest scheduled", "F-3": "Disputed",
		"F-4": "Withdrawn", "D-2-001": "Open", "D-2-002": "Open"} {
		if got[id] != want {
			t.Errorf("%s is %s, want %s", id, got[id], want)
		}
	}
}

func TestSharedDocumentsWithholdPrivateText(t *testing.T) {
	t.Parallel()
	_, s, _ := demo(t)
	render := func() string {
		a, err := s.Disclosure(DemoTime, false)
		if err != nil {
			t.Fatal(err)
		}
		b, err := s.BuyerSummary(DemoTime, false)
		if err != nil {
			t.Fatal(err)
		}
		return a + b
	}
	before := render()
	const marker = "private marker"
	for _, f := range s.Findings {
		f.ID, f.Title, f.Description, f.Recommendation, f.Location, f.Target = marker, marker, marker, marker, marker, marker
		f.Owner, f.Evidence = marker, []Evidence{{marker, marker}}
		if f.Dispute != "" {
			f.Dispute = marker
		}
		for i := range f.Decisions {
			f.Decisions[i].Reason, f.Decisions[i].Title = marker, marker
		}
	}
	for i := range s.Deliveries {
		s.Deliveries[i].Methodology.Summary = marker
		for j := range s.Deliveries[i].Limitations {
			s.Deliveries[i].Limitations[j] = marker
		}
	}
	r := s.Auth.Record
	r.Service, r.Exclusions[0], r.Scope[0].Target = marker, marker, marker
	r.EmergencyContacts[0].Channel, r.Provider.Reviewer = marker, marker
	if render() != before {
		t.Fatal("private text reached a shared document")
	}
	r.Provider.NamingPermission = ""
	if text := render(); strings.Contains(text, "Cooperative") || !strings.Contains(text, "Name withheld") {
		t.Fatal("named a provider without permission")
	}
}

func TestOnlySignedReviewerDecisionCloses(t *testing.T) {
	t.Parallel()
	w, _, _ := demo(t)
	now := at("2026-07-25T09:00:00Z")
	const id = "D-2-002"
	for _, c := range []struct {
		name, signer, retested, want string
		edit                         func(*Decision)
	}{
		{"owner signature", "owner", "2026-07-24", "signature does not match", nil},
		{"unknown signature", "stranger", "2026-07-24", "signature does not match", nil},
		{"no retest date", "reviewer", "", "retested_on", nil},
		{"no evidence", "reviewer", "2026-07-24", "evidence: needs", func(d *Decision) { d.Evidence = []Evidence{} }},
		{"outside every window", "reviewer", "2026-07-15", "not covered", nil},
		{"before testing ended", "reviewer", "2026-06-16", "before the last testing", nil},
		{"after signing", "reviewer", "2026-07-26", "after signed_at", nil},
		{"another finding's content", "reviewer", "2026-07-24", "different version", func(d *Decision) { d.FindingSHA256 = strings.Repeat("b", 64) }},
		{"softened severity", "reviewer", "2026-07-24", "different version", func(d *Decision) { d.Severity = "low" }},
		{"another engagement", "reviewer", "2026-07-24", "another engagement", func(d *Decision) { d.Engagement = "ENG-2026-002" }},
		{"another reviewer", "reviewer", "2026-07-24", "another reviewer", func(d *Decision) { d.Reviewer = "Sales lead" }},
		{"unknown outcome", "reviewer", "2026-07-24", "outcome", func(d *Decision) { d.Outcome = "accepted" }},
	} {
		t.Run(c.name, func(t *testing.T) {
			wantError(t, ruling(t, w, c.signer, id, Closed, c.retested, now, c.edit), c.want)
		})
	}
	if status(t, w, id) != "Open" {
		t.Fatal("a refused decision changed the finding")
	}
	if err := ruling(t, w, "reviewer", id, Closed, "2026-07-24", now, nil); err != nil {
		t.Fatal(err)
	}
	if status(t, w, id) != "Closed" {
		t.Fatal("a signed decision did not close the finding")
	}
	wantError(t, Dispute(w, id, "Too late", now), "settled")
	wantError(t, Assign(w, id, "Lead", "", now), "settled")

	// A later failed retest reopens it, and the older closure cannot be replayed.
	closed := load(t, w)
	f, _ := closed.find(id)
	replayed := engagement.Seal(demoKey("reviewer"), engagement.Canonical(&f.Decisions[0]))
	later := at("2026-07-28T09:00:00Z")
	if err := ruling(t, w, "reviewer", id, StillOpen, "2026-07-27", later, nil); err != nil {
		t.Fatal(err)
	}
	if status(t, w, id) != "Open" {
		t.Fatal("a failed retest did not reopen the finding")
	}
	wantError(t, Decide(w, replayed, later), "not newer")
}

func TestDisputes(t *testing.T) {
	t.Parallel()
	w, _, _ := demo(t)
	now := at("2026-07-25T09:00:00Z")
	wantError(t, Dispute(w, "F-3", "Again", now), "already disputed")
	wantError(t, ruling(t, w, "reviewer", "F-2", Upheld, "", now, nil), "not disputed")
	if err := ruling(t, w, "reviewer", "F-3", Upheld, "", now, nil); err != nil {
		t.Fatal(err)
	}
	if status(t, w, "F-3") != "Open" {
		t.Fatal("a rejected dispute should leave the finding open")
	}
}

func TestRetestSchedule(t *testing.T) {
	t.Parallel()
	w, _, _ := demo(t)
	now := at("2026-07-25T09:00:00Z")
	wantError(t, Schedule(w, "D-2-002", "2026-07-24", now), "in the past")
	wantError(t, Schedule(w, "D-2-002", "2026-08-01", now), "not covered")
	wantError(t, Schedule(w, "F-9", "2026-07-30", now), "no finding")

	s := load(t, w)
	f, _ := s.find("F-2")
	if got := s.retest(f, at("2026-07-31T00:00:00Z")); got != "Overdue since 2026-07-30" {
		t.Fatal(got)
	}
	payload, err := s.Auth.Prepare("revocation", "Synthetic stop", "", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Apply(engagement.Seal(demoKey("owner"), payload), now); err != nil {
		t.Fatal(err)
	}
	// Earlier results stay on record, but the pending retest lost its consent.
	s = load(t, w)
	f, _ = s.find("F-2")
	if got := s.retest(f, now); !strings.Contains(got, "authorization missing") {
		t.Fatal(got)
	}
	summary, err := s.BuyerSummary(now, false)
	if err != nil || !strings.Contains(summary, "Unresolved with a retest scheduled | 0 |") {
		t.Fatal("counted an unauthorized retest as scheduled")
	}
	wantError(t, ruling(t, w, "reviewer", "F-2", Closed, "2026-07-30", at("2026-07-30T12:00:00Z"), nil), "not covered")
}

func TestDeliveryRejections(t *testing.T) {
	t.Parallel()
	w, s, _ := demo(t)
	now := at("2026-07-25T09:00:00Z")
	base := s.Deliveries[0].Delivery
	report := []byte(strings.ReplaceAll(string(demoReport), `"F-`, `"G-`))
	send := func(signer string, body []byte, edit func(*Delivery)) error {
		d := base
		d.ID, d.ReportSHA256, d.SignedAt = "D-3", engagement.Digest(body), engagement.Stamp(now)
		if edit != nil {
			edit(&d)
		}
		_, err := Import(w, engagement.Seal(demoKey(signer), engagement.Canonical(&d)), body, now)
		return err
	}
	for _, c := range []struct {
		name, signer, want string
		body               []byte
		edit               func(*Delivery)
	}{
		{"first-party signature", "owner", "signature does not match", report, nil},
		{"swapped report", "reviewer", "does not match the signed delivery", report, func(d *Delivery) { d.ReportSHA256 = strings.Repeat("c", 64) }},
		{"tested before consent", "reviewer", "not covered", report, func(d *Delivery) { d.TestedFrom = "2026-06-08" }},
		{"tested outside the window", "reviewer", "not covered", report, func(d *Delivery) { d.TestedTo = "2026-06-30" }},
		{"target outside scope", "reviewer", "outside the scope the owner signed", report, func(d *Delivery) { d.Covered = []string{"T-9"} }},
		{"repeated delivery", "reviewer", "already imported", demoReport, nil},
		{"repeated finding ids", "reviewer", "already used", append([]byte("\n"), demoReport...), nil},
		{"no stated limits", "reviewer", "limitations: needs", report, func(d *Delivery) { d.Limitations = nil }},
		{"no method", "reviewer", "methodology", report, func(d *Delivery) { d.Methodology.Standard = "" }},
		{"other provider", "reviewer", "another provider", report, func(d *Delivery) { d.Provider = "Another Tester (fictional)" }},
		{"finding on an uncovered target", "reviewer", "target: must be", report, func(d *Delivery) { d.Covered = []string{"T-3"} }},
		{"unknown severity", "reviewer", "severity: must be", []byte(strings.Replace(string(report), `"high"`, `"severe"`, 1)), nil},
		{"missing evidence", "reviewer", "sha256", []byte(strings.Replace(string(report), strings.Repeat("1", 64), "", 1)), nil},
		{"credential in the text", "reviewer", "credential", []byte(strings.Replace(string(report), "Sign-out flow", "password: synthetic", 1)), nil},
		{"null findings", "reviewer", "use an empty list", []byte(`{"version":1,"engagement":"ENG-2026-001","provider":"Example Testing Cooperative (fictional)","findings":null}`), nil},
	} {
		t.Run(c.name, func(t *testing.T) { wantError(t, send(c.signer, c.body, c.edit), c.want) })
	}
	if got := load(t, w); len(got.Deliveries) != 2 || got.Len() != s.Len() {
		t.Fatal("a refused delivery changed the history")
	}
	if err := send("reviewer", report, nil); err != nil {
		t.Fatal(err)
	}
}

func TestSARIF(t *testing.T) {
	t.Parallel()
	d := &Delivery{ID: "D-1", Covered: []string{"T-1", "T-2"}, Format: FormatSARIF}
	run := func(results, extra string) string {
		return `{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"Tool","rules":[
			{"id":"A","properties":{"security-severity":"9.8"}},{"id":"B","defaultConfiguration":{"level":"note"}}]}}` + extra + `,"results":` + results + `}]}`
	}
	findings, notes, err := parseSARIF(d, []byte("\xef\xbb\xbf"+run(`[
		{"ruleId":"A","level":"note","message":{"text":"one\n\u202etwo"}},
		{"ruleId":"B/sub","message":{"text":"x"}},
		{"ruleId":"C","message":{"text":"api_key=synthetic"},"suppressions":[{"kind":"external"}]},
		{"ruleId":"C","level":"error","message":{"text":"x"}},
		{"ruleIndex":0,"rule":{"id":"EXT","index":0,"toolComponent":{"index":0}},"message":{"text":"x"}},
		{"ruleId":"A","kind":"open","message":{"text":"x"}},
		{"ruleId":"A","baselineState":"absent","message":{"text":"x"}}]`,
		`,"invocations":[{"executionSuccessful":false}]`)))
	if err != nil {
		t.Fatal(err)
	}
	var severities []string
	for _, f := range findings {
		severities = append(severities, f.Severity)
	}
	if !slices.Equal(severities, []string{"critical", "low", "unrated", "high", "unrated"}) {
		t.Fatal(severities)
	}
	if findings[0].Description != "one \uFFFDtwo" || findings[0].Target != "unassigned" ||
		findings[2].Description != "[withheld: resembles a credential]" || findings[2].ID != "D-1-003" {
		t.Fatal("text was not made inert")
	}
	if len(notes) != 5 {
		t.Fatalf("want a note for each loss, got %q", notes)
	}
	for name, bad := range map[string]string{
		"no results":     run("null", ""),
		"external":       run("[]", `,"externalPropertyFileReferences":{"results":[{"location":{"uri":"x"}}]}`),
		"first party":    strings.Replace(run("[]", ""), `"Tool"`, `"Ina local assessment"`, 1),
		"other version":  strings.Replace(run("[]", ""), "2.1.0", "2.0.0", 1),
		"no runs":        `{"version":"2.1.0","runs":[]}`,
		"not JSON":       "x",
		"wrong encoding": "\xff\xfe{",
	} {
		if _, _, err := parseSARIF(d, []byte(bad)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if FirstPartyTool("Inaccuracy finder") || !FirstPartyTool("ina-pentest") {
		t.Error("wrong first-party match")
	}
}

func TestEmptyWorkspaceIsUnknown(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "w")
	_, s, _ := demo(t)
	if err := engagement.Init(dir, s.Auth.Record, at("2026-06-01T09:00:00Z")); err != nil {
		t.Fatal(err)
	}
	w, err := engagement.OpenWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	empty := load(t, w)
	if _, err := empty.BuyerSummary(DemoTime, false); err != ErrNothing {
		t.Error("summarized an engagement without results")
	}
	if _, err := empty.Disclosure(DemoTime, false); err != ErrNothing {
		t.Error("disclosed an engagement without results")
	}
	if !strings.Contains(empty.List(DemoTime), "Results are unknown") {
		t.Error("an empty list does not say unknown")
	}
	if s.CheckTime(at("2026-07-22T00:00:00Z")) == nil {
		t.Error("described a time before the latest entry")
	}
}

func TestHistoryTamperingIsDetected(t *testing.T) {
	t.Parallel()
	w, _, dir := demo(t)
	path := filepath.Join(dir, history)
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	bad := strings.Replace(string(good), "API lead", "API boss", 1)
	if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(w); err == nil {
		t.Fatal("accepted an edited history")
	}
}

// An amendment is unsigned, so it must not decide what was authorized.
func TestAmendmentCannotWidenOrEraseSignedScope(t *testing.T) {
	t.Parallel()
	w, s, _ := demo(t)
	now := at("2026-07-25T09:00:00Z")
	changed := *s.Auth.Record
	extra := changed.Scope[0]
	extra.ID, extra.Target = "T-4", "new.tracking.example.test"
	changed.Scope = append([]engagement.Target{extra}, changed.Scope[1:]...) // Drops T-1.
	if err := w.Amend(&changed, now); err != nil {
		t.Fatal(err)
	}
	send := func(id, target string) error {
		body := []byte(strings.ReplaceAll(strings.ReplaceAll(string(demoReport), `"F-`, `"`+id+`-`), `"T-2"`, `"T-1"`))
		body = []byte(strings.ReplaceAll(string(body), `"T-1"`, `"`+target+`"`))
		d := s.Deliveries[0].Delivery
		d.ID, d.Covered = id, []string{target}
		d.ReportSHA256, d.SignedAt = engagement.Digest(body), engagement.Stamp(now)
		_, err := Import(w, engagement.Seal(demoKey("reviewer"), engagement.Canonical(&d)), body, now)
		return err
	}
	wantError(t, send("D-4", "T-4"), "outside the scope the owner signed")
	if err := send("D-5", "T-1"); err != nil {
		t.Fatalf("refused results for a target the owner did authorize: %v", err)
	}
	payload, err := load(t, w).Auth.Prepare("consent", "Synthetic retest", "2026-07-31", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Apply(engagement.Seal(demoKey("owner"), payload), now); err != nil {
		t.Fatal(err)
	}
	wantError(t, Schedule(w, "D-5-1", "2026-07-30", now), "for this target")
	if err := Schedule(w, "D-2-002", "2026-07-30", now); err != nil {
		t.Fatal(err)
	}
}
