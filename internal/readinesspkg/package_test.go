package readinesspkg

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ina.sh/ina/internal/readiness"
)

var now = time.Date(2026, 12, 25, 11, 0, 0, 0, time.UTC)

const recipient = "reviewer-001"
const expires = "2027-01-01"

func snapshot(t *testing.T) (string, []byte) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "review.zip")
	if err := Export(readiness.Demo, path, recipient, expires, now); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return path, data
}

func TestOfflineRoundTripAndHistory(t *testing.T) {
	path, data := snapshot(t)
	_, again := snapshot(t)
	if !bytes.Equal(data, again) {
		t.Fatal("unstable archive bytes")
	}
	if Export(readiness.Demo, path, recipient, expires, now) == nil {
		t.Fatal("replaced existing package")
	}
	end, _ := time.Parse(time.DateOnly, expires)
	for _, c := range []struct {
		alias string
		at    time.Time
		want  error
	}{
		{recipient, end.Add(-time.Nanosecond), nil},
		{"reviewer-002", now, errMismatch},
		{recipient, end, errExpired},
		{recipient, now.Add(-time.Second), errPackage},
	} {
		if err := Verify(path, c.alias, c.at); !errors.Is(err, c.want) {
			t.Fatalf("got %v want %v", err, c.want)
		}
	}
	history := path + ".access.jsonl"
	for file, want := range map[string]os.FileMode{path: 0o400, history: 0o600} {
		if info, err := os.Stat(file); err != nil || info.Mode().Perm() != want {
			t.Fatal("wrong file mode")
		}
	}
	log, err := os.ReadFile(history)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(bytes.TrimSpace(log), []byte("\n"))
	if len(lines) != 5 {
		t.Fatal("wrong event count")
	}
	for i, want := range []string{"export", "verify", "recipient-mismatch", "expired", "invalid"} {
		var row entry
		if json.Unmarshal(lines[i], &row) != nil || row.Event != want || row.SHA256 != digest(data) || row.Alias == "" || row.Time == "" {
			t.Error("wrong history entry", i)
		}
	}
	copyPath := filepath.Join(t.TempDir(), "copy.zip")
	if err := os.WriteFile(copyPath, data, 0o400); err != nil {
		t.Fatal(err)
	}
	if err := Verify(copyPath, recipient, now); err != nil {
		t.Fatal(err)
	}
}

func members(t *testing.T, data []byte) map[string]string {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, f := range archive.File {
		if f.Mode().Perm() != 0o400 {
			t.Fatal("unexpected member mode")
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		files[f.Name] = string(raw)
	}
	return files
}

func TestContentsAndRedaction(t *testing.T) {
	_, data := snapshot(t)
	files := members(t, data)
	var m manifest
	raw := []byte(files["manifest.json"])
	if json.Unmarshal(raw, &m) != nil || m.Recipient != recipient || m.Expires != expires || m.Access != "read-only" || len(m.Files) != 5 || len(files) != 7 {
		t.Fatal("wrong manifest")
	}
	if files["manifest.sha256"] != digest(raw)+"  manifest.json\n" {
		t.Fatal("manifest digest")
	}
	for name, want := range map[string][]string{
		"workbook.md":       {"saas", "database", "carve out", "customer · access", "IAM-03", "Item-001", "CC6.3"},
		"change-history.md": {"release", "Item-002", "2026-02-10"},
		"exceptions.md":     {"Item-002", "expired", "2026-02-17"},
		"populations.md":    {"Source Ref-", "partial sample", "no activity", "missed review", "Ref-006"},
		"evidence-index.md": {"Ref-006", "Item-003", "human confirmation missing", "outside the review period"},
	} {
		if m.Files[name] != digest([]byte(files[name])) || !strings.Contains(files[name], "First-party SOC 2 readiness only") {
			t.Error(name)
		}
		for _, marker := range want {
			if !strings.Contains(files[name], marker) {
				t.Errorf("%s missing %s", name, marker)
			}
		}
	}
	for _, s := range []string{"Parcel", "Example", "Platform lead", "Tracking API", "HR-JAN", "MERGES", "INC-007", "AR-1", "Emergency release", "contact lists", "Production database", "Access control policy", "release checklist", "EX-01", "protected branches.", "Private package lookup"} {
		if bytes.Contains(data, []byte(s)) {
			t.Errorf("raw worksheet field present: %s", s)
		}
	}
}

// Rewrite a ZIP with valid ZIP CRCs, leaving the original readiness checksums.
func rewrite(t *testing.T, data []byte, edit func(map[string]string)) []byte {
	t.Helper()
	files := members(t, data)
	edit(files)
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	names := append([]string{}, documents...)
	names = append(names, "manifest.json", "manifest.sha256")
	for _, name := range names {
		h := &zip.FileHeader{Name: name, Method: zip.Store, ModifiedDate: 33}
		h.SetMode(0o400)
		item, err := w.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(item, files[name]); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestTamper(t *testing.T) {
	_, data := snapshot(t)
	if got := rewrite(t, data, func(map[string]string) {}); !bytes.Equal(got, data) {
		t.Fatal("invalid fixture")
	}
	for name, edit := range map[string]func(map[string]string){
		"document": func(f map[string]string) { f["workbook.md"] += "extra" },
		"expiry": func(f map[string]string) {
			f["manifest.json"] = strings.Replace(f["manifest.json"], expires, "2099-01-01", 1)
		},
		"recipient": func(f map[string]string) {
			f["manifest.json"] = strings.Replace(f["manifest.json"], recipient, "reviewer-002", 1)
		},
		"manifest digest": func(f map[string]string) { f["manifest.sha256"] = "bad" },
	} {
		if err := check(rewrite(t, data, edit), recipient, now); !errors.Is(err, errPackage) {
			t.Error("accepted", name)
		}
	}
	for _, bad := range [][]byte{data[:50], append(data, 0), bytes.ReplaceAll(data, []byte("workbook.md"), []byte("../other.md"))} {
		if check(bad, recipient, now) == nil {
			t.Fatal("accepted invalid archive")
		}
	}
}

func TestNoEchoAndHistorySafety(t *testing.T) {
	path := filepath.Join(t.TempDir(), "review.zip")
	for _, pair := range [][2]string{{"private-marker", expires}, {recipient, "2026-12-25"}, {recipient, "private-marker"}} {
		if err := Export(readiness.Demo, path, pair[0], pair[1], now); err == nil || strings.Contains(err.Error(), "private-marker") {
			t.Fatal("accepted or echoed invalid arguments")
		}
	}
	target := path + ".unrelated"
	if err := os.WriteFile(target, []byte("unrelated"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path+".access.jsonl"); err != nil {
		t.Fatal(err)
	}
	if err := Export(readiness.Demo, path, recipient, expires, now); !errors.Is(err, errHistory) {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("left an unlogged export")
	}
	if body, _ := os.ReadFile(target); string(body) != "unrelated" {
		t.Fatal("changed unrelated file")
	}
	if _, err := openHistory(target); err == nil {
		t.Error("accepted unrelated file")
	}
}
