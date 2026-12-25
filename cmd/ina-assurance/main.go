package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"ina.sh/ina/internal/assurance"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "ina-assurance:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	flags := flag.NewFlagSet("ina-assurance", flag.ContinueOnError)
	input := flags.String("input", "", "path to the approved run JSON")
	out := flags.String("out", "", "new or empty output directory")
	key := flags.String("key", "", "path to the Ed25519 PKCS8 PEM signing key")
	publish := flags.Bool("publish", false, "explicitly approve writing public artifacts")
	// The flag package's diagnostics may include supplied values.
	flags.SetOutput(io.Discard)
	err := flags.Parse(args)
	if errors.Is(err, flag.ErrHelp) {
		flags.SetOutput(os.Stderr)
		flags.Usage()
		return nil
	}
	if err != nil || flags.NArg() != 0 {
		return errors.New("invalid command arguments; use -help for usage")
	}
	return assurance.Publish(*input, *out, *key, *publish)
}
