package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"text/tabwriter"
	"time"
)

// run plays people using the site: signed-in readers who move between
// the stream, stories, votes, friends, search, Settings and the agent, and
// visitors who read the public pages. Each person waits a moment between
// two clicks. A reader's visit lasts VisitMin to VisitMax clicks; then
// someone else arrives, so first visits (whose stream is ranked afresh)
// keep coming as they do on a busy morning.
type run struct {
	Base     string
	Users    int
	People   int
	Offset   int
	Duration time.Duration
	Ramp     time.Duration
	ThinkMin time.Duration
	ThinkMax time.Duration
	VisitMin int
	VisitMax int
	// Sessions is how many readers sign in before the measurement, one
	// for each visit.
	Sessions int
	// GuestShare is the share of the people who aren't signed in.
	GuestShare float64

	transport *http.Transport
	measureAt time.Time

	mu      sync.Mutex
	samples map[string][]time.Duration
	errors  map[string]map[string]int
}

type person struct {
	run     *run
	client  *http.Client
	ip      string
	version string
	stories []int64
	r       *rand.Rand
}

func (rn *run) person(k int) *person {
	jar, _ := cookiejar.New(nil)

	return &person{
		run: rn,
		client: &http.Client{Transport: rn.transport, Jar: jar, Timeout: 30 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		// RFC 2544's benchmarking range: each person comes from an address
		// of their own, as real visitors do.
		ip: fmt.Sprintf("198.18.%d.%d", k/250, 1+k%250),
		r:  rand.New(rand.NewPCG(uint64(k), uint64(time.Now().UnixNano()))),
	}
}

func (rn *run) start(ctx context.Context) error {
	rn.transport = &http.Transport{MaxIdleConns: rn.Users * 2, MaxIdleConnsPerHost: rn.Users * 2, IdleConnTimeout: time.Minute}
	rn.samples = map[string][]time.Duration{}
	rn.errors = map[string]map[string]int{}

	// Sign the readers in first: a bcrypt check per sign-in is the
	// slowest request there is, and most visits come with a session.
	start := time.Now()
	rn.measureAt = start
	sessions := make(chan *person, rn.Sessions)
	var wg sync.WaitGroup
	next := make(chan int)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for k := range next {
				p := rn.person(1000 + k)
				if p.signIn(ctx, (rn.Offset+k*7)%rn.People) {
					sessions <- p
				}
			}
		}()
	}
	for k := range rn.Sessions {
		next <- k
	}
	close(next)
	wg.Wait()
	close(sessions)
	log.Printf("%d readers signed in in %s.", len(sessions), time.Since(start).Round(time.Second))
	rn.report(os.Stdout, "Signing in")
	rn.samples = map[string][]time.Duration{}
	rn.errors = map[string]map[string]int{}

	rn.measureAt = time.Now().Add(rn.Ramp)
	ctx, cancel := context.WithTimeout(ctx, rn.Ramp+rn.Duration)
	defer cancel()
	for k := range rn.Users {
		// Visitors are spread evenly among the people.
		guest := int(float64(k+1)*rn.GuestShare) > int(float64(k)*rn.GuestShare)
		wg.Add(1)
		go func() {
			defer wg.Done()
			// People arrive over the ramp.
			select {
			case <-time.After(time.Duration(int64(rn.Ramp) * int64(k) / int64(rn.Users))):
			case <-ctx.Done():
				return
			}
			if guest {
				rn.person(k).visit(ctx)
				return
			}
			for p := range sessions {
				if !p.read(ctx) {
					return
				}
			}
			log.Print("Out of signed-in readers: give -sessions more.")
		}()
	}
	wg.Wait()
	rn.report(os.Stdout, fmt.Sprintf("%d people (%.0f %% visitors) for %s after a %s ramp, %.1f requests a second",
		rn.Users, rn.GuestShare*100, rn.Duration, rn.Ramp, float64(rn.count())/rn.Duration.Seconds()))

	return nil
}

func (rn *run) record(group string, start time.Time, took time.Duration, status int, err error) {
	if start.Before(rn.measureAt) {
		return
	}
	rn.mu.Lock()
	defer rn.mu.Unlock()
	rn.samples[group] = append(rn.samples[group], took)
	if err != nil || status >= 400 {
		reason := fmt.Sprint(status)
		if err != nil {
			reason = shortError(err)
		}
		if rn.errors[group] == nil {
			rn.errors[group] = map[string]int{}
		}
		rn.errors[group][reason]++
	}
}

func shortError(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	s := err.Error()
	if i := strings.LastIndex(s, ": "); i >= 0 {
		s = s[i+2:]
	}

	return s
}

func (p *person) think(ctx context.Context) bool {
	wait := p.run.ThinkMin + time.Duration(p.r.Int64N(int64(p.run.ThinkMax-p.run.ThinkMin)+1))
	select {
	case <-time.After(wait):
		return true
	case <-ctx.Done():
		return false
	}
}

