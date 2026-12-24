package normalize

import (
	"encoding/json"
	"sort"
	"strings"
)

// Span is a half-open byte range [Start, End).
type Span struct {
	Start, End int
}

// MarshalJSON writes a span as [start, end].
func (s Span) MarshalJSON() ([]byte, error) {
	return json.Marshal([2]int{s.Start, s.End})
}

// Text is text derived from an input, with every position traceable to that input.
type Text struct {
	Value string
	runs  []run
	// parent is the text this one was made from, if that is not the input itself.
	parent *Text
}

// NewText is an input before anything was changed in it.
func NewText(input string) Text {
	var whole Builder
	whole.Add(input, Span{0, len(input)}, true)
	return whole.Text(nil)
}

// run covers Value from out up to the next run. In an aligned run each byte
// comes from the matching byte of source; otherwise all of them come from the
// whole source span, as when "ﬁ" becomes "fi".
type run struct {
	out     int
	source  Span
	aligned bool
}

// Source returns the part of the original input that produced Value[start:end].
// Characters removed from inside that range are included.
func (t Text) Source(start, end int) Span {
	span := t.sourceInParent(start, end)
	if t.parent == nil {
		return span
	}
	return t.parent.Source(span.Start, span.End)
}

func (t Text) sourceInParent(start, end int) Span {
	if start < end {
		return Span{t.sourceOf(start).Start, t.sourceOf(end - 1).End}
	}

	position := 0
	if start < len(t.Value) {
		position = t.sourceOf(start).Start
	} else if len(t.runs) > 0 {
		position = t.runs[len(t.runs)-1].source.End
	}
	return Span{position, position}
}

func (t Text) sourceOf(index int) Span {
	next := sort.Search(len(t.runs), func(i int) bool { return t.runs[i].out > index })
	r := t.runs[next-1]
	if !r.aligned {
		return r.source
	}
	start := r.source.Start + index - r.out
	return Span{start, start + 1}
}

// Builder puts a Text together piece by piece.
type Builder struct {
	value strings.Builder
	runs  []run
}

// Add appends value, which comes from source. aligned says that each byte of
// value comes from the matching byte of source.
func (b *Builder) Add(value string, source Span, aligned bool) {
	if value == "" {
		return
	}
	if !b.extendsLastRun(source, aligned) {
		b.runs = append(b.runs, run{out: b.value.Len(), source: source, aligned: aligned})
	} else {
		b.runs[len(b.runs)-1].source.End = source.End
	}
	b.value.WriteString(value)
}

func (b *Builder) extendsLastRun(source Span, aligned bool) bool {
	if !aligned || len(b.runs) == 0 {
		return false
	}
	last := b.runs[len(b.runs)-1]
	return last.aligned && last.source.End == source.Start
}

// Text returns what was built. Sources are positions in parent, or in the input
// when parent is nil.
func (b *Builder) Text(parent *Text) Text {
	return Text{Value: b.value.String(), runs: b.runs, parent: parent}
}
