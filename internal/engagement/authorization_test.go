package engagement

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func testKey(name string) ed25519.PrivateKey {
	seed := sha256.Sum256([]byte("synthetic test " + name))
	return ed25519.NewKeyFromSeed(seed[:])
}

func stamp(t *testing.T, s string) time.Time {
	t.Helper()
	at, ok := ParseStamp(s)
	if !ok {
		t.Fatal("bad test time")
	}
	return at
}

const (
	created   = "2026-06-01T09:00:00Z"
	contacted = "2026-06-02T09:00:00Z"
	consented = "2026-06-02T10:00:00Z"
)

func recordJSON(t *testing.T) map[string]any {
	t.Helper()
	var r map[string]any
	if err := json.Unmarshal(Starter, &r); err != nil {
		t.Fatal(err)
	}
	set(t, r, "owner.public_key", EncodeKey(testKey("owner").Public().(ed25519.PublicKey)))
	set(t, r, "provider.public_key", EncodeKey(testKey("provider").Public().(ed25519.PublicKey)))
	return r
}

func set(t *testing.T, doc any, path string, value any) {
	t.Helper()
	name, rest, more := strings.Cut(path, ".")
	switch at := doc.(type) {
	case map[string]any:
		if !more {
			if value == nil {
				delete(at, name)
			} else {
				at[name] = value
			}
			return
		}
		set(t, at[name], rest, value)
	case []any:
		i, err := strconv.Atoi(name)
		if err != nil || i >= len(at) {
			t.Fatal("bad fixture path")
		}
		if !more {
			at[i] = value
			return
		}
		set(t, at[i], rest, value)
	default:
		t.Fatal("bad fixture path")
	}
}

func parse(t *testing.T, doc map[string]any, when string) (*Record, error) {
	t.Helper()
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return ParseRecord(data, stamp(t, when))
}

func workspace(t *testing.T) (*Workspace, *Record) {
	t.Helper()
	r, err := parse(t, recordJSON(t), created)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "workspace")
	if err := Init(dir, r, stamp(t, created)); err != nil {
		t.Fatal(err)
	}
	w, err := OpenWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(w.Close)
	return w, r
}

func approval(t *testing.T, w *Workspace, kind, expires, when string) Envelope {
	t.Helper()
	s, err := w.Load()
	if err != nil {
		t.Fatal(err)
	}
	payload, err := s.Prepare(kind, "Synthetic approval", expires, stamp(t, when))
	if err != nil {
		t.Fatal(err)
	}
	return Seal(testKey("owner"), payload)
}

func apply(t *testing.T, w *Workspace, signed Envelope, when string) {
	t.Helper()
	if _, err := w.Apply(signed, stamp(t, when)); err != nil {
		t.Fatal(err)
	}
}

func refuse(t *testing.T, w *Workspace, signed Envelope, when, want string) {
	t.Helper()
	before, _ := os.ReadFile(filepath.Join(w.dir, history))
	_, err := w.Apply(signed, stamp(t, when))
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got %v, want %q", err, want)
	}
	after, _ := os.ReadFile(filepath.Join(w.dir, history))
	if !bytes.Equal(before, after) {
		t.Fatal("a refused approval changed the history")
	}
}

func consent(t *testing.T, w *Workspace) (contact, agreed Envelope) {
	t.Helper()
	contact = approval(t, w, "contact", "2026-08-15", contacted)
	apply(t, w, contact, contacted)
	agreed = approval(t, w, "consent", "2026-07-31", consented)
	apply(t, w, agreed, consented)
	return contact, agreed
}

func authorized(t *testing.T, w *Workspace, when string) (bool, string) {
	t.Helper()
	s, err := w.Load()
	if err != nil {
		t.Fatal(err)
	}
	return s.Testing(stamp(t, when))
}

func TestRecordRejections(t *testing.T) {
	t.Parallel()
	var cases []struct {
		Name, Error string
		Set         map[string]any
	}
	data, err := os.ReadFile("testdata/record-rejections.json")
	if err != nil || json.Unmarshal(data, &cases) != nil || len(cases) == 0 {
		t.Fatal("could not read fixtures")
	}
	if _, err := parse(t, recordJSON(t), created); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			doc := recordJSON(t)
			for path, value := range c.Set {
				set(t, doc, path, value)
			}
			if _, err := parse(t, doc, created); err == nil || !strings.Contains(err.Error(), c.Error) {
				t.Fatalf("got %v, want %q", err, c.Error)
			}
		})
	}
	for _, raw := range []string{`{"version":1,"Version":1}`, `{"ſcope":[],"scope":[]}`, `{} {}`, `[]`, `{`} {
		if _, err := ParseRecord([]byte(raw), stamp(t, created)); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	if _, err := ParseRecord(Starter, stamp(t, created)); err == nil {
		t.Error("the unedited starter was accepted")
	}
}

