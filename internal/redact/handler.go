package redact

import (
	"context"
	"fmt"
	"log/slog"
)

// Handler redacts every log line on its way to next: the message, string
// values, errors, Stringers and any other value as it prints, in groups
// too (Text). Numbers, booleans, times and durations pass as they are.
type Handler struct{ next slog.Handler }

// NewHandler returns a Handler that writes to next.
func NewHandler(next slog.Handler) *Handler { return &Handler{next: next} }

func (h *Handler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h *Handler) Handle(ctx context.Context, r slog.Record) error {
	out := slog.NewRecord(r.Time, r.Level, Text(r.Message), r.PC)
	r.Attrs(func(a slog.Attr) bool {
		out.AddAttrs(Attr(a))
		return true
	})

	return h.next.Handle(ctx, out)
}

func (h *Handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	clean := make([]slog.Attr, len(attrs))
	for i, a := range attrs {
		clean[i] = Attr(a)
	}

	return &Handler{next: h.next.WithAttrs(clean)}
}

func (h *Handler) WithGroup(name string) slog.Handler {
	return &Handler{next: h.next.WithGroup(name)}
}

// Attr is a redacted a.
func Attr(a slog.Attr) slog.Attr {
	v := a.Value.Resolve()
	switch v.Kind() {
	case slog.KindString:
		return slog.String(a.Key, Text(v.String()))
	case slog.KindGroup:
		group := v.Group()
		clean := make([]any, len(group))
		for i, g := range group {
			clean[i] = Attr(g)
		}
		return slog.Group(a.Key, clean...)
	case slog.KindAny:
		switch x := v.Any().(type) {
		case nil:
		case error:
			return slog.Any(a.Key, redacted{err: x, text: Text(x.Error())})
		case fmt.Stringer:
			return slog.String(a.Key, Text(x.String()))
		default:
			return slog.String(a.Key, Text(fmt.Sprintf("%+v", x)))
		}
	}

	return slog.Attr{Key: a.Key, Value: v}
}

// redacted is an error whose text is redacted; errors.Is and As still see
// the original.
type redacted struct {
	err  error
	text string
}

func (r redacted) Error() string { return r.text }
func (r redacted) Unwrap() error { return r.err }
