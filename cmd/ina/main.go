package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"ina.sh/ina/internal/agent"
	"ina.sh/ina/internal/catalog"
	"ina.sh/ina/internal/control"
	"ina.sh/ina/internal/evidencecmd"
	"ina.sh/ina/internal/governance"
	"ina.sh/ina/internal/pack"
	"ina.sh/ina/internal/plan"
	"ina.sh/ina/internal/readinesscmd"
	"ina.sh/ina/internal/report"
)

const version = "ina 0.1.0-beta"

const usage = version + `
  ina readiness starter|demo|report -input FILE [-out FILE]
  ina evidence -input RUN.json [-out REPORT.html]
  ina governance -input SAMPLE.json -out REPORT.html
                 [-hosted-evidence RECORD.json -oss-sha SHA [-as-of UTC]]
  ina engagement --help                      Record an outside assessment and its findings
  ina agents ROOT [options]                 Check coding agent configuration locally
  ina controls check -input FILE            Evaluate a control-v2 file locally
  ina catalog                                Print the control catalog as JSON
  ina start                                  Review local Git projects interactively
  ina scan ROOT... [options]                 Build a private evidence report
  ina ci ROOT [--markdown] [--out DIR] [--revision SHA] [--dirty STATE] [--pin VERSION] [--dependency-free]
                                            Gate offline. --markdown prints only the comment summary
  ina pentest scope|run|retest|eval          Assess your own app with a local model (ina pentest help)
  ina compare BEFORE_MANIFEST AFTER_MANIFEST  Show control and evidence changes
  ina verify RECEIPT PUBLIC_KEY              Verify a hosted Ed25519 receipt offline
  ina doctor | ina telemetry on|off|status | ina --version

CI exits: 0 clear, 1 failed control, 2 usage, 3 incomplete, 4 PDF, 5 output,
          6 unknown mandatory control. Output errors take priority.
Compare exits: 0 no regression, 1 regression, 2 invalid input, 3 incomparable.
Verify exits: 0 valid signature and report, 1 invalid signature, 2 invalid input.

Scan options:
  --plan                    inspect only; --under DIR discovers Git roots
  --agent none|codex|claude --data local --budget 0
  --agent local --data summary --budget 1 --reviewer PATH --sha256 DIGEST
  --export-review           save redacted request and offline prompt locally
  --import-review           read cited response from stdin with --yes
  --offline                 prohibit all requests (default local)
  --refresh HTTPS_URL       opt in to a signed update check instead
  --pin VERSION             require the selected local version
  --out DIR                 existing parent outside checkouts
  --revision SHA --dirty yes|no|unknown   single-root declarations
  --dependency-free         exclude lock control with this justification
  --yes                     noninteractive; requires explicit policy and roots

Share local counts at https://ina.sh/share. Hosted reports can link an expiring badge.
Badge URL: https://ina.sh/api/v1/projects/SLUG/badge.svg`

func main() { os.Exit(run(os.Args[1:], os.Stdin, os.Stdout)) }

func run(args []string, input io.Reader, out io.Writer) int {
	return execute(args, input, out, &http.Transport{})
}

