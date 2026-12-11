package policy_test

import (
	"fmt"
	"testing"

	"app/internal/domain"
	"app/internal/policy"
)

// What the free and the paid plan include, for the rows that depend on it.
var (
	free = domain.PlanFree.Entitlements(domain.DefaultAgentCaps)
	paid = domain.PlanPaid.Entitlements(domain.DefaultAgentCaps)
)

// The people who may look at something of the owner's (id 1). Each test
// below is one row of the visibility table (architecture §8.2) or a rule the
// table implies, with the answer for every kind of viewer.
type viewer string

const (
	anonymous viewer = "anonymous" // signed out
	stranger  viewer = "stranger"  // signed in, not a friend
	friend    viewer = "friend"    // a friend the recommendation wasn't sent to
	recipient viewer = "recipient" // a friend it was sent to
	owner     viewer = "owner"     // the person whose it is
	blocked   viewer = "blocked"   // the owner blocked them (they were a recipient)
	blocking  viewer = "blocking"  // they blocked the owner (they were a recipient)
	// former is a former friend the recommendation was sent to before
	// they stopped being friends.
	former viewer = "former friend"
)

var everyone = []viewer{anonymous, stranger, friend, recipient, owner, blocked, blocking, former}

const ownerID = 1

func relation(v viewer) policy.Relation {
	r := policy.Relation{Viewer: 2, Owner: ownerID}
	switch v {
	case anonymous:
		r.Viewer = 0
	case friend, recipient:
		r.Friends = true
	case owner:
		r.Viewer = ownerID
	case blocked:
		r.BlockedBy = true
	case blocking:
		r.Blocking = true
	}

	return r
}

func recommendation(v viewer, public bool) policy.Recommendation {
	return policy.Recommendation{
		Public:    public,
		Recipient: v == recipient || v == blocked || v == blocking || v == former,
	}
}

type want map[viewer]bool

func check(t *testing.T, name string, expected want, decide func(v viewer) bool) {
	t.Helper()
	for _, v := range everyone {
		w, ok := expected[v]
		if !ok {
			t.Fatalf("%s: no expectation for the %s", name, v)
		}
		if got := decide(v); got != w {
			t.Errorf("%s, viewer %s: got %v, want %v", name, v, got, w)
		}
	}
}

func TestPublicRecommendations(t *testing.T) {
	check(t, "see a public recommendation on /@handle/recommends", want{
		anonymous: true, stranger: true, friend: true, recipient: true, owner: true,
		blocked: false, blocking: false, former: true,
	}, func(v viewer) bool {
		return policy.SeeRecommendation(relation(v), recommendation(v, true))
	})

	// Across a block the page opens as it does signed out: a 404 would
	// tell about the block.
	check(t, "open the public page", want{
		anonymous: true, stranger: true, friend: true, recipient: true, owner: true,
		blocked: true, blocking: true, former: true,
	}, func(v viewer) bool {
		return policy.SeePublicPage(relation(v))
	})
	check(t, "on the public page, see a public recommendation", want{
		anonymous: true, stranger: true, friend: true, recipient: true, owner: true,
		blocked: true, blocking: true, former: true,
	}, func(v viewer) bool {
		return policy.SeeRecommendation(policy.PublicView(relation(v)), recommendation(v, true))
	})
	check(t, "on the public page, see a recipients-only recommendation", want{
		anonymous: false, stranger: false, friend: false, recipient: true, owner: true,
		blocked: false, blocking: false, former: true,
	}, func(v viewer) bool {
		return policy.SeeRecommendation(policy.PublicView(relation(v)), recommendation(v, false))
	})
	check(t, "on the public page, read the comments of a public recommendation", want{
		anonymous: false, stranger: false, friend: true, recipient: true, owner: true,
		blocked: false, blocking: false, former: false,
	}, func(v viewer) bool {
		return policy.ReadComments(policy.PublicView(relation(v)), recommendation(v, true))
	})
	check(t, "on the public page, see the summary of a public recommendation", want{
		anonymous: false, stranger: false, friend: true, recipient: true, owner: true,
		blocked: false, blocking: false, former: true,
	}, func(v viewer) bool {
		return policy.SeeStoryDetails(policy.PublicView(relation(v)), recommendation(v, true))
	})
	check(t, "on the public page, report the note of a public recommendation", want{
		anonymous: true, stranger: true, friend: true, recipient: true, owner: false,
		blocked: true, blocking: true, former: true,
	}, func(v viewer) bool {
		return policy.ReportNote(policy.PublicView(relation(v)), recommendation(v, true))
	})

	// Signed-out visitors and strangers see title, source, date, link, note
	// and signals; the summary is for friends (and recipients, the owner).
	check(t, "see the summary of a public recommendation", want{
		anonymous: false, stranger: false, friend: true, recipient: true, owner: true,
		blocked: false, blocking: false, former: true,
	}, func(v viewer) bool {
		return policy.SeeStoryDetails(relation(v), recommendation(v, true))
	})
}

