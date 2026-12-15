package expanders

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"app/internal/ingest"
	"app/internal/ingest/expand"
	"app/internal/store"
	"app/services"
)

// The assistant writes or adapts an expander's script from sample pages
// (ADR 0012). Each answer runs in the sandbox on the samples; an error, a
// timeout or a run that keeps nothing goes back to the model, at most
// maxRounds times. The result is always a draft version: an admin switches
// it on.

const (
	maxRounds = 3
	// goodRuns is how many of the expander's last good runs a draft is
	// checked against, and keepShare the share of their links it must keep.
	goodRuns  = 5
	keepShare = 0.9
	// textLimit cuts each text of a sample page for the model.
	textLimit = 300
)

// ErrNoWriter is a request while the assistant's model is switched off.
var ErrNoWriter = errors.New("the assistant's model is not configured")

// WriteDraft answers draft id: it asks the model, tries each answer on the
// samples and saves the first that works as a draft version. A failure
// the model can't fix is recorded on the draft; the error returned is one
// a retry may fix (the database, the model's provider).
func WriteDraft(ctx context.Context, id int64) error {
	s := services.From(ctx)
	st := s.Store
	draft, err := st.ExpanderDraft(ctx, id)
	if errors.Is(err, ingest.ErrNotFound) || (err == nil && draft.Status != "pending") {
		return nil
	}
	if err != nil {
		return err
	}
	if s.ExpanderWriter == nil {
		return st.FailExpanderDraft(ctx, id, 0, ErrNoWriter.Error())
	}
	expander, err := st.ExpanderSummary(ctx, draft.ExpanderID)
	if errors.Is(err, ingest.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}

	samples, req, err := request(ctx, expander, draft)
	if err != nil {
		return st.FailExpanderDraft(ctx, id, 0, err.Error())
	}
	good, err := goodPages(ctx, expander)
	if err != nil {
		return err
	}

	var answer expand.Draft
	var trials []DryRun
	rounds := 0
	for rounds < maxRounds {
		rounds++
		answer, err = s.ExpanderWriter.Write(ctx, req)
		if err != nil {
			slog.WarnContext(ctx, "The expander assistant's model failed.", "draft", id, "round", rounds, "error", err)
			return err
		}
		trials = tryAll(ctx, answer.Script, expander.AllowSameSite, samples)
		feedback := problems(trials)
		if feedback == "" {
			break
		}
		req.Feedback = feedback
		if rounds == maxRounds {
			return st.FailExpanderDraft(ctx, id, rounds, fmt.Sprintf("After %d rounds the script still doesn't work: %s", rounds, feedback))
		}
	}

	share := keptShare(ctx, answer.Script, expander.AllowSameSite, good)
	note := strings.TrimSpace(answer.Note)
	if draft.Instruction != "" {
		note = strings.TrimSpace(note + "\n\nInstruction: " + draft.Instruction)
	}
	versionID, err := st.AddExpanderVersion(ctx, store.NewExpanderVersion{
		ExpanderID: expander.ID,
		Script:     answer.Script,
		Note:       note,
		Origin:     "assistant",
		KeepsFewer: share < keepShare && !asksToDrop(draft.Instruction),
		Tried:      true,
	})
	if err != nil {
		return err
	}

	return st.FinishExpanderDraft(ctx, id, versionID, rounds)
}

