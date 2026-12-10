package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// DefaultVoyageBase is used when VOYAGE_API_BASE is empty.
const DefaultVoyageBase = "https://api.voyageai.com"

// Voyage calls Voyage AI's embeddings endpoint. Voyage publishes no Go SDK,
// and the endpoint is one JSON POST, so this small client is our own.
type Voyage struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client
}

// Embedding is the vectors for some texts, in their order, and the tokens
// they cost.
type Embedding struct {
	Vectors [][]float32
	Tokens  int
}

// Embed returns document embeddings of texts with dimensions numbers each.
func (v *Voyage) Embed(ctx context.Context, model string, texts []string, dimensions int) (Embedding, error) {
	body, err := json.Marshal(map[string]any{
		"model":            model,
		"input":            texts,
		"input_type":       "document",
		"output_dimension": dimensions,
		"truncation":       true,
	})
	if err != nil {
		return Embedding{}, err
	}

	base := strings.TrimRight(v.BaseURL, "/")
	if base == "" {
		base = DefaultVoyageBase
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/embeddings", bytes.NewReader(body))
	if err != nil {
		return Embedding{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+v.APIKey)

	client := v.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	res, err := client.Do(req)
	if err != nil {
		return Embedding{}, err
	}
	defer res.Body.Close()

	data, err := io.ReadAll(io.LimitReader(res.Body, 64<<20))
	if err != nil {
		return Embedding{}, err
	}
	if res.StatusCode != http.StatusOK {
		var problem struct {
			Detail string `json:"detail"`
		}
		_ = json.Unmarshal(data, &problem)
		return Embedding{}, &StatusError{Provider: "voyage", StatusCode: res.StatusCode, Message: problem.Detail,
			RetryAfter: retryAfter(res.Header.Get("Retry-After"))}
	}

	var out struct {
		Data []struct {
			Embedding []float32 `json:"embedding"`
			Index     int       `json:"index"`
		} `json:"data"`
		Usage struct {
			TotalTokens int `json:"total_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return Embedding{}, fmt.Errorf("voyage: %w", err)
	}

	vectors := make([][]float32, len(texts))
	for _, d := range out.Data {
		if d.Index < 0 || d.Index >= len(texts) || len(d.Embedding) != dimensions {
			return Embedding{}, fmt.Errorf("voyage: unexpected embedding (index %d, %d dimensions)", d.Index, len(d.Embedding))
		}
		vectors[d.Index] = d.Embedding
	}
	for i, vec := range vectors {
		if vec == nil {
			return Embedding{}, fmt.Errorf("voyage: no embedding for input %d", i)
		}
	}

	return Embedding{Vectors: vectors, Tokens: out.Usage.TotalTokens}, nil
}