func TestRecommendationsToAFriendOnTheFreePlanArePublic(t *testing.T) {
	// Free: public whatever the person asked for.
	public := policy.RecommendationPublic(free, false)
	if !public {
		t.Fatal("a free recommendation must be public")
	}

	check(t, "see a free recommendation sent to a friend", want{
		anonymous: true, stranger: true, friend: true, recipient: true, owner: true,
		blocked: false, blocking: false, former: true,
	}, func(v viewer) bool {
		return policy.SeeRecommendation(relation(v), recommendation(v, public))
	})

	check(t, "find it in the inbox", want{
		anonymous: false, stranger: false, friend: false, recipient: true, owner: false,
		blocked: false, blocking: false, former: true,
	}, func(v viewer) bool {
		return policy.InInbox(relation(v), recommendation(v, public))
	})
}

func TestRecipientsOnlyRecommendationsOnThePaidPlan(t *testing.T) {
	public := policy.RecommendationPublic(paid, false)
	if public {
		t.Fatal("a paid person chose recipients-only")
	}
	if !policy.RecommendationPublic(paid, true) {
		t.Fatal("a paid person chose public")
	}

	check(t, "see a recipients-only recommendation", want{
		anonymous: false, stranger: false, friend: false, recipient: true, owner: true,
		blocked: false, blocking: false, former: true,
	}, func(v viewer) bool {
		return policy.SeeRecommendation(relation(v), recommendation(v, public))
	})

	check(t, "see the summary of a recipients-only recommendation", want{
		anonymous: false, stranger: false, friend: false, recipient: true, owner: true,
		blocked: false, blocking: false, former: true,
	}, func(v viewer) bool {
		return policy.SeeStoryDetails(relation(v), recommendation(v, public))
	})
}

func TestCommentsOnPublicRecommendations(t *testing.T) {
	expected := want{
		anonymous: false, stranger: false, friend: true, recipient: true, owner: true,
		blocked: false, blocking: false, former: false,
	}
	check(t, "read comments on a public recommendation", expected, func(v viewer) bool {
		return policy.ReadComments(relation(v), recommendation(v, true))
	})
	check(t, "write a comment on a public recommendation", expected, func(v viewer) bool {
		return policy.WriteComment(relation(v), recommendation(v, true))
	})
}

func TestCommentsOnRecipientsOnlyRecommendations(t *testing.T) {
	expected := want{
		anonymous: false, stranger: false, friend: false, recipient: true, owner: true,
		blocked: false, blocking: false, former: false,
	}
	check(t, "read comments on a recipients-only recommendation", expected, func(v viewer) bool {
		return policy.ReadComments(relation(v), recommendation(v, false))
	})
	check(t, "write a comment on a recipients-only recommendation", expected, func(v viewer) bool {
		return policy.WriteComment(relation(v), recommendation(v, false))
	})
}

func TestSourcesReadsLikesVotesRulesAndStatsAreTheOwnersOnly(t *testing.T) {
	for _, what := range []policy.Private{
		policy.Sources, policy.Reads, policy.Likes, policy.Votes, policy.Rules, policy.Stats,
	} {
		check(t, fmt.Sprintf("see the owner's %s", what), want{
			anonymous: false, stranger: false, friend: false, recipient: false, owner: true,
			blocked: false, blocking: false, former: false,
		}, func(v viewer) bool {
			return policy.SeePrivate(relation(v), what)
		})
	}
}

func TestTheCombinedFriendsFeedIsTheOwnersOnPaid(t *testing.T) {
	check(t, "see the combined feed, paid", want{
		anonymous: false, stranger: false, friend: false, recipient: false, owner: true,
		blocked: false, blocking: false, former: false,
	}, func(v viewer) bool {
		return policy.SeeCombinedFeed(relation(v), paid)
	})
	check(t, "see the combined feed, free", want{
		anonymous: false, stranger: false, friend: false, recipient: false, owner: false,
		blocked: false, blocking: false, former: false,
	}, func(v viewer) bool {
		return policy.SeeCombinedFeed(relation(v), free)
	})

	// What is in it: every recommendation of a friend the person may see.
	// Here the viewer reads a friend's (the owner's) recommendations.
	check(t, "a friend's public recommendation in the feed", want{
		anonymous: false, stranger: false, friend: true, recipient: true, owner: false,
		blocked: false, blocking: false, former: false,
	}, func(v viewer) bool {
		return policy.InFriendsFeed(relation(v), recommendation(v, true))
	})
	check(t, "a friend's recipients-only recommendation in the feed", want{
		anonymous: false, stranger: false, friend: false, recipient: true, owner: false,
		blocked: false, blocking: false, former: false,
	}, func(v viewer) bool {
		return policy.InFriendsFeed(relation(v), recommendation(v, false))
	})
}

func TestAnItemReachedThroughARecommendationOpensForWhoeverMaySeeIt(t *testing.T) {
	// Signed out, the public page links to the original article instead.
	check(t, "open the item of a public recommendation", want{
		anonymous: false, stranger: true, friend: true, recipient: true, owner: true,
		blocked: false, blocking: false, former: true,
	}, func(v viewer) bool {
		return policy.CanOpenRecommendedItem(relation(v), recommendation(v, true))
	})
	check(t, "open the item of a recipients-only recommendation", want{
		anonymous: false, stranger: false, friend: false, recipient: true, owner: true,
		blocked: false, blocking: false, former: true,
	}, func(v viewer) bool {
		return policy.CanOpenRecommendedItem(relation(v), recommendation(v, false))
	})
}

