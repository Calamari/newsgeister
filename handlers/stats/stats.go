// Package stats is the Stats page: what arrived from the person's sources,
// what the stream showed, what they read and voted, per period. Only the
// person's own numbers; nothing about friends or anyone else.
package stats

import (
	"cmp"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/internal/rules"
	"app/internal/store"
	"app/internal/text"
	"app/legal"
	"app/models"
	"app/services"
)

// The periods: the last 7 or 30 days, today included, or all time.
const (
	Week  = "7d"
	Month = "30d"
	All   = "all"
)

type Filter struct {
	Period string `json:"period"`
}

func (f *Filter) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Period, rule.In("", Week, Month, All)))
}

// Totals are the period's numbers. Read counts opened stories.
type Totals struct {
	Arrived  int `json:"arrived"`
	Sources  int `json:"sources"`
	Shown    int `json:"shown"`
	Read     int `json:"read"`
	Voted    int `json:"voted"`
	Liked    int `json:"liked"`
	Disliked int `json:"disliked"`
	Saved    int `json:"saved"`
}

// Bar is a day or a week of the period: its first day and its numbers.
type Bar struct {
	Start   string `json:"start"`
	Arrived int    `json:"arrived"`
	Read    int    `json:"read"`
}

// Signal compares the average of a signal over the stories read with its
// average over all arrivals, among the scored ones.
type Signal struct {
	Signal    string `json:"signal"`
	Read      int    `json:"read"`
	Arrived   int    `json:"arrived"`
	ReadN     int64  `json:"readN"`
	ArrivedN  int64  `json:"arrivedN"`
	Available bool   `json:"available"`
}

// SourceRow is a source's line of the table.
type SourceRow struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Arrived  int    `json:"arrived"`
	Shown    int    `json:"shown"`
	Read     int    `json:"read"`
	Liked    int    `json:"liked"`
	Disliked int    `json:"disliked"`
}

// Lesson is a label the person's votes in the period lean on.
type Lesson struct {
	Label    string `json:"label"`
	Liked    int    `json:"liked"`
	Disliked int    `json:"disliked"`
}

// Taught is what the person's votes and rules taught the filter.
type Taught struct {
	More  []Lesson `json:"more"`
	Less  []Lesson `json:"less"`
	Rules []string `json:"rules"`
}

func Index(r *web.Request) *web.Response {
	filter, err := r.Query[Filter]()
	if err != nil {
		return web.Fail(err)
	}
	period := cmp.Or(filter.Period, Week)
	svc := services.From(r)
	user := models.CurrentUser(r)
	now := date.Now(r).UTC()
	today := now.Truncate(24 * time.Hour)

	var from time.Time
	switch period {
	case Week:
		from = today.AddDate(0, 0, -6)
	case Month:
		from = today.AddDate(0, 0, -29)
	default:
		if from, err = svc.Store.FirstStatsDay(r, user.ID); err != nil {
			return web.Fail(err)
		}
		if from.IsZero() || from.After(today) {
			from = today
		}
	}

	rows, err := periodRows(r, svc.Store, user.ID, from, today, now)
	if err != nil {
		return web.Fail(err)
	}
	savedSince := from
	if period == All {
		savedSince = time.Time{}
	}
	saved, err := svc.Store.SavedSince(r, user.ID, savedSince)
	if err != nil {
		return web.Fail(err)
	}
	taught, err := lessons(r, svc.Store, user.ID, from)
	if err != nil {
		return web.Fail(err)
	}

	var total store.StatsRow
	bySource := map[int64]*store.StatsRow{}
	byDay := map[time.Time]*store.StatsRow{}
	for _, row := range rows {
		total.Add(row)
		if bySource[row.SourceID] == nil {
			bySource[row.SourceID] = &store.StatsRow{SourceID: row.SourceID}
		}
		bySource[row.SourceID].Add(row)
		day := row.Day.UTC().Truncate(24 * time.Hour)
		if byDay[day] == nil {
			byDay[day] = &store.StatsRow{}
		}
		byDay[day].Add(row)
	}

	ids := make([]int64, 0, len(bySource))
	for id, s := range bySource {
		if s.Arrived > 0 {
			ids = append(ids, id)
		}
	}
	names, err := svc.Store.SourceNames(r, ids)
	if err != nil {
		return web.Fail(err)
	}
	sources := make([]SourceRow, 0, len(ids))
	for _, id := range ids {
		s := bySource[id]
		sources = append(sources, SourceRow{ID: id, Name: names[id], Arrived: s.Arrived, Shown: s.Shown,
			Read: s.Opened, Liked: s.Liked, Disliked: s.Disliked})
	}
	slices.SortFunc(sources, func(a, b SourceRow) int { return cmp.Or(b.Arrived-a.Arrived, cmp.Compare(a.Name, b.Name)) })

	return inertia.Render("Stats/Index", inertia.Props{
		"period": period,
		"from":   from.Format(time.DateOnly),
		"to":     today.Format(time.DateOnly),
		"totals": Totals{
			Arrived: total.Arrived, Sources: len(ids), Shown: total.Shown, Read: total.Opened,
			Voted: total.Liked + total.Disliked, Liked: total.Liked, Disliked: total.Disliked, Saved: saved,
		},
		"bars":       bars(byDay, from, today, period),
		"barUnit":    barUnit(from, today, period),
		"signals":    signals(total),
		"scored":     total.All.Scored,
		"readScored": total.Read.Scored,
		"sources":    sources,
		"taught":     taught,
	})
}

