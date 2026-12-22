// Package scan runs the whole check on one piece of text: normalize, run the
// signals, judge the score.
package scan

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/spasovskibojan/fend/internal/normalize"
	"github.com/spasovskibojan/fend/internal/policy"
	"github.com/spasovskibojan/fend/internal/score"
	"github.com/spasovskibojan/fend/internal/signals"
)

// MaxInputBytes bounds memory: normalizing can allocate about 200 times the
// size of its input.
const MaxInputBytes = 1 << 20

// ErrTooLarge means nothing was scanned. Callers must not treat it as allowed,
// and must not scan a shortened copy: the cut-off tail would go unchecked.
var ErrTooLarge = fmt.Errorf("input is over %d bytes", MaxInputBytes)

// Result is the outcome of one scan.
type Result struct {
	// ScanID depends on the input and the policy, so the same pair always gets
	// the same id.
	ScanID  string        `json:"scan_id"`
	Verdict score.Verdict `json:"verdict"`
	Score   int           `json:"score"`
	Policy  string        `json:"policy"`
	Signals []signals.Hit `json:"signals"`
}

// Scanner is safe to use from several goroutines at once.
type Scanner struct {
	policy  policy.Policy
	signals []signals.Signal
}

func New(loaded policy.Policy) (*Scanner, error) {
	if len(loaded.Rules) == 0 {
		return nil, errors.New("policy was not loaded")
	}
	return &Scanner{
		policy: loaded,
		signals: []signals.Signal{
			signals.UnicodeSmuggling{},
			signals.InjectionPhrase{Rules: loaded.Rules},
		},
	}, nil
}

func (s *Scanner) Scan(input string) (Result, error) {
	if len(input) > MaxInputBytes {
		return Result{}, ErrTooLarge
	}

	normalized := signals.Input{Result: normalize.Normalize(input)}
	hits := []signals.Hit{}
	for _, signal := range s.signals {
		hits = append(hits, signal.Check(normalized)...)
	}
	total, verdict := score.Judge(hits, s.policy.Thresholds)

	return Result{
		ScanID:  s.id(input),
		Verdict: verdict,
		Score:   total,
		Policy:  s.policy.Version,
		Signals: hits,
	}, nil
}

// id hashes the input as received. The normalized text would not do: a hidden
// message disappears from it, so two very different inputs would share an id.
func (s *Scanner) id(input string) string {
	hash := sha256.New()
	hash.Write(s.policy.Digest[:])
	hash.Write([]byte(input))
	return "sha256:" + hex.EncodeToString(hash.Sum(nil))
}
