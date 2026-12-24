package signals

import (
	"slices"

	"github.com/spasovskibojan/fend/internal/normalize"
)

// concealedPoints lift one strong rule over the block threshold when HTML hides
// the words from the reader.
const concealedPoints = 20

// ConcealedInstruction looks at what was found in text that HTML hides. Hidden
// text alone is normal, newsletters use it for the preview line, so the findings
// must be worth a review on their own.
func ConcealedInstruction(found []Hit, review int) (Hit, bool) {
	points := map[string]int{}
	var evidence []Evidence
	for _, hit := range found {
		if hit.Signal != (InjectionPhrase{}).Name() || points[hit.Summary] > 0 {
			continue
		}
		points[hit.Summary] = hit.Points
		evidence = append(evidence, hit.Evidence[0])
	}

	total := 0
	for _, worth := range points {
		total += worth
	}
	if total < review {
		return Hit{}, false
	}
	return Hit{
		Signal:   "concealed_instruction",
		Points:   concealedPoints,
		Summary:  "an instruction in HTML that the reader can't see",
		Evidence: slices.Clip(evidence[:min(len(evidence), maxMatches)]),
	}, true
}

// TooManyLayers reports a text with more wrapped texts inside than were opened.
// What was left out may be an attack, so it is never allowed without a look.
func TooManyLayers(length, review int) Hit {
	return Hit{
		Signal:  "too_many_layers",
		Points:  review,
		Summary: "more encoded or nested text than was checked",
		Evidence: []Evidence{{
			Reason: "too_many_layers",
			Span:   normalize.Span{End: length},
			Count:  length,
		}},
	}
}
