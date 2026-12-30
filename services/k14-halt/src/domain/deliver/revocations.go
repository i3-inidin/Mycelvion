// Follow-ups of halts at K19 (K14 LLD 3.6).

package deliver

import (
	"context"
	"log/slog"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// Revoke has K19 revoke every open action token that a halt covers. It can be repeated.
type Revoke func(ctx context.Context, revocation halts.Revocation) error

// revoking is the purpose of the calls to K19: K14 revokes on its own account, whoever has ordered a halt.
const revoking = "system.revocations"

// NewRevocations returns the courier for the follow-ups at K19. They do not depend on each other, so
// one that fails comes last the next time and holds up nobody.
func NewRevocations(node Node, revoke Revoke, log *slog.Logger) *Courier {
	var failed wire.ID
	next := func(book *halts.Book) errand {
		open := book.Revocations()
		if len(open) == 0 {
			return errand{}
		}
		last := slices.IndexFunc(open, func(each halts.Revocation) bool { return each.Halt == failed })
		chosen := open[(last+1)%len(open)]
		oldest := slices.MinFunc(open, func(a, b halts.Revocation) int { return a.Since.Compare(b.Since.Time) })
		return errand{
			waiting: len(open), since: oldest.Since.Time,
			then: halts.Command{Sent: &halts.Sent{Revoked: &chosen}},
			run: func(ctx context.Context) error {
				ctx, cancel := inRun(ctx, halts.Origin{Run: chosen.Origin.Run, Purpose: revoking})
				defer cancel()
				err := revoke(ctx, chosen)
				if err != nil {
					failed = chosen.Halt
				}
				return err
			},
		}
	}
	return &Courier{receiver: "k19", node: node, next: next, log: log}
}
