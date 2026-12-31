// A log that tests can wait for, e.g. for the address a unit listens on.

package servicetest

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"
)

// logWait bounds how long a test waits for a message.
const logWait = 20 * time.Second

// Log is a log handler that keeps the messages of a unit under test.
type Log struct {
	mu      sync.Mutex
	records []slog.Record
	changed chan struct{}
}

// NewLog returns an empty log.
func NewLog() *Log {
	return &Log{changed: make(chan struct{})}
}

// Enabled implements slog.Handler.
func (l *Log) Enabled(context.Context, slog.Level) bool { return true }

// Handle implements slog.Handler.
func (l *Log) Handle(_ context.Context, record slog.Record) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.records = append(l.records, record.Clone())
	close(l.changed)
	l.changed = make(chan struct{})
	return nil
}

// WithAttrs implements slog.Handler; common attributes are not kept.
func (l *Log) WithAttrs([]slog.Attr) slog.Handler { return l }

// WithGroup implements slog.Handler; groups are not kept.
func (l *Log) WithGroup(string) slog.Handler { return l }

// Attribute waits for a message and returns one of its attributes.
func (l *Log) Attribute(t *testing.T, message, name string) string {
	t.Helper()
	timeout := time.After(logWait)
	for {
		l.mu.Lock()
		index := slices.IndexFunc(l.records, func(record slog.Record) bool { return record.Message == message })
		var found slog.Record
		if index >= 0 {
			found = l.records[index]
		}
		changed := l.changed
		l.mu.Unlock()
		if index >= 0 {
			return attribute(found, name)
		}
		select {
		case <-changed:
		case <-timeout:
			t.Fatalf("nothing was logged about %q", message)
		}
	}
}

// Messages returns the messages logged so far, in order.
func (l *Log) Messages() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	messages := make([]string, len(l.records))
	for index, record := range l.records {
		messages[index] = record.Message
	}
	return messages
}

// attribute returns an attribute of a record as text, or an empty text.
func attribute(record slog.Record, name string) string {
	var text string
	record.Attrs(func(each slog.Attr) bool {
		if each.Key == name {
			text = each.Value.String()
		}
		return each.Key != name
	})
	return text
}
