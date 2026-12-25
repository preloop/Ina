package pack

import (
	"bytes"
	"crypto/ed25519"
	_ "embed"
	"encoding/json"
	"errors"
	"ina.sh/ina/internal/control"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

//go:embed baseline.json
var baseline []byte

//go:embed trust.json
var trust []byte

type Manifest struct {
	Schema, Version int
	Expires         time.Time
	Digest          string
	Rules           []control.Rule
}
type Envelope struct {
	Manifest  Manifest
	Signature []byte
}
type Keys struct{ Active, Revoked []ed25519.PublicKey }
type Selection struct {
	Version           int
	Digest, Freshness string
	Rules             []control.Rule `json:"-"`
}

func canonical(value any) []byte { data, _ := json.Marshal(value); return data }

func verify(data []byte, keys Keys) (Manifest, bool) {
	var signed Envelope
	if json.Unmarshal(data, &signed) != nil || !bytes.Equal(bytes.TrimSpace(data), canonical(signed)) {
		return Manifest{}, false
	}
	manifest := signed.Manifest
	if manifest.Schema != 1 || manifest.Version < 1 || manifest.Digest != control.Digest(canonical(manifest.Rules)) || len(manifest.Rules) != len(control.IDs) {
		return Manifest{}, false
	}
	for index, rule := range manifest.Rules {
		if rule.ID != control.IDs[index] || len(rule.Next) == 0 || len(rule.Next) > 140 {
			return Manifest{}, false
		}
		for _, char := range rule.Next {
			if char < 32 || char > 126 {
				return Manifest{}, false
			}
		}
	}
	for _, key := range keys.Revoked {
		if len(key) == 32 && ed25519.Verify(key, canonical(manifest), signed.Signature) {
			return Manifest{}, false
		}
	}
	for _, key := range keys.Active {
		if len(key) == 32 && ed25519.Verify(key, canonical(manifest), signed.Signature) {
			return manifest, true
		}
	}
	return Manifest{}, false
}

func Atomic(path string, data []byte) error {
	temp, err := os.CreateTemp(filepath.Dir(path), ".write-")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if _, err = temp.Write(data); err == nil {
		err = temp.Sync()
	}
	closeErr := temp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(temp.Name(), path)
}

func local(path string, keys Keys) (Manifest, bool) {
	current, valid := verify(baseline, keys)
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if os.IsNotExist(err) {
		return current, valid
	}
	if err != nil {
		return Manifest{}, false
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Sys().(*syscall.Stat_t).Nlink != 1 {
		return Manifest{}, false
	}
	data, err := io.ReadAll(io.LimitReader(file, 65537))
	if err != nil || len(data) > 65536 {
		return Manifest{}, false
	}
	cached, ok := verify(data, keys)
	if !ok {
		return Manifest{}, false
	}
	if !valid || cached.Version > current.Version {
		return cached, true
	}
	return current, true
}

func Preview(dir string, pin int, now time.Time) Selection {
	var keys Keys
	json.Unmarshal(trust, &keys)
	current, valid := local(filepath.Join(dir, "pack.json"), keys)
	if !valid || !now.Before(current.Expires) || pin != 0 && pin != current.Version {
		return Selection{Freshness: "unknown"}
	}
	return Selection{current.Version, current.Digest, "unknown", current.Rules}
}

func Load(dir, url string, pin int, now time.Time, transport http.RoundTripper) Selection {
	var keys Keys
	if json.Unmarshal(trust, &keys) != nil {
		return Selection{Freshness: "unknown"}
	}
	client := &http.Client{Timeout: 10 * time.Second, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return selectPack(dir, url, pin, now, keys, client)
}

func selectPack(dir, url string, pin int, now time.Time, keys Keys, client *http.Client) Selection {
	empty := Selection{Freshness: "unknown"}
	lock, err := os.OpenFile(filepath.Join(dir, "pack.lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return empty
	}
	defer lock.Close()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX) != nil {
		return empty
	}
	path := filepath.Join(dir, "pack.json")
	current, valid := local(path, keys)
	if !valid {
		return empty
	}
	freshness := "unknown"
	if url != "" && pin == 0 {
		stamp := filepath.Join(dir, "checked")
		info, err := os.Stat(stamp)
		if os.IsNotExist(err) || err == nil && now.Sub(info.ModTime()) >= 24*time.Hour {
			if Atomic(stamp, nil) == nil {
				next, data, err := fetch(client, url, current, now, keys)
				if err == nil && (data == nil || Atomic(path, data) == nil) {
					current = next
					valid = true
					freshness = "checked"
				}
			}
		}
	}
	if !valid || !now.Before(current.Expires) || pin != 0 && pin != current.Version {
		return empty
	}
	return Selection{current.Version, current.Digest, freshness, current.Rules}
}

func fetch(client *http.Client, url string, current Manifest, now time.Time, keys Keys) (Manifest, []byte, error) {
	invalid := errors.New("unverified update")
	request, err := http.NewRequest("GET", url, nil)
	if err != nil || request.URL.Scheme != "https" || request.URL.User != nil || request.URL.RawQuery != "" || request.URL.Fragment != "" {
		return Manifest{}, nil, invalid
	}
	request.Header.Set("If-None-Match", `"`+current.Digest+`"`)
	response, err := client.Do(request)
	if err != nil {
		return Manifest{}, nil, invalid
	}
	defer response.Body.Close()
	if response.StatusCode == 304 {
		return current, nil, nil
	}
	if response.StatusCode != 200 {
		return Manifest{}, nil, invalid
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 65537))
	if err != nil || len(data) > 65536 {
		return Manifest{}, nil, invalid
	}
	next, ok := verify(data, keys)
	if !ok || !now.Before(next.Expires) || next.Version <= current.Version {
		return Manifest{}, nil, invalid
	}
	return next, data, nil
}
