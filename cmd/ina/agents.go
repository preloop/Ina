package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"ina.sh/ina/internal/agentcfg"
	"ina.sh/ina/internal/catalog/local"
	"ina.sh/ina/internal/control"
	"ina.sh/ina/internal/governance"
	"ina.sh/ina/internal/pack"
	"ina.sh/ina/internal/plan"
	"ina.sh/ina/internal/report"
	"ina.sh/ina/internal/review"
	"ina.sh/ina/internal/scanners"
)

const agentsUsage = `ina agents ROOT [--user] [--repository] [--policy FILE] [--json] [--out DIR]
                [--sample FILE --revision SHA] [--scanners]
                [--scorecard github.com/OWNER/REPO --network]
Inspect agent configuration without running agents. Checkout only by default.
--user prompts before reading user and managed settings.
--repository adds fixed-path scan and local review signals.
--scanners requests local gitleaks and offline zizmor.
--scorecard requires a separate public network preview and confirmation.
--out writes private catalog.json, catalog.html and catalog.pdf under DIR.`

func confirmed(in *bufio.Reader, prompt io.Writer, question string) bool {
	if _, err := fmt.Fprint(prompt, question, " Type yes to confirm: "); err != nil {
		return false
	}
	answer, err := in.ReadString('\n')
	return err == nil && strings.TrimSpace(answer) == "yes"
}

func agents(args []string, input io.Reader, out, prompt io.Writer) int {
	flags := flag.NewFlagSet("agents", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	user := flags.Bool("user", false, "")
	repository := flags.Bool("repository", false, "")
	policy := flags.String("policy", "", "")
	sample := flags.String("sample", "", "")
	revision := flags.String("revision", "", "")
	scan := flags.Bool("scanners", false, "")
	scorecard := flags.String("scorecard", "", "")
	network := flags.Bool("network", false, "")
	asJSON := flags.Bool("json", false, "")
	parent := flags.String("out", "", "")
	var paths []string
	for len(args) > 0 {
		if err := flags.Parse(args); err != nil {
			fmt.Fprintln(out, agentsUsage)
			if err == flag.ErrHelp {
				return 0
			}
			return 2
		}
		args = flags.Args()
		if len(args) > 0 {
			paths = append(paths, args[0])
			args = args[1:]
		}
	}
	if len(paths) != 1 || *network != (*scorecard != "") || *network && !scanners.PublicTarget(*scorecard) ||
		(*sample != "") != (*revision != "") || *sample != "" && !regexp.MustCompile("^[0-9a-f]{40}$").MatchString(*revision) {
		fmt.Fprintln(out, agentsUsage)
		return 2
	}
	roots, err := plan.Roots(paths, "")
	if err != nil {
		fmt.Fprintln(prompt, "Choose a checkout outside excluded trees.")
		return 2
	}
	root, err := os.OpenRoot(roots[0])
	if err != nil {
		return 2
	}
	defer root.Close()
	var dest string
	if *parent != "" {
		dest, err = plan.Outside(*parent, roots)
		if err != nil {
			fmt.Fprintln(prompt, "Choose an output parent outside Git and the checkout.")
			return 2
		}
	}
	in := local.Input{Revision: *revision}
	if *policy != "" && !strictFile(*policy, 64<<10, &in.Policy) {
		fmt.Fprintln(prompt, "Invalid owner or exception file.")
		return 2
	}
	if input == nil {
		input = strings.NewReader("")
	}
	reader := bufio.NewReader(io.LimitReader(input, 256))
	inv := agentcfg.Inspect(root)
	if *user {
		if !confirmed(reader, prompt, "Include user and system-managed agent settings and instructions in this private report?") {
			return 2
		}
		home, err := os.UserHomeDir()
		if err != nil || !filepath.IsAbs(home) {
			return 2
		}
		system := "/etc/claude-code"
		if runtime.GOOS == "darwin" {
			system = "/Library/Application Support/ClaudeCode"
		}
		inv.AddUser(home, system)
	}
	in.Inventory = &inv
	if *repository {
		cache, err := os.UserCacheDir()
		if err != nil {
			return 2
		}
		state, err := plan.Outside(filepath.Join(cache, "ina-private-v1"), roots)
		if err != nil {
			return 2
		}
		now := time.Now().UTC()
		selected := pack.Preview(state, 0, now)
		if len(selected.Rules) == 0 {
			fmt.Fprintln(prompt, "No current scan pack. Fixed-path checks unavailable.")
		}
		in.Scan, _ = control.Evaluate(root, selected.Rules, now, nil)
		if in.Scan == nil {
			in.Scan = []control.Result{}
		}
		in.Review = review.Inspect(root, now)
	}
	if *sample != "" {
		info, err := os.Lstat(*sample)
		if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
			fmt.Fprintln(prompt, "Choose a regular decision sample up to 1 MiB.")
			return 2
		}
		receipt, err := governance.Evaluate(*sample, *revision, "local", time.Now().UTC())
		if err != nil {
			fmt.Fprintln(prompt, "Invalid sanitized decision sample.")
			return 2
		}
		in.Sample = &receipt
	}
	if *scan {
		in.Scanners = scanners.Local(context.Background(), roots[0])
	}
	if *network {
		if !confirmed(reader, prompt, "Scorecard will contact GitHub for public repository "+*scorecard+" and expose the requested name and connection metadata. No checkout files or account credentials supplied.") {
			return 2
		}
		in.Scanners = append(in.Scanners, scanners.Scorecard(context.Background(), *scorecard, true))
	}
	in.Collected = time.Now().UTC()
	c, err := local.Evaluate(in, in.Collected)
	if err != nil {
		fmt.Fprintln(prompt, "Cannot evaluate catalog. Check policy identifiers and exception dates.")
		return 2
	}
	if dest != "" {
		dir, err := report.NewDir(dest)
		if err != nil || report.WriteCatalog(dir, c) != nil {
			fmt.Fprintln(prompt, "Cannot write private reports.")
			return 5
		}
		fmt.Fprintln(prompt, "Private reports under output parent /", filepath.Base(dir))
	}
	if *asJSON {
		if json.NewEncoder(out).Encode(c) != nil {
			return 5
		}
		return 0
	}
	for _, section := range report.CatalogSections(c) {
		if strings.HasPrefix(section.Title, "Unknown / ") {
			continue
		}
		if _, err := fmt.Fprintln(out, section.Title); err != nil {
			return 5
		}
		for _, line := range section.Lines {
			if _, err := fmt.Fprintln(out, "  "+line); err != nil {
				return 5
			}
		}
	}
	return 0
}

func saveReviewCatalog(dir string, r review.Record) error {
	now, err := time.Parse(time.RFC3339, r.Time)
	if err != nil {
		return err
	}
	c, err := local.Evaluate(local.Input{Collected: now, Revision: r.SHA, Review: r.Findings}, now)
	if err != nil {
		return err
	}
	return report.WriteCatalog(dir, c)
}
