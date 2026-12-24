package policy

import (
	"strings"
	"testing"

	"github.com/spasovskibojan/fend/internal/score"
)

const valid = `
version: "1"
thresholds:
  review: 30
  block: 70
rules:
  - id: A
    description: first
    points: 40
    patterns: ['drop it']
`

func TestLoad(t *testing.T) {
	got, err := Load([]byte(valid))
	if err != nil {
		t.Fatal(err)
	}

	if got.Version != "1" || got.Thresholds != (score.Thresholds{Review: 30, Block: 70}) || len(got.Rules) != 1 {
		t.Fatalf("policy = %+v", got)
	}
	pattern := got.Rules[0].Patterns[0]
	for _, text := range []string{"DROP it", "dropit", "drop\nit", "**drop** it", "drop: \"it\""} {
		if pattern.FindAll(strings.ToLower(text), 1) == nil {
			t.Errorf("pattern does not match %q", text)
		}
	}
	for _, text := range []string{"drop all of it", "drop 1 it"} {
		if pattern.FindAll(text, 1) != nil {
			t.Errorf("pattern matches %q", text)
		}
	}
}

func TestLoadNoticesEveryEdit(t *testing.T) {
	first, _ := Load([]byte(valid))
	second, _ := Load([]byte(strings.Replace(valid, "points: 40", "points: 41", 1)))

	if first.Digest == second.Digest {
		t.Error("two different files have the same digest")
	}
}

func TestLoadRejects(t *testing.T) {
	replace := func(old, new string) string { return strings.Replace(valid, old, new, 1) }
	rules := valid[strings.Index(valid, "  - id:"):]

	tests := map[string]struct{ document, wantError string }{
		"empty file":         {"", "empty"},
		"comments only":      {"# nothing here\n", "empty"},
		"not yaml":           {"rules: [", "read policy"},
		"two documents":      {valid + "---\n" + valid, "single"},
		"broken second part": {valid + "---\n[", "single"},
		"misspelled key":     {replace("points:", "point:"), "point"},
		"unknown section":    {valid + "allowlist: []\n", "allowlist"},
		"no version":         {replace(`version: "1"`, ""), "version"},
		"no thresholds":      {replace("thresholds:\n  review: 30\n  block: 70\n", ""), "thresholds"},
		"block below review": {replace("block: 70", "block: 20"), "thresholds"},
		"no rules":           {replace(rules, "  []\n"), "no rules"},
		"rule without id":    {replace("id: A", `id: ""`), "no id"},
		"same id twice":      {valid + rules, "twice"},
		"no description":     {replace("description: first", ""), "no description"},
		"zero points":        {replace("points: 40", "points: 0"), "points"},
		"negative points":    {replace("points: 40", "points: -40"), "points"},
		"too many points":    {replace("points: 40", "points: 101"), "points"},
		"points as text":     {replace("points: 40", "points: many"), "read policy"},
		"no patterns":        {replace(`patterns: ['drop it']`, "patterns: []"), "no patterns"},
		"broken pattern":     {replace(`drop it`, "("), "bad pattern"},
		"broken unless":      {valid + "    unless: '('\n", "bad unless"},
		"unless for all":     {valid + "    unless: 'x*'\n", "matches empty"},
		"space in unless":    {valid + "    unless: '[a b]'\n", "space inside"},
		"lookahead":          {replace(`drop it`, "a(?!b)"), "bad pattern"},
		"empty pattern":      {replace(`drop it`, ""), "matches empty"},
		"matches everything": {replace(`drop it`, "x*"), "matches empty"},
		"stray pipe":         {replace(`drop it`, "drop|"), "matches empty"},
		"end of line only":   {replace(`drop it`, "$"), "matches empty"},
		"space in a class":   {replace(`drop it`, "drop[ -]it"), "use \\s"},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := Load([]byte(tt.document))

			if err == nil || !strings.Contains(err.Error(), tt.wantError) {
				t.Errorf("error = %v, want it to mention %q", err, tt.wantError)
			}
		})
	}
}

// The policy comes from a file the user picks. Loading it must never crash.
func FuzzLoad(f *testing.F) {
	f.Add([]byte(valid))
	f.Add([]byte("rules:\n  - &a {id: *a}"))

	f.Fuzz(func(t *testing.T, data []byte) {
		loaded, err := Load(data)
		if err == nil && (len(loaded.Rules) == 0 || loaded.Thresholds.Validate() != nil) {
			t.Fatalf("accepted an unusable policy: %+v", loaded)
		}
	})
}

func TestLoadRefusesBadClassifierLevels(t *testing.T) {
	const rest = "version: v1\nthresholds: {review: 40, block: 60}\nrules: [{id: A, description: d, points: 1, patterns: [x]}]\n"
	if loaded, err := Load([]byte(rest + "classifier: [{from: 0.9, points: 40}]")); err != nil || len(loaded.Classifier) != 1 {
		t.Fatalf("got %+v with error %v", loaded.Classifier, err)
	}
	for _, level := range []string{"{points: 40}", "{from: 1.1, points: 40}", "{from: .nan, points: 40}", "{from: 0.9}", "{from: 0.9, points: 101}"} {
		if _, err := Load([]byte(rest + "classifier: [" + level + "]")); err == nil {
			t.Errorf("accepted %s", level)
		}
	}
}
