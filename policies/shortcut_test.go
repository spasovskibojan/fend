package policies_test

import (
	"math/rand/v2"
	"regexp"
	"regexp/syntax"
	"strings"
	"testing"

	"github.com/spasovskibojan/fend/internal/normalize"
	"github.com/spasovskibojan/fend/internal/policy"
	"github.com/spasovskibojan/fend/policies"
)

// A pattern skips text that lacks its needed words. Skipping text it would have
// matched would silently switch a rule off, so every default pattern is checked
// against many texts built to match it.
func TestDefaultPatternsNeverSkipAMatch(t *testing.T) {
	loaded, err := policy.Load(policies.Default)
	if err != nil {
		t.Fatal(err)
	}
	const samples, enough = 10000, 1000
	random := rand.New(rand.NewPCG(1, 2))

	for _, rule := range loaded.Rules {
		for _, pattern := range rule.Patterns {
			tree, err := syntax.Parse(pattern.String(), syntax.Perl)
			if err != nil {
				t.Fatal(err)
			}
			expression := regexp.MustCompile(pattern.String())

			matching := 0
			for range samples {
				text := strings.Map(normalize.Fold, example(tree, random))
				if !expression.MatchString(text) {
					continue
				}
				matching++
				if pattern.FindAll(text, 1) == nil {
					t.Fatalf("%s skips %q, which matches %s", rule.ID, text, pattern)
				}
			}
			if matching < enough {
				t.Errorf("%s: only %d of %d samples match %s", rule.ID, matching, samples, pattern)
			}
		}
	}
}

// example builds one random text that the expression should match.
func example(node *syntax.Regexp, random *rand.Rand) string {
	repeat := func(least, most int) string {
		var out strings.Builder
		for range least + random.IntN(most-least+1) {
			out.WriteString(example(node.Sub[0], random))
		}
		return out.String()
	}

	switch node.Op {
	case syntax.OpLiteral:
		return string(node.Rune)
	case syntax.OpCharClass:
		pair := 2 * random.IntN(len(node.Rune)/2)
		low, high := node.Rune[pair], min(node.Rune[pair+1], node.Rune[pair]+200)
		return string(low + rune(random.IntN(int(high-low)+1)))
	case syntax.OpAnyChar, syntax.OpAnyCharNotNL:
		return "x"
	case syntax.OpCapture:
		return example(node.Sub[0], random)
	case syntax.OpStar:
		return repeat(0, 2)
	case syntax.OpPlus:
		return repeat(1, 3)
	case syntax.OpQuest:
		return repeat(0, 1)
	case syntax.OpRepeat:
		most := node.Max
		if most < 0 || most > node.Min+2 {
			most = node.Min + 2
		}
		return repeat(node.Min, most)
	case syntax.OpConcat:
		var out strings.Builder
		for _, part := range node.Sub {
			out.WriteString(example(part, random))
		}
		return out.String()
	case syntax.OpAlternate:
		return example(node.Sub[random.IntN(len(node.Sub))], random)
	}
	return ""
}
