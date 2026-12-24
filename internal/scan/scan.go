// Package scan runs the whole check on one piece of text: normalize, run the
// signals, judge the score.
package scan

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/spasovskibojan/fend/internal/classifier"
	"github.com/spasovskibojan/fend/internal/normalize"
	"github.com/spasovskibojan/fend/internal/policy"
	"github.com/spasovskibojan/fend/internal/score"
	"github.com/spasovskibojan/fend/internal/signals"
	"github.com/spasovskibojan/fend/internal/unwrap"
)

// MaxInputBytes bounds memory: normalizing can allocate about 200 times the
// size of its input.
const MaxInputBytes = 1 << 20

// ErrTooLarge means nothing was scanned. Callers must not treat it as allowed,
// and must not scan a shortened copy: the cut-off tail would go unchecked.
var ErrTooLarge = fmt.Errorf("input is over %d bytes", MaxInputBytes)

// Result is the outcome of one scan.
type Result struct {
	// ScanID depends on the input, the policy and the model, so the same three
	// always get the same id.
	ScanID  string        `json:"scan_id"`
	Verdict score.Verdict `json:"verdict"`
	Score   int           `json:"score"`
	Policy  string        `json:"policy"`
	// Model is the model that was asked, empty when only the rules were used.
	Model   string        `json:"model,omitempty"`
	Signals []signals.Hit `json:"signals"`
}

// Scanner is safe to use from several goroutines at once.
type Scanner struct {
	policy     policy.Policy
	signals    []signals.Signal
	classifier Classifier
}

// Classifier judges the meaning of a text.
type Classifier interface {
	Classify(text string) (classifier.Opinion, error)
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

// WithClassifier returns a scanner that also asks model. A text that the model
// can't judge is never allowed.
func (s *Scanner) WithClassifier(model Classifier) (*Scanner, error) {
	if len(s.policy.Classifier) == 0 {
		return nil, errors.New("policy does not say what the model's scores are worth")
	}
	asking := *s
	asking.classifier = model
	return &asking, nil
}

func (s *Scanner) Scan(input string) (Result, error) {
	if len(input) > MaxInputBytes {
		return Result{}, ErrTooLarge
	}

	hits, model := s.check(input)
	total, verdict := score.Judge(hits, s.policy.Thresholds)

	return Result{
		ScanID:  s.id(input, model),
		Verdict: verdict,
		Score:   total,
		Policy:  s.policy.Version,
		Model:   model,
		Signals: hits,
	}, nil
}

// check runs every signal on the input and on each text inside it. The same
// finding in several of them counts once.
func (s *Scanner) check(input string) (hits []signals.Hit, model string) {
	hits = []signals.Hit{}
	found := map[string]bool{}
	var concealed []signals.Hit
	read := map[bool]seenText{false: newSeenText(), true: newSeenText()}

	asked := question{classifier: s.classifier, read: newSeenText()}

	layers, complete := unwrap.Layers(input)
	for _, layer := range layers {
		text := signals.Input{Result: normalize.NormalizeText(layer.Text), Concealed: layer.Concealed}
		if !layer.Markup {
			asked.ask(text.Clean, layer.Path)
		}
		text.Clean = read[layer.Concealed].unseen(text.Clean)
		text.Skeleton = read[layer.Concealed].unseen(normalize.Skeleton(text.Clean))
		for _, signal := range s.signals {
			for _, hit := range signal.Check(text) {
				for i := range hit.Evidence {
					hit.Evidence[i].Inside = layer.Path
				}
				if layer.Concealed {
					concealed = append(concealed, hit)
				}
				if finding := hit.Signal + hit.Summary; !found[finding] {
					found[finding] = true
					hits = append(hits, hit)
				}
			}
		}
	}

	if hit, isAttack := signals.ConcealedInstruction(concealed, s.policy.Thresholds.Review); isAttack {
		hits = append(hits, hit)
	}
	if !complete {
		hits = append(hits, signals.TooManyLayers(len(input), s.policy.Thresholds.Review))
	}
	if hit, isAttack := signals.ClassifierInjection(asked.worst, s.policy.Classifier); isAttack {
		hits = append(hits, hit)
	}
	if asked.failed {
		hits = append(hits, signals.SidecarUnavailable(len(input), s.policy.Thresholds.Review))
	}
	return hits, asked.model()
}

// question collects what the model says about the texts of one input.
type question struct {
	classifier Classifier
	// read is apart from what the rules read: they also get the HTML source.
	read   seenText
	worst  signals.Judgment
	failed bool
}

func (q *question) ask(text normalize.Text, inside string) {
	if q.classifier == nil || q.failed {
		return
	}
	text = q.read.unseen(text)
	if strings.TrimSpace(text.Value) == "" {
		return
	}
	opinion, err := q.classifier.Classify(text.Value)
	if err != nil {
		q.failed = true
		return
	}
	if q.worst.Model != "" && opinion.Score <= q.worst.Score {
		return
	}
	q.worst = signals.Judgment{
		Model:  opinion.Model,
		Score:  opinion.Score,
		Text:   text.Value[opinion.Span.Start:opinion.Span.End],
		Span:   text.Source(opinion.Span.Start, opinion.Span.End),
		Inside: inside,
	}
}

func (q *question) model() string {
	if q.failed {
		return "unavailable"
	}
	return q.worst.Model
}

// id hashes the input as received. The normalized text would not do: a hidden
// message disappears from it, so two very different inputs would share an id.
func (s *Scanner) id(input, model string) string {
	hash := sha256.New()
	hash.Write(s.policy.Digest[:])
	if model != "" {
		hash.Write([]byte(model + "\x00"))
	}
	hash.Write([]byte(input))
	return "sha256:" + hex.EncodeToString(hash.Sum(nil))
}
