// Package readinesscmd provides shared command handling for both Ina entry points.
package readinesscmd

import (
	"errors"
	"flag"
	"io"
	"os"
	"time"

	"ina.sh/ina/internal/readiness"
	"ina.sh/ina/internal/readinesspkg"
)

const usage = `usage:
  ina readiness starter                      print a starter input to edit
  ina readiness demo [-input]                print the demo report or its input
  ina readiness workbook -input FILE [-out FILE]
  ina readiness report -input FILE [-out FILE]
  ina readiness next -input FILE [-out FILE]
  ina readiness export -input FILE -out FILE.zip -recipient reviewer-001 -expires YYYY-MM-DD
  ina readiness verify -input FILE.zip -recipient reviewer-001`

// Run executes the offline command.
func Run(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	flags := flag.NewFlagSet("ina-readiness", flag.ContinueOnError)
	// The flag package's diagnostics may include supplied values.
	flags.SetOutput(io.Discard)
	switch args[0] {
	case "-h", "--help":
		_, err := io.WriteString(out, usage+"\n")
		return err
	case "starter":
		if len(args) != 1 {
			return errors.New(usage)
		}
		_, err := out.Write(readiness.Starter)
		return err
	case "demo":
		input := flags.Bool("input", false, "")
		if flags.Parse(args[1:]) != nil || flags.NArg() != 0 {
			return errors.New(usage)
		}
		if *input {
			_, err := out.Write(readiness.Demo)
			return err
		}
		return render("report", readiness.Demo, "", out)
	case "report", "workbook", "next":
		input := flags.String("input", "", "")
		dest := flags.String("out", "", "")
		if flags.Parse(args[1:]) != nil || flags.NArg() != 0 || *input == "" {
			return errors.New(usage)
		}
		data, err := read(*input)
		if err != nil {
			return err
		}
		return render(args[0], data, *dest, out)
	case "export", "verify":
		input := flags.String("input", "", "")
		recipient := flags.String("recipient", "", "")
		var dest, expiry string
		if args[0] == "export" {
			flags.StringVar(&dest, "out", "", "")
			flags.StringVar(&expiry, "expires", "", "")
		}
		if flags.Parse(args[1:]) != nil || flags.NArg() != 0 || *input == "" || *recipient == "" {
			return errors.New(usage)
		}
		if args[0] == "verify" {
			if err := readinesspkg.Verify(*input, *recipient, time.Now()); err != nil {
				return err
			}
			_, err := io.WriteString(out, "Checksums, recipient alias and expiry checked locally. First-party readiness only. Identity and evidence were not verified.\n")
			return err
		}
		if dest == "" || expiry == "" {
			return errors.New(usage)
		}
		data, err := read(*input)
		if err != nil {
			return err
		}
		if err := readinesspkg.Export(data, dest, *recipient, expiry, time.Now()); err != nil {
			return err
		}
		_, err = io.WriteString(out, "Created a redacted first-party readiness ZIP and local access history. Review before sharing. Nothing uploaded.\n")
		return err
	}
	return errors.New(usage)
}

func render(command string, data []byte, dest string, out io.Writer) error {
	in, err := readiness.Parse(data)
	if err != nil {
		return err
	}
	var content string
	switch command {
	case "workbook":
		content = readiness.Workbook(in)
	case "next":
		content = readiness.Next(in)
	default:
		content = readiness.Render(in)
	}
	if dest != "" {
		return write(content, dest)
	}
	_, err = io.WriteString(out, content)
	return err
}

func read(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("could not open the input file")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, readiness.MaxInputBytes+1))
	if err != nil {
		return nil, errors.New("could not read the input file")
	}
	return data, nil
}

// write creates a private report without replacing an existing file.
func write(content, path string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return errors.New("could not create the output file; it must not already exist")
	}
	if _, err := io.WriteString(f, content); err != nil {
		f.Close()
		return errors.New("could not write the report")
	}
	if err := f.Close(); err != nil {
		return errors.New("could not write the report")
	}
	return nil
}
