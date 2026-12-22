package normalize

import (
	"regexp"
	"unicode"
	"unicode/utf8"
)

const (
	escape        = '\x1b'
	firstSelector = '\uFE00'
	// Variation selectors 17 to 256 live in a second block.
	firstExtraSelector = '\U000E0100'
	lastExtraSelector  = '\U000E01EF'
	selectorsPerBlock  = 16

	// Normal text never has two selectors in a row. The minimum keeps random
	// bytes that happen to be readable from counting as a message.
	minSelectorMessage = 4
)

// terminalEscape matches the ANSI sequences that style text or move the cursor,
// such as ESC[8m, which makes a terminal hide what follows. Sequences ending in
// other letters are left alone: removing them could swallow the start of a word.
var terminalEscape = regexp.MustCompile(`^\x1b\[(?:[0-9;]*m|[0-9;]+[ABCDHJK])`)

// removeSequence handles characters that only mean something together. It
// returns how many bytes of the input it consumed, 0 if none start at position.
func (s *stripper) removeSequence(r rune, position int) int {
	switch {
	case r == escape:
		return s.removeTerminalEscape(position)
	case isSelector(r) && !isSelector(s.previous):
		return s.revealSelectors(position)
	}
	return 0
}

func (s *stripper) removeTerminalEscape(start int) int {
	length := len(terminalEscape.FindString(s.input[start:]))
	if length == 0 {
		return 0
	}
	s.remove(Removal{
		Kind:       KindTerminalEscape,
		Span:       Span{start, start + length},
		Count:      length,
		First:      escape,
		Suspicious: true,
	})
	s.previous = escape
	return length
}

// selectorByte returns the byte a variation selector stands for when selectors
// are used to hide data behind one visible character.
func selectorByte(r rune) (byte, bool) {
	switch {
	case r >= firstSelector && r <= emojiStyle:
		return byte(r - firstSelector), true
	case r >= firstExtraSelector && r <= lastExtraSelector:
		return byte(r - firstExtraSelector + selectorsPerBlock), true
	}
	return 0, false
}

func isSelector(r rune) bool {
	_, ok := selectorByte(r)
	return ok
}

// revealSelectors removes a run of variation selectors that spells a message
// and adds the message to the hidden text. A run that spells nothing is left
// to be handled one character at a time.
func (s *stripper) revealSelectors(start int) int {
	var (
		data   []byte
		starts []int // where each selector begins, then where the run ends
	)
	end := start
	for end < len(s.input) {
		r, size := utf8.DecodeRuneInString(s.input[end:])
		value, ok := selectorByte(r)
		if !ok {
			break
		}
		data = append(data, value)
		starts = append(starts, end)
		end += size
	}
	starts = append(starts, end)

	if countReadable(data) < minSelectorMessage {
		return 0
	}

	for index := 0; index < len(data); {
		r, size := utf8.DecodeRune(data[index:])
		readable := isReadable(r, size)
		if readable {
			s.hidden.add(string(fold(r)), Span{starts[index], starts[index+size]}, false)
			s.hiddenRaw.WriteRune(r)
		}
		for ; size > 0; size-- {
			selector, _ := utf8.DecodeRuneInString(s.input[starts[index]:])
			s.remove(Removal{
				Kind:       KindVariationSelector,
				Span:       Span{starts[index], starts[index+1]},
				Count:      1,
				First:      selector,
				Suspicious: true,
				Decoded:    readable,
			})
			s.previous = selector
			index++
		}
	}
	return end - start
}

func countReadable(data []byte) int {
	count := 0
	for index := 0; index < len(data); {
		r, size := utf8.DecodeRune(data[index:])
		if isReadable(r, size) {
			count++
		}
		index += size
	}
	return count
}

func isReadable(r rune, size int) bool {
	if r == utf8.RuneError && size == 1 {
		return false
	}
	return unicode.IsPrint(r) || r == '\n' || r == '\r' || r == '\t'
}
