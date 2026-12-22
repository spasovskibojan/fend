package normalize

import (
	"strings"
	"unicode"
)

// Kind names a class of characters that people can't see but models read.
type Kind string

const (
	KindTag               Kind = "tag"
	KindZeroWidth         Kind = "zero_width"
	KindBidiControl       Kind = "bidi_control"
	KindDirectionMark     Kind = "direction_mark"
	KindVariationSelector Kind = "variation_selector"
	KindControl           Kind = "control"
	KindTerminalEscape    Kind = "terminal_escape"
	KindExcessMark        Kind = "excess_mark"
	KindOther             Kind = "other_invisible"
)

const (
	zeroWidthSpace     = '\u200B'
	wordJoiner         = '\u2060'
	zeroWidthNonJoiner = '\u200C'
	zeroWidthJoiner    = '\u200D'
	byteOrderMark      = '\uFEFF'
	textStyle          = '\uFE0E'
	emojiStyle         = '\uFE0F'
	leftRightArrow     = '\u2194'
	informationSource  = '\u2139'
	blackFlag          = '\U0001F3F4'

	firstTag  = '\U000E0000'
	cancelTag = '\U000E007F'
)

// The only flags Unicode recommends spelling with tag characters:
// England, Scotland and Wales.
var flagTags = []string{encodeTags("gbeng"), encodeTags("gbsct"), encodeTags("gbwls")}

func encodeTags(region string) string {
	var tags strings.Builder
	for _, r := range region {
		tags.WriteRune(firstTag + r)
	}
	tags.WriteRune(cancelTag)
	return tags.String()
}

func flagTagLength(afterFlag string) int {
	for _, tags := range flagTags {
		if strings.HasPrefix(afterFlag, tags) {
			return len(tags)
		}
	}
	return 0
}

// decodeTag returns the ASCII character a tag character stands for, if it is
// one that carries text.
func decodeTag(r rune) (rune, bool) {
	decoded := r - firstTag
	isText := decoded >= ' ' && decoded <= '~' || decoded == '\t' || decoded == '\n' || decoded == '\r'
	return decoded, isText
}

func invisibleKind(r rune) (kind Kind, invisible bool) {
	switch {
	case r >= firstTag && r <= cancelTag:
		return KindTag, true
	case r >= zeroWidthSpace && r <= zeroWidthJoiner, r == wordJoiner, r == byteOrderMark:
		return KindZeroWidth, true
	case r >= '\u202A' && r <= '\u202E', r >= '\u2066' && r <= '\u2069':
		return KindBidiControl, true
	case r == '\u200E', r == '\u200F', r == '\u061C':
		return KindDirectionMark, true
	case unicode.Is(unicode.Variation_Selector, r):
		return KindVariationSelector, true
	case unicode.IsControl(r):
		return KindControl, !unicode.IsSpace(r)
	case unicode.Is(unicode.Prepended_Concatenation_Mark, r):
		return "", false // format characters by category, but they are drawn
	case unicode.In(r, unicode.Cf, unicode.Other_Default_Ignorable_Code_Point):
		return KindOther, true
	}
	return "", false
}

// context is what surrounds an invisible character in the input.
type context struct {
	position int
	previous rune // directly before it, visible or not
	base     rune // last visible character before it
	letter   rune // the same, skipping combining marks that scripts share
	next     rune
}

// isOrdinary reports whether normal text would contain r in this place.
func (c context) isOrdinary(r rune) bool {
	followsBase := c.previous == c.base

	switch {
	case r == byteOrderMark:
		return c.position == 0
	case r == zeroWidthJoiner && isEmoji(c.base) && isEmoji(c.next):
		return followsBase || c.previous == emojiStyle
	case r == zeroWidthJoiner, r == zeroWidthNonJoiner:
		return followsBase && (usesJoiners(c.letter) || usesJoiners(c.next))
	case r == zeroWidthSpace, r == wordJoiner:
		return followsBase && writesWithoutSpaces(c.letter)
	case unicode.Is(unicode.Variation_Selector, r):
		return followsBase && takesVariation(c.base, r)
	}
	return false
}

// isEmoji is an approximation: the standard library has no emoji table, and
// almost every emoji that can be joined is in category So.
func isEmoji(r rune) bool {
	isSkinTone := r >= '\U0001F3FB' && r <= '\U0001F3FF'
	isPicture := unicode.Is(unicode.So, r) && r != unicode.ReplacementChar
	return isPicture || isSkinTone || r == leftRightArrow
}

func usesJoiners(r rune) bool {
	return unicode.In(r,
		unicode.Arabic, unicode.Syriac, unicode.Mongolian,
		unicode.Devanagari, unicode.Bengali, unicode.Gurmukhi, unicode.Gujarati,
		unicode.Oriya, unicode.Tamil, unicode.Telugu, unicode.Kannada,
		unicode.Malayalam, unicode.Sinhala, unicode.Khmer, unicode.Myanmar)
}

// writesWithoutSpaces reports scripts that mark word and line breaks with
// invisible characters.
func writesWithoutSpaces(r rune) bool {
	return unicode.In(r, unicode.Khmer, unicode.Myanmar, unicode.Thai, unicode.Lao)
}

func takesVariation(base, selector rune) bool {
	switch {
	case unicode.Is(unicode.Han, base):
		return true
	case selector > emojiStyle:
		return false // the supplementary selectors are only defined for Han
	case unicode.IsDigit(base):
		return selector == textStyle || selector == emojiStyle
	}
	return unicode.IsSymbol(base) || unicode.IsPunct(base) || base == informationSource || usesJoiners(base)
}
