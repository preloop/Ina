// Command ina-assess emits a local assessment for review before publication.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"ina.sh/ina/internal/review"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	if len(args) != 1 || args[0] == "" {
		return errors.New("usage: ina-assess ROOT")
	}
	record, err := review.Assess(args[0])
	if err != nil {
		return errors.New("ina-assess: could not assess the checkout")
	}
	if err := json.NewEncoder(out).Encode(record); err != nil {
		return errors.New("ina-assess: could not write the assessment")
	}
	return nil
}
