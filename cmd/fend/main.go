// Command fend is the Fend command-line tool.
package main

import (
	"fmt"
	"io"
	"os"
)

// version is replaced at build time with -ldflags "-X main.version=v0.1.0".
var version = "dev"

// Exit codes. Anything but exitOK must be treated as "do not trust the input".
const (
	exitOK      = 0 // allowed, or the command did what was asked
	exitFlagged = 1 // review or block
	exitUsage   = 2 // wrong usage, or the input was not scanned
)

const usage = `Usage: fend <command>

Commands:
  scan        Check text for prompt injection
  normalize   Show text the way the rules see it
  guard       Check an action of an agent before it runs
  version     Print the Fend version

fend scan      [--model] [--json] (--text "..." | file | -)
fend scan      [--model] --jsonl (file | -)
fend normalize (--text "..." | file | -)
fend normalize --jsonl (file | -)
fend guard     --tools FILE --state DIR

"-" reads standard input. --jsonl reads one {"id": ..., "text": ...} per line
and writes one result per line. In Windows PowerShell give a file name, not "-":
its pipe turns hidden characters into "?" before fend can see them.

--model also asks the model in sidecar/, which has to be running. Without it only
the rules are used, and they know wordings, not meaning.

guard reads one Claude Code hook event from standard input and answers in the
same format: {} when it has nothing against the action, or a question.

Exit codes: 0 allow, 1 review or block, 2 usage or error. guard uses 0 for every
answer, and 2 when the action must not run.
`

// streams are where a command reads its input and writes its results.
type streams struct {
	in  io.Reader
	out io.Writer
	err io.Writer
}

func main() {
	os.Exit(run(os.Args[1:], streams{in: os.Stdin, out: os.Stdout, err: os.Stderr}))
}

func run(args []string, std streams) int {
	if len(args) == 0 {
		fmt.Fprint(std.err, usage)
		return exitUsage
	}

	command, rest := args[0], args[1:]
	switch command {
	case "scan":
		return runScan(rest, std)
	case "normalize":
		return runNormalize(rest, std)
	case "guard":
		return runGuard(rest, std)
	case "version":
		fmt.Fprintf(std.out, "fend %s\n", version)
		return exitOK
	case "help", "-h", "--help":
		fmt.Fprint(std.out, usage)
		return exitOK
	default:
		fmt.Fprintf(std.err, "fend: unknown command %q\n\n%s", command, usage)
		return exitUsage
	}
}
