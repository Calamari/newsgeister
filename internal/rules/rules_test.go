package rules_test

import (
	"strings"
	"testing"

	"app/internal/domain"
	"app/internal/rules"
)

func ptr[T any](v T) *T { return &v }

var ctx = rules.Context{
	Sources: map[int64]string{1: "LifeLoop", 2: "Stadtbote"},
	Labels:  map[string]bool{"funding_announcement": true, "crypto": true},
	Types:   map[string]bool{"listicle": true, "press_release": true},
}

func parse(t *testing.T, js string) rules.Rule {
	t.Helper()
	r, err := rules.Parse([]byte(js))
	if err != nil {
		t.Fatalf("parse %s: %v", js, err)
	}

	return r
}

func TestParseReadsTheFormatAndRejectsUnknownFields(t *testing.T) {
	r := parse(t, `{"version":1,"name":"Turn down funding announcements","enabled":true,
		"when":{"all":[{"label":"funding_announcement"}]},"scope":{"sources":"any"},
		"action":{"type":"downrank","factor":0.3}}`)
	if !r.Scope.Any() || r.Action.Factor != 0.3 || r.When.All[0].Label != "funding_announcement" {
		t.Fatalf("parsed %+v", r)
	}
	again := parse(t, string(r.JSON()))
	if string(again.JSON()) != string(r.JSON()) {
		t.Fatalf("round trip changed the rule: %s != %s", again.JSON(), r.JSON())
	}

	scoped := parse(t, `{"version":1,"name":"x","when":{},"scope":{"sources":[2,1]},"action":{"type":"hide"}}`)
	if scoped.Scope.Any() || len(scoped.Scope.Sources) != 2 {
		t.Fatalf("scope %+v", scoped.Scope)
	}

	for _, bad := range []string{
		`{"version":1,"name":"x","when":{"lable":"crypto"},"scope":{"sources":"any"},"action":{"type":"hide"}}`,
		`{"version":1,"name":"x","when":{},"scope":{"sources":"some"},"action":{"type":"hide"}}`,
		`{"version":1,"name":"x","when":{},"scope":{"sources":"any"},"action":{"type":"hide"},"extra":1}`,
		`not json`,
	} {
		if _, err := rules.Parse([]byte(bad)); err == nil {
			t.Errorf("parsed %s", bad)
		}
	}
}

