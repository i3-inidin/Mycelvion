// Log lines: the same closed list of names for the log of the container and for the collector.

package telemetry

import (
	"context"
	"log/slog"
	"regexp"
	"slices"
	"strings"
)

const (
	// maxText bounds one text of a log line, such as the cause of an error.
	maxText = 8 << 10
	// levelShift lies between the levels of slog and the severities of OpenTelemetry.
	levelShift = 9
	// leftOut names the attributes that a line had and that are not on the list.
	leftOut = "left_out"
)

// traceForm is the form of a trace the collector accepts.
var traceForm = regexp.MustCompile(`^[0-9a-f]{32}$`)

// Handler returns the handler of a unit's log. It leaves out every attribute that is not on the list
// and says so in the line, and hides people in texts. Then the line goes to next and to the collector.
func (r *Reporter) Handler(next slog.Handler) slog.Handler {
	return &handler{next: next, reporter: r}
}

// handler implements slog.Handler.
type handler struct {
	next     slog.Handler
	reporter *Reporter
	// common are the attributes of every line, others the names that were left out of them.
	common []slog.Attr
	others []string
}

// Enabled implements slog.Handler.
func (h *handler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

// Handle implements slog.Handler.
func (h *handler) Handle(ctx context.Context, record slog.Record) error {
	var given []slog.Attr
	record.Attrs(func(each slog.Attr) bool {
		given = append(given, each)
		return true
	})
	clean := slog.NewRecord(record.Time, record.Level, cover(record.Message), record.PC)
	kept, others := onList(given)
	clean.AddAttrs(kept...)
	if others = slices.Concat(h.others, others); len(others) > 0 {
		clean.AddAttrs(slog.String(leftOut, strings.Join(others, ",")))
	}
	h.reporter.line(clean, h.common)
	return h.next.Handle(ctx, clean)
}

// WithAttrs implements slog.Handler.
func (h *handler) WithAttrs(given []slog.Attr) slog.Handler {
	kept, others := onList(given)
	return &handler{
		next: h.next.WithAttrs(kept), reporter: h.reporter,
		common: slices.Concat(h.common, kept), others: slices.Concat(h.others, others),
	}
}

// WithGroup implements slog.Handler. The names of the list have no groups, so there is none.
func (h *handler) WithGroup(string) slog.Handler { return h }

// onList returns the attributes that may leave the unit, and the names of all others.
func onList(given []slog.Attr) (kept []slog.Attr, others []string) {
	for _, each := range given {
		content := each.Value.Resolve()
		switch kind := content.Kind(); {
		case !logNames[each.Key] || kind == slog.KindGroup:
			others = append(others, each.Key)
		case kind == slog.KindString || kind == slog.KindAny:
			kept = append(kept, slog.String(each.Key, shorten(cover(content.String()))))
		default:
			kept = append(kept, slog.Attr{Key: each.Key, Value: content})
		}
	}
	return kept, others
}

// shorten bounds a text without cutting a character in two.
func shorten(content string) string {
	if len(content) <= maxText {
		return content
	}
	return strings.ToValidUTF8(content[:maxText], "") + "…"
}

// line keeps a log line for the collector.
func (r *Reporter) line(record slog.Record, common []slog.Attr) {
	if r == nil {
		return
	}
	kept := logRecord{
		Taken: nanoseconds(record.Time), Severity: int(record.Level) + levelShift, Level: record.Level.String(),
		Message: text(record.Message),
	}
	keep := func(each slog.Attr) bool {
		if each.Key == "trace" && traceForm.MatchString(each.Value.String()) {
			kept.Trace = each.Value.String()
			return true
		}
		kept.Attributes = append(kept.Attributes, attribute{each.Key, valueOf(each.Value)})
		return true
	}
	for _, each := range common {
		keep(each)
	}
	record.Attrs(keep)
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.lines.add(kept) {
		r.lose("line", 1)
		return
	}
	r.hurry(len(r.lines.entries))
}

// valueOf turns a value of slog into one of OpenTelemetry.
func valueOf(given slog.Value) value {
	switch given.Kind() {
	case slog.KindInt64:
		return value{Whole: new(whole(given.Int64()))}
	case slog.KindBool:
		return value{Bool: new(given.Bool())}
	default:
		return text(given.String())
	}
}
