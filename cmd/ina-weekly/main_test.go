package main

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestReplay(t *testing.T) {
	for _, name := range []string{"weekly", "rollback"} {
		input, want := fixture(t, name), fixture(t, name+".out")
		for range 2 {
			var out bytes.Buffer
			if err := run(nil, bytes.NewReader(input), &out); err != nil || !bytes.Equal(out.Bytes(), want) {
				t.Fatalf("%s: %v, got %s, want %s", name, err, out.Bytes(), want)
			}
		}
	}
}

func modified(t *testing.T, key string, value any) report {
	t.Helper()
	var input map[string]any
	if err := json.Unmarshal(fixture(t, "weekly"), &input); err != nil {
		t.Fatal(err)
	}
	target := input
	if _, ok := input[key]; !ok {
		target = input["controls"].([]any)[0].(map[string]any)
	}
	if _, ok := target[key]; !ok {
		t.Fatal(key)
	}
	if value == nil {
		delete(target, key)
	} else {
		target[key] = value
	}
	data, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	r, err := evaluate(data)
	if err != nil {
		t.Fatal(key, err)
	}
	return r
}

func checkRelease(t *testing.T, r report, verified bool, status string) {
	t.Helper()
	if r.ArtifactVerified != verified || r.Controls[0] != (decision{"access", "exception"}) ||
		r.Controls[2] != (decision{"release", status}) {
		t.Fatalf("unexpected report %+v", r)
	}
}

func TestMissingEvidence(t *testing.T) {
	for _, key := range strings.Fields("oss_sha ee_sha tested_digest deployed_digest") {
		t.Run(key, func(t *testing.T) {
			for _, v := range []any{nil, "", "invalid"} {
				checkRelease(t, modified(t, key, v), false, "unknown")
			}
		})
	}
	for _, key := range strings.Fields("claim owner environment population sample observed_at expires_at evidence_hash result") {
		t.Run(key, func(t *testing.T) {
			for _, v := range []any{nil, ""} {
				checkRelease(t, modified(t, key, v), true, "unknown")
			}
		})
	}
}

func TestEvidenceBoundaries(t *testing.T) {
	for _, tc := range []struct {
		key   string
		value any
		want  string
	}{
		{"sample", 0, "unknown"}, {"sample", 3, "unknown"}, {"population", -1, "unknown"},
		{"owner", "  ", "unknown"}, {"evidence_hash", "sha256:abc", "unknown"},
		{"result", "unknown", "unknown"}, {"result", "pass", "unknown"},
		{"observed_at", "2026-12-14T00:00:00Z", "met"},
		{"observed_at", "2026-12-13T23:59:59Z", "stale"},
		{"observed_at", "2026-12-21T00:00:00Z", "unknown"},
		{"observed_at", "2026-12-23T00:00:00Z", "unknown"},
		{"expires_at", "2026-12-19T00:00:00Z", "unknown"},
		{"expires_at", "2026-12-22T06:00:00.001Z", "met"},
		{"expires_at", "2026-12-22T05:59:59Z", "stale"},
		{"expires_at", "bad", "unknown"},
	} {
		t.Run(tc.key, func(t *testing.T) { checkRelease(t, modified(t, tc.key, tc.value), true, tc.want) })
	}
}

func TestInvalidInput(t *testing.T) {
	const prefix = `{"service":"preloop","week":"2026-12-14","as_of":"2026-12-22T06:00:00Z",`
	valid := prefix + `"controls":[]}`
	for _, bad := range []string{
		"", "null", "{}", valid + "{}", valid + "!", prefix + `"controls":null}`,
		prefix + `"controls":[],"service":"other"}`, prefix + `"controls":[],"extra":1}`,
		strings.Replace(valid, "service", "Service", 1),
		strings.Replace(valid, "preloop", "unsafe value", 1),
		strings.Replace(valid, "12-14", "12-15", 1), strings.Replace(valid, "12-14", "12-28", 1),
		strings.Replace(valid, "06:", "6:", 1), strings.Replace(valid, "Z", "+02:00", 1),
		prefix + `"controls":[{"id":"a"},{"id":"a"}]}`,
		prefix + `"controls":[{"id":"a","id":"b"}]}`,
		prefix + `"controls":[{"id":"a","Owner":"x"}]}`,
		prefix + `"controls":[{"id":"a","sample":1.5}]}`,
		prefix + `"controls":[{"id":"Bad"}]}`, prefix + `"controls":[{}]}`,
		prefix + `"controls":[{"id":"` + strings.Repeat("a", 65) + `"}]}`,
	} {
		var out bytes.Buffer
		if run(nil, strings.NewReader(bad), &out) == nil || out.Len() != 0 {
			t.Errorf("accepted %q", bad)
		}
	}
	if run([]string{"--help"}, strings.NewReader(valid), &bytes.Buffer{}) == nil {
		t.Fatal("accepted flag")
	}
}
