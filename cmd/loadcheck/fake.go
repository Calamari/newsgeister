package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"html"
	"math"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// fake serves what the app would otherwise reach on the internet during a
// load check: the sources' feeds and articles, a decision server in Laya's
// shape (the scorer) and an embeddings API in Voyage's shape. Its answers
// are made up from hashes; nothing leaves the machine.
type fake struct {
	shape Shape
	// Speed multiplies the feeds' publishing rates.
	Speed float64
	// Start: feeds list only what was published after it, so the first
	// fetch of each feed doesn't bring its whole backlog.
	Start time.Time
	// ScoreDelay is how long the scorer takes per article.
	ScoreDelay time.Duration
}

func (f *fake) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /feed/{file}", f.feed)
	mux.HandleFunc("GET /a/{source}/{k}", f.article)
	mux.HandleFunc("POST /v1/systemone", f.decide)
	mux.HandleFunc("POST /v1/embeddings", f.embed)
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })

	return mux
}

// period is how many seconds apart source i publishes, and the offset of
// its first article.
func (f *fake) period(i int) (period, phase int64) {
	period = int64(max(60, 86400/(f.shape.PerDay(i)*f.Speed)))

	return period, int64(hash(strconv.Itoa(i))) % period
}

func (f *fake) feed(w http.ResponseWriter, r *http.Request) {
	i, err := strconv.Atoi(strings.TrimSuffix(r.PathValue("file"), ".xml"))
	if err != nil || i < 0 || i >= f.shape.Sources {
		http.NotFound(w, r)
		return
	}
	period, phase := f.period(i)
	now := time.Now().Unix()
	var b bytes.Buffer
	fmt.Fprintf(&b, `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>Source %d</title><link>%s/</link><description>Load check source %d</description>
`, i, f.shape.host(i), i)
	for k, n := (now-phase)/period, 0; k >= 0 && n < 20; k, n = k-1, n+1 {
		at := phase + k*period
		if at < f.Start.Unix() {
			break
		}
		r := rand.New(rand.NewPCG(uint64(i), uint64(k)))
		url := f.shape.ArticleURL(i, strconv.FormatInt(k, 10))
		fmt.Fprintf(&b, "<item><title>%s</title><link>%s</link><guid>%s</guid><pubDate>%s</pubDate><description>%s</description></item>\n",
			html.EscapeString(title(r)), url, url, time.Unix(at, 0).UTC().Format(time.RFC1123Z), html.EscapeString(sentences(r, 150)))
	}
	b.WriteString("</channel></rss>\n")
	w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	_, _ = w.Write(b.Bytes())
}

func (f *fake) article(w http.ResponseWriter, r *http.Request) {
	i, err1 := strconv.Atoi(r.PathValue("source"))
	k, err2 := strconv.ParseInt(r.PathValue("k"), 10, 64)
	if err1 != nil || err2 != nil {
		http.NotFound(w, r)
		return
	}
	rr := rand.New(rand.NewPCG(uint64(i), uint64(k)))
	head := html.EscapeString(title(rr))
	var b strings.Builder
	fmt.Fprintf(&b, "<!doctype html><html lang=\"en\"><head><meta charset=\"utf-8\"><title>%s</title></head><body><header><nav><a href=\"/\">Home</a></nav></header><main><article><h1>%s</h1>", head, head)
	for range 6 {
		fmt.Fprintf(&b, "<p>%s</p>", html.EscapeString(sentences(rr, 400)))
	}
	b.WriteString("</article></main><footer>Load check</footer></body></html>")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(b.String()))
}

type layaQuestion struct {
	Type     string          `json:"type"`
	Criteria json.RawMessage `json:"criteria"`
}

func (f *fake) decide(w http.ResponseWriter, r *http.Request) {
	var req struct {
		State     string                  `json:"state"`
		Questions map[string]layaQuestion `json:"questions"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"detail":"bad request"}`, http.StatusBadRequest)
		return
	}
	time.Sleep(f.ScoreDelay)
	answers := map[string]any{}
	for id, q := range req.Questions {
		rr := rand.New(rand.NewPCG(hash(req.State), hash(id)))
		confidence := 0.6 + rr.Float64()*0.4
		switch q.Type {
		case "score":
			var levels []string
			_ = json.Unmarshal(q.Criteria, &levels)
			n := max(len(levels), 2)
			level := rr.IntN(n)
			probabilities := map[string]float64{}
			for j := range n {
				probabilities[strconv.Itoa(j)] = (1 - confidence) / float64(n-1)
			}
			probabilities[strconv.Itoa(level)] = confidence
			answers[id] = map[string]any{"type": "score", "score": float64(level), "probabilities": probabilities, "confidence": confidence, "route": "auto"}
		case "choice":
			keys := objectKeys(q.Criteria)
			choice := ""
			if len(keys) > 0 {
				choice = keys[rr.IntN(len(keys))]
			}
			answers[id] = map[string]any{"type": "choice", "choice": choice, "probabilities": map[string]float64{choice: confidence}, "confidence": confidence, "route": "auto"}
		default:
			answers[id] = map[string]any{"type": "noul", "noul": rr.Float64() * 0.3, "confidence": confidence, "route": "auto"}
		}
	}
	writeJSON(w, map[string]any{
		"model":   "multilingual",
		"answers": answers,
		"usage":   map[string]any{"input_tokens": len(req.State) / 4, "output_tokens": 8 * len(answers)},
		"routing": map[string]any{"model": "multilingual"},
	})
}

// objectKeys lists a JSON object's keys in their order.
func objectKeys(raw json.RawMessage) []string {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil
	}
	var keys []string
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return keys
		}
		keys = append(keys, fmt.Sprint(t))
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return keys
		}
	}

	return keys
}

func (f *fake) embed(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Input     []string `json:"input"`
		Dimension int      `json:"output_dimension"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"detail":"bad request"}`, http.StatusBadRequest)
		return
	}
	dims := orDefault(req.Dimension, 1024)
	data := make([]map[string]any, len(req.Input))
	tokens := 0
	for i, text := range req.Input {
		rr := rand.New(rand.NewPCG(hash(text), 7))
		v := make([]float32, dims)
		var norm float64
		for j := range v {
			v[j] = float32(rr.NormFloat64())
			norm += float64(v[j]) * float64(v[j])
		}
		for j := range v {
			v[j] /= float32(math.Sqrt(norm))
		}
		data[i] = map[string]any{"embedding": v, "index": i}
		tokens += len(text) / 4
	}
	writeJSON(w, map[string]any{"data": data, "usage": map[string]any{"total_tokens": tokens}})
}

func orDefault(v, fallback int) int {
	if v > 0 {
		return v
	}

	return fallback
}

func hash(s string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(s))

	return h.Sum64()
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
