package deliver

import (
	"context"
	"log/slog"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// toTransport is a courier to the event transport.
func toTransport(s *stage, log *slog.Logger) *Courier {
	return NewAnnouncements(s.node, func(_ context.Context, event halts.Event) error {
		return s.take(event.Kind)
	}, log)
}

// Events are published at once and in the order of the changes.
func TestAnnouncements(t *testing.T) {
	play(t, toTransport, func(s *stage) {
		first := s.node.Order(t, halts.Tool, "mail-gateway")
		s.node.Release(t, first.ID, 15)
		s.expect(0, "k14.halted", "k14.released")
		s.says("")
	})
}
