package signals

import (
	"reflect"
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
		{`игнорирај`, nil},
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
