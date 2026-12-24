package unwrap

import (
	"regexp"
	"strings"

	"github.com/spasovskibojan/fend/internal/normalize"
)

var (
	tagName = regexp.MustCompile(`^</?([A-Za-z][A-Za-z0-9:-]*)`)
	// attribute values can hold text that is not on the page, such as alt="...".
	attribute = regexp.MustCompile(`([A-Za-z][\w:-]*)\s*=\s*("[^"]*"|'[^']*')`)

	hidingStyle = regexp.MustCompile(`(?i)display\s*:\s*none|visibility\s*:\s*(hidden|collapse)|mso-hide\s*:\s*all` +
		`|opacity\s*:\s*0?(\.0\d*)?\s*(;|"|'|!|$)|font-size\s*:\s*(0|0?\.[0-2]\d*|1px)\s*(px|pt|em|rem|%)?\s*(;|"|'|!|$)` +
		`|(^|[;"'\s])color\s*:\s*(white|transparent|#fff(fff)?|rgba?\(\s*255\s*,\s*255\s*,\s*255[^)]*\)|rgba\([^)]*,\s*0?(\.0\d*)?\s*\))` +
		`|(^|[;"'\s])(max-)?(height|width)\s*:\s*0(px)?\s*(;|"|'|!|$)|(text-indent|left|top)\s*:\s*-\d{3,}|clip-path\s*:\s*inset\(\s*(50|100)%`)
	hidingAttribute = regexp.MustCompile(`(?i)\shidden(\s|=|/|>)|\scolor\s*=\s*["']?(white|#fff(fff)?)\b`)
)

// inlineTags don't separate the text around them: ig<b>n</b>ore reads as one word.
var inlineTags = setOf("a abbr b bdi bdo big code del em font i img ins kbd label mark q s samp small span strike strong sub sup tt u var wbr o:p")

// voidTags have no closing tag and so no text inside.
var voidTags = setOf("area base br col embed hr img input link meta param source track wbr")

// silentTags hold text that a browser never shows.
var silentTags = setOf("script style template noscript title textarea")

// structuralAttributes are for the browser and hold no text.
var structuralAttributes = setOf("style class id href src width height xmlns")

// maxQuotedTag bounds the search for the end of a tag past a ">" in quotes.
const maxQuotedTag = 4096

func setOf(names string) map[string]bool {
	set := map[string]bool{}
	for _, name := range strings.Fields(names) {
		set[name] = true
	}
	return set
}

// page is the text of an HTML document.
type page struct {
	// shown is what a reader sees, concealed what they don't, and all is both in
	// the order of the document, without comments and attributes.
	shown, concealed, all normalize.Text
	isMarkup              bool
}

type pageReader struct {
	value                 string
	shown, concealed, all normalize.Builder
	hasTags, hasConcealed bool
	// hiddenBy is the tag that hides the current text, and nested counts how many
	// of the same name are open inside it.
	hiddenBy string
	nested   int
	// lastTagEnd is where the last ">" is. Looking for one after it would read the
	// rest of the text again for every "<".
	lastTagEnd int
}

// readHTML returns empty texts when text has no tags. It is no full parser: a
// missing closing tag makes it take too much for concealed, never too little.
func readHTML(text *normalize.Text) page {
	reader := pageReader{value: text.Value, lastTagEnd: strings.LastIndexByte(text.Value, '>')}
	reader.run()
	if !reader.hasTags {
		return page{}
	}

	read := page{isMarkup: true, concealed: reader.concealed.Text(text), all: reader.all.Text(text)}
	if reader.hasConcealed {
		read.shown = reader.shown.Text(text)
	}
	return read
}

func (p *pageReader) run() {
	position := 0
	for {
		offset := strings.IndexByte(p.value[position:], '<')
		if offset < 0 {
			break
		}
		start := position + offset
		p.text(position, start)

		switch end := p.tagEnd(start); {
		case strings.HasPrefix(p.value[start:], "<!--"):
			position = p.comment(start)
		case end < 0:
			p.text(start, start+1)
			position = start + 1
		default:
			p.tag(start, end)
			position = end
		}
	}
	p.text(position, len(p.value))
}

func (p *pageReader) text(start, end int) {
	if start == end {
		return
	}
	part := normalize.Span{Start: start, End: end}
	appendDecoded(&p.all, p.value, part, entities)
	if p.hiddenBy == "" {
		appendDecoded(&p.shown, p.value, part, entities)
		return
	}
	p.hasConcealed = true
	appendDecoded(&p.concealed, p.value, part, entities)
}

func (p *pageReader) comment(start int) int {
	p.hasTags = true
	inside := start + len("<!--")
	length := strings.Index(p.value[inside:], "-->")
	if length < 0 {
		p.conceal(inside, len(p.value))
		return len(p.value)
	}
	p.conceal(inside, inside+length)
	return inside + length + len("-->")
}

// conceal adds text that stands outside the flow of the page.
func (p *pageReader) conceal(start, end int) {
	appendDecoded(&p.concealed, p.value, normalize.Span{Start: start, End: end}, entities)
	p.concealed.Add("\n", normalize.Span{Start: end, End: end}, false)
}

// tagEnd returns the position after the tag at start, or -1 if "<" starts none.
func (p *pageReader) tagEnd(start int) int {
	if start > p.lastTagEnd {
		return -1
	}
	rest := p.value[start:]
	if tagName.FindString(rest) == "" && !strings.HasPrefix(rest, "<!") && !strings.HasPrefix(rest, "<?") {
		return -1
	}
	first := strings.IndexByte(rest, '>')
	// A ">" inside quotes doesn't end the tag, unless the quote is never closed.
	quote := byte(0)
	for i := 0; i < min(len(rest), max(first+1, maxQuotedTag)); i++ {
		switch c := rest[i]; {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '>':
			return start + i + 1
		}
	}
	return start + first + 1
}

func (p *pageReader) tag(start, end int) {
	p.hasTags = true
	tag := p.value[start:end]
	matched := tagName.FindStringSubmatch(tag)
	if matched == nil {
		return
	}
	name := strings.ToLower(matched[1])

	if !inlineTags[name] {
		p.breakLine(start, end)
	}
	if strings.HasPrefix(tag, "</") {
		p.close(name)
		return
	}
	for _, found := range attribute.FindAllStringSubmatchIndex(tag, -1) {
		if !structuralAttributes[strings.ToLower(tag[found[2]:found[3]])] {
			p.conceal(start+found[4]+1, start+found[5]-1)
		}
	}
	if voidTags[name] || strings.HasSuffix(tag, "/>") {
		return
	}
	p.open(name, tag)
}

func (p *pageReader) breakLine(start, end int) {
	source := normalize.Span{Start: start, End: end}
	p.all.Add("\n", source, false)
	if p.hiddenBy == "" {
		p.shown.Add("\n", source, false)
	} else {
		p.concealed.Add("\n", source, false)
	}
}

func (p *pageReader) open(name, tag string) {
	switch {
	case p.hiddenBy == name:
		p.nested++
	case p.hiddenBy == "" && (silentTags[name] || hidingStyle.MatchString(tag) || hidingAttribute.MatchString(tag)):
		p.hiddenBy, p.nested = name, 0
	}
}

func (p *pageReader) close(name string) {
	switch {
	case p.hiddenBy != name:
	case p.nested > 0:
		p.nested--
	default:
		p.hiddenBy = ""
		p.concealed.Add("\n", normalize.Span{Start: len(p.value), End: len(p.value)}, false)
	}
}
