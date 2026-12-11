package stream

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/internal/rank"
	"app/internal/rules"
	"app/models"
	"app/services"
)

// SimulationWindow is how far back a proposed rule is tried.
const SimulationWindow = 7 * 24 * time.Hour

// Simulate tries rule next to the person's other rules the stream applies
// (leaving out the rule with id except, when it is one of them) over the
// stories published between since and until, ranking them as the stream
// does.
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
// source's labels), and the ranking with the person's rules is reused. It
// is safe for concurrent use.
type Simulator struct {
	mu           sync.Mutex
	user         *models.User
	since, until time.Time
	others       []rules.Rule
	// fetched are the rules the candidates were read for.
	fetched []rules.Rule
	base    *rank.Base
}

// NewSimulator loads the other rules the person's stream applies (all but
// the one with id except).
func NewSimulator(ctx context.Context, user *models.User, except int64, since, until time.Time) (*Simulator, error) {
	stored, err := services.From(ctx).Store.Rules(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	sim := &Simulator{user: user, since: since, until: until}
	for _, r := range stored {
		if r.Applies() && r.ID != except {
			sim.others = append(sim.others, r.Rule)
		}
	}

	return sim, nil
}

// Simulate counts what adding rule to the person's rules changes.
func (s *Simulator) Simulate(ctx context.Context, rule rules.Rule) (rank.Effect, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rule.Enabled = true
	if s.base == nil || !covers(rules.Compile(s.fetched), rules.Compile([]rules.Rule{rule})) {
		fetched := append(slices.Clip(s.others), rule)
		if s.base != nil {
			fetched = append(slices.Clip(s.fetched), rule)
		}
		if err := s.read(ctx, fetched); err != nil {
			return rank.Effect{}, err
		}
	}

	return s.base.Simulate(rule), nil
}

// read reads the candidates for the rules fetched and ranks them with the
// person's rules. The candidates leave out what the Settings filters drop,
// unless one of the rules always shows it.
func (s *Simulator) read(ctx context.Context, fetched []rules.Rule) error {
	candidates, err := Candidates(ctx, s.user, s.since, s.until, rules.Compile(fetched), false)
	if err != nil {
		return err
	}
	s.fetched = fetched
	s.base = rank.NewBase(candidates, rank.LimitsOf(s.user.StreamSettings()), rank.DefaultWeights, s.others, s.until)

	return nil
}

// covers reports whether candidates read for have bring everything the
// rules of want read.
func covers(have, want *rules.Set) bool {
	hc, hAll := have.ContentSources()
	wc, wAll := want.ContentSources()
	ha, hAny := have.AlwaysShowSources()
	wa, wAny := want.AlwaysShowSources()
	switch {
	case wAll && !hAll, !hAll && !subset(wc, hc):
		return false
	case wAny && !hAny, !hAny && !subset(wa, ha):
		return false
	case want.NeedsContent() && !have.NeedsContent(), want.NeedsText() && !have.NeedsText():
		return false
	}

	return subset(want.Labels(), have.Labels())
}

func subset[T comparable](a, b []T) bool {
	for _, v := range a {
		if !slices.Contains(b, v) {
			return false
		}
	}

	return true
}

// Simulations are shared for a short while (Stream.SimulationTTL): the
// candidates of the last 7 days take a few hundred milliseconds to read,
// and the agent's proposals for one story, its quick answers and the
// rules of its replies, try rules over the same stories. A shared
// simulator stays with the person's generation (Forget: their rules,
// settings and subscriptions) and the label generation; the stories it
// read are at most the TTL old.
var shared = struct {
	sync.Mutex
	m map[int64]*sharedSimulator
}{m: map[int64]*sharedSimulator{}}

type sharedSimulator struct {
	key     string
	expires time.Time
	ready   chan struct{}
	sim     *Simulator
	err     error
}

// SharedSimulator returns the person's shared simulator over the last 7
// days, waiting for one that is still reading, or makes one and shares it.
func SharedSimulator(ctx context.Context, user *models.User) (*Simulator, error) {
	ttl := services.From(ctx).Stream.SimulationTTL
	now := date.Now(ctx)
	if ttl <= 0 {
		return NewSimulator(ctx, user, 0, now.Add(-SimulationWindow), now)
	}
	key, err := cacheKey(ctx, user.ID, time.Time{})
	if err != nil {
		return nil, err
	}
	shared.Lock()
	entry := shared.m[user.ID]
	if entry == nil || entry.key != key || now.After(entry.expires) {
		entry = &sharedSimulator{key: key, expires: now.Add(ttl), ready: make(chan struct{})}
		shared.m[user.ID] = entry
		shared.Unlock()
		entry.sim, entry.err = NewSimulator(ctx, user, 0, now.Add(-SimulationWindow), now)
		close(entry.ready)
	} else {
		shared.Unlock()
	}
	select {
	case <-entry.ready:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if entry.err != nil {
		return NewSimulator(ctx, user, 0, now.Add(-SimulationWindow), now)
	}

	return entry.sim, nil
}

// WarmSimulator starts reading the person's stories of the last 7 days in
// the background, for the proposals about a story with the labels: the
// candidates bring every source's content and words, and those labels,
// so that the proposals for the story read nothing more. The agent page
// calls it when it opens for a story; a reply calls it as it starts, while
// the model thinks.
func WarmSimulator(ctx context.Context, user *models.User, labels []string) {
	// Inside a transaction (a test's) the background reads would queue
	// behind the request holding it, which may wait for this simulator.
	if services.From(ctx).Stream.SimulationTTL <= 0 || db.From(ctx).InTransaction() {
		return
	}
	ctx = context.WithoutCancel(ctx)
	go func() {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		sim, err := SharedSimulator(ctx, user)
		if err == nil {
			err = sim.warm(ctx, labels)
		}
		if err != nil {
			slog.WarnContext(ctx, "The simulation couldn't be warmed up.", "user", user.ID, "error", err)
		}
	}()
}

// warm reads the candidates for the person's rules and a rule reading
// everything a proposal about a story with labels reads, unless they are
// read already.
func (s *Simulator) warm(ctx context.Context, labels []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	reads := rules.Condition{Any: []rules.Condition{{Topic: "warm"}}}
	for _, l := range labels {
		reads.Any = append(reads.Any, rules.Condition{Label: l})
	}
	everything := rules.Rule{Version: 1, Name: "warm", Enabled: true, When: reads,
		Action: rules.Action{Type: rules.Downrank, Factor: 0.5}}
	if s.base != nil && covers(rules.Compile(s.fetched), rules.Compile([]rules.Rule{everything})) {
		return nil
	}

	return s.read(ctx, append(slices.Clip(s.others), everything))
}
