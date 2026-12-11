package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"app/internal/policy"
)

// Connection statuses (connections.status). Friends are two accepted edges.
const (
	ConnectionPending  = "pending"
	ConnectionAccepted = "accepted"
	ConnectionDeclined = "declined"
	ConnectionBlocked  = "blocked"
)

// friendsOf is a subquery of the ids of the person in column or parameter
// who's friends: both edges of kind friend accepted.
func friendsOf(who string) string {
	return `(select fa.to_user_id from connections fa
		join connections fb on fb.from_user_id = fa.to_user_id and fb.to_user_id = fa.from_user_id
			and fb.kind = 'friend' and fb.status = 'accepted'
		where fa.from_user_id = ` + who + ` and fa.kind = 'friend' and fa.status = 'accepted')`
}

// areFriends is the condition that a and b are friends.
func areFriends(a, b string) string {
	return `exists (select from connections fa
		join connections fb on fb.from_user_id = fa.to_user_id and fb.to_user_id = fa.from_user_id
			and fb.kind = 'friend' and fb.status = 'accepted'
		where fa.from_user_id = ` + a + ` and fa.to_user_id = ` + b + ` and fa.kind = 'friend' and fa.status = 'accepted')`
}

// hasBlocked is the condition that a blocked b.
func hasBlocked(a, b string) string {
	return `exists (select from connections bl where bl.from_user_id = ` + a + ` and bl.to_user_id = ` + b + ` and bl.status = 'blocked')`
}

// eitherBlocked is the condition that a and b are hidden from each other.
func eitherBlocked(a, b string) string {
	return `(` + hasBlocked(a, b) + ` or ` + hasBlocked(b, a) + `)`
}

// relationColumns selects, for viewer v and owner o, the columns that
// scanRelation reads: friends, v blocked o, o blocked v.
func relationColumns(v, o string) string {
	return areFriends(v, o) + `, ` + hasBlocked(v, o) + `, ` + hasBlocked(o, v)
}

// Relations loads what the viewer is to each of the others: friends, and
// whether either blocked the other.
func (s *Store) Relations(ctx context.Context, viewer int64, others []int64) (map[int64]policy.Relation, error) {
	relations := make(map[int64]policy.Relation, len(others))
	if viewer == 0 {
		for _, o := range others {
			relations[o] = policy.Relation{Owner: o}
		}
		return relations, nil
	}
	rows, err := s.db(ctx).QueryContext(ctx, `
		select o.id, `+relationColumns("$1", "o.id")+`
		from unnest($2::bigint[]) as o(id)`, viewer, others)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		r := policy.Relation{Viewer: viewer}
		if err := rows.Scan(&r.Owner, &r.Friends, &r.Blocking, &r.BlockedBy); err != nil {
			return nil, err
		}
		relations[r.Owner] = r
	}

	return relations, rows.Err()
}

// Relation loads what the viewer is to one other person.
func (s *Store) Relation(ctx context.Context, viewer, other int64) (policy.Relation, error) {
	relations, err := s.Relations(ctx, viewer, []int64{other})

	return relations[other], err
}

// edge is a directed connection as the store reads it: its status ("" when
// there is none) and whether it is hidden from its sender.
type edge struct {
	status string
	hidden bool
}

// edge returns the edge from a to b.
func (s *Store) edge(ctx context.Context, from, to int64) (edge, error) {
	var e edge
	err := s.db(ctx).QueryRowContext(ctx, `
		select status, hidden_from_sender from connections where from_user_id = $1 and to_user_id = $2 and kind = 'friend'`,
		from, to).Scan(&e.status, &e.hidden)
	if isNoRows(err) {
		return edge{}, nil
	}

	return e, err
}

func (s *Store) setEdge(ctx context.Context, from, to int64, status string) error {
	now := s.now(ctx)
	var accepted any
	if status == ConnectionAccepted {
		accepted = now
	}
	_, err := s.exec(ctx, `
		insert into connections (from_user_id, to_user_id, kind, status, created_at, updated_at, accepted_at)
		values ($1, $2, 'friend', $3, $4, $4, $5)
		on conflict (from_user_id, to_user_id, kind) do update
			set status = excluded.status, updated_at = excluded.updated_at, accepted_at = excluded.accepted_at,
				hidden_from_sender = connections.hidden_from_sender and excluded.status in ('pending', 'declined')`,
		from, to, status, now, accepted)

	return err
}