// request builds the model's request: the draft's sample pages (the
// expander's latest stored pages when it named none), and the script to
// adapt.
func request(ctx context.Context, expander store.ExpanderSummary, draft store.ExpanderDraft) ([]Page, expand.DraftRequest, error) {
	st := services.From(ctx).Store
	var stored []store.StoredPage
	for _, itemID := range draft.ItemIDs {
		page, err := st.DigestPage(ctx, itemID)
		if err != nil {
			return nil, expand.DraftRequest{}, fmt.Errorf("sample page #%d: %w", itemID, err)
		}
		stored = append(stored, page)
	}
	if len(stored) == 0 {
		latest, err := Pages(ctx, expander, false, 3)
		if err != nil {
			return nil, expand.DraftRequest{}, err
		}
		stored = latest
	}
	if len(stored) == 0 {
		return nil, expand.DraftRequest{}, errors.New("there is no stored page for this expander yet: mark its source as a digest and let it fetch an issue first")
	}

	req := expand.DraftRequest{Instruction: draft.Instruction}
	maxChars := services.From(ctx).Expanders.MaxPageChars / len(stored)
	var pages []Page
	for _, page := range stored {
		if page.TDMReserved {
			return nil, req, fmt.Errorf("page #%d reserves text and data mining, so no model may read it", page.ItemID)
		}
		loaded, err := Load(ctx, page, expander.Input)
		if err != nil {
			return nil, req, fmt.Errorf("page #%d: %w", page.ItemID, err)
		}
		pages = append(pages, loaded)
		req.Pages = append(req.Pages, expand.SamplePage{
			URL:  loaded.Input.URL.String(),
			HTML: expand.TrimHTML(loaded.Input.HTML, loaded.Input.ContentType, textLimit, maxChars),
		})
	}
	if draft.Kind == "adapt" && draft.BaseVersionID != nil {
		base, err := st.ExpanderVersion(ctx, expander.ID, *draft.BaseVersionID)
		if err != nil {
			return nil, req, fmt.Errorf("the version to adapt: %w", err)
		}
		req.Current = base.Script
	}

	return pages, req, nil
}

func tryAll(ctx context.Context, script string, allowSameSite bool, pages []Page) []DryRun {
	runs := make([]DryRun, 0, len(pages))
	for _, page := range pages {
		runs = append(runs, Try(ctx, script, allowSameSite, page))
	}

	return runs
}

// problems says what went wrong on the samples, for the model; empty when
// every sample kept a link without an error.
func problems(runs []DryRun) string {
	var lines []string
	for _, run := range runs {
		switch {
		case run.Error != "":
			lines = append(lines, fmt.Sprintf("On %s the script failed: %s", run.URL, run.Error))
		case len(run.Kept) == 0:
			lines = append(lines, fmt.Sprintf("On %s the script kept no link (it dropped %d).", run.URL, len(run.Dropped)))
		}
	}

	return strings.Join(lines, "\n")
}

// goodPage is a page an earlier version expanded, with what it kept.
type goodPage struct {
	page Page
	kept []string
}

func goodPages(ctx context.Context, expander store.ExpanderSummary) ([]goodPage, error) {
	st := services.From(ctx).Store
	good, err := st.GoodExpansions(ctx, expander.ID, goodRuns)
	if err != nil {
		return nil, err
	}
	var pages []goodPage
	for _, g := range good {
		stored, err := st.DigestPage(ctx, g.ItemID)
		if err != nil {
			continue
		}
		loaded, err := Load(ctx, stored, expander.Input)
		if err != nil {
			continue
		}
		pages = append(pages, goodPage{page: loaded, kept: g.Kept})
	}

	return pages, nil
}

// keptShare runs script on the pages earlier versions expanded and returns
// the share of their links it still keeps (1 without such pages).
func keptShare(ctx context.Context, script string, allowSameSite bool, pages []goodPage) float64 {
	before, still := 0, 0
	for _, g := range pages {
		run := Try(ctx, script, allowSameSite, g.page)
		kept := map[string]bool{}
		for _, link := range run.Kept {
			kept[ingest.Canonicalize(link.URL)] = true
		}
		for _, u := range g.kept {
			before++
			if kept[u] {
				still++
			}
		}
	}
	if before == 0 {
		return 1
	}

	return float64(still) / float64(before)
}

// asksToDrop reports whether an instruction asks to leave links out, so
// that keeping fewer is what was wanted.
func asksToDrop(instruction string) bool {
	instruction = strings.ToLower(instruction)
	for _, word := range []string{"drop", "remove", "skip", "exclude", "leave out", "ignore", "without", "weglassen", "entfern", "ignorier", "ohne", "nicht mehr"} {
		if strings.Contains(instruction, word) {
			return true
		}
	}

	return false
}
