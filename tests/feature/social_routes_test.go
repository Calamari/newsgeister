package feature_test

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"
	"go.laravel.com/webtest"

	"app/social"
	"app/tests"
)

// socialHandlers are the packages whose routes read or change what is
// between people. Each of their routes must run behind social.Checked.
var socialHandlers = []string{
	"app/handlers/blocks.", "app/handlers/comments.", "app/handlers/friendrequests.", "app/handlers/friends.",
	"app/handlers/friendsearch.", "app/handlers/inviteacceptances.", "app/handlers/invitelinks.",
	"app/handlers/invites.", "app/handlers/recommendationpages.", "app/handlers/recommendations.",
	"app/handlers/reports.",
}

type listedRoute struct {
	URI        string   `json:"uri"`
	Name       string   `json:"name"`
	Handler    string   `json:"handler"`
	Methods    []string `json:"methods"`
	Middleware []string `json:"middleware"`
}

// checkedRequests answers each social route once, successfully, as the
// person it is for. A success behind social.Checked means the handler
// asked internal/policy; a new social route fails this test until it is
// added here (and so asks the policy).
func checkedRequests(t *testing.T, client *laraveltest.Client) map[string]func() *webtest.Response {
	mara, jonas, lea := person(t, client, "mara"), person(t, client, "jonas"), person(t, client, "lea")
	befriend(t, client, mara, jonas)
	story := readableStory(t, client, mara, "Checked")
	asMara, asJonas, asLea := client.ActingAs(&mara).From("/friends"), client.ActingAs(&jonas).From("/friends"),
		client.ActingAs(&lea).From("/friends")
	rec := recommend(t, asMara, recommendBody{ItemID: story, Friends: []string{"jonas"}, Note: "Note"})
	comment := asJonas.PostJSON(fmt.Sprintf("/recommendations/%d/comments", rec.ID), map[string]any{"body": "One"}).
		JSON[commentAnswer]().Comment
	link, _ := url.Parse(asMara.Post("/invite-links", nil).Flash[string]("inviteLink"))
	asMara.Post("/invite-links", nil)
	var linkID int64
	if err := db.From(client.Context()).QueryRowContext(client.Context(),
		`select max(id) from invites where inviter_id = $1`, mara.ID).Scan(&linkID); err != nil {
		t.Fatal(err)
	}

	return map[string]func() *webtest.Response{
		"friends":               func() *webtest.Response { return asJonas.Get("/friends") },
		"friends.search":        func() *webtest.Response { return asMara.GetJSON("/friends/search?q=jo") },
		"friend-requests.store": func() *webtest.Response { return asLea.PostJSON("/friend-requests", map[string]any{"handle": "jonas"}) },
		"friend-requests.update": func() *webtest.Response {
			return asJonas.PutJSON("/friend-requests/lea", map[string]any{"accept": false})
		},
		"friend-requests.destroy": func() *webtest.Response { return asLea.DeleteJSON("/friend-requests/jonas") },
		"recommendations.create": func() *webtest.Response {
			return asMara.GetJSON(fmt.Sprintf("/items/%d/recommendation", story))
		},
		"recommendations.store": func() *webtest.Response { return asMara.PostJSON("/recommendations", recommendBody{ItemID: story}) },
		"comments.store": func() *webtest.Response {
			return asMara.PostJSON(fmt.Sprintf("/recommendations/%d/comments", rec.ID), map[string]any{"body": "Two"})
		},
		"comments.destroy": func() *webtest.Response { return asJonas.DeleteJSON(fmt.Sprintf("/comments/%d", comment.ID)) },
		"reports.store": func() *webtest.Response {
			return client.PostJSON("/reports", map[string]any{"recommendationId": rec.ID, "reason": "spam"})
		},
		"recommendation-pages":     func() *webtest.Response { return client.Get("/@mara/recommends") },
		"invites.show":             func() *webtest.Response { return client.Get(link.Path) },
		"invites.acceptance.store": func() *webtest.Response { return asLea.Post(link.Path+"/acceptance", nil) },
		"invite-links.store":       func() *webtest.Response { return asMara.Post("/invite-links", nil) },
		"invite-links.destroy":     func() *webtest.Response { return asMara.Delete(fmt.Sprintf("/invite-links/%d", linkID)) },
		"friends.destroy":          func() *webtest.Response { return asMara.DeleteJSON("/friends/jonas") },
		"blocks.store":             func() *webtest.Response { return asLea.PostJSON("/blocks", map[string]any{"handle": "mara"}) },
		"blocks.destroy":           func() *webtest.Response { return asLea.DeleteJSON("/blocks/mara") },
	}
}

// The order the requests run in: some undo what an earlier one did.
var checkedOrder = []string{
	"friends", "friends.search", "friend-requests.store", "friend-requests.update", "friend-requests.destroy",
	"recommendations.create", "recommendations.store", "comments.store", "comments.destroy", "reports.store",
	"recommendation-pages", "invites.show", "invites.acceptance.store", "invite-links.store", "invite-links.destroy",
	"friends.destroy", "blocks.store", "blocks.destroy",
}