// showToSender makes a hidden request of from's visible to them again, as
// if they had just sent it: its dates become now, so nothing about it tells
// when (or whether) an email invite made it.
func (s *Store) showToSender(ctx context.Context, from, to int64) error {
	_, err := s.exec(ctx, `
		update connections set hidden_from_sender = false, created_at = $3, updated_at = $3
		where from_user_id = $1 and to_user_id = $2 and kind = 'friend' and hidden_from_sender`, from, to, s.now(ctx))

	return err
}

func (s *Store) deleteEdge(ctx context.Context, from, to int64, statuses ...string) (bool, error) {
	n, err := s.exec(ctx, `
		delete from connections where from_user_id = $1 and to_user_id = $2 and kind = 'friend' and status = any($3::text[])`,
		from, to, statuses)

	return n > 0, err
}

// LockPair makes concurrent changes to the connections between a and b take
// turns until the transaction ends.
func (s *Store) LockPair(ctx context.Context, a, b int64) error {
	return s.Lock(ctx, fmt.Sprintf("connections:%d:%d", min(a, b), max(a, b)), 0)
}

// Request is what a friend request did.
type Request int

const (
	// RequestNothing: a request was waiting already (or declined, which
	// looks the same to the sender).
	RequestNothing Request = iota
	// RequestWaiting: the request waits for the recipient (or waits again,
	// as far as the sender can tell).
	RequestWaiting
	// RequestFriends: the recipient had asked first, so they are friends now.
	RequestFriends
	// RequestStoredDeclined: the recipient blocked the sender; the request
	// is kept as declined, so the sender sees "requested" and nothing more.
	RequestStoredDeclined
)

// RequestFriend applies a friend request by handle from one person to
// another whose outcome the policy decided (policy.FriendRequest): sent or
// dropped. Call it in a transaction after LockPair.
//
// What the sender sees afterwards is the same whatever was between the two
// before, as far as the sender couldn't see it: a request an email invite
// made, or one they took back after it was declined, shows again dated now
// and doesn't reach the recipient a second time.
func (s *Store) RequestFriend(ctx context.Context, from, to int64, outcome policy.RequestOutcome) (Request, error) {
	mine, err := s.edge(ctx, from, to)
	if err != nil {
		return RequestNothing, err
	}
	switch outcome {
	case policy.RequestDropped:
		if mine.status != "" {
			return RequestNothing, s.showToSender(ctx, from, to)
		}
		return RequestStoredDeclined, s.setEdge(ctx, from, to, ConnectionDeclined)
	case policy.RequestSent:
	default:
		return RequestNothing, nil
	}

	theirs, err := s.edge(ctx, to, from)
	if err != nil {
		return RequestNothing, err
	}
	// They asked first (a request of theirs that I declined counts: they
	// asked): friends at once. A request of theirs they can't see (an email
	// invite made it, or they took it back) doesn't count, since they would
	// see a friend appear without having asked.
	if (theirs.status == ConnectionPending || theirs.status == ConnectionDeclined) && !theirs.hidden {
		if err := s.setEdge(ctx, to, from, ConnectionAccepted); err != nil {
			return RequestNothing, err
		}
		return RequestFriends, s.setEdge(ctx, from, to, ConnectionAccepted)
	}
	if mine.status != "" {
		if !mine.hidden {
			return RequestNothing, nil
		}
		return RequestWaiting, s.showToSender(ctx, from, to)
	}

	return RequestWaiting, s.setEdge(ctx, from, to, ConnectionPending)
}

// Delivery is what an email invite to an address with an account may do
// between the sender and the account.
type Delivery int

const (
	// DeliverNothing: the account declined the sender's request.
	DeliverNothing Delivery = iota
	// DeliverInbox: the recommendation goes to the inbox; nothing changes
	// between the two (friends already, or a request either way).
	DeliverInbox
	// DeliverRequest: a request from the sender that the sender can't see,
	// and the recommendation in the inbox.
	DeliverRequest
)

