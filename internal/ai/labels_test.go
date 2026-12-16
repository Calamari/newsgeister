package ai_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"app/internal/ai"
)

func TestTheLabelTranslatorKeepsOnlyUsableAnswersForTheLanguagesAsked(t *testing.T) {
	var prompt string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		prompt = string(data)
		answer, _ := json.Marshal(map[string]any{"translations": []map[string]string{
			{"language": "DE", "title": " Finanzierungsrunde ", "description": "Der Artikel meldet eine Finanzierung."},
			{"language": "fr", "title": "Levée de fonds", "description": "L'article annonce une levée de fonds."},
			{"language": "pl", "title": strings.Repeat("za długi ", 10), "description": "Artykuł."},
		}})
		text, _ := json.Marshal(string(answer))
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","model":"claude-haiku-5-5",
			"content":[{"type":"text","text":`+string(text)+`}],"stop_reason":"end_turn","usage":{"input_tokens":300,"output_tokens":80}}`)
	}))
	defer server.Close()
	g, _, _ := testGateway(t)
	translator := &ai.ClaudeLabelTranslator{Gateway: g, Client: ai.NewAnthropic("k", server.URL, nil), Route: g.Config.Tasks[ai.TaskLabelTranslation]}

	got, err := translator.TranslateLabel(context.Background(),
		ai.LabelText{Title: "Funding announcement", Description: "The article announces funding."}, []string{"de", "pl"})

	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(prompt, "de (German)") || !strings.Contains(prompt, "Funding announcement") {
		t.Errorf("prompt %s", prompt)
	}
	if len(got) != 1 || got["de"].Title != "Finanzierungsrunde" {
		t.Errorf("translations %+v, want only German (French wasn't asked, the Polish title is too long)", got)
	}
}
