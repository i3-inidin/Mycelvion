// Entries of the journal on their way to the evidence chain (K14 LLD 3.7).

package deliver

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// batch is how many entries K13 gets in one call.
const batch = 100

// Write has K13 take entries of one run: all or none. It can be repeated.
type Write func(ctx context.Context, entries []halts.Entry) error

// NewJournal returns the courier for the entries, in their order. When they had to wait too long, a mark
// goes first. It says when K13 took entries again, so K13 is asked for that before the mark is made.
func NewJournal(node Node, write Write, ask func(ctx context.Context) error, log *slog.Logger) *Courier {
	next := func(book *halts.Book) errand {
		waiting := book.Journal
		if len(waiting) == 0 {
			return errand{}
		}
		first := waiting[0]
		since := first.At.Time
		if first.Gap != nil {
			since = first.Gap.From.Time
		}
		if book.Overdue(time.Now()) {
			itself := halts.Origin{Run: wire.NewID(), Purpose: halts.Purpose}
			return errand{len(waiting), since, ask, halts.Command{Late: &itself}}
		}
		count := 1
		for count < min(len(waiting), batch) && waiting[count].Origin == first.Origin {
			count++
		}
		entries := slices.Clone(waiting[:count])
		return errand{
			waiting: len(waiting), since: since,
			then: halts.Command{Sent: &halts.Sent{Entry: entries[count-1].Key}},
			run: func(ctx context.Context) error {
				ctx, cancel := inRun(ctx, first.Origin)
				defer cancel()
				return write(ctx, entries)
			},
		}
	}
	return &Courier{receiver: "k13", node: node, next: next, log: log}
}