// DeliverByEmail decides and applies what an email invite from one person
// to another's address does to their connections (blocks and friendship are
// the caller's policy check): with no edge either way, a request from the
// sender that the sender can't see; otherwise nothing changes, and a
// declined request of the sender's stops the delivery. It never makes
// friends. Call it in a transaction after LockPair.
func (s *Store) DeliverByEmail(ctx context.Context, from, to int64) (Delivery, error) {
	mine, err := s.edge(ctx, from, to)
	if err != nil {
		return DeliverNothing, err
	}
	theirs, err := s.edge(ctx, to, from)
	if err != nil {
		return DeliverNothing, err
	}
	switch {
	case mine.status == ConnectionDeclined || mine.status == ConnectionBlocked || theirs.status == ConnectionBlocked:
		return DeliverNothing, nil
	case mine.status != "" || theirs.status != "":
		return DeliverInbox, nil
	}
	if _, err := s.exec(ctx, `
		insert into connections (from_user_id, to_user_id, kind, status, created_at, updated_at, hidden_from_sender)
		values ($1, $2, 'friend', 'pending', $3, $3, true)`, from, to, s.now(ctx)); err != nil {
		return DeliverNothing, err
	}

	return DeliverRequest, nil
}

// AcceptRequest makes the two friends if from's request to me is waiting.
func (s *Store) AcceptRequest(ctx context.Context, me, from int64) (bool, error) {
	theirs, err := s.edge(ctx, from, me)
	if err != nil || theirs.status != ConnectionPending {
		return false, err
	}
	if err := s.setEdge(ctx, from, me, ConnectionAccepted); err != nil {
		return false, err
	}

	return true, s.setEdge(ctx, me, from, ConnectionAccepted)
}

// MakeFriends makes the two friends whatever their edges said, unless one
// blocked the other (an invite link that was accepted).
func (s *Store) MakeFriends(ctx context.Context, a, b int64) (bool, error) {
	for _, pair := range [][2]int64{{a, b}, {b, a}} {
		e, err := s.edge(ctx, pair[0], pair[1])
		if err != nil || e.status == ConnectionBlocked {
			return false, err
		}
	}
	if err := s.setEdge(ctx, a, b, ConnectionAccepted); err != nil {
		return false, err
	}

	return true, s.setEdge(ctx, b, a, ConnectionAccepted)
}

// DeclineRequest declines from's waiting request to me. The sender's edge
// stays, as declined, so the sender keeps seeing "requested".
func (s *Store) DeclineRequest(ctx context.Context, me, from int64) (bool, error) {
	n, err := s.exec(ctx, `
		update connections set status = 'declined', updated_at = $3
		where from_user_id = $1 and to_user_id = $2 and kind = 'friend' and status = 'pending'`, from, me, s.now(ctx))

	return n > 0, err
}

// CancelRequest takes back my request to another person, as far as I can
// see it: a waiting one goes; a declined one stays declined (so asking again
// doesn't reach them) and is hidden from me. Requests I can't see are left
// alone, so taking back answers as if there were none.
func (s *Store) CancelRequest(ctx context.Context, me, to int64) (bool, error) {
	hidden, err := s.exec(ctx, `
		update connections set hidden_from_sender = true, updated_at = $3
		where from_user_id = $1 and to_user_id = $2 and kind = 'friend' and status = 'declined' and not hidden_from_sender`,
		me, to, s.now(ctx))
	if err != nil {
		return false, err
	}
	deleted, err := s.exec(ctx, `
		delete from connections
		where from_user_id = $1 and to_user_id = $2 and kind = 'friend' and status = 'pending' and not hidden_from_sender`, me, to)

	return hidden+deleted > 0, err
}

// Unfriend ends a friendship: both edges go.
func (s *Store) Unfriend(ctx context.Context, me, other int64) (bool, error) {
	if _, err := s.deleteEdge(ctx, other, me, ConnectionAccepted); err != nil {
		return false, err
	}

	return s.deleteEdge(ctx, me, other, ConnectionAccepted)
}

