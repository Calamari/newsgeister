package policy

import "app/internal/domain"

// Relation is what the viewer is to the owner of what they look at, as the
// web layer loaded it: who they are, whether they are friends now, and
// whether either blocked the other. Viewer 0 is someone signed out.
type Relation struct {
	Viewer int64
	Owner  int64
	// Friends: both directed edges are accepted.
	Friends bool
	// Blocking: the viewer blocked the owner. BlockedBy: the owner blocked
	// the viewer.
	Blocking  bool
	BlockedBy bool
}

// Anonymous reports whether the viewer is signed out.
func (r Relation) Anonymous() bool { return r.Viewer == 0 }

// Self reports whether the viewer is the owner.
func (r Relation) Self() bool { return r.Viewer != 0 && r.Viewer == r.Owner }

// Hidden reports whether a block, either way, hides the two from each
// other. Signed out, nobody is hidden: a block is between two accounts.
func (r Relation) Hidden() bool {
	return !r.Anonymous() && !r.Self() && (r.Blocking || r.BlockedBy)
}

// Recommendation is what the policy needs of a recommendation besides its
// owner (in the Relation): whether it is public, and whether the viewer is
// one of its recipients.
type Recommendation struct {
	Public    bool
	Recipient bool
}

// RecommendationPublic is whether a new recommendation is public: always
// without the recipients-only entitlement (the free plan); with it, as the
// person chose.
func RecommendationPublic(e domain.Entitlements, wantPublic bool) bool {
	return !e.RecipientsOnly || wantPublic
}

// SeeRecommendation decides whether the viewer may see a recommendation:
// its owner always, anyone a public one, its recipients a recipients-only
// one, and nobody across a block. A recipient keeps it after unfriending.
func SeeRecommendation(r Relation, rec Recommendation) bool {
	switch {
	case r.Self():
		return true
	case r.Hidden():
		return false
	case rec.Public:
		return true
	default:
		return !r.Anonymous() && rec.Recipient
	}
}

// SeeStoryDetails decides whether the viewer sees the generated summary of
// the recommended story and the rest of the tile. The public surface for
// signed-out visitors and strangers stays minimal (title, source, date,
// link, note, signals); friends, recipients and the owner see the summary.
func SeeStoryDetails(r Relation, rec Recommendation) bool {
	if !SeeRecommendation(r, rec) || r.Anonymous() {
		return false
	}

	return r.Self() || r.Friends || rec.Recipient
}

// InInbox decides whether a recommendation is in the viewer's "Recommended
// to you": sent to them and not hidden by a block. It stays after the two
// stop being friends.
func InInbox(r Relation, rec Recommendation) bool {
	return rec.Recipient && !r.Self() && !r.Anonymous() && SeeRecommendation(r, rec)
}

// InFriendsFeed decides whether a recommendation of the owner belongs in the
// viewer's combined friends' feed: the owner is a friend now, and the viewer
// may see it.
func InFriendsFeed(r Relation, rec Recommendation) bool {
	return r.Friends && !r.Self() && SeeRecommendation(r, rec)
}

// SeeCombinedFeed decides whether the viewer may open the combined feed of
// the owner's friends' recommendations: only the owner, and only with the
// friends' feed entitlement (the paid plan).
func SeeCombinedFeed(r Relation, e domain.Entitlements) bool {
	return r.Self() && e.FriendsFeed
}

// SeePublicPage decides whether the viewer may open the owner's page of
// recommendations, /@handle/recommends: anyone, since signed out anyone
// can. Across a block a signed-in viewer gets what someone signed out gets
// (PublicView): a 404 would only tell them about the block.
func SeePublicPage(Relation) bool {
	return true
}

// PublicView is the relation the public page (and a report from it) is
// shown with: across a block, the viewer's as if signed out, so they get the
// public recommendations, without comments or summaries; otherwise theirs.
func PublicView(r Relation) Relation {
	if r.Hidden() {
		return Relation{Owner: r.Owner}
	}

	return r
}

// ReadComments decides whether the viewer reads the comments on a
// recommendation: the owner, and on a public recommendation all the owner's
// current friends, on a recipients-only one the recipients who are still
// friends. Never signed out, never across a block.
func ReadComments(r Relation, rec Recommendation) bool {
	switch {
	case r.Self():
		return true
	case r.Anonymous(), r.Hidden(), !r.Friends:
		return false
	case rec.Public:
		return true
	default:
		return rec.Recipient
	}
}

// WriteComment decides whether the viewer may comment: whoever may read the
// comments.
func WriteComment(r Relation, rec Recommendation) bool {
	return ReadComments(r, rec)
}

// SeeCommentBy decides whether the viewer sees a comment by the owner (here
// the commenter): hidden across a block either way, and only to someone
// signed in, since comments never show signed out.
func SeeCommentBy(r Relation) bool {
	return !r.Anonymous() && !r.Hidden()
}

