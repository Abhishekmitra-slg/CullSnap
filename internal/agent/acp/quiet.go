package acp

import (
	"context"
	"log/slog"
)

// maxLogged bounds one value the protocol library writes into the log.
const maxLogged = 200

// quiet is the log of the protocol library. The library writes a whole message
// into the log when it can't read one, and messages hold prompts and photos.
type quiet struct{ next slog.Handler }

func (q quiet) Enabled(ctx context.Context, level slog.Level) bool { return q.next.Enabled(ctx, level) }

func (q quiet) Handle(ctx context.Context, record slog.Record) error {
	clean := slog.NewRecord(record.Time, record.Level, "agent: "+record.Message, record.PC)
	record.Attrs(func(a slog.Attr) bool {
		if a, keep := hush(a); keep {
			clean.AddAttrs(a)
		}
		return true
	})
	return q.next.Handle(ctx, clean)
}

func (q quiet) WithAttrs(attrs []slog.Attr) slog.Handler {
	kept := make([]slog.Attr, 0, len(attrs))
	for _, a := range attrs {
		if a, keep := hush(a); keep {
			kept = append(kept, a)
		}
	}
	return quiet{q.next.WithAttrs(kept)}
}

func (q quiet) WithGroup(name string) slog.Handler { return quiet{q.next.WithGroup(name)} }

// hush drops the raw message and cuts every other value short.
func hush(a slog.Attr) (slog.Attr, bool) {
	if a.Key == "raw" || a.Key == "params" || a.Key == "data" {
		return a, false
	}
	return slog.String(a.Key, clip(a.Value.String(), maxLogged)), true
}