type response struct {
	status int
	header http.Header
	body   []byte
}

// do sends one request and records it under group. Inertia visits after
// the first page ask for JSON, as the browser's router does.
func (p *person) do(ctx context.Context, group, method, path string, body any, inertia bool) (response, error) {
	var reader io.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, p.run.Base+path, reader)
	if err != nil {
		return response{}, err
	}
	req.Header.Set("X-Forwarded-For", p.ip)
	req.Header.Set("User-Agent", "newsgeister-loadcheck")
	req.Header.Set("Accept-Language", "en")
	if inertia {
		req.Header.Set("X-Inertia", "true")
		req.Header.Set("X-Inertia-Version", p.version)
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
		req.Header.Set("Accept", "text/html, application/xhtml+xml")
	} else {
		req.Header.Set("Accept", "text/html,application/xhtml+xml")
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet {
		if token := p.cookie("XSRF-TOKEN"); token != "" {
			req.Header.Set("X-XSRF-TOKEN", token)
		}
	}
	start := time.Now()
	res, err := p.client.Do(req)
	var out response
	if err == nil {
		out.status, out.header = res.StatusCode, res.Header
		out.body, err = io.ReadAll(res.Body)
		res.Body.Close()
	}
	if ctx.Err() != nil {
		// The run ended while the request was out: not the site's fault.
		return out, ctx.Err()
	}
	p.run.record(group, start, time.Since(start), out.status, err)
	if err == nil && out.status == http.StatusConflict && out.header.Get("X-Inertia-Location") != "" {
		// A new release: the browser loads the page in full once.
		_, err = p.page(ctx, group, path)
	}

	return out, err
}

func (p *person) cookie(name string) string {
	u, _ := url.Parse(p.run.Base)
	for _, c := range p.client.Jar.Cookies(u) {
		if c.Name == name {
			value, _ := url.QueryUnescape(c.Value)
			return value
		}
	}

	return ""
}

// The page Inertia puts into the HTML for the first render.
var dataPage = regexp.MustCompile(`(?s)<script data-page="app" type="application/json">(.*?)</script>`)

// page loads a page in full (the first visit, a reload) and remembers
// the asset version Inertia sends with later visits. It returns the page
// object Inertia renders from.
func (p *person) page(ctx context.Context, group, path string) ([]byte, error) {
	res, err := p.do(ctx, group, http.MethodGet, path, nil, false)
	if err != nil || res.status != http.StatusOK {
		return nil, err
	}
	m := dataPage.FindSubmatch(res.body)
	if m == nil {
		return nil, nil
	}
	var pg struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(m[1], &pg) == nil {
		p.version = pg.Version
	}

	return m[1], nil
}

func (p *person) visit(ctx context.Context) {
	if _, err := p.page(ctx, "guest", "/"); err != nil && ctx.Err() != nil {
		return
	}
	pages := []string{"/", "/", "/login", "/register", "/privacy", "/terms", "/impressum", "/contact"}
	for p.think(ctx) {
		path := pages[p.r.IntN(len(pages))]
		group := "guest"
		if p.r.IntN(5) == 0 {
			path, group = fmt.Sprintf("/@reader%d/recommends", p.r.IntN(p.run.People)), "public"
		}
		if _, err := p.page(ctx, group, path); err != nil && ctx.Err() != nil {
			return
		}
	}
}

type action struct {
	weight int
	fn     func(ctx context.Context, p *person) error
}

func inertiaGet(group, path string) func(context.Context, *person) error {
	return func(ctx context.Context, p *person) error {
		_, err := p.do(ctx, group, http.MethodGet, path, nil, true)
		return err
	}
}

var actions = []action{
	{24, func(ctx context.Context, p *person) error { return p.stream(ctx, "/stream") }},
	{6, func(ctx context.Context, p *person) error { return p.stream(ctx, "/stream?page=2") }},
	{14, func(ctx context.Context, p *person) error {
		_, err := p.do(ctx, "item", http.MethodGet, fmt.Sprintf("/items/%d/open", p.story()), nil, false)
		return err
	}},
	{3, func(ctx context.Context, p *person) error {
		return inertiaGet("item", fmt.Sprintf("/items/%d/recommendation", p.story()))(ctx, p)
	}},
	{10, func(ctx context.Context, p *person) error {
		value := 1
		if p.r.IntN(3) == 0 {
			value = -1
		}
		_, err := p.do(ctx, "vote", http.MethodPut, fmt.Sprintf("/items/%d/vote", p.story()), map[string]int{"value": value}, true)
		return err
	}},
	{3, func(ctx context.Context, p *person) error {
		_, err := p.do(ctx, "item", http.MethodPut, fmt.Sprintf("/items/%d/save", p.story()), nil, true)
		return err
	}},
	{8, inertiaGet("friends", "/friends")},
	{4, func(ctx context.Context, p *person) error {
		return inertiaGet("search", fmt.Sprintf("/friends/search?q=reader%d", p.r.IntN(50)))(ctx, p)
	}},
	{5, inertiaGet("settings", "/settings")},
	{4, inertiaGet("agent", "/agent")},
	{4, inertiaGet("sources", "/sources")},
	{2, inertiaGet("stream", "/saved")},
	{2, inertiaGet("rules", "/rules")},
	{1, inertiaGet("stats", "/stats")},
}

