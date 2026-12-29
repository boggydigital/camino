package scrape

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// referenceHasClass mirrors pyproto/scrape.py's has_class: split the
// class attribute on the explicit ASCII whitespace set with a byte
// scan, whole-word compare. Structurally different from the
// production TrimLeftFunc/IndexFunc splitter, for differential value.
func referenceHasClass(attr, class string) bool {
	if class == "" {
		return false
	}
	start := -1
	for i := 0; i <= len(attr); i++ {
		var isSpace bool
		if i < len(attr) {
			isSpace = strings.IndexByte(asciiSpace, attr[i]) >= 0
		}
		if isSpace || i == len(attr) {
			if start >= 0 {
				if attr[start:i] == class {
					return true
				}
				start = -1
			}
		} else if start < 0 {
			start = i
		}
	}
	return false
}

func FuzzHasClass(f *testing.F) {
	f.Add("btn primary", "btn")
	f.Add("a\u00a0b", "a")
	f.Add("btn\u2028primary", "primary")
	f.Add("  btn  ", "btn")
	f.Add("\t\r\n\f", "btn")
	f.Add("", "btn")
	f.Add("btn", "")
	f.Fuzz(func(t *testing.T, attr, class string) {
		n := elementNode(attr)
		if got, want := HasClass(n, class), referenceHasClass(attr, class); got != want {
			t.Fatalf("HasClass(%q, %q) = %v, reference %v", attr, class, got, want)
		}
		if HasClass(nil, class) {
			t.Fatalf("HasClass(nil, %q) = true", class)
		}
		if HasClass(n, "") {
			t.Fatalf("HasClass(n, \"\") = true (attr %q)", attr)
		}
	})
}

// iterativeText is an iterative DFS-preorder reference for Text: it
// collects text-node data from n's strict descendants in document
// order (children pushed in reverse so the leftmost pops first).
func iterativeText(n *html.Node) string {
	if n == nil {
		return ""
	}
	var sb strings.Builder
	var stack []*html.Node
	for c := n.LastChild; c != nil; c = c.PrevSibling {
		stack = append(stack, c)
	}
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if node.Type == html.TextNode {
			sb.WriteString(node.Data)
			continue
		}
		for c := node.LastChild; c != nil; c = c.PrevSibling {
			stack = append(stack, c)
		}
	}
	return sb.String()
}

func FuzzText(f *testing.F) {
	f.Add("<p>hello</p>")
	f.Add("<div>a<p>b</p>c</div>")
	f.Add("<script>var x = 1;</script><style>p{color:red}</style>")
	f.Add("<p>a&amp;b</p>")
	f.Add("<ul><li>one</li><li>two</li></ul>")
	f.Add("")
	f.Add("<div><span><b>deep</b></span></div>")
	f.Fuzz(func(t *testing.T, s string) {
		doc, err := html.Parse(strings.NewReader(s))
		if err != nil {
			t.Fatalf("Parse(%q): %v", s, err) // defensive; Parse is lenient
		}
		got := Text(doc)
		if want := iterativeText(doc); got != want {
			t.Fatalf("Text(%q) = %q, iterative reference %q", s, got, want)
		}
		// Determinism: reparsing yields the same text.
		doc2, err := html.Parse(strings.NewReader(s))
		if err != nil {
			t.Fatalf("Parse second pass (%q): %v", s, err)
		}
		if Text(doc2) != got {
			t.Fatalf("nondeterministic Text(%q)", s)
		}
		// Nil safety.
		if Text(nil) != "" {
			t.Fatal("Text(nil) != empty")
		}
	})
}