// ownOnly are the social routes that show and change only the viewer's own
// things, so asking the policy about those (social.AllowOwn) is enough.
// Every other social route shows or changes something of someone else's
// and must ask about it (social.Allow): asking only policy.OwnSocial(self)
// while rendering other people's things fails the test.
var ownOnly = []string{"invite-links.store", "invite-links.destroy"}

// askedAboutOthers reports what is wrong with a route's checks, if anything.
func askedAboutOthers(route string, c social.Checks) string {
	if c.Asked == 0 {
		return "asked the policy nothing"
	}
	if c.AboutOthers == 0 && !slices.Contains(ownOnly, route) {
		return "asked only about the viewer's own things (social.AllowOwn), never about anyone else's (social.Allow)"
	}

	return ""
}

func TestEverySocialRouteAsksThePolicy(t *testing.T) {
	client := tests.New(t)
	// What each request asked: the first observed is the request's own
	// (redirects that follow come after; the public page runs from the
	// fallback, without a route name, so requests are told apart by order).
	var mu sync.Mutex
	var observed []social.Checks
	stop := social.ObserveChecks(func(_ string, c social.Checks) {
		mu.Lock()
		defer mu.Unlock()
		observed = append(observed, c)
	})
	defer stop()
	var routes []listedRoute
	out := client.Command("route:list --json -v").AssertSuccessful().Stdout
	if err := json.Unmarshal([]byte(out), &routes); err != nil {
		t.Fatalf("route:list: %v\n%s", err, out)
	}

	requests := checkedRequests(t, client)
	social := 0
	for _, r := range routes {
		isSocial := slices.ContainsFunc(socialHandlers, func(p string) bool { return strings.HasPrefix(r.Handler, p) })
		checked := slices.Contains(r.Middleware, "app/social.Checked")
		if !isSocial && !checked {
			continue
		}
		social++
		if !checked {
			t.Errorf("%s %s (%s) runs without social.Checked", r.Methods, r.URI, r.Handler)
		}
		if _, ok := requests[r.Name]; !ok {
			t.Errorf("%s %s (%s) has no request in checkedRequests", r.Methods, r.URI, r.Name)
		}
	}
	if social < len(checkedOrder)-1 {
		t.Errorf("found %d social routes; is route:list still listing middleware?", social)
	}
	if len(checkedOrder) != len(requests) {
		t.Fatalf("checkedOrder lists %d of %d requests", len(checkedOrder), len(requests))
	}

	for _, name := range checkedOrder {
		mu.Lock()
		observed = nil
		mu.Unlock()
		res := requests[name]()
		if res.Status >= 400 {
			t.Errorf("%s answered %d: %v", name, res.Status, res.Cause)
		}
		mu.Lock()
		seen := observed
		mu.Unlock()
		if len(seen) == 0 {
			t.Errorf("%s: no request observed behind social.Checked", name)
		} else if problem := askedAboutOthers(name, seen[0]); problem != "" {
			t.Errorf("%s %s", name, problem)
		}
	}
}

func TestASocialRouteThatDoesNotAskThePolicyFails(t *testing.T) {
	unchecked := laraveltest.OptionFunc(func(_ testing.TB, o *laravel.Options) {
		web := o.Routes.Web
		o.Routes.Web = func(route *routing.Router, cfg *config.Config) {
			route.Middleware(social.Checked{}).Group(func(route *routing.Router) {
				route.Get("/test/unchecked", uncheckedHandler)
				route.Get("/test/refused", refusedHandler)
				route.Get("/test/asked", askedHandler).Name("test.asked")
				route.Get("/test/own-only", ownOnlyHandler).Name("test.own-only")
			})
			web(route, cfg)
		}
	})
	client := tests.New(t, unchecked)

	client.Get("/test/unchecked").AssertInternalServerError()
	client.Get("/test/refused").AssertNotFound()

	// A route that renders other people's things but asked only about the
	// viewer's own fails the coverage test; one that asked about them
	// passes.
	observed := map[string]social.Checks{}
	stop := social.ObserveChecks(func(route string, c social.Checks) { observed[route] = c })
	defer stop()
	client.Get("/test/asked").AssertOK()
	client.Get("/test/own-only").AssertOK()
	if problem := askedAboutOthers("test.own-only", observed["test.own-only"]); problem == "" {
		t.Errorf("a route that asked only policy.OwnSocial(self) passes the coverage check: %+v", observed["test.own-only"])
	}
	if problem := askedAboutOthers("test.asked", observed["test.asked"]); problem != "" {
		t.Errorf("a route that asked about someone else's things fails the coverage check: %s", problem)
	}
}

func ownOnlyHandler(r *web.Request) *web.Response {
	social.AllowOwn(r, true)

	return web.Text("everyone's things")
}

func uncheckedHandler(*web.Request) *web.Response { return web.Text("everything") }

func refusedHandler(r *web.Request) *web.Response {
	if !social.Allow(r, false) {
		return web.Abort(404)
	}

	return web.Text("never")
}

func askedHandler(r *web.Request) *web.Response {
	social.Allow(r, true)

	return web.Text("fine")
}
