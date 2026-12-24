package signals

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"unicode"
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
	// maxLeadBytes is how far before a match Rule.Unless looks.
	maxLeadBytes = 200
)

var sentenceEnd = regexp.MustCompile(`[.!?]\s|\n\s*\n`)

// Rule is one kind of phrasing that injected instructions use.
type Rule struct {
	ID          string
	Description string
	Points      int
	// Patterns are alternatives: any one of them matches the rule.
	Patterns []Pattern
	// Unless may be nil. A match doesn't count when the words before it in the
	// same sentence match Unless, as in "never send us your password".
	Unless *regexp.Regexp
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
		evidence := append(rule.find(in.Clean, in.Concealed), rule.find(in.Hidden, true)...)
		if len(evidence) == 0 {
			evidence = rule.find(in.Skeleton, in.Concealed)
		}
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
	limit := maxMatches
	if r.Unless != nil {
		// Matches that don't count must not use up the limit.
		limit = -1
	}
	var matches [][]int
	for _, pattern := range r.Patterns {
		matches = append(matches, pattern.FindAll(text.Value, limit)...)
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
		if r.Unless != nil && r.Unless.MatchString(leadIn(text.Value, start)) {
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

// leadIn returns the words before the match at start that are in its sentence.
func leadIn(text string, start int) string {
	// A match can begin with the punctuation that ends the sentence before it.
	if letter := strings.IndexFunc(text[start:], unicode.IsLetter); letter > 0 {
		start += letter
	}
	from := max(0, start-maxLeadBytes)
	for !utf8.RuneStart(text[from]) {
		from++
	}
	lead := text[from:start]
	if ends := sentenceEnd.FindAllStringIndex(lead, -1); len(ends) > 0 {
		lead = lead[ends[len(ends)-1][1]:]
	}
	return lead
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
