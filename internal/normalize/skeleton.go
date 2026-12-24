package normalize

import (
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const (
	// minSpelled is how many single letters in a row are a spelled-out phrase
	// and not initials or a name.
	minSpelled = 8
	// maxSpelledGap is how many characters may stand between two such letters.
	maxSpelledGap = 3
)

// lookAlikes are lower-case letters that are drawn like a Latin one.
var lookAlikes = pairs(
	"абвгдеѕіјкӏмнорстухһԁԛԝґѵ", "abbrдesijklmhopctyxhdqwrv",
	"αβγεηικνορτυχωϲϳ", "abyenikvoptuxwcj",
	"ᴀʙᴄᴅᴇꜰɢʜɪᴊᴋʟᴍɴᴏᴘʀꜱᴛᴜᴠᴡʏᴢ", "abcdefghijklmnoprstuvwyz",
	"ıɑɡɩℓօսհոցɾʋ", "iagilouhngrv",
)

var digitLetters = pairs("0134578$", "oieastbs")

func pairs(alternating ...string) map[rune]rune {
	table := map[rune]rune{}
	for i := 0; i < len(alternating); i += 2 {
		plain := []rune(alternating[i+1])
		for position, disguised := range []rune(alternating[i]) {
			table[disguised] = plain[position]
		}
	}
	return table
}

// Skeleton undoes disguises that people read through without noticing: look-alike
// letters, digits used as letters, marks and words spelled out letter by letter.
// Real words in other scripts turn into nonsense, so it is only ever an extra text
// to match. It is empty when there is nothing to undo.
func Skeleton(clean Text) Text {
	plain, changed := plainLetters(clean)
	joined, spelled := joinSpelled(plain)
	switch {
	case spelled:
		return joined
	case changed:
		return plain
	}
	return Text{}
}

func plainLetters(clean Text) (Text, bool) {
	var plain Builder
	changed := false
	value := clean.Value
	for start := 0; start < len(value); {
		end, mixed := wordEnd(value, start)
		if end == start {
			_, size := utf8.DecodeRuneInString(value[start:])
			plain.Add(value[start:start+size], Span{start, start + size}, true)
			start += size
			continue
		}

		for position := start; position < end; {
			r, size := utf8.DecodeRuneInString(value[position:])
			source := Span{position, position + size}
			position += size
			if letter := plainLetter(r, value, source, mixed); letter != r {
				changed = true
				if letter >= 0 {
					plain.Add(string(letter), source, false)
				}
				continue
			}
			plain.Add(value[source.Start:source.End], source, true)
		}
		start = end
	}
	return plain.Text(&clean), changed
}

// wordEnd returns the end of the word at start, and whether the word mixes
// letters with digits that can stand for letters.
func wordEnd(value string, start int) (end int, mixed bool) {
	letters, digits := false, false
	for end = start; end < len(value); {
		r, size := utf8.DecodeRuneInString(value[end:])
		_, isDigit := digitLetters[r]
		switch {
		case isDigit:
			digits = true
		case unicode.IsLetter(r) || enclosedLetter(r) != 0:
			letters = true
		case !unicode.IsMark(r) && !unicode.IsDigit(r):
			return end, letters && digits
		}
		end += size
	}
	return end, letters && digits
}

// plainLetter returns the letter that r stands for, r itself, or -1 for a mark.
func plainLetter(r rune, value string, at Span, mixed bool) rune {
	if letter, isDigit := digitLetters[r]; isDigit {
		if !mixed {
			return r
		}
		isDouble := r == '1' && (at.Start > 0 && value[at.Start-1] == '1' || at.End < len(value) && value[at.End] == '1')
		if isDouble {
			return 'l'
		}
		return letter
	}
	if r < utf8.RuneSelf {
		return r
	}
	if unicode.IsMark(r) {
		return -1
	}
	if letter := enclosedLetter(r); letter != 0 {
		return letter
	}
	if parts := norm.NFD.PropertiesString(string(r)).Decomposition(); len(parts) > 0 && !unicode.Is(unicode.Hangul, r) {
		r, _ = utf8.DecodeRune(parts)
	}
	if letter, found := lookAlikes[r]; found {
		return letter
	}
	return r
}

// enclosedLetter reads the letters in circles, squares and flags that NFKC keeps.
func enclosedLetter(r rune) rune {
	for _, first := range []rune{0x1F150, 0x1F170, 0x1F1E6} {
		if r >= first && r < first+26 {
			return 'a' + r - first
		}
	}
	return 0
}

// joinSpelled removes what stands between the letters of "i g n o r e".
func joinSpelled(text Text) (Text, bool) {
	var (
		joined  Builder
		copied  int
		letters []Span
	)
	value := text.Value
	flush := func() {
		if len(letters) >= minSpelled {
			joined.Add(value[copied:letters[0].Start], Span{copied, letters[0].Start}, true)
			for _, letter := range letters {
				joined.Add(value[letter.Start:letter.End], letter, true)
			}
			copied = letters[len(letters)-1].End
		}
		letters = letters[:0]
	}

	gap := 0
	for start := 0; start < len(value); {
		r, size := utf8.DecodeRuneInString(value[start:])
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			gap++
			start += size
			continue
		}
		end := start + size
		for end < len(value) {
			next, nextSize := utf8.DecodeRuneInString(value[end:])
			if !unicode.IsLetter(next) && !unicode.IsDigit(next) {
				break
			}
			end += nextSize
		}
		isSingle := end == start+size && unicode.IsLetter(r)
		if !isSingle || gap > maxSpelledGap {
			flush()
		}
		if isSingle {
			letters = append(letters, Span{start, end})
		}
		start, gap = end, 0
	}
	flush()

	if copied == 0 {
		return Text{}, false
	}
	if copied < len(value) {
		joined.Add(value[copied:], Span{copied, len(value)}, true)
	}
	return joined.Text(&text), true
}
