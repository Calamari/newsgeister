package digest

import (
	"context"
	"time"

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
// since their last digest (in the last day for the first), ranked as their
// stream ranks them (rules, the Settings filters, one story per cluster,
// the source mix), without the stories they opened or saved or got in an
// earlier digest, top n first. Friends play no part in the list; their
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

	enabled, err := st.EnabledRules(ctx, user.ID)
	if err != nil {
		return Digest{}, err
	}
	set := rules.Compile(enabled)
	candidates, err := stream.NewCandidates(ctx, user, since, now, readyAfter, set)
	if err != nil {
		return Digest{}, err
	}
	left, err := st.LeftOutOfDigest(ctx, user.ID, since)
	if err != nil {
		return Digest{}, err
	}
	kept := candidates[:0]
	for _, c := range candidates {
		if !left[c.ClusterID] {
			kept = append(kept, c)
		}
	}

	w := rank.DefaultWeights
	top := stream.Order(rank.Rank(kept, rank.LimitsOf(settings), w, set, now), n)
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
			Title: s.Title, Source: s.Source, At: s.PublishedAt.In(now.Location()), What: s.What,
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
