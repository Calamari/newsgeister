// Package stream builds a person's stream for a visit: it ranks the
// candidates once per visit (internal/rank), keeps that order in the cache
// so "Show more" and the actions don't reshuffle it, and turns a block of it
// into tiles.
package stream

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/internal/rank"
	"app/internal/rules"
	"app/internal/store"
	"app/jobs"
	"app/models"
	"app/services"
)

const (
	// BlockSize is the number of tiles in one Mosaic block.
	BlockSize = 7
	// MaxStories caps a visit's stream: fifty blocks.
	MaxStories = 50 * BlockSize
	// VisitGap is the pause after which the next look at the stream is a
	// new visit.
	VisitGap = 30 * time.Minute
	// AffinityWindow is how far back votes and opens count for a source.
	AffinityWindow = 90 * 24 * time.Hour
	// PerSource is the most stories of one source in a block, as long as
	// other sources have stories left.
	PerSource = 2
)

// Entry is a story's place in a visit's stream. Cluster is the story's
// cluster, or its own id without one.
type Entry struct {
	ID      int64  `json:"id"`
	Cluster int64  `json:"cluster"`
	Why     string `json:"why"`
	Read    bool   `json:"read"`
}

// Ranking is a visit's stream, in block order: unread stories first.
type Ranking struct {
	Entries []Entry `json:"entries"`
	// Total counts the stories that passed the filters, Unread those not yet
	// opened or shown in an earlier visit, before the MaxStories cap.
	Total  int `json:"total"`
	Unread int `json:"unread"`
	// Skip is the number of blocks served before the ranking was made: a
	// ranking made for "Show more" leaves out the stories already shown and
	// starts at block Skip.
	Skip int `json:"skip"`
}

// Blocks is how many blocks the visit's stream has, counting skipped ones.
func (r Ranking) Blocks() int {
	return r.Skip + (len(r.Entries)+BlockSize-1)/BlockSize
}

// Block returns the entries of the block with index i, from 0.
func (r Ranking) Block(i int) []Entry {
	i -= r.Skip
	if i < 0 || i*BlockSize >= len(r.Entries) {
		return nil
	}

	return r.Entries[i*BlockSize : min(len(r.Entries), (i+1)*BlockSize)]
}

// Page is a block of the stream, served in a visit.
type Page struct {
	Entries []Entry
	HasMore bool
	Total   int
	Unread  int
}

// Serve returns block page (from 1) of the person's stream and records its
// stories as shown in the visit.
//
// A visit's ranking is cached under the visit, so two devices each keep
// their own. When it is gone on "Show more" (it expired, or Forget dropped
// it after a change to subscriptions or settings), the rest is ranked anew
// without the stories already shown in the visit; the first block always
// starts a full ranking.
func Serve(r *web.Request, user *models.User, page int) (Page, error) {
	v := currentVisit(r, page == 1)
	if page == 1 {
		v.Shown = nil
	}
	key, err := cacheKey(r, user.ID, v.Start)
	if err != nil {
		return Page{}, err
	}
	ranking, ok, err := cache.Get[Ranking](r, key)
	if err != nil {
		return Page{}, err
	}
	if !ok || (page == 1 && ranking.Skip > 0) {
		if ranking, err = Rank(r, user, v.Start, v.Shown); err != nil {
			return Page{}, err
		}
		ranking.Skip = page - 1
		if err := cache.Put(r, key, ranking, 2*VisitGap); err != nil {
			return Page{}, err
		}
	}

	entries := ranking.Block(page - 1)
	for _, e := range entries {
		if !slices.Contains(v.Shown, e.Cluster) {
			v.Shown = append(v.Shown, e.Cluster)
		}
	}
	r.Session().Put(visitKey, v)

	return Page{Entries: entries, HasMore: page < ranking.Blocks(), Total: ranking.Total, Unread: ranking.Unread}, nil
}

func generationKey(userID int64) string {
	return fmt.Sprintf("stream.generation:%d", userID)
}

func cacheKey(ctx context.Context, userID int64, visit time.Time) (string, error) {
	generation, _, err := cache.Get[int64](ctx, generationKey(userID))

	return fmt.Sprintf("stream:%d:%d:%d", userID, visit.UnixMicro(), generation), err
}

