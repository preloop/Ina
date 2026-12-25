package control

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

var IDs = []string{"lock", "ci", "policy", "provenance", "restore"}

type Rule struct {
	ID        string
	Mandatory bool
	Next      string
}
type Evidence struct{ ID, Digest string }
type Result struct {
	ID, Status, Reason, Next string
	Mandatory                bool
	Evidence                 []Evidence
}
type Summary struct {
	Applicable, Passed, Failed, Unknown, Excluded int
	Verified, Coverage                            string
	Blockers                                      []string
}

func Count(results []Result, complete bool) Summary {
	totals := Summary{Verified: "no score", Coverage: "no score"}
	if !complete {
		totals.Blockers = append(totals.Blockers, "incomplete evaluation")
	}
	for _, result := range results {
		switch result.Status {
		case "excluded":
			totals.Excluded++
			continue
		case "pass":
			totals.Passed++
		case "fail":
			totals.Failed++
		default:
			totals.Unknown++
		}
		totals.Applicable++
		if result.Mandatory && result.Status != "pass" {
			totals.Blockers = append(totals.Blockers, result.ID+": "+result.Status)
		}
	}
	if totals.Applicable > 0 {
		totals.Verified = fmt.Sprintf("%d/%d", totals.Passed, totals.Applicable)
		totals.Coverage = fmt.Sprintf("%.1f%%", 100*float64(totals.Passed+totals.Failed)/float64(totals.Applicable))
	}
	return totals
}

const ciRecord = "ina-ci.txt"

func lockPaths() []string {
	var paths []string
	for _, prefix := range []string{"", "cli/", "backend/", "frontend/"} {
		for _, name := range []string{"go.sum", "Cargo.lock", "package-lock.json", "yarn.lock", "pnpm-lock.yaml", "poetry.lock", "uv.lock"} {
			paths = append(paths, prefix+name)
		}
	}
	return paths
}

var files = map[string][]string{
	"lock": lockPaths(),
	"ci": {".gitlab-ci.yml", ciRecord, ".github/workflows/ci.yml",
		".github/workflows/ci.yaml", ".github/workflows/test.yml"},
	"policy":     {"SECURITY.md", ".github/SECURITY.md", "docs/SECURITY.md"},
	"provenance": {"ina-provenance.txt"},
	"restore":    {"ina-restore.txt"},
}

func ValidEvidenceID(controlID, evidenceID string) bool {
	for index := range files[controlID] {
		if evidenceID == fmt.Sprintf("%s-%d", controlID, index+1) {
			return true
		}
	}
	return false
}

func Digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func read(root *os.Root, name string) ([]byte, error) {
	if parent, rest, nested := strings.Cut(name, "/"); nested {
		info, err := root.Lstat(parent)
		if os.IsNotExist(err) {
			return nil, nil
		}
		if err != nil || !info.IsDir() {
			return nil, os.ErrInvalid
		}
		child, err := root.OpenRoot(parent)
		if err != nil {
			return nil, err
		}
		defer child.Close()
		actual, err := child.Stat(".")
		if err != nil || !os.SameFile(info, actual) {
			return nil, os.ErrInvalid
		}
		if _, err := child.Lstat(".git"); !os.IsNotExist(err) {
			return nil, os.ErrInvalid
		}
		return read(child, rest)
	}
	info, err := root.Lstat(name)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Sys().(*syscall.Stat_t).Nlink != 1 || info.Size() > 1<<20 {
		return nil, os.ErrInvalid
	}
	file, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	actual, err := file.Stat()
	if err != nil || !os.SameFile(info, actual) {
		return nil, os.ErrInvalid
	}
	data, err := io.ReadAll(io.LimitReader(file, 1<<20+1))
	if err != nil || len(data) > 1<<20 {
		return nil, os.ErrInvalid
	}
	return data, nil
}

var provenance = regexp.MustCompile(`^revision [a-f0-9]{40,64}\nartifact-sha256 [a-f0-9]{64}\n$`)

func evaluateCI(result *Result, configured bool, record string) {
	switch {
	case strings.Contains("\n"+record+"\n", "\nfail\n"):
		result.Status = "fail"
		result.Reason = "Recorded failure overrides success"
		result.Next = "Resolve the failed checks and rerun them. " + result.Next
	case !configured:
		if record == "checks-configured\npass\n" {
			result.Reason = "Recorded pass without configuration"
		}
		result.Next += " Add .gitlab-ci.yml or .github/workflows/ci.yml."
	case record == "checks-configured\npass\n":
		result.Status = "pass"
		result.Reason = "CI file, check declaration and recorded pass present"
		return
	default:
		result.Reason = "CI configuration present; execution unknown"
	}
	result.Next += " In root ina-ci.txt write checks-configured then pass on separate LF-terminated lines only after success; record fail on failure."
}

func Evaluate(root *os.Root, rules []Rule, now time.Time, exclude map[string]string) ([]Result, bool) {
	var results []Result
	complete := len(rules) > 0
	for _, rule := range rules {
		result := Result{ID: rule.ID, Mandatory: rule.Mandatory, Next: rule.Next, Status: "unknown", Reason: "No recognized record"}
		if reason := exclude[rule.ID]; reason != "" {
			result.Status = "excluded"
			result.Reason = reason
			result.Next = ""
			results = append(results, result)
			continue
		}
		invalid := false
		var configured bool
		var record string
		for index, name := range files[rule.ID] {
			data, err := read(root, name)
			if err != nil {
				invalid = true
				continue
			}
			if len(data) == 0 || strings.TrimSpace(string(data)) == "" {
				continue
			}
			result.Evidence = append(result.Evidence, Evidence{fmt.Sprintf("%s-%d", rule.ID, index+1), Digest(data)})
			switch rule.ID {
			case "lock":
				result.Status = "pass"
				result.Reason = "Lock evidence present; contents not validated"
			case "policy":
				result.Status = "pass"
				result.Reason = "Policy file present; publication not verified"
			case "ci":
				if name == ciRecord {
					record = string(data)
				} else {
					configured = true
				}
			case "provenance":
				if provenance.Match(data) {
					result.Status = "pass"
					result.Reason = "Revision and artifact recorded; binding and deployment unverified"
				}
			case "restore":
				date, err := time.Parse("2006-01-02\n", string(data))
				if err == nil && !date.After(now) {
					result.Status = "pass"
					result.Reason = "Rehearsal recorded within 90 days"
					if now.Sub(date) >= 91*24*time.Hour {
						result.Status = "fail"
						result.Reason = "Rehearsal older than 90 days"
					}
				}
			}
		}
		switch rule.ID {
		case "ci":
			evaluateCI(&result, configured, record)
		case "lock":
			result.Next += " Check the root, cli/, backend/ or frontend/ for a supported lockfile."
		case "policy":
			result.Next += " Place SECURITY.md at the root, in .github/ or in docs/."
		}
		if invalid {
			complete = false
			result.Next = "Check path safety, Git boundaries, readability and the 1 MiB limit. " + result.Next
			if result.Status != "fail" {
				result.Status = "unknown"
				result.Reason = "Unsafe, unreadable or oversized evidence skipped"
			}
		}
		if result.Status == "pass" {
			result.Next = ""
		}
		results = append(results, result)
	}
	return results, complete
}

// ReadEvidence applies the fixed-path inventory's file and Git boundary checks.
// A missing path returns nil, nil. Callers must supply a local relative path.
func ReadEvidence(root *os.Root, name string) ([]byte, error) {
	if !filepath.IsLocal(name) || filepath.Clean(name) != name {
		return nil, os.ErrInvalid
	}
	return read(root, name)
}
