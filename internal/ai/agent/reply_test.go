package agent

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"app/internal/ai"
)

func TestPlainTakesOutStrayMarkdown(t *testing.T) {
	for in, want := range map[string]string{
		"**Opening:** the council voted.":              "Opening: the council voted.",
		"It is __really__ low.":                        "It is really low.",
		"# Summary\nThe hype score is 26.":             "Summary\nThe hype score is 26.",
		"Two ideas:\n  ## First\nHide it.":             "Two ideas:\nFirst\nHide it.",
		"#1 story of the day, and C# is fine.":         "#1 story of the day, and C# is fine.",
		"Hype is 2*3 at most, a * b, snake_case_name.": "Hype is 2*3 at most, a * b, snake_case_name.",
	} {
		if got := Plain(in); got != want {
			t.Errorf("Plain(%q) = %q, want %q", in, got, want)
		}
	}
}

// cachingClaude is a Messages API that keeps a prompt cache the way the
// real one does, closely enough to count tokens: the prompt is split into
// blocks in render order (tools, system, messages), a cache_control marker
// (or the top-level one, on the last block) writes the prefix up to its
// block, and a later request reads the longest prefix written before.
// Tokens are counted as bytes of JSON / 4.
type cachingClaude struct {
	*httptest.Server
	// ignoreSystemMarker answers as if the system prompt had no breakpoint,
	// to measure what it saves.
	ignoreSystemMarker bool
	mu                 sync.Mutex
	written            map[[32]byte]bool
	bodies             []map[string]any
}

func newCachingClaude(t *testing.T, ignoreSystemMarker bool) *cachingClaude {
	t.Helper()
	c := &cachingClaude{ignoreSystemMarker: ignoreSystemMarker, written: map[[32]byte]bool{}}
	c.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		input, read, write := c.account(body)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "msg_test", "type": "message", "role": "assistant", "model": body["model"],
			"content":     []any{map[string]any{"type": "text", "text": "**Two ways** to do it.\n# Options\nPick one below."}},
			"stop_reason": "end_turn", "stop_sequence": nil,
			"usage": map[string]any{"input_tokens": input, "output_tokens": 12,
				"cache_read_input_tokens": read, "cache_creation_input_tokens": write},
		})
	}))
	t.Cleanup(c.Close)

	return c
}

type block struct {
	raw    []byte
	marked bool
}

func (c *cachingClaude) account(body map[string]any) (input, read, write int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.bodies = append(c.bodies, body)

	var blocks []block
	add := func(v any, marked bool) {
		raw, _ := json.Marshal(v)
		blocks = append(blocks, block{raw: raw, marked: marked})
	}
	marked := func(v any) bool {
		m, ok := v.(map[string]any)
		return ok && m["cache_control"] != nil
	}
	if tools, ok := body["tools"].([]any); ok {
		for _, tool := range tools {
			add(tool, marked(tool))
		}
	}
	if system, ok := body["system"].([]any); ok {
		for _, b := range system {
			add(b, marked(b) && !c.ignoreSystemMarker)
		}
	}
	if messages, ok := body["messages"].([]any); ok {
		for _, m := range messages {
			content, _ := m.(map[string]any)["content"].([]any)
			for _, b := range content {
				add(b, marked(b))
			}
		}
	}
	if body["cache_control"] != nil && len(blocks) > 0 {
		blocks[len(blocks)-1].marked = true
	}

	h := sha256.New()
	total, last, readUpTo := 0, 0, 0
	var keys [][32]byte
	for _, b := range blocks {
		h.Write(b.raw)
		total += len(b.raw) / 4
		var key [32]byte
		copy(key[:], h.Sum(nil))
		if c.written[key] {
			readUpTo = total
		}
		if b.marked {
			last = total
			keys = append(keys, key)
		}
	}
	readUpTo = min(readUpTo, last)
	for _, key := range keys {
		c.written[key] = true
	}

	return total - last, readUpTo, last - readUpTo
}

type calls struct {
	mu   sync.Mutex
	list []ai.Call
}

