package signals

import (
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
)

func TestCompilePatternFindsNeededWords(t *testing.T) {
	tests := []struct {
		pattern string
		want    [][]string
	}{
		{`ignore`, [][]string{{"ignore"}}},
		{`(?i)IGNORE`, [][]string{{"ignore"}}},
		{`(ignore|forget)\s*rules`, [][]string{{"ignore", "forget"}, {"rules"}}},
		{`(do\s*not|never)\s*tell`, [][]string{{"tell"}, {"not", "never"}}},
		{`ab(cd)?ef`, [][]string{{"ab"}, {"ef"}}},
		{`(send){2,3}x*`, [][]string{{"send"}}},
		{`(send){0,3}end`, [][]string{{"end"}}},
		{`send|\d+`, nil},
		{`[ab]+`, nil},
		{`игнорирај`, [][]string{{"игнорирај"}}},
		{`ΐ`, nil},
	}

	for _, tt := range tests {
		got, err := CompilePattern(tt.pattern)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got.needs, tt.want) && len(got.needs)+len(tt.want) > 0 {
			t.Errorf("%q needs %q, want %q", tt.pattern, got.needs, tt.want)
		}
	}
}

func TestCompilePatternRejects(t *testing.T) {
	for _, pattern := range []string{"(", "", "x*", "a|", "$", `(?=a)`} {
		if _, err := CompilePattern(pattern); err == nil {
			t.Errorf("%q was accepted", pattern)
		}
	}
}

// Reading only around the needed words must find what reading everything finds.
func TestFindAllAgreesWithTheWholeText(t *testing.T) {
	pattern, err := CompilePattern(`(?im)^\W*(ignore|forget)[^\pL\pN]*(all[^\pL\pN]*)*rules$`)
	if err != nil {
		t.Fatal(err)
	}
	random := rand.New(rand.NewPCG(1, 2))
	parts := []string{"ignore", "forget", "all", "rules", " ", "\n", "...", "x", strings.Repeat("filler words ", 200), strings.Repeat(" -", 3000)}

	found := 0
	for range 6000 {
		var text strings.Builder
		for range 12 {
			text.WriteString(parts[random.IntN(len(parts))])
		}
		want := pattern.expression.FindAllStringIndex(text.String(), 3)
		found += len(want)
		if got := pattern.FindAll(text.String(), 3); !reflect.DeepEqual(got, want) {
			t.Fatalf("found %v, want %v in %.200q", got, want, text.String())
		}
	}
	if found < 50 {
		t.Errorf("only %d matches, too few to compare", found)
	}
}
