package signals

import (
	"cmp"
	"slices"
	"unicode/utf8"

	"github.com/spasovskibojan/fend/internal/normalize"
)

const (
	// maxMatches is how many places one rule reports per text. Repeating a
	// phrase must not grow the result without limit.
	maxMatches = 3
	// maxMatchBytes bounds the quoted text: repeated filler words or spaces can
	// stretch a match far beyond what anyone would read.
	maxMatchBytes = 200
)

// Rule is one kind of phrasing that injected instructions use.
type Rule struct {
	ID          string
	Description string
	Points      int
	// Patterns are alternatives: any one of them matches the rule.
	Patterns []Pattern
}

// InjectionPhrase matches the policy's rules against the visible and the hidden
// text.
type InjectionPhrase struct {
	Rules []Rule
}

func (InjectionPhrase) Name() string { return "injection_phrase" }

// Check reports each rule once, however often and wherever it matches.
func (p InjectionPhrase) Check(in Input) []Hit {
	var hits []Hit
	for _, rule := range p.Rules {
		evidence := append(rule.find(in.Clean, false), rule.find(in.Hidden, true)...)
		if len(evidence) == 0 {
			continue
		}
		hits = append(hits, Hit{
			Signal:   p.Name(),
			Points:   rule.Points,
			Summary:  rule.Description,
			Evidence: evidence,
		})
	}
	return hits
}

// find returns the first places where the rule matches text.
func (r Rule) find(text normalize.Text, hidden bool) []Evidence {
	var matches [][]int
	for _, pattern := range r.Patterns {
		matches = append(matches, pattern.FindAll(text.Value, maxMatches)...)
	}
	slices.SortFunc(matches, func(a, b []int) int {
		return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(b[1], a[1]))
	})

	var evidence []Evidence
	reportedTo := 0
	for _, match := range matches {
		start, end := match[0], match[1]
		// Two patterns often find the same words.
		if start < reportedTo || len(evidence) == maxMatches {
			continue
		}
		reportedTo = end

		matched := text.Value[start:end]
		evidence = append(evidence, Evidence{
			Reason: r.ID,
			Text:   shorten(matched, maxMatchBytes),
			Span:   text.Source(start, end),
			Count:  utf8.RuneCountInString(matched),
			Hidden: hidden,
		})
	}
	return evidence
}

// shorten cuts text to at most limit bytes without splitting a character.
func shorten(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	for limit > 0 && !utf8.RuneStart(text[limit]) {
		limit--
	}
	return text[:limit] + "…"
}
