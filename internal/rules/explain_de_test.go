package rules_test

import (
	"testing"

	"app/internal/rules"
	"app/internal/text"
)

func TestExplanationsInGerman(t *testing.T) {
	names := rules.Names{
		Sources: map[int64]string{1: "LifeLoop", 2: "Stadtbote"},
		Labels:  map[string]string{"local": "Lokales"},
	}
	de := text.In("de")
	cases := []struct {
		rule, want string
	}{
		{`{"when":{"all":[{"signal":"ai","gt":80},{"signal":"facts","lt":40}]},"scope":{"sources":"any"},"action":{"type":"hide"}}`,
			"Artikel mit KI über 80 und Fakten unter 40 aus jeder Quelle ausblenden. KI zählt nur, wo ein Sprachmodell den Wert mit genug Sicherheit vergeben hat."},
		{`{"when":{"all":[]},"scope":{"sources":[1]},"action":{"type":"downrank","factor":0.5}}`,
			"Jeden Artikel aus LifeLoop herabstufen."},
		{`{"when":{"any":[{"type":"listicle"},{"signal":"hype","gte":70}]},"scope":{"sources":[1,2,9]},"action":{"type":"boost","factor":1.2}}`,
			"Artikel entweder vom Typ „Listicle“ oder mit Hype von 70 oder mehr aus LifeLoop, Stadtbote und einer früheren Quelle leicht hochstufen."},
		{`{"when":{"all":[{"language":"de"},{"not":{"label":"local"}},{"not":{"signal":"facts","lte":30}}]},"scope":{"sources":"any"},"action":{"type":"hide"}}`,
			"Artikel auf Deutsch und ohne das Label „Lokales“ und mit Fakten über 30 aus jeder Quelle ausblenden. Artikel, denen ein Wert für Fakten fehlt, passen nicht."},
		// A label without a German title yet is named after its key.
		{`{"when":{"label":"opinion"},"scope":{"sources":"any"},"action":{"type":"hide"}}`,
			"Artikel mit dem Label „Opinion“ aus jeder Quelle ausblenden."},
	}
	for _, tc := range cases {
		r := parse(t, `{"version":1,"name":"r","enabled":true,`+tc.rule[1:])
		if got := rules.ExplainIn(r, names, de); got != tc.want {
			t.Errorf("got  %q\nwant %q", got, tc.want)
		}
	}
}
