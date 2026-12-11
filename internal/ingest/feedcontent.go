package ingest

import (
	"errors"
	"regexp"
	"strings"

	"golang.org/x/net/html"
)

// ErrNoFeedContent means the feed entry has too little text to stand in for
// the article.
var ErrNoFeedContent = errors.New("no article text, and too little in the feed entry")

// ExtractFeedContent turns a feed entry's content (content:encoded or the
// description, HTML or plain text) into the item's content, when it has at
// least minWords words.
func ExtractFeedContent(content string, minWords int) (Extraction, error) {
	cleanHTML := strings.TrimSpace(contentPolicy().Sanitize(content))
	doc, err := html.Parse(strings.NewReader("<body>" + cleanHTML + "</body>"))
	if err != nil {
		return Extraction{}, err
	}

	var text strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		switch {
		case n.Type == html.TextNode:
			text.WriteString(n.Data)
		case n.Type == html.ElementNode && blockElements[n.Data]:
			text.WriteString("\n\n")
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
		if n.Type == html.ElementNode && blockElements[n.Data] {
			text.WriteString("\n\n")
		}
	}
	walk(doc)

	cleanText := tidyText(text.String())
	// Link-only entries (hnrss.org: "Article URL: https://… Points: 82")
	// would pass on the words inside their URLs.
	words := len(Words(bareURL.ReplaceAllString(cleanText, " ")))
	if words < max(minWords, 1) {
		return Extraction{}, ErrNoFeedContent
	}

	return Extraction{Text: cleanText, HTML: cleanHTML, Words: words}, nil
}

var bareURL = regexp.MustCompile(`\bhttps?://\S+`)

var blockElements = map[string]bool{
	"p": true, "br": true, "li": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"blockquote": true, "pre": true, "tr": true, "figcaption": true, "hr": true, "ul": true, "ol": true, "table": true,
}

// Excerpt turns text or an HTML snippet into one line of plain text of at
// most limit runes, the "…" included, cut after a word.
func Excerpt(content string, limit int) string {
	extracted, err := ExtractFeedContent(content, 1)
	if err != nil {
		return ""
	}
	text := strings.Join(strings.Fields(extracted.Text), " ")
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}

	cut := string(runes[:limit-1])
	if i := strings.LastIndex(cut, " "); i > limit/2 {
		cut = cut[:i]
	}

	return strings.TrimRight(cut, " ,;:.-–") + "…"
}
