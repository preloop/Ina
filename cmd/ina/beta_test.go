package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func putFile(t *testing.T, path, text string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCIGateAndCompare(t *testing.T) {
	setup(t)
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "frontend"), 0700); err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(root, "frontend", "uv.lock"), "# synthetic dependency record\n")
	putFile(t, filepath.Join(root, ".gitlab-ci.yml"), "checks:\n  stage: test\n")
	ciRecord := filepath.Join(root, "ina-ci.txt")
	putFile(t, ciRecord, "checks-configured\npass\n")
	putFile(t, filepath.Join(root, "ina-provenance.txt"), "revision "+strings.Repeat("a", 40)+"\nartifact-sha256 "+strings.Repeat("b", 64)+"\n")
	policy := putFile(t, filepath.Join(root, "SECURITY.md"), "synthetic policy marker\n")
	destination := t.TempDir()
	traffic := new(capture)
	var output bytes.Buffer

	runCI := func(want int, need string) string {
		t.Helper()
		output.Reset()
		parent := t.TempDir()
		if got := execute([]string{"ci", root, "--out", parent}, nil, &output, traffic); got != want ||
			!strings.Contains(output.String(), need) || !strings.Contains(output.String(), "Outbound: none.") {
			t.Fatalf("ci exit %d, want %d\n%s", got, want, output.String())
		}
		files, err := filepath.Glob(filepath.Join(parent, "ina-*", "project-1", "manifest.json"))
		if err != nil || len(files) != 1 {
			t.Fatalf("missing CI manifest: %v %v", files, err)
		}
		return files[0]
	}

	before := runCI(0, "Next (restore)")
	putFile(t, policy, "synthetic policy marker changed\n")
	updated := runCI(0, "CI exit 0")
	if err := os.Remove(ciRecord); err != nil {
		t.Fatal(err)
	}
	unknown := runCI(6, "BLOCKED: ci: unknown")
	putFile(t, ciRecord, "checks-configured\npass\nfail\n")
	failed := runCI(1, "BLOCKED: ci: fail")
	if err := os.Symlink("poetry.lock", filepath.Join(root, "SECURITY.md.link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, "SECURITY.md.link"), policy); err != nil {
		t.Fatal(err)
	}
	incomplete := runCI(3, "BLOCKED: incomplete evaluation")
	for _, tc := range []struct {
		after string
		want  int
		need  string
	}{
		{before, 0, "0 changed, 0 regressed"},
		{updated, 0, "policy: evidence changed"},
		{unknown, 1, "ci: pass -> unknown | evidence changed | regression"},
		{failed, 1, "ci: pass -> fail"},
		{incomplete, 3, "Incomplete inventory"},
	} {
		output.Reset()
		if got := execute([]string{"compare", before, tc.after}, nil, &output, traffic); got != tc.want ||
			!strings.Contains(output.String(), tc.need) || strings.Contains(output.String(), "synthetic policy marker") {
			t.Fatalf("compare exit %d, want %d\n%s", got, tc.want, output.String())
		}
	}
	for _, args := range [][]string{
		{"ci", root, root}, {"ci", root, "--agent", "none"}, {"ci", root, "--plan"},
		{"ci", root, "--refresh", "https://example.invalid/manifest"}, {"ci", root, "--export-review"},
	} {
		if got := execute(args, nil, &output, traffic); got != 2 {
			t.Fatalf("%v returned %d", args, got)
		}
	}
	if got := execute([]string{"ci", root, "--out", filepath.Join(destination, "missing")}, nil, &output, traffic); got != 2 {
		t.Fatalf("missing output parent returned %d", got)
	}
	if len(traffic.requests) != 0 {
		t.Fatal("offline commands made a request")
	}
}

func TestCompareInputValidation(t *testing.T) {
	before := "../../docs/examples/project-1/manifest.json"
	data, err := os.ReadFile(before)
	if err != nil {
		t.Fatal(err)
	}
	digest := "62b9cda2266dc0c2566299c2691177b82b5fa6498123a0523fcfeb5f5a1dc403"
	for _, tc := range []struct {
		name, input string
		want        int
	}{
		{"different pack", strings.Replace(string(data), digest, strings.Repeat("f", 64), 1), 3},
		{"bad digest", strings.Replace(string(data), digest, "bogus", 1), 2},
		{"different scope", strings.Replace(string(data), "project-1 /", "project-2 /", 1), 3},
		{"missing completion", strings.Replace(string(data), `"Complete": true,`, "", 1), 2},
		{"duplicate completion", strings.Replace(string(data), `"Complete": true,`, `"complete": false, "Complete": true,`, 1), 2},
		{"duplicate control", strings.Replace(string(data), `"ID": "ci"`, `"ID": "lock"`, 1), 2},
		{"terminal escape", strings.Replace(string(data), `"Status": "pass"`, `"Status": "\u001b[33m"`, 1), 2},
		{"trailing data", string(data) + "{}", 2},
		{"oversized", string(data) + strings.Repeat(" ", 256<<10), 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := putFile(t, filepath.Join(t.TempDir(), "manifest.json"), tc.input)
			var output bytes.Buffer
			if got := run([]string{"compare", before, path}, nil, &output); got != tc.want || strings.Contains(output.String(), "\x1b") {
				t.Fatalf("exit %d, want %d\n%s", got, tc.want, output.String())
			}
		})
	}
}

