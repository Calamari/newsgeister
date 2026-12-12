package ai_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"app/internal/ai"
)

func TestALongSummaryIsCutAtTheLastSentenceThatFits(t *testing.T) {
	first := "Bei einigen SSDs mit Kapazitäten bis 1 TByte sind die Preise im November und Dezember deutlich gesunken, teils um 10 bis 25 Prozent."
	second := "Händler rechnen damit, dass größere Modelle im Frühjahr folgen, weil die Hersteller ihre Lager räumen, neue Fabriken in Betrieb gehen und die Nachfrage aus Rechenzentren im Winter nachlässt."
	quoted := `Die Stadt sagt: „Wir bauen.“ ` + strings.Repeat("Und dann noch mehr Wörter. ", 12)
	for name, c := range map[string]struct{ in, want string }{
		"short enough":  {first, first},
		"two sentences": {first + " " + second, first},
		"quoted end":    {quoted, strings.TrimSpace(quoted[:strings.LastIndex(quoted[:300], "Wörter.")+len("Wörter.")])},
		// A stop within the first words is an abbreviation, not a
		// sentence to keep alone.
		"abbreviation only": {"Nr. 5 " + strings.Repeat("word ", 80), ""},
		"no stop that fits": {strings.Repeat("word ", 80), ""},
	} {
		got := ai.CapSummary(c.in, ai.SummaryMaxLength)
		if n := utf8.RuneCountInString(got); n > ai.SummaryMaxLength || n < ai.SummaryMaxLength/4 {
			t.Errorf("%s: %d characters: %q", name, n, got)
		}
		if c.want == "" && !strings.HasSuffix(got, "word…") {
			t.Errorf("%s: %q, want it cut at a word with an ellipsis", name, got)
		}
		if c.want != "" && got != c.want {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}

func TestTheSummarizerAsksForAShortLineAndCapsItsAnswer(t *testing.T) {
	long := "Rivian's 2027 R2 electric midsize SUV is reviewed as a strong follow-up to the R1, with the Performance version offering 656 hp. " +
		"The reviewer praises its handling, range and price, which starts below that of most rivals in its class, and expects strong demand next year, when deliveries start in Europe and the cheaper versions follow."
	var system string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			System []struct {
				Text string `json:"text"`
			} `json:"system"`
		}
		data, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(data, &body)
		if len(body.System) > 0 {
			system = body.System[0].Text
		}
		text, _ := json.Marshal(long)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"claude-haiku-5-5",
			"content":[{"type":"text","text":`+string(text)+`}],"stop_reason":"end_turn","usage":{"input_tokens":900,"output_tokens":60}}`)
	}))
	defer server.Close()
	g, _, _ := testGateway(t)
	summarizer := &ai.ClaudeSummarizer{Gateway: g, Client: ai.NewAnthropic("k", server.URL, nil), Route: g.Config.Tasks[ai.TaskSummary]}

	summary, err := summarizer.Summarize(context.Background(), "Title", "Text", "en")

	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(system, "at most 200 characters") {
		t.Errorf("the prompt doesn't give the length: %q", system)
	}
	if want := long[:strings.Index(long, " The reviewer")]; summary != want {
		t.Errorf("summary = %q, want the first sentence, %q", summary, want)
	}
}
