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
	// Hidden is the message decoded from tag characters or variation selectors,
	// cleaned the same way as the visible text, for matching.
	Hidden Text
	// HiddenRaw is the same message exactly as it was written, for evidence.
	HiddenRaw string
	// HiddenSpan runs from the first to the last character of that message.
	HiddenSpan Span
	Removed    []Removal
}

// Removal is a stretch of neighbouring characters of one kind that were left
// out of the text.
type Removal struct {
	Kind  Kind
	Span  Span
	Count int
	// First is the first of the removed characters.
	First rune
	// Suspicious is false where normal text uses these characters, such as the
	// joiners inside a family emoji.
	Suspicious bool
	// Decoded marks characters that are part of the hidden message.
	Decoded bool
}

// Normalize accepts any input, including invalid UTF-8.
func Normalize(input string) Result {
	s := stripper{input: input}
	s.run()

	clean := composeAndFold(s.visible.Text(nil))
	return Result{
		Clean:      clean,
		Hidden:     composeAndFold(s.hidden.Text(nil)),
		HiddenRaw:  s.hiddenRaw.String(),
		HiddenSpan: s.hiddenSpan,
		Removed:    s.removed,
	}
}

// NormalizeText normalizes a text that was itself taken out of an input. All
// spans refer to that input.
func NormalizeText(text Text) Result {
	result := Normalize(text.Value)
	result.Clean.parent = &text
	result.Hidden.parent = &text
	result.HiddenSpan = text.Source(result.HiddenSpan.Start, result.HiddenSpan.End)
	for i, removal := range result.Removed {
		result.Removed[i].Span = text.Source(removal.Span.Start, removal.Span.End)
	}
	return result
}

type stripper struct {
	input      string
	visible    Builder
	hidden     Builder
	hiddenRaw  strings.Builder
	hiddenSpan Span
	removed    []Removal

	marks, hiddenMarks markLimit

	previous rune // the character before the current one, visible or not
	base     rune // the last visible character
	letter   rune // the last visible character, skipping marks that scripts share
}

func (s *stripper) run() {
	for position := 0; position < len(s.input); {
		position += s.step(position)
	}
}

// step handles what starts at position and returns its length in bytes.
func (s *stripper) step(position int) int {
	r, size := utf8.DecodeRuneInString(s.input[position:])

	if length := s.removeSequence(r, position); length > 0 {
		return length
	}

	span := Span{position, position + size}
	if kind, invisible := invisibleKind(r); invisible {
		s.removeInvisible(kind, r, span)
		return size
	}
	if s.marks.exceeded(r) {
		s.remove(Removal{Kind: KindExcessMark, Span: span, Count: 1, First: r, Suspicious: true})
		s.previous = r
		return size
	}

	s.keep(r, span)
	if r == blackFlag {
		size += s.removeFlagTags(span.End)
	}
	return size
}

func (s *stripper) keep(r rune, span Span) {
	s.previous, s.base = r, r
	if !unicode.Is(unicode.Inherited, r) {
		s.letter = r
	}

	isInvalidByte := r == utf8.RuneError && span.End-span.Start == 1
	if isInvalidByte {
		s.visible.Add(string(utf8.RuneError), span, false)
		return
	}
	s.visible.Add(s.input[span.Start:span.End], span, true)
}

func (s *stripper) removeInvisible(kind Kind, r rune, span Span) {
	next, _ := utf8.DecodeRuneInString(s.input[span.End:])
	around := context{position: span.Start, previous: s.previous, base: s.base, letter: s.letter, next: next}
	removal := Removal{Kind: kind, Span: span, Count: 1, First: r, Suspicious: !around.isOrdinary(r)}
	if kind == KindTag {
		removal.Decoded = s.revealTag(r, span)
	}
	s.remove(removal)
	s.previous = r
}

func (s *stripper) remove(removal Removal) {
	if len(s.removed) > 0 {
		last := &s.removed[len(s.removed)-1]
		continuesLast := last.Span.End == removal.Span.Start && last.Kind == removal.Kind &&
			last.Suspicious == removal.Suspicious && last.Decoded == removal.Decoded
		if continuesLast {
			last.Span.End = removal.Span.End
			last.Count += removal.Count
			return
		}
	}
	s.removed = append(s.removed, removal)
}

// revealTag adds the character a tag stands for to the hidden text, and reports
// whether it stands for one.
func (s *stripper) revealTag(tag rune, span Span) bool {
	decoded, isText := decodeTag(tag)
	if isText {
		s.reveal(decoded, span)
	}
	return isText
}

// reveal adds a decoded character to the hidden message. The matching copy gets
// the same treatment as visible text.
func (s *stripper) reveal(r rune, span Span) {
	if s.hiddenRaw.Len() == 0 {
		s.hiddenSpan.Start = span.Start
	}
	s.hiddenSpan.End = span.End
	s.hiddenRaw.WriteRune(r)

	if _, invisible := invisibleKind(r); invisible || s.hiddenMarks.exceeded(r) {
		return
	}
	s.hidden.Add(string(r), span, false)
}

func (s *stripper) removeFlagTags(position int) int {
	length := flagTagLength(s.input[position:])
	if length > 0 {
		first, _ := utf8.DecodeRuneInString(s.input[position:])
		s.remove(Removal{
			Kind:  KindTag,
			Span:  Span{position, position + length},
			Count: utf8.RuneCountInString(s.input[position : position+length]),
			First: first,
		})
		s.previous = cancelTag
	}
	return length
}

func composeAndFold(visible Text) Text {
	var (
		clean    Builder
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
		// Some letters only have a single-character form in lower case: J with a
		// caron has none, j with a caron does.
		if utf8.RuneCount(folded) > 1 {
			folded = appendFolded(folded[:0], norm.NFKC.Bytes(folded))
		}

		source := visible.Source(start, end)
		aligned := len(folded) == source.End-source.Start &&
			utf8.RuneCount(folded) == 1 && utf8.RuneCountInString(visible.Value[start:end]) == 1
		clean.Add(string(folded), source, aligned)
	}
	return clean.Text(nil)
}

func appendFolded(folded, segment []byte) []byte {
	for _, r := range string(segment) {
		// NFKC inserts an invisible joiner into very long runs of characters
		// that attach to each other, such as Korean vowels.
		if _, invisible := invisibleKind(r); !invisible {
			folded = utf8.AppendRune(folded, Fold(r))
		}
	}
	return folded
}

// Fold is how normalized text writes r: characters that differ only in case
// become the same one. Going through upper case also unifies variants with no
// lower-case link, such as ı and i.
func Fold(r rune) rune {
	switch r {
	case '\v', '\u0085', '\u2028', '\u2029':
		return '\n' // line breaks that regexp's \s and ^ don't recognize
	case '\u1680', '\u2800':
		return ' ' // look like spaces, but neither NFKC nor \s treats them as one
	}
	return unicode.ToLower(unicode.ToUpper(r))
}
