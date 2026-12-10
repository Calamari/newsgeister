package rank_test

import (
	"math"
	"slices"
	"testing"
	"time"

	"app/internal/domain"
	"app/internal/rank"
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
		Title: "Story", Signals: signals(60, 20, 10), PublishedAt: now.Add(-time.Hour),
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
			if got := rank.Hidden(c, limits); got != tc.hidden {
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
	}, limits, rank.DefaultWeights, now)

	if got, want := ids(stories), []int64{3, 1, 2}; !slices.Equal(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
	if why := stories[2].Why; why != "New from Stadtbote. High hype, so ranked low." {
		t.Errorf("why = %q", why)
	}
}

func TestRankKeepsTheBestStoryOfEachCluster(t *testing.T) {
	stories := rank.Rank([]rank.Candidate{
		candidate(1, func(c *rank.Candidate) { c.ClusterID = 1; c.PublishedAt = now.Add(-20 * time.Hour) }),
		candidate(2, func(c *rank.Candidate) { c.ClusterID = 1; c.SourceID = 2; c.Source = "Hausblatt" }),
		candidate(3, func(c *rank.Candidate) { c.ClusterID = 3 }),
	}, limits, rank.DefaultWeights, now)

	if got, want := ids(stories), []int64{3, 2}; !slices.Equal(got, want) {
		t.Fatalf("stories = %v, want %v", got, want)
	}
}

func TestStrongOnlyKeepsTopicAndTasteMatches(t *testing.T) {
	strong := func(c *rank.Candidate) { c.Mode = rank.ModeStrongOnly; c.Topics = []string{"night bus"} }
	stories := rank.Rank([]rank.Candidate{
		candidate(1, strong, func(c *rank.Candidate) { c.Title = "Night-bus pilot approved" }),
		candidate(2, strong),
		candidate(3, strong, func(c *rank.Candidate) { c.Similarity = ptr(0.7) }),
		candidate(4),
	}, limits, rank.DefaultWeights, now)

	if got, want := ids(stories), []int64{3, 1, 4}; !slices.Equal(got, want) {
		t.Fatalf("stories = %v, want %v", got, want)
	}
}

func TestMatchedTopics(t *testing.T) {
	c := candidate(1, func(c *rank.Candidate) {
		c.Topics = []string{"transit", "Open source", "rent", "AI"}
		c.Title = "Transit: the new timetable"
		c.Summary = "Parents rent bikes."
		c.Labels = []string{"open_source"}
	})

	if got, want := rank.MatchedTopics(c), []string{"transit", "Open source", "rent"}; !slices.Equal(got, want) {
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
		want     string
	}{
		{"topic", rank.Features{Topics: []string{"transit"}, Taste: 0.6, Freshness: 1}, `Your topic "transit".`},
		{"topics", rank.Features{Topics: []string{"transit", "rent", "bikes"}}, `Your topics "transit", "rent" and "bikes".`},
		{"taste", rank.Features{Taste: 0.8, Affinity: 0.4}, "Close to stories you liked."},
		{"affinity", rank.Features{Affinity: 0.9}, "You often read Stadtbote."},
		{"fresh", rank.Features{Freshness: 0.9}, "New from Stadtbote."},
		{"nothing", rank.Features{Freshness: 0.1}, "From your source Stadtbote."},
		{"hype", rank.Features{Topics: []string{"rent"}, HighHype: true}, `Your topic "rent". High hype, so ranked low.`},
		{"disliked source", rank.Features{Affinity: -0.8}, "From your source Stadtbote. You disliked stories from this source, so ranked low."},
		{"unlike taste", rank.Features{Taste: -0.5, Freshness: 1}, "New from Stadtbote. Unlike stories you liked, so ranked low."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := rank.Story{Candidate: candidate(1), Features: tc.features}
			if got := rank.Why(s, w); got != tc.want {
				t.Errorf("Why = %q, want %q", got, tc.want)
			}
		})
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

func TestBlocksOrderEachBlockByScore(t *testing.T) {
	stories := []rank.Story{{Score: 1}, {Score: 3}, {Score: 2}, {Score: 5}}
	for i := range stories {
		stories[i].ItemID = int64(i + 1)
	}
	blocks := rank.Blocks(stories, 3)

	if len(blocks) != 2 || !slices.Equal(ids(blocks[0]), []int64{2, 3, 1}) || !slices.Equal(ids(blocks[1]), []int64{4}) {
		t.Errorf("blocks = %v", blocks)
	}
}
