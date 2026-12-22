// Package signals holds the independent checks that add points to a scan.
package signals

import "github.com/spasovskibojan/fend/internal/normalize"

// Signal is one check. It reports what it found and leaves the verdict to the score.
type Signal interface {
	Name() string
	Check(in Input) []Hit
}

// Input is the normalized text that every signal scans.
type Input struct {
	normalize.Result
}

// Hit is one finding, worth Points no matter how much evidence it has.
type Hit struct {
	Signal   string
	Points   int
	Evidence []Evidence
}

// Evidence shows what triggered a hit.
type Evidence struct {
	// Reason is the rule or the kind of character that matched.
	Reason string
	// Text is the decoded message or the code point of the first character. It
	// comes from scanned content, so it must never be written to a log.
	Text string
	// Span is the place in the original input, or the first of several places.
	Span normalize.Span
	// Count is the number of characters involved.
	Count int
}
