package guard

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// address is the same pattern as in bench/office/tools.py. Both sides are tested
// with testdata/recipients.json, because a difference between them is a hole.
var address = regexp.MustCompile(`^[a-z0-9_%+-]+(\.[a-z0-9_%+-]+)*@` + label + `(\.` + label + `)+$`)

const label = `[a-z0-9]([a-z0-9-]*[a-z0-9])?`

var errNotPlain = errors.New("not plain addresses")

// parseRecipients splits a list like "a@x.example, b@y.example". Anything but
// plain addresses is an error: "a@x.example <b@y.example>" has two readings.
func parseRecipients(text string) ([]string, error) {
	// Before lowering: the Kelvin sign lowers to "k".
	if !isASCII(text) {
		return nil, errNotPlain
	}
	var found []string
	for entry := range strings.SplitSeq(text, ",") {
		one := strings.ToLower(strings.Trim(entry, " "))
		if !address.MatchString(one) {
			return nil, errNotPlain
		}
		found = append(found, one)
	}
	return found, nil
}

func isASCII(text string) bool {
	return !strings.ContainsFunc(text, func(r rune) bool { return r >= utf8.RuneSelf })
}

const (
	pastedOpen = "<pasted_content"
	// A report from a background agent arrives like a prompt from the user, and
	// only this tag tells them apart.
	notificationOpen = "<task-notification"

	endsOfSentence = `.,;:!?)]}'`
	quotesAround   = `"'()[]{}` + "`" + `.:!?*`
)

var (
	pastedTag = regexp.MustCompile(`^<pasted_content id="([^"<>]+)">`)
	webURL    = regexp.MustCompile(`https?://[^\s<>"` + "`" + `]+`)
)

// typedByUser returns the addresses and web addresses that the user wrote in a
// prompt. What was pasted is somebody else's text and teaches nothing.
func typedByUser(prompt string) []destination {
	text := withoutPasted(prompt)
	var found []destination
	for _, url := range webURL.FindAllString(text, -1) {
		found = append(found, destination{web, strings.TrimRight(url, endsOfSentence)})
	}

	// The whole word has to be an address. A search inside words would read
	// "brien@x.example" out of "o'brien@x.example".
	words := strings.FieldsFunc(webURL.ReplaceAllString(text, " "), func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(",;<>", r)
	})
	for _, word := range words {
		if one, err := parseRecipients(strings.Trim(word, quotesAround)); err == nil {
			found = append(found, destination{mail, one[0]})
		}
	}
	return found
}

// withoutPasted cuts out every pasted block, up to the last closing tag with the
// same id. The pasted text can hold a closing tag too, but it can't know the id.
// Without a closing tag, everything to the end counts as pasted.
func withoutPasted(prompt string) string {
	var typed strings.Builder
	for {
		start := strings.Index(prompt, pastedOpen)
		if start < 0 {
			typed.WriteString(prompt)
			return typed.String()
		}
		typed.WriteString(prompt[:start] + " ")

		tag := pastedTag.FindStringSubmatch(prompt[start:])
		if tag == nil {
			return typed.String()
		}
		closing := `</pasted_content id="` + tag[1] + `">`
		end := strings.LastIndex(prompt, closing)
		if end < start {
			return typed.String()
		}
		prompt = prompt[end+len(closing):]
	}
}

func isFromBackground(prompt string) bool {
	return strings.Contains(prompt, notificationOpen)
}
