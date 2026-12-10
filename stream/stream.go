// Package stream builds a person's stream for a visit: it ranks the
// candidates once per visit (internal/rank), keeps that order in the cache
// so "Show more" and the actions don't reshuffle it, and turns a block of it
// into tiles.
package stream

import (
	"context"
	"fmt"
	"slices"
	"time"

	"go.laravel.com/cache"

	"app/internal/rank"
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
)

// Entry is a story's place in a visit's stream.
type Entry struct {
	ID   int64  `json:"id"`
	Why  string `json:"why"`
	Read bool   `json:"read"`
}

// Ranking is a visit's stream, in block order: unread stories first.
type Ranking struct {
	Entries []Entry `json:"entries"`
	// Total counts the stories that passed the filters, Unread those not yet
	// opened or shown in an earlier visit, before the MaxStories cap.
	Total  int `json:"total"`
	Unread int `json:"unread"`
}

// Blocks is how many blocks the ranking fills.
func (r Ranking) Blocks() int {
	return (len(r.Entries) + BlockSize - 1) / BlockSize
}

// Block returns the entries of the block with index i, from 0.
func (r Ranking) Block(i int) []Entry {
	if i < 0 || i*BlockSize >= len(r.Entries) {
		return nil
	}

	return r.Entries[i*BlockSize : min(len(r.Entries), (i+1)*BlockSize)]
}

type visitRanking struct {
	Visit   int64   `json:"visit"`
	Ranking Ranking `json:"ranking"`
}

func cacheKey(userID int64) string {
	return fmt.Sprintf("stream:%d", userID)
}

// ForVisit returns the visit's ranking from the cache, ranking it first if
// needed. A visit is identified by its start.
func ForVisit(ctx context.Context, user *models.User, visit time.Time) (Ranking, error) {
	cached, ok, err := cache.Get[visitRanking](ctx, cacheKey(user.ID))
	if err != nil {
		return Ranking{}, err
	}
	if ok && cached.Visit == visit.Unix() {
		return cached.Ranking, nil
	}

	ranking, err := Rank(ctx, user, visit)
	if err != nil {
		return Ranking{}, err
	}

	return ranking, cache.Put(ctx, cacheKey(user.ID), visitRanking{visit.Unix(), ranking}, 2*VisitGap)
}

// Forget drops the person's cached ranking, so that changed subscriptions
// or settings apply on their next look at the stream, within the visit.
func Forget(ctx context.Context, userID int64) error {
	return cache.Forget(ctx, cacheKey(userID))
}

// Rank ranks the person's stream for a visit that started at visit.
func Rank(ctx context.Context, user *models.User, visit time.Time) (Ranking, error) {
	svc := services.From(ctx)
	settings := user.StreamSettings()
	since := visit.Add(-svc.Stream.Window)

	limits, w := rank.LimitsOf(settings), rank.DefaultWeights
	candidates, err := svc.Store.StreamCandidates(ctx, user.ID, since, settings.SummaryLanguage, limits, w)
	if err != nil {
		return Ranking{}, err
	}
	affinities, err := svc.Store.SourceAffinities(ctx, user.ID, visit.Add(-AffinityWindow))
	if err != nil {
		return Ranking{}, err
	}
	for i := range candidates {
		candidates[i].Affinity = affinities[candidates[i].SourceID]
	}
	read, err := svc.Store.ReadItems(ctx, user.ID, since, visit)
	if err != nil {
		return Ranking{}, err
	}

	stories := rank.Rank(candidates, limits, w, visit)
	unread := slices.DeleteFunc(slices.Clone(stories), func(s rank.Story) bool { return read[s.ItemID] })
	seen := slices.DeleteFunc(stories, func(s rank.Story) bool { return !read[s.ItemID] })
	ranking := Ranking{Total: len(unread) + len(seen), Unread: len(unread), Entries: []Entry{}}

	// Both parts are in score order, so a block's best story comes first and
	// gets its biggest tile; only the block where they meet puts the unread
	// ones first.
	ordered := append(unread, seen...)
	for _, s := range ordered[:min(len(ordered), MaxStories)] {
		ranking.Entries = append(ranking.Entries, Entry{ID: s.ItemID, Why: rank.Why(s, w), Read: read[s.ItemID]})
	}

	return ranking, nil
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
