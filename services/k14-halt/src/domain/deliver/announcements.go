// Events about halts on their way to the event transport (K14 LLD 3.6).

package deliver

import (
	"context"
	"log/slog"

	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// Announce returns when the transport has stored an event. It can be repeated: a receiver knows an event
// by its identifier.
type Announce func(ctx context.Context, event halts.Event) error

// NewAnnouncements returns the courier for the events, in the order of the changes.
func NewAnnouncements(node Node, announce Announce, log *slog.Logger) *Courier {
	next := func(book *halts.Book) errand {
		if len(book.Events) == 0 {
			return errand{}
		}
		first := book.Events[0]
		return errand{
			waiting: len(book.Events), since: first.At.Time,
			then: halts.Command{Sent: &halts.Sent{Event: first.ID}},
			run:  func(ctx context.Context) error { return announce(ctx, first) },
		}
	}
	return &Courier{receiver: "the event transport", node: node, next: next, log: log}
}
