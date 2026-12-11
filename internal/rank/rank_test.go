package rank_test

import (
	"math"
	"slices"
	"testing"
	"time"

	"app/internal/domain"
	"app/internal/rank"
	"app/internal/rules"
)

var now = time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

var limits = rank.Limits{FactsMin: 30, HypeMax: 70, AIMax: 85}

func ptr[T any](v T) *T { return &v }

func signals(facts, hype, ai int) domain.Signals {
	return domain.NewSignals(&facts, &hype, &ai, ptr(0.9))
}

func candidate(id int64, opts ...func(*rank.Candidate)) rank.Candidate {
	c := rank.Candidate{
		ItemID: id, SourceID: 1, ClusterID: id, Source: "Stadtbote", Mode: rank.ModeFilter,
		Words: domain.Normalize("Story"), Signals: signals(60, 20, 10), PublishedAt: now.Add(-time.Hour),
	}
	for _, opt := range opts {
		opt(&c)
	}

	return c
}

func ids(stories []rank.Story) []int64 {
	out := make([]int64, len(stories))
	for i, s := range stories {
		out[i] = s.ItemID
	}

	return out
}

func TestHiddenOnlyBySignalsThatExist(t *testing.T) {
	cases := []struct {
		name    string
		signals domain.Signals
		hidden  bool
	}{
		{"passes", signals(60, 20, 10), false},
		{"few facts", signals(10, 20, 10), true},
		{"facts at the limit", signals(30, 20, 10), false},
		{"likely AI", signals(60, 20, 90), true},
		{"high hype is only ranked low", signals(60, 95, 10), false},
		{"not scored", domain.Signals{}, false},
		{"AI given without confidence", domain.NewSignals(ptr(60), ptr(20), ptr(95), ptr(0.2)), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := candidate(1, func(c *rank.Candidate) { c.Signals = tc.signals })
			if got := rank.Hidden(&c, limits); got != tc.hidden {
				t.Errorf("Hidden = %v, want %v", got, tc.hidden)
			}
		})
	}
}

func TestRankOrdersByScoreAndPenalisesHype(t *testing.T) {
	stories := rank.Rank([]rank.Candidate{
		candidate(1, func(c *rank.Candidate) { c.PublishedAt = now.Add(-24 * time.Hour) }),
		candidate(2, func(c *rank.Candidate) { c.Signals = signals(60, 90, 10) }),
		candidate(3),
		candidate(4, func(c *rank.Candidate) { c.Signals = signals(5, 10, 10) }),
	}, limits, rank.DefaultWeights, nil, now)

	if got, want := ids(stories), []int64{3, 1, 2}; !slices.Equal(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
	if why := rank.Why(stories[2], rank.DefaultWeights); why != "New from Stadtbote. High hype, so ranked low." {
		t.Errorf("why = %q", why)
	}
}

func TestRankKeepsTheBestStoryOfEachCluster(t *testing.T) {
	stories := rank.Rank([]rank.Candidate{
		candidate(1, func(c *rank.Candidate) { c.ClusterID = 1; c.PublishedAt = now.Add(-20 * time.Hour) }),
		candidate(2, func(c *rank.Candidate) { c.ClusterID = 1; c.SourceID = 2; c.Source = "Hausblatt" }),
		candidate(3, func(c *rank.Candidate) { c.ClusterID = 3 }),
	}, limits, rank.DefaultWeights, nil, now)

	if got, want := ids(stories), []int64{3, 2}; !slices.Equal(got, want) {
		t.Fatalf("stories = %v, want %v", got, want)
	}
}

func TestStrongOnlyKeepsTopicAndTasteMatches(t *testing.T) {
	strong := func(c *rank.Candidate) { c.Mode = rank.ModeStrongOnly; c.Topics = []string{"night bus"} }
	stories := rank.Rank([]rank.Candidate{
		candidate(1, strong, func(c *rank.Candidate) { c.Words = domain.Normalize("Night-bus pilot approved") }),
		candidate(2, strong),
		candidate(3, strong, func(c *rank.Candidate) { c.Similarity = ptr(0.7) }),
		candidate(4),
	}, limits, rank.DefaultWeights, nil, now)

	if got, want := ids(stories), []int64{3, 1, 4}; !slices.Equal(got, want) {
		t.Fatalf("stories = %v, want %v", got, want)
	}
}

func TestMatchedTopics(t *testing.T) {
	c := candidate(1, func(c *rank.Candidate) {
		c.Topics = []string{"transit", "Open source", "rent", "AI"}
		c.Words = domain.MatchWords("Transit: the new timetable", "Parents rent bikes.")
		c.Labels = []string{"open_source"}
	})

	if got, want := rank.MatchedTopics(&c), []string{"transit", "Open source", "rent"}; !slices.Equal(got, want) {
		t.Errorf("topics = %v, want %v", got, want)
	}
}

func TestFreshnessHalvesEveryHalfLife(t *testing.T) {
	for _, tc := range []struct {
		age  time.Duration
		want float64
	}{{0, 1}, {18 * time.Hour, 0.5}, {36 * time.Hour, 0.25}, {-time.Hour, 1}} {
		if got := rank.Freshness(now.Add(-tc.age), now, 18*time.Hour); math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("freshness at %s = %f, want %f", tc.age, got, tc.want)
		}
	}
}