// Block blocks another person: my edge becomes blocked, theirs goes (the
// friendship and any request either way end).
func (s *Store) Block(ctx context.Context, me, other int64) error {
	if _, err := s.deleteEdge(ctx, other, me, ConnectionPending, ConnectionAccepted, ConnectionDeclined); err != nil {
		return err
	}

	return s.setEdge(ctx, me, other, ConnectionBlocked)
}

// Unblock removes my block of another person. Nothing comes back: the
// friendship and requests ended with the block.
func (s *Store) Unblock(ctx context.Context, me, other int64) (bool, error) {
	return s.deleteEdge(ctx, me, other, ConnectionBlocked)
}

// Person is another account as social screens show it: the handle only.
type Person struct {
	ID     int64     `json:"id"`
	Handle string    `json:"handle"`
	Since  time.Time `json:"since"`
}

func (s *Store) people(ctx context.Context, query string, args ...any) ([]Person, error) {
	rows, err := s.db(ctx).QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	people := []Person{}
	for rows.Next() {
		var p Person
		if err := rows.Scan(&p.ID, &p.Handle, &p.Since); err != nil {
			return nil, err
		}
		p.Since = p.Since.UTC()
		people = append(people, p)
	}

	return people, rows.Err()
}

// IncomingRequests are the requests waiting for me, newest first, without
// people hidden by a block.
func (s *Store) IncomingRequests(ctx context.Context, me int64, limit int) ([]Person, error) {
	return s.people(ctx, `
		select u.id, u.handle::text, c.created_at from connections c join users u on u.id = c.from_user_id
		where c.to_user_id = $1 and c.kind = 'friend' and c.status = 'pending'
			and not `+eitherBlocked("$1", "u.id")+`
		order by c.created_at desc, u.id desc limit $2`, me, limit)
}

// SentRequests are my requests that wait (or were declined, which looks the
// same to me), newest first, without those hidden from me (made by an email
// invite, or taken back after a decline).
func (s *Store) SentRequests(ctx context.Context, me int64, limit int) ([]Person, error) {
	return s.people(ctx, `
		select u.id, u.handle::text, c.created_at from connections c join users u on u.id = c.to_user_id
		where c.from_user_id = $1 and c.kind = 'friend' and c.status in ('pending', 'declined') and not c.hidden_from_sender
			and not `+hasBlocked("$1", "u.id")+`
		order by c.created_at desc, u.id desc limit $2`, me, limit)
}

// Blocked are the people I blocked, last blocked first.
func (s *Store) Blocked(ctx context.Context, me int64) ([]Person, error) {
	return s.people(ctx, `
		select u.id, u.handle::text, c.updated_at from connections c join users u on u.id = c.to_user_id
		where c.from_user_id = $1 and c.status = 'blocked'
		order by c.updated_at desc, u.id desc`, me)
}

// FriendIDs are the ids of my friends.
func (s *Store) FriendIDs(ctx context.Context, me int64) ([]int64, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `select id from `+friendsOf("$1")+` as f(id) order by id`, me)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}

	return ids, rows.Err()
}

// Friend is a friend as their card shows them: what of theirs I may see.
type Friend struct {
	ID              int64      `json:"id"`
	Handle          string     `json:"handle"`
	Recommendations int        `json:"recommendations"`
	LatestTitle     string     `json:"latestTitle"`
	LatestAt        *time.Time `json:"latestAt"`
}

