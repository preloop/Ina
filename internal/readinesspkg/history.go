package readinesspkg

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"time"
)

// This mutable, machine-local log stays outside the ZIP.
type entry struct {
	Format string `json:"format"`
	Time   string `json:"time"`
	SHA256 string `json:"sha256"`
	Alias  string `json:"alias"`
	Event  string `json:"event"`
}

var errHistory = errors.New("could not record access in a private local .access.jsonl file")

func record(path string, data []byte, alias, event string, now time.Time) error {
	row, err := json.Marshal(entry{"ina-readiness-v1", now.UTC().Format(time.RFC3339), digest(data), alias, event})
	if err != nil {
		return errHistory
	}
	path += ".access.jsonl"
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, os.ErrExist) {
		f, err = openHistory(path)
	}
	if err != nil {
		return errHistory
	}
	_, err = f.Write(append(row, '\n'))
	if closeErr := f.Close(); err != nil || closeErr != nil {
		return errHistory
	}
	return nil
}

// Refuse links, shared permissions and unrelated pre-existing files.
func openHistory(path string) (*os.File, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		return nil, errHistory
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_APPEND, 0)
	if err != nil {
		return nil, errHistory
	}
	opened, err := f.Stat()
	prefix := []byte(`{"format":"ina-readiness-v1",`)
	header := make([]byte, len(prefix))
	_, readErr := f.ReadAt(header, 0)
	if err != nil || !os.SameFile(info, opened) || readErr != nil || !bytes.Equal(header, prefix) {
		f.Close()
		return nil, errHistory
	}
	return f, nil
}
