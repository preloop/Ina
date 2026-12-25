package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ina.sh/ina/internal/engagement"
)

// The command flow uses the real clock, so windows are relative to today.
func TestEngagementCommandFlow(t *testing.T) {
	dir := t.TempDir()
	file := func(name string) string { return filepath.Join(dir, name) }
	put := func(name string, value any) string {
		data, err := json.Marshal(value)
		if err != nil || os.WriteFile(file(name), data, 0o600) != nil {
			t.Fatal("could not write input")
		}
		return file(name)
	}
	ina := func(want int, args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if got := run(append([]string{"engagement"}, args...), nil, &out); got != want {
			t.Fatalf("%v: exit %d, want %d\n%s", args[:1], got, want, out.String())
		}
		return out.String()
	}
	public := map[string]string{}
	for _, party := range []string{"owner", "reviewer"} {
		seed := sha256.Sum256([]byte("synthetic command test " + party))
		key := ed25519.NewKeyFromSeed(seed[:])
		public[party] = engagement.EncodeKey(key.Public().(ed25519.PublicKey))
		der, err := x509.MarshalPKCS8PrivateKey(key)
		if err != nil {
			t.Fatal(err)
		}
		block := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
		if err := os.WriteFile(file(party+".pem"), block, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	date := func(days int) string { return now.AddDate(0, 0, days).Format("2006-01-02") }
	var r engagement.Record
	if err := json.Unmarshal([]byte(ina(0, "starter")), &r); err != nil {
		t.Fatal(err)
	}
	r.Owner.PublicKey, r.Provider.PublicKey = public["owner"], public["reviewer"]
	r.Owner.Verification.VerifiedOn, r.Provider.Qualification.On = date(-9), date(-9)
	r.Provider.Independence.AssessedOn, r.LegalReview.On, r.Oversight.On = date(-9), date(-9), date(-9)
	// Two extra days keep the test valid if it runs across midnight.
	r.Window, r.RetestWindow = engagement.Window{Start: date(0), End: date(2)}, nil
	r.Handling.DeleteBy = date(30)
	record, work := put("record.json", r), file("work")

	ina(0, "init", "-record", record, "-dir", work)
	if !strings.Contains(ina(3, "status", "-dir", work), "Testing authorized: no") {
		t.Fatal("status overstates authority")
	}
	ina(1, "brief", "-dir", work, "-out", file("early.md"))
	for _, kind := range []string{"contact", "consent"} {
		ina(0, "prepare", kind, "-dir", work, "-expires", date(2), "-reason", "Synthetic", "-out", file(kind+".json"))
		ina(1, "apply", "-dir", work, "-in", file(kind+".json"))
		preview := ina(0, "sign", "-in", file(kind+".json"), "-key", file("owner.pem"), "-out", file(kind+".signed"))
		if !strings.Contains(preview, "Nothing was signed") {
			t.Fatal("signing did not preview")
		}
		if _, err := os.Lstat(file(kind + ".signed")); err == nil {
			t.Fatal("preview wrote a signature")
		}
		ina(0, "sign", "-in", file(kind+".json"), "-key", file("owner.pem"), "-out", file(kind+".signed"), "-confirm")
		ina(0, "apply", "-dir", work, "-in", file(kind+".signed"))
	}
	ina(0, "status", "-dir", work)
	ina(0, "brief", "-dir", work, "-out", file("brief.md"))

	report := put("report.json", map[string]any{"version": 1, "engagement": r.ID,
		"provider": r.Provider.Organization, "findings": []any{map[string]any{
			"id": "F-1", "title": "Synthetic title", "severity": "high", "target": "T-1", "description": "Synthetic",
			"evidence": []any{map[string]string{"label": "EV-1", "sha256": strings.Repeat("1", 64)}}}}})
	meta := put("meta.json", map[string]any{"id": "D-1", "engagement": r.ID,
		"provider": r.Provider.Organization, "reviewer": r.Provider.Reviewer, "format": "ina-findings-v1",
		"methodology": map[string]string{"standard": "OWASP WSTG 4.2", "summary": "Synthetic"},
		"tested_from": date(0), "tested_to": date(0), "covered": []string{"T-1"}, "limitations": []string{"Synthetic only"}})
	ina(0, "findings", "delivery", "-meta", meta, "-report", report, "-out", file("delivery.json"))
	ina(0, "sign", "-in", file("delivery.json"), "-key", file("reviewer.pem"), "-out", file("delivery.signed"), "-confirm")
	ina(0, "findings", "import", "-dir", work, "-in", file("delivery.signed"), "-report", report)
	ina(0, "findings", "assign", "-dir", work, "-finding", "F-1", "-owner", "API lead", "-due", date(2))
	ina(0, "findings", "dispute", "-dir", work, "-finding", "F-1", "-reason", "Synthetic objection")
	ina(0, "findings", "retest", "-dir", work, "-finding", "F-1", "-date", date(1))
	ina(0, "findings", "decision", "-dir", work, "-finding", "F-1", "-outcome", "closed", "-retested", date(0),
		"-evidence", "RT-1="+strings.Repeat("2", 64), "-reason", "Synthetic", "-out", file("decision.json"))
	// The owner cannot close the finding by signing the prepared decision.
	ina(0, "sign", "-in", file("decision.json"), "-key", file("owner.pem"), "-out", file("owner.signed"), "-confirm")
	if !strings.Contains(ina(1, "findings", "apply", "-dir", work, "-in", file("owner.signed")), "signature does not match") {
		t.Fatal("wrong refusal")
	}
	ina(0, "sign", "-in", file("decision.json"), "-key", file("reviewer.pem"), "-out", file("decision.signed"), "-confirm")
	ina(0, "findings", "apply", "-dir", work, "-in", file("decision.signed"))
	if list := ina(0, "findings", "list", "-dir", work); !strings.Contains(list, "Closed | high") {
		t.Fatal(list)
	}
	ina(0, "findings", "disclosure", "-dir", work, "-out", file("disclosure.md"))
	ina(0, "findings", "buyer", "-dir", work, "-out", file("buyer.md"))
	ina(1, "findings", "buyer", "-dir", work, "-out", file("buyer.md"))
	for _, name := range []string{"disclosure.md", "buyer.md"} {
		data, err := os.ReadFile(file(name))
		if err != nil || bytes.Contains(data, []byte("Synthetic")) {
			t.Fatal("shared document carries private text")
		}
	}

	ina(0, "prepare", "revocation", "-dir", work, "-reason", "Synthetic stop", "-out", file("revoke.json"))
	ina(0, "sign", "-in", file("revoke.json"), "-key", file("owner.pem"), "-out", file("revoke.signed"), "-confirm")
	ina(0, "apply", "-dir", work, "-in", file("revoke.signed"))
	if !strings.Contains(ina(3, "status", "-dir", work), "consent was revoked") {
		t.Fatal("status misses the revocation")
	}
	if !strings.Contains(ina(0, "history", "-dir", work), "revocation") {
		t.Fatal("history misses the revocation")
	}

	if err := os.Chmod(file("owner.pem"), 0o644); err != nil {
		t.Fatal(err)
	}
	ina(1, "sign", "-in", file("revoke.json"), "-key", file("owner.pem"), "-out", file("x"), "-confirm")
}

func TestEngagementArgumentsAreNotEchoed(t *testing.T) {
	const private = "private-location"
	for _, c := range []struct {
		want int
		args string
	}{
		{2, "unknown " + private}, {2, "starter " + private}, {2, "init -dir " + private},
		{2, "status -dir a -dir " + private}, {2, "status -dir a -as-of " + private},
		{2, "prepare " + private}, {2, "findings"}, {2, "findings " + private},
		{2, "findings assign -dir " + private}, {2, "sign -in"},
		{1, "status -dir " + private}, {1, "apply -dir a -in " + private},
		{1, "init -dir a -record " + private}, {1, "findings list -dir " + private},
	} {
		var out bytes.Buffer
		got := run(append([]string{"engagement"}, strings.Fields(c.args)...), nil, &out)
		if got != c.want || strings.Contains(out.String(), private) {
			t.Errorf("%q: exit %d", c.args, got)
		}
	}
	var out bytes.Buffer
	if run([]string{"engagement", "findings", "--help"}, nil, &out) != 0 {
		t.Error("no findings help")
	}
}
