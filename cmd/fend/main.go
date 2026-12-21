// Command fend is the Fend command-line tool.
package main

import (
	"fmt"
	"io"
	"os"
)

// version is replaced at build time with -ldflags "-X main.version=v0.1.0".
var version = "dev"

const (
	exitOK    = 0
	exitUsage = 2
)

const usage = `Usage: fend <command>

Commands:
  version   Print the Fend version
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return exitUsage
	}

	switch args[0] {
	case "version":
		fmt.Fprintf(stdout, "fend %s\n", version)
		return exitOK
	default:
		fmt.Fprintf(stderr, "fend: unknown command %q\n\n%s", args[0], usage)
		return exitUsage
	}
}