func TestWhy(t *testing.T) {
	w := rank.DefaultWeights
	cases := []struct {
		name     string
		features rank.Features
		opens    int
		want     string
	}{
		{"topic", rank.Features{Topics: []string{"transit"}, Taste: 0.6, Freshness: 1}, 0, `Your topic "transit".`},
		{"topics", rank.Features{Topics: []string{"transit", "rent", "bikes"}}, 0, `Your topics "transit", "rent" and "bikes".`},
		{"taste", rank.Features{Taste: 0.8, Affinity: 0.4}, 0, "Close to stories you liked."},
		{"affinity", rank.Features{Affinity: 0.9}, 3, "You often read Stadtbote."},
		{"affinity from a like", rank.Features{Affinity: 0.9, Freshness: 0.9}, 1, "New from Stadtbote."},
		{"fresh", rank.Features{Freshness: 0.9}, 0, "New from Stadtbote."},
		{"nothing", rank.Features{Freshness: 0.1}, 0, "From your source Stadtbote."},
		{"hype", rank.Features{Topics: []string{"rent"}, HighHype: true, HypeLowered: true}, 0, `Your topic "rent". High hype, so ranked low.`},
		{"hype that changed nothing", rank.Features{Topics: []string{"rent"}, HighHype: true}, 0, `Your topic "rent".`},
		{"disliked source", rank.Features{Affinity: -0.8}, 0, "From your source Stadtbote. You disliked stories from this source, so ranked low."},
		{"unlike taste", rank.Features{Taste: -0.5, Freshness: 1}, 0, "New from Stadtbote. Unlike stories you liked, so ranked low."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := rank.Story{Candidate: ptr(candidate(1, func(c *rank.Candidate) { c.Opens = tc.opens })), Features: tc.features}
			if got := rank.Why(s, w); got != tc.want {
				t.Errorf("Why = %q, want %q", got, tc.want)
			}
		})
	}
}

// The morning digest speaks the person's summary language; other codes get
// the stream's English.
func TestWhyInGerman(t *testing.T) {
	w := rank.DefaultWeights
	s := rank.Story{Candidate: ptr(candidate(1)), Features: rank.Features{Topics: []string{"rent", "bikes"}, HighHype: true, HypeLowered: true}}
	if got := rank.WhyIn(s, w, "de"); got != `Deine Themen "rent" und "bikes". Viel Hype, daher weiter unten.` {
		t.Errorf("WhyIn de = %q", got)
	}
	if got := rank.WhyIn(s, w, "fr"); got != rank.Why(s, w) {
		t.Errorf("WhyIn fr = %q", got)
	}
	s = rank.Story{Candidate: ptr(candidate(1)), Features: rank.Features{Freshness: 1},
		Rules: []rank.RuleEffect{{Name: "Trams", Action: rules.Downrank}}}
	if got := rank.WhyIn(s, w, "de"); got != "Neu von Stadtbote. Deine Regel „Trams“ hat das niedriger eingestuft." {
		t.Errorf("WhyIn de rule = %q", got)
	}
}