// story is one of the stories the stream showed last.
func (p *person) story() int64 {
	if len(p.stories) == 0 {
		return 1
	}

	return p.stories[p.r.IntN(len(p.stories))]
}

func (p *person) stream(ctx context.Context, path string) error {
	res, err := p.do(ctx, "stream", http.MethodGet, path, nil, true)
	if err != nil || res.status != http.StatusOK {
		return err
	}

	return p.shown(ctx, res.body)
}

// shown keeps the stories of a stream page and reports the tiles that
// came into view, as the browser does.
func (p *person) shown(ctx context.Context, page []byte) error {
	var pg struct {
		Props struct {
			Blocks []struct {
				Stories []struct {
					ID int64 `json:"id"`
				} `json:"stories"`
			} `json:"blocks"`
		} `json:"props"`
	}
	if json.Unmarshal(page, &pg) != nil {
		return nil
	}
	ids := []int64{}
	for _, b := range pg.Props.Blocks {
		for _, s := range b.Stories {
			ids = append(ids, s.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	p.stories = ids
	_, err := p.do(ctx, "events", http.MethodPost, "/events", map[string]any{"impressions": ids}, true)

	return err
}

func (p *person) signIn(ctx context.Context, reader int) bool {
	if _, err := p.page(ctx, "login", "/login"); err != nil {
		return false
	}
	form := map[string]any{"email": fmt.Sprintf("reader%d@%s", reader, peopleDomain), "password": Password, "remember": false}
	res, err := p.do(ctx, "login", http.MethodPost, "/login", form, true)

	return err == nil && res.status < 400
}

// read is one visit: the stream in full, as the first page of a visit
// loads, then clicks. It reports false when the run is over.
func (p *person) read(ctx context.Context) bool {
	page, err := p.page(ctx, "stream-first", "/stream")
	if err == nil {
		err = p.shown(ctx, page)
	}
	if err != nil && ctx.Err() != nil {
		return false
	}
	total := 0
	for _, a := range actions {
		total += a.weight
	}
	clicks := p.run.VisitMin + p.r.IntN(p.run.VisitMax-p.run.VisitMin+1)
	for range clicks {
		if !p.think(ctx) {
			return false
		}
		n := p.r.IntN(total)
		for _, a := range actions {
			if n < a.weight {
				if err := a.fn(ctx, p); err != nil && ctx.Err() != nil {
					return false
				}
				break
			}
			n -= a.weight
		}
	}

	return true
}

func (rn *run) count() int {
	rn.mu.Lock()
	defer rn.mu.Unlock()
	n := 0
	for _, s := range rn.samples {
		n += len(s)
	}

	return n
}

func percentile(sorted []time.Duration, p float64) time.Duration {
	if len(sorted) == 0 {
		return 0
	}

	return sorted[min(len(sorted)-1, int(float64(len(sorted))*p))]
}

func (rn *run) report(out io.Writer, title string) {
	rn.mu.Lock()
	defer rn.mu.Unlock()
	groups := make([]string, 0, len(rn.samples))
	total, failed := 0, 0
	for g, s := range rn.samples {
		groups = append(groups, g)
		total += len(s)
	}
	sort.Strings(groups)
	fmt.Fprintf(out, "\n%s: %d requests\n\n", title, total)
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintln(w, "group\trequests\tp50 ms\tp95 ms\tp99 ms\tmax ms\terrors\t")
	ms := func(d time.Duration) string { return fmt.Sprintf("%.1f", float64(d.Microseconds())/1000) }
	for _, g := range groups {
		s := rn.samples[g]
		slices.Sort(s)
		errs := 0
		for _, n := range rn.errors[g] {
			errs += n
		}
		failed += errs
		fmt.Fprintf(w, "%s\t%d\t%s\t%s\t%s\t%s\t%d\t\n", g, len(s), ms(percentile(s, .5)), ms(percentile(s, .95)), ms(percentile(s, .99)), ms(s[len(s)-1]), errs)
	}
	_ = w.Flush()
	fmt.Fprintf(out, "\nerrors: %d of %d (%.3f %%)\n", failed, total, 100*float64(failed)/float64(max(total, 1)))
	for _, g := range groups {
		for reason, n := range rn.errors[g] {
			fmt.Fprintf(out, "  %s: %s × %d\n", g, reason, n)
		}
	}
}
