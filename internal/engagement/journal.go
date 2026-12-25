package engagement

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

const maxJournal = 64 << 20

// Entry is one line of an append-only history. Prev is the digest of the line
// before it. Authorization ties a findings entry to the authorization history
// as it stood when the entry was made.
type Entry struct {
	Seq           int             `json:"seq"`
	At            string          `json:"at"`
	Kind          string          `json:"kind"`
	Authorization string          `json:"authorization,omitempty"`
	Data          json.RawMessage `json:"data"`
	Prev          string          `json:"prev"`
}

// Workspace is a locked owner-only directory.
type Workspace struct {
	dir  string
	lock *os.File
}

// CreateWorkspace makes a new private directory outside any Git checkout.
func CreateWorkspace(dir string) (*Workspace, error) {
	full, err := filepath.Abs(dir)
	if err != nil || dir == "" {
		return nil, errors.New("choose a workspace directory")
	}
	// Resolve links in the parent so a checkout cannot be reached indirectly.
	parent, err := filepath.EvalSymlinks(filepath.Dir(full))
	if err != nil {
		return nil, errors.New("the workspace's parent directory must exist")
	}
	for at := parent; ; at = filepath.Dir(at) {
		if _, err := os.Lstat(filepath.Join(at, ".git")); err == nil {
			return nil, errors.New("keep the workspace outside Git checkouts")
		}
		if at == filepath.Dir(at) {
			break
		}
	}
	if err := os.Mkdir(full, 0o700); err != nil {
		return nil, errors.New("could not create the workspace; the directory must be new")
	}
	return OpenWorkspace(full)
}

// OpenWorkspace locks an existing workspace. Close it to release the lock.
func OpenWorkspace(dir string) (*Workspace, error) {
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return nil, errors.New("could not open the workspace directory")
	}
	if info.Mode().Perm()&0o077 != 0 {
		return nil, errors.New("the workspace must be readable by its owner only (chmod 700)")
	}
	lock, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, errors.New("could not lock the workspace")
	}
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX) != nil {
		lock.Close()
		return nil, errors.New("could not lock the workspace")
	}
	return &Workspace{dir, lock}, nil
}

// Close releases the workspace.
func (w *Workspace) Close() { w.lock.Close() }

// Read returns a history and checks its chain. The digest of entry i is at
// heads[i]. A missing history is empty.
func (w *Workspace) Read(name string) (entries []Entry, heads []string, err error) {
	f, err := os.OpenFile(filepath.Join(w.dir, name), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, errors.New("could not open the history")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		return nil, nil, errors.New("the history must be a regular file readable by its owner only")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxJournal+1))
	if err != nil || len(data) > maxJournal {
		return nil, nil, errors.New("could not read the history")
	}
	broken := errors.New("the history was altered or is incomplete; restore a trusted copy")
	if len(data) == 0 || data[len(data)-1] != '\n' {
		return nil, nil, broken
	}
	var head string
	var last time.Time
	for i, line := range bytes.Split(data[:len(data)-1], []byte("\n")) {
		var e Entry
		if !decodeCanonical(line, &e) || e.Seq != i+1 || e.Prev != head {
			return nil, nil, broken
		}
		at, ok := ParseStamp(e.At)
		if !ok || at.Before(last) {
			return nil, nil, broken
		}
		last, head = at, Digest(line)
		entries, heads = append(entries, e), append(heads, head)
	}
	return entries, heads, nil
}

// NewEntry prepares the entry that would follow an existing history.
func NewEntry(entries []Entry, heads []string, kind, authorization string, value any, now time.Time) (Entry, error) {
	e := Entry{Seq: len(entries) + 1, At: Stamp(now), Kind: kind,
		Authorization: authorization, Data: canonical(value)}
	if len(entries) > 0 {
		e.Prev = heads[len(heads)-1]
		if e.At < entries[len(entries)-1].At {
			return Entry{}, errors.New("the clock is earlier than the last history entry")
		}
	}
	return e, nil
}

// Append adds one validated entry and syncs it. A failed write is rolled back.
func (w *Workspace) Append(name string, e Entry) error {
	failed := errors.New("could not write the history")
	f, err := os.OpenFile(filepath.Join(w.dir, name),
		os.O_CREATE|os.O_WRONLY|os.O_APPEND|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return failed
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return failed
	}
	line := append(canonical(e), '\n')
	if info.Size()+int64(len(line)) > maxJournal {
		return errors.New("the history has reached its size limit")
	}
	if _, err := f.Write(line); err != nil || f.Sync() != nil {
		f.Truncate(info.Size())
		return failed
	}
	return nil
}
