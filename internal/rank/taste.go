package rank

import (
	"math"
	"time"
)

// Vote is one of a person's votes with the item's embedding.
type Vote struct {
	Value     int // 1 like, -1 dislike
	At        time.Time
	Embedding []float32
}

// TasteHalfLife is the age at which a vote counts half in the taste vector.
const TasteHalfLife = 30 * 24 * time.Hour

// Taste is the person's taste vector: the decayed average of the
// embeddings they liked minus the ones they disliked, of unit length. It is
// nil without votes, or when they cancel out.
func Taste(votes []Vote, now time.Time, halfLife time.Duration) []float32 {
	var sum []float64
	var weights float64
	for _, v := range votes {
		if len(v.Embedding) == 0 || v.Value == 0 {
			continue
		}
		if sum == nil {
			sum = make([]float64, len(v.Embedding))
		}
		if len(v.Embedding) != len(sum) {
			continue
		}
		weight := Freshness(v.At, now, halfLife)
		weights += weight
		for i, x := range v.Embedding {
			sum[i] += float64(v.Value) * weight * float64(x)
		}
	}

	var norm float64
	for _, x := range sum {
		norm += x * x
	}
	norm = math.Sqrt(norm)
	if weights == 0 || norm < 1e-9*weights {
		return nil
	}
	taste := make([]float32, len(sum))
	for i, x := range sum {
		taste[i] = float32(x / norm)
	}

	return taste
}