func TestVerifyHostedReceipt(t *testing.T) {
	dir := t.TempDir()
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	formatKey := func(key ed25519.PublicKey) string {
		t.Helper()
		der, err := x509.MarshalPKIXPublicKey(key)
		if err != nil {
			t.Fatal(err)
		}
		return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
	}
	key := putFile(t, filepath.Join(dir, "public-key.pem"), formatKey(public))
	otherPublic, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	wrongKey := putFile(t, filepath.Join(dir, "wrong-key.pem"), formatKey(otherPublic))
	badKey := putFile(t, filepath.Join(dir, "extra-key.pem"), formatKey(public)+formatKey(otherPublic))

	payload := []byte("{\n" + `"repo":"example/project","revision":"` + strings.Repeat("a", 40) +
		`","branch":"main","checked":"2026-12-11T12:00:00Z","url":"https://github.com/example/project","checks":[` +
		`{"id":"ci","status":"fail","detail":"synthetic private marker"},{"id":"release","status":"unknown"}]}`)
	makeReceipt := func(content, signature []byte) string {
		t.Helper()
		data, err := json.Marshal(struct {
			Algorithm string `json:"algorithm"`
			Payload   []byte `json:"payload"`
			Signature []byte `json:"signature"`
		}{"Ed25519", content, signature})
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	signature := ed25519.Sign(private, payload)
	valid := makeReceipt(payload, signature)
	invalidPayload := bytes.Replace(payload, []byte(`"id":"release"`), []byte(`"id":"ci"`), 1)
	for _, tc := range []struct {
		name, receipt, key string
		want               int
	}{
		{"valid original bytes", valid, key, 0},
		{"wrong key", valid, wrongKey, 1},
		{"multiple keys", valid, badKey, 2},
		{"tampered", makeReceipt(bytes.Replace(payload, []byte("fail"), []byte("pass"), 1), signature), key, 1},
		{"unsupported algorithm", strings.Replace(valid, `"Ed25519"`, `"none"`, 1), key, 2},
		{"duplicate algorithm", strings.Replace(valid, `"algorithm":`, `"Algorithm":"none","algorithm":`, 1), key, 2},
		{"invalid base64", strings.Replace(valid, `"payload":"`, `"payload":"!`, 1), key, 2},
		{"bad signature length", makeReceipt(payload, signature[:63]), key, 2},
		{"oversized payload", makeReceipt(bytes.Repeat([]byte(" "), maxReceiptPayload+1), signature), key, 2},
		{"signed duplicate check", makeReceipt(invalidPayload, ed25519.Sign(private, invalidPayload)), key, 2},
		{"trailing document", valid + "{}", key, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := putFile(t, filepath.Join(t.TempDir(), "receipt.json"), tc.receipt)
			var output bytes.Buffer
			traffic := new(capture)
			if got := execute([]string{"verify", file, tc.key}, nil, &output, traffic); got != tc.want ||
				len(traffic.requests) != 0 || strings.Contains(output.String(), "synthetic private marker") {
				t.Fatalf("exit %d, want %d\n%s", got, tc.want, output.String())
			}
			if tc.want == 0 && !strings.Contains(output.String(), "pass 0 | fail 1 | unknown 1") {
				t.Fatal(output.String())
			}
		})
	}
}

func TestOfflineInputsRejectSpecialFiles(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "fifo")
	if err := syscall.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "symlink")
	if err := os.Symlink("../../docs/examples/project-1/manifest.json", link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{fifo, link, dir} {
		if _, err := readInput(path, 256<<10); err == nil {
			t.Fatalf("accepted %s", path)
		}
	}
}

func TestBetaHelp(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"ci", "--help"}, {"compare", "--help"}, {"verify", "--help"}} {
		var output bytes.Buffer
		if run(args, nil, &output) != 0 ||
			!strings.Contains(output.String(), "0.1.0-beta") ||
			!strings.Contains(output.String(), "https://ina.sh/share") ||
			!strings.Contains(output.String(), "badge.svg") {
			t.Fatal(output.String())
		}
	}
	var output bytes.Buffer
	if run([]string{"--version"}, nil, &output) != 0 || output.String() != "ina 0.1.0-beta\n" {
		t.Fatal(output.String())
	}
}