func TestHypeLoweredOnlyWhenItCostAPlace(t *testing.T) {
	hyped := func(c *rank.Candidate) { c.Signals.Hype = ptr(95) }
	stories := rank.Rank([]rank.Candidate{
		candidate(1, func(c *rank.Candidate) { c.PublishedAt = now.Add(-30 * time.Hour) }),
		candidate(2, hyped),
		candidate(3, hyped, func(c *rank.Candidate) { c.PublishedAt = now.Add(-60 * time.Hour) }),
	}, limits, rank.DefaultWeights, nil, now)

	lowered := map[int64]bool{}
	for _, s := range stories {
		if !s.Features.HighHype {
			continue
		}
		lowered[s.ItemID] = s.Features.HypeLowered
	}
	if lowered[2] != true || lowered[3] != false {
		t.Errorf("stories %v, hype lowered %v", ids(stories), lowered)
	}
}

func TestMixKeepsAtMostTwoStoriesOfASourcePerBlock(t *testing.T) {
	story := func(id, source int64) rank.Story {
		return rank.Story{Candidate: &rank.Candidate{ItemID: id, SourceID: source}}
	}
	unread := []rank.Story{story(1, 1), story(2, 1), story(3, 1), story(4, 1), story(5, 2), story(6, 3), story(7, 2), story(8, 2), story(9, 1)}
	read := []rank.Story{story(10, 4)}

	got := ids(rank.Mix([][]rank.Story{unread, read}, 3, 2, 10))
	// Blocks of three: [1 2 5] [3 4 6] [7 8 9]: the rest of source 1 only
	// when nothing else is left of the unread part; [10] after it.
	if want := []int64{1, 2, 5, 3, 4, 6, 7, 8, 9, 10}; !slices.Equal(got, want) {
		t.Errorf("mix = %v, want %v", got, want)
	}
	if got := ids(rank.Mix([][]rank.Story{unread, read}, 3, 2, 4)); len(got) != 4 {
		t.Errorf("mix past its limit: %v", got)
	}
}

func TestAffinity(t *testing.T) {
	if rank.Affinity(0, 0) != 0 || rank.Affinity(3, 0) < 0.8 || rank.Affinity(-3, 0) > -0.8 || rank.Affinity(0, 5) < 0.4 {
		t.Errorf("affinity: %f %f %f", rank.Affinity(3, 0), rank.Affinity(-3, 0), rank.Affinity(0, 5))
	}
}

func TestTasteIsLikesMinusDislikesDecayed(t *testing.T) {
	taste := rank.Taste([]rank.Vote{
		{Value: 1, At: now, Embedding: []float32{1, 0, 0}},
		{Value: -1, At: now.Add(-rank.TasteHalfLife), Embedding: []float32{0, 1, 0}},
	}, now, rank.TasteHalfLife)

	// (1, -0.5, 0) of unit length.
	n := math.Sqrt(1.25)
	want := []float64{1 / n, -0.5 / n, 0}
	for i := range want {
		if math.Abs(float64(taste[i])-want[i]) > 1e-6 {
			t.Fatalf("taste = %v, want %v", taste, want)
		}
	}

	if rank.Taste(nil, now, rank.TasteHalfLife) != nil {
		t.Error("taste without votes should be nil")
	}
	cancel := []rank.Vote{{Value: 1, At: now, Embedding: []float32{1, 0}}, {Value: -1, At: now, Embedding: []float32{1, 0}}}
	if rank.Taste(cancel, now, rank.TasteHalfLife) != nil {
		t.Error("votes that cancel out should give no taste")
	}
}

func rule(t *testing.T, js string) rules.Rule {
	t.Helper()
	r, err := rules.Parse([]byte(js))
	if err != nil {
		t.Fatal(err)
	}
	r.Enabled = true

	return r
}

