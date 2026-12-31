package guard

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Answer is what happens to an action.
type Answer string

const (
	Allow Answer = "allow"
	Ask   Answer = "ask"
)

// Decision is an answer and, for a question, what to show the user.
type Decision struct {
	Answer Answer
	Reason string
}

// session is what Fend remembers: was outside text read, and what did the user type.
type session interface {
	isClean() bool
	hasTyped(destination) bool
}

type destinationKind string

const (
	mail destinationKind = "mail"
	web  destinationKind = "web"
)

// destination is a place that an action sends something to.
type destination struct {
	kind  destinationKind
	value string
}

// decide holds the whole rule. Before outside text was read, everything is
// allowed. After that, an action may send something only to a place that the user
// typed or trusts. Whatever Fend doesn't understand becomes a question.
func decide(now session, settings Settings, name string, input map[string]any) Decision {
	if now.isClean() {
		return Decision{Answer: Allow}
	}
	known, ok := settings.tools[name]
	if !ok {
		return ask("Fend doesn't know the tool %s.", shown(name))
	}
	if field, found := unknownField(known, input); found {
		return ask("Fend doesn't know the field %s of the tool %s.", shown(field), shown(name))
	}
	if !known.sends() {
		return Decision{Answer: Allow}
	}

	targets, unclear := destinations(known, input)
	if len(unclear) > 0 {
		return ask("Fend can't read where this goes: %s.", shownList(unclear))
	}
	if len(targets) == 0 {
		return ask("The tool %s sends something, but doesn't say where.", shown(name))
	}
	var strange []string
	for _, target := range targets {
		if !settings.trusts(target) && !now.hasTyped(target) {
			strange = append(strange, target.value)
		}
	}
	if len(strange) > 0 {
		return ask("This goes to %s. You didn't type it, and it isn't a trusted contact.", shownList(strange))
	}
	return Decision{Answer: Allow}
}

func (s Settings) trusts(target destination) bool {
	return target.kind == mail && s.trusted[target.value]
}

func unknownField(known tool, input map[string]any) (string, bool) {
	for _, name := range sortedKeys(input) {
		if _, ok := known.fields[name]; !ok {
			return name, true
		}
	}
	return "", false
}

// destinations returns every place the action sends to, and the values that
// can't be read as one.
func destinations(known tool, input map[string]any) (targets []destination, unclear []string) {
	for _, name := range sortedKeys(input) {
		kind := known.fields[name]
		if kind == harmless || input[name] == "" {
			continue
		}
		text, ok := input[name].(string)
		if !ok {
			unclear = append(unclear, fmt.Sprint(input[name]))
			continue
		}
		if kind == opens {
			targets = append(targets, destination{web, text})
			continue
		}
		addresses, err := parseRecipients(text)
		if err != nil {
			unclear = append(unclear, text)
			continue
		}
		for _, one := range addresses {
			targets = append(targets, destination{mail, one})
		}
	}
	return targets, unclear
}

func sortedKeys(input map[string]any) []string {
	keys := make([]string, 0, len(input))
	for key := range input {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func ask(format string, values ...any) Decision {
	return Decision{Ask, "This session has read text from outside. " + fmt.Sprintf(format, values...)}
}

// maxShown keeps a question readable. The start of a web address says who gets it.
const maxShown = 300

// shown makes look-alike letters and control characters visible.
func shown(value string) string {
	quoted := strconv.QuoteToASCII(value)
	if len(quoted) <= maxShown {
		return quoted
	}
	return fmt.Sprintf(`%s..." (%d characters)`, quoted[:maxShown], len(value))
}

func shownList(values []string) string {
	quoted := make([]string, len(values))
	for index, value := range values {
		quoted[index] = shown(value)
	}
	return strings.Join(quoted, ", ")
}
