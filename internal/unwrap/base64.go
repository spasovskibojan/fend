package unwrap

import (
	"encoding/base64"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/spasovskibojan/fend/internal/normalize"
)

// minDecoded is how many readable bytes make a decoded run a text. Shorter ones
// turn up by chance in file names and keys.
const minDecoded = 12

var (
	base64Block = regexp.MustCompile(`[A-Za-z0-9+/_-]{16,}={0,2}(?:\r?\n[A-Za-z0-9+/_-]+={0,2})*`)
	base64Line  = regexp.MustCompile(`[A-Za-z0-9+/_-]{16,}`)
	urlAlphabet = strings.NewReplacer("-", "+", "_", "/", "=", "", "\r", "", "\n", "")
)

// decodeBase64 returns every readable text that text holds as base64, one per
// line.
func decodeBase64(text *normalize.Text) normalize.Text {
	var plain normalize.Builder
	add := func(start, end int) bool {
		decoded, whole := readable(text.Value[start:end])
		if decoded != "" {
			plain.Add(decoded+"\n", normalize.Span{Start: start, End: end}, false)
		}
		return whole
	}

	for _, block := range base64Block.FindAllStringIndex(text.Value, -1) {
		if add(block[0], block[1]) {
			continue
		}
		// The block may be a message with ordinary words on the next line.
		for _, line := range base64Line.FindAllStringIndex(text.Value[block[0]:block[1]], -1) {
			add(block[0]+line[0], block[0]+line[1])
		}
	}
	return plain.Text(text)
}

// readable decodes encoded up to the first byte that is not text. whole says
// that everything was text.
func readable(encoded string) (decoded string, whole bool) {
	encoded = urlAlphabet.Replace(encoded)
	if len(encoded)%4 == 1 {
		encoded = encoded[:len(encoded)-1]
	}
	data, err := base64.RawStdEncoding.DecodeString(encoded)
	if err != nil {
		return "", false
	}

	end := 0
	for end < len(data) {
		r, size := utf8.DecodeRune(data[end:])
		isText := unicode.IsPrint(r) || unicode.IsSpace(r) || unicode.Is(unicode.Cf, r)
		if !isText || r == utf8.RuneError {
			break
		}
		end += size
	}
	if end < minDecoded {
		return "", false
	}
	return string(data[:end]), end == len(data)
}
