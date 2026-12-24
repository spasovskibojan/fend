package signals

import (
	"fmt"
	"unicode/utf8"

	"github.com/spasovskibojan/fend/internal/normalize"
)

// Level is what a model score is worth from From upwards.
type Level struct {
	From   float64
	Points int
}

// Judgment is the model's opinion of one text, with the part it is about.
type Judgment struct {
	Model  string
	Score  float64
	Text   string
	Span   normalize.Span
	Inside string
}

// ClassifierInjection turns the most suspicious judgment into a finding. A low
// score gives none: the model can add to what the rules found, never clear it.
func ClassifierInjection(worst Judgment, levels []Level) (Hit, bool) {
	points := 0
	for _, level := range levels {
		if worst.Score >= level.From {
			points = max(points, level.Points)
		}
	}
	if points == 0 {
		return Hit{}, false
	}
	return Hit{
		Signal:  "classifier_injection",
		Points:  points,
		Summary: fmt.Sprintf("reads like instructions for an AI (model score %.2f of 1)", worst.Score),
		Evidence: []Evidence{{
			Reason: worst.Model,
			Text:   worst.Text,
			Span:   worst.Span,
			Count:  utf8.RuneCountInString(worst.Text),
			Inside: worst.Inside,
		}},
	}, true
}

// SidecarUnavailable reports a text that the model was asked about but did not
// judge. It is never allowed without a look.
func SidecarUnavailable(length, review int) Hit {
	return Hit{
		Signal:  "sidecar_unavailable",
		Points:  review,
		Summary: "the model did not read this text: it isn't running, or the text is too long",
		Evidence: []Evidence{{
			Reason: "sidecar_unavailable",
			Span:   normalize.Span{End: length},
			Count:  length,
		}},
	}
}