func execute(args []string, input io.Reader, out io.Writer, transport http.RoundTripper) int {
	if len(args) == 0 && terminal(input) || len(args) == 1 && args[0] == "start" {
		return start(input, out, transport)
	}
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		fmt.Fprintln(out, usage)
		return 0
	}
	if len(args) == 2 && (args[1] == "--help" || args[1] == "-h") {
		switch args[0] {
		case "start", "scan", "ci", "compare", "verify":
			fmt.Fprintln(out, usage)
			return 0
		}
	}
	switch args[0] {
	case "engagement":
		return runEngagement(args[1:], out)
	case "controls":
		return controls(args[1:], out, time.Now().UTC())
	case "agents":
		return agents(args[1:], input, out, os.Stderr)
	case "readiness", "evidence", "governance":
		command := readinesscmd.Run
		if args[0] == "evidence" {
			command = evidencecmd.Run
		} else if args[0] == "governance" {
			command = governance.Run
		}
		if err := command(args[1:], out); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		return 0
	case "catalog":
		if len(args) != 1 {
			return 2
		}
		c, err := catalog.Load()
		if err != nil || json.NewEncoder(out).Encode(c) != nil {
			return 1
		}
		return 0
	case "--version", "version":
		if len(args) == 1 {
			fmt.Fprintln(out, version)
			return 0
		}
	case "pentest":
		return pentestCommand(args[1:], input, out)
	case "compare":
		return compare(args[1:], out)
	case "verify":
		return verify(args[1:], out)
	}
	if args[0] == "doctor" {
		for _, family := range []string{"codex", "claude"} {
			probe := agent.Inspect(family)
			fmt.Fprintf(out, "%s version %s: %s\n", family, probe.Version, probe.Status)
		}
		fmt.Fprintln(out, "Inventory v1.1 available; no shell, MCP or inference.")
		return 0
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return 2
	}
	state, err := plan.Outside(filepath.Join(cache, "ina-private-v1"), nil)
	if err != nil {
		return 2
	}
	if args[0] == "telemetry" && len(args) == 2 {
		return telemetry(state, args[1], out)
	}
	ci := args[0] == "ci"
	if args[0] != "scan" && !ci {
		fmt.Fprintln(out, usage)
		return 2
	}
	flags := flag.NewFlagSet("scan", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	preview := flags.Bool("plan", false, "")
	under := flags.String("under", "", "")
	family := flags.String("agent", "none", "")
	policy := flags.String("data", "local", "")
	budget := flags.Int("budget", 0, "")
	offline := flags.Bool("offline", ci, "")
	refresh := flags.String("refresh", "", "")
	pin := flags.Int("pin", 0, "")
	parent := flags.String("out", state, "")
	yes := flags.Bool("yes", ci, "")
	revision := flags.String("revision", "unknown", "")
	dirty := flags.String("dirty", "unknown", "")
	free := flags.Bool("dependency-free", false, "")
	exportReview := flags.Bool("export-review", false, "")
	importReview := flags.Bool("import-review", false, "")
	reviewer := flags.String("reviewer", "", "")
	digest := flags.String("sha256", "", "")
	var gate ciGate
	if ci {
		flags.BoolVar(&gate.markdown, "markdown", false, "")
	}
	var paths []string
	for rest := args[1:]; len(rest) > 0; {
		if err := flags.Parse(rest); err != nil {
			fmt.Fprintln(out, usage)
			return 2
		}
		rest = flags.Args()
		if len(rest) > 0 {
			paths = append(paths, rest[0])
			rest = rest[1:]
		}
	}
	supplied := map[string]bool{}
	flags.Visit(func(option *flag.Flag) { supplied[option.Name] = true })
	if ci {
		if len(paths) != 1 {
			fmt.Fprintln(out, "Usage: ina ci ROOT [--markdown] [--out DIR] [--revision SHA] [--dirty STATE] [--pin VERSION] [--dependency-free]")
			return 2
		}
		for option := range supplied {
			switch option {
			case "markdown", "out", "revision", "dirty", "pin", "dependency-free":
			default:
				fmt.Fprintf(out, "The ci command does not accept --%s. See ina ci --help.\n", option)
				return 2
			}
		}
		if gate.markdown {
			gate.output, out = out, io.Discard
		}
	}
	local := *family == "local"
	explicit := ci || supplied["agent"] && supplied["data"] && supplied["budget"] && *under == ""
	deterministic := (*family == "none" || *family == "claude" || *family == "codex") && *policy == "local" && *budget == 0 && *reviewer == "" && *digest == ""
	isolated := local && *policy == "summary" && *budget == 1 && filepath.IsAbs(*reviewer) && filepath.Base(*reviewer) == "ina-review" && regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(*digest)
	if *yes && !explicit || !deterministic && !isolated || *pin < 0 || *refresh != "" && (*offline || *pin != 0) || *importReview && (!*yes || *family != "none") {
		fmt.Fprintln(out, usage)
		return 2
	}
	roots, err := plan.Roots(paths, *under)
	if err != nil {
		fmt.Fprintln(out, "Choose explicit accessible project directories, not home or excluded trees.")
		return 2
	}
	if len(roots) > 1 && (*revision != "unknown" || *dirty != "unknown") || !regexp.MustCompile(`^(unknown|[a-f0-9]{40}|[a-f0-9]{64})$`).MatchString(*revision) || *dirty != "unknown" && *dirty != "yes" && *dirty != "no" {
		return 2
	}
	dest, err := plan.Outside(*parent, roots)
	if err != nil {
		fmt.Fprintln(out, "Output must be outside checkouts.")
		return 2
	}
	if _, err := plan.Outside(state, roots); err != nil {
		return 2
	}
	if (local || *importReview) && len(roots) != 1 {
		return 2
	}
	if local {
		resolved, err := plan.Outside(*reviewer, roots)
		if err != nil || filepath.Base(resolved) != "ina-review" {
			return 2
		}
		*reviewer = resolved
		fmt.Fprintf(out, "One offline sandbox invocation: %q SHA256 %s; control IDs, states and evidence IDs only.\n", resolved, *digest)
	}
	if *exportReview {
		fmt.Fprintln(out, "Export review-request.json and review-prompt.txt for manual offline review.")
	}
	if *importReview {
		fmt.Fprintln(out, "Import review from stdin; validated suggestions only.")
	}
	if *refresh != "" {
		endpoint, err := url.Parse(*refresh)
		if err != nil || endpoint.Scheme != "https" || endpoint.Host == "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" {
			return 2
		}
		fmt.Fprintf(out, "Opt-in GET %q: pack validator and connection metadata only; newer signed version allowed.\n", endpoint.String())
	} else {
		fmt.Fprintln(out, "Outbound: none. Freshness unknown.")
	}
	probe := agent.Inspect(*family)
	now := time.Now().UTC()
	selected := pack.Preview(state, *pin, now)
	if local {
		probe.Status = "local only; skipped if sandbox or verification fails"
	}
	fmt.Fprintf(out, "Pack %d (%s); agent %s: %s; remote destination none, maximum calls %d, hosted cost 0.\n", selected.Version, selected.Digest, *family, probe.Status, *budget)
	fmt.Fprintln(out, "Fixed evidence paths at root and under cli/, backend/, frontend/, .github/ and docs/. No recursive search or link traversal.")
	exclude := map[string]string{}
	if *free {
		exclude["lock"] = "Declared dependency-free by operator"
		fmt.Fprintln(out, "Excluded lock: declared dependency-free.")
	}
	identities := make([]os.FileInfo, len(roots))
	for index, root := range roots {
		identities[index], err = os.Lstat(root)
		if err != nil || !identities[index].IsDir() {
			return 2
		}
		fmt.Fprintf(out, "Project %d: %q\n", index+1, root)
	}
	fmt.Fprintf(out, "Output parent: %q\n", dest)
	if *preview {
		return 0
	}
	if !*yes {
		file, ok := input.(*os.File)
		if !ok {
			return 2
		}
		info, err := file.Stat()
		if err != nil || info.Mode()&os.ModeCharDevice == 0 {
			fmt.Fprintln(out, "Noninteractive: supply explicit roots, --yes --agent none --data local --budget 0")
			return 2
		}
		fmt.Fprint(out, "Type yes to confirm all listed roots and policy: ")
		answer, _ := bufio.NewReader(input).ReadString('\n')
		if strings.TrimSpace(answer) != "yes" {
			return 2
		}
	}
	if private(state) != nil {
		return 2
	}
	dir, err := report.NewDir(dest)
	if err != nil {
		fmt.Fprintln(out, "Cannot create private run directory.")
		return 2
	}
	now = time.Now().UTC()
	actual := pack.Load(state, *refresh, *pin, now, transport)
	if *refresh == "" && actual.Digest != selected.Digest {
		actual = pack.Selection{Freshness: "unknown"}
	}
	fmt.Fprintf(out, "Run: %q\n", dir)
	overview := []report.Section{{Title: "Private overview", Lines: []string{report.Limits}}}
	exit := 0
	for index, path := range roots {
		label := fmt.Sprintf("project-%d", index+1)
		folder := filepath.Join(dir, label)
		manifest := report.Manifest{Schema: 1, Evaluator: "1.1", Scope: label + " / fixed-path inventory v1.1; operator-supplied revision and dirty state, not Git-verified", Revision: *revision, Dirty: *dirty, Agent: *family, Analysis: probe.Status, Limitations: report.Limits, Time: now, Pack: actual}
		root, err := os.OpenRoot(path)
		if err == nil {
			if info, err := root.Stat("."); err == nil && os.SameFile(info, identities[index]) {
				manifest.Results, manifest.Complete = control.Evaluate(root, actual.Rules, now, exclude)
			}
			root.Close()
		}
		manifest.Summary = control.Count(manifest.Results, manifest.Complete)
		request := agent.Summary(manifest.Results)
		if *importReview || local {
			if local && manifest.Complete {
				manifest.Suggestions = request.Local(context.Background(), *reviewer, *digest, dir)
			} else if *importReview {
				manifest.Suggestions = request.Validate(input)
				manifest.Agent = "manual import"
			}
			if len(manifest.Suggestions) == 0 {
				manifest.Analysis = "Skipped: unavailable isolation, timeout or no valid cited response"
				if *importReview {
					exit = max(exit, 2)
				}
			} else {
				manifest.Analysis = "Validated cited suggestions only"
			}
			fmt.Fprintln(out, manifest.Analysis)
		}
		status := fmt.Sprintf("%s | Verified %s | Coverage %s | Failed %d | Unknown %d", manifest.Outcome(), manifest.Summary.Verified, manifest.Summary.Coverage, manifest.Summary.Failed, manifest.Summary.Unknown)
		if manifest.Summary.Failed > 0 {
			exit = max(exit, 1)
		}
		if !manifest.Complete {
			exit = max(exit, 3)
		}
		if err = os.Mkdir(folder, 0700); err == nil {
			err = report.Write(folder, manifest)
			if *exportReview {
				if reviewErr := writeReview(folder, request); reviewErr != nil {
					err = reviewErr
				}
			}
		}
		if err == report.ErrPDF {
			exit = max(exit, 4)
			status += " | PDF unavailable"
		} else if err != nil {
			exit = 5
			status += " | Output failed"
		}
		fmt.Fprintln(out, label, status)
		for _, blocker := range manifest.Summary.Blockers {
			fmt.Fprintln(out, "BLOCKED:", blocker)
		}
		for _, result := range manifest.Results {
			if result.Next != "" {
				fmt.Fprintf(out, "Next (%s): %s\n", result.ID, result.Next)
			}
		}
		if ci {
			gate.manifest = manifest
			if exit != 4 && exit != 5 {
				exit = ciStatus(manifest)
			}
		}
		overview = append(overview, report.Section{Title: label, Lines: append([]string{status}, manifest.Summary.Blockers...)})
	}
	if pack.Atomic(filepath.Join(dir, "index.html"), report.HTML(overview)) != nil {
		exit = 5
	}
	if gate.markdown {
		return gate.writeSummary(exit)
	}
	if ci {
		fmt.Fprintf(out, "CI exit %d (see ina ci --help).\n", exit)
	} else {
		fmt.Fprintln(out, "Open index.html in the run directory. To share local counts, visit https://ina.sh/share.")
	}
	return exit
}

func private(dir string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return os.ErrPermission
	}
	return nil
}

func telemetry(dir, action string, out io.Writer) int {
	path := filepath.Join(dir, "consent")
	switch action {
	case "on":
		if private(dir) != nil || pack.Atomic(path, []byte("on\n")) != nil {
			return 2
		}
	case "off":
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return 2
		}
	case "status":
	default:
		return 2
	}
	_, err := os.Lstat(path)
	fmt.Fprintf(out, "Local consent: %t. No event collection or delivery in this build.\n", err == nil)
	return 0
}
