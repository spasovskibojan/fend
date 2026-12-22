package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/spasovskibojan/fend/internal/scan"
)

// maxShown is how many characters of a finding the report quotes.
const maxShown = 100

// writeJSON writes value as one line that is safe to print. Scanned text ends up
// in the output, so characters that a terminal would act on or hide are written
// as \u escapes.
func writeJSON(out io.Writer, value any) error {
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return err
	}
	_, err := out.Write(escapeUnprintable(encoded.Bytes()))
	return err
}

// escapeUnprintable works on finished JSON, where anything unprintable can only
// be inside a string. The newline that ends the line stays.
func escapeUnprintable(encoded []byte) []byte {
	safe := make([]byte, 0, len(encoded))
	for _, r := range string(encoded) {
		if r == '\n' || unicode.IsPrint(r) {
			safe = utf8.AppendRune(safe, r)
			continue
		}
		for _, unit := range utf16.AppendRune(nil, r) {
			safe = fmt.Appendf(safe, `\u%04x`, unit)
		}
	}
	return safe
}

// writeReport writes a result for a person to read. Scanned text is always
// quoted, so it can't draw anything on the terminal.
func writeReport(out io.Writer, result scan.Result) error {
	var report strings.Builder
	fmt.Fprintf(&report, "%s  score %d of 100  (policy %s)\n",
		strings.ToUpper(string(result.Verdict)), result.Score, result.Policy)

	if len(result.Signals) == 0 {
		report.WriteString("nothing found\n")
	}
	for _, hit := range result.Signals {
		fmt.Fprintf(&report, "\n+%d  %s: %s\n", hit.Points, hit.Signal, hit.Summary)
		for _, evidence := range hit.Evidence {
			where := ""
			if evidence.Hidden {
				where = " (hidden)"
			}
			fmt.Fprintf(&report, "     bytes %d-%d  %s%s  %q\n",
				evidence.Span.Start, evidence.Span.End, evidence.Reason, where, firstRunes(evidence.Text, maxShown))
		}
	}

	_, err := io.WriteString(out, report.String())
	return err
}

func firstRunes(text string, count int) string {
	seen := 0
	for index := range text {
		if seen == count {
			return text[:index] + "…"
		}
		seen++
	}
	return text
}
