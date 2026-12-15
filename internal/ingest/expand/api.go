package expand

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/andybalholm/cascadia"
	"go.starlark.net/starlark"
	"go.starlark.net/starlarkstruct"
)

// The script's API: page and its nodes (read-only views of the parsed
// page), keep and drop, and re. Every value handed to the script is a copy
// or a read-only view; nothing it does changes the page or reaches beyond
// it.

func predeclared() starlark.StringDict {
	return starlark.StringDict{
		"keep": starlark.NewBuiltin("keep", keep),
		"drop": starlark.NewBuiltin("drop", drop),
		"re": &starlarkstruct.Module{Name: "re", Members: starlark.StringDict{
			"search": starlark.NewBuiltin("re.search", reSearch),
			"find":   starlark.NewBuiltin("re.find", reFind),
			"sub":    starlark.NewBuiltin("re.sub", reSub),
		}},
	}
}

// keep(url, title="", teaser="", section="") is a link to keep.
func keep(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var link Link
	if err := starlark.UnpackArgs(b.Name(), args, kwargs,
		"url", &link.URL, "title?", &link.Title, "teaser?", &link.Teaser, "section?", &link.Section); err != nil {
		return nil, err
	}
	link.Keep = true

	return &linkValue{link}, nil
}

// drop(url, reason, title="") is a link the script leaves out, and why.
func drop(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var link Link
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "url", &link.URL, "reason", &link.Reason, "title?", &link.Title); err != nil {
		return nil, err
	}
	if strings.TrimSpace(link.Reason) == "" {
		return nil, fmt.Errorf("%s: give a reason", b.Name())
	}

	return &linkValue{link}, nil
}

type linkValue struct{ Link }

var _ starlark.HasAttrs = (*linkValue)(nil)

func (l *linkValue) String() string {
	if l.Keep {
		return fmt.Sprintf("keep(%q)", l.URL)
	}
	return fmt.Sprintf("drop(%q, %q)", l.URL, l.Reason)
}
func (l *linkValue) Type() string          { return "link" }
func (l *linkValue) Freeze()               {}
func (l *linkValue) Truth() starlark.Bool  { return true }
func (l *linkValue) Hash() (uint32, error) { return starlark.String(l.URL).Hash() }
func (l *linkValue) AttrNames() []string {
	return []string{"keep", "reason", "section", "teaser", "title", "url"}
}
func (l *linkValue) Attr(name string) (starlark.Value, error) {
	switch name {
	case "url":
		return starlark.String(l.URL), nil
	case "title":
		return starlark.String(l.Title), nil
	case "teaser":
		return starlark.String(l.Teaser), nil
	case "section":
		return starlark.String(l.Section), nil
	case "keep":
		return starlark.Bool(l.Keep), nil
	case "reason":
		return starlark.String(l.Reason), nil
	}
	return nil, nil
}

// page is the whole document: url, title, text, select and select_one.
type page struct {
	doc  *goquery.Document
	base *url.URL
	root *node
}

func newPage(doc *goquery.Document, base *url.URL) *page {
	return &page{doc: doc, base: base, root: &node{sel: doc.Selection, base: base}}
}

func (p *page) String() string        { return fmt.Sprintf("<page %s>", p.base) }
func (p *page) Type() string          { return "page" }
func (p *page) Freeze()               {}
func (p *page) Truth() starlark.Bool  { return true }
func (p *page) Hash() (uint32, error) { return 0, fmt.Errorf("unhashable: page") }
func (p *page) AttrNames() []string   { return []string{"select", "select_one", "text", "title", "url"} }
func (p *page) Attr(name string) (starlark.Value, error) {
	switch name {
	case "url":
		if p.base == nil {
			return starlark.String(""), nil
		}
		return starlark.String(p.base.String()), nil
	case "title":
		return starlark.String(clean(p.doc.Find("title").First().Text())), nil
	}
	return p.root.Attr(name)
}

// node is one element of the page.
type node struct {
	sel  *goquery.Selection
	base *url.URL
}

func (n *node) String() string {
	return fmt.Sprintf("<node %s>", goquery.NodeName(n.sel))
}
func (n *node) Type() string          { return "node" }
func (n *node) Freeze()               {}
func (n *node) Truth() starlark.Bool  { return true }
func (n *node) Hash() (uint32, error) { return 0, fmt.Errorf("unhashable: node") }
func (n *node) AttrNames() []string {
	return []string{"attr", "html", "parent", "select", "select_one", "tag", "text"}
}

