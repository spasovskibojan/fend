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
	// Skeleton is Clean without look-alike letters and similar disguises. It is
	// empty when that changes nothing.
	Skeleton normalize.Text
	// Concealed is true for text that HTML keeps from the reader.
	Concealed bool
}

// Hit is one finding, worth Points no matter how much evidence it has.
type Hit struct {
	Signal string `json:"signal"`
	Points int    `json:"points"`
	// Summary says in plain words why this is a finding.
	Summary string `json:"summary"`
	// HardBlock blocks on its own, whatever the score is.
	HardBlock bool       `json:"hard_block,omitempty"`
	Evidence  []Evidence `json:"evidence"`
}

// Evidence shows what triggered a hit.
type Evidence struct {
	// Reason is the rule or the kind of character that matched.
	Reason string `json:"reason"`
	// Text is what a rule matched, the decoded message, or the code point of the
	// first character. It comes from scanned content, so it must never be logged.
	Text string `json:"text"`
	// Span is the place in the original input, or the first of several places.
	Span normalize.Span `json:"span"`
	// Count is the number of characters involved.
	Count int `json:"count"`
	// Hidden marks a match inside a message that people can't see.
	Hidden bool `json:"hidden,omitempty"`
	// Inside names the wrappings that the match was found in, such as
	// "base64 > html". The span then covers the wrapped text.
	Inside string `json:"inside,omitempty"`
}
