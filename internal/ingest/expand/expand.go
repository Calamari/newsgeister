// Package expand runs expander scripts: small Starlark programs that read a
// digest page (a newsletter issue such as TLDR) and return the article links
// it holds, each kept or dropped with a reason (ADR 0012).
//
// A script sees only the page it is given, through a read-only API, and
// returns links. It has no file, network, clock or module access, a step
// limit and a timeout, so a wrong script can at worst fail. Checking what it
// returns (canonical URLs, same-site links, limits) is the caller's job:
// internal/ingest does it before any link becomes an item.
//
// Like everything under internal/, it must not import Laravel Go (ADR 0001).
package expand

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"go.starlark.net/starlark"
	"go.starlark.net/syntax"
	"golang.org/x/net/html/charset"
)

// Limits bound one run of a script.
type Limits struct {
	// MaxSteps is the most Starlark computation steps a run may take. It
	// doesn't bound memory: one step can build a huge string or list
	// (ADR 0012, "Consequences").
	MaxSteps uint64
	Timeout  time.Duration
	// MaxLinks is the most links a script may return.
	MaxLinks int
	// MaxOutput is the most lines of print() output kept for the admin.
	MaxOutput int
}

func DefaultLimits() Limits {
	return Limits{MaxSteps: 10_000_000, Timeout: 2 * time.Second, MaxLinks: 500, MaxOutput: 50}
}

// Page is what a script reads: a fetched digest page, or a feed entry's
// own HTML content for an expander whose input is the entry.
type Page struct {
	URL         *url.URL
	HTML        []byte
	ContentType string
}

// Link is one link a script returned.
type Link struct {
	URL     string `json:"url"`
	Title   string `json:"title"`
	Teaser  string `json:"teaser,omitempty"`
	Section string `json:"section,omitempty"`
	Keep    bool   `json:"keep"`
	// Reason is why a dropped link was dropped.
	Reason string `json:"reason,omitempty"`
}

// Result is what a run returned, in the script's order.
type Result struct {
	Links    []Link
	Steps    uint64
	Duration time.Duration
	// Output is what the script printed, for the admin's dry run.
	Output []string
}

// Error is a script that doesn't compile, fails while running, runs out of
// steps or time, or returns something other than a list of links. A retry
// won't change it.
type Error struct{ Msg string }

func (e *Error) Error() string { return "expander script: " + e.Msg }

func scriptError(format string, args ...any) error {
	return &Error{Msg: fmt.Sprintf(format, args...)}
}

// fileOptions allow the usual Python statements (while, set, top-level if
// and for, recursion stays off); nothing here reaches outside the run.
var fileOptions = &syntax.FileOptions{Set: true, While: true, TopLevelControl: true, GlobalReassign: true}

// Check compiles script and runs its top level, and reports whether it
// defines expand(page). Mistakes that depend on a page show in a dry run.
func Check(script string) error {
	limits := DefaultLimits()
	thread := newThread(limits, nil)
	stop := time.AfterFunc(limits.Timeout, func() { thread.Cancel("took longer than " + limits.Timeout.String()) })
	defer stop.Stop()
	_, err := compile(thread, script)

	return err
}

// Run executes script on page and returns its links.
func Run(ctx context.Context, script string, page Page, limits Limits) (Result, error) {
	doc, err := parse(page)
	if err != nil {
		return Result{}, err
	}

	var output []string
	thread := newThread(limits, func(msg string) {
		if len(output) < limits.MaxOutput {
			output = append(output, truncate(msg, 500))
		}
	})

	ctx, cancel := context.WithTimeout(ctx, limits.Timeout)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { thread.Cancel("took longer than " + limits.Timeout.String()) })
	defer stop()

	started := time.Now()
	result, err := run(thread, script, doc, page.URL, limits.MaxLinks)
	result.Steps = thread.ExecutionSteps()
	result.Duration = time.Since(started)
	result.Output = output

	return result, err
}

func newThread(limits Limits, print func(msg string)) *starlark.Thread {
	thread := &starlark.Thread{
		Name: "expander",
		Print: func(_ *starlark.Thread, msg string) {
			if print != nil {
				print(msg)
			}
		},
		Load: func(*starlark.Thread, string) (starlark.StringDict, error) {
			return nil, errors.New("load is not available in expander scripts")
		},
	}
	thread.SetMaxExecutionSteps(limits.MaxSteps)
	thread.OnMaxSteps = func(t *starlark.Thread) { t.Cancel(fmt.Sprintf("more than %d steps", limits.MaxSteps)) }

	return thread
}

// compile runs the script's top level and returns its expand function.
func compile(thread *starlark.Thread, script string) (starlark.Callable, error) {
	globals, err := starlark.ExecFileOptions(fileOptions, thread, "expander.star", script, predeclared())
	if err != nil {
		return nil, starlarkError(err)
	}
	fn, ok := globals["expand"].(starlark.Callable)
	if !ok {
		return nil, scriptError("the script must define expand(page)")
	}

	return fn, nil
}

func run(thread *starlark.Thread, script string, doc *goquery.Document, base *url.URL, maxLinks int) (Result, error) {
	fn, err := compile(thread, script)
	if err != nil {
		return Result{}, err
	}
	value, err := starlark.Call(thread, fn, starlark.Tuple{newPage(doc, base)}, nil)
	if err != nil {
		return Result{}, starlarkError(err)
	}

	return links(value, maxLinks)
}

func links(value starlark.Value, maxLinks int) (Result, error) {
	iterable, ok := value.(starlark.Iterable)
	if !ok || value == starlark.None {
		return Result{}, scriptError("expand(page) must return a list of keep(...) and drop(...) results, not %s", value.Type())
	}
	var result Result
	iter := iterable.Iterate()
	defer iter.Done()
	var item starlark.Value
	for iter.Next(&item) {
		link, ok := item.(*linkValue)
		if !ok {
			return Result{}, scriptError("expand(page) returned a %s; use keep(...) or drop(...) for each link", item.Type())
		}
		if len(result.Links) == maxLinks {
			return Result{}, scriptError("returned more than the %d links allowed", maxLinks)
		}
		result.Links = append(result.Links, link.Link)
	}

	return result, nil
}

func starlarkError(err error) error {
	var evalErr *starlark.EvalError
	if errors.As(err, &evalErr) {
		return scriptError("%s", truncate(evalErr.Backtrace(), 2000))
	}

	return scriptError("%s", truncate(err.Error(), 2000))
}

func parse(page Page) (*goquery.Document, error) {
	reader, err := charset.NewReader(bytes.NewReader(page.HTML), page.ContentType)
	if err != nil {
		reader = bytes.NewReader(page.HTML)
	}
	doc, err := goquery.NewDocumentFromReader(reader)
	if err != nil {
		return nil, fmt.Errorf("parse page: %w", err)
	}

	return doc, nil
}

func truncate(s string, limit int) string {
	if len(s) <= limit {
		return s
	}

	return strings.ToValidUTF8(s[:limit], "") + "…"
}

// Example is the TLDR expander, shown to admins and to the assistant as a
// worked example.
//
//go:embed example.star
var Example string
