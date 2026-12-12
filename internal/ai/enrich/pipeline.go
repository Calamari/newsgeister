package enrich

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"slices"
	"strings"
	"time"

	"app/internal/ai"
	"app/internal/ai/decide"
	"app/internal/ai/rubric"
	"app/internal/domain"
)

// ErrNotFound is returned by a Store for a row that doesn't exist.
var ErrNotFound = errors.New("not found")

// Article is what enrichment reads of an item.
type Article struct {
	ID        int64
	SourceID  int64
	Title     string
	Text      string
	Language  string
	State     domain.ItemState
	ClusterID *int64
	// At is when the article came out (or was found), for the cluster
	// window.
	At time.Time
	// Reserved: the rightsholder reserves text and data mining. No model
	// reads the item: it has no signals, embedding, summary or labels
	// (ADR 0009).
	Reserved bool
}

// Score is one scorer's result for an item. A score with an Error records
// that the scorer gave no usable answer (a refusal): it has no values and
// routes the item to review.
type Score struct {
	Scorer        string
	Model         string
	RubricVersion string
	rubric.Scored
	Raw       []byte
	Latency   time.Duration
	Truncated bool
	Error     string
}

// Store is the database side of enrichment; internal/store implements it.
type Store interface {
	Article(ctx context.Context, id int64) (Article, error)
	Labels(ctx context.Context) ([]rubric.Label, error)
	SetLanguage(ctx context.Context, id int64, language string) error
	// StoredScore returns a scorer's stored result for the rubric version.
	StoredScore(ctx context.Context, id int64, scorer, rubricVersion string) (Score, bool, error)
	// SaveScore upserts a scorer's result into item_scores.
	SaveScore(ctx context.Context, id int64, score Score) error
	// SaveSignals makes score the item's active values (item_enrichments)
	// and moves an extracted item to enriched.
	SaveSignals(ctx context.Context, id int64, score Score) error
	HasEmbedding(ctx context.Context, id int64, model string) (bool, error)
	SaveEmbedding(ctx context.Context, id int64, model string, vector []float32) error
	// Neighbours returns the items of other sources nearest to id's
	// embedding from the time window, most similar first.
	Neighbours(ctx context.Context, id, sourceID int64, from, to time.Time, limit int) ([]Neighbour, error)
	// JoinCluster moves the item, and the items that had joined its
	// cluster, into clusterID.
	JoinCluster(ctx context.Context, id, clusterID int64) error
	// MarkReady moves an extracted or enriched item to ready.
	MarkReady(ctx context.Context, id int64) error
	UpdateSourceAverages(ctx context.Context, sourceID int64) error
	HasSummary(ctx context.Context, id int64, language string) (bool, error)
	SaveSummary(ctx context.Context, id int64, language, text, model string) error
	// OtherSummary returns the item's summary in another language than the one
	// given, preferring the article's own; "" when it has none.
	OtherSummary(ctx context.Context, id int64, language string) (string, error)
	ActiveLabels(ctx context.Context) ([]rubric.Label, error)
	CheckedLabels(ctx context.Context, id int64, labeller string) ([]string, error)
	SaveLabels(ctx context.Context, id int64, labels Labels) error
}

// Pipeline enriches items. Every step reads what is already stored, so a
// retry after a failure redoes only what is missing and repeats the cheap
// writes that may not have happened.
type Pipeline struct {
	Store  Store
	Scorer decide.Decider
	// Fallback scores an item whose Scorer gave no usable answer (an LLM
	// refusal); nil leaves such items without signals, routed to review.
	Fallback decide.Decider
	// Shadow scores ShadowShare of the items too, for the eval candidates,
	// in a job of its own (ShadowScore); nil turns it off.
	Shadow      decide.Decider
	ShadowShare float64
	// Labeller answers the global labels (the labels task); nil without
	// one, and then no story gets labels that tiles show or rules match.
	Labeller decide.Decider
	Embedder ai.Embedder
	// Summarizer and Translator are nil when no LLM is configured.
	Summarizer ai.Summarizer
	Translator ai.Translator
	// ClusterThreshold is the cosine similarity from which two items of
	// different sources are one story, within ClusterWindow of each other.
	ClusterThreshold float64
	ClusterWindow    time.Duration
}