func TestBlockingHidesBothPeopleFromEachOther(t *testing.T) {
	check(t, "find the owner in the handle search", want{
		anonymous: false, stranger: true, friend: true, recipient: true, owner: false,
		blocked: false, blocking: false, former: true,
	}, func(v viewer) bool {
		return policy.FindInSearch(relation(v))
	})
	check(t, "see a friend request between them", want{
		anonymous: false, stranger: true, friend: true, recipient: true, owner: false,
		blocked: false, blocking: false, former: true,
	}, func(v viewer) bool {
		return policy.SeeRequest(relation(v))
	})
	check(t, "see a comment by the other one", want{
		anonymous: false, stranger: true, friend: true, recipient: true, owner: true,
		blocked: false, blocking: false, former: true,
	}, func(v viewer) bool {
		return policy.SeeCommentBy(relation(v))
	})
	check(t, "send a recommendation to the other one", want{
		anonymous: false, stranger: false, friend: true, recipient: true, owner: false,
		blocked: false, blocking: false, former: false,
	}, func(v viewer) bool {
		return policy.RecommendTo(relation(v))
	})
}

func TestFriendRequests(t *testing.T) {
	expected := map[viewer]policy.RequestOutcome{
		anonymous: policy.RequestRefused,
		stranger:  policy.RequestSent,
		friend:    policy.RequestNotNeeded,
		recipient: policy.RequestNotNeeded,
		owner:     policy.RequestRefused,
		// The owner blocked them: dropped, and they are not told.
		blocked: policy.RequestDropped,
		// They blocked the owner: they unblock first.
		blocking: policy.RequestRefused,
		former:   policy.RequestSent,
	}
	for _, v := range everyone {
		if got := policy.FriendRequest(relation(v)); got != expected[v] {
			t.Errorf("a friend request from the %s to the owner: got %v, want %v", v, got, expected[v])
		}
	}
}

func TestAfterUnfriendingTheInboxStaysButTheCommentsGo(t *testing.T) {
	r := relation(former)
	for _, public := range []bool{true, false} {
		rec := recommendation(former, public)
		if !policy.SeeRecommendation(r, rec) || !policy.InInbox(r, rec) {
			t.Errorf("public %v: the former friend lost a recommendation from their inbox", public)
		}
		if policy.ReadComments(r, rec) || policy.WriteComment(r, rec) {
			t.Errorf("public %v: the former friend still reads or writes comments", public)
		}
	}
}

func TestDeletingComments(t *testing.T) {
	const author, recommender, other = 2, 1, 3
	cases := []struct {
		viewer int64
		want   bool
	}{
		{author, true},
		{recommender, true},
		{other, false},
		{0, false},
	}
	for _, c := range cases {
		if got := policy.DeleteComment(c.viewer, author, recommender); got != c.want {
			t.Errorf("viewer %d deletes a comment by %d on %d's recommendation: got %v, want %v",
				c.viewer, author, recommender, got, c.want)
		}
	}
}

func TestReports(t *testing.T) {
	check(t, "report the note of a public recommendation", want{
		anonymous: true, stranger: true, friend: true, recipient: true, owner: false,
		blocked: false, blocking: false, former: true,
	}, func(v viewer) bool {
		return policy.ReportNote(relation(v), recommendation(v, true))
	})
	check(t, "report a comment on a public recommendation", want{
		anonymous: false, stranger: false, friend: true, recipient: true, owner: true,
		blocked: false, blocking: false, former: false,
	}, func(v viewer) bool {
		return policy.ReportComment(relation(v), recommendation(v, true))
	})
}

func TestInvites(t *testing.T) {
	check(t, "use the owner's invite link", want{
		anonymous: true, stranger: true, friend: true, recipient: true, owner: false,
		blocked: false, blocking: false, former: true,
	}, func(v viewer) bool {
		return policy.UseInvite(relation(v))
	})
	// An email invite from the viewer to the address of the owner's account
	// (the store's DeliverByEmail decides the rest, never a friendship).
	check(t, "deliver an email invite to the owner's account", want{
		anonymous: false, stranger: true, friend: true, recipient: true, owner: false,
		blocked: false, blocking: false, former: true,
	}, func(v viewer) bool {
		return policy.DeliverByEmail(relation(v))
	})
}

func TestOwnSocialScreensAndTheSearch(t *testing.T) {
	check(t, "open the owner's Friends page, requests, invite links and blocks", want{
		anonymous: false, stranger: false, friend: false, recipient: false, owner: true,
		blocked: false, blocking: false, former: false,
	}, func(v viewer) bool {
		return policy.OwnSocial(relation(v))
	})
	check(t, "search handles", want{
		anonymous: false, stranger: true, friend: true, recipient: true, owner: true,
		blocked: true, blocking: true, former: true,
	}, func(v viewer) bool {
		return policy.Search(relation(v).Viewer)
	})
}
