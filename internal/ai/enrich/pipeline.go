package enrich

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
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
}

// Score is one scorer's result for an item.
type Score struct {
	Scorer        string
	Model         string
	RubricVersion string
	rubric.Scored
	Raw     []byte
	Latency time.Duration
}

// Store is the database side of enrichment; internal/store implements it.
type Store interface {
	Article(ctx context.Context, id int64) (Article, error)
	Labels(ctx context.Context) ([]rubric.Label, error)
	SetLanguage(ctx context.Context, id int64, language string) error
	HasScore(ctx context.Context, id int64, scorer, rubricVersion string) (bool, error)
	// SaveScore upserts a scorer's result into item_scores.
	SaveScore(ctx context.Context, id int64, score Score) error
	// SaveSignals makes score the item's active values (item_enrichments)
	// and moves an extracted item to enriched.
	SaveSignals(ctx context.Context, id int64, score Score) error
	HasEmbedding(ctx context.Context, id int64, model string) (bool, error)
	SaveEmbedding(ctx context.Context, id int64, model string, vector []float32) error
	// Neighbours returns the items nearest to id's embedding from the time
	// window, most similar first.
	Neighbours(ctx context.Context, id int64, from, to time.Time, limit int) ([]Neighbour, error)
	// JoinCluster moves the item, and the items that had joined its
	// cluster, into clusterID.
	JoinCluster(ctx context.Context, id, clusterID int64) error
	// MarkReady moves an extracted or enriched item to ready.
	MarkReady(ctx context.Context, id int64) error
	UpdateSourceAverages(ctx context.Context, sourceID int64) error
	HasSummary(ctx context.Context, id int64, language string) (bool, error)
	SaveSummary(ctx context.Context, id int64, language, text, model string) error
}

// Pipeline enriches items. Every step checks what is already stored, so a
// retry after a failure redoes only what is missing.
type Pipeline struct {
	Store  Store
	Scorer decide.Decider
	// Shadow scores ShadowShare of the items too, for the eval candidates;
	// nil turns it off.
	Shadow      decide.Decider
	ShadowShare float64
	Embedder    ai.Embedder
	// Summarizer is nil when no LLM is configured.
	Summarizer ai.Summarizer
	// ClusterThreshold is the cosine similarity from which two items of
	// different sources are one story, within ClusterWindow of each other.
	ClusterThreshold float64
	ClusterWindow    time.Duration
}

// Enrich takes item id from extracted to ready. A ready item from before
// scoring existed gets what it lacks (the backfill). It reports whether the
// item still needs a summary in its language.
func (p *Pipeline) Enrich(ctx context.Context, id int64) (bool, error) {
	article, err := p.Store.Article(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	switch article.State {
	case domain.StateExtracted, domain.StateEnriched, domain.StateReady:
	default:
		return false, nil
	}
	ctx = ai.WithItem(ctx, id)

	if language := DetectLanguage(article.Title + "\n" + article.Text); language != "" && language != article.Language {
		article.Language = language
		if err := p.Store.SetLanguage(ctx, id, language); err != nil {
			return false, err
		}
	}

	if err := p.signals(ctx, article); err != nil {
		return false, err
	}
	if p.Shadow != nil && InShare(id, p.ShadowShare) {
		if _, err := p.score(ctx, article, p.Shadow); err != nil && !errors.Is(err, ai.ErrDisabled) {
			slog.WarnContext(ctx, "Shadow scoring failed.", "item", id, "scorer", p.Shadow.Name(), "error", err)
		}
	}
	if err := p.embed(ctx, article); err != nil {
		return false, err
	}
	if err := p.Store.MarkReady(ctx, id); err != nil {
		return false, err
	}
	if err := p.Store.UpdateSourceAverages(ctx, article.SourceID); err != nil {
		return false, err
	}

	return p.needsSummary(ctx, id, article.Language)
}

func (p *Pipeline) signals(ctx context.Context, article Article) error {
	scored, err := p.score(ctx, article, p.Scorer)
	if err != nil || scored == nil {
		return err
	}

	return p.Store.SaveSignals(ctx, article.ID, *scored)
}

// score asks decider unless its score for this rubric is stored; it returns
// nil then.
func (p *Pipeline) score(ctx context.Context, article Article, decider decide.Decider) (*Score, error) {
	done, err := p.Store.HasScore(ctx, article.ID, decider.Name(), rubric.Version)
	if err != nil || done {
		return nil, err
	}

	score, err := Rate(ctx, p.Store, decider, article.Title, article.Text)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", decider.Name(), err)
	}

	return &score, p.Store.SaveScore(ctx, article.ID, score)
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
	}, nil
}

// State is the text a decider reads: the title, then the article.
func State(title, text string) string {
	return strings.TrimSpace(title + "\n\n" + text)
}

func (p *Pipeline) embed(ctx context.Context, article Article) error {
	done, err := p.Store.HasEmbedding(ctx, article.ID, p.Embedder.Model())
	if err != nil || done {
		return err
	}

	vector, err := p.Embedder.Embed(ctx, State(article.Title, article.Text))
	if err != nil {
		return fmt.Errorf("embedding: %w", err)
	}
	if err := p.Store.SaveEmbedding(ctx, article.ID, p.Embedder.Model(), vector); err != nil {
		return err
	}

	return p.cluster(ctx, article)
}

func (p *Pipeline) cluster(ctx context.Context, article Article) error {
	neighbours, err := p.Store.Neighbours(ctx, article.ID, article.At.Add(-p.ClusterWindow), article.At.Add(p.ClusterWindow), 10)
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
	if err != nil {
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

// summaryLanguage is the language a summary is stored under: an article
// whose language is unknown gets an English one.
func summaryLanguage(language string) string {
	if language == "" {
		return "en"
	}

	return language
}

// Rescore scores an item with decider again for the current rubric, as the
// active scorer when active is set. It skips items that have that score.
func (p *Pipeline) Rescore(ctx context.Context, id int64, decider decide.Decider, active bool) (bool, error) {
	article, err := p.Store.Article(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	scored, err := p.score(ai.WithItem(ctx, id), article, decider)
	if err != nil || scored == nil {
		return false, err
	}
	if active {
		if err := p.Store.SaveSignals(ctx, id, *scored); err != nil {
			return true, err
		}
		return true, p.Store.UpdateSourceAverages(ctx, article.SourceID)
	}

	return true, nil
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