// Next says which follow-up jobs an enriched item needs.
type Next struct {
	Summary bool
	Shadow  bool
	// Labels: the labeller answers the item's global labels in a job of
	// its own, after the item is ready, so that it can't hold the item up.
	Labels bool
}

// Enrich takes item id from extracted to ready. A ready item from before
// scoring existed gets what it lacks (the backfill).
func (p *Pipeline) Enrich(ctx context.Context, id int64) (Next, error) {
	article, err := p.Store.Article(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return Next{}, nil
	}
	if err != nil {
		return Next{}, err
	}
	switch article.State {
	case domain.StateExtracted, domain.StateEnriched, domain.StateReady:
	default:
		return Next{}, nil
	}
	ctx = ai.WithItem(ctx, id)
	if article.Reserved {
		return Next{}, p.reserved(ctx, article)
	}

	if language := DetectLanguage(article.Title + "\n" + article.Text); language != "" && language != article.Language {
		article.Language = language
		if err := p.Store.SetLanguage(ctx, id, language); err != nil {
			return Next{}, err
		}
	}

	if err := p.signals(ctx, article); err != nil {
		return Next{}, err
	}
	if err := p.embed(ctx, article); err != nil {
		return Next{}, err
	}
	if err := p.Store.MarkReady(ctx, id); err != nil {
		return Next{}, err
	}
	if err := p.Store.UpdateSourceAverages(ctx, article.SourceID); err != nil {
		return Next{}, err
	}

	next := Next{Labels: p.Labeller != nil}
	if p.Shadow != nil && InShare(id, p.ShadowShare) {
		_, done, err := p.Store.StoredScore(ctx, id, p.Shadow.Name(), rubric.Version)
		if err != nil {
			return next, err
		}
		next.Shadow = !done
	}
	next.Summary, err = p.needsSummary(ctx, id, article.Language)

	return next, err
}

// reserved takes an item whose text no model may read to ready as it is:
// the language from its title (no model), no signals, no embedding.
func (p *Pipeline) reserved(ctx context.Context, article Article) error {
	if language := DetectLanguage(article.Title); language != "" && article.Language == "" {
		if err := p.Store.SetLanguage(ctx, article.ID, language); err != nil {
			return err
		}
	}
	if err := p.Store.MarkReady(ctx, article.ID); err != nil {
		return err
	}

	return p.Store.UpdateSourceAverages(ctx, article.SourceID)
}

// signals stores the active scorer's values. The score is asked for only
// once; making it the item's signals is repeated on a retry, since the job
// may have stopped between the two writes.
func (p *Pipeline) signals(ctx context.Context, article Article) error {
	score, err := p.score(ctx, article, p.Scorer)
	// A model the provider doesn't know won't come back on a retry: the
	// item is scored like one the scorer gave no usable answer for, and
	// /admin warns while it lasts.
	if errors.Is(err, decide.ErrUnusable) || errors.Is(err, ai.ErrModelUnavailable) {
		score, err = p.unusable(ctx, article, err)
	}
	if err != nil {
		return err
	}
	if err := p.Store.SaveSignals(ctx, article.ID, score); err != nil {
		return err
	}

	return p.rubricLabels(ctx, article.ID, score)
}

// rubricLabels keeps a language model scorer's answers to the rubric's
// labels as that labeller's (trusted) labels, so that the labeller asks
// only the other global labels: no label is asked twice.
func (p *Pipeline) rubricLabels(ctx context.Context, id int64, score Score) error {
	if score.Error != "" || !Trusted(score.Scorer) {
		return nil
	}
	answer := Labels{Labeller: score.Scorer, Model: score.Model, Trusted: true, Labels: score.Labels, Checked: []string{}}
	if answer.Labels == nil {
		answer.Labels = []string{}
	}
	for question := range score.Confidences {
		if key, ok := strings.CutPrefix(question, "label_"); ok {
			answer.Checked = append(answer.Checked, key)
		}
	}
	if len(answer.Checked) == 0 {
		return nil
	}
	slices.Sort(answer.Checked)

	return p.Store.SaveLabels(ctx, id, answer)
}

