package pack

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOfflineSignatureAndRollback(t *testing.T) {
	var keys Keys
	if err := json.Unmarshal(trust, &keys); err != nil {
		t.Fatal(err)
	}
	base, ok := verify(baseline, keys)
	if !ok {
		t.Fatal("embedded pack failed verification")
	}
	now := base.Expires.Add(-24 * time.Hour)
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	keys.Active = append(keys.Active, pub)
	current := base
	current.Version++
	signed := Envelope{current, ed25519.Sign(priv, canonical(current))}
	good := canonical(signed)
	signed.Manifest.Version++
	signed.Signature = ed25519.Sign(priv, canonical(signed.Manifest))
	signed.Signature[0] ^= 1
	bad := canonical(signed)
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"invalid signature", bad},
		{"valid older version", baseline},
		{"replay", good},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "pack.json")
			if err := Atomic(path, good); err != nil {
				t.Fatal(err)
			}
			calls := 0
			client := &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) {
				calls++
				return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(tc.data))}, nil
			})}
			got := selectPack(dir, "https://example.invalid/pack", 0, now, keys, client)
			cached, err := os.ReadFile(path)
			if calls != 1 || got.Version != current.Version || got.Freshness != "unknown" || err != nil || !bytes.Equal(cached, good) {
				t.Fatal("unaccepted response changed selection, freshness or cache")
			}
			if selectPack(dir, "", base.Version, now, keys, client).Version != 0 {
				t.Fatal("pin forced a downgrade")
			}
			if err := Atomic(path, bad); err != nil {
				t.Fatal(err)
			}
			if got := selectPack(dir, "", 0, now, keys, client); got.Version != 0 || len(got.Rules) != 0 || calls != 1 {
				t.Fatal("invalid cache must stop offline evaluation without a request")
			}
		})
	}
}
