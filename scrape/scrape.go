package scrape

import (
	"strings"

	"golang.org/x/net/html"
)

// asciiSpace lists the characters HasClass splits class attributes on:
// ASCII whitespace only. strings.Fields is deliberately not used — it
// also splits on Unicode whitespace (e.g., NBSP, LINE SEPARATOR),
// which must stay inside a class token.
const asciiSpace = " \t\n\r\f"

// Attr returns the value of n's attribute key, or "" if n is nil or
// has no such attribute.
func Attr(n *html.Node, key string) string {

	if n == nil {
		return ""
	}

	for _, attr := range n.Attr {
		if attr.Key == key {
			return attr.Val
		}
	}

	return ""
}

// Text returns the concatenation of the text content of n's strict
// descendants in document order. n itself is excluded: Text of a text
// node is "" (a text node has no descendants) — use n.Data directly
// for that. Text of script and style elements is included.
func Text(n *html.Node) string {

	if n == nil {
		return ""
	}

	var sb strings.Builder
	var walk func(node *html.Node)
	walk = func(node *html.Node) {
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.TextNode {
				sb.WriteString(c.Data)
			}
			walk(c)
		}
	}

	walk(n)

	return sb.String()
}

// HasClass reports whether n's class attribute contains class as a
// whole word. The attribute is split on ASCII whitespace only
// (" \t\n\r\f"), so Unicode whitespace (e.g., NBSP) stays inside a
// token. An empty class argument is always false; a nil node is
// false.
func HasClass(n *html.Node, class string) bool {

	if n == nil || class == "" {
		return false
	}

	attr := Attr(n, "class")

	for attr != "" {
		trimmed := strings.TrimLeftFunc(attr, isASCIISpace)
		if trimmed == "" {
			return false
		}
		var token string
		if idx := strings.IndexFunc(trimmed, isASCIISpace); idx >= 0 {
			token, attr = trimmed[:idx], trimmed[idx:]
		} else {
			token, attr = trimmed, ""
		}
		if token == class {
			return true
		}
	}

	return false
}

func isASCIISpace(r rune) bool {
	return strings.ContainsRune(asciiSpace, r)
}
