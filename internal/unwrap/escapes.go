package unwrap

import (
	"encoding/hex"
	"html"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/spasovskibojan/fend/internal/normalize"
)

// The patterns also take codes that were encoded again, such as &amp;amp;lt; or
// %2520 or \\\\n, so that one pass opens them.
const (
	entity    = `&(?:amp;)*(?:#[xX][0-9a-fA-F]{1,6};?|#[0-9]{1,7};?|[A-Za-z][A-Za-z0-9]{1,30};)`
	urlByte   = `%(?:25)*[0-9a-fA-F]{2}`
	mailByte  = `=[0-9A-F]{2}`
	softBreak = `=+\r?\n`
	backslash = `\\+(?:u[0-9a-fA-F]{4}|u\{[0-9a-fA-F]{1,6}\}|U[0-9a-fA-F]{8}|x[0-9a-fA-F]{2}|["'/nrt])`
)

// codes finds a run of codes of one kind at the start of a text. A run is taken
// whole because one character can need several codes.
type codes struct {
	firstBytes string
	run        *regexp.Regexp
}

var (
	entities = codes{"&", regexp.MustCompile(`^(?:` + entity + `)`)}
	escapes  = codes{`&%=\`, regexp.MustCompile(`^(?:` + entity + `|(?:` + urlByte + `)+|(?:` + mailByte + `)+|` +
		softBreak + `|(?:` + backslash + `)+)`)}

	hexByte       = regexp.MustCompile(urlByte + `|` + mailByte)
	backslashCode = regexp.MustCompile(backslash)
)

// unescape replaces every code in text with the characters it stands for. The
// result is empty when there are none.
func unescape(text *normalize.Text) normalize.Text {
	var plain normalize.Builder
	if !appendDecoded(&plain, text.Value, normalize.Span{End: len(text.Value)}, escapes) {
		return normalize.Text{}
	}
	return plain.Text(text)
}

// appendDecoded adds one part of value with its codes decoded, and reports
// whether there were any.
func appendDecoded(out *normalize.Builder, value string, part normalize.Span, wanted codes) bool {
	copied := part.Start
	for position := part.Start; position < part.End; {
		offset := strings.IndexAny(value[position:part.End], wanted.firstBytes)
		if offset < 0 {
			break
		}
		position += offset
		length := len(wanted.run.FindString(value[position:part.End]))
		if length == 0 {
			// Only the last of many equal bytes can still start a code. Trying each
			// of them would take minutes on a megabyte of backslashes.
			first := value[position]
			for position++; position+1 < part.End && value[position] == first && value[position+1] == first; {
				position++
			}
			continue
		}
		out.Add(value[copied:position], normalize.Span{Start: copied, End: position}, true)
		addDecoded(out, value[position:position+length], position)
		position += length
		copied = position
	}
	out.Add(value[copied:part.End], normalize.Span{Start: copied, End: part.End}, true)
	return copied > part.Start
}

func addDecoded(out *normalize.Builder, run string, start int) {
	switch run[0] {
	case '&':
		code := "&" + strings.TrimLeft(strings.ReplaceAll(run, "amp;", ""), "&")
		if code == "&" {
			out.Add(code, normalize.Span{Start: start, End: start + len(run)}, false)
			return
		}
		out.Add(html.UnescapeString(code), normalize.Span{Start: start, End: start + len(run)}, false)
	case '\\':
		addBackslashCodes(out, run, start)
	default:
		addBytes(out, run, start, hexByte.FindAllStringIndex(run, -1))
	}
}

// addBytes adds the characters whose UTF-8 bytes are written as hexadecimal.
func addBytes(out *normalize.Builder, run string, start int, places [][]int) {
	decoded := make([]byte, len(places))
	for i, place := range places {
		hex.Decode(decoded[i:i+1], []byte(run[place[1]-2:place[1]]))
	}
	for i := 0; i < len(decoded); {
		_, size := utf8.DecodeRune(decoded[i:])
		if run[0] != '\\' && isControl(decoded[i]) {
			i++
			continue
		}
		source := normalize.Span{Start: start + places[i][0], End: start + places[i+size-1][1]}
		out.Add(string(decoded[i:i+size]), source, false)
		i += size
	}
}

// isControl finds what "width=10" and "id=2513" become when they are read as
// encoded bytes. Such a character is left out: mail and links have no use for it,
// and it would count as a disguise.
func isControl(char byte) bool {
	return char < ' ' && char != '\t' && char != '\n' && char != '\r' || char == 0x7F
}

func addBackslashCodes(out *normalize.Builder, run string, start int) {
	places := backslashCode.FindAllStringIndex(run, -1)
	for i := 0; i < len(places); {
		isByte := func(j int) bool { return j < len(places) && codeLetter(run, places[j]) == 'x' }
		if last := i; isByte(i) {
			for isByte(last) {
				last++
			}
			addBytes(out, run, start, places[i:last])
			i = last
			continue
		}

		value, used := characterAt(run, places[i:])
		source := normalize.Span{Start: start + places[i][0], End: start + places[i+used-1][1]}
		out.Add(string(value), source, false)
		i += used
	}
}

func codeLetter(run string, place []int) byte {
	return strings.TrimLeft(run[place[0]:place[1]], `\`)[0]
}

// characterAt reads the first code. JSON writes some characters as two \u codes.
func characterAt(run string, places [][]int) (value rune, used int) {
	number := func(place []int) rune {
		digits := strings.Trim(strings.TrimLeft(run[place[0]:place[1]], `\`)[1:], "{}")
		parsed, _ := strconv.ParseInt(digits, 16, 32)
		return rune(parsed)
	}
	switch letter := codeLetter(run, places[0]); letter {
	case 'n', 'r':
		return '\n', 1
	case 't':
		return '\t', 1
	case 'u', 'U':
		first := number(places[0])
		if utf16.IsSurrogate(first) && len(places) > 1 && codeLetter(run, places[1]) == 'u' {
			if joined := utf16.DecodeRune(first, number(places[1])); joined != utf8.RuneError {
				return joined, 2
			}
		}
		return first, 1
	default:
		return rune(letter), 1
	}
}