// DeleteComment decides whether the viewer may delete a comment by author on
// a recommendation by recommender: their own, or any on their own
// recommendation.
func DeleteComment(viewer, author, recommender int64) bool {
	return viewer != 0 && (viewer == author || viewer == recommender)
}

// Private is something of a person's that only they see.
type Private string

const (
	Sources Private = "sources"
	Reads   Private = "reads"
	Likes   Private = "likes"
	Votes   Private = "votes"
	Rules   Private = "rules"
	Stats   Private = "stats"
)

// SeePrivate decides whether the viewer may see the owner's private data:
// sources, reads, likes, votes, rules and stats are the owner's only, for
// friends too (ADR 0006).
func SeePrivate(r Relation, _ Private) bool {
	return r.Self()
}

// CanOpenRecommendedItem decides whether the viewer may open, in the app,
// the item of a recommendation they reach it through, even without a
// subscription to its source: whoever may see the recommendation, signed
// in. Opening includes what the app lets anyone do with an item they see:
// vote on it, save it, ask the agent about it, recommend it on. A stranger
// may do all that with the item of a public recommendation; it touches
// only their own stream. Signed out, the public page links to the original
// article instead. Someone the owner blocked may do with a public one what
// any stranger may: their page shows it to them as to a stranger, and a
// refusal would tell them about the block. It reaches only their own
// stream, never the owner.
func CanOpenRecommendedItem(r Relation, rec Recommendation) bool {
	if r.BlockedBy && !r.Blocking && rec.Public {
		return !r.Anonymous()
	}

	return !r.Anonymous() && SeeRecommendation(r, rec)
}

// FindInSearch decides whether the handle search shows the owner to the
// viewer: not themselves, not across a block.
func FindInSearch(r Relation) bool {
	return !r.Anonymous() && !r.Self() && !r.Hidden()
}

// SeeRequest decides whether a friend request between the two shows to the
// viewer (in either list): not across a block.
func SeeRequest(r Relation) bool {
	return !r.Anonymous() && !r.Self() && !r.Hidden()
}

// RecommendTo decides whether the viewer may send a recommendation to the
// owner (here the recipient) in the app: only to a friend, never across a
// block.
func RecommendTo(r Relation) bool {
	return !r.Anonymous() && !r.Self() && !r.Hidden() && r.Friends
}

// RequestOutcome is what becomes of a friend request.
type RequestOutcome int

const (
	// RequestRefused: not possible (oneself, signed out, or a person the
	// sender blocked: they unblock first). The sender is told.
	RequestRefused RequestOutcome = iota
	// RequestDropped: the recipient blocked the sender. It is stored as if
	// declined, so the sender sees "requested" and is not told.
	RequestDropped
	// RequestSent: it goes to the recipient (or makes them friends when the
	// recipient had asked first).
	RequestSent
	// RequestNotNeeded: they are friends already.
	RequestNotNeeded
)

func (o RequestOutcome) String() string {
	return [...]string{"refused", "dropped", "sent", "not needed"}[o]
}

// FriendRequest decides what becomes of a friend request from the viewer to
// the owner.
func FriendRequest(r Relation) RequestOutcome {
	switch {
	case r.Anonymous(), r.Self(), r.Blocking:
		return RequestRefused
	case r.BlockedBy:
		return RequestDropped
	case r.Friends:
		return RequestNotNeeded
	default:
		return RequestSent
	}
}

// ReportNote decides whether the viewer may report the note of a
// recommendation: whoever sees it, signed out too, except its owner.
func ReportNote(r Relation, rec Recommendation) bool {
	return !r.Self() && SeeRecommendation(r, rec)
}

// ReportComment decides whether the viewer may report a comment on a
// recommendation: whoever reads its comments.
func ReportComment(r Relation, rec Recommendation) bool {
	return ReadComments(r, rec)
}

// DeliverByEmail decides whether an email invite from the viewer may reach
// the account that has the address at all: not oneself, and nothing across
// a block. What it does there (never a friendship) is the store's
// DeliverByEmail.
func DeliverByEmail(r Relation) bool {
	return !r.Anonymous() && !r.Self() && !r.Hidden()
}

// UseInvite decides whether the viewer may use an invite of the owner (the
// inviter): anyone signed out, to sign up; signed in, not their own invite
// and not across a block (which then reads as an expired invite).
func UseInvite(r Relation) bool {
	return !r.Self() && !r.Hidden()
}

// OwnSocial decides whether the viewer may open a social screen that is the
// owner's own: the Friends page with their inbox, requests, invite links
// and blocked list. Only the owner.
func OwnSocial(r Relation) bool {
	return r.Self()
}

// Search decides whether the viewer may search handles at all: signed in
// only, so the search can't list who has an account to anyone.
func Search(viewer int64) bool {
	return viewer != 0
}
