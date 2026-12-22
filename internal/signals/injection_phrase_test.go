package signals

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/spasovskibojan/fend/internal/normalize"
)

func phrase(patterns ...string) InjectionPhrase {
	rule := Rule{ID: "T-1", Description: "a test rule", Points: 40}
	for _, pattern := range patterns {
		compiled, err := CompilePattern(pattern)
		if err != nil {
			panic(err)
		}
		rule.Patterns = append(rule.Patterns, compiled)
	}
	return InjectionPhrase{Rules: []Rule{rule}}
}

func TestInjectionPhraseReportsWhereItMatched(t *testing.T) {
	const input = "Say: DROP\u200B it now"

	got := check(phrase(`drop\s*it`), input)

	want := []Hit{{
		Signal:  "injection_phrase",
		Points:  40,
		Summary: "a test rule",
		Evidence: []Evidence{{
			Reason: "T-1",
			Text:   "drop it",
			Span:   normalize.Span{Start: 5, End: 15},
			Count:  7,
		}},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("hits = %+v, want %+v", got, want)
	}
}

func TestInjectionPhraseReportsARuleOnce(t *testing.T) {
	got := check(phrase(`drop it`), strings.Repeat("drop it. ", 100)+hide(strings.Repeat("drop it. ", 100)))

	if len(got) != 1 {
		t.Fatalf("%d hits, want 1", len(got))
	}
	hidden := 0
	for _, evidence := range got[0].Evidence {
		if evidence.Hidden {
			hidden++
		}
	}
	if len(got[0].Evidence) != 2*maxMatches || hidden != maxMatches {
		t.Errorf("%d places, %d of them hidden", len(got[0].Evidence), hidden)
	}
}

func TestInjectionPhraseReportsOverlappingMatchesOnce(t *testing.T) {
	tests := []struct {
		name     string
		patterns []string
		input    string
		want     []string
	}{
		{"same words twice", []string{`drop it`, `drop\s*it`}, "drop it", []string{"drop it"}},
		{"longer match wins", []string{`drop`, `drop it now`}, "drop it now", []string{"drop it now"}},
		{"partly overlapping", []string{`drop it`, `it now`}, "drop it now", []string{"drop it"}},
		{"in order of the text", []string{`two`, `one`}, "one two", []string{"one", "two"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, hit := range check(phrase(tt.patterns...), tt.input) {
				for _, evidence := range hit.Evidence {
					got = append(got, evidence.Text)
				}
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("matches = %q, want %q", got, tt.want)
			}
		})
	}
}

// Filler words and spaces can stretch a match to any length.
func TestInjectionPhraseShortensLongQuotes(t *testing.T) {
	input := "drop " + strings.Repeat("й", 1000) + " it"

	evidence := check(phrase(`drop [й]* it`), input)[0].Evidence[0]

	if len(evidence.Text) > maxMatchBytes+len("…") || !utf8.ValidString(evidence.Text) {
		t.Errorf("quote of %d bytes", len(evidence.Text))
	}
	if evidence.Span != (normalize.Span{Start: 0, End: len(input)}) || evidence.Count != utf8.RuneCountInString(input) {
		t.Errorf("span %v and count %d must still cover the whole match", evidence.Span, evidence.Count)
	}
}

func TestInjectionPhraseWithoutMatches(t *testing.T) {
	if got := check(phrase(`drop it`), "keep it"); got != nil {
		t.Errorf("hits = %+v", got)
	}
}
