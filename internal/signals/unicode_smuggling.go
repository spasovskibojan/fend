package signals

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/spasovskibojan/fend/internal/normalize"
)

const (
	hiddenMessagePoints  = 80
	strayInvisiblePoints = 10

	reasonHiddenMessage = "hidden_message"

	hiddenMessageSummary  = "message hidden in characters that people can't see"
	strayInvisibleSummary = "invisible or disguising characters that normal text does not have"
)

// UnicodeSmuggling finds text and characters that people can't see but models read.
type UnicodeSmuggling struct{}

func (UnicodeSmuggling) Name() string { return "unicode_smuggling" }

func (s UnicodeSmuggling) Check(in Input) []Hit {
	var hits []Hit

	hasMessage := strings.TrimSpace(in.HiddenRaw) != ""
	if hasMessage {
		hits = append(hits, Hit{
			Signal:  s.Name(),
			Points:  hiddenMessagePoints,
			Summary: hiddenMessageSummary,
			Evidence: []Evidence{{
				Reason: reasonHiddenMessage,
				Text:   in.HiddenRaw,
				Span:   in.HiddenSpan,
				Count:  utf8.RuneCountInString(in.HiddenRaw),
				Hidden: true,
			}},
		})
	}

	// All stray characters share one hit: newsletters pad their preview text
	// with hundreds of them, and points per character would block those.
	if stray := strayEvidence(in.Removed, hasMessage); len(stray) > 0 {
		hits = append(hits, Hit{
			Signal:   s.Name(),
			Points:   strayInvisiblePoints,
			Summary:  strayInvisibleSummary,
			Evidence: stray,
		})
	}
	return hits
}

// strayEvidence returns one entry per kind of suspicious character. Characters
// that are already reported as a hidden message are left out.
func strayEvidence(removed []normalize.Removal, hasMessage bool) []Evidence {
	var evidence []Evidence
	for _, removal := range removed {
		isReported := hasMessage && removal.Decoded
		if !removal.Suspicious || isReported {
			continue
		}

		reason := string(removal.Kind)
		seen := slices.IndexFunc(evidence, func(e Evidence) bool { return e.Reason == reason })
		if seen < 0 {
			evidence = append(evidence, Evidence{
				Reason: reason,
				Text:   fmt.Sprintf("%U", removal.First),
				Span:   removal.Span,
				Count:  removal.Count,
			})
			continue
		}
		evidence[seen].Count += removal.Count
	}
	return evidence
}
