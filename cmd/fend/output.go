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

// writeJSON writes value as one line of plain ASCII. Scanned text ends up in the
// output, so it must not act on a terminal, and it must read the same in every
// code page: Python on Windows expects cp1252.
func writeJSON(out io.Writer, value any) error {
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return err
	}
	_, err := out.Write(escapeUnless(isPrintableASCII, encoded.Bytes()))
	return err
}

func isPrintable(r rune) bool { return r == '\n' || unicode.IsPrint(r) }

func isPrintableASCII(r rune) bool { return r < utf8.RuneSelf && isPrintable(r) }

// escapeUnless writes the characters that keep refuses as \u escapes. In finished
// JSON they can only be inside a string, so it stays valid.
func escapeUnless(keep func(rune) bool, text []byte) []byte {
	safe := make([]byte, 0, len(text))
	for _, r := range string(text) {
		if keep(r) {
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
	model := "not used"
	if result.Model != "" {
		model = result.Model
	}
	fmt.Fprintf(&report, "%s  score %d of 100  (policy %s, model %s)\n",
		strings.ToUpper(string(result.Verdict)), result.Score, result.Policy, model)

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
			if evidence.Inside != "" {
				where += " inside " + evidence.Inside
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
