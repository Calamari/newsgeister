package ingest_test

import (
	"errors"
	"strings"
	"testing"

	"app/internal/ingest"
)

func TestFeedContentStandsInForTheArticle(t *testing.T) {
	content := `<p>` + strings.Repeat("Word ", 70) + `</p><script>alert(1)</script><p onclick="x()">Last <b>line</b>.</p>`

	got, err := ingest.ExtractFeedContent(content, 60)
	if err != nil {
		t.Fatal(err)
	}

	if got.Words != 72 || strings.Contains(got.HTML, "script") || strings.Contains(got.HTML, "onclick") {
		t.Errorf("extraction = %d words, HTML %q", got.Words, got.HTML)
	}
	if !strings.HasSuffix(got.Text, "\n\nLast line.") {
		t.Errorf("text ends %q, want paragraphs kept", got.Text[len(got.Text)-20:])
	}
}

func TestATeaserIsTooShortToStandIn(t *testing.T) {
	_, err := ingest.ExtractFeedContent("<p>Read more about the vote on our site.</p>", 60)

	if !errors.Is(err, ingest.ErrNoFeedContent) {
		t.Errorf("err = %v, want ErrNoFeedContent", err)
	}
}
