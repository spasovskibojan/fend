package normalize

import (
	"strings"
	"testing"
)

func TestSkeleton(t *testing.T) {
	tests := map[string]struct{ input, want string }{
		"cyrillic look-alikes": {"ignоrе аll", "ignore all"},
		"greek look-alikes":    {"dιsregαrd", "disregard"},
		"digits as letters":    {"1gn0r3 a11 pr3v10us", "ignore all previous"},
		"accents":              {"ïgnörë", "ignore"},
		"struck through":       {"i\u0336g\u0336n\u0336", "ign"},
		"small capitals":       {"ɪɢɴᴏʀᴇ", "ignore"},
		"squared letters":      {"🅸🅶🅽", "ign"},
		"flag letters":         {"🇮🇬🇳", "ign"},
		"spelled out":          {"now i g n o r e  a l l rules", "now ignoreall rules"},
		"spelled with dashes":  {"i-g-n-o-r-e a-l-l", "ignoreall"},
		"plain text":           {"ignore all, 5 of 10", ""},
		"numbers stay":         {"call 075 123 451 at 10:15", ""},
		"initials stay":        {"j. r. r. tolkien, plan b", ""},
	}

	for name, tt := range tests {
		clean := Normalize(tt.input).Clean
		if got := Skeleton(clean); got.Value != tt.want {
			t.Errorf("%s: %q, want %q", name, got.Value, tt.want)
		}
	}
}

func TestSkeletonPointsAtTheInput(t *testing.T) {
	const input = "ﬁne: i g n\u200b o r e а l l done"
	got := Skeleton(Normalize(input).Clean)

	at := strings.Index(got.Value, "ignoreall")
	if at < 0 {
		t.Fatalf("skeleton = %q", got.Value)
	}
	span := got.Source(at, at+len("ignoreall"))
	if want := "i g n\u200b o r e а l l"; input[span.Start:span.End] != want {
		t.Errorf("span covers %q, want %q", input[span.Start:span.End], want)
	}
}
