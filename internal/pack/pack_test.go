package pack

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"ina.sh/ina/internal/control"
	"io"
	"net/http"
	"testing"
	"time"
)

type transport func(*http.Request) (*http.Response, error)

func (send transport) RoundTrip(req *http.Request) (*http.Response, error) { return send(req) }

func TestUpdates(test *testing.T) {
	var keys Keys
	json.Unmarshal(trust, &keys)
	now := time.Now()
	dir := test.TempDir()
	calls := 0
	base, valid := verify(baseline, keys)
	if !valid {
		test.Fatal("signature")
	}
	pub, priv, _ := ed25519.GenerateKey(nil)
	keys.Active = append(keys.Active, pub)
	next := base
	next.Version++
	next.Expires = now.Add(7 * 24 * time.Hour)
	next.Rules[0].Next = "New action"
	next.Digest = control.Digest(canonical(next.Rules))
	signed := canonical(Envelope{next, ed25519.Sign(priv, canonical(next))})
	data := signed
	client := &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != "GET" || req.Body != nil || len(req.Header) != 1 || req.Header.Get("If-None-Match") == "" {
			test.Fatal("outbound contract")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data))}, nil
	})}
	url := "https://example.invalid/manifest"
	selectPack(dir, "", 0, now, keys, client)
	if calls != 0 {
		test.Fatal("offline")
	}
	for range 2 {
		if selectPack(dir, url, 0, now, keys, client).Version != 2 {
			test.Fatal("rotation")
		}
	}
	if calls != 1 {
		test.Fatal("throttle")
	}
	for index, bad := range [][]byte{baseline, signed[:50], bytes.Replace(signed, []byte("New"), []byte("Bad"), 1)} {
		data = bad
		got := selectPack(dir, url, 0, now.Add(time.Duration(index+2)*24*time.Hour), keys, client)
		if got.Version != 2 || got.Freshness != "unknown" {
			test.Fatal("fallback")
		}
	}
	if selectPack(dir, "", 1, now, keys, client).Version != 0 || selectPack(dir, "", 0, next.Expires, keys, client).Version != 0 {
		test.Fatal("pin or expiry")
	}
	keys.Revoked = []ed25519.PublicKey{pub}
	if _, ok := verify(signed, keys); ok {
		test.Fatal("revoked")
	}
}
