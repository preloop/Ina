// Command ina-weekly-review compares offline weekly engine snapshots.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"ina.sh/ina/internal/governance"
)

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "ina-weekly-review:", err)
		os.Exit(1)
	}
}

func run(args []string, in io.Reader, out, stderr io.Writer) error {
	flags := flag.NewFlagSet("ina-weekly-review", flag.ContinueOnError)
	flags.SetOutput(stderr)
	previousPath := flags.String("previous", "", "optional previous engine output JSON file")
	path := flags.String("governance", "", "optional sanitized governance sample JSON file")
	evidence := flags.String("hosted-evidence", "", "version 2 record for the governance sample")
	sha := flags.String("oss-sha", "", "current full source SHA for governance")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	current, err := readSnapshot(in)
	if err != nil {
		return fmt.Errorf("current snapshot: %w", err)
	}
	var previous *snapshot
	if *previousPath != "" {
		file, err := os.Open(*previousPath)
		if err != nil {
			return fmt.Errorf("open previous snapshot: %w", err)
		}
		defer file.Close()
		prior, err := readSnapshot(file)
		if err != nil {
			return fmt.Errorf("previous snapshot: %w", err)
		}
		if prior.service != current.service {
			return errors.New("previous snapshot must be for the same service")
		}
		if prior.week > current.week || !prior.asOf.Before(current.asOf) {
			return errors.New("previous snapshot must precede the current snapshot")
		}
		previous = &prior
	}
	result := review(current, previous)
	var requested, hosted bool
	flags.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "governance", "oss-sha":
			requested = true
		case "hosted-evidence":
			hosted = true
		}
	})
	if requested || hosted {
		var receipt governance.Receipt
		if hosted {
			receipt, err = governance.EvaluateHosted(*path, *evidence, *sha, current.service, current.asOf)
			result.VerifiedHostedSamples = new(int)
			if receipt.HostedCoverage {
				*result.VerifiedHostedSamples = 1
			}
		} else {
			receipt, err = governance.Evaluate(*path, *sha, current.service, current.asOf)
		}
		if err != nil {
			return err
		}
		result.Governance = &receipt
		result.SuggestedImprovement = governanceSuggestion(receipt)
	}
	return json.NewEncoder(out).Encode(result)
}