func TestApprovalRejections(t *testing.T) {
	t.Parallel()
	var cases []struct {
		Name, Kind, Signer, Error string
		SkipContact               bool `json:"skip_contact"`
		Tamper                    bool
		Set                       map[string]any
	}
	data, err := os.ReadFile("testdata/approval-rejections.json")
	if err != nil || json.Unmarshal(data, &cases) != nil || len(cases) == 0 {
		t.Fatal("could not read fixtures")
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			w, _ := workspace(t)
			if c.Kind == "consent" && !c.SkipContact {
				apply(t, w, approval(t, w, "contact", "2026-08-15", contacted), contacted)
			}
			var doc map[string]any
			payload := approval(t, w, c.Kind, "2026-07-31", consented).Payload
			if json.Unmarshal(payload, &doc) != nil {
				t.Fatal("bad payload")
			}
			for path, value := range c.Set {
				set(t, doc, path, value)
			}
			edited, _ := json.Marshal(doc)
			if _, undocumented := doc["unlimited"]; !undocumented {
				// Restore canonical field order after the generic edit.
				var st Statement
				if json.Unmarshal(edited, &st) != nil {
					t.Fatal("bad edit")
				}
				edited = canonical(&st)
			}
			signer := c.Signer
			if signer == "" {
				signer = "owner"
			}
			signed := Seal(testKey(signer), edited)
			if c.Tamper {
				signed.Payload = bytes.Replace(signed.Payload, []byte("Synthetic approval"), []byte("Synthetic approvaL"), 1)
			}
			refuse(t, w, signed, consented, c.Error)
		})
	}
}

func TestAuthorizationLifecycle(t *testing.T) {
	t.Parallel()
	w, r := workspace(t)
	if ok, _ := authorized(t, w, created); ok {
		t.Fatal("authorized without consent")
	}
	s, _ := w.Load()
	if _, err := s.Brief(stamp(t, created)); err == nil {
		t.Fatal("brief prepared before contact approval")
	}
	contact, agreed := consent(t, w)
	for when, want := range map[string]bool{
		"2026-06-14T23:59:59Z": false, "2026-06-15T00:00:00Z": true,
		"2026-06-26T23:59:59Z": true, "2026-06-27T00:00:00Z": false,
		"2026-07-20T00:00:00Z": true, "2026-07-31T23:59:59Z": true,
		"2026-08-01T00:00:00Z": false,
	} {
		if got, why := authorized(t, w, when); got != want {
			t.Errorf("%s: %v (%s)", when, got, why)
		}
	}

	// An amendment ends consent, and the old consent cannot be replayed even
	// after the original terms return.
	changed := *r
	changed.Restrictions = nil
	changed.Exclusions = append([]string{"Payment sandbox"}, r.Exclusions...)
	if err := w.Amend(&changed, stamp(t, "2026-06-16T09:00:00Z")); err != nil {
		t.Fatal(err)
	}
	if ok, why := authorized(t, w, "2026-06-16T10:00:00Z"); ok || !strings.Contains(why, "amended") {
		t.Fatal("consent survived an amendment")
	}
	refuse(t, w, agreed, "2026-06-16T10:00:00Z", "scope or terms differ")
	if err := w.Amend(r, stamp(t, "2026-06-16T11:00:00Z")); err != nil {
		t.Fatal(err)
	}
	refuse(t, w, agreed, "2026-06-16T12:00:00Z", "before the record in force")
	if err := w.Amend(r, stamp(t, "2026-06-16T12:00:00Z")); err == nil {
		t.Fatal("recorded an empty amendment")
	}
	apply(t, w, approval(t, w, "consent", "2026-07-31", "2026-06-17T09:00:00Z"), "2026-06-17T09:00:00Z")

	// Revocation ends contact and consent, and neither old approval works again.
	apply(t, w, approval(t, w, "revocation", "", "2026-06-18T09:00:00Z"), "2026-06-18T10:00:00Z")
	if ok, why := authorized(t, w, "2026-06-18T10:00:00Z"); ok || !strings.Contains(why, "revoked") {
		t.Fatal("consent survived revocation")
	}
	refuse(t, w, contact, "2026-06-18T11:00:00Z", "revoked approval")
	refuse(t, w, approval(t, w, "consent", "2026-07-31", "2026-06-18T11:00:00Z"), "2026-06-18T11:00:00Z", "incomplete approval")
	s, _ = w.Load()
	if ok, _ := s.Contact(stamp(t, "2026-06-18T11:00:00Z")); ok {
		t.Fatal("contact approval survived revocation")
	}
	if !s.Covered("2026-06-15", "2026-06-15") || !s.Covered("2026-06-17", "2026-06-17") ||
		s.Covered("2026-06-15", "2026-06-17") || s.Covered("2026-06-18", "2026-06-18") ||
		s.Covered("2026-06-01", "2026-06-15") || s.Covered("2026-06-17", "2026-06-15") {
		t.Fatal("wrong authorized days")
	}
	if len(s.Entries) != 7 {
		t.Fatalf("history has %d entries", len(s.Entries))
	}
	past, err := s.At(s.Heads[2])
	if err != nil || !past.Covered("2026-06-15", "2026-06-20") {
		t.Fatal("earlier state was not preserved")
	}
}

