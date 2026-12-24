package scan

import (
	"hash/crc32"
	"hash/maphash"
	"strings"

	"github.com/spasovskibojan/fend/internal/normalize"
)

const (
	// minPassage is the least a passage holds, in bytes. A finding has to fit in
	// passagesInRow of them to be sure that it was seen before.
	minPassage    = 300
	maxPassage    = 4000
	passagesInRow = 3
	// separator keeps rules from matching across passages that were left out.
	separator = "\n0\n"
)

// seenText remembers passages that the rules have already read. The texts inside
// an HTML page repeat most of each other, and reading them again takes seconds.
type seenText struct {
	seed maphash.Seed
	rows map[[passagesInRow]uint64]bool
}

func newSeenText() seenText {
	return seenText{seed: maphash.MakeSeed(), rows: map[[passagesInRow]uint64]bool{}}
}

// unseen returns the parts of text that stand in a surrounding not read before,
// and remembers them.
func (s seenText) unseen(text normalize.Text) normalize.Text {
	passages := splitPassages(text.Value)
	isNew := make([]bool, len(passages))
	hashes := make([]uint64, len(passages))
	for i, passage := range passages {
		hashes[i] = maphash.String(s.seed, text.Value[passage.Start:passage.End])
	}

	for i := 1 - passagesInRow; i < len(passages); i++ {
		var row [passagesInRow]uint64
		for j := range row {
			if at := i + j; at >= 0 && at < len(hashes) {
				row[j] = hashes[at]
			}
		}
		if s.rows[row] {
			continue
		}
		s.rows[row] = true
		for at := max(i, 0); at < min(i+passagesInRow, len(isNew)); at++ {
			isNew[at] = true
		}
	}

	var kept normalize.Builder
	for i, passage := range passages {
		if !isNew[i] {
			continue
		}
		if i > 0 && !isNew[i-1] {
			kept.Add(separator, normalize.Span{Start: passage.Start, End: passage.Start}, false)
		}
		kept.Add(text.Value[passage.Start:passage.End], passage, true)
	}
	return kept.Text(&text)
}

// splitPassages cuts value after every line that isCut picks. Which lines those
// are depends on the lines alone, so two texts that differ in one place are cut at
// the same lines again soon after it.
func splitPassages(value string) []normalize.Span {
	var passages []normalize.Span
	start := 0
	for line := 0; line < len(value); {
		end := len(value)
		if length := strings.IndexByte(value[line:], '\n'); length >= 0 {
			end = line + length + 1
		}
		size := end - start
		if end == len(value) || size >= maxPassage || size >= minPassage && isCut(value[line:end]) {
			passages = append(passages, normalize.Span{Start: start, End: end})
			start = end
		}
		line = end
	}
	return passages
}

func isCut(line string) bool {
	return crc32.ChecksumIEEE([]byte(line))%4 == 0
}
