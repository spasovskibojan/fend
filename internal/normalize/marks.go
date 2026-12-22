package normalize

import (
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// maxMarks is how many characters may attach to one base character before
// further marks are dropped. Real text needs only a few. In longer stacks NFKC
// stops reordering partway, so normalizing again would give a different result.
const maxMarks = 8

// markLimit counts the characters that attach to the same base character.
type markLimit struct{ attached int }

// exceeded counts r and reports whether it is a mark too many. It counts r as
// NFKC takes it apart, so that a second pass finds no more than the first did.
// Only marks are dropped: Korean vowels and some Indic signs also attach, but
// long runs of them are ordinary writing and keep their order.
func (m *markLimit) exceeded(r rune) bool {
	if r < utf8.RuneSelf {
		m.attached = 0
		return false
	}

	properties := norm.NFKC.PropertiesString(string(r))
	parts := properties.Decomposition()
	if parts == nil {
		parts = utf8.AppendRune(nil, r)
	}

	attached := m.attached
	for len(parts) > 0 {
		part := norm.NFKC.Properties(parts)
		if part.BoundaryBefore() {
			attached = 0
		} else {
			attached++
		}
		parts = parts[part.Size():]
	}

	if properties.LeadCCC() != 0 && attached > maxMarks {
		return true
	}
	m.attached = attached
	return false
}
