package enrich_test

import (
	"testing"

	"app/internal/ai/enrich"
)

func TestAnItemJoinsTheClosestClusterOfAnotherSource(t *testing.T) {
	neighbours := []enrich.Neighbour{
		{ItemID: 1, ClusterID: 1, SourceID: 7, Similarity: 0.97}, // same source: dedup's job
		{ItemID: 2, ClusterID: 2, SourceID: 8, Similarity: 0.88},
		{ItemID: 3, ClusterID: 9, SourceID: 9, Similarity: 0.91},
		{ItemID: 4, ClusterID: 4, SourceID: 9, Similarity: 0.70},
	}

	if cluster, ok := enrich.ClusterOf(7, neighbours, 0.85); !ok || cluster != 9 {
		t.Errorf("ClusterOf = %d, %v; want cluster 9", cluster, ok)
	}
	if _, ok := enrich.ClusterOf(7, neighbours, 0.95); ok {
		t.Error("joined a cluster below the threshold")
	}
}

func TestCosineSimilarity(t *testing.T) {
	if got := enrich.Cosine([]float32{1, 0}, []float32{2, 0}); got != 1 {
		t.Errorf("parallel = %v", got)
	}
	if got := enrich.Cosine([]float32{1, 0}, []float32{0, 3}); got != 0 {
		t.Errorf("orthogonal = %v", got)
	}
	if got := enrich.Cosine([]float32{0, 0}, []float32{1, 1}); got != 0 {
		t.Errorf("zero vector = %v", got)
	}
}

func TestTheLanguageIsDetectedFromTheText(t *testing.T) {
	cases := map[string]string{
		"Die Bundesregierung hat am Mittwoch beschlossen, die Förderung für Wärmepumpen im kommenden Jahr deutlich zu erhöhen.": "de",
		"The government decided on Wednesday to raise funding for heat pumps significantly next year.":                          "en",
		"Le gouvernement a décidé mercredi d'augmenter nettement les aides aux pompes à chaleur l'année prochaine.":             "fr",
		"1234 5678": "",
	}
	for text, want := range cases {
		if got := enrich.DetectLanguage(text); got != want {
			t.Errorf("DetectLanguage(%.30q) = %q, want %q", text, got, want)
		}
	}
}

func TestTheShadowShareIsStable(t *testing.T) {
	in := 0
	for id := range int64(10_000) {
		if enrich.InShare(id, 0.1) != enrich.InShare(id, 0.1) {
			t.Fatalf("item %d moved", id)
		}
		if enrich.InShare(id, 0.1) {
			in++
		}
	}
	if in < 900 || in > 1100 {
		t.Errorf("%d of 10,000 in a 10%% share", in)
	}
	if enrich.InShare(1, 0) {
		t.Error("an item is in a share of 0")
	}
}
