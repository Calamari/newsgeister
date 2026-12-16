package digest

import (
	"context"
	"errors"
	"sync"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/urls"

	core "app/internal/digest"
	"app/internal/domain"
	"app/internal/policy"
	"app/internal/rank"
	"app/internal/rules"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/social"
	"app/stream"
)

// FirstLookBack is how far back the first digest looks for new stories.
const FirstLookBack = 24 * time.Hour

// MaxRecommendations is how many recommendations the email names.
const MaxRecommendations = 3

// Digest is one person's digest as built at a moment.
type Digest struct {
	Stories []Story
	// CoversUntil is how far the stories looked at reach: the next digest
	// starts there.
	CoversUntil time.Time
	// ReadyAfter is where this one started.
	ReadyAfter          time.Time
	Recommendations     []EmailRecommendation
	RecommendationCount int
	Language            string
}

// Empty reports whether the digest has nothing to say: no new story and no
// new recommendation. Then no email goes out.
func (d Digest) Empty() bool {
	return len(d.Stories) == 0 && d.RecommendationCount == 0
}

// Story is a story of the digest.
type Story struct {
	store.StreamStory
	Why string
}

// Build makes the person's digest at now: the stories that became ready
// since their last digest (in the last day for the first), ranked and
// ordered as their stream does (rules, the Settings filters, one story per
// cluster picked as the stream picks it, stories the stream showed after
// the unseen ones, the source mix), without the stories they opened or
// saved or got in an earlier digest, top n first. Friends play no part in the list; their
// recommendations come in a section of their own.
func Build(ctx context.Context, user *models.User, n int, now time.Time) (Digest, error) {
	svc := services.From(ctx)
	st := svc.Store
	settings := user.StreamSettings()

	readyAfter := now.Add(-FirstLookBack)
	covered, err := st.DigestCoveredUntil(ctx, user.ID)
	if err != nil {
		return Digest{}, err
	}
	if covered != nil {
		readyAfter = *covered
	}
	since := now.Add(-svc.Stream.Window)
	if !readyAfter.After(since) {
		// Back after days away: everything in the stream's window is new
		// (what an earlier digest had is left out below), so the stream's
		// own query does without the clusters' check.
		readyAfter = time.Time{}
	}

	enabled, err := st.EnabledRules(ctx, user.ID)
	if err != nil {
		return Digest{}, err
	}
	set := rules.Compile(enabled)

	// What was opened, saved or in an earlier digest, and what the stream
	// showed, are read while the candidates query runs.
	var left, read map[int64]bool
	var leftErr, readErr error
	var wg sync.WaitGroup
	wg.Go(func() { left, leftErr = st.LeftOutOfDigest(db.Concurrent(ctx), user.ID, since) })
	wg.Go(func() { read, readErr = st.ReadClusters(db.Concurrent(ctx), user.ID, since, now) })
	candidates, err := stream.NewCandidates(ctx, user, since, now, readyAfter, set)
	wg.Wait()
	if err := errors.Join(err, leftErr, readErr); err != nil {
		return Digest{}, err
	}
	kept := candidates[:0]
	for _, c := range candidates {
		if !left[c.ClusterID] {
			kept = append(kept, c)
		}
	}

	// The stream's order: unread before what an earlier visit showed.
	w := rank.DefaultWeights
	top, _ := stream.Order(rank.Rank(kept, rank.LimitsOf(settings), w, set, now), read, n)
	d := Digest{CoversUntil: now, ReadyAfter: readyAfter, Language: settings.SummaryLanguage}
	if len(top) > 0 {
		ids := make([]int64, len(top))
		why := make(map[int64]string, len(top))
		for i, s := range top {
			ids[i] = s.ItemID
			if !settings.HideWhyOnSmallTiles {
				why[s.ItemID] = rank.WhyIn(s, w, settings.SummaryLanguage)
			}
		}
		tiles, err := st.StreamStories(ctx, user.ID, ids, settings.SummaryLanguage)
		if err != nil {
			return Digest{}, err
		}
		for _, t := range tiles {
			d.Stories = append(d.Stories, Story{StreamStory: t, Why: why[t.ID]})
		}
	}

	rows, total, err := st.NewInbox(ctx, user.ID, readyAfter, MaxRecommendations)
	if err != nil {
		return Digest{}, err
	}
	d.RecommendationCount = total
	var items []int64
	for _, row := range rows {
		row.Relation.Viewer = user.ID
		if social.Allow(ctx, policy.InInbox(row.Relation, row.Policy())) {
			items = append(items, row.ItemID)
			d.Recommendations = append(d.Recommendations, EmailRecommendation{From: row.FromHandle})
		}
	}
	if len(items) > 0 {
		titles, err := st.ItemTitles(ctx, items)
		if err != nil {
			return Digest{}, err
		}
		for i := range d.Recommendations {
			d.Recommendations[i].Title = titles[items[i]]
		}
	}

	return d, nil
}

// Compose turns the digest into its email, with signed links: each story
// through /d/{token} (which records the open), the person's unsubscribe
// link, Settings and Friends. now is in the person's timezone.
func Compose(ctx context.Context, user *models.User, d Digest, now time.Time) (Email, error) {
	keys := Keys(ctx)
	m := Email{Language: d.Language, Now: now, Recommendations: d.Recommendations, RecommendationCount: d.RecommendationCount}
	expires := now.Add(core.LinkLifetime)
	for _, s := range d.Stories {
		link, err := urls.Route(ctx, "digest.links.show", "token", keys.Token(core.Link{UserID: user.ID, ItemID: s.ID, Expires: expires}))
		if err != nil {
			return Email{}, err
		}
		m.Stories = append(m.Stories, EmailStory{
			Title: s.Title, Source: s.Source, At: s.PublishedAt.In(now.Location()), What: s.What, Language: s.Language, WhatLanguage: s.WhatLanguage,
			Signals: s.Signals, Why: s.Why, URL: link,
		})
	}
	var err error
	if m.UnsubscribeURL, err = urls.Route(ctx, "digest.unsubscribes.show", "code", keys.UnsubscribeCode(user.ID)); err != nil {
		return Email{}, err
	}
	if m.SettingsURL, err = urls.Route(ctx, "settings.show"); err != nil {
		return Email{}, err
	}
	m.SettingsURL += "#digest"
	for _, page := range []string{"impressum", "privacy", "terms"} {
		link, err := urls.Route(ctx, "legal."+page)
		if err != nil {
			return m, err
		}
		m.LegalURLs = append(m.LegalURLs, link)
	}
	if m.FriendsURL, err = urls.Route(ctx, "friends"); err != nil {
		return Email{}, err
	}

	return m, nil
}

// Preview builds the person's next digest email at now without recording
// anything, in language when it is a summary language (else theirs); ok is
// false when nothing new would go out.
func Preview(ctx context.Context, user *models.User, language string, now time.Time) (Email, bool, error) {
	settings, asked, err := Current(ctx, user.ID)
	if err != nil {
		return Email{}, false, err
	}
	n, loc := core.DefaultStories, time.UTC
	if asked {
		n = settings.Stories
		if l, err := core.LoadTimezone(settings.Timezone); err == nil {
			loc = l
		}
	}
	if domain.IsSummaryLanguage(language) {
		copied := *user
		copied.Settings.V.SummaryLanguage = language
		user = &copied
	}
	d, err := Build(ctx, user, n, now)
	if err != nil || d.Empty() {
		return Email{}, false, err
	}
	m, err := Compose(ctx, user, d, now.In(loc))

	return m, err == nil, err
}
