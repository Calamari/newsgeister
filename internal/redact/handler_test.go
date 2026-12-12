package redact_test

import (
	"bytes"
	"errors"
	"log/slog"
	"net/url"
	"strings"
	"testing"

	"app/internal/redact"
)

type person struct{ Email string }

func TestTheHandlerRedactsEveryKindOfValue(t *testing.T) {
	var out bytes.Buffer
	log := slog.New(redact.NewHandler(slog.NewTextHandler(&out, nil)))
	link, _ := url.Parse("https://news.example.org/reset-password/f3a9c2e17b5d4e0c9a8b7c6d5e4f3a2b?email=ana%40example.com")
	log.With("by", "ana@example.com").WithGroup("job").Error("failed for bob@example.com",
		"url", link,
		"err", errors.New("550 <cy@example.com>"),
		"who", person{Email: "dan@example.com"},
		"list", []string{"eve@example.com"},
		slog.Group("inner", "to", "fay@example.com"),
		"n", 3)
	line := out.String()
	for _, leak := range []string{"@example.com", "f3a9c2e17b5d4e0c9a8b7c6d5e4f3a2b", "ana%40"} {
		if strings.Contains(line, leak) {
			t.Errorf("%q reached the log: %s", leak, line)
		}
	}
	if !strings.Contains(line, "job.n=3") || !strings.Contains(line, "/reset-password/{token}") {
		t.Errorf("the line lost what it should keep: %s", line)
	}
}
