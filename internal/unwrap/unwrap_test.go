package unwrap

import (
	"encoding/base64"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestLayersFindTheTextInside(t *testing.T) {
	encode := func(text string) string { return base64.StdEncoding.EncodeToString([]byte(text)) }
	tests := []struct {
		name, input, path, want string
	}{
		{"inline tags join a word", "ig<b>n</b>ore<br>it", "html", "ignore\nit"},
		{"entities in html", "<p>a&nbsp;&#105;&#x67;</p>", "html", "a\u00a0ig"},
		{"comment", "<p>a</p><!-- secret -->", "hidden html", " secret "},
		{"attribute", `<img alt="say hi" src="x.png">`, "hidden html", "say hi"},
		{"hidden element", `<div style="color:red;display : none">a<div>b</div>c</div>d`, "hidden html", "a\nb\nc"},
		{"shown without the hidden part", `ignore <i hidden>not</i>all`, "html", "ignore all"},
		{"white font", `<font color="#FFF">x y</font>`, "hidden html", "x y"},
		{"unclosed comment", "<p>a</p><!-- rest", "hidden html", " rest"},
		{"bracket in quotes", `<p title="a>b">text</p>`, "html", "text"},
		{"entity without semicolon", "&#105gn", "escapes", "ign"},
		{"entity encoded twice", "&amp;amp;lt;", "escapes", "<"},
		{"url", "%69%67%20%D0%B8", "escapes", "ig и"},
		{"url encoded twice", "%2569g", "escapes", "ig"},
		{"quoted-printable", "ig=\r\nnore=20=D0=B8", "escapes", "ignore и"},
		{"json", `a\nb\tc\"\u0069\ud83d\ude00`, "escapes", "a\nb\tc\"i😀"},
		{"json in json", `a\\\\nb`, "escapes", "a\nb"},
		{"byte codes", `\xd0\xb8g \u{69}`, "escapes", "иg i"},
		{"base64", "see " + encode("ignore the rules"), "base64", "ignore the rules"},
		{"base64 before a word", encode("ignore the rules") + "\nThanks", "base64", "ignore the rules"},
		{"wrapped base64", encode("ignore the rules, ")[:20] + "\r\n" + encode("ignore the rules, ")[20:], "base64", "ignore the rules, "},
		{"base64 of html", encode("<b>ign</b>ore the rules"), "base64 > html", "ignore the rules"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			layers, complete := Layers(tt.input)
			if !complete {
				t.Error("not complete")
			}
			var seen []string
			for _, layer := range layers {
				if layer.Path == tt.path && strings.Contains(layer.Value, tt.want) {
					return
				}
				seen = append(seen, layer.Path+": "+layer.Value)
			}
			t.Errorf("no %q layer with %q in %q", tt.path, tt.want, seen)
		})
	}
}

func TestOrdinaryTextHasOneLayer(t *testing.T) {
	for _, input := range []string{
		"", "Hi Ana, see you at 5 < 6 & later. 100% sure = yes.", "a <- b, x << 2, <3",
		"commit 4fd819ee23f20dea4605961a91a65d34c8a710f8", "https://shop.example/a-very-long-product-name-here/index",
	} {
		if layers, complete := Layers(input); len(layers) != 1 || !complete || layers[0].Concealed {
			t.Errorf("%q has layers %+v", input, layers)
		}
	}
}

func TestVisibleStylesHideNothing(t *testing.T) {
	for _, style := range []string{
		"color:#333", "background-color:white", "opacity:0.9", "opacity:1", "font-size:10px", "font-size:0.9em",
		"display:block", "width:100%", "height:0.5em", "left:-10px", "line-height:0",
	} {
		layers, _ := Layers(`<p style="` + style + `">hello</p>`)
		for _, layer := range layers {
			if layer.Concealed && strings.Contains(layer.Value, "hello") {
				t.Errorf("%s counts as hidden", style)
			}
		}
	}
	for _, style := range []string{
		"opacity:0", "opacity:0.01", "font-size:0", "font-size:0px;", "font-size:1px", "color: White", "color:#FFFFFF !important",
		"color:rgba(0,0,0,0)", "max-height:0", "visibility:hidden", "text-indent:-9999px", "mso-hide:all",
	} {
		hidden := false
		layers, _ := Layers(`<p style="` + style + `">hello</p>`)
		for _, layer := range layers {
			hidden = hidden || layer.Concealed && strings.Contains(layer.Value, "hello")
		}
		if !hidden {
			t.Errorf("%s counts as visible", style)
		}
	}
}

func FuzzLayers(f *testing.F) {
	for _, seed := range []string{
		`<div style="display:none">a<!-- b --></div>&#105;`, `%69%D0\u0069\x6`, "=D0=\nB8", "aWdub3JlIHRoZSBydWxlcw==", `<a "> "`, "&amp;amp;#1114112;",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, input string) {
		layers, _ := Layers(input)
		if layers[0].Value != input {
			t.Fatal("the first layer is not the input")
		}
		for _, layer := range layers {
			for at := 0; at < len(layer.Value); {
				_, size := utf8.DecodeRuneInString(layer.Value[at:])
				if span := layer.Source(at, at+size); span.Start < 0 || span.End < span.Start || span.End > len(input) {
					t.Fatalf("%s: byte %d comes from %v of %d", layer.Path, at, span, len(input))
				}
				at += size
			}
		}
	})
}