// Generation is the person's ranking generation, which Forget moves on:
// caches of what depends on their rules and settings carry it in the key.
func Generation(ctx context.Context, userID int64) (int64, error) {
	generation, _, err := cache.Get[int64](ctx, generationKey(userID))

	return generation, err
}

// Forget drops the person's cached rankings on all their devices, so that
// changed subscriptions or settings apply on their next look at the stream,
// within the visit.
func Forget(ctx context.Context, userID int64) error {
	_, err := cache.IncrementOrAdd(ctx, generationKey(userID), 1, 7*24*time.Hour)

	return err
}

// Rank ranks the person's stream for a visit that started at visit, leaving
// out the clusters already shown in it. Only stories published by the start
// of the visit count, so that a ranking made later in the visit continues
// the earlier one.
func Rank(ctx context.Context, user *models.User, visit time.Time, shown []int64) (Ranking, error) {
	svc := services.From(ctx)
	settings := user.StreamSettings()
	since := visit.Add(-svc.Stream.Window)

	limits, w := rank.LimitsOf(settings), rank.DefaultWeights
	enabled, err := svc.Store.EnabledRules(ctx, user.ID)
	if err != nil {
		return Ranking{}, err
	}
	set := rules.Compile(enabled)

	// The person's read stories are read while the candidates query runs.
	var read map[int64]bool
	var readErr error
	var wg sync.WaitGroup
	wg.Go(func() { read, readErr = svc.Store.ReadClusters(db.Concurrent(ctx), user.ID, since, visit) })
	candidates, err := Candidates(ctx, user, since, visit, set, false)
	wg.Wait()
	if err := errors.Join(err, readErr); err != nil {
		return Ranking{}, err
	}

	if len(shown) > 0 {
		skip := make(map[int64]bool, len(shown))
		for _, cluster := range shown {
			skip[cluster] = true
		}
		candidates = slices.DeleteFunc(candidates, func(c rank.Candidate) bool { return skip[c.ClusterID] })
	}
	stories := rank.Rank(candidates, limits, w, set, visit)
	unread := make([]rank.Story, 0, len(stories))
	var seen []rank.Story
	for _, s := range stories {
		if read[s.ClusterID] {
			seen = append(seen, s)
		} else {
			unread = append(unread, s)
		}
	}
	ranking := Ranking{Total: len(stories), Unread: len(unread), Entries: []Entry{}}

	// Mix keeps both parts in score order as far as the source mix allows,
	// so a block's best story comes first and gets its biggest tile; only
	// the block where they meet puts the unread ones first.
	for _, s := range rank.Mix([][]rank.Story{unread, seen}, BlockSize, PerSource, MaxStories) {
		ranking.Entries = append(ranking.Entries, Entry{ID: s.ItemID, Cluster: s.ClusterID, Why: rank.Why(s, w), Read: read[s.ClusterID]})
	}

	return ranking, nil
}

// Candidates are the person's stream candidates published between since
// and until, with the person's leaning towards their sources. The query
// brings what set's rules read; unfiltered keeps the stories the Settings
// filters drop, for simulations.
func Candidates(ctx context.Context, user *models.User, since, until time.Time, set *rules.Set, unfiltered bool) ([]rank.Candidate, error) {
	svc := services.From(ctx)
	settings := user.StreamSettings()

	var affinities map[int64]store.SourceAffinity
	var affinitiesErr error
	var wg sync.WaitGroup
	wg.Go(func() {
		affinities, affinitiesErr = svc.Store.SourceAffinities(db.Concurrent(ctx), user.ID, until.Add(-AffinityWindow))
	})
	candidates, err := svc.Store.StreamCandidates(db.Concurrent(ctx), user.ID, store.CandidateQuery{
		Since: since, Until: until,
		Limits: rank.LimitsOf(settings), Weights: rank.DefaultWeights, TasteModel: svc.Stream.TasteModel,
		Rules: set, Unfiltered: unfiltered,
	})
	wg.Wait()
	if err := errors.Join(err, affinitiesErr); err != nil {
		return nil, err
	}
	for i := range candidates {
		a := affinities[candidates[i].SourceID]
		candidates[i].Affinity, candidates[i].Opens = a.Affinity, a.Opens
	}

	return candidates, nil
}