// Label asks the labeller about the global labels no trusted labeller has
// answered for the item yet; without a labeller it does nothing.
func (p *Pipeline) Label(ctx context.Context, id int64) error {
	if p.Labeller == nil {
		return nil
	}

	return Label(ctx, p.Store, p.Labeller, id)
}

// unusable records that the scorer gave no usable answer (or that its model
// is unavailable) and turns to the fallback scorer. Without one, the item
// keeps no values and goes to review.
func (p *Pipeline) unusable(ctx context.Context, article Article, cause error) (Score, error) {
	failed := Score{
		Scorer:        p.Scorer.Name(),
		RubricVersion: rubric.Version,
		Scored:        rubric.Scored{Confidences: map[string]float64{}, Route: decide.RouteReview},
		Error:         cause.Error(),
	}
	if err := p.Store.SaveScore(ctx, article.ID, failed); err != nil {
		return Score{}, err
	}
	if p.Fallback == nil || p.Fallback.Name() == p.Scorer.Name() {
		slog.WarnContext(ctx, "No usable signals; the item goes to review without them.", "item", article.ID, "scorer", p.Scorer.Name(), "error", cause)
		return failed, nil
	}

	slog.WarnContext(ctx, "No usable signals; asking the fallback scorer.", "item", article.ID, "scorer", p.Scorer.Name(), "fallback", p.Fallback.Name(), "error", cause)
	score, err := p.score(ctx, article, p.Fallback)
	if errors.Is(err, decide.ErrUnusable) || errors.Is(err, ai.ErrDisabled) {
		slog.WarnContext(ctx, "The fallback scorer has no answer either; the item goes to review.", "item", article.ID, "error", err)
		return failed, nil
	}

	return score, err
}

// score returns decider's stored score for the current rubric, or asks the
// decider and stores its answer. A stored failure is ErrUnusable again,
// unless the model was unavailable.
func (p *Pipeline) score(ctx context.Context, article Article, decider decide.Decider) (Score, error) {
	stored, done, err := p.Store.StoredScore(ctx, article.ID, decider.Name(), rubric.Version)
	if err != nil {
		return Score{}, err
	}
	// A failure because the model was unavailable is asked again: the
	// model may be fixed by now.
	if done && !strings.Contains(stored.Error, ai.ErrModelUnavailable.Error()) {
		if stored.Error != "" {
			return stored, fmt.Errorf("%s: %w (stored: %s)", decider.Name(), decide.ErrUnusable, stored.Error)
		}
		return stored, nil
	}

	score, err := Rate(ctx, p.Store, decider, article.Title, article.Text)
	if err != nil {
		return Score{}, fmt.Errorf("%s: %w", decider.Name(), err)
	}

	return score, p.Store.SaveScore(ctx, article.ID, score)
}

// Rate asks decider the rubric's questions about an article.
func Rate(ctx context.Context, labels interface {
	Labels(ctx context.Context) ([]rubric.Label, error)
}, decider decide.Decider, title, text string) (Score, error) {
	list, err := labels.Labels(ctx)
	if err != nil {
		return Score{}, err
	}

	started := time.Now()
	decision, err := decider.Decide(ctx, State(title, text), rubric.Questions(list))
	if err != nil {
		return Score{}, err
	}

	return Score{
		Scorer:        decider.Name(),
		Model:         decision.Model,
		RubricVersion: rubric.Version,
		Scored:        rubric.Map(decision, list),
		Raw:           decision.Raw,
		Latency:       time.Since(started),
		Truncated:     decision.Truncated,
	}, nil
}

// State is the text a decider reads: the title, then the article.
func State(title, text string) string {
	return strings.TrimSpace(title + "\n\n" + text)
}

// embed stores the item's embedding and clusters the item. Clustering runs
// again on a retry of an item that isn't ready yet, since the job may have
// stopped right after the embedding was stored.
func (p *Pipeline) embed(ctx context.Context, article Article) error {
	done, err := p.Store.HasEmbedding(ctx, article.ID, p.Embedder.Model())
	if err != nil {
		return err
	}
	if !done {
		vector, err := p.Embedder.Embed(ctx, State(article.Title, article.Text))
		if err != nil {
			return fmt.Errorf("embedding: %w", err)
		}
		if err := p.Store.SaveEmbedding(ctx, article.ID, p.Embedder.Model(), vector); err != nil {
			return err
		}
	} else if article.State == domain.StateReady {
		return nil
	}

	return p.cluster(ctx, article)
}

