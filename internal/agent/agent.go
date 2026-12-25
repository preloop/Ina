package agent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"ina.sh/ina/internal/control"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"syscall"
	"time"
)

type Probe struct{ Family, Version, Status string }

var version = regexp.MustCompile(`^v?([0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3})$`)

func Inspect(family string) Probe {
	probe := Probe{family, "unknown", "not found"}
	if family != "codex" && family != "claude" {
		probe.Status = "not requested"
		return probe
	}
	path, err := exec.LookPath(family)
	if err != nil || !filepath.IsAbs(path) {
		return probe
	}
	probe.Status = "detected; isolation unverified, inference skipped"
	if real, err := filepath.EvalSymlinks(path); err == nil {
		for _, part := range []string{filepath.Base(real), filepath.Base(filepath.Dir(real))} {
			if match := version.FindStringSubmatch(part); match != nil {
				probe.Version = match[1] + " (path hint)"
			}
		}
	}
	return probe
}

type Item struct{ Control, Status, Evidence string }
type Request struct {
	Schema  int
	Items   []Item
	Actions []string
}
type Citation struct{ Control, Evidence, Action string }

func Summary(results []control.Result) Request {
	request := Request{Schema: 1, Actions: []string{"confirm-scope", "check-freshness", "review-record"}}
	for _, result := range results {
		if len(result.Evidence) == 0 {
			request.Items = append(request.Items, Item{result.ID, result.Status, ""})
		}
		for _, item := range result.Evidence {
			request.Items = append(request.Items, Item{result.ID, result.Status, item.ID})
		}
	}
	return request
}

func (request Request) JSON() []byte { data, _ := json.Marshal(request); return append(data, '\n') }

func (request Request) Validate(reader io.Reader) []Citation {
	data, err := io.ReadAll(io.LimitReader(reader, 4097))
	if err != nil || len(data) > 4096 {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var selected []Citation
	if decoder.Decode(&selected) != nil || decoder.Decode(new(any)) != io.EOF || len(selected) > 5 {
		return nil
	}
	allowed := map[Citation]bool{}
	for _, item := range request.Items {
		if item.Evidence != "" {
			for _, action := range request.Actions {
				allowed[Citation{item.Control, item.Evidence, action}] = true
			}
		}
	}
	for _, citation := range selected {
		if !allowed[citation] {
			return nil
		}
		delete(allowed, citation)
	}
	return selected
}

const profile = `(version 1)
(deny default)
(allow process-exec (literal (param "BIN")))
(allow file-read-data (literal "/"))
(allow file-read* file-map-executable (subpath "/usr/lib") (subpath "/System/Library") (literal (param "BIN")))
(allow sysctl-read (sysctl-name "hw.ncpu") (sysctl-name "hw.pagesize") (sysctl-name "hw.pagesize_compat") (sysctl-name "kern.osrelease"))`

type capped struct{ buffer bytes.Buffer }

func (output *capped) Write(data []byte) (int, error) {
	if output.buffer.Len()+len(data) > 4096 {
		return 0, io.ErrShortWrite
	}
	return output.buffer.Write(data)
}

func (request Request) Local(ctx context.Context, path, digest, base string) []Citation {
	if runtime.GOOS != "darwin" || ctx.Err() != nil || !filepath.IsAbs(path) || filepath.Base(path) != "ina-review" || len(digest) != 64 {
		return nil
	}
	dir, err := os.MkdirTemp(base, "isolated-")
	if err != nil {
		return nil
	}
	defer os.RemoveAll(dir)
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		return nil
	}
	source, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil
	}
	defer source.Close()
	info, err := source.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode()&0111 == 0 || info.Sys().(*syscall.Stat_t).Nlink != 1 || info.Size() > 512<<20 {
		return nil
	}
	binary := filepath.Join(dir, "reviewer")
	file, err := os.OpenFile(binary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0500)
	if err != nil {
		return nil
	}
	hash := sha256.New()
	_, err = io.Copy(io.MultiWriter(file, hash), io.LimitReader(source, 512<<20+1))
	if file.Close() != nil || err != nil || fmt.Sprintf("%x", hash.Sum(nil)) != digest {
		return nil
	}
	work := filepath.Join(dir, "empty")
	if os.Mkdir(work, 0700) != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "/usr/bin/sandbox-exec", "-D", "BIN="+binary, "-p", profile, binary)
	command.Dir = work
	command.Env = []string{"HOME=" + work, "TMPDIR=" + work}
	command.Stdin = bytes.NewReader(request.JSON())
	var output capped
	command.Stdout = &output
	if command.Run() != nil || ctx.Err() != nil {
		return nil
	}
	return request.Validate(bytes.NewReader(output.buffer.Bytes()))
}
