// Package readinesspkg writes and checks private, read-only readiness snapshots.
// Checksums detect corruption. Anyone can rebuild a package with new checksums.
package readinesspkg

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"time"

	"ina.sh/ina/internal/readiness"
)

const (
	maxBytes = 16 << 20
	purpose  = "First-party SOC 2 readiness only. Redacted metadata. No independent examination."
	access   = "read-only"
)

var (
	documents    = []string{"workbook.md", "change-history.md", "exceptions.md", "populations.md", "evidence-index.md"}
	alias        = regexp.MustCompile(`^reviewer-[0-9]{3,6}$`)
	errRecipient = errors.New("use a recipient alias of reviewer- followed by 3 to 6 digits")
	errPackage   = errors.New("invalid package format or checksum")
	errExpired   = errors.New("readiness package has expired")
	errMismatch  = errors.New("recipient alias does not match")
)

type manifest struct {
	Version   int               `json:"version"`
	Purpose   string            `json:"purpose"`
	Access    string            `json:"access"`
	Recipient string            `json:"recipient"`
	Created   string            `json:"created_utc"`
	Expires   string            `json:"expires_utc_exclusive"`
	Files     map[string]string `json:"sha256"`
}

func digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

// Export creates a new package. Dates use the real UTC clock supplied by the
// caller, independent of the historical as-of date in the worksheet.
func Export(input []byte, path, recipient, expires string, now time.Time) error {
	if !alias.MatchString(recipient) {
		return errRecipient
	}
	end, err := time.Parse(time.DateOnly, expires)
	if err != nil || !now.Before(end) {
		return errors.New("expiry must be a future date (YYYY-MM-DD at 00:00 UTC)")
	}
	files, err := readiness.Handoff(input)
	if err != nil {
		return err
	}
	data, err := encode(files, recipient, now.UTC().Format(time.RFC3339), expires)
	if err != nil || len(data) > maxBytes {
		return errors.New("could not assemble readiness package")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o400)
	if err != nil {
		return errors.New("could not create package, choose a new file")
	}
	_, err = f.Write(data)
	if closeErr := f.Close(); err != nil || closeErr != nil {
		os.Remove(path)
		return errors.New("could not write package")
	}
	if err := record(path, data, recipient, "export", now); err != nil {
		os.Remove(path)
		return err
	}
	return nil
}

// encode fixes member order, metadata and storage method. No input supplies a path.
func encode(files map[string]string, recipient, created, expires string) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name string, body []byte) error {
		h := &zip.FileHeader{Name: name, Method: zip.Store, ModifiedDate: 33} // 1980-01-01, first DOS date.
		h.SetMode(0o400)
		w, err := zw.CreateHeader(h)
		if err != nil {
			return err
		}
		_, err = w.Write(body)
		return err
	}
	m := manifest{Version: 1, Purpose: purpose, Access: access, Recipient: recipient, Created: created, Expires: expires, Files: map[string]string{}}
	for _, name := range documents {
		if files[name] == "" {
			return nil, errPackage
		}
		data := []byte(files[name])
		m.Files[name] = digest(data)
		if err := add(name, data); err != nil {
			return nil, err
		}
	}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := add("manifest.json", raw); err != nil {
		return nil, err
	}
	if err := add("manifest.sha256", []byte(digest(raw)+"  manifest.json\n")); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Verify never extracts files or prints package contents. A successful check
// requires a local history entry even when the recipient received a new copy.
func Verify(path, recipient string, now time.Time) error {
	if !alias.MatchString(recipient) {
		return errRecipient
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxBytes {
		return errors.New("expected a regular package file up to 16 MiB")
	}
	f, err := os.Open(path)
	if err != nil {
		return errors.New("could not open package")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil || len(data) > maxBytes {
		return errors.New("could not read package")
	}
	err = check(data, recipient, now)
	event := "verify"
	switch err {
	case nil:
	case errMismatch:
		event = "recipient-mismatch"
	case errExpired:
		event = "expired"
	default:
		event = "invalid"
	}
	if logErr := record(path, data, recipient, event, now); logErr != nil {
		return errors.Join(err, logErr)
	}
	return err
}

func check(data []byte, recipient string, now time.Time) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(zr.File) != len(documents)+2 {
		return errPackage
	}
	files := map[string]string{}
	remaining := len(data)
	names := append([]string{}, documents...)
	names = append(names, "manifest.json", "manifest.sha256")
	for i, f := range zr.File {
		if f.Name != names[i] || f.Method != zip.Store || f.UncompressedSize64 > uint64(remaining) {
			return errPackage
		}
		r, err := f.Open()
		if err != nil {
			return errPackage
		}
		body, err := io.ReadAll(io.LimitReader(r, int64(remaining)+1))
		r.Close()
		if err != nil || len(body) > remaining {
			return errPackage
		}
		remaining -= len(body)
		files[f.Name] = string(body)
	}
	var m manifest
	if json.Unmarshal([]byte(files["manifest.json"]), &m) != nil || !alias.MatchString(m.Recipient) {
		return errPackage
	}
	// Rebuild every digest (including the manifest's) and require canonical
	// bytes. This also rejects extra data, duplicate keys and modified headers.
	expected, err := encode(files, m.Recipient, m.Created, m.Expires)
	if err != nil || !bytes.Equal(data, expected) {
		return errPackage
	}
	created, err := time.Parse(time.RFC3339, m.Created)
	if err != nil || created.After(now) {
		return errPackage
	}
	end, err := time.Parse(time.DateOnly, m.Expires)
	if err != nil || !created.Before(end) {
		return errPackage
	}
	if !now.Before(end) {
		return errExpired
	}
	if m.Recipient != recipient {
		return errMismatch
	}
	return nil
}