func (p *Pipeline) cluster(ctx context.Context, article Article) error {
	neighbours, err := p.Store.Neighbours(ctx, article.ID, article.SourceID,
		article.At.Add(-p.ClusterWindow), article.At.Add(p.ClusterWindow), 10)
	if err != nil {
		return err
	}
	cluster, ok := ClusterOf(article.SourceID, neighbours, p.ClusterThreshold)
	if !ok || (article.ClusterID != nil && *article.ClusterID == cluster) {
		return nil
	}

	return p.Store.JoinCluster(ctx, article.ID, cluster)
}

func (p *Pipeline) needsSummary(ctx context.Context, id int64, language string) (bool, error) {
	if p.Summarizer == nil {
		return false, nil
	}
	done, err := p.Store.HasSummary(ctx, id, summaryLanguage(language))

	return !done, err
}

// Summarize writes and stores the item's "what" in language (the article's
// own when empty). It is also how summaries in other languages are made on
// request.
func (p *Pipeline) Summarize(ctx context.Context, id int64, language string) error {
	if p.Summarizer == nil {
		return fmt.Errorf("summaries: %w (no LLM configured)", ai.ErrDisabled)
	}
	article, err := p.Store.Article(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil || article.Reserved {
		return err
	}
	if language == "" {
		language = article.Language
	}
	language = summaryLanguage(language)
	if done, err := p.Store.HasSummary(ctx, id, language); err != nil || done {
		return err
	}

	summary, err := p.Summarizer.Summarize(ai.WithItem(ctx, id), article.Title, article.Text, language)
	if err != nil {
		return err
	}

	return p.Store.SaveSummary(ctx, id, language, summary, p.Summarizer.Model())
}

// Translate stores the item's summary in language, translated from a summary
// in another language. An item without any summary is left alone.
func (p *Pipeline) Translate(ctx context.Context, id int64, language string) error {
	if p.Translator == nil {
		return fmt.Errorf("translations: %w (no LLM configured)", ai.ErrDisabled)
	}
	if done, err := p.Store.HasSummary(ctx, id, language); err != nil || done {
		return err
	}
	source, err := p.Store.OtherSummary(ctx, id, language)
	if err != nil || source == "" {
		return err
	}

	translation, err := p.Translator.Translate(ai.WithItem(ctx, id), source, language)
	if err != nil {
		return err
	}

	return p.Store.SaveSummary(ctx, id, language, translation, p.Translator.Model())
}

// summaryLanguage is the language a summary is stored under: an article
// whose language is unknown gets an English one.
func summaryLanguage(language string) string {
	if language == "" {
		return "en"
	}

	return language
}

// Rescore stores decider's score of an item for the current rubric, unless
// it has one. It doesn't change the item's signals: the active scorer's
// scores come from Enrich.
func (p *Pipeline) Rescore(ctx context.Context, id int64, decider decide.Decider) error {
	article, err := p.Store.Article(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil || article.Reserved {
		return err
	}

	_, err = p.score(ai.WithItem(ctx, id), article, decider)
	if errors.Is(err, decide.ErrUnusable) {
		failed := Score{Scorer: decider.Name(), RubricVersion: rubric.Version, Error: err.Error(),
			Scored: rubric.Scored{Confidences: map[string]float64{}, Route: decide.RouteReview}}
		return p.Store.SaveScore(ctx, id, failed)
	}

	return err
}

// ShadowScore scores an item with the shadow scorer, for comparison only.
func (p *Pipeline) ShadowScore(ctx context.Context, id int64) error {
	if p.Shadow == nil {
		return nil
	}

	return p.Rescore(ctx, id, p.Shadow)
}

// InShare picks a stable share of items: the same item is always in or out.
func InShare(id int64, share float64) bool {
	if share <= 0 {
		return false
	}
	h := fnv.New32a()
	fmt.Fprint(h, id)

	return float64(h.Sum32()%10000) < share*10000
}