func TestRulesComeBeforeTheScore(t *testing.T) {
	candidates := []rank.Candidate{
		candidate(1),
		candidate(2, func(c *rank.Candidate) {
			c.Rule = &rank.RuleContent{Labelled: true}
			c.Labels = []string{"funding_announcement"}
		}),
		candidate(3, func(c *rank.Candidate) { c.Signals = signals(10, 20, 10) }), // below the facts limit
		candidate(4, func(c *rank.Candidate) { c.SourceID = 2; c.Source = "LifeLoop" }),
		candidate(5, func(c *rank.Candidate) { c.Mode = rank.ModeStrongOnly; c.Words = domain.Normalize("Tram timetable") }),
	}
	set := rules.Compile([]rules.Rule{
		rule(t, `{"version":1,"name":"Turn down funding announcements","when":{"label":"funding_announcement"},"scope":{"sources":"any"},"action":{"type":"downrank","factor":0.3}}`),
		rule(t, `{"version":1,"name":"No LifeLoop","when":{},"scope":{"sources":[2]},"action":{"type":"hide"}}`),
		rule(t, `{"version":1,"name":"Always show trams","when":{"topic":"tram"},"scope":{"sources":"any"},"action":{"type":"always_show"}}`),
		rule(t, `{"version":1,"name":"Always show thin stories","when":{"signal":"facts","lt":20},"scope":{"sources":"any"},"action":{"type":"always_show"}}`),
	})

	stories := rank.Rank(candidates, limits, rank.DefaultWeights, set, now)
	got := ids(stories)
	// 4 is hidden by its rule; 3 and 5 are always shown despite the facts
	// limit and the "only strong matches" mode; 2 is turned down below all.
	if want := []int64{5, 3, 1, 2}; !slices.Equal(got, want) {
		t.Fatalf("order %v, want %v", got, want)
	}
	if why := rank.Why(stories[3], rank.DefaultWeights); why != "New from Stadtbote. Your rule “Turn down funding announcements” ranked this lower." {
		t.Errorf("why = %q", why)
	}
	if why := rank.Why(stories[0], rank.DefaultWeights); why != "Your rule “Always show trams” always shows these." {
		t.Errorf("why = %q", why)
	}
}

func TestSimulationCountsWhatTheRankingThenDoes(t *testing.T) {
	var candidates []rank.Candidate
	for i := int64(1); i <= 12; i++ {
		candidates = append(candidates, candidate(i, func(c *rank.Candidate) {
			c.Signals = signals(60, int(i*8), 10)
			if i%4 == 0 {
				c.ClusterID = i - 1 // a second copy of the story before it
			}
		}))
	}
	hype := rule(t, `{"version":1,"name":"No hype","when":{"signal":"hype","gt":50},"scope":{"sources":"any"},"action":{"type":"hide"}}`)
	effect := rank.Simulate(candidates, limits, rank.DefaultWeights, nil, hype, now)

	before := rank.Rank(candidates, limits, rank.DefaultWeights, nil, now)
	after := rank.Rank(candidates, limits, rank.DefaultWeights, rules.Compile([]rules.Rule{hype}), now)
	if effect.Ranked != len(before) || effect.Hidden != len(before)-len(after) || effect.Hidden == 0 {
		t.Fatalf("effect %+v, before %d, after %d", effect, len(before), len(after))
	}

	down := rule(t, `{"version":1,"name":"Calmer","when":{"signal":"hype","gt":50},"scope":{"sources":"any"},"action":{"type":"downrank","factor":0.5}}`)
	if e := rank.Simulate(candidates, limits, rank.DefaultWeights, nil, down, now); e.Lowered != effect.Hidden || e.Hidden != 0 {
		t.Fatalf("downrank effect %+v", e)
	}
}

