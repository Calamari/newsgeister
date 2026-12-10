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

func TestALinkOnlyEntryIsTooShortToStandIn(t *testing.T) {
	content := `<p>Article URL: <a href="https://www.reuters.com/legal/government/fbi-hack-hit-more-than-100000-people-including-judges-2026-12-10/">https://www.reuters.com/legal/government/fbi-hack-hit-more-than-100000-people-including-judges-2026-12-10/</a></p>
<p>Comments URL: <a href="https://news.ycombinator.com/item?id=50838714">https://news.ycombinator.com/item?id=50838714</a></p><p>Points: 82</p><p># Comments: 19</p>`

	if _, err := ingest.ExtractFeedContent(content, 15); !errors.Is(err, ingest.ErrNoFeedContent) {
		t.Errorf("err = %v, want ErrNoFeedContent", err)
	}
}

func TestExcerpt(t *testing.T) {
	got := ingest.Excerpt("<p>The council <b>postponed</b> its vote.</p><p>Objections came from two districts.</p>", 40)
	if got != "The council postponed its vote…" {
		t.Errorf("Excerpt = %q", got)
	}
	if got := ingest.Excerpt("Short.", 40); got != "Short." {
		t.Errorf("Excerpt = %q", got)
	}
	if got := ingest.Excerpt("", 40); got != "" {
		t.Errorf("Excerpt of nothing = %q", got)
	}
}
