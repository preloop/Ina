// Command ina-evidence renders a public assurance run as an offline HTML
// page organized by buyer question.
package main

import (
	"fmt"
	"io"
	"os"

	"ina.sh/ina/internal/evidencecmd"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "ina-evidence:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	return evidencecmd.Run(args, out)
}