// SimulationWindow is how far back a proposed rule is tried.
const SimulationWindow = 7 * 24 * time.Hour

// Simulate tries rule next to the person's other enabled rules (leaving out
// the rule with id except, when it is one of them) over the stories
// published between since and until, ranking them as the stream does.
func Simulate(ctx context.Context, user *models.User, rule rules.Rule, except int64, since, until time.Time) (rank.Effect, error) {
	sim, err := NewSimulator(ctx, user, except, since, until)
	if err != nil {
		return rank.Effect{}, err
	}

	return sim.Simulate(ctx, rule)
}

// Simulator tries rules one after another over the same stories, as the
// proposals of one answer of the agent: the candidates are read once (and
// again only when a rule reads what they don't bring, such as another
// source's labels), and the ranking with the person's rules is reused.
type Simulator struct {
	user         *models.User
	since, until time.Time
	others       []rules.Rule
	// fetched are the rules the candidates were read for; needs says
	// what they read.
	fetched []rules.Rule
	needs   string
	base    *rank.Base
}

// NewSimulator loads the person's other enabled rules (all but the one with
// id except).
func NewSimulator(ctx context.Context, user *models.User, except int64, since, until time.Time) (*Simulator, error) {
	stored, err := services.From(ctx).Store.Rules(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	sim := &Simulator{user: user, since: since, until: until}
	for _, r := range stored {
		if r.Rule.Enabled && r.ID != except {
			sim.others = append(sim.others, r.Rule)
		}
	}

	return sim, nil
}

// Simulate counts what adding rule to the person's rules changes.
func (s *Simulator) Simulate(ctx context.Context, rule rules.Rule) (rank.Effect, error) {
	rule.Enabled = true
	if s.base == nil || needsOf(rules.Compile(append(slices.Clip(s.fetched), rule))) != s.needs {
		// The candidates leave out what the Settings filters drop, unless
		// one of the rules always shows it.
		fetched := append(slices.Clip(s.others), rule)
		if s.base != nil {
			fetched = append(slices.Clip(s.fetched), rule)
		}
		set := rules.Compile(fetched)
		candidates, err := Candidates(ctx, s.user, s.since, s.until, set, false)
		if err != nil {
			return rank.Effect{}, err
		}
		s.fetched, s.needs = fetched, needsOf(set)
		s.base = rank.NewBase(candidates, rank.LimitsOf(s.user.StreamSettings()), rank.DefaultWeights, s.others, s.until)
	}

	return s.base.Simulate(rule), nil
}

// needsOf says what the candidates read for set bring.
func needsOf(set *rules.Set) string {
	content, allContent := set.ContentSources()
	always, alwaysAny := set.AlwaysShowSources()
	content, always, labels := slices.Sorted(slices.Values(content)), slices.Sorted(slices.Values(always)), slices.Sorted(slices.Values(set.Labels()))

	return fmt.Sprint(content, allContent, set.NeedsContent(), set.NeedsText(), always, alwaysAny, labels)
}

// Story is a tile of the stream.
type Story struct {
	store.StreamStory
	Why  string `json:"why"`
	Read bool   `json:"read"`
}

// Stories turns entries into tiles, and queues the translation of summaries
// that aren't in the person's language yet.
func Stories(ctx context.Context, user *models.User, entries []Entry) ([]Story, error) {
	svc := services.From(ctx)
	language := user.StreamSettings().SummaryLanguage
	ids := make([]int64, len(entries))
	byID := make(map[int64]Entry, len(entries))
	for i, e := range entries {
		ids[i], byID[e.ID] = e.ID, e
	}
	tiles, err := svc.Store.StreamStories(ctx, user.ID, ids, language)
	if err != nil {
		return nil, err
	}

	stories := make([]Story, len(tiles))
	for i, t := range tiles {
		stories[i] = Story{StreamStory: t, Why: byID[t.ID].Why, Read: byID[t.ID].Read}
		if t.WhatKind == store.WhatOriginal && svc.Enricher.Translator != nil {
			if err := jobs.QueueTranslation(ctx, t.ID, language); err != nil {
				return nil, err
			}
		}
	}

	return stories, nil
}