// periodRows are the rolled-up rows of the period's days the rollup has
// done, and live rows for the rest (today, and any day it hasn't reached).
func periodRows(r *web.Request, st *store.Store, userID int64, from, today, now time.Time) ([]store.StatsRow, error) {
	state, err := st.StatsRollupState(r)
	if err != nil {
		return nil, err
	}
	rolledUntil := state.RolledUntil
	if rolledUntil.After(today) {
		rolledUntil = today
	}
	var rows []store.StatsRow
	if rolledUntil.After(from) {
		if rows, err = st.RolledStats(r, userID, from, rolledUntil); err != nil {
			return nil, err
		}
	}
	liveFrom := from
	if rolledUntil.After(from) {
		liveFrom = rolledUntil
	}
	live, err := st.LiveStats(r, userID, liveFrom, now.Add(time.Second), services.From(r).Stream.Window)
	if err != nil {
		return nil, err
	}

	return append(rows, live...), nil
}

func barUnit(from, today time.Time, period string) string {
	switch {
	case period == Week:
		return "day"
	case today.Sub(from) > 26*7*24*time.Hour:
		return "month"
	default:
		return "week"
	}
}

// bars are the period's days (7 days), weeks or months, oldest first.
func bars(byDay map[time.Time]*store.StatsRow, from, today time.Time, period string) []Bar {
	unit := barUnit(from, today, period)
	start := func(d time.Time) time.Time {
		switch unit {
		case "week":
			return from.AddDate(0, 0, int(d.Sub(from).Hours()/24)/7*7)
		case "month":
			return time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC)
		}
		return d
	}
	var out []Bar
	index := map[time.Time]int{}
	for d := from; !d.After(today); d = d.AddDate(0, 0, 1) {
		s := start(d)
		i, ok := index[s]
		if !ok {
			i = len(out)
			index[s] = i
			out = append(out, Bar{Start: s.Format(time.DateOnly)})
		}
		if row := byDay[d]; row != nil {
			out[i].Arrived += row.Arrived
			out[i].Read += row.Opened
		}
	}

	return out
}

func signals(t store.StatsRow) []Signal {
	avg := func(sum, n int64) int {
		if n == 0 {
			return 0
		}
		return int((sum + n/2) / n)
	}
	row := func(signal string, readSum, readN, allSum, allN int64) Signal {
		return Signal{Signal: signal, Read: avg(readSum, readN), Arrived: avg(allSum, allN), ReadN: readN, ArrivedN: allN,
			Available: readN > 0 && allN > 0}
	}

	return []Signal{
		row(rules.Facts, t.Read.FactsSum, t.Read.FactsN, t.All.FactsSum, t.All.FactsN),
		row(rules.Hype, t.Read.HypeSum, t.Read.HypeN, t.All.HypeSum, t.All.HypeN),
		row(rules.AI, t.Read.AISum, t.Read.AIN, t.All.AISum, t.All.AIN),
	}
}

// lessons are the labels the person's votes lean on most, each way, and
// the rules they made in the period.
func lessons(r *web.Request, st *store.Store, userID int64, from time.Time) (Taught, error) {
	votes, err := st.VoteLabels(r, userID, from)
	if err != nil {
		return Taught{}, err
	}
	titles, err := st.LabelTitles(r, text.In(legal.Lang(r)).Code())
	if err != nil {
		return Taught{}, err
	}
	names := rules.Names{Labels: titles}
	taught := Taught{More: []Lesson{}, Less: []Lesson{}, Rules: []string{}}
	for _, v := range votes {
		l := Lesson{Label: names.Label(v.Label), Liked: v.Liked, Disliked: v.Disliked}
		switch {
		case v.Liked > v.Disliked:
			taught.More = append(taught.More, l)
		case v.Disliked > v.Liked:
			taught.Less = append(taught.Less, l)
		}
	}
	slices.SortFunc(taught.More, func(a, b Lesson) int { return cmp.Compare(b.Liked-b.Disliked, a.Liked-a.Disliked) })
	slices.SortFunc(taught.Less, func(a, b Lesson) int { return cmp.Compare(b.Disliked-b.Liked, a.Disliked-a.Liked) })
	taught.More, taught.Less = taught.More[:min(3, len(taught.More))], taught.Less[:min(3, len(taught.Less))]

	made, err := st.Rules(r, userID)
	if err != nil {
		return Taught{}, err
	}
	for _, m := range made {
		if !m.CreatedAt.Before(from) {
			taught.Rules = append(taught.Rules, m.Rule.Name)
		}
	}

	return taught, nil
}