func TestAmendmentCannotReplaceParties(t *testing.T) {
	t.Parallel()
	w, r := workspace(t)
	for _, change := range []func(*Record){
		func(r *Record) { r.ID = "ENG-2026-002" },
		func(r *Record) { r.Owner.PublicKey = EncodeKey(testKey("stranger").Public().(ed25519.PublicKey)) },
		func(r *Record) { r.Provider.PublicKey = EncodeKey(testKey("stranger").Public().(ed25519.PublicKey)) },
		func(r *Record) { r.Provider.Organization = "Another Tester (fictional)" },
	} {
		changed := *r
		change(&changed)
		if err := w.Amend(&changed, stamp(t, contacted)); err == nil {
			t.Error("an amendment replaced a party")
		}
	}
	if err := w.Amend(r, stamp(t, "2026-05-31T00:00:00Z")); err == nil {
		t.Error("accepted a clock before the last entry")
	}
}

func TestHistoryDetectsChanges(t *testing.T) {
	t.Parallel()
	w, _ := workspace(t)
	consent(t, w)
	path := filepath.Join(w.dir, history)
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitAfter(good, []byte("\n"))
	for name, bad := range map[string][]byte{
		"edited":     bytes.Replace(good, []byte("Parcel tracking"), []byte("Parcel tracker_"), 1),
		"removed":    bytes.Join([][]byte{lines[0], lines[2]}, nil),
		"reordered":  bytes.Join([][]byte{lines[0], lines[2], lines[1]}, nil),
		"torn":       good[:len(good)-2],
		"unfinished": good[:len(good)-1],
		"blank":      append(bytes.Clone(good), '\n'),
		"emptied":    {},
	} {
		if err := os.WriteFile(path, bad, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Load(); err == nil {
			t.Errorf("%s history was accepted", name)
		}
	}

	// Recomputing the chain does not help without the owner's key.
	var first, forged Entry
	if json.Unmarshal(lines[0], &first) != nil {
		t.Fatal("bad entry")
	}
	forged, _ = NewEntry([]Entry{first}, []string{Digest(bytes.TrimSpace(lines[0]))}, "contact", "",
		Seal(testKey("stranger"), []byte(`{}`)), stamp(t, contacted))
	os.WriteFile(path, append(bytes.Clone(lines[0]), append(canonical(forged), '\n')...), 0o600)
	if _, err := w.Load(); err == nil || !strings.Contains(err.Error(), "signature") {
		t.Fatal("accepted a forged approval")
	}
}

func TestWorkspaceStaysPrivate(t *testing.T) {
	t.Parallel()
	w, r := workspace(t)
	if info, err := os.Stat(filepath.Join(w.dir, history)); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal("history is not owner-only")
	}
	if err := Init(w.dir, r, stamp(t, created)); err == nil {
		t.Error("replaced a workspace")
	}
	checkout := t.TempDir()
	if err := os.Mkdir(filepath.Join(checkout, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := Init(filepath.Join(checkout, "w"), r, stamp(t, created)); err == nil {
		t.Error("created a workspace in a Git checkout")
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(w.dir, link); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenWorkspace(link); err == nil {
		t.Error("followed a link")
	}
	if err := os.Chmod(w.dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenWorkspace(w.dir); err == nil {
		t.Error("opened a shared workspace")
	}
}

func TestBriefEscapesRecordText(t *testing.T) {
	t.Parallel()
	w, r := workspace(t)
	changed := *r
	changed.Service = "Tracker <b>|[x](y)"
	if err := w.Amend(&changed, stamp(t, created)); err != nil {
		t.Fatal(err)
	}
	consent(t, w)
	s, _ := w.Load()
	text, err := s.Brief(stamp(t, consented))
	if err != nil || !strings.Contains(text, `Tracker \<b\>\|\[x\](y)`) ||
		!strings.Contains(text, "No testing is authorized at this time") {
		t.Fatal("brief is not inert or overstates permission")
	}
}
