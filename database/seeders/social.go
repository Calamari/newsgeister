package seeders

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/hash"

	"app/accounts"
	"app/internal/domain"
	"app/internal/policy"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/social"
)

// SocialPassword is the password of the social seed accounts, documented in
// docs/how-to/social.md.
const SocialPassword = "newsgeister-demo"

var socialStories = []struct {
	title, what string
	facts, hype int
}{
	{"How a small-town library became a repair café", "Volunteers fix toasters and bikes between the bookshelves every Saturday.", 71, 15},
	{"City council approves night-bus pilot for the northern districts", "Three lines run hourly after midnight from March, for one year.", 78, 12},
	{"The “revolutionary” battery startup still has no independent test results", "A new funding round was announced; lab data remains unpublished.", 41, 86},
	{"Harbour expansion goes to a second public hearing", "Residents raised 412 objections; the port authority must answer each.", 74, 20},
	{"What the new rental index means for tenants", "Average rents rose 3.1 percent; the cap for increases stays at 15 percent.", 82, 10},
	{"Why the river is so warm this autumn", "Two dry summers and a late heat wave kept the water above 18 °C.", 69, 25},
}

// socialSeed makes @mara, @jonas and @lea (paid) with friendships, a waiting
// request, recommendations with comments, a blocked account and a waiting
// invite, to try the Friends page. It refuses to run in production and
// when @mara exists.
func socialSeed(ctx context.Context) error {
	if config.From(ctx).App.Env == config.Production {
		return errors.New("the social seed data is for development only")
	}
	st := services.From(ctx).Store
	if _, taken, err := st.UserIDByHandle(ctx, "mara"); err != nil || taken {
		if err == nil {
			err = errors.New("@mara exists already: the social seed ran before (make migrate-fresh to start over)")
		}
		return err
	}

	hashed, err := hash.Make(ctx, SocialPassword)
	if err != nil {
		return err
	}
	now := date.Now(ctx)
	people := map[string]*models.User{}
	for _, handle := range []string{"mara", "jonas", "lea", "spammy"} {
		user, err := accounts.Create(ctx, accounts.NewAccount{Handle: handle, Email: handle + "@example.com", Password: &hashed, VerifiedAt: &now, TermsAccepted: true})
		if err != nil {
			return fmt.Errorf("@%s: %w", handle, err)
		}
		people[handle] = user
	}
	mara, jonas, lea, spammy := people["mara"], people["jonas"], people["lea"], people["spammy"]
	if _, err := db.Exec(ctx, `update users set plan = 'paid', plan_override = 'paid' where id = $1`, lea.ID); err != nil {
		return err
	}

	var source int64
	err = db.From(ctx).QueryRowContext(ctx, `
		insert into sources (kind, url, title, language, activated_at, created_at, updated_at)
		values ('rss', 'https://seed.newsgeister.example/feed.xml', 'Stadtbote (seed)', 'en', now(), now(), now())
		on conflict (url) do update set title = excluded.title returning id`).Scan(&source)
	if err != nil {
		return err
	}
	var items []int64
	for i, s := range socialStories {
		var id int64
		err := db.From(ctx).QueryRowContext(ctx, `
			insert into items (source_id, url, title, published_at, state, language, reading_minutes, created_at, updated_at)
			values ($1, $2, $3, $4, 'ready', 'en', 4, now(), now()) returning id`,
			source, fmt.Sprintf("https://seed.newsgeister.example/story-%d", i+1), s.title, now.Add(-time.Duration(i+1)*time.Hour)).Scan(&id)
		if err != nil {
			return err
		}
		items = append(items, id)
		if _, err := db.Exec(ctx, `update items set cluster_id = id where id = $1`, id); err != nil {
			return err
		}
		if _, err := db.Exec(ctx, `
			insert into item_enrichments (item_id, facts_density, facts_sourcing, hype, ai_likelihood, confidences, type, labels,
				scorer, model, rubric_version)
			values ($1, $2, $2, $3, 4, '{"ai_likelihood": 0.9}', 'news', '{}', 'seed', 'seed', 'v1')`, id, s.facts, s.hype); err != nil {
			return err
		}
		if _, err := db.Exec(ctx, `
			insert into item_summaries (item_id, language, what, model, created_at) values ($1, 'en', $2, 'seed', now())`,
			id, s.what); err != nil {
			return err
		}
		if err := st.RefreshMatchWords(ctx, id); err != nil {
			return err
		}
	}
	for _, u := range people {
		if _, err := db.Exec(ctx, `insert into subscriptions (user_id, source_id, mode, topics, created_at, updated_at)
			values ($1, $2, 'filter', '{}', now(), now()) on conflict do nothing`, u.ID, source); err != nil {
			return err
		}
	}

	pair := func(a, b *models.User, fn func(ctx context.Context, st *store.Store) error) error {
		return social.Locked(ctx, a.ID, b.ID, fn)
	}
	steps := []error{
		pair(mara, jonas, func(ctx context.Context, st *store.Store) error {
			_, err := st.MakeFriends(ctx, mara.ID, jonas.ID)
			return err
		}),
		pair(mara, lea, func(ctx context.Context, st *store.Store) error {
			_, err := st.MakeFriends(ctx, mara.ID, lea.ID)
			return err
		}),
		pair(jonas, lea, func(ctx context.Context, st *store.Store) error {
			_, err := st.RequestFriend(ctx, jonas.ID, lea.ID, policy.RequestSent)
			return err
		}),
		pair(lea, spammy, func(ctx context.Context, st *store.Store) error { return st.Block(ctx, lea.ID, spammy.ID) }),
	}
	if err := errors.Join(steps...); err != nil {
		return err
	}

	recommend := func(from *models.User, item int64, note string, public bool, to ...*models.User) (int64, error) {
		id, err := st.CreateRecommendation(ctx, store.NewRecommendation{FromID: from.ID, ItemID: item, Note: note, Public: public})
		for _, u := range to {
			if err == nil {
				err = st.AddRecipient(ctx, id, u.ID)
			}
		}
		return id, err
	}
	comment := func(rec int64, who *models.User, body string) error {
		_, err := st.CreateComment(ctx, rec, who.ID, body)
		return err
	}
	library, err := recommend(mara, items[0], "Made me want to fix my toaster. Worth the 12 minutes.", true, jonas, lea)
	if err != nil {
		return err
	}
	battery, err := recommend(jonas, items[2], "Hype alert, I know. But the funding numbers in the middle are interesting.", true, mara)
	if err != nil {
		return err
	}
	_, err = recommend(lea, items[1], "Finally! Only for you two, it's about our street.", false, mara)
	if err != nil {
		return err
	}
	_, err = recommend(mara, items[4], "", true)
	if err != nil {
		return err
	}
	if err := errors.Join(
		comment(library, lea, "Read it on the train this morning. Lovely."),
		comment(library, jonas, "There is one in my district too: https://example.org/repair"),
		comment(battery, mara, "The middle part is indeed good."),
	); err != nil {
		return err
	}

	// A waiting invite by email from @lea, for the story about the river.
	river, err := recommend(lea, items[5], "You asked about the river last week.", true)
	if err != nil {
		return err
	}
	_, tokenHash := social.NewToken()
	inviteID, err := st.CreateInvite(ctx, tokenHash, lea.ID, domain.EmailHMAC(services.From(ctx).Social.EmailKey, "friend@example.org"),
		&river, now.Add(services.From(ctx).Social.InviteLifetime))
	if err != nil {
		return err
	}

	return st.AddInviteRecipient(ctx, river, inviteID)
}
