package expand

import (
	"bytes"
	"context"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

// The assistant: a model writes or adapts a script from sample pages. It
// only ever proposes text; the script runs in the sandbox like any other,
// and a person switches it on.

// Writer is a model that writes expander scripts (internal/ai).
type Writer interface {
	Write(ctx context.Context, req DraftRequest) (Draft, error)
}

// DraftRequest is what the model gets.
type DraftRequest struct {
	// Instruction is what the admin asked for, in their words.
	Instruction string
	// Pages are sample digest pages, trimmed with TrimHTML.
	Pages []SamplePage
	// Current is the script to adapt; empty for a first draft.
	Current string
	// Feedback says what went wrong with the model's previous answer in
	// this request: an error, or links it lost.
	Feedback string
}

// SamplePage is a digest page as the model sees it.
type SamplePage struct {
	URL  string
	HTML string
}

// Draft is the model's answer.
type Draft struct {
	Script string `json:"script"`
	Note   string `json:"note"`
}

// APIReference is the page API, for the model and the admin's screen.
const APIReference = `The script defines expand(page) and returns a list of keep(...) and drop(...) results, in page order.

page.url, page.title        the page's address and <title>
page.text                   the page's text, whitespace collapsed
page.select(css)            the elements matching a CSS selector, in page order
page.select_one(css)        the first one, or None
node.text                   an element's text, whitespace collapsed
node.html                   its inner HTML
node.tag                    its tag name ("a", "h3")
node.parent                 its parent element, or None
node.attr(name)             an attribute's value or None; href and src come back as absolute URLs
node.select(css), node.select_one(css)   as on page, within the element
keep(url, title="", teaser="", section="")   a link to keep: the article's address, its title, the digest's teaser of it, the digest's section
drop(url, reason, title="")  a link to leave out, and why ("sponsor", "job ad", "navigation")
re.search(pattern, s)       whether a regular expression (Go RE2 syntax) matches anywhere in s
re.find(pattern, s)         the first match (its first group, if any), or None
re.sub(pattern, repl, s)    s with every match replaced; $1 names a group
print(...)                  shown to the admin in a dry run

Starlark is a small dialect of Python: no imports, no classes, no exceptions, no f-strings (use "%s" % x or +).
The pipeline itself drops links that aren't http(s), repeat an earlier link, point at the page itself, or (unless the expander allows it) lead to the digest's own site.`

// TrimHTML shortens a page for a model: scripts, styles, pictures, forms
// and comments go, as do attributes other than href, class and id; each
// text is cut to textLimit characters, and the whole to limit bytes. The
// tag structure stays, since the script's selectors depend on it.
func TrimHTML(page []byte, contentType string, textLimit, limit int) string {
	reader, err := charset.NewReader(bytes.NewReader(page), contentType)
	if err != nil {
		reader = bytes.NewReader(page)
	}
	doc, err := goquery.NewDocumentFromReader(reader)
	if err != nil {
		return ""
	}
	doc.Find("script, style, noscript, svg, img, picture, video, audio, iframe, form, input, button, link, meta, head").Remove()

	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; {
			next := c.NextSibling
			switch c.Type {
			case html.CommentNode:
				n.RemoveChild(c)
			case html.TextNode:
				text := strings.Join(strings.Fields(c.Data), " ")
				if len([]rune(text)) > textLimit {
					text = string([]rune(text)[:textLimit]) + "…"
				}
				if text == "" && strings.TrimSpace(c.Data) == "" {
					text = " "
				}
				c.Data = text
			case html.ElementNode:
				var attrs []html.Attribute
				for _, a := range c.Attr {
					if a.Key == "href" || a.Key == "class" || a.Key == "id" {
						attrs = append(attrs, a)
					}
				}
				c.Attr = attrs
				walk(c)
			}
			c = next
		}
	}
	for _, n := range doc.Nodes {
		walk(n)
	}

	out, err := doc.Find("body").Html()
	if err != nil || out == "" {
		out, _ = doc.Html()
	}
	out = strings.TrimSpace(out)
	if len(out) > limit {
		out = strings.ToValidUTF8(out[:limit], "") + "\n<!-- cut here: the page goes on -->"
	}

	return out
}
