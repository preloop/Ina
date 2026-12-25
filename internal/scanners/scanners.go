// Package scanners imports bounded, first-party tool signals. It never uses
// PATH for discovery, accepts scanner arguments from files or saves findings.
package scanners

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"ina.sh/ina/internal/advisor"
	"ina.sh/ina/internal/privacy"
)

type Result struct {
	Tool   string `json:"tool"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

var repoName = regexp.MustCompile(`^github\.com/[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9_][A-Za-z0-9._-]{0,99}$`)

func PublicTarget(s string) bool { return repoName.MatchString(s) && !privacy.Sensitive(s) }

// Local never calls Scorecard. The operator must explicitly select scanners.
func Local(ctx context.Context, root string) []Result {
	return []Result{
		run(ctx, "gitleaks", root, advisor.TrustedExecutable),
		run(ctx, "zizmor", root, advisor.TrustedExecutable),
	}
}

// Scorecard only examines an explicitly named public target after confirmation.
// Repository remotes and local authentication are never consulted.
func Scorecard(ctx context.Context, target string, networkConfirmed bool) Result {
	if !networkConfirmed || !PublicTarget(target) {
		return Result{"scorecard", "unknown", "No confirmed public target"}
	}
	return run(ctx, "scorecard", target, advisor.TrustedExecutable)
}

func run(ctx context.Context, tool, target string, find func(string) string) Result {
	unknown := Result{tool, "unknown", "Trusted installation unavailable"}
	binary := find(tool)
	if binary == "" {
		return unknown
	}
	unknown.Detail = "No usable scanner result"
	work, err := os.MkdirTemp("", "ina-tool-")
	if err != nil {
		return unknown
	}
	defer os.RemoveAll(work)
	var args []string
	var workflowCount int
	switch tool {
	case "gitleaks":
		// Do not use repository policies, suppression files or Git history.
		if os.WriteFile(filepath.Join(work, "defaults.toml"), []byte("[extend]\nuseDefault = true\n"), 0600) != nil ||
			os.WriteFile(filepath.Join(work, "empty.ignore"), nil, 0600) != nil {
			return unknown
		}
		args = []string{"dir", "--config", "defaults.toml", "--gitleaks-ignore-path", "empty.ignore", "--ignore-gitleaks-allow", "--no-banner", "--redact=100", "--exit-code", "23", target}
	case "zizmor":
		paths := workflows(target)
		workflowCount = len(paths)
		if len(paths) == 0 {
			unknown.Detail = "No eligible workflow set"
			return unknown
		}
		if os.WriteFile(filepath.Join(work, "defaults.yml"), []byte("rules: {}\n"), 0600) != nil {
			return unknown
		}
		args = append([]string{"--offline", "--strict-collection", "--no-ignores", "--config", "defaults.yml", "--no-exit-codes", "--format", "json-v1"}, paths...)
	case "scorecard":
		args = []string{"--repo=" + target, "--checks=Branch-Protection", "--format=json"}
	default:
		return unknown
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Dir = work
	cmd.Env = []string{"HOME=" + work, "TMPDIR=" + work, "PATH=/usr/bin:/bin", "LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_TERMINAL_PROMPT=0"}
	cmd.WaitDelay = time.Second
	var out bounded
	if tool != "gitleaks" {
		cmd.Stdout = &out
	}
	if binary != find(tool) {
		return unknown
	}
	err = cmd.Run()
	if ctx.Err() != nil {
		return unknown
	}
	if tool == "gitleaks" && cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == 23 {
		return Result{tool, "fail", "Findings in working tree"}
	}
	if err != nil || out.overflow {
		return unknown
	}
	switch tool {
	case "gitleaks":
		return Result{tool, "pass", "No working tree findings reported"}
	case "zizmor":
		var rows []struct{ Ident string }
		if json.Unmarshal(out.data.Bytes(), &rows) != nil || rows == nil {
			return unknown
		}
		for _, row := range rows {
			if row.Ident == "" {
				return unknown
			}
		}
		status := "pass"
		if len(rows) > 0 {
			status = "fail"
		}
		return Result{tool, status, fmt.Sprintf("%d findings in %d workflow files", len(rows), workflowCount)}
	case "scorecard":
		var report struct {
			Repo   struct{ Name string }
			Checks []struct {
				Name  string
				Score *int
			}
		}
		if json.Unmarshal(out.data.Bytes(), &report) != nil || report.Repo.Name != target || len(report.Checks) != 1 {
			return unknown
		}
		check := report.Checks[0]
		if check.Name != "Branch-Protection" || check.Score == nil || *check.Score < 0 || *check.Score > 10 {
			return unknown
		}
		status := "fail"
		if *check.Score == 10 {
			status = "pass"
		}
		return Result{tool, status, fmt.Sprintf("Public target %s / Branch-Protection %d/10", target, *check.Score)}
	}
	return unknown
}

type bounded struct {
	data     bytes.Buffer
	overflow bool
}

func (b *bounded) Write(p []byte) (int, error) {
	if b.data.Len()+len(p) > 1<<20 {
		b.overflow = true
		return 0, io.ErrShortWrite
	}
	return b.data.Write(p)
}

func workflows(root string) []string {
	dir := root
	for _, part := range []string{".github", "workflows"} {
		dir = filepath.Join(dir, part)
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() {
			return nil
		}
		if _, err := os.Lstat(filepath.Join(dir, ".git")); !os.IsNotExist(err) {
			return nil
		}
	}
	d, err := os.Open(dir)
	if err != nil {
		return nil
	}
	defer d.Close()
	names, err := d.Readdirnames(257)
	if err != nil || len(names) > 256 {
		return nil
	}
	var paths []string
	for _, name := range names {
		if !strings.HasSuffix(name, ".yml") && !strings.HasSuffix(name, ".yaml") {
			continue
		}
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Sys().(*syscall.Stat_t).Nlink != 1 {
			return nil
		}
		paths = append(paths, path)
	}
	return paths
}
