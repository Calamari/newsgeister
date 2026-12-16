// Package agent is the app side of the Agent page: quick answers, the
// language model agent's tools, and applying proposals. Proposals are
// checked here, whoever made them; only the person's Apply creates a rule.
package agent

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"go.laravel.com/date"
	"go.laravel.com/queue"

	llm "app/internal/ai/agent"
	"app/internal/ai/rubric"
	"app/internal/rank"
	"app/internal/rules"
	"app/internal/store"
	"app/internal/text"
	"app/jobs"
	"app/models"
	"app/services"
	"app/stream"
)

// book is what checking a rule needs of the person and the labels.
type book struct {
	rules   rules.Context
	sources map[int64]string
	labels  map[string]store.LabelInfo
	// titles are the labels' titles in the request's language.
	titles map[string]string
}

// names name the person's sources and the labels for their rules'
// explanations.
func (b book) names() rules.Names {
	return rules.Names{Sources: b.sources, Labels: b.titles}
}

func load(ctx context.Context, user *models.User) (book, error) {
	svc := services.From(ctx)
	names, err := svc.Store.FollowedSources(ctx, user.ID)
	if err != nil {
		return book{}, err
	}
	all, err := svc.Store.AllLabels(ctx)
	if err != nil {
		return book{}, err
	}
	titles, err := svc.Store.LabelTitles(ctx, lang(ctx).Code())
	if err != nil {
		return book{}, err
	}
	b := book{
		titles:  titles,
		rules:   rules.Context{Sources: map[int64]string{}, Labels: map[string]bool{}, Types: map[string]bool{}},
		sources: map[int64]string{},
		labels:  map[string]store.LabelInfo{},
	}
	for id, name := range names {
		b.rules.Sources[id], b.sources[id] = name, name
	}
	for _, l := range all {
		b.labels[l.Key] = l
		if l.Active {
			b.rules.Labels[l.Key] = true
		}
	}
	for _, t := range rubric.Types {
		b.rules.Types[t.Key] = true
	}

	return b, nil
}

// check validates a rule for the person. Labels are mapped onto existing
// ones where only their form differs; labels that are still new need a
// definition in defs and must fit the limits on new labels.
func check(ctx context.Context, user *models.User, b book, r rules.Rule, defs []llm.NewLabel) (rules.Rule, []llm.NewLabel, error) {
	r.Enabled = true
	r.Name = strings.TrimSpace(r.Name)
	var problems rules.Problems
	for _, key := range r.Labels() {
		if l, ok := b.labels[key]; ok && !l.Active {
			if l.MergedInto != "" {
				r.RenameLabel(key, l.MergedInto)
				continue
			}
			problems = append(problems, fmt.Sprintf("The label %s is turned off.", key))
			continue
		}
		if existing, ok := rules.MatchLabel(key, b.rules.Labels); ok && existing != key {
			r.RenameLabel(key, existing)
		}
	}
	newKeys, err := rules.Validate(r, b.rules)
	if err != nil {
		return r, nil, append(problems, err.(rules.Problems)...)
	}

	var labels []llm.NewLabel
	for _, key := range newKeys {
		def, ok := definition(defs, key)
		if !ok {
			problems = append(problems, fmt.Sprintf("The label %s doesn't exist; a new label needs a one-sentence definition.", key))
			continue
		}
		labels = append(labels, def)
	}
	if len(labels) > 0 {
		if err := newLabelsFit(ctx, user, len(labels)); err != nil {
			problems = append(problems, err.Error())
		}
	}
	if len(problems) > 0 {
		return r, nil, problems
	}

	return r, labels, nil
}

func definition(defs []llm.NewLabel, key string) (llm.NewLabel, bool) {
	for _, d := range defs {
		d.Description = strings.TrimSpace(d.Description)
		if d.Key == key && d.Description != "" && utf8.RuneCountInString(d.Description) <= 300 {
			// The title shows to every reader: one that isn't plain words
			// gives way to the key's.
			if title, ok := rules.LabelTitle(d.Title); ok {
				d.Title = title
			} else {
				d.Title = rules.LabelName(key)
			}
			return d, true
		}
	}

	return llm.NewLabel{}, false
}

// newLabelsFit checks the limits on new labels: a few per person and day,
// and a cap on all active labels, since each costs a question per article.
func newLabelsFit(ctx context.Context, user *models.User, n int) error {
	svc := services.From(ctx)
	today, err := svc.Store.LabelsCreatedSince(ctx, user.ID, date.Now(ctx).Add(-24*time.Hour))
	if err != nil {
		return err
	}
	if today+n > svc.Labels.PerPersonPerDay {
		return fmt.Errorf("Your rules can add at most %d new labels a day; use an existing label for now.", svc.Labels.PerPersonPerDay)
	}
	active, err := svc.Store.ActiveLabelCount(ctx)
	if err != nil {
		return err
	}
	if active+n > svc.Labels.MaxActive {
		return fmt.Errorf("No new labels can be added right now (at most %d); use an existing label.", svc.Labels.MaxActive)
	}

	return nil
}

