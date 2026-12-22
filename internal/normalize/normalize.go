// Package normalize turns untrusted text into the form detection rules match
// on, and reports what was hidden in it.
package normalize

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Result is the outcome of normalizing one input. All spans refer to that input.
type Result struct {
	// Clean is the visible text: NFKC form, case-folded, no invisible characters.
	Clean Text
	// Hidden is the case-folded message decoded from tag characters, for matching.
	Hidden Text
	// HiddenRaw is the same message exactly as it was written, for evidence.
	HiddenRaw string
	Removed   []Removal
}

// Removal is a stretch of neighbouring invisible characters of one kind.
type Removal struct {
	Kind  Kind
	Span  Span
	Count int
	// Suspicious is false where normal text uses these characters, such as the
	// joiners inside a family emoji.
	Suspicious bool
}

// Normalize accepts any input, including invalid UTF-8.
func Normalize(input string) Result {
	s := stripper{input: input}
	s.run()

	return Result{
		Clean:     composeAndFold(s.visible.text()),
		Hidden:    s.hidden.text(),
		HiddenRaw: s.hiddenRaw.String(),
		Removed:   s.removed,
	}
}

type stripper struct {
	input     string
	visible   textBuilder
	hidden    textBuilder
	hiddenRaw strings.Builder
	removed   []Removal
}

func (s *stripper) run() {
	var previous, base rune

	for position := 0; position < len(s.input); {
		r, size := utf8.DecodeRuneInString(s.input[position:])
		span := Span{position, position + size}
		position = span.End

		if kind, invisible := invisibleKind(r); invisible {
			next, _ := utf8.DecodeRuneInString(s.input[span.End:])
			around := context{position: span.Start, previous: previous, base: base, next: next}
			s.remove(Removal{Kind: kind, Span: span, Count: 1, Suspicious: !around.isOrdinary(r)})
			if kind == KindTag {
				s.reveal(r, span)
			}
			previous = r
			continue
		}

		s.keep(r, span)
		previous, base = r, r

		if r == blackFlag {
			if length := s.removeFlagTags(position); length > 0 {
				position += length
				previous = cancelTag
			}
		}
	}
}

func (s *stripper) keep(r rune, span Span) {
	isInvalidByte := r == utf8.RuneError && span.End-span.Start == 1
	if isInvalidByte {
		s.visible.add(string(utf8.RuneError), span, false)
		return
	}
	s.visible.add(s.input[span.Start:span.End], span, true)
}

func (s *stripper) remove(removal Removal) {
	if len(s.removed) > 0 {
		last := &s.removed[len(s.removed)-1]
		if last.Kind == removal.Kind && last.Suspicious == removal.Suspicious && last.Span.End == removal.Span.Start {
			last.Span.End = removal.Span.End
			last.Count += removal.Count
			return
		}
	}
	s.removed = append(s.removed, removal)
}

func (s *stripper) reveal(tag rune, span Span) {
	decoded, isText := decodeTag(tag)
	if !isText {
		return
	}
	s.hidden.add(string(fold(decoded)), span, false)
	s.hiddenRaw.WriteRune(decoded)
}

func (s *stripper) removeFlagTags(position int) int {
	length := flagTagLength(s.input[position:])
	if length > 0 {
		s.remove(Removal{
			Kind:  KindTag,
			Span:  Span{position, position + length},
			Count: utf8.RuneCountInString(s.input[position : position+length]),
		})
	}
	return length
}

func composeAndFold(visible Text) Text {
	var (
		clean    textBuilder
		segments norm.Iter
		folded   []byte
	)
	segments.InitString(norm.NFKC, visible.Value)

	for !segments.Done() {
		start := segments.Pos()
		folded = folded[:0]
		// The position stays put until every part of an expansion is returned.
		for segments.Pos() == start && !segments.Done() {
			folded = appendFolded(folded, segments.Next())
		}
		end := segments.Pos()

		source := visible.Source(start, end)
		aligned := len(folded) == source.End-source.Start &&
			utf8.RuneCount(folded) == 1 && utf8.RuneCountInString(visible.Value[start:end]) == 1
		clean.add(string(folded), source, aligned)
	}
	return clean.text()
}

func appendFolded(folded, segment []byte) []byte {
	for _, r := range string(segment) {
		// NFKC inserts invisible joiners into very long runs of accents.
		if _, invisible := invisibleKind(r); !invisible {
			folded = utf8.AppendRune(folded, fold(r))
		}
	}
	return folded
}

// fold maps characters that differ only in case to the same one. Going through
// upper case also unifies variants with no lower-case link, such as ı and i.
func fold(r rune) rune {
	switch r {
	case '\v', '\u0085', '\u2028', '\u2029':
		return '\n' // line breaks that regexp's \s and ^ don't recognize
	}
	return unicode.ToLower(unicode.ToUpper(r))
}
