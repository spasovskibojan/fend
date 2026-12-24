package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"strings"

	"github.com/spasovskibojan/fend/internal/classifier"
	"github.com/spasovskibojan/fend/internal/policy"
	"github.com/spasovskibojan/fend/internal/scan"
	"github.com/spasovskibojan/fend/internal/score"
	"github.com/spasovskibojan/fend/policies"
)

// scanLine is one line of JSONL output: a result, or why there is none.
type scanLine struct {
	ID json.RawMessage `json:"id,omitempty"`
	*scan.Result
	Error string `json:"error,omitempty"`
}

func runScan(args []string, std streams) int {
	opts, err := parseOptions("scan", args, func(flags *flag.FlagSet, opts *options) {
		flags.BoolVar(&opts.json, "json", false, "")
		flags.BoolVar(&opts.model, "model", false, "")
	})
	if err != nil {
		return usageError(std, err)
	}
	scanner, err := newScanner(opts.model)
	if err != nil {
		return fail(std, err)
	}

	if opts.jsonl {
		return scanRecords(scanner, opts.path, std)
	}
	return scanOne(scanner, opts, std)
}

// sidecarAddress is a variable for the tests.
var sidecarAddress = "http://127.0.0.1:8765"

func newScanner(useModel bool) (*scan.Scanner, error) {
	loaded, err := policy.Load(policies.Default)
	if err != nil {
		return nil, err
	}
	scanner, err := scan.New(loaded)
	if err != nil || !useModel {
		return scanner, err
	}
	return scanner.WithClassifier(classifier.New(sidecarAddress))
}

func scanOne(scanner *scan.Scanner, opts options, std streams) int {
	text, err := inputText(opts, std)
	if err != nil {
		return fail(std, err)
	}
	result, err := scanner.Scan(text)
	if err != nil {
		return fail(std, err)
	}

	if opts.json {
		err = writeJSON(std.out, result)
	} else {
		err = writeReport(std.out, result)
	}
	if err != nil {
		return fail(std, err)
	}
	return exitFor(result.Verdict)
}

// scanRecords scans every line. A text that is too large gets an error line and
// the run goes on; the exit code still says that not everything was scanned.
func scanRecords(scanner *scan.Scanner, path string, std streams) int {
	source, err := open(path, std.in)
	if err != nil {
		return fail(std, err)
	}
	defer source.Close()

	exit := exitOK
	err = readRecords(source, func(next record) error {
		line := scanLine{ID: next.ID}
		result, err := scanner.Scan(*next.Text)
		if errors.Is(err, scan.ErrTooLarge) {
			line.Error = err.Error()
			exit = exitUsage
		} else if err != nil {
			return err
		} else {
			line.Result = &result
			exit = max(exit, exitFor(result.Verdict))
		}
		return writeJSON(std.out, line)
	})
	if err != nil {
		return fail(std, err)
	}
	return exit
}

func exitFor(verdict score.Verdict) int {
	if verdict == score.Allow {
		return exitOK
	}
	return exitFlagged
}

// inputText is the text given with --text, in a file, or on standard input.
func inputText(opts options, std streams) (string, error) {
	if !opts.hasText {
		return readDocument(opts.path, std.in)
	}
	if strings.TrimSpace(opts.text) == "" {
		return "", errEmpty
	}
	return opts.text, nil
}

func usageError(std streams, err error) int {
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(std.out, usage)
		return exitOK
	}
	printError(std, err)
	fmt.Fprintf(std.err, "\n%s", usage)
	return exitUsage
}

func fail(std streams, err error) int {
	printError(std, err)
	return exitUsage
}

// printError escapes the message: it can repeat a file name or bytes of the
// input, and those must not act on the terminal.
func printError(std streams, err error) {
	message := escapeUnless(isPrintable, []byte(err.Error()))
	fmt.Fprintf(std.err, "fend: %s\n", message)
}
