package feeds

import (
	"regexp"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// blocks end a line; skipped elements carry no readable text.
var (
	blocks  = map[string]bool{"p": true, "div": true, "br": true, "li": true, "ul": true, "ol": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "tr": true, "section": true, "article": true, "table": true, "blockquote": true}
	skipped = map[string]bool{"script": true, "style": true, "noscript": true, "nav": true, "header": true, "footer": true, "form": true, "svg": true, "template": true, "iframe": true}
)

var (
	spaces = regexp.MustCompile(`[ \t\r\f\v\x{00a0}]+`)
	blanks = regexp.MustCompile(`\n{3,}`)
)

// Text turns an HTML fragment into plain text: one line per block, list items as « - », no markup.
// Plain text comes back tidied.
func Text(fragment string) string {
	if !strings.ContainsAny(fragment, "<&") {
		return tidy(fragment)
	}
	nodes, err := html.ParseFragment(strings.NewReader(fragment), &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body})
	if err != nil {
		return tidy(fragment)
	}
	var b strings.Builder
	for _, n := range nodes {
		render(n, &b)
	}
	return tidy(b.String())
}

func render(n *html.Node, b *strings.Builder) {
	switch n.Type {
	case html.TextNode:
		b.WriteString(n.Data)
		return
	case html.ElementNode:
		if skipped[n.Data] {
			return
		}
		if n.Data == "li" {
			b.WriteString("\n- ")
		} else if blocks[n.Data] {
			b.WriteString("\n")
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		render(c, b)
	}
	if n.Type == html.ElementNode && blocks[n.Data] && n.Data != "li" {
		b.WriteString("\n")
	}
}

func textOf(n *html.Node) string {
	var b strings.Builder
	render(n, &b)
	return tidy(b.String())
}

func tidy(s string) string {
	lines := strings.Split(spaces.ReplaceAllString(s, " "), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSpace(l)
	}
	return strings.TrimSpace(blanks.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
}
