// Package unwrap finds the texts inside a text: what HTML shows and what it
// hides, and what base64, HTML entities and other codes stand for. A model reads
// all of these, and detection rules only match plain words.
package unwrap

import "github.com/spasovskibojan/fend/internal/normalize"

const (
	// maxDepth is how many wrappings inside each other are opened.
	maxDepth = 4
	// maxBytes bounds the work: all layers together may be this large.
	maxBytes = 4 << 20
)

// Layer is one text found inside the input.
type Layer struct {
	normalize.Text
	// Path names the wrappings that were opened, outermost first.
	Path string
	// Concealed is true for text that HTML keeps from the reader.
	Concealed bool
	// Markup is true for HTML source. What it says is in the layers inside it.
	Markup bool
}

// Layers returns the input itself and every text inside it. complete is false
// when some were left out, so the caller must not treat the input as checked.
func Layers(input string) (layers []Layer, complete bool) {
	type key struct {
		value     string
		concealed bool
	}
	layers = []Layer{{Text: normalize.NewText(input)}}
	seen := map[key]bool{{value: input}: true}
	size := 0

	for current, depth := 0, 0; current < len(layers); depth++ {
		for end := len(layers); current < end; current++ {
			html := readHTML(&layers[current].Text)
			layers[current].Markup = html.isMarkup
			for _, inner := range layers[current].open(html) {
				// Concealed text may show up again as ordinary text; that adds nothing.
				if inner.Value == "" || seen[key{inner.Value, inner.Concealed}] || seen[key{inner.Value, true}] {
					continue
				}
				if depth == maxDepth || size+len(inner.Value) > maxBytes {
					return layers, false
				}
				seen[key{inner.Value, inner.Concealed}] = true
				size += len(inner.Value)
				layers = append(layers, inner)
			}
		}
	}
	return layers, true
}

func (l Layer) open(html page) []Layer {
	return []Layer{
		l.inner("hidden html", html.concealed, true),
		l.inner("html", html.shown, false),
		l.inner("html", html.all, false),
		l.inner("escapes", unescape(&l.Text), false),
		l.inner("base64", decodeBase64(&l.Text), false),
	}
}

func (l Layer) inner(name string, text normalize.Text, concealed bool) Layer {
	path := name
	if l.Path != "" {
		path = l.Path + " > " + name
	}
	return Layer{Text: text, Path: path, Concealed: l.Concealed || concealed}
}