func TestSimulationAgreesWithRankingTwice(t *testing.T) {
	var candidates []rank.Candidate
	for i := int64(1); i <= 400; i++ {
		candidates = append(candidates, candidate(i, func(c *rank.Candidate) {
			c.Signals = signals(int(i*7%90), int(i*13%100), int(i*17%100))
			c.SourceID = i%3 + 1
			c.PublishedAt = now.Add(-time.Duration(i) * time.Minute)
			if i%5 == 0 {
				c.ClusterID = i - 2
			}
			if i%6 == 0 {
				c.Mode = rank.ModeStrongOnly
			}
		}))
	}
	others := []rules.Rule{
		rule(t, `{"version":1,"name":"Calmer","when":{"signal":"hype","gt":60},"scope":{"sources":"any"},"action":{"type":"downrank","factor":0.5}}`),
		rule(t, `{"version":1,"name":"Thin from 2","when":{"signal":"facts","lt":20},"scope":{"sources":[2]},"action":{"type":"always_show"}}`),
	}
	for _, dsl := range []string{
		`{"version":1,"name":"No hype","when":{"signal":"hype","gt":50},"scope":{"sources":"any"},"action":{"type":"hide"}}`,
		`{"version":1,"name":"Calmer","when":{"signal":"ai","gt":40},"scope":{"sources":[1]},"action":{"type":"downrank","factor":0.4}}`,
		`{"version":1,"name":"Up","when":{"signal":"facts","gt":50},"scope":{"sources":"any"},"action":{"type":"boost","factor":2}}`,
		`{"version":1,"name":"Thin from 3","when":{"signal":"facts","lt":30},"scope":{"sources":[3]},"action":{"type":"always_show"}}`,
	} {
		r := rule(t, dsl)
		got := rank.Simulate(candidates, limits, rank.DefaultWeights, others, r, now)

		// The plain way: rank with and without the rule, and compare.
		before := rank.Rank(candidates, limits, rank.DefaultWeights, rules.Compile(others), now)
		after := rank.Rank(candidates, limits, rank.DefaultWeights, rules.Compile(append(slices.Clone(others), r)), now)
		want := rank.Effect{Ranked: len(before)}
		shown := map[int64]bool{}
		for _, s := range before {
			shown[s.ClusterID] = true
		}
		for _, s := range after {
			if !shown[s.ClusterID] {
				want.Shown++
				continue
			}
			delete(shown, s.ClusterID)
			for _, e := range s.Rules {
				if e.Index == len(others) && r.Action.Type == rules.Downrank {
					want.Lowered++
				}
				if e.Index == len(others) && r.Action.Type == rules.Boost {
					want.Raised++
				}
			}
		}
		want.Hidden = len(shown)
		if got != want || got == (rank.Effect{Ranked: got.Ranked}) {
			t.Errorf("%s: simulated %+v, ranked %+v", r.Name, got, want)
		}
	}
}

func TestReachCountsEachRuleOnItsOwn(t *testing.T) {
	candidates := []rank.Candidate{
		candidate(1, func(c *rank.Candidate) { c.Signals = signals(60, 90, 10) }),
		candidate(2, func(c *rank.Candidate) { c.Signals = signals(60, 95, 10); c.PublishedAt = now.Add(-48 * time.Hour) }),
		candidate(3, func(c *rank.Candidate) { c.Signals = signals(10, 20, 10) }), // the facts limit hides it
		candidate(4),
	}
	rs := []rules.Rule{
		rule(t, `{"version":1,"name":"No hype","when":{"signal":"hype","gt":80},"scope":{"sources":"any"},"action":{"type":"hide"}}`),
		rule(t, `{"version":1,"name":"No big hype","when":{"signal":"hype","gt":85},"scope":{"sources":"any"},"action":{"type":"hide"}}`),
		rule(t, `{"version":1,"name":"Thin","when":{"signal":"facts","lt":20},"scope":{"sources":"any"},"action":{"type":"always_show"}}`),
		rule(t, `{"version":1,"name":"Calm","when":{"signal":"hype","lt":50},"scope":{"sources":"any"},"action":{"type":"downrank","factor":0.5}}`),
	}
	day := now.Add(-24 * time.Hour)
	reach := rank.Reach(candidates, limits, rank.DefaultWeights, rs, []time.Time{now.Add(-72 * time.Hour), day, day, day}, now)
	// The two hiding rules overlap: each counts the stories it matches.
	if reach[0].Hidden != 2 || reach[1].Hidden != 1 {
		t.Errorf("hiding rules %+v %+v", reach[0], reach[1])
	}
	if reach[2].Shown != 1 || reach[3].Lowered != 1 {
		t.Errorf("show %+v, turn down %+v", reach[2], reach[3])
	}
}
