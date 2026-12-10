package enrich

import "math"

// Neighbour is an item near another in embedding space.
type Neighbour struct {
	ItemID    int64
	ClusterID int64
	SourceID  int64
	// Similarity is the cosine similarity of the two embeddings.
	Similarity float64
}

// ClusterOf picks the cluster an item from sourceID joins: the most similar
// neighbour from another source at or above threshold. Copies within one
// source are the simhash dedup's job.
func ClusterOf(sourceID int64, neighbours []Neighbour, threshold float64) (int64, bool) {
	best := Neighbour{Similarity: math.Inf(-1)}
	for _, n := range neighbours {
		if n.SourceID != sourceID && n.Similarity >= threshold && n.Similarity > best.Similarity {
			best = n
		}
	}

	return best.ClusterID, best.ItemID != 0
}

// Cosine is the cosine similarity of two vectors of the same length.
func Cosine(a, b []float32) float64 {
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}

	return dot / math.Sqrt(na*nb)
}
