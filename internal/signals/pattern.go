package signals

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"regexp/syntax"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/spasovskibojan/fend/internal/normalize"
)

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
	for _, words := range p.needs {
		if !containsAny(text, words) {
			return nil
		}
	}
	return p.expression.FindAllStringIndex(text, limit)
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

// foldedWord writes a literal the way normalized text would. Only ASCII is
// used: other letters can have case variants that fold differently.
func foldedWord(literal []rune) (string, bool) {
	var word strings.Builder
	for _, r := range literal {
		folded := normalize.Fold(r)
		if folded >= utf8.RuneSelf {
			return "", false
		}
		word.WriteRune(folded)
	}
	return word.String(), word.Len() > 0
}

func shortest(words []string) int {
	return len(slices.MinFunc(words, func(a, b string) int { return cmp.Compare(len(a), len(b)) }))
}
