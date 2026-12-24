package main

import (
	"errors"
	"flag"
	"io"
	"slices"
)

// options is what the user asked for after the command name.
type options struct {
	text    string
	hasText bool
	path    string
	jsonl   bool
	json    bool
	model   bool
}

// parseOptions reads the flags of one command. define adds the flags that only
// that command has.
func parseOptions(command string, args []string, define func(*flag.FlagSet, *options)) (options, error) {
	var parsed options
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	texts := 0
	flags.Func("text", "", func(value string) error {
		parsed.text, parsed.hasText = value, true
		texts++
		return nil
	})
	flags.BoolVar(&parsed.jsonl, "jsonl", false, "")
	if define != nil {
		define(flags, &parsed)
	}

	paths, err := parseAnyOrder(flags, args)
	// Help exits 0, which a caller reads as "allowed".
	if errors.Is(err, flag.ErrHelp) && len(args) > 1 {
		return options{}, errors.New("-h must be the only argument: nothing was scanned")
	}
	if err != nil {
		return options{}, err
	}

	switch {
	// The last one would win, so text that splits a command line could replace
	// itself with something harmless.
	case texts > 1:
		return options{}, errors.New("--text was given twice")
	case len(paths) > 1 || parsed.hasText && len(paths) > 0:
		return options{}, errors.New("give one input: --text, a file, or -")
	case parsed.jsonl && parsed.hasText:
		return options{}, errors.New("--jsonl reads a file or -, not --text")
	case !parsed.hasText && len(paths) == 0:
		return options{}, errors.New("nothing to read: give --text, a file, or -")
	case len(paths) == 1:
		parsed.path = paths[0]
	}
	return parsed, nil
}

// parseAnyOrder lets flags follow the file name, which the flag package on its
// own would read as more file names.
func parseAnyOrder(flags *flag.FlagSet, args []string) ([]string, error) {
	var literal []string
	if end := slices.Index(args, "--"); end >= 0 {
		args, literal = args[:end], args[end+1:]
	}

	var paths []string
	for {
		if err := flags.Parse(args); err != nil {
			return nil, err
		}
		if flags.NArg() == 0 {
			return append(paths, literal...), nil
		}
		paths = append(paths, flags.Arg(0))
		args = flags.Args()[1:]
	}
}
