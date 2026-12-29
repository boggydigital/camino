package scrape

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// parseFragment parses s and returns the document root.
func parseFragment(t *testing.T, s string) *html.Node {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(s))
	if err != nil {
		t.Fatalf("Parse(%q): %v", s, err)
	}
	return doc
}

// findElement returns the first element node with the given tag, or
// nil.
func findElement(n *html.Node, tag string) *html.Node {
	if n == nil {
		return nil
	}
	if n.Type == html.ElementNode && n.Data == tag {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := findElement(c, tag); found != nil {
			return found
		}
	}
	return nil
}

// elementNode builds a bare element node with a class attribute —
// HasClass only reads n.Attr, so no parse is needed.
func elementNode(class string) *html.Node {
	return &html.Node{
		Type: html.ElementNode,
		Attr: []html.Attribute{{Key: "class", Val: class}},
	}
}

func TestAttr(t *testing.T) {
	doc := parseFragment(t, "<a href='/x' class='btn'>link</a>")
	a := findElement(doc, "a")
	if a == nil {
		t.Fatal("element <a> not found")
	}
	if got := Attr(a, "href"); got != "/x" {
		t.Errorf("Attr href = %q, want /x", got)
	}
	if got := Attr(a, "class"); got != "btn" {
		t.Errorf("Attr class = %q, want btn", got)
	}
	if got := Attr(a, "missing"); got != "" {
		t.Errorf("Attr missing = %q, want empty", got)
	}
	if got := Attr(nil, "href"); got != "" {
		t.Errorf("Attr(nil) = %q, want empty", got)
	}
	// Text nodes carry no attributes.
	var textNode *html.Node
	for c := a.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.TextNode {
			textNode = c
			break
		}
	}
	if textNode == nil {
		t.Fatal("text node not found")
	}
	if got := Attr(textNode, "href"); got != "" {
		t.Errorf("Attr(textNode) = %q, want empty", got)
	}
}

func TestText(t *testing.T) {
	tests := []struct {
		html string
		want string
	}{
		{"<p>hello</p>", "hello"},
		{"<div>a<p>b</p>c</div>", "abc"},          // document order
		{"<p>a&amp;b</p>", "a&b"},                 // entities decoded
		{"<script>var x=1;</script>", "var x=1;"}, // script text included
		{"<style>p{color:red}</style>", "p{color:red}"},
		{"<ul><li>one</li><li>two</li></ul>", "onetwo"},
		{"<p>  spaced  </p>", "  spaced  "},
		{"", ""},
		{"<div><span></span></div>", ""},
	}
	for _, tt := range tests {
		doc := parseFragment(t, tt.html)
		if got := Text(doc); got != tt.want {
			t.Errorf("Text(%q) = %q, want %q", tt.html, got, tt.want)
		}
	}
	// Text of a text node is "" (strict-descendant semantics).
	doc := parseFragment(t, "<p>x</p>")
	p := findElement(doc, "p")
	var textNode *html.Node
	for c := p.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.TextNode {
			textNode = c
			break
		}
	}
	if got := Text(textNode); got != "" {
		t.Errorf("Text(textNode) = %q, want empty", got)
	}
	if got := Text(nil); got != "" {
		t.Errorf("Text(nil) = %q, want empty", got)
	}
}

func TestHasClass(t *testing.T) {
	tests := []struct {
		attr  string
		class string
		want  bool
	}{
		{"btn", "btn", true},                         // exact match
		{"btn primary", "btn", true},                 // first of several
		{"btn primary", "primary", true},             // last of several
		{"btn primary", "prima", false},              // prefix is not a word
		{"btn primary", "mary", false},               // suffix is not a word
		{"btn\tprimary\nsecondary", "primary", true}, // tabs/newlines split
		{"btn\rprimary\fform", "form", true},         // CR/FF split
		{"btn primary", "btnprimary", false},         // concatenation is not a word
		{"a\u00a0b", "a", false},                     // NBSP stays inside token
		{"a\u00a0b", "\u00a0b", false},
		{"a\u00a0b", "a\u00a0b", true},         // whole token matches
		{"btn\u2028primary", "primary", false}, // Unicode whitespace stays inside token
		{"btn\u2028primary", "btn\u2028primary", true},
		{"", "btn", false},       // empty attr
		{"   ", "btn", false},    // whitespace only
		{"  btn  ", "btn", true}, // leading/trailing whitespace
		{"btn btn", "btn", true}, // duplicate
		{"btn", "", false},       // empty class argument
		{"", "", false},
		{"x\ty\nz", "y", true},
	}
	for _, tt := range tests {
		n := elementNode(tt.attr)
		if got := HasClass(n, tt.class); got != tt.want {
			t.Errorf("HasClass(%q, %q) = %v, want %v", tt.attr, tt.class, got, tt.want)
		}
		// Differential: production splitter vs independent reference.
		if got, want := HasClass(n, tt.class), referenceHasClass(tt.attr, tt.class); got != want {
			t.Errorf("HasClass(%q, %q) = %v, reference %v", tt.attr, tt.class, got, want)
		}
	}
	// Nil node and missing attribute.
	if HasClass(nil, "btn") {
		t.Error("HasClass(nil, btn) = true")
	}
	bare := &html.Node{Type: html.ElementNode}
	if HasClass(bare, "btn") {
		t.Error("HasClass(node without class attr) = true")
	}
	// End-to-end through a parsed fragment.
	doc := parseFragment(t, "<div class='btn primary'>x</div>")
	div := findElement(doc, "div")
	if !HasClass(div, "primary") {
		t.Error("HasClass(parsed div, primary) = false")
	}
}