func (n *node) Attr(name string) (starlark.Value, error) {
	switch name {
	case "text":
		return starlark.String(clean(n.sel.Text())), nil
	case "html":
		html, err := n.sel.Html()
		if err != nil {
			return nil, err
		}
		return starlark.String(html), nil
	case "tag":
		return starlark.String(goquery.NodeName(n.sel)), nil
	case "parent":
		parent := n.sel.Parent()
		if parent.Length() == 0 {
			return starlark.None, nil
		}
		return &node{sel: parent, base: n.base}, nil
	case "attr":
		return starlark.NewBuiltin("attr", n.attr), nil
	case "select":
		return starlark.NewBuiltin("select", n.selectAll), nil
	case "select_one":
		return starlark.NewBuiltin("select_one", n.selectOne), nil
	}
	return nil, nil
}

// attr(name) is the attribute's value, or None. href and src come back
// resolved against the page's address.
func (n *node) attr(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var name string
	if err := starlark.UnpackPositionalArgs(b.Name(), args, kwargs, 1, &name); err != nil {
		return nil, err
	}
	value, ok := n.sel.Attr(name)
	if !ok {
		return starlark.None, nil
	}
	if (name == "href" || name == "src") && n.base != nil {
		if ref, err := url.Parse(strings.TrimSpace(value)); err == nil {
			value = n.base.ResolveReference(ref).String()
		}
	}

	return starlark.String(value), nil
}

func (n *node) selectAll(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	matcher, err := selector(b.Name(), args, kwargs)
	if err != nil {
		return nil, err
	}
	var nodes []starlark.Value
	n.sel.FindMatcher(matcher).Each(func(_ int, s *goquery.Selection) {
		nodes = append(nodes, &node{sel: s, base: n.base})
	})

	return starlark.NewList(nodes), nil
}

func (n *node) selectOne(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	matcher, err := selector(b.Name(), args, kwargs)
	if err != nil {
		return nil, err
	}
	found := n.sel.FindMatcher(matcher).First()
	if found.Length() == 0 {
		return starlark.None, nil
	}

	return &node{sel: found, base: n.base}, nil
}

func selector(fn string, args starlark.Tuple, kwargs []starlark.Tuple) (goquery.Matcher, error) {
	var css string
	if err := starlark.UnpackPositionalArgs(fn, args, kwargs, 1, &css); err != nil {
		return nil, err
	}
	matcher, err := cascadia.Compile(css)
	if err != nil {
		return nil, fmt.Errorf("%s: %q is not a CSS selector: %w", fn, css, err)
	}

	return matcher, nil
}

// clean collapses runs of whitespace, as a reader sees the text.
func clean(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// re uses Go's RE2 syntax, which runs in time linear in the input, so a
// pattern can't hang a run. Compiled patterns are kept for one run only,
// and only so many, so a script can't fill the worker's memory with them.
const (
	maxPattern       = 1000
	maxCachedPattern = 100
)

func compiled(thread *starlark.Thread, fn, pattern string) (*regexp.Regexp, error) {
	if len(pattern) > maxPattern {
		return nil, fmt.Errorf("%s: a pattern may have at most %d characters", fn, maxPattern)
	}
	cache, _ := thread.Local("patterns").(map[string]*regexp.Regexp)
	if re, ok := cache[pattern]; ok {
		return re, nil
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", fn, err)
	}
	if cache == nil {
		cache = map[string]*regexp.Regexp{}
		thread.SetLocal("patterns", cache)
	}
	if len(cache) < maxCachedPattern {
		cache[pattern] = re
	}

	return re, nil
}

// re.search(pattern, s) reports whether pattern matches anywhere in s.
func reSearch(thread *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var pattern, s string
	if err := starlark.UnpackPositionalArgs(b.Name(), args, kwargs, 2, &pattern, &s); err != nil {
		return nil, err
	}
	re, err := compiled(thread, b.Name(), pattern)
	if err != nil {
		return nil, err
	}

	return starlark.Bool(re.MatchString(s)), nil
}

// re.find(pattern, s) is the first match (its first group, if it has one),
// or None.
func reFind(thread *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var pattern, s string
	if err := starlark.UnpackPositionalArgs(b.Name(), args, kwargs, 2, &pattern, &s); err != nil {
		return nil, err
	}
	re, err := compiled(thread, b.Name(), pattern)
	if err != nil {
		return nil, err
	}
	match := re.FindStringSubmatch(s)
	switch {
	case match == nil:
		return starlark.None, nil
	case len(match) > 1:
		return starlark.String(match[1]), nil
	default:
		return starlark.String(match[0]), nil
	}
}

// re.sub(pattern, replacement, s) replaces every match; $1 names a group.
func reSub(thread *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var pattern, replacement, s string
	if err := starlark.UnpackPositionalArgs(b.Name(), args, kwargs, 3, &pattern, &replacement, &s); err != nil {
		return nil, err
	}
	re, err := compiled(thread, b.Name(), pattern)
	if err != nil {
		return nil, err
	}

	return starlark.String(re.ReplaceAllString(s, replacement)), nil
}
