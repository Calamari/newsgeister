package ai

import (
	"context"
	"hash/fnv"
	"math"
	"strings"
)

// FakeEmbedder makes deterministic vectors from the words of a text, so
// texts that share most words are close. For tests only.
type FakeEmbedder struct {
	Dimensions int
	Gateway    *Gateway
}

func (FakeEmbedder) Model() string { return "fake" }

func (f FakeEmbedder) Embed(ctx context.Context, text string) ([]float32, error) {
	dims := f.Dimensions
	if dims == 0 {
		dims = 1024
	}
	vector := make([]float32, dims)
	for _, word := range strings.Fields(strings.ToLower(text)) {
		h := fnv.New64a()
		h.Write([]byte(word))
		vector[h.Sum64()%uint64(dims)]++
	}
	var norm float64
	for _, v := range vector {
		norm += float64(v * v)
	}
	if norm > 0 {
		for i := range vector {
			vector[i] /= float32(math.Sqrt(norm))
		}
	}
	if f.Gateway != nil {
		err := f.Gateway.Do(ctx, TaskEmbedding, "fake", "fake", func(context.Context) (Usage, error) {
			return Tokens(len(strings.Fields(text)), 0), nil
		})
		return vector, err
	}

	return vector, nil
}

// FakeSummarizer returns the title as the summary. For tests only.
type FakeSummarizer struct{}

func (FakeSummarizer) Model() string { return "fake" }

func (FakeSummarizer) Summarize(_ context.Context, title, _, language string) (string, error) {
	return "[" + language + "] " + title, nil
}

// FakeTranslator marks the text with the language. For tests only.
type FakeTranslator struct{}

func (FakeTranslator) Model() string { return "fake" }

func (FakeTranslator) Translate(_ context.Context, text, language string) (string, error) {
	return "[" + language + "] " + text, nil
}
