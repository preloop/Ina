// Package evidencecmd provides shared command handling for both Ina entry points.
package evidencecmd

import (
	"bytes"
	"errors"
	"flag"
	"io"
	"os"

	"ina.sh/ina/internal/buyer"
)

const maxInput = 16 << 20

// Run executes the offline command.
func Run(args []string, stdout io.Writer) error {
	flags := flag.NewFlagSet("ina-evidence", flag.ContinueOnError)
	input := flags.String("input", "", "path to a public assurance run JSON file")
	out := flags.String("out", "", "new HTML file to write; standard output when empty")
	// The flag package's diagnostics may include supplied values.
	flags.SetOutput(io.Discard)
	err := flags.Parse(args)
	if errors.Is(err, flag.ErrHelp) {
		flags.SetOutput(os.Stderr)
		flags.Usage()
		return nil
	}
	if err != nil || flags.NArg() != 0 || *input == "" {
		return errors.New("invalid command arguments; use -help for usage")
	}
	file, err := os.Open(*input)
	if err != nil {
		return errors.New("cannot read the input file")
	}
	defer file.Close()
	payload, err := io.ReadAll(io.LimitReader(file, maxInput+1))
	if err != nil {
		return errors.New("cannot read the input file")
	}
	if len(payload) > maxInput {
		return errors.New("input is larger than 16 MiB")
	}
	var page bytes.Buffer
	if err := buyer.Render(&page, payload); err != nil {
		return err
	}
	if *out == "" {
		_, err = stdout.Write(page.Bytes())
		return err
	}
	// Never replace an existing file.
	target, err := os.OpenFile(*out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return errors.New("cannot create the output file; it must not already exist")
	}
	if _, err := target.Write(page.Bytes()); err != nil {
		target.Close()
		return errors.New("cannot write the output file")
	}
	return target.Close()
}
