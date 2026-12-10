package ingest

import (
	"bytes"
	"errors"
	"net/url"
	"regexp"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	readability "codeberg.org/readeck/go-readability/v2"
	"github.com/microcosm-cc/bluemonday"
	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

// ErrNoContent means the page had no main content that readability found.
var ErrNoContent = errors.New("no main content found")

// ErrNotArticle means the page has no article text to read, such as a video,
// live stream or section page: readability's "probably readerable" check
// fails. Extracting those yields navigation, which then looks like a
// duplicate of every other such page.
var ErrNotArticle = errors.New("no article text (video, live or index page)")

const readabilityModule = "codeberg.org/readeck/go-readability/v2"

// extractorRevision counts changes to our own processing around readability
// (cleanup, sanitising). Bump it when they change, so items can be
// re-extracted by version.
const extractorRevision = 2

// Extraction is the main content of an article page and what we learned
// about the page on the way.
type Extraction struct {
	Text         string
	HTML         string
	Words        int
	CanonicalURL string
	Title        string
	Byline       string
	ImageURL     string
	Language     string
	PublishedAt  *time.Time
}

// Extract finds the main content of an HTML page: clean text and minimal
// HTML. contentType (the response's Content-Type, may be empty) helps decode
// pages that aren't UTF-8.
func Extract(page []byte, contentType string, pageURL *url.URL) (Extraction, error) {
	reader, err := charset.NewReader(bytes.NewReader(page), contentType)
	if err != nil {
		return Extraction{}, err
	}
	doc, err := html.Parse(reader)
	if err != nil {
		return Extraction{}, err
	}

	canonical := canonicalLink(doc, pageURL)
	language := shortLanguage(htmlLang(doc))

	parser := readability.NewParser()
	if !parser.CheckDocument(doc) {
		return Extraction{}, ErrNotArticle
	}

	article, err := parser.ParseDocument(doc, pageURL)
	if err != nil {
		return Extraction{}, err
	}
	if article.Node == nil {
		return Extraction{}, ErrNoContent
	}

	var text, rendered strings.Builder
	if err := article.RenderText(&text); err != nil {
		return Extraction{}, err
	}
	if err := article.RenderHTML(&rendered); err != nil {
		return Extraction{}, err
	}

	cleanText := tidyText(text.String())
	words := len(Words(cleanText))
	if words == 0 {
		return Extraction{}, ErrNoContent
	}

	extraction := Extraction{
		Text:         cleanText,
		HTML:         strings.TrimSpace(contentPolicy().Sanitize(rendered.String())),
		Words:        words,
		CanonicalURL: canonical,
		Title:        strings.TrimSpace(article.Title()),
		Byline:       strings.TrimSpace(article.Byline()),
		ImageURL:     webURL(pageURL, article.ImageURL()),
		Language:     language,
	}
	if extraction.Language == "" {
		extraction.Language = shortLanguage(article.Language())
	}
	if published, err := article.PublishedTime(); err == nil {
		published = published.UTC()
		extraction.PublishedAt = &published
	}

	return extraction, nil
}

// ExtractorVersion names the readability release and our own revision, e.g.
// "go-readability v2.1.3 / 2".
var ExtractorVersion = sync.OnceValue(func() string {
	version := "unknown"
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, dep := range info.Deps {
			if dep.Path == readabilityModule {
				version = dep.Version
			}
		}
	}

	return "go-readability " + version + " / " + strconv.Itoa(extractorRevision)
})

// contentPolicy keeps structure, links and images, and drops everything
// else (classes, styles, scripts, embeds): the "minimal HTML" of ADR 0005.
var contentPolicy = sync.OnceValue(func() *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	p.AllowElements("p", "br", "h1", "h2", "h3", "h4", "h5", "h6", "ul", "ol", "li",
		"blockquote", "pre", "code", "em", "strong", "b", "i", "sub", "sup",
		"figure", "figcaption", "table", "thead", "tbody", "tr", "th", "td", "hr")
	p.AllowAttrs("href").OnElements("a")
	p.AllowAttrs("src", "alt").OnElements("img")
	p.AllowStandardURLs()
	p.RequireNoFollowOnLinks(true)

	return p
})

var blankLines = regexp.MustCompile(`\n[ \t]*(\n[ \t]*)+`)

// tidyText trims lines and collapses runs of blank lines to one.
func tidyText(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = strings.Join(strings.Fields(line), " ")
	}

	return strings.TrimSpace(blankLines.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
}

// canonicalLink returns the page's <link rel="canonical"> as an absolute URL.
func canonicalLink(doc *html.Node, pageURL *url.URL) string {
	var found string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if found != "" {
			return
		}
		if n.Type == html.ElementNode && n.Data == "link" && hasToken(attr(n, "rel"), "canonical") {
			found = Resolve(pageURL, attr(n, "href"))
			return
		}
		if n.Type == html.ElementNode && n.Data == "body" {
			return
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(doc)

	return found
}

func htmlLang(doc *html.Node) string {
	for n := doc.FirstChild; n != nil; n = n.NextSibling {
		if n.Type == html.ElementNode && n.Data == "html" {
			return attr(n, "lang")
		}
	}

	return ""
}

func attr(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, name) {
			return strings.TrimSpace(a.Val)
		}
	}

	return ""
}

func hasToken(list, token string) bool {
	for field := range strings.FieldsSeq(strings.ToLower(list)) {
		if field == token {
			return true
		}
	}

	return false
}