func (l *calls) LogCall(_ context.Context, call ai.Call) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.list = append(l.list, call)

	return nil
}

type noTools struct{}

func (noTools) Story(context.Context, func(string) string) (string, error) { return "", nil }
func (noTools) Labels(context.Context) (string, error)                     { return "", nil }
func (noTools) Rules(context.Context) (string, error)                      { return "", nil }
func (noTools) Sources(context.Context) (string, error)                    { return "", nil }
func (noTools) Simulate(context.Context, json.RawMessage) (string, error)  { return "", nil }
func (noTools) Propose(context.Context, Proposed) (Proposal, error)        { return Proposal{}, nil }

// newConversations has three people each start a conversation with one
// message, and returns the logged calls.
func newConversations(t *testing.T, claude *cachingClaude) []ai.Call {
	t.Helper()
	cfg, err := ai.LoadConfig("")
	if err != nil {
		t.Fatal(err)
	}
	log := &calls{}
	route := cfg.Tasks[ai.TaskAgent]
	a := &Agent{
		Gateway: ai.NewGateway(cfg, log, func(context.Context) time.Time { return time.Now() }),
		Client:  ai.NewAnthropic("k", claude.URL, nil), Model: route.Model,
		MaxTokens: 4000, MaxCalls: 6, MaxTurnTokens: 60000,
	}
	for _, text := range []string{"Less crypto, please.", "Why did I get this story?", "Hide sports news."} {
		reply, err := a.Reply(context.Background(), []Turn{{Person: true, Text: text}}, noTools{})
		if err != nil {
			t.Fatal(err)
		}
		if reply.Text != "Two ways to do it.\nOptions\nPick one below." {
			t.Errorf("reply = %q, want it without Markdown", reply.Text)
		}
	}

	return log.list
}

// The system prompt and the tools are the same for everyone, so the first
// call of a new conversation reads them from the cache instead of writing
// them again.
func TestANewConversationReadsTheSystemPromptFromTheCache(t *testing.T) {
	claude := newCachingClaude(t, false)
	with := newConversations(t, claude)

	system, ok := claude.bodies[0]["system"].([]any)
	if !ok || len(system) != 1 || system[0].(map[string]any)["cache_control"] == nil || claude.bodies[0]["cache_control"] == nil {
		t.Fatalf("request: system %v, top-level cache_control %v; want a breakpoint after the system prompt and the automatic one",
			claude.bodies[0]["system"], claude.bodies[0]["cache_control"])
	}
	if *with[0].CacheReadTokens != 0 || *with[0].CacheWriteTokens == 0 {
		t.Errorf("first conversation: read %d, wrote %d; want a write", *with[0].CacheReadTokens, *with[0].CacheWriteTokens)
	}
	prefix := *with[1].CacheReadTokens
	if prefix < 1000 || *with[2].CacheReadTokens != prefix {
		t.Errorf("later conversations read %d and %d tokens; want the system prompt and tools (over 1,000) each time",
			prefix, *with[2].CacheReadTokens)
	}

	without := newConversations(t, newCachingClaude(t, true))
	if *without[1].CacheReadTokens != 0 {
		t.Errorf("without the system breakpoint a new conversation read %d tokens", *without[1].CacheReadTokens)
	}
	cost := func(list []ai.Call) (sum float64) {
		for _, c := range list[1:] {
			sum += *c.Cost
		}
		return sum
	}
	saved := cost(without) - cost(with)
	if saved <= 0 {
		t.Errorf("the breakpoint saves %.5f dollars on two new conversations", saved)
	}
	t.Logf("first call of a new conversation: %d prompt tokens read from the cache; $%.5f saved per new conversation",
		prefix, saved/2)
}

func TestTheSystemPromptAsksForPlainTextWithoutIDsOrRepeatedCards(t *testing.T) {
	for _, want := range []string{"plain text only", "no Markdown", "Never repeat the proposals or rules", "never mention internal ids"} {
		if !strings.Contains(system, want) {
			t.Errorf("the system prompt doesn't say %q", want)
		}
	}
}