// Friends are my friends, most recently recommending first (those who never
// did by handle), with the count of their recommendations I may see and
// the latest one's title. total counts them all.
func (s *Store) Friends(ctx context.Context, me int64, limit, offset int) (friends []Friend, total int, err error) {
	if err := s.db(ctx).QueryRowContext(ctx, `select count(*) from `+friendsOf("$1")+` as f(id)`, me).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db(ctx).QueryContext(ctx, `
		with f as (select id from `+friendsOf("$1")+` as f(id))
		select u.id, u.handle::text, latest.title, latest.created_at
		from f join users u on u.id = f.id
		left join lateral (
			select coalesce(i.title, '') as title, r.created_at from recommendations r join items i on i.id = r.item_id
			where r.from_user_id = f.id and `+mayReadRecommendation("$1")+`
			order by r.created_at desc, r.id desc limit 1
		) latest on true
		order by latest.created_at desc nulls last, u.handle limit $2 offset $3`, me, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	friends = []Friend{}
	ids := []int64{}
	for rows.Next() {
		var f Friend
		var title *string
		if err := rows.Scan(&f.ID, &f.Handle, &title, &f.LatestAt); err != nil {
			return nil, 0, err
		}
		if title != nil {
			f.LatestTitle = *title
		}
		if f.LatestAt != nil {
			at := f.LatestAt.UTC()
			f.LatestAt = &at
		}
		friends = append(friends, f)
		ids = append(ids, f.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	counts, err := s.VisibleRecommendationCounts(ctx, me, ids)
	if err != nil {
		return nil, 0, err
	}
	for i := range friends {
		friends[i].Recommendations = counts[friends[i].ID]
	}

	return friends, total, nil
}

// SearchResult is a handle the search found, with the count of their public
// recommendations and nothing else.
type SearchResult struct {
	ID     int64  `json:"-"`
	Handle string `json:"handle"`
	Public int    `json:"publicRecommendations"`
	// Relation is what the searcher is to them, for the policy.
	Relation policy.Relation `json:"-"`
	// State is my side of a friendship with them: friends, requested (by
	// me), asked (they asked me) or "".
	State string `json:"state"`
}

// SearchHandles finds the handles that start with prefix (normalized and at
// least domain.HandleSearchMin long), without me and without people hidden
// from me by a block, in handle order.
func (s *Store) SearchHandles(ctx context.Context, me int64, prefix string, limit int) ([]SearchResult, error) {
	escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(prefix)
	rows, err := s.db(ctx).QueryContext(ctx, `
		select u.id, u.handle::text,
			(select count(*) from recommendations r where r.from_user_id = u.id and r.public),
			`+relationColumns("$1", "u.id")+`,
			coalesce((select status from connections where from_user_id = $1 and to_user_id = u.id and kind = 'friend'
				and not hidden_from_sender), ''),
			coalesce((select status from connections where from_user_id = u.id and to_user_id = $1 and kind = 'friend'), '')
		from users u
		where u.handle::text like $2 || '%' and u.id <> $1 and u.email_verified_at is not null
			and not `+eitherBlocked("$1", "u.id")+`
		order by u.handle::text limit $3`, me, escaped, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	results := []SearchResult{}
	for rows.Next() {
		var r SearchResult
		var mine, theirs string
		r.Relation.Viewer = me
		if err := rows.Scan(&r.ID, &r.Handle, &r.Public, &r.Relation.Friends, &r.Relation.Blocking, &r.Relation.BlockedBy,
			&mine, &theirs); err != nil {
			return nil, err
		}
		r.Relation.Owner = r.ID
		r.State = friendState(r.Relation.Friends, mine, theirs)
		results = append(results, r)
	}

	return results, rows.Err()
}

func friendState(friends bool, mine, theirs string) string {
	switch {
	case friends:
		return "friends"
	case mine == ConnectionPending || mine == ConnectionDeclined:
		return "requested"
	case theirs == ConnectionPending:
		return "asked"
	}

	return ""
}

// UserIDByHandle returns the id of the verified account with the handle.
func (s *Store) UserIDByHandle(ctx context.Context, handle string) (int64, bool, error) {
	var id int64
	err := s.db(ctx).QueryRowContext(ctx, `
		select id from users where handle = $1 and email_verified_at is not null`, handle).Scan(&id)
	if isNoRows(err) {
		return 0, false, nil
	}

	return id, err == nil, err
}

// FriendHandles are the handles of my friends, alphabetically, for the
// recommend dialog.
func (s *Store) FriendHandles(ctx context.Context, me int64) ([]string, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select u.handle::text from `+friendsOf("$1")+` as f(id) join users u on u.id = f.id order by u.handle::text`, me)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	handles := []string{}
	for rows.Next() {
		var h string
		if err := rows.Scan(&h); err != nil {
			return nil, err
		}
		handles = append(handles, h)
	}

	return handles, rows.Err()
}

// UserHandle returns the handle of the account.
func (s *Store) UserHandle(ctx context.Context, id int64) (string, error) {
	var handle string
	err := s.db(ctx).QueryRowContext(ctx, `select handle::text from users where id = $1`, id).Scan(&handle)

	return handle, err
}
