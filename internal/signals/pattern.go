package signals

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"regexp/syntax"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/spasovskibojan/fend/internal/normalize"
)

// reach is how many letters and digits a pattern reads on each side of a word it
// needs. Spaces and punctuation don't count, so padding a phrase doesn't push it
// out. A phrase stretched further with filler words is missed.
const reach = 1000

// Pattern is a regular expression for normalized text. It first looks for words
// the expression can't match without, which is far cheaper than running it.
type Pattern struct {
	expression *regexp.Regexp
	// needs holds word lists: a match contains at least one word of every list.
	needs [][]string
}

// CompilePattern refuses an expression that matches empty text, because it
// would match everything.
func CompilePattern(source string) (Pattern, error) {
	expression, err := regexp.Compile(source)
	if err != nil {
		return Pattern{}, fmt.Errorf("bad pattern: %w", err)
	}
	if expression.MatchString("") {
		return Pattern{}, errors.New("pattern matches empty text, so it would match everything")
	}
	tree, err := syntax.Parse(source, syntax.Perl)
	if err != nil {
		return Pattern{}, fmt.Errorf("bad pattern: %w", err)
	}

	needs := neededWords(tree)
	// The list with the longest words is the likeliest to be missing.
	slices.SortStableFunc(needs, func(a, b []string) int { return cmp.Compare(shortest(b), shortest(a)) })
	return Pattern{expression: expression, needs: needs}, nil
}

// FindAll returns up to limit matches in text, which must be normalized.
func (p Pattern) FindAll(text string, limit int) [][]int {
	if len(p.needs) == 0 {
		return p.expression.FindAllStringIndex(text, limit)
	}
	var rarest [][2]int
	for i, words := range p.needs {
		places := placesOf(text, words)
		if len(places) == 0 {
			return nil
		}
		if i == 0 || len(places) < len(rarest) {
			rarest = places
		}
	}

	var matches [][]int
	for _, window := range windowsAround(text, rarest) {
		part := text[window[0]:window[1]]
		if slices.ContainsFunc(p.needs, func(words []string) bool { return !containsAny(part, words) }) {
			continue
		}
		for _, match := range p.expression.FindAllStringIndex(part, limit-len(matches)) {
			matches = append(matches, []int{window[0] + match[0], window[0] + match[1]})
		}
		if len(matches) == limit {
			break
		}
	}
	return matches
}

// windowsAround returns the whole lines around every place, without overlaps.
// places are sorted.
func windowsAround(text string, places [][2]int) [][2]int {
	var windows [][2]int
	for first := 0; first < len(places); {
		last, end := first, places[first][1]
		for last+1 < len(places) && isNear(text, end, places[last+1][0]) {
			last++
			end = max(end, places[last][1])
		}
		windows = append(windows, [2]int{reachBack(text, places[first][0]), reachForward(text, end)})
		first = last + 1
	}
	return windows
}

// placesOf returns where any of words stands in text, in order.
func placesOf(text string, words []string) [][2]int {
	var places [][2]int
	for _, word := range words {
		for from := 0; ; {
			offset := strings.Index(text[from:], word)
			if offset < 0 {
				break
			}
			start := from + offset
			from = start + len(word)
			places = append(places, [2]int{start, from})
		}
	}
	slices.SortFunc(places, func(a, b [2]int) int { return cmp.Compare(a[0], b[0]) })
	return places
}

// isNear says that the lines around two places could touch.
func isNear(text string, end, nextStart int) bool {
	if nextStart <= end || strings.IndexByte(text[end:nextStart], '\n') < 0 {
		return true
	}
	_, reached := skipLetters(text[end:nextStart], 2*reach)
	return !reached
}

func reachForward(text string, from int) int {
	length, _ := skipLetters(text[from:], reach)
	from += length
	if offset := strings.IndexByte(text[from:], '\n'); offset >= 0 {
		return from + offset
	}
	return len(text)
}

func reachBack(text string, from int) int {
	for left := reach; from > 0 && left > 0; {
		r, size := utf8.DecodeLastRuneInString(text[:from])
		from -= size
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			left--
		}
	}
	return strings.LastIndexByte(text[:from], '\n') + 1
}

// skipLetters returns the length of the part of text that holds count letters
// and digits, and whether there are that many.
func skipLetters(text string, count int) (length int, reached bool) {
	for position, r := range text {
		if count == 0 {
			return position, true
		}
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			count--
		}
	}
	return len(text), count == 0
}

func (p Pattern) String() string { return p.expression.String() }

func containsAny(text string, words []string) bool {
	return slices.ContainsFunc(words, func(word string) bool { return strings.Contains(text, word) })
}

// neededWords walks the parsed expression. It may return fewer lists than it
// could, but never a list that a match can do without.
func neededWords(node *syntax.Regexp) [][]string {
	switch node.Op {
	case syntax.OpLiteral:
		if word, ok := foldedWord(node.Rune); ok {
			return [][]string{{word}}
		}
	case syntax.OpCapture, syntax.OpPlus:
		return neededWords(node.Sub[0])
	case syntax.OpRepeat:
		if node.Min > 0 {
			return neededWords(node.Sub[0])
		}
	case syntax.OpConcat:
		var needs [][]string
		for _, part := range node.Sub {
			needs = append(needs, neededWords(part)...)
		}
		return needs
	case syntax.OpAlternate:
		return anyBranch(node.Sub)
	}
	return nil
}

// anyBranch joins one list from every alternative. If one alternative needs no
// word, neither does the whole.
func anyBranch(branches []*syntax.Regexp) [][]string {
	var words []string
	for _, branch := range branches {
		needs := neededWords(branch)
		if len(needs) == 0 {
			return nil
		}
		best := slices.MaxFunc(needs, func(a, b []string) int { return cmp.Compare(shortest(a), shortest(b)) })
		words = append(words, best...)
	}
	return [][]string{words}
}

// foldedWord writes a literal the way normalized text would. It gives up on a
// letter with a case variant that is normalized to something else.
func foldedWord(literal []rune) (string, bool) {
	var word strings.Builder
	for _, r := range literal {
		folded := normalize.Fold(r)
		for variant := unicode.SimpleFold(r); variant != r; variant = unicode.SimpleFold(variant) {
			if normalize.Fold(variant) != folded {
				return "", false
			}
		}
		word.WriteRune(folded)
	}
	return word.String(), word.Len() > 0
}

func shortest(words []string) int {
	return len(slices.MinFunc(words, func(a, b string) int { return cmp.Compare(len(a), len(b)) }))
}