// simulator simulates the rules of one answer over the last 7 days, reading
// the stories once (stream.Simulator), from its first rule on, or using
// the person's shared simulator (stream.SharedSimulator).
type simulator struct {
	sim *stream.Simulator
}

func (s *simulator) simulate(ctx context.Context, user *models.User, r rules.Rule) (rank.Effect, error) {
	if s.sim == nil {
		sim, err := stream.SharedSimulator(ctx, user)
		if err != nil {
			return rank.Effect{}, err
		}
		s.sim = sim
	}

	return s.sim.Simulate(ctx, r)
}

// ruleProposal turns a checked rule into a proposal with its explanation
// and its simulation over the last 7 days.
func ruleProposal(ctx context.Context, user *models.User, b book, sim *simulator, r rules.Rule, labels []llm.NewLabel) (llm.Proposal, error) {
	effect, err := sim.simulate(ctx, user, r)
	if err != nil {
		return llm.Proposal{}, err
	}

	return llm.Proposal{
		Kind:        llm.KindRule,
		Title:       r.Name,
		Description: rules.ExplainIn(r, b.names(), lang(ctx)),
		Effect:      EffectLine(lang(ctx), r, effect, labels, labelWork(lang(ctx), r.Labels(), b, services.From(ctx).Enricher.Labeller != nil)),
		Rule:        r.JSON(),
		NewLabels:   labels,
	}, nil
}

// EffectLine says what a rule would have done over the last 7 days, and
// what its labels wait for (labelWork).
func EffectLine(t text.Lang, r rules.Rule, e rank.Effect, newLabels []llm.NewLabel, work string) string {
	count := map[string]int{rules.Hide: e.Hidden, rules.AlwaysShow: e.Shown, rules.Downrank: e.Lowered, rules.Boost: e.Raised}
	n, ok := count[r.Action.Type]
	if !ok {
		return ""
	}
	line := t.N("agent.effect."+r.Action.Type, e.Ranked, map[string]any{
		"Count": n, "Stories": t.N("agent.stories", e.Ranked, nil), "StoriesDative": t.N("agent.storiesDative", e.Ranked, nil),
	})
	switch {
	case work != "":
		line += " " + text.SentenceCase(work) + "."
	case len(newLabels) > 0:
		names := make([]string, len(newLabels))
		for i, l := range newLabels {
			title := l.Title
			if title == "" {
				title = rules.LabelName(l.Key)
			}
			names[i] = t.Quote(title)
		}
		line += " " + t.N("agent.effect.newLabels", len(names), map[string]any{"Labels": t.List(names)})
	}

	return line
}

// StartBackfill has the labeller ask about the label for the ready stories
// of the last days (jobs.BackfillLabel); without a labeller it does
// nothing.
func StartBackfill(ctx context.Context, labelID int64) error {
	svc := services.From(ctx)
	if svc.Enricher.Labeller == nil {
		return nil
	}
	label, found, err := svc.Store.LabelByID(ctx, labelID)
	if err != nil || !found {
		return err
	}
	if _, err := svc.Store.StartLabelBackfill(ctx, label.ID, label.Key, date.Now(ctx).Add(-svc.Labels.BackfillWindow), svc.Enricher.Labeller.Name()); err != nil {
		return err
	}
	_, err = queue.Dispatch(ctx, jobs.BackfillLabel{LabelID: label.ID})

	return err
}

// createRule stores a checked rule: its new labels first (each with its
// backfill), then the rule. The stream ranks with it from the next request.
func createRule(ctx context.Context, user *models.User, r rules.Rule, labels []llm.NewLabel) (int64, error) {
	svc := services.From(ctx)
	stored, err := svc.Store.Rules(ctx, user.ID)
	if err != nil {
		return 0, err
	}
	if len(stored) >= rules.MaxRules {
		return 0, rules.Problems{fmt.Sprintf("You have %d rules, the most there can be; delete one first.", rules.MaxRules)}
	}
	for _, s := range stored {
		if rules.Same(s.Rule, r) {
			return 0, rules.Problems{fmt.Sprintf("Your rule “%s” already does this.", s.Rule.Name)}
		}
	}
	for _, l := range labels {
		title := l.Title
		if title == "" {
			title = rules.LabelName(l.Key)
		}
		id, created, err := svc.Store.CreateLabel(ctx, user.ID, l.Key, title, l.Description)
		if err != nil {
			return 0, err
		}
		if created {
			if err := StartBackfill(ctx, id); err != nil {
				return 0, err
			}
			if _, err := queue.Dispatch(ctx, jobs.TranslateLabel{LabelID: id}); err != nil {
				return 0, err
			}
		}
	}
	for _, key := range r.Labels() {
		if err := svc.Store.RequestLabel(ctx, user.ID, key); err != nil {
			return 0, err
		}
	}
	id, err := svc.Store.CreateRule(ctx, user.ID, r)
	if err != nil {
		return 0, err
	}

	return id, stream.Forget(ctx, user.ID)
}
