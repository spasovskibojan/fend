package main

import (
	"encoding/json"

	"github.com/spasovskibojan/fend/internal/normalize"
	"github.com/spasovskibojan/fend/internal/scan"
)

// normalized is one text as the rules see it.
type normalized struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Text   *string         `json:"text,omitempty"`
	Hidden string          `json:"hidden,omitempty"`
	Error  string          `json:"error,omitempty"`
}

func runNormalize(args []string, std streams) int {
	opts, err := parseOptions("normalize", args, nil)
	if err != nil {
		return usageError(std, err)
	}
	if opts.jsonl {
		return normalizeRecords(opts.path, std)
	}

	text, err := inputText(opts, std)
	if err != nil {
		return fail(std, err)
	}
	line, err := normalizeText(nil, text)
	if err != nil {
		return fail(std, err)
	}
	if err := writeJSON(std.out, line); err != nil {
		return fail(std, err)
	}
	return exitOK
}

func normalizeRecords(path string, std streams) int {
	source, err := open(path, std.in)
	if err != nil {
		return fail(std, err)
	}
	defer source.Close()

	exit := exitOK
	err = readRecords(source, func(next record) error {
		line, err := normalizeText(next.ID, *next.Text)
		if err != nil {
			line = normalized{ID: next.ID, Error: err.Error()}
			exit = exitUsage
		}
		return writeJSON(std.out, line)
	})
	if err != nil {
		return fail(std, err)
	}
	return exit
}

func normalizeText(id json.RawMessage, text string) (normalized, error) {
	if len(text) > scan.MaxInputBytes {
		return normalized{}, scan.ErrTooLarge
	}
	result := normalize.Normalize(text)
	return normalized{ID: id, Text: &result.Clean.Value, Hidden: result.Hidden.Value}, nil
}
