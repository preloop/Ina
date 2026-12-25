// Command ina-readiness writes a private SOC 2 readiness worksheet report from
// a local JSON input. It works offline and makes no compliance statement.
package main

import (
	"fmt"
	"io"
	"os"

	"ina.sh/ina/internal/readinesscmd"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "ina-readiness:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	return readinesscmd.Run(args, out)
}
