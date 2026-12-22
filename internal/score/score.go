// Package score turns the findings of a scan into a verdict.
package score

import (
	"fmt"

	"github.com/spasovskibojan/fend/internal/signals"
)

// Max is the highest score. More findings add nothing above it.
const Max = 100

// Verdict is what the caller should do with the scanned text.
type Verdict string

const (
	Allow  Verdict = "allow"
	Review Verdict = "review"
	Block  Verdict = "block"
)

// Thresholds are the lowest scores that ask for review and that block.
type Thresholds struct {
	Review int
	Block  int
}

// Validate keeps every verdict reachable.
func (t Thresholds) Validate() error {
	if t.Review <= 0 || t.Review >= t.Block || t.Block > Max {
		return fmt.Errorf("thresholds need 0 < review < block <= %d, got review %d and block %d", Max, t.Review, t.Block)
	}
	return nil
}

// Judge adds up the points and compares the total with the thresholds. A hard
// block wins over any score.
func Judge(hits []signals.Hit, thresholds Thresholds) (int, Verdict) {
	total, hardBlock := 0, false
	for _, hit := range hits {
		total += hit.Points
		hardBlock = hardBlock || hit.HardBlock
	}
	total = min(total, Max)

	switch {
	case hardBlock || total >= thresholds.Block:
		return total, Block
	case total >= thresholds.Review:
		return total, Review
	}
	return total, Allow
}
