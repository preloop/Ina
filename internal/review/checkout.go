package review

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"ina.sh/ina/internal/privacy"
)

var (
	shaPattern  = regexp.MustCompile(`^([a-f0-9]{40}|[a-f0-9]{64})$`)
	namePattern = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,99}$`)
	errCheckout = errors.New("cannot identify local Git checkout")
)

type checkout struct {
	ctx context.Context
	dir string
}

// Use plumbing that never checks out or converts blobs. Even a normal status
// can launch a configured clean filter. Discard diagnostics and inherited Git
// settings, and disable lazy fetching, hooks, monitors and optional writes.
func (c checkout) git(args ...string) ([]byte, error) {
	opts := []string{"--no-pager", "--no-optional-locks", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null", "-c", "core.untrackedCache=false", "-c", "submodule.recurse=false"}
	cmd := exec.CommandContext(c.ctx, "git", append(opts, args...)...)
	cmd.Dir = c.dir
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_ALLOW_PROTOCOL=", "GIT_NO_LAZY_FETCH=1", "GIT_NO_REPLACE_OBJECTS=1", "GIT_TERMINAL_PROMPT=0"}
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	const limit = 8 << 20
	data, err := io.ReadAll(io.LimitReader(pipe, limit+1))
	if err != nil || len(data) > limit {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, errCheckout
	}
	return data, cmd.Wait()
}

// Assess reviews the enclosing worktree, including uncommitted project files.
// No file contents or Git diagnostics are included in errors.
func Assess(root string) (Record, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c := checkout{ctx, root}
	if root == "" {
		return Record{}, errCheckout
	}
	out, err := c.git("rev-parse", "--show-toplevel")
	if err != nil {
		return Record{}, errCheckout
	}
	c.dir = strings.TrimSuffix(string(out), "\n")
	if !filepath.IsAbs(c.dir) {
		return Record{}, errCheckout
	}
	fs, err := os.OpenRoot(c.dir)
	if err != nil {
		return Record{}, errCheckout
	}
	defer fs.Close()
	now := time.Now().UTC()
	r := Record{Repo: filepath.Base(c.dir), SHA: "unknown", Dirty: "unknown", Time: now.Format(time.RFC3339), Harness: "builtin", Model: "none"}
	if !namePattern.MatchString(r.Repo) || privacy.Sensitive(r.Repo) {
		r.Repo = "local"
	}
	if head, err := c.git("rev-parse", "--verify", "HEAD"); err == nil {
		if id := strings.TrimSpace(string(head)); shaPattern.MatchString(id) {
			r.SHA = id
		}
	}
	r.Dirty = c.dirty(fs, r.SHA)
	p := inventory(fs)
	p.assess(&r, now)
	return r, nil
}

// Compare index metadata without reading arbitrary tracked files. A touched
// file can look dirty. Unsupported index formats or submodules are uncertain.
func (c checkout) dirty(fs *os.Root, sha string) string {
	others, err := c.git("ls-files", "--others", "--exclude-standard", "--directory", "--no-empty-directory", "-z")
	if err != nil {
		return "unknown"
	}
	if len(others) > 0 {
		return "yes"
	}
	if sha == "unknown" {
		return "unknown"
	}
	_, err = c.git("diff-index", "--cached", "--quiet", "--no-ext-diff", "--no-textconv", "--ignore-submodules=dirty", sha, "--")
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return "yes"
		}
		return "unknown"
	}
	data, err := c.git("ls-files", "--stage", "--debug", "-z")
	if err != nil {
		return "unknown"
	}
	result := "no"
	for len(data) > 0 {
		header, rest, ok := bytes.Cut(data, []byte{0})
		mode, _, _ := strings.Cut(string(header), " ")
		_, path, found := strings.Cut(string(header), "\t")
		if !ok || !found {
			return "unknown"
		}
		var lines [5]string
		for i := range lines {
			var line []byte
			line, rest, ok = bytes.Cut(rest, []byte{'\n'})
			if !ok {
				return "unknown"
			}
			lines[i] = string(line)
		}
		data = rest
		var sec, nsec, size int64
		if _, err := fmt.Sscanf(lines[1], "  mtime: %d:%d", &sec, &nsec); err != nil {
			return "unknown"
		}
		fields := strings.Fields(lines[4])
		if len(fields) != 4 || fields[0] != "size:" {
			return "unknown"
		}
		size, err = strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			return "unknown"
		}
		if mode == "160000" || fields[3] != "0" {
			result = "unknown"
			continue
		}
		info, err := fs.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			return "yes"
		}
		if err != nil {
			return "unknown"
		}
		if info.Size() != size || !info.ModTime().Equal(time.Unix(sec, nsec)) ||
			(info.Mode()&os.ModeSymlink != 0) != (mode == "120000") ||
			(info.Mode()&0100 != 0 && info.Mode().IsRegular()) != (mode == "100755") {
			return "yes"
		}
	}
	return result
}