func TestValidationNamesEachProblemInPlainWords(t *testing.T) {
	deep := `{"all":[{"all":[{"all":[{"all":[{"label":"crypto"}]}]}]}]}`
	many := `{"any":[` + strings.Repeat(`{"signal":"hype","gt":50},`, 12) + `{"signal":"hype","gt":50}]}`
	cases := []struct {
		name, when, scope, action, want string
	}{
		{"unknown action", `{}`, `"any"`, `{"type":"mute"}`, `The action "mute" isn't one of`},
		{"downrank too weak", `{}`, `"any"`, `{"type":"downrank","factor":0.99}`, "Turning down needs a factor from 0.05 to 0.95, not 0.99."},
		{"boost too strong", `{}`, `"any"`, `{"type":"boost","factor":5}`, "Turning up needs a factor from 1.05 to 3, not 5."},
		{"factor on hide", `{}`, `"any"`, `{"type":"hide","factor":0.5}`, "Hide takes no factor."},
		{"signal out of range", `{"signal":"ai","gt":150}`, `"any"`, `{"type":"hide"}`, "Signals run from 1 to 100; 150 is outside."},
		{"unknown signal", `{"signal":"tone","gt":50}`, `"any"`, `{"type":"hide"}`, `The signal "tone" isn't facts, hype or ai.`},
		{"no comparison", `{"signal":"hype"}`, `"any"`, `{"type":"hide"}`, "The hype condition needs a comparison"},
		{"empty range", `{"signal":"hype","gt":80,"lt":20}`, `"any"`, `{"type":"hide"}`, "can never match"},
		{"two kinds", `{"label":"crypto","topic":"bitcoin"}`, `"any"`, `{"type":"hide"}`, "Each condition must be exactly one of"},
		{"too deep", deep, `"any"`, `{"type":"hide"}`, "nested more than 4 deep"},
		{"too many", many, `"any"`, `{"type":"hide"}`, "The rule has 13 conditions; at most 12"},
		{"foreign source in scope", `{}`, `[99]`, `{"type":"hide"}`, "source 99, which isn't one of your sources"},
		{"foreign source condition", `{"source":99}`, `"any"`, `{"type":"hide"}`, "source 99, which isn't one of your sources"},
		{"unknown type", `{"type":"essay"}`, `"any"`, `{"type":"hide"}`, `The type "essay" isn't one of the article types.`},
		{"bad label key", `{"label":"Crypto News"}`, `"any"`, `{"type":"hide"}`, "must be lowercase words joined by underscores"},
		{"bad language", `{"language":"german"}`, `"any"`, `{"type":"hide"}`, "isn't a two-letter code"},
		{"empty any", `{"any":[]}`, `"any"`, `{"type":"hide"}`, `An "any" needs at least one condition.`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := parse(t, `{"version":1,"name":"Rule","enabled":true,"when":`+tc.when+`,"scope":{"sources":`+tc.scope+`},"action":`+tc.action+`}`)
			_, err := rules.Validate(r, ctx)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}

	r := parse(t, `{"version":2,"name":" ","when":{},"scope":{"sources":"any"},"action":{"type":"hide"}}`)
	_, err := rules.Validate(r, ctx)
	if err == nil || !strings.Contains(err.Error(), "version 1, not 2") || !strings.Contains(err.Error(), "needs a name") {
		t.Fatalf("got %v", err)
	}
}

func TestValidationReturnsLabelsThatDontExistYet(t *testing.T) {
	r := parse(t, `{"version":1,"name":"Turn down hype tokens","enabled":true,
		"when":{"any":[{"label":"crypto"},{"label":"memecoin"},{"not":{"label":"memecoin"}},{"label":"nft_drop"}]},
		"scope":{"sources":"any"},"action":{"type":"downrank","factor":0.3}}`)
	labels, err := rules.Validate(r, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(labels, ",") != "memecoin,nft_drop" {
		t.Fatalf("new labels %v", labels)
	}
}

func signals(facts, hype, ai *int, aiConfidence float64) domain.Signals {
	return domain.NewSignals(facts, hype, ai, &aiConfidence)
}

func TestEveryConditionMatchesOnlyWhatItSays(t *testing.T) {
	story := rules.Item{
		SourceID: 1,
		Signals:  signals(ptr(30), ptr(85), ptr(90), 0.9),
		Labelled: true,
		Labels:   []string{"crypto"},
		Type:     "listicle",
		Language: "de",
		Words:    domain.Normalize("Ten coins that will change your mornings"),
	}
	cases := []struct {
		when string
		want bool
	}{
		{`{}`, true},
		{`{"all":[]}`, true},
		{`{"signal":"facts","lt":40}`, true},
		{`{"signal":"facts","lt":30}`, false},
		{`{"signal":"facts","lte":30}`, true},
		{`{"signal":"hype","gt":85}`, false},
		{`{"signal":"hype","gte":85}`, true},
		{`{"signal":"hype","gt":40,"lt":90}`, true},
		{`{"signal":"ai","gt":80}`, true},
		{`{"label":"crypto"}`, true},
		{`{"label":"funding_announcement"}`, false},
		{`{"type":"listicle"}`, true},
		{`{"type":"press_release"}`, false},
		{`{"source":1}`, true},
		{`{"source":2}`, false},
		{`{"language":"de"}`, true},
		{`{"language":"en"}`, false},
		{`{"topic":"Coins"}`, true},
		{`{"topic":"coin"}`, false},
		{`{"topic":"crypto"}`, true},
		{`{"all":[{"signal":"ai","gt":80},{"signal":"facts","lt":40}]}`, true},
		{`{"all":[{"signal":"ai","gt":80},{"signal":"facts","gt":40}]}`, false},
		{`{"any":[{"label":"sports"},{"type":"listicle"}]}`, true},
		{`{"any":[{"label":"sports"},{"type":"review"}]}`, false},
		{`{"not":{"label":"sports"}}`, true},
		{`{"not":{"label":"crypto"}}`, false},
	}
	for _, tc := range cases {
		t.Run(tc.when, func(t *testing.T) {
			r := parse(t, `{"version":1,"name":"r","enabled":true,"when":`+tc.when+`,"scope":{"sources":"any"},"action":{"type":"hide"}}`)
			item := story
			if got := rules.Compile([]rules.Rule{r}).Apply(&item).Hide; got != tc.want {
				t.Fatalf("matched %v, want %v", got, tc.want)
			}
		})
	}
}

func TestMissingAndUntrustedValuesNeverMatch(t *testing.T) {
	unknown := rules.Item{
		SourceID: 1,
		// Facts and hype not scored; an AI value given without enough
		// confidence (or by a scorer that isn't a language model).
		Signals: signals(nil, nil, ptr(95), 0.2),
		// Not looked at by the language model labeller; its untrusted labels
		// don't reach the item.
		Labelled: false,
	}
	for _, when := range []string{
		`{"signal":"facts","lt":40}`,
		`{"not":{"signal":"facts","lt":40}}`,
		`{"signal":"ai","gt":80}`,
		`{"not":{"signal":"ai","lt":20}}`,
		`{"label":"crypto"}`,
		`{"not":{"label":"crypto"}}`,
		`{"type":"listicle"}`,
		`{"not":{"type":"listicle"}}`,
		`{"language":"en"}`,
		`{"all":[{"source":1},{"signal":"hype","gt":10}]}`,
		`{"any":[{"source":2},{"signal":"hype","gt":10}]}`,
	} {
		t.Run(when, func(t *testing.T) {
			r := parse(t, `{"version":1,"name":"r","enabled":true,"when":`+when+`,"scope":{"sources":"any"},"action":{"type":"hide"}}`)
			item := unknown
			if rules.Compile([]rules.Rule{r}).Apply(&item).Hide {
				t.Fatal("matched a story on a value it doesn't have")
			}
		})
	}

	// A known false next to an unknown still decides an "any" or "all".
	r := parse(t, `{"version":1,"name":"r","enabled":true,"when":{"any":[{"source":1},{"signal":"hype","gt":10}]},"scope":{"sources":"any"},"action":{"type":"hide"}}`)
	item := unknown
	if !rules.Compile([]rules.Rule{r}).Apply(&item).Hide {
		t.Fatal("a true branch of any didn't match")
	}
}

func TestPrecedenceAndStackedFactors(t *testing.T) {
	rule := func(name, action string, factor float64, scope string) rules.Rule {
		r := parse(t, `{"version":1,"name":"`+name+`","enabled":true,"when":{},"scope":{"sources":`+scope+`},"action":{"type":"`+action+`"}}`)
		r.Action.Factor = factor
		return r
	}
	item := rules.Item{SourceID: 1}

	cases := []struct {
		name   string
		rules  []rules.Rule
		hide   bool
		always bool
		factor float64
	}{
		{"none", nil, false, false, 1},
		{"hide", []rules.Rule{rule("h", "hide", 0, `"any"`)}, true, false, 1},
		{"always show beats hide", []rules.Rule{rule("h", "hide", 0, `"any"`), rule("a", "always_show", 0, `[1]`)}, false, true, 1},
		{"factors multiply", []rules.Rule{rule("d", "downrank", 0.5, `"any"`), rule("b", "boost", 1.5, `"any"`)}, false, false, 0.75},
		{"down is clamped", []rules.Rule{rule("d", "downrank", 0.1, `"any"`), rule("d2", "downrank", 0.1, `"any"`)}, false, false, 0.05},
		{"up is clamped", []rules.Rule{rule("b", "boost", 2, `"any"`), rule("b2", "boost", 2.5, `"any"`)}, false, false, 3},
		{"out of scope", []rules.Rule{rule("h", "hide", 0, `[2]`)}, false, false, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := rules.Compile(tc.rules).Apply(&item)
			if out.Hide != tc.hide || out.AlwaysShow != tc.always || out.Factor != tc.factor {
				t.Fatalf("got %+v", out)
			}
		})
	}

	off := rule("h", "hide", 0, `"any"`)
	off.Enabled = false
	if rules.Compile([]rules.Rule{off}).Apply(&item).Hide {
		t.Fatal("a switched-off rule hid the story")
	}
}

func TestExplanationsAreGeneratedFromTheRule(t *testing.T) {
	sources := map[int64]string{1: "LifeLoop", 2: "Stadtbote"}
	cases := []struct {
		rule, want string
	}{
		{`{"when":{"all":[{"signal":"ai","gt":80},{"signal":"facts","lt":40}]},"scope":{"sources":"any"},"action":{"type":"hide"}}`,
			"Hide stories with AI above 80 and facts below 40, from any source. AI counts only where a language model gave it with enough confidence."},
		{`{"when":{"all":[{"label":"funding_announcement"}]},"scope":{"sources":"any"},"action":{"type":"downrank","factor":0.3}}`,
			"Strongly turn down stories labelled “Funding announcement”, from any source."},
		{`{"when":{"all":[]},"scope":{"sources":[1]},"action":{"type":"downrank","factor":0.5}}`,
			"Turn down every story, from LifeLoop."},
		{`{"when":{"topic":"transit"},"scope":{"sources":[2]},"action":{"type":"always_show"}}`,
			"Always show stories about “transit”, from Stadtbote."},
		{`{"when":{"any":[{"type":"listicle"},{"signal":"hype","gte":70}]},"scope":{"sources":[1,2,9]},"action":{"type":"boost","factor":1.2}}`,
			"Slightly turn up stories either of the type “Listicle” or with hype of 70 or more, from LifeLoop, Stadtbote and a source you no longer follow."},
		{`{"when":{"all":[{"language":"de"},{"not":{"label":"local"}},{"not":{"signal":"facts","lte":30}}]},"scope":{"sources":"any"},"action":{"type":"hide"}}`,
			"Hide stories in German and not labelled “Local” and with facts above 30, from any source. Stories without a facts value don't match."},
		{`{"when":{"signal":"hype","gt":40,"lt":71},"scope":{"sources":"any"},"action":{"type":"boost","factor":2}}`,
			"Strongly turn up stories with hype from 41 to 70, from any source."},
	}
	for _, tc := range cases {
		r := parse(t, `{"version":1,"name":"r","enabled":true,`+tc.rule[1:])
		if got := rules.Explain(r, sources); got != tc.want {
			t.Errorf("got  %q\nwant %q", got, tc.want)
		}
	}
}

func TestLabelsMatchInAnyForm(t *testing.T) {
	existing := map[string]bool{"funding_announcement": true, "local": true, "press_release": true}
	for key, want := range map[string]string{
		"funding_announcement":  "funding_announcement",
		"funding_announcements": "funding_announcement",
		"Funding-Announcement":  "funding_announcement",
		"press_releases":        "press_release",
		"crypto":                "",
	} {
		got, ok := rules.MatchLabel(key, existing)
		if got != want || ok != (want != "") {
			t.Errorf("MatchLabel(%q) = %q, %v; want %q", key, got, ok, want)
		}
	}
}
