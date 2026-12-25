package assurance

import (
	"bytes"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sampleRun = `{
  "public": true,
  "repo": "preloop/preloop",
  "sha": "0123456789abcdef0123456789abcdef01234567",
  "checked_at": "2026-01-02T03:04:05.123+01:00",
  "steps": [
    {"name": "<fixture>", "command": "printf '<synthetic>'", "status": "passed", "output": "first\n  <script>fixture</script>\nlast\n"},
    {"name": "Second check", "command": "fixture fail", "status": "failed", "output": "second \ud83d\udcc4 \\udfff"},
    {"name": "Third check", "command": "fixture skip", "status": "unknown", "output": ""}
  ],
  "findings": ["Finding <one>", "Finding two"],
  "limitations": ["Limit <one>", "Limit two"]
}
 `

func TestPublish(t *testing.T) {
	public, input, out, key := paths(t, sampleRun)
	if err := os.MkdirAll(out, 0700); err != nil {
		t.Fatal(err)
	}
	if err := Publish(input, out, key, true); err != nil {
		t.Fatal(err)
	}
	payload := read(t, out, "run.json")
	sig := read(t, out, "run.sig")
	if !bytes.Equal(payload, []byte(sampleRun)) || len(sig) != ed25519.SignatureSize || !ed25519.Verify(public, payload, sig) {
		t.Fatal("original payload or raw signature differs")
	}
	css := read(t, out, "assurance.css")
	html := string(read(t, out, "index.html"))
	questions := string(read(t, out, "questions.html"))
	if !strings.Contains(html, `href="questions.html"`) || !strings.Contains(questions, `href="questions.css"`) || strings.Contains(questions, "unsafe-inline") || strings.Contains(questions, "<script>") || !strings.Contains(questions, "&lt;fixture&gt;") {
		t.Fatal("buyer report must link its stylesheet and escape the output")
	}
	if strings.Count(html, "<details>") != 3 || !strings.Contains(html, `id="findings"`) ||
		strings.Index(html, `id="findings"`) >= strings.Index(html, `id="steps"`) {
		t.Fatal("expected findings before three collapsible transcripts")
	}
	for _, fragment := range []string{
		`href="assurance.css"`, `href="/"`, "/downloads/public.pem",
		"https://github.com/preloop/preloop/commit/0123456789abcdef0123456789abcdef01234567",
		`datetime="2026-01-02T03:04:05.123&#43;01:00"`, "scheduled metadata",
		"&lt;fixture&gt;", "printf &#39;&lt;synthetic&gt;&#39;",
		"first\n  &lt;script&gt;fixture&lt;/script&gt;\nlast\n",
		`second 📄 \udfff`, "1 passed", "1 failed", "1 unknown", "Finding &lt;one&gt;", "Finding two",
		"Limit &lt;one&gt;", "Limit two", "openssl pkeyutl -verify -rawin",
	} {
		if !strings.Contains(html, fragment) {
			t.Errorf("missing report fragment %q", fragment)
		}
	}
	for _, fragment := range []string{"<script", "<style", "style="} {
		if strings.Contains(html, fragment) {
			t.Errorf("unexpected markup %q", fragment)
		}
	}
	if !bytes.Contains(css, []byte("white-space: pre-wrap")) {
		t.Fatal("missing transcript whitespace styling")
	}
	if err := Publish(input, out, key, true); err == nil || !bytes.Equal(read(t, out, "run.sig"), sig) {
		t.Fatal("existing output bundle must be left intact")
	}
}

func TestPublishFullOutput(t *testing.T) {
	output := strings.Repeat("a complete fixture line\n", 50_000) + "END OF FIXTURE\n"
	encoded, err := json.Marshal(output)
	if err != nil {
		t.Fatal(err)
	}
	raw := strings.Replace(sampleRun, `"output": "second \ud83d\udcc4 \\udfff"`, `"output": `+string(encoded), 1)
	_, input, out, key := paths(t, raw)
	if err := Publish(input, out, key, true); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(read(t, out, "index.html"), []byte(output)) {
		t.Fatal("recorded output was altered")
	}
}

func TestPublishRejectsInvalidInput(t *testing.T) {
	cases := []struct {
		name, original, replacement string
	}{
		{"missing public", `"public": true,`, ""},
		{"private", `"public": true`, `"public": false`},
		{"duplicate public", `"public": true`, `"public": false, "public": true`},
		{"unknown field", `"public": true`, `"public": true, "notes": "private-fixture-marker"`},
		{"case mismatch", `"public": true`, `"PUBLIC": true`},
		{"repo", `"preloop/preloop"`, `"example/fixture"`},
		{"sha", `0123456789abcdef0123456789abcdef01234567`, `0123abc`},
		{"date", `2026-01-02T03:04:05.123+01:00`, `2026-01-02 03:04:05`},
		{"null steps", sampleRun, strings.Split(sampleRun, `"steps":`)[0] + `"steps": null, "findings": [], "limitations": []}`},
		{"missing output", `, "output": ""`, ""},
		{"null output", `"output": ""`, `"output": null`},
		{"duplicate output", `"output": ""`, `"output": "a", "output": "b"`},
		{"extra step field", `"output": ""`, `"output": "", "other": ""`},
		{"status", `"unknown"`, `"private-fixture-marker"`},
		{"missing findings", `"findings": ["Finding <one>", "Finding two"],`, ""},
		{"null finding", `"Finding two"`, "null"},
		{"null limitations", `["Limit <one>", "Limit two"]`, "null"},
		{"trailing JSON", "}\n ", "}\n {}"},
		{"invalid encoding", "second", "\xff"},
		{"unpaired surrogate", `\ud83d\udcc4`, `\ud83d`},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			raw := strings.Replace(sampleRun, test.original, test.replacement, 1)
			_, input, out, key := paths(t, raw)
			reject(t, input, out, key, true)
		})
	}
}

func TestPublishRequiresApprovalAndValidKey(t *testing.T) {
	_, input, out, key := paths(t, sampleRun)
	reject(t, input, out, key, false)
	reject(t, input, out, "", true)
	if err := os.WriteFile(key, []byte("private-fixture-marker"), 0600); err != nil {
		t.Fatal(err)
	}
	reject(t, input, out, key, true)
}

func reject(t *testing.T, input, out, key string, approved bool) {
	t.Helper()
	err := Publish(input, out, key, approved)
	if err == nil || strings.Contains(err.Error(), "private-fixture-marker") {
		t.Fatal("expected a safe publication error")
	}
	if _, err := os.Stat(filepath.Dir(out)); !os.IsNotExist(err) {
		t.Fatal("rejected publication created output", err)
	}
}

func paths(t *testing.T, raw string) (ed25519.PublicKey, string, string, string) {
	t.Helper()
	dir := t.TempDir()
	input := filepath.Join(dir, "run.json")
	out := filepath.Join(dir, "public", "assurance")
	key := filepath.Join(dir, "key.pem")
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(input, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(key, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0600); err != nil {
		t.Fatal(err)
	}
	return public, input, out, key
}

func read(t *testing.T, dir, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}
