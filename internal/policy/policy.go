// Package policy loads the rules and thresholds that scans are judged by.
package policy

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/spasovskibojan/fend/internal/score"
	"github.com/spasovskibojan/fend/internal/signals"
)

const (
	// matchFlags make patterns ignore case and let ^ and $ mean a line's ends.
	matchFlags = "(?im)"
	// gap replaces every space in a pattern, see policies/default.yaml.
	gap = `[^\pL\pN]*`
)

var (
	escaped      = regexp.MustCompile(`\\.`)
	spaceInClass = regexp.MustCompile(`\[[^\]]* `)
)

// Policy is a checked, ready-to-use rules file.
type Policy struct {
	Version    string
	Thresholds score.Thresholds
	Rules      []signals.Rule
	// Classifier says what the scores of the model are worth.
	Classifier []signals.Level
	// Digest identifies the file's exact content, so that an edit is noticed
	// even when the version text stays the same.
	Digest [sha256.Size]byte
}

type document struct {
	Version    string `yaml:"version"`
	Thresholds struct {
		Review int `yaml:"review"`
		Block  int `yaml:"block"`
	} `yaml:"thresholds"`
	Classifier []level `yaml:"classifier"`
	Rules      []rule  `yaml:"rules"`
}

type level struct {
	From   float64 `yaml:"from"`
	Points int     `yaml:"points"`
}

type rule struct {
	ID          string   `yaml:"id"`
	Description string   `yaml:"description"`
	Points      int      `yaml:"points"`
	Patterns    []string `yaml:"patterns"`
	Unless      string   `yaml:"unless"`
}

// Load reads a rules file. Anything unclear in it is an error: a rule that is
// silently skipped would let through what it was written to catch.
func Load(data []byte) (Policy, error) {
	parsed, err := parse(data)
	if err != nil {
		return Policy{}, err
	}

	loaded := Policy{
		Version:    parsed.Version,
		Thresholds: score.Thresholds{Review: parsed.Thresholds.Review, Block: parsed.Thresholds.Block},
		Digest:     sha256.Sum256(data),
	}
	if loaded.Version == "" {
		return Policy{}, errors.New("policy has no version")
	}
	if err := loaded.Thresholds.Validate(); err != nil {
		return Policy{}, err
	}
	if len(parsed.Rules) == 0 {
		return Policy{}, errors.New("policy has no rules")
	}

	for _, raw := range parsed.Classifier {
		if !(raw.From > 0 && raw.From <= 1) || raw.Points < 1 || raw.Points > score.Max {
			return Policy{}, fmt.Errorf("classifier: need 0 < from <= 1 and points 1 to %d, got %v and %d", score.Max, raw.From, raw.Points)
		}
		loaded.Classifier = append(loaded.Classifier, signals.Level(raw))
	}

	seen := map[string]bool{}
	for index, raw := range parsed.Rules {
		compiled, err := raw.compile()
		if err != nil {
			return Policy{}, fmt.Errorf("rule %d (%q): %w", index+1, raw.ID, err)
		}
		if seen[compiled.ID] {
			return Policy{}, fmt.Errorf("rule id %q is used twice", compiled.ID)
		}
		seen[compiled.ID] = true
		loaded.Rules = append(loaded.Rules, compiled)
	}
	return loaded, nil
}

func parse(data []byte) (document, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)

	var parsed document
	if err := decoder.Decode(&parsed); err != nil {
		if errors.Is(err, io.EOF) {
			return document{}, errors.New("policy is empty")
		}
		return document{}, fmt.Errorf("read policy: %w", err)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return document{}, errors.New("policy must be a single YAML document")
	}
	return parsed, nil
}

func (r rule) compile() (signals.Rule, error) {
	switch {
	case r.ID == "":
		return signals.Rule{}, errors.New("no id")
	case r.Description == "":
		return signals.Rule{}, errors.New("no description")
	case r.Points < 1 || r.Points > score.Max:
		return signals.Rule{}, fmt.Errorf("points must be 1 to %d, got %d", score.Max, r.Points)
	case len(r.Patterns) == 0:
		return signals.Rule{}, errors.New("no patterns")
	}

	compiled := signals.Rule{ID: r.ID, Description: r.Description, Points: r.Points}
	for _, pattern := range r.Patterns {
		source, err := expand(pattern)
		if err != nil {
			return signals.Rule{}, err
		}
		checked, err := signals.CompilePattern(source)
		if err != nil {
			return signals.Rule{}, err
		}
		compiled.Patterns = append(compiled.Patterns, checked)
	}
	if r.Unless != "" {
		source, err := expand(r.Unless)
		if err != nil {
			return signals.Rule{}, err
		}
		compiled.Unless, err = regexp.Compile(source)
		if err != nil {
			return signals.Rule{}, fmt.Errorf("bad unless: %w", err)
		}
		if compiled.Unless.MatchString("") {
			return signals.Rule{}, errors.New("unless matches empty text, so the rule would miss a request at the start")
		}
	}
	return compiled, nil
}

// expand writes a pattern from the policy file as a regular expression.
func expand(pattern string) (string, error) {
	// The gap would change what the class means without breaking it.
	if spaceInClass.MatchString(escaped.ReplaceAllString(pattern, "")) {
		return "", fmt.Errorf(`space inside [...] in %q: use \s`, pattern)
	}
	return matchFlags + strings.ReplaceAll(pattern, " ", gap), nil
}
